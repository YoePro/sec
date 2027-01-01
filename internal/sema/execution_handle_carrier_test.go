package sema

import (
	"os"
	"strings"
	"testing"
)

// Rules: rules/types/types.md §22.1; applied MD-166 correction §§2–3.
func TestExecutionHandleCarrierNominalAndGeneric(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/named_execution_handles/identity.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, failures := analyzeSourceWithAnalyzer(t, string(source))
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	for _, name := range []string{"Job", "Renamed", "Worker"} {
		typ := a.types[name]
		carrier, ok := executionHandleCarrier(typ)
		if !ok || carrier.TypeArgs[0].Name != "int" || typ.Name != name || CopyClassificationOf(typ) != CopyMoveOnly || !compilerKnownRequiresDestruction(typ) {
			t.Fatalf("%s: type=%+v carrier=%+v ok=%v", name, typ, carrier, ok)
		}
	}
	for _, name := range []string{"KeepGeneric", "KeepWorker", "KeepWrapped"} {
		typ := a.Functions()[name][0].Parameters[0].Type
		carrier, ok := executionHandleCarrier(typ)
		if !ok || carrier.TypeArgs[0].Name != "int" || CopyClassificationOf(typ) != CopyMoveOnly || !compilerKnownRequiresDestruction(typ) {
			t.Fatalf("%s: %+v %v", name, carrier, ok)
		}
	}
	if sameConcreteType(a.types["Job"], a.types["Renamed"]) {
		t.Fatal("nominal identities were merged")
	}
}

// Rules: applied MD-166 correction §2(2),(5)–(6); tasks.md §30; threads.md §34.
func TestNamedExecutionHandleRestrictions(t *testing.T) {
	prefix := `module main
 type Job Task[int]
 type Work Thread[int]
 `
	for _, test := range []struct{ name, source, fragment string }{
		{"task unresolved", `fn Run(-> job: Job) void { }`, "unresolved at scope exit"},
		{"thread unresolved", `fn Run(-> work: Work) void { }`, "unresolved at scope exit"},
		{"task copy", `fn Run(-> job: Job) void { let other := job
 join job
 join other }`, "copy"},
		{"thread copy", `fn Run(-> work: Work) void { let other := work
 join work
 join other }`, "copy"},
		{"task discard", `fn Run(-> job: Job) void { discard job }`, "discard"},
		{"thread discard", `fn Run(-> work: Work) void { discard work }`, "discard"},
		{"task double join", `fn Run(-> job: Job) void { join job
 join job }`, "already joined"},
		{"thread double join", `fn Run(-> work: Work) void { join work
 join work }`, "already joined"},
	} {
		t.Run(test.name, func(t *testing.T) {
			failures := analyzeSource(t, prefix+test.source)
			found := false
			for _, failure := range failures {
				found = found || strings.Contains(strings.ToLower(failure.Message), test.fragment)
			}
			if !found {
				t.Fatalf("missing %q: %+v", test.fragment, failures)
			}
		})
	}
	for _, source := range []string{
		`fn Run(-> job: Job) void { join job }`,
		`fn Finish(-> other: Job) void { join other }
  fn Run(-> job: Job) void { Finish(<-job) }`,
		`fn Finish(-> other: Work) void { join other }
  fn Run(-> work: Work) void { Finish(<-work) }`,
		`fn Run(-> work: Work) void { join work }`,
		`fn Run(-> job: Job) TaskOutcome[int] { return await job }`,
	} {
		if failures := analyzeSource(t, prefix+source); len(failures) != 0 {
			t.Fatal(source, failures)
		}
	}
}

// Rules: applied MD-166 correction §3(1); types.md §22.1.
func TestExecutionHandleCarrierRejectsUnresolvedOrImpostor(t *testing.T) {
	base := Type{Name: "Task", Kind: StructType, Intrinsic: true, TypeArgs: []Type{{Name: "int", Kind: IntType}}}
	cyclic := Type{Name: "Cycle", Kind: StructType, Named: true}
	cyclic.NamedBase = &cyclic
	for _, typ := range []Type{
		{Name: "Task", Kind: StructType, Named: true, Declared: true, Module: "user", TypeArgs: base.TypeArgs},
		{Name: "Job", Kind: StructType, Named: true, Declared: true},
		{Name: "Task", Kind: StructType, Intrinsic: true},
		{Kind: ReferenceType, Element: &base}, cyclic,
	} {
		if _, ok := executionHandleCarrier(typ); ok {
			t.Fatalf("non-owning/unresolved type accepted: %s", typ.Name)
		}
	}
}
