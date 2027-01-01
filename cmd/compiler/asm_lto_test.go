package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// asmOptimizationCommand bounds the independent LLVM optimizer/linker checks;
// failures of an available tool fail the test rather than count as a skip.
func asmOptimizationCommand(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", filepath.Base(name), err, output)
	}
	return output
}

// assertObservableAsm checks the independent final LLVM contract: unused
// outputs remain observable and declared memory/flags survive optimization.
// A private unreachable container may disappear; it must never become a root.
// Rules: rules/platform/inline_assembly.md — §§ 110–117, 158.6.
func assertObservableAsm(t *testing.T, text string) {
	t.Helper()
	matches := regexp.MustCompile(`(?m)^.*\basm\b.*$`).FindAllString(text, -1)
	if len(matches) == 0 {
		t.Fatal("all observable asm disappeared")
	}
	var records, unused, labels int
	for _, line := range matches {
		if !strings.Contains(line, "asm sideeffect") {
			t.Errorf("asm lost observability: %s", line)
		}
		if strings.Contains(line, "imulq") {
			records++
			for _, constraint := range []string{"{rdi}", "{rsi}", "~{rax}", "~{flags}", "~{memory}"} {
				if !strings.Contains(line, constraint) {
					t.Errorf("record lost %s: %s", constraint, line)
				}
			}
		}
		if strings.Contains(line, "movl $$19") {
			unused++
		}
		if strings.Contains(line, "testq") {
			labels++
		}
	}
	if records == 0 || unused == 0 || labels == 0 {
		t.Fatalf("missing asm contract: records=%d unused=%d labels=%d\n%s", records, unused, labels, text)
	}
}

// TestAsmInliningAndLTO exercises authored Sec through the single native track,
// generic LLVM optimization and actual cross-unit full/ThinLTO. Native trace
// values detect deletion, merging, duplication or reordering even with discarded
// outputs. Local labels must remain unique after two calls are inlined.
// Rules: rules/platform/inline_assembly.md — §§ 113–117, 150, 158.6–158.7.
func TestAsmInliningAndLTO(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("executes linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("LLD required for full and ThinLTO")
	}
	source, stderr, status := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/platform/asm_lto/observable.sec", "--target", "linux-amd64", "-o", "-")
	if status != 0 {
		t.Fatalf("emit-llvm: %d %s", status, stderr)
	}
	assertObservableAsm(t, source)
	if !strings.Contains(source, `asm sideeffect "ud2"`) {
		t.Fatal("fixture did not retain the uncalled container before LTO")
	}
	// Keep the emitted Sec ABI wrapper, changing only its external name so a
	// separately compiled C translation unit can own the process entry.
	if strings.Count(source, "@main(") != 1 {
		t.Fatal("expected one Sec process entry wrapper")
	}
	source = strings.Replace(source, "@main(", "@sec_test_entry(", 1)
	dir := t.TempDir()
	input := filepath.Join(dir, "source.ll")
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, optimization := range []string{"-O0", "-O2", "-O3"} {
		for _, mode := range []string{"ordinary", "full", "thin"} {
			t.Run(optimization+"/"+mode, func(t *testing.T) {
				directory := t.TempDir()
				optimized := filepath.Join(directory, "optimized.ll")
				asmOptimizationCommand(t, clang, "-target", "x86_64-pc-linux-gnu", optimization, "-S", "-emit-llvm", input, "-o", optimized)
				data, err := os.ReadFile(optimized)
				if err != nil {
					t.Fatal(err)
				}
				assertObservableAsm(t, string(data))
				if optimization != "-O0" && strings.Count(string(data), "imulq") < 2 {
					t.Fatal("fixture did not exercise asm inlining")
				}
				object, driver, binary := filepath.Join(directory, "sec.o"), filepath.Join(directory, "driver.o"), filepath.Join(directory, "program")
				flags := []string{"-target", "x86_64-pc-linux-gnu", optimization}
				if mode != "ordinary" {
					flags = append(flags, "-flto="+mode)
				}
				asmOptimizationCommand(t, clang, append(append([]string{}, flags...), "-c", optimized, "-o", object)...)
				asmOptimizationCommand(t, clang, append(append([]string{}, flags...), "-c", "../../testdata/platform/asm_lto/driver.c", "-o", driver)...)
				link := append(append([]string{}, flags...), "-fuse-ld=lld", object, driver, "-o", binary)
				if mode != "ordinary" {
					link = append(link, "-Wl,--save-temps")
				}
				asmOptimizationCommand(t, clang, link...)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				output, err := exec.CommandContext(ctx, binary).CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 42 {
					t.Fatalf("native trace: %v\n%s", err, output)
				}
				// Inspect actual post-LTO IR as well as running the result.
				if mode != "ordinary" {
					files, err := filepath.Glob(filepath.Join(directory, "*.opt.bc"))
					if err != nil || len(files) == 0 {
						t.Fatalf("missing post-LTO optimizer evidence: %v", err)
					}
					var combined strings.Builder
					for index, file := range files {
						text := filepath.Join(directory, "post-"+string(rune('0'+index))+".ll")
						asmOptimizationCommand(t, clang, "-S", "-emit-llvm", file, "-o", text)
						data, err := os.ReadFile(text)
						if err != nil {
							t.Fatal(err)
						}
						combined.Write(data)
					}
					assertObservableAsm(t, combined.String())
					if strings.Contains(combined.String(), `asm sideeffect "ud2"`) {
						t.Fatal("unreachable asm container survived LTO")
					}
				}
			})
		}
	}
}

// TestAsmOptimizationCannotHideInvalidContext ensures later inlining/DCE is
// never used to excuse invalid source contracts, including in an uncalled
// container. A rejected request must preserve the previous valid artifact.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 13–14, 115, 123–124;
// rules/memory/unsafe.md — explicit unsafe operation context.
func TestAsmOptimizationCannotHideInvalidContext(t *testing.T) {
	for _, test := range []struct{ name, target, body, id string }{
		{"unsafe", "linux-amd64", `asm "nop"`, "S1241"},
		{"cpu", "linux-amd64", `unsafe { asm "popcntq %rax, %rax" }`, "S1337"},
		{"privilege", "linux-amd64", `unsafe { asm "cli" }`, "S1337"},
		{"architecture", "linux-arm64", `unsafe { asm { "nop" clobbers: rax } }`, "S1332"},
		{"return", "linux-amd64", `unsafe { asm "ret" }`, "S1334"},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			source, artifact := filepath.Join(directory, "main.sec"), filepath.Join(directory, "main.ll")
			// Public source declarations may be omitted from this executable,
			// but still undergo mandatory source validation before optimization.
			text := "module main\nfn Uncalled() void { " + test.body + " }\nfn main() int { return 42 }\n"
			if err := os.WriteFile(source, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			const previous = "previous successfully published artifact\n"
			if err := os.WriteFile(artifact, []byte(previous), 0600); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", test.target, "-o", artifact, "--diagnostic-format=json")
			if code != 3 {
				t.Fatalf("invalid context accepted: %d %s", code, stderr)
			}
			document := decodeOccurrenceDocument(t, stderr)
			if document.Summary.Errors != 1 || len(document.Occurrences) != 1 || document.Occurrences[0].ID == nil || *document.Occurrences[0].ID != test.id {
				t.Fatalf("wrong context rejection: %s", stderr)
			}
			data, err := os.ReadFile(artifact)
			if err != nil || string(data) != previous {
				t.Fatalf("invalid context replaced artifact: %v %q", err, data)
			}
		})
	}
}
