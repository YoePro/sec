package sema

import (
	"strings"
	"testing"
)

// TestInterfaceRequirementNamesCoreError checks that a core error type means the
// same in a requirement and in the method that implements it.
// Rules: rules/declarations/interfaces.md — § 6.
func TestInterfaceRequirementNamesCoreError(t *testing.T) {
	if errors := analyzeSourceRaw(t, `module main
interface Maker {
    fn May(ok: bool) Result[int, ArithmeticError]
}
type M struct { x: int }
impl M implements Maker {
    fn May(ok: bool) Result[int, ArithmeticError] {
        if ok { return Ok(self.x) }
        return Err(ArithmeticError.Overflow)
    }
}
`); len(errors) != 0 {
		t.Fatal(errors)
	}
}

// TestInterfaceDispatchLeavesStaticRequirementsOut checks what has a slot and
// that a generic instance states its own argument.
// Rules: rules/declarations/interfaces.md — §§ 7.2(3)–(4), 9.
func TestInterfaceDispatchLeavesStaticRequirementsOut(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `module main
interface Source[T] {
    static fn Kind() int
    fn Same(other: Self) bool
    fn Get() T
    fn Get(at: int) T
}
fn Read(from: ref Source[string]) string { return from.Get() }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	view := analyzer.functions["Read"][0].Parameters[0].Type
	dispatch, ok := analyzer.InterfaceDispatchOf(view)
	if !ok || len(dispatch.Slots) != 2 {
		t.Fatalf("dispatch %v %+v", ok, dispatch.Slots)
	}
	for index, slot := range dispatch.Slots {
		if slot.Name != "Get" || slot.Requirement.ReturnType.Kind != StringType || len(slot.Requirement.Parameters) != index {
			t.Fatalf("slot %d: %+v", index, slot)
		}
	}
}

// TestInterfaceViewRefusals covers what a view never gives: members without a
// slot, authority its reference lacks, a child interface, a borrow that
// overlaps another one and a view that outlives its object.
// Rules: rules/declarations/interfaces.md — §§ 3.4, 7.1, 7.2(3), (7);
// rules/corrections/applied/md057-interface-iterator-parameters-correction-20261017.md — § 8.8.
func TestInterfaceViewRefusals(t *testing.T) {
	const prelude = `module main
interface Root { fn R() int }
interface A implements Root {
    static fn Kind() int
    fn Same(other: Self) bool
    mut fn Up(with: ref Root) void
    property V: int { get
        set value }
}
type T struct { x: int }
impl T implements A {
    static fn Kind() int { return 1 }
    fn R() int { return 1 }
    fn Same(other: T) bool { return other.x == self.x }
    fn Up(with: ref Root) void { self.x += with.R() }
    property V: int {
        get { return self.x }
        set value { self.x = value }
    }
}
fn child(a: ref A) int { return a.V }
fn change(a: ref mut A) void { a.V = 2 }
fn keep(a: ref A) ref A { return a }
fn both(a: ref mut A, b: ref Root) void { a.Up(b) }
`
	for name, test := range map[string]struct{ body, want string }{
		"view and parent":   {"fn use(a: ref mut A) int { change(a)\n return child(a) + a.R() }", ""},
		"static member":     {"fn use(a: ref A) int { return a.Kind() }", "static member Kind"},
		"member with Self":  {"fn use(a: ref A, t: T) bool { return a.Same(t) }", "must be Self"},
		"setter, shared":    {"fn use(a: ref A) void { a.V = 2 }", "cannot assign to immutable place a.V"},
		"mut fn, shared":    {"fn use(a: ref A, b: ref Root) void { a.Up(b) }", "requires mutable receiver"},
		"downcast":          {"fn use(a: ref Root) int { return child(a) }", "must be ref A, got ref Root"},
		"added authority":   {"fn use(a: ref A) void { change(a) }", "must be ref mut A, got ref A"},
		"overlapping views": {"fn use() void { let mut t := T{x: 1}\n both(ref mut t, ref t) }", "overlaps mutable borrow"},
		"escaping view":     {"fn use() ref A { let t := T{x: 1}\n return keep(ref t) }", "cannot return reference to local variable t"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, prelude+test.body+"\n")
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				return
			}
			found := false
			for _, err := range errors {
				found = found || strings.Contains(err.Error(), test.want)
			}
			if !found {
				t.Fatalf("got %v, want %q", errors, test.want)
			}
		})
	}
}

// TestInterfaceViewAccessorTargets checks that accessors and Next reached
// through a view keep an open contract beside every known implementation, and
// that a specialization of a constraint calls its one concrete method.
// Rules: rules/analysis/call_graph.md — §§ 20, 49; rules/declarations/interfaces.md — § 7.2(6).
func TestInterfaceViewAccessorTargets(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `module main
interface Level {
    fn Id() int
    property Value: int { get }
}
type A struct { x: int }
type B struct { y: int }
impl A implements Level, Iterator[int] {
    fn Id() int { return 1 }
    fn Next() Option[int] { return None }
    property Value: int { get { return self.x } }
}
impl B implements Level {
    fn Id() int { return 2 }
    property Value: int { get { return self.y } }
}
fn Accessor(level: ref Level) int { return level.Value }
fn Method(level: ref Level) int { return level.Id() }
fn Loop(items: ref mut Iterator[int]) void { for _ in items { } }
fn Bound[T: Level](level: ref T) int { return level.Id() }
fn Use(a: ref A) int { return Bound(a) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	for name, targets := range map[string]int{"Accessor": 2, "Method": 2, "Loop": 1} {
		calls := graph.Outgoing(callGraphNodeIDByName(t, graph, name))
		if len(calls) != 1 || calls[0].Dispatch != CallDispatchInterface || !calls[0].TargetSet.HasOpenContract || calls[0].TargetSet.IsClosed || len(calls[0].TargetSet.KnownTargets) != targets {
			t.Errorf("%s: %+v", name, calls)
		}
	}
	concrete := false
	for _, node := range graph.Nodes() {
		for _, call := range graph.Outgoing(node.ID) {
			if len(call.Targets) != 1 {
				continue
			}
			target, _ := graph.Node(call.Targets[0])
			concrete = concrete || strings.HasPrefix(node.Name, "Bound") && call.Dispatch != CallDispatchInterface && target.ImplTarget == "A" && !call.TargetSet.HasOpenContract
		}
	}
	if !concrete {
		t.Error("the specialization of a constraint does not call the concrete method")
	}
}
