package governance

import (
	"errors"
	"reflect"
	"testing"
)

func contextPoint(t *testing.T) WorkPoint {
	t.Helper()
	legacy, expectation, command := "legacy.point", "Keep acceptance exact", "go test example"
	priority := PriorityHigh
	date := Date{text: "2026-01-02"}
	return WorkPoint{ID: mustIdentity(t, "A-000001"), Description: "Preserved obligation", LegacyID: &legacy, ImplementedIn: targetVersion(t, "0.0.9"), Created: &date, Completed: &date, Priority: &priority, DependsOn: []PointID{mustIdentity(t, "B-000001")}, BlockedByDecisions: []DecisionID{"MD-001"}, Bugs: []BugID{"BUG-000001"}, Expectation: &expectation, Notes: []Note{{Kind: "general", Text: "Historical note"}}, Comments: []Comment{{Date: date, Author: "Owner", Text: "Actual comment"}}, Verifications: []Verification{{Command: &command, Result: "Historical result", Date: &date}}, Rules: []string{"point.rule", "shared.rule", "point.rule"}, Code: []string{"point.go"}, Tests: []string{"point_test.go"}}
}

func TestPreservePointContextAcrossMoveAndInheritedReferenceLoss(t *testing.T) {
	point := contextPoint(t)
	before := PointContext{Integration: Integration{ID: "source", TargetVersion: targetVersion(t, "0.2.0+old"), Rules: []string{"source.rule", "shared.rule"}, Code: []string{"old.go", "shared.go"}, Tests: []string{"old_test.go"}}, Fragment: FragmentHeader{TargetVersion: targetVersion(t, "0.1.5")}, Index: targetIndex(t, "0.1.1")}
	after := PointContext{Integration: Integration{ID: "destination", TargetVersion: targetVersion(t, "0.4.0"), Rules: []string{"destination.rule", "shared.rule"}, Code: []string{"shared.go", "new.go"}, Tests: []string{"destination_test.go"}}, Index: targetIndex(t, "0.5.0")}
	original := cloneRecord(point)
	preserved, err := PreservePointContext(point, before, after)
	if err != nil || preserved.TargetVersion == nil || preserved.TargetVersion.String() != "0.2.0+old" {
		t.Fatal(preserved, err)
	}
	if !reflect.DeepEqual(preserved.Rules, []string{"point.rule", "shared.rule", "point.rule", "source.rule"}) || !reflect.DeepEqual(preserved.Code, []string{"point.go", "old.go"}) || !reflect.DeepEqual(preserved.Tests, []string{"point_test.go", "old_test.go"}) {
		t.Fatal(preserved)
	}
	if err := ValidatePointContextPreservation(point, preserved, before, after); err != nil {
		t.Fatal(err)
	}
	refs, err := ResolveEffectiveReferences(preserved, after.Integration)
	if err != nil || !containsReference(refs.Rules, "destination.rule") || !containsReference(refs.Rules, "source.rule") || !containsReference(refs.Code, "shared.go") || !containsReference(refs.Code, "new.go") {
		t.Fatal(refs, err)
	}
	preserved.Rules[0] = "changed"
	preserved.DependsOn[0] = PointID{}
	preserved.Notes[0].Text = "changed"
	*preserved.ImplementedIn = Version{}
	*preserved.Verifications[0].Command = "changed"
	if !reflect.DeepEqual(point, original) || before.Integration.Rules[0] != "source.rule" || after.Integration.Rules[0] != "destination.rule" {
		t.Fatal("preservation aliases source/destination/history")
	}
}

func TestPreservePointContextDefaultChangesAndMinimalPinning(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after PointContext
		want          string
	}{
		{"index", PointContext{Index: targetIndex(t, "0.1.1")}, PointContext{Index: targetIndex(t, "0.2.0")}, "0.1.1"},
		{"fragment", PointContext{Fragment: FragmentHeader{TargetVersion: targetVersion(t, "0.3.0")}}, PointContext{Fragment: FragmentHeader{TargetVersion: targetVersion(t, "0.4.0")}}, "0.3.0"},
		{"integration", PointContext{Integration: Integration{TargetVersion: targetVersion(t, "0.5.0")}}, PointContext{Integration: Integration{TargetVersion: targetVersion(t, "0.6.0")}}, "0.5.0"},
		{"equal-precedence-build-change", PointContext{Index: targetIndex(t, "1.0.0+one")}, PointContext{Index: targetIndex(t, "1.0.0+two")}, "1.0.0+one"},
		{"destination-without-target", PointContext{Index: targetIndex(t, "0.1.1")}, PointContext{}, "0.1.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			point := WorkPoint{ID: mustIdentity(t, "A-000001"), Description: "Default change", Rules: []string{}}
			copy, err := PreservePointContext(point, tc.before, tc.after)
			if err != nil || copy.TargetVersion == nil || copy.TargetVersion.String() != tc.want || copy.Rules == nil || copy.Code != nil || copy.Tests != nil || point.TargetVersion != nil {
				t.Fatal(copy, err)
			}
		})
	}
	before := PointContext{Integration: Integration{TargetVersion: targetVersion(t, "0.2.0"), Rules: []string{"same.rule"}}, Index: targetIndex(t, "0.1.1")}
	after := PointContext{Fragment: FragmentHeader{TargetVersion: targetVersion(t, "0.2.0")}, Integration: Integration{Rules: []string{"same.rule", "extra.rule"}}, Index: targetIndex(t, "9.0.0")}
	point := WorkPoint{ID: mustIdentity(t, "A-000001"), Description: "Same effective target", Tests: []string{}}
	copy, err := PreservePointContext(point, before, after)
	if err != nil || copy.TargetVersion != nil || copy.Rules != nil || !reflect.DeepEqual(point, copy) {
		t.Fatal("unnecessary pins changed authored absence", copy, err)
	}
	point.TargetVersion = targetVersion(t, "0.8.0")
	copy, err = PreservePointContext(point, before, after)
	if err != nil || copy.TargetVersion.String() != "0.8.0" || copy.TargetVersion == point.TargetVersion {
		t.Fatal(copy, err)
	}
}

func TestPointContextPreservationRejectsLossAndUnrelatedChanges(t *testing.T) {
	point := contextPoint(t)
	before := PointContext{Integration: Integration{Rules: []string{"old.rule"}, Code: []string{"old.go"}, Tests: []string{"old_test.go"}}, Index: targetIndex(t, "0.1.1")}
	after := PointContext{Index: targetIndex(t, "0.2.0")}
	preserved, err := PreservePointContext(point, before, after)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, field string
		change      func(*WorkPoint)
	}{
		{"target", "point.target_version", func(p *WorkPoint) { p.TargetVersion = targetVersion(t, "0.2.0") }},
		{"rule", "point.rules", func(p *WorkPoint) { p.Rules = cloneRecord(point.Rules) }},
		{"code", "point.code", func(p *WorkPoint) { p.Code = cloneRecord(point.Code) }},
		{"test", "point.tests", func(p *WorkPoint) { p.Tests = cloneRecord(point.Tests) }},
		{"identity", "point", func(p *WorkPoint) { p.ID = mustIdentity(t, "A-000002") }},
		{"legacy", "point", func(p *WorkPoint) { p.LegacyID = nil }},
		{"history", "point", func(p *WorkPoint) { p.ImplementedIn = nil }},
		{"verification", "point", func(p *WorkPoint) { p.Verifications = nil }},
		{"dependency", "point", func(p *WorkPoint) { p.DependsOn = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneRecord(preserved)
			tc.change(&candidate)
			err := ValidatePointContextPreservation(point, candidate, before, after)
			var diagnostic *Diagnostic
			if !errors.As(err, &diagnostic) || diagnostic.Field != tc.field {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range []struct {
		name          string
		before, after PointContext
	}{
		{"unknown-previous", PointContext{}, after},
		{"bad-previous-index", PointContext{Index: &Index{}}, after},
		{"bad-destination-index", before, PointContext{Index: &Index{}}},
		{"bad-previous-ref", PointContext{Index: before.Index, Integration: Integration{Code: []string{" "}}}, after},
		{"bad-destination-ref", before, PointContext{Index: after.Index, Integration: Integration{Tests: []string{" "}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate, err := PreservePointContext(point, tc.before, tc.after)
			if err == nil || !reflect.DeepEqual(candidate, WorkPoint{}) {
				t.Fatal("returned partially preserved point", candidate, err)
			}
			if tc.name == "unknown-previous" && !errors.Is(err, ErrTargetUnavailable) {
				t.Fatal(err)
			}
		})
	}
}
