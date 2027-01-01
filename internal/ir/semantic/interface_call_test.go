package semantic

import (
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestInterfaceCallSelectionBecomesASlotCall checks that every selected
// requirement becomes a call of its own slot declaration, never of a method.
// Rules: rules/declarations/interfaces.md — §§ 6, 7.2(3)–(6);
// rules/compiler/semantic_ir.md — § 63(2), (6).
func TestInterfaceCallSelectionBecomesASlotCall(t *testing.T) {
	path := "../../../testdata/sema/interface_calls/selected.sec"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(data), path)).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	if errors := analyzer.Analyze(parsed.Program); len(errors) > 0 {
		t.Fatal(errors)
	}
	calls := map[string]FunctionID{}
	for _, stmt := range parsed.Program.Statements {
		fn, ok := stmt.(*ast.FunctionDeclaration)
		if !ok || fn.Name.Value != "Integer" && fn.Name.Value != "Text" && fn.Name.Value != "Named" && fn.Name.Value != "Arity" && fn.Name.Value != "GenericInteger" && fn.Name.Value != "InheritedGeneric" {
			continue
		}
		call := fn.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.CallExpression)
		target, _ := analyzer.ResolvedCallTarget(call)
		owner, _ := analyzer.TypeOf(call.Callee.(*ast.MemberExpression).Object)
		b := &builder{analyzer: analyzer, maxPackage: 19, module: &Module{Types: NewTypeTable()},
			definedEnums: map[TypeID]bool{}, definedUnions: map[TypeID]bool{}, definedStructs: map[TypeID]bool{}}
		fb := functionBuilder{owner: b}
		slot, _, err := fb.interfaceSlotCall(owner, sema.InterfaceSlotMethod, target.Function, call.Token)
		if err != nil {
			t.Fatal(fn.Name.Value, err)
		}
		if slot.InterfaceSlot == nil || len(slot.Blocks) != 0 || !slot.RequiresAllocationContext || len(slot.Parameters) != len(call.Arguments)+2 {
			t.Fatalf("%s: slot declaration %+v", fn.Name.Value, slot)
		}
		calls[fn.Name.Value] = slot.ID
	}
	seen := map[FunctionID]string{}
	for name, id := range calls {
		if previous, shared := seen[id]; shared {
			t.Fatalf("%s and %s select one slot %s", name, previous, id)
		}
		seen[id] = name
	}
	if len(calls) != 6 {
		t.Fatal("interface call fixtures", calls)
	}
}
