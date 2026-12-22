package semantic

import "testing"

// Every concrete owner of a generic type gets its own specialized `free`, the
// plan names it, and a `free` nothing calls directly is still built because a
// reached plan demands it. An instance nested in another plan counts too.
// Rules: rules/memory/destruction.md — §§ 7, 15; rules/compiler/monomorphization.md — §§ 6, 9.3.
func TestGenericCustomFreePlansNameTheirSpecialization(t *testing.T) {
	module, err := analyzedModule(t, `module main
type Handle struct { id: int }
impl Handle { free { self.id = 0 } }
type Box[T] struct { item: T, count: int }
impl Box[T] { free { self.count = 0 } }
type Outer struct { inner: Box[bool] }
fn Use() void {
    let owned := Box[Handle] { item: Handle { id: 1 }, count: 1 }
    let outer := Outer { inner: Box[bool] { item: true, count: 2 } }
}
`, 17)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	functions := map[FunctionID]bool{}
	for _, function := range module.Functions {
		if functions[function.ID] {
			t.Fatalf("%s is built twice", function.ID)
		}
		functions[function.ID] = true
	}
	custom := map[FunctionID]bool{}
	for _, plan := range module.DestructionPlans {
		if !plan.CustomFree {
			continue
		}
		if !functions[plan.FreeFunction] {
			t.Fatalf("plan %s names %q, which is not built", plan.ID, plan.FreeFunction)
		}
		if custom[plan.FreeFunction] {
			t.Fatalf("two plans share %s", plan.FreeFunction)
		}
		custom[plan.FreeFunction] = true
	}
	if len(custom) != 3 {
		t.Fatalf("custom frees = %v, want Handle, Box[Handle] and Box[bool]", custom)
	}
}
