package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// assertAsmCPURequirements checks the function containing the machine operation,
// not an unrelated attribute elsewhere in the module. LLVM must see the selected
// CPU requirement on that exact function when deciding cross-unit inlining.
// Rules: rules/platform/inline_assembly.md — §§ 111, 115;
// rules/platform/platform_model.md — § 6.
func assertAsmCPURequirements(t *testing.T, text string) {
	t.Helper()
	functions := regexp.MustCompile(`(?ms)^define[^\n]*\{\n(.*?)^}`).FindAllString(text, -1)
	found := 0
	for _, function := range functions {
		if !strings.Contains(function, "popcntq") {
			continue
		}
		found++
		header := strings.SplitN(function, "\n", 2)[0]
		group := regexp.MustCompile(`#([0-9]+)`).FindStringSubmatch(header)
		if len(group) != 2 {
			t.Fatalf("asm function lost CPU attribute group: %s", header)
		}
		attributes := regexp.MustCompile(`(?m)^attributes #` + group[1] + ` = \{[^\n]*\}`).FindString(text)
		if !strings.Contains(attributes, `"target-cpu"="x86-64-v2"`) {
			t.Fatalf("asm function lost selected CPU: %s\n%s", header, attributes)
		}
	}
	if found == 0 {
		t.Fatal("CPU-dependent asm disappeared")
	}
}

// TestAsmLTOCarriesSelectedCPU checks a feature-requiring Sec module linked
// against a generic separately compiled C caller. It only inspects target code:
// execution must not assume the compiler host supports the selected CPU.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 110–117;
// rules/platform/platform_model.md — §§ 6, 8–9.
func TestAsmLTOCarriesSelectedCPU(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("requires linux/amd64 link environment")
	}
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("LLD required")
	}
	source, stderr, status := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/platform/asm_lto/cpu.sec", "--target", "linux-amd64", "--cpu", "x86-64-v2", "-o", "-")
	if status != 0 {
		t.Fatalf("emit-llvm: %d %s", status, stderr)
	}
	assertAsmCPURequirements(t, source)
	source = strings.Replace(source, "@main(", "@sec_test_entry(", 1)
	directory := t.TempDir()
	input := filepath.Join(directory, "source.ll")
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"full", "thin"} {
		t.Run(mode, func(t *testing.T) {
			directory := t.TempDir()
			object, driver := filepath.Join(directory, "sec.o"), filepath.Join(directory, "driver.o")
			flags := []string{"-target", "x86_64-pc-linux-gnu", "-O2", "-flto=" + mode}
			// No -mcpu on these commands: the LLVM artifact itself must retain
			// the selected Sec plan, independently of the link driver's CPU.
			asmOptimizationCommand(t, clang, append(append([]string{}, flags...), "-c", input, "-o", object)...)
			asmOptimizationCommand(t, clang, append(append([]string{}, flags...), "-march=x86-64", "-c", "../../testdata/platform/asm_lto/driver.c", "-o", driver)...)
			binary := filepath.Join(directory, "program-"+mode)
			asmOptimizationCommand(t, clang, append(append([]string{}, flags...), "-fuse-ld=lld", object, driver, "-Wl,--save-temps", "-o", binary)...)
			files, err := filepath.Glob(filepath.Join(directory, "*.opt.bc"))
			if err != nil || len(files) == 0 {
				t.Fatalf("missing post-LTO evidence: %v", err)
			}
			checked := false
			for _, file := range files {
				text := file + ".ll"
				asmOptimizationCommand(t, clang, "-S", "-emit-llvm", file, "-o", text)
				data, err := os.ReadFile(text)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "popcntq") {
					checked = true
					assertAsmCPURequirements(t, string(data))
				}
			}
			if !checked {
				t.Fatal("LTO discarded the required asm")
			}
		})
	}
}
