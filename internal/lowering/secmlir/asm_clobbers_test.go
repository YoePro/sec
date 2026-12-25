package secmlir

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
)

// TestAsmExplicitClobbers follows source contracts through Sema, Semantic IR
// and schema-20 emission. Ordinary instructions never gain syscall defaults,
// output registers or other undeclared resources in their clobber list.
// Rules: rules/platform/inline_assembly.md §§37–40; compiler/semantic_ir.md §10.
func TestAsmExplicitClobbers(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/platform/asm_explicit_clobbers.sec")
	if err != nil {
		t.Fatal(err)
	}
	// These are independent source expectations, not reconstructed from the AST.
	want := map[string][]string{
		"StringNop":        nil,
		"ParenthesizedNop": nil,
		"OutputOnly":       nil,
		"OneClobber":       {"rcx"},
		"ExplicitSet":      {"r11", "memory", "rcx", "flags"},
	}
	for _, osName := range []string{"linux", "macos", "windows"} {
		t.Run(osName, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), osName, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, function := range module.Functions {
				for _, block := range function.Blocks {
					for _, operation := range block.Operations {
						if operation.Kind != semantic.OpInlineAsm {
							continue
						}
						expected, ok := want[function.Name]
						if !ok || seen[function.Name] || operation.InlineAsm == nil {
							t.Fatalf("unexpected/duplicate asm in %s", function.Name)
						}
						seen[function.Name] = true
						if !reflect.DeepEqual(operation.InlineAsm.Clobbers, expected) {
							t.Fatalf("%s: clobbers %q, want %q", function.Name, operation.InlineAsm.Clobbers, expected)
						}
					}
				}
			}
			if len(seen) != len(want) {
				t.Fatalf("asm operations found: %v", seen)
			}
			definition, _ := target.Find(target.Target{OS: osName, Arch: "amd64"})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			data, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 20})
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			for _, check := range []struct {
				fragment string
				count    int
			}{
				{`clobbers = []`, 3},
				{`clobbers = ["rcx"]`, 1},
				{`clobbers = ["r11", "memory", "rcx", "flags"]`, 1},
			} {
				if strings.Count(text, check.fragment) != check.count {
					t.Fatalf("want %d occurrences of %s:\n%s", check.count, check.fragment, text)
				}
			}
		})
	}
}
