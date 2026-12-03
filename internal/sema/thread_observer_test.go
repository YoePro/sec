package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The result parameter identifies the observed thread's T, not an owned T
// payload. Copies and discard cannot duplicate or inherit lifecycle duties.
// Rules: rules/concurrency/threads.md §§40–42; rules/control-flow/discard.md — recursive discardability.
func TestThreadObserverNonOwning(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/thread_observer_metadata_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
}

// Observers come only from an owner; an empty struct is not runtime metadata.
// Rules: rules/concurrency/threads.md §§40–42; rules/types/default_values.md — compiler-known defaults.
func TestThreadObserverCannotBeFabricated(t *testing.T) {
	for _, expression := range []string{"ThreadObserver[int] {}", "ThreadObserver[int]()"} {
		t.Run(expression, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\nfn Invalid() void { let observer := "+expression+"\n discard observer }\n")
			if len(errors) != 1 || errors[0].ID != diagnostics.ThreadObserverInvalidOperation || errors[0].Help == "" {
				t.Fatal(errors)
			}
		})
	}
}

// Ending or moving an owner does not invalidate its copied metadata observer.
// Observation must also remain insufficient to resolve the owner itself.
// Rules: rules/concurrency/threads.md §§39–42,44.
func TestThreadObserverOwnerIndependence(t *testing.T) {
	for _, resolve := range []string{"join moved", "detach moved"} {
		source := `module main
 fn Work() void {}
 fn Run() Result[ThreadObserver[void], ThreadSpawnError] {
     let worker := try spawn thread Work()
     let observer := worker.Observe()
     let copy := observer
     let moved :<- worker
     ` + resolve + `
     let status: ThreadStatus := observer.Status
     discard status
     discard copy
     return Ok(observer)
 }
 `
		if errors := analyzeSourceRaw(t, source); len(errors) != 0 {
			t.Fatal(resolve, errors)
		}
	}
	errors := analyzeSourceRaw(t, `module main
 fn Work() void {}
 fn Unresolved() void {
     let worker := try spawn thread Work() { Err(_) => { return } }
     let observer := worker.Observe()
     discard observer
 }
 `)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "unresolved") {
		t.Fatal(errors)
	}
}

// The phantom result argument cannot import open-error or nested lifecycle
// payload destruction requirements, even when held inside an ordinary struct.
// Rules: rules/concurrency/threads.md §§40(3),42(3);
// rules/control-flow/discard.md — recursive discardability.
func TestThreadObserverPhantomError(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
 type BusyError union error { Busy(Thread[void]) }
 type Wrapper struct { metadata: ThreadObserver[error] }
 fn Drop(observer: ThreadObserver[error], wrapped: Wrapper) void {
     discard observer
     discard wrapped
 }
 `)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
}

// Metadata remains read-only and cannot expose owner-only operations. All new
// observer errors use a mandatory registered diagnostic and actionable help.
// Rules: rules/concurrency/threads.md §§40–43; rules/errors/diagnostics.md §24.
func TestThreadObserverRestrictions(t *testing.T) {
	for _, expression := range []string{
		"observer.Value", "observer.Panic", "observer.Termination",
		"observer.Start()", "observer.RequestCancel()", "observer.Observe()",
		"observer.ID = observer.ID", "observer.Name = observer.Name", "observer.Status = observer.Status",
		"observer.Platform = observer.Platform",
	} {
		t.Run(expression, func(t *testing.T) {
			statement := "discard " + expression
			if strings.Contains(expression, " = ") {
				statement = expression
			}
			errors := analyzeSourceRaw(t, "module main\nfn Invalid(observer: ThreadObserver[int]) void {\n"+statement+"\n}\n")
			if len(errors) != 1 || errors[0].ID != diagnostics.ThreadObserverInvalidOperation || errors[0].Help == "" || errors[0].Line != 3 {
				t.Fatal(errors)
			}
		})
	}
	def, ok := diagnostics.Lookup(diagnostics.ThreadObserverInvalidOperation)
	if !ok || !def.Mandatory || def.Name != "thread.observer-invalid-operation" {
		t.Fatal(def)
	}
}

// Platform is declared by the selected target, not a fabricated universal
// struct; until that producer exists, report its precise implementation boundary.
// Rules: rules/concurrency/threads.md §§32,40(4); rules/compiler/compiler_pipeline.md §32.
func TestThreadObserverPlatformBoundary(t *testing.T) {
	errors := analyzeSourceRaw(t, "module main\nfn Read(observer: ThreadObserver[int]) void { discard observer.Platform }\n")
	if len(errors) != 1 || errors[0].ID != diagnostics.CompilerCapabilityUnavailable || !strings.Contains(errors[0].Message, "ThreadObserver.Platform target declaration") || errors[0].Help == "" {
		t.Fatal(errors)
	}
}

// Canonical identity is required for the metadata-only exception. An ordinary
// owner with the same spelling must not lose the obligation of its carried T.
// Rules: rules/concurrency/threads.md §40; rules/types/types.md — nominal identity.
func TestThreadObserverIdentityAndTraits(t *testing.T) {
	owner := builtinType("Thread")
	owner.TypeArgs = []Type{builtinType("void")}
	observer := builtinType("ThreadObserver")
	observer.TypeArgs = []Type{owner}
	if !isThreadObserverType(observer) || !implicitlyCopyable(observer) || !isDiscardableType(observer) || IsDefaultable(observer) {
		t.Fatal(observer)
	}
	ordinary := observer
	ordinary.Intrinsic = false
	if isThreadObserverType(ordinary) || isDiscardableType(ordinary) {
		t.Fatal("ordinary carried owner lost its obligation")
	}
	integer := builtinType("int")
	reference := Type{Name: "ref int", Kind: ReferenceType, Element: &integer}
	observer.TypeArgs = []Type{reference}
	if typeContainsReference(observer, map[string]bool{}) {
		t.Fatal("observer inherited a result-payload borrow")
	}
	borrowed := Type{Name: "ref ThreadObserver[ref int]", Kind: ReferenceType, Element: &observer}
	if !typeContainsReference(borrowed, map[string]bool{}) {
		t.Fatal("lost the borrow of the observer itself")
	}
}

// Observer cleanup cannot acquire the observed result type's free/effect graph.
// Rules: rules/concurrency/threads.md §§41(4),42(3);
// rules/memory/destruction.md §3.
func TestThreadObserverDoesNotDestroyPayload(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzerRaw(t, `module main
type Resource struct {}
impl Resource { free {} }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	resource := a.Types()["Resource"]
	if len(a.destructionBodies(resource)) == 0 {
		t.Fatal("positive control lost Resource.free")
	}
	observer := builtinType("ThreadObserver")
	observer.TypeArgs = []Type{resource}
	if bodies := a.destructionBodies(observer); len(bodies) != 0 {
		t.Fatal("observer inherited result cleanup", bodies)
	}
	plans := ResolveDestructionPlans(observer)
	for _, plan := range plans.Plans {
		if len(plan.Fields) != 0 || len(plan.Variants) != 0 || plan.Element != "" {
			t.Fatal("observer retained payload destruction", plan)
		}
	}
}
