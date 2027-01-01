package sema

import (
	"strings"
	"testing"
)

// allocationContextFormsSource reaches one ambient allocation (a runtime
// string concatenation) through every represented call form; Plain and
// NoContext reach none.
const allocationContextFormsSource = `module main

interface Named { fn Name() string }

interface Open { fn Name() string }

type Box struct { text: string, }

impl Box implements Named {
    init(text: string) {
        self.text = "<" + text
    }
    fn Name() string { return "n" + text }
    fn Plain() int { return 1 }
    property Label: string {
        get { return "l" + text }
    }
}

fn Join(s: string) string { return "x" + s }

fn ViaDirect(s: string) string { return Join(s) }
fn ViaMethod(b: Box) string { return b.Name() }
fn ViaProperty(b: Box) string { return b.Label }
fn ViaInit(s: string) Box { return new Box(s) }
fn ViaInterface(n: ref Named) string { return n.Name() }
fn Generic[T: Named](v: ref T) string { return v.Name() }
fn ViaGeneric(b: Box) string { return Generic(ref b) }
fn ViaLambda(s: string) string {
    let f := capture(s) fn() string { return "y" + s }
    return f()
}
fn ViaNamedValue(s: string) string {
    let f := Join
    return f(s)
}
fn ViaDefer(s: string) void {
    defer { discard Join(s) }
}
fn ViaOpenValue(f: fn(string) string, s: string) string { return f(s) }
fn ViaOpenInterface(n: ref Open) string { return n.Name() }
fn NoContext(b: Box) int { return b.Plain() }
fn ViaForeignPointer(f: c::fn(int32) int32) int32 {
    unsafe {
        if f is null { return 0 }
        return f(1)
    }
}
`

// The § 77 requirement is transitive through every call form: direct calls,
// methods, property accessors, init, interface dispatch (an edge to each
// known implementer), generic specializations, lambdas and named function values
// with flow-proven identities, and defer bodies. An open dispatch (a function
// value with an unknown target, an interface without a known implementer, a
// constrained-generic template) conservatively requires the context, owner
// decision 2026-12-08; a concrete specialization answers for itself, so its
// template's open constraint call does not leak into it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58, 77, 81;
// rules/memory/allocation.md — §§ 6(3)–(4), 31(2).
func TestAllocationContextPropagatesThroughCallForms(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, allocationContextFormsSource)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	requirements := analyzer.AllocationContextRequirements()
	for _, name := range []string{"ViaDirect", "ViaMethod", "ViaProperty", "ViaInit", "ViaInterface", "ViaGeneric", "ViaLambda", "ViaNamedValue", "ViaDefer", "ViaOpenValue", "ViaOpenInterface"} {
		if requirements[callGraphNodeIDByName(t, graph, name)] != AllocationContextRequired {
			t.Errorf("%s does not require the allocation context", name)
		}
	}
	// A C function pointer cannot receive a Sec context (§ 64), and its effects
	// stay unknown.
	for _, name := range []string{"NoContext", "ViaForeignPointer"} {
		if requirements[callGraphNodeIDByName(t, graph, name)] != AllocationContextNone {
			t.Errorf("%s requires an allocation context", name)
		}
	}
	if !graph.ArenaSummary(callGraphNodeIDByName(t, graph, "ViaForeignPointer")).AllocationUnknown {
		t.Error("a call through a C function pointer counts as allocation-free")
	}
	// Only the open sites carry OpenDispatch; interface dispatch stays open
	// (another module may implement Named) besides its edge to Box.Name.
	for _, node := range graph.Nodes() {
		open := false
		for _, site := range graph.arenaEffects[node.ID] {
			open = open || site.OpenDispatch
		}
		want := node.Name == "ViaOpenValue" || node.Name == "ViaOpenInterface" || node.Name == "ViaInterface" || node.Name == "Generic" && strings.HasPrefix(string(node.ID), "declaration|")
		if open != want {
			t.Errorf("%s (%s): open dispatch %v, want %v", node.Name, node.ID, open, want)
		}
	}
}

// A generic template whose only open dispatch is the unproven cleanup of a
// T parameter requires context as a template, but its concrete
// specialization does not, and RequiresAllocationContextOf answers per
// specialization.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 77, 81; rules/compiler/monomorphization.md — §§ 5.4, 12.5.
func TestAllocationContextOfSpecializationIgnoresTemplateOpenDispatch(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `module main

fn First[T](first: T, second: T) T { return first }

fn Use() int { return First[int](1, 2) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	requirements := analyzer.AllocationContextRequirements()
	template, specialization := false, false
	for _, node := range analyzer.CallGraph().Nodes() {
		if node.Name != "First" && !strings.HasPrefix(node.Name, "First[") {
			continue
		}
		if strings.HasPrefix(string(node.ID), "instantiation|") {
			specialization = requirements[node.ID] == AllocationContextRequired
		} else {
			template = requirements[node.ID] == AllocationContextRequired
		}
	}
	if !template || specialization {
		t.Fatalf("template requires %v, specialization requires %v", template, specialization)
	}
	if requirements[callGraphNodeIDByName(t, analyzer.CallGraph(), "Use")] != AllocationContextNone {
		t.Fatal("Use inherited the template's open dispatch")
	}
}
