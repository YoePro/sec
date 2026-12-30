package mlir

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// The plan's CPU decides which instructions the object may hold, and tuning
// alone never adds one.
// Rules: rules/platform/platform_model.md — §§ 6.2–6.4.
func TestObjectsUseThePlansCPU(t *testing.T) {
	toolchain := NewToolchain("")
	for _, tool := range []string{"mlir-translate", "llc"} {
		if _, err := toolchain.toolPath(tool); err != nil {
			t.Skip(tool, "unavailable")
		}
	}
	definition, _ := platformtarget.Find(platformtarget.Target{OS: "linux", Arch: "amd64"})
	directory := t.TempDir()
	input := filepath.Join(directory, "in.ll")
	source := "target triple = \"" + definition.LLVMTriple + "\"\ndeclare i64 @llvm.ctpop.i64(i64)\ndefine i64 @count(i64 %v) {\n  %n = call i64 @llvm.ctpop.i64(i64 %v)\n  ret i64 %n\n}\n"
	if err := os.WriteFile(input, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	// popcnt rax, rdi
	instruction := []byte{0xf3, 0x48, 0x0f, 0xb8, 0xc7}
	for _, test := range []struct {
		name      string
		selection platformtarget.CPUSelection
		uses      bool
	}{
		{"generic", platformtarget.CPUSelection{}, false},
		{"tuned", platformtarget.CPUSelection{Tune: "raptorlake"}, false},
		{"cpu", platformtarget.CPUSelection{CPU: "x86-64-v2"}, true},
		{"feature", platformtarget.CPUSelection{Enable: []string{"popcnt"}}, true},
		{"disabled", platformtarget.CPUSelection{CPU: "x86-64-v2", Disable: []string{"popcnt"}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cpu, err := definition.ResolveCPU(test.selection)
			if err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(directory, test.name+".o")
			if err := toolchain.CompileObject(input, output, definition.LLVMTriple, cpu.Codegen...); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, instruction) != test.uses {
				t.Errorf("popcnt used = %t with %v", !test.uses, cpu.Codegen)
			}
		})
	}
}
