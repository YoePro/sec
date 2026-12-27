package semantic

import (
	"strings"
	"testing"
)

// The generated shutdown function destroys each owned static once and has no
// other authority; a program without a command entry has none.
// Rules: rules/declarations/static.md — §§ 5A, 20; rules/compiler/initialization.md — § 33.
func TestStaticTeardownDestroysOwnedStaticsOnce(t *testing.T) {
	build := func(t *testing.T, teardown bool) *Module {
		t.Helper()
		program, a := sliceBoundaryInput(t, "semantic_ir/static_teardown.sec")
		module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 19, StaticTeardown: teardown})
		if err != nil {
			t.Fatal(err)
		}
		return module
	}
	find := func(module *Module) *Function {
		for _, fn := range module.Functions {
			if fn.StaticTeardown {
				return fn
			}
		}
		return nil
	}
	if fn := find(build(t, false)); fn != nil {
		t.Fatal("teardown built without being asked for")
	}
	module := build(t, true)
	fn := find(module)
	if fn == nil {
		t.Fatalf("no teardown: %s", Format(module))
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, op := range fn.Blocks[0].Operations {
		if op.Kind == OpPlaceStaticRoot {
			order = append(order, module.Statics[op.Static-1].Name)
		}
	}
	if got := strings.Join(order, " "); got != "main::Beta main::Count::Inner main::Zeta main::Alpha" {
		t.Errorf("order = %q", got)
	}
	for _, test := range []struct {
		name, want string
		change     func(*Module, *Function)
	}{
		{"twice", "twice", func(module *Module, fn *Function) {
			block := fn.Blocks[0]
			block.Operations = append(block.Operations[:2:2], block.Operations[1:]...)
		}},
		{"cause", "whole statics", func(module *Module, fn *Function) { fn.Blocks[0].Operations[1].Ownership.Cause = "cleanup" }},
		{"other work", "contains", func(module *Module, fn *Function) {
			truth := module.Types.Intern(Type{Kind: TypeBool})
			block := fn.Blocks[0]
			block.Operations = append([]Operation{{Kind: OpConstBool, Bool: new(bool), Results: []Value{{ID: 900, Type: truth, Ownership: OwnershipCompilerTemporary}}}}, block.Operations...)
		}},
		{"ordinary function", "static storage", func(module *Module, fn *Function) { fn.StaticTeardown = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			module := build(t, true)
			test.change(module, find(module))
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}
