package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Every section of a structured asm means the same in the program as in the
// source, also after the optimizer has inlined its function: registers that the
// compiler chooses, symbols, the stack contract, memory ranges and noreturn.
// Rules: rules/platform/inline_assembly.md — §§ 158.1–158.8.
func TestAsmSectionsRun(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	const source = "../../testdata/platform/asm_sections.sec"
	status := func(err error) int {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 0
	}
	if code := status(runNativeProgram(t, source)); code != 42 {
		t.Fatalf("status %d, want 42 (another status names the failing case)", code)
	}
	directory := t.TempDir()
	module, program := filepath.Join(directory, "main.ll"), filepath.Join(directory, "main")
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", "linux-amd64", "-o", module); code != 0 {
		t.Fatal(stderr)
	}
	if output, err := exec.Command(clang, "-O2", "-Wno-override-module", module, "-o", program).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if code := status(exec.Command(program).Run()); code != 42 {
		t.Fatalf("optimized: status %d, want 42", code)
	}
}

// The ARM targets get the same contract in their own operands, and their
// assembler accepts it.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 158.2, 158.7.
func TestAsmSectionsForOtherTargets(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, test := range []struct {
		target string
		want   []string
	}{
		{"arm64", []string{"add ${0:x}, ${4:x}, #8", "lsl #12", "fadd ${2:d}", "fadd ${3:s}", "ldr x9, [${8:x}]", "ldr x9, [${9:x}, #0]", "sub sp, sp, #16", "bl ${0}", "adrp x9, ${1}"}},
		{"armv7", []string{"add ${0}, ${4}, #8", "vadd.f64 ${2:P}", "vadd.f32 ${3}, ${7}", "ldr r3, [${8}]", "bl ${0}", "ldr r3, =${1}"}},
	} {
		source := "../../testdata/platform/asm_sections_" + test.target + ".sec"
		module := filepath.Join(t.TempDir(), "main.ll")
		if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", "linux-"+test.target, "-o", module); code != 0 {
			t.Fatalf("%s: %s", test.target, stderr)
		}
		text, err := os.ReadFile(module)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range test.want {
			if !strings.Contains(string(text), want) {
				t.Errorf("%s: no %q in\n%s", test.target, want, text)
			}
		}
		llc, err := exec.LookPath("llc")
		if err != nil {
			continue
		}
		for _, model := range []string{"static", "pic"} {
			if output, err := exec.Command(llc, "-O2", "-relocation-model="+model, "-filetype=null", module).CombinedOutput(); err != nil {
				t.Errorf("%s %s: %v\n%s", test.target, model, err, output)
			}
		}
	}
}

// An error of the assembler is at its place in the source, also after aliases
// whose text has another length.
// Rules: rules/platform/inline_assembly.md — §§ 123, 127, 158.7.
func TestAsmAliasErrorsHaveSourcePlaces(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := filepath.Join(t.TempDir(), "main.sec")
	const text = `module main
fn F(value: int64) int64 {
    unsafe {
        asm {
            "movq {source}, {result}; addq {count}, {result}; movqq {source}, {result}\nnop; frob {count}"
            inputs: reg(source: value), imm(count: 12345)
            outputs: reg(result: int64)
            clobbers: flags
        }
        return result
    }
}
fn main() int { return int(F(1)) }
`
	if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", filepath.Join(filepath.Dir(source), "program"), "--target", "linux-amd64", "--diagnostic-format=json")
	document := decodeOccurrenceDocument(t, stderr)
	if code == 0 || len(document.Occurrences) != 2 {
		t.Fatalf("%d %s", code, stderr)
	}
	line := strings.Split(text, "\n")[4]
	for index, instruction := range []string{"movqq", "frob"} {
		start := document.Occurrences[index].Primary.Span.Start
		if *document.Occurrences[index].ID != "S1338" || start.Line != 5 || start.Column != strings.Index(line, instruction)+1 {
			t.Errorf("%s at %+v, want column %d", instruction, start, strings.Index(line, instruction)+1)
		}
	}
}

// The command line reports the contract errors of Sema and makes no artifact.
// Rules: rules/platform/inline_assembly.md — §§ 136, 158.8.
func TestAsmSectionErrorsCLI(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "program")
	_, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/platform/asm_sections_invalid.sec", "-o", artifact, "--target", "linux-amd64", "--diagnostic-format=json")
	var ids []string
	for _, occurrence := range decodeOccurrenceDocument(t, stderr).Occurrences {
		if occurrence.ID != nil && strings.HasPrefix(*occurrence.ID, "S13") {
			ids = append(ids, *occurrence.ID)
		}
	}
	if code == 0 || strings.Join(ids, " ") != "S1342 S1335 S1335 S1343 S1343 S1343" {
		t.Fatalf("%d %v\n%s", code, ids, stderr)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("invalid asm produced an artifact: %v", err)
	}
}
