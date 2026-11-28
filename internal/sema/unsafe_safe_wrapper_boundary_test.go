package sema

import (
	"strings"
	"testing"
)

// A safe wrapper that authorizes an unsafe operation internally is safe to
// call from safe code without unsafe, but the boundary erases neither the
// operation's caller obligations nor its trust provenance nor its effects: the
// introducing site keeps its registry obligations, the wrapper keeps its
// authorized unsafe call with its obligations, a safe caller's provenance
// path reaches the wrapper, and a panic-capable body inside the wrapper still
// contradicts a caller's @noPanic.
// Rules: rules/memory/unsafe.md — §§ 8, 12–14.
func TestSafeWrapperBoundaryPreservesObligationsTrustAndEffects(t *testing.T) {
	source := `module main

unsafe fn Leaf(pointer: RawPtr[byte]) byte {
    unsafe { return pointer.Read() }
}

fn Wrapper(pointer: RawPtr[byte]) byte {
    unsafe {
        if pointer is null {
            return 0
        }
        return Leaf(pointer)
    }
}

fn SafeCaller(pointer: RawPtr[byte]) byte {
    return Wrapper(pointer)
}

fn main() int {
    return 0
}
`
	a, issues := analyzeSourceWithAnalyzerRaw(t, source)
	assertSemaErrors(t, issues, nil)
	graph := a.CallGraph()
	id := func(name string) CallableID { return callGraphNodeIDByName(t, graph, name) }

	leaf := a.TrustProvenance(id("Leaf"))
	if !leaf.CallerFacingUnsafe || len(leaf.Direct) != 1 || len(leaf.Direct[0].Obligations) == 0 {
		t.Fatalf("the introducing RawPtr.Read lost its caller obligations: %+v", leaf)
	}
	wrapper := a.TrustProvenance(id("Wrapper"))
	if wrapper.CallerFacingUnsafe || !wrapper.DependsOnTrust() || len(wrapper.Direct) == 0 || len(wrapper.Direct[0].Obligations) == 0 {
		t.Fatalf("the safe wrapper lost its authorized unsafe call or its obligations: %+v", wrapper)
	}
	caller := a.TrustProvenance(id("SafeCaller"))
	if caller.CallerFacingUnsafe || !caller.DependsOnTrust() || len(caller.Direct) != 0 ||
		len(caller.Path) < 2 || caller.Path[0] != id("SafeCaller") || caller.Path[len(caller.Path)-1] != id("Wrapper") {
		t.Fatalf("the safe caller erased its trust provenance through Wrapper: %+v", caller)
	}

	panicking := `module main

fn Wrapper(values: int[3], index: int) int {
    unsafe {
        return values[index]
    }
}

@noPanic
fn Caller(values: int[3], index: int) int {
    return Wrapper(values, index)
}

fn main() int {
    return 0
}
`
	errs := analyzeSourceRaw(t, panicking)
	found := false
	for _, err := range errs {
		if strings.Contains(err.Message, "Caller does not satisfy @noPanic") {
			found = true
		}
	}
	if !found {
		t.Fatalf("an unsafe block in a safe wrapper suppressed a panic effect: %v", errs)
	}
}
