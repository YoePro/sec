package secmlir

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
)

// TestAsmLocalFormsEmission retains real assembly, decoded newlines, numeric
// labels and local alignment without fabricating output values or CFG edges.
// Rules: rules/platform/inline_assembly.md §§3,11,30,42,64–66,87–88.
func TestAsmLocalFormsEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/platform/asm_local_forms.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage19TargetSource(t, string(source), "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ inputs, outputs, clobbers int }{
		"InstructionOnly": {0, 0, 0}, "InputOnly": {1, 0, 0},
		"ClobberOnly": {0, 0, 1}, "AfterAsm": {0, 0, 0}, "LocalLoop": {1, 1, 1},
	}
	seen := map[string]bool{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind != semantic.OpInlineAsm {
					continue
				}
				counts, ok := want[fn.Name]
				if !ok || seen[fn.Name] || op.InlineAsm == nil {
					t.Fatalf("unexpected asm in %s", fn.Name)
				}
				seen[fn.Name] = true
				if len(op.Operands) != counts.inputs || len(op.Results) != counts.outputs ||
					len(op.InlineAsm.Clobbers) != counts.clobbers || len(op.Successors) != 0 {
					t.Fatalf("%s: fabricated operand, output, clobber or Sec CFG edge: %+v", fn.Name, op)
				}
				if fn.Name == "LocalLoop" && op.InlineAsm.Template != "movq %rdi, %rax\n1:\ntestq %rax, %rax\njz 2f\ndecq %rax\njmp 1b\n.p2align 2\n2:" {
					t.Fatalf("assembly text changed: %q", op.InlineAsm.Template)
				}
			}
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("asm operations: %v", seen)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	data, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 20})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Count(text, `"sec.asm"`) != 5 || strings.Count(text, `outputs = []`) != 4 {
		t.Fatalf("lost asm or invented output:\n%s", text)
	}
}
