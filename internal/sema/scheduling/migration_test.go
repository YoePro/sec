package scheduling

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"sec/internal/lexer"
)

// Model tests use synthetic producer facts; none qualify any real scheduler.
// Restrictions dominate permission, while missing facts never establish either
// migration permission or a non-migrating execution proof.
// Rules: rules/concurrency/scheduling.md §§16–19,42–43,47–50.
func TestMigrationPermissionAndRestrictions(t *testing.T) {
	for _, policy := range []State{Unknown, Permitted, Forbidden} {
		for _, point := range []bool{false, true} {
			for _, kind := range []RestrictionKind{"", ThreadBoundReference, ThreadAttachment, ExecutionAffineCapability} {
				permission := Permission{State: policy, Provenance: "synthetic runtime policy", Reason: "synthetic non-migrating policy"}
				var restrictions []Restriction
				if kind != "" {
					restrictions = []Restriction{{Kind: kind, Identity: "owner-produced:17", Reason: "physical identity required", Provenance: "synthetic liveness proof"}}
				}
				got, err := Resolve(point, permission, Requirements{Complete: true, Provenance: "synthetic complete liveness", Restrictions: restrictions})
				if err != nil {
					t.Fatal(err)
				}
				want := Unknown
				if !point {
					want = NotSchedulingPoint
				} else if policy == Forbidden || kind != "" {
					want = Forbidden
				} else if policy == Permitted {
					want = Permitted
				}
				if got.State() != want || got.Permission() != permission || !reflect.DeepEqual(got.Restrictions(), restrictions) {
					t.Fatalf("policy=%s point=%t kind=%s: %s %v", policy, point, kind, got.State(), got.Restrictions())
				}
			}
		}
	}
	if (Resolution{}).State() != Unknown || (Resolution{}).Permission().State != Unknown {
		t.Fatal("zero value claims evidence")
	}
	for _, point := range []bool{false, true} {
		got := Unresolved(point)
		if got.Permission().State != Unknown || len(got.Restrictions()) != 0 || point && got.State() != Unknown || !point && got.State() != NotSchedulingPoint {
			t.Fatal(got)
		}
	}
}

// Malformed/unqualified inputs publish no partial positive resolution, including
// when the operation is not a task scheduling point and an error is ignored.
// Rules: rules/concurrency/scheduling.md §§18–19,43,47–50.
func TestMigrationRejectsInvalidEvidence(t *testing.T) {
	valid := Permission{State: Permitted, Provenance: "synthetic permission"}
	for _, point := range []bool{false, true} {
		for _, permission := range []Permission{{}, {State: "worker-affinity"}, {State: NotSchedulingPoint}, {State: Permitted}, {State: Permitted, Provenance: " "}, {State: Forbidden}, {State: Forbidden, Provenance: "fixture"}, {State: Forbidden, Reason: "fixed worker"}} {
			got, err := Resolve(point, permission, Requirements{})
			if err == nil || got.State() != Unknown || got.Permission().State != Unknown {
				t.Fatalf("accepted invalid permission %+v: %s %v", permission, got.State(), err)
			}
		}
		for _, restriction := range []Restriction{
			{}, {Kind: "type-name-heuristic", Identity: "r", Reason: "reason", Provenance: "owner"},
			{Kind: ThreadBoundReference, Reason: "reason", Provenance: "owner"},
			{Kind: ThreadBoundReference, Identity: "r", Provenance: "owner"},
			{Kind: ThreadBoundReference, Identity: "r", Reason: "reason"},
		} {
			got, err := Resolve(point, valid, Requirements{Restrictions: []Restriction{restriction}})
			if err == nil || got.State() != Unknown || len(got.Restrictions()) != 0 || got.Permission().State != Unknown {
				t.Fatalf("accepted invalid restriction %+v: %s %v", restriction, got.State(), err)
			}
		}
	}
}

// Independent discoveries produce the same detached ordered witnesses. Native
// preemption/non-task points retain restrictions, without authorizing migration.
// Rules: rules/concurrency/scheduling.md §§18–19,43,48–50,57.
func TestMigrationSnapshotDeterminism(t *testing.T) {
	first := Restriction{Kind: ThreadBoundReference, Identity: "borrow:7", Source: lexer.Token{File: "main.sec", Line: 2, Column: 3}, Reason: "TLS borrow requires attachment generation", Provenance: "synthetic borrow owner"}
	second := Restriction{Kind: ThreadAttachment, Identity: "attachment:4", Source: lexer.Token{File: "main.sec", Line: 9, Column: 1}, Reason: "attachment bound to physical execution", Provenance: "synthetic attachment owner"}
	permission := Permission{State: Unknown}
	input := []Restriction{second, first, second}
	got, err := Resolve(false, permission, Requirements{Restrictions: input})
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := Resolve(false, permission, Requirements{Restrictions: []Restriction{first, second}})
	if err != nil || !reflect.DeepEqual(got, reordered) {
		t.Fatal("traversal order changed facts", err)
	}
	if got.State() != NotSchedulingPoint || !reflect.DeepEqual(got.Restrictions(), []Restriction{first, second}) {
		t.Fatal(got.Restrictions())
	}
	input[1].Identity = "changed input"
	snapshot := got.Restrictions()
	snapshot[0].Source.Line = 100
	snapshot[0].Reason = "changed output"
	if !reflect.DeepEqual(got.Restrictions(), []Restriction{first, second}) {
		t.Fatal("witness mutation reached stored facts")
	}
	empty, _ := Resolve(true, permission, Requirements{Restrictions: []Restriction{}})
	absent, _ := Resolve(true, permission, Requirements{})
	if !reflect.DeepEqual(empty, absent) {
		t.Fatal("empty facts differ from absent restrictions")
	}
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 100 {
				if got.State() != NotSchedulingPoint || got.Restrictions()[0] != first {
					t.Error("concurrent query changed facts")
				}
			}
		}()
	}
	group.Wait()
}

// JSON inspection preserves state and witnesses but cannot construct or replace
// a resolution, even when encoded policy text claims permission.
// Rules: rules/concurrency/scheduling.md §§47–50,55–57.
func TestMigrationInspectionIsReadOnly(t *testing.T) {
	r, err := Resolve(true, Permission{State: Permitted, Provenance: "synthetic runtime"}, Requirements{Complete: true, Provenance: "synthetic liveness"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var inspect struct {
		State      State      `json:"state"`
		Permission Permission `json:"permission"`
	}
	if err := json.Unmarshal(data, &inspect); err != nil || inspect.State != Permitted || inspect.Permission.Provenance != "synthetic runtime" {
		t.Fatal(string(data), err)
	}
	for _, text := range []string{string(data), `{"state":"permitted"}`, `null`, `{}`} {
		var empty Resolution
		if err := json.Unmarshal([]byte(text), &empty); err == nil || empty.State() != Unknown {
			t.Fatal("untrusted text granted permission", text)
		}
		before := r
		if err := json.Unmarshal([]byte(text), &r); err == nil || !reflect.DeepEqual(before, r) {
			t.Fatal("untrusted text replaced existing facts", text)
		}
	}
}

// An empty list is not proof of no live affine values. Known permission remains
// unknown until the owning liveness analysis supplies a complete inventory;
// known restrictions can still forbid migration before that inventory completes.
// Rules: rules/concurrency/scheduling.md §§18–19,43,48–50.
func TestMigrationNeedsCompleteRequirements(t *testing.T) {
	permission := Permission{State: Permitted, Provenance: "synthetic runtime"}
	for _, requirements := range []Requirements{{}, {Provenance: "incomplete pass"}} {
		got, err := Resolve(true, permission, requirements)
		if err != nil || got.State() != Unknown || got.Requirements().Complete {
			t.Fatal(got.State(), err)
		}
	}
	if got, err := Resolve(true, permission, Requirements{Complete: true}); err == nil || got.State() != Unknown {
		t.Fatal("unqualified completeness", got.State(), err)
	}
	requirement := Restriction{Kind: ThreadAttachment, Identity: "attachment:1", Reason: "same physical execution", Provenance: "synthetic attachment owner"}
	got, err := Resolve(true, permission, Requirements{Restrictions: []Restriction{requirement}})
	if err != nil || got.State() != Forbidden || got.Requirements().Complete {
		t.Fatal(got.State(), err)
	}
	witness := got.Requirements()
	witness.Restrictions[0].Identity = "changed copy"
	if got.Requirements().Restrictions[0] != requirement {
		t.Fatal("requirement query mutated producer")
	}
}
