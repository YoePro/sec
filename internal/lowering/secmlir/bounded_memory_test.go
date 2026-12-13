package secmlir

import (
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/platform/target"
)

// TestStrictBoundedMemoryEmission exercises a closed proof after serialization
// and checks that missing effects, mismatched plans and foreign calls stop
// emission even when a caller is marked allocation-free.
// Rules: rules/memory/arena.md §114A(1)-(2),(5),(11); P19 §131.
func TestStrictBoundedMemoryEmission(t *testing.T) {
	platform, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := platform.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: "variant.test.allocation"}
	module, err := buildPackage19TargetSource(t, "module main\nfn Value(input: int) int { return input }\nfn main() int { return Value(42) }\n", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	module.BoundedMemory = plan.BoundedMemory
	data, err := semantic.Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	module, err = semantic.Deserialize(data)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := Emit(module, plan); err != nil || !strings.Contains(string(out), "sec.call") {
		t.Fatalf("closed proof: %v\n%s", err, out)
	}

	for _, test := range []struct {
		name, want string
		mutate     func()
	}{
		{"missing-effect", "lacks a resolved allocation-free effect", func() { module.Functions[0].MayAllocate = "" }},
		{"allocating-effect", "may-allocate", func() { module.Functions[0].MayAllocate = "may-allocate" }},
		{"unknown-effect", "unknown", func() { module.Functions[0].MayAllocate = "unknown" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			saved := module.Functions[0].MayAllocate
			defer func() { module.Functions[0].MayAllocate = saved }()
			test.mutate()
			if out, err := Emit(module, plan); err == nil || !strings.Contains(err.Error(), test.want) || len(out) != 0 {
				t.Fatalf("emission with open effect: %v\n%s", err, out)
			}
		})
	}
	foreign := representativeModule(t)
	foreign.BoundedMemory = plan.BoundedMemory
	for _, fn := range foreign.Functions {
		if !fn.Extern {
			fn.MayAllocate = "allocation-free"
		}
	}
	if out, err := Emit(foreign, plan); err == nil || !strings.Contains(err.Error(), "unverified module or foreign boundary") || len(out) != 0 {
		t.Fatalf("foreign effect bypassed verification: %v\n%s", err, out)
	}
	arena, err := buildPackage19TargetSource(t, `module main
fn main() int {
    let mut buffer: byte[16]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    arena.Release()
    return 0
}
`, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	arena.BoundedMemory = plan.BoundedMemory
	if out, err := Emit(arena, plan); err == nil || !strings.Contains(err.Error(), "Arena or allocation-context state requires a capacity proof") || len(out) != 0 {
		t.Fatalf("zero payload with Arena state bypassed verification: %v\n%s", err, out)
	}
	permissive := plan
	permissive.BoundedMemory = layout.BoundedMemoryFacts{}
	if out, err := Emit(module, permissive); err == nil || !strings.Contains(err.Error(), "do not match the selected plan") || len(out) != 0 {
		t.Fatalf("strict module emitted with permissive plan: %v\n%s", err, out)
	}
}
