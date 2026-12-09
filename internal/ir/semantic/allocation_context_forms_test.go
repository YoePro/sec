package semantic

import (
	"strings"
	"testing"
)

// allocationContextFormsSource reaches a runtime string materialization
// through a method, a property getter and a defer body.
const allocationContextFormsSource = `module main

type Box struct { v: int, }

impl Box {
    fn Make(c: char) int {
        let t := "a" + c
        discard t
        return 1
    }
    property Made: int {
        get {
            let t := "a" + "b"
            let u := t + t
            discard u
            return 2
        }
    }
}

fn Direct(c: char) int {
    let t := "a" + c
    discard t
    return 3
}

fn ViaMethod(b: Box, c: char) int { return b.Make(c) }
fn ViaProperty(b: Box) int { return b.Made }
fn ViaDefer(c: char) int { discard c
    defer { discard Direct('a') }
    return 0
}
fn NoContext(c: char) int {
    defer {
        let x := c
        discard x
    }
    return 0
}
`

// Method calls, property accessor calls and defer bodies forward the
// caller's hidden allocation context: the accessor function itself takes the
// context (its requirement is looked up at its accessor declaration, not the
// shared property name), the accessor call passes it first, and a defer body
// receives it as its first, hidden region input, so the body's calls select
// it as a propagated context. A defer body that needs none receives none.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56–58, 77, 98–99;
// rules/compiler/semantic_ir.md — § 26; rules/control-flow/defer.md — §§ 9–11.
func TestAllocationContextReachesAccessorsAndDeferBodies(t *testing.T) {
	module, err := analyzedModule(t, allocationContextFormsSource, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	functions := map[string]*Function{}
	for _, fn := range module.Functions {
		functions[fn.Name] = fn
	}
	for _, name := range []string{"Box.Make", "Made.get", "ViaMethod", "ViaProperty", "ViaDefer", "Direct"} {
		fn := functions[name]
		if fn == nil || !fn.RequiresAllocationContext || len(fn.Parameters) == 0 || !fn.Parameters[0].HiddenAllocationContext {
			t.Fatalf("%s lacks its hidden allocation context:\n%s", name, Format(module))
		}
	}
	if functions["NoContext"] == nil || functions["NoContext"].RequiresAllocationContext {
		t.Fatal("NoContext requires an allocation context")
	}
	forwarded := func(name string, match func(Operation) bool) bool {
		var found bool
		var walk func(blocks []*Block)
		walk = func(blocks []*Block) {
			for _, block := range blocks {
				for _, op := range block.Operations {
					if match(op) && op.AllocationContext != nil && len(op.ArgumentActions) != 0 && op.ArgumentActions[0] == ArgumentAllocationContext {
						found = true
					}
					if op.Region != nil {
						walk(op.Region.Blocks)
					}
				}
			}
		}
		walk(functions[name].Blocks)
		return found
	}
	if !forwarded("ViaProperty", func(op Operation) bool { return op.Kind == OpDirectCall && op.Property != nil }) {
		t.Fatal("property read does not forward the context")
	}
	if !forwarded("ViaMethod", func(op Operation) bool { return op.Kind == OpDirectCall }) {
		t.Fatal("method call does not forward the context")
	}
	if !forwarded("ViaDefer", func(op Operation) bool {
		return op.Kind == OpDirectCall && strings.Contains(string(op.Callee), "Direct")
	}) {
		t.Fatal("defer body does not forward the context")
	}
	for _, name := range []string{"ViaDefer", "NoContext"} {
		for _, block := range functions[name].Blocks {
			for _, op := range block.Operations {
				if op.Kind != OpCleanupDeferRegister {
					continue
				}
				context := len(op.Operands) != 0 && typeHasKind(module.Types, valueTypeOf(functions[name], op.Operands[0]), TypeAllocationContext)
				if context != (name == "ViaDefer") {
					t.Fatalf("%s: defer region context input %v", name, context)
				}
			}
		}
	}

	// A defer region context input without an origin is rejected.
	for _, block := range functions["ViaDefer"].Blocks {
		for index, op := range block.Operations {
			if op.Kind == OpCleanupDeferRegister {
				saved := op.Operands[0]
				block.Operations[index].Operands[0] = 999999
				if Verify(module) == nil {
					t.Fatal("defer context input without an origin accepted")
				}
				block.Operations[index].Operands[0] = saved
			}
		}
	}
}

func valueTypeOf(fn *Function, id ValueID) TypeID {
	for _, parameter := range fn.Parameters {
		if parameter.Value.ID == id {
			return parameter.Value.Type
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				if result.ID == id {
					return result.Type
				}
			}
		}
	}
	return 0
}
