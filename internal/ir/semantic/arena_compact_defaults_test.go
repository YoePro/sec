package semantic

import (
	"os"
	"strings"
	"testing"
)

// TestCompactArenaDefaultFactoryContracts rejects forged constructor markers,
// arbitrary callbacks, recursion, captured state, template copies and malformed
// ownership. The source-built module is verified before every mutation.
// Rules: rules/memory/arena.md §131(3)-(4),(15); default_values.md §§37,49,65B(3).
func TestCompactArenaDefaultFactoryContracts(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/lowering/package19_defaults/large.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*Module, *Operation, *Function)
	}{
		{"marker", func(_ *Module, _ *Operation, fn *Function) { fn.DefaultFactory = false }},
		{"unknown factory", func(_ *Module, op *Operation, _ *Function) { op.Callee = "missing" }},
		{"template operand", func(_ *Module, op *Operation, _ *Function) { op.Operands = []ValueID{999} }},
		{"not owned", func(_ *Module, op *Operation, _ *Function) { op.Results[0].Ownership = OwnershipImmediate }},
		{"allocating", func(_ *Module, _ *Operation, fn *Function) { fn.MayAllocate = "may-allocate" }},
		{"unsafe", func(_ *Module, _ *Operation, fn *Function) { fn.Unsafe = true }},
		{"parameters", func(m *Module, _ *Operation, fn *Function) {
			fn.Parameters = []Parameter{{Value: Value{ID: 99, Type: m.Types.InternArena(), Ownership: OwnershipOwned}}}
		}},
		{"context", func(_ *Module, _ *Operation, fn *Function) { fn.RequiresAllocationContext = true }},
		{"exported", func(_ *Module, _ *Operation, fn *Function) { fn.LinkName = "public_constructor" }},
		{"foreign", func(_ *Module, _ *Operation, fn *Function) { fn.ABI = "C" }},
		{"callback", func(_ *Module, _ *Operation, fn *Function) {
			fn.Blocks[0].Operations = append([]Operation{{Kind: OpDirectCall, Callee: "callback"}}, fn.Blocks[0].Operations...)
		}},
		{"recursive", func(_ *Module, _ *Operation, fn *Function) {
			fn.Blocks[0].Operations = append([]Operation{{Kind: OpArrayDefaultEach, Callee: fn.ID, ArrayElementType: fn.ReturnType}}, fn.Blocks[0].Operations...)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, err := hostedModule(t, string(data), 19)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			var op *Operation
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					for i := range block.Operations {
						if block.Operations[i].Kind == OpArrayDefaultEach {
							op = &block.Operations[i]
							break
						}
					}
					if op != nil {
						break
					}
				}
				if op != nil {
					break
				}
			}
			if op == nil {
				t.Fatal("no compact repeat")
			}
			var factory *Function
			for _, fn := range module.Functions {
				if fn.ID == op.Callee {
					factory = fn
				}
			}
			test.mutate(module, op, factory)
			if err := Verify(module); err == nil {
				t.Fatal("forged default factory accepted")
			}
		})
	}
	module, err := hostedModule(t, string(data), 19)
	if err != nil {
		t.Fatal(err)
	}
	first := Format(module)
	encoded, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if Format(restored) != first || strings.Count(first, "array.default-each") != 12 {
		t.Fatal("factory facts lost in transport")
	}
}
