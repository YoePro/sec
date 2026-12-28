package governance

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func planningFixture(t *testing.T) string {
	t.Helper()
	ledger := blockerDiskFixture(t)
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(originRegistration("a.yaml", "A", "10", "")+originRegistration("b.yaml", "B", "10", "library")+originRegistration("c.yaml", "C", "10", "")))
	writeDiscoveryFile(t, ledger, "a.yaml", `schema_version: 2
area: compiler
purpose: Move origins
target_version: "0.2.0"
integrations:
  - id: a.source
    rules: [rules/source.md, rules/shared.md]
    code: [internal/source.go, internal/shared.go]
    tests: [internal/source_test.go]
    relationships:
      integrations:
        - id: b.destination
          kind: dependency
          description: Historical integration context stays here
    implemented:
      - id: A-000001
        description: Historical completed point
        implemented_in: "0.1.0"
        completed: "2020-01-01"
    partial:
      # Move this annotation with the point.
      - id: A-000002
        legacy_id: legacy-move
        description: Exact obligation
        depends_on: [A-000001]
        rules: [rules/own.md, rules/shared.md]
        code: [internal/own.go]
        expectation: Keep the explicit expectation
        comments:
          - date: "2020-01-02"
            author: Real author
            text: Keep history
        verifications:
          - result: Historical result
    remaining:
      - id: A-000003
        description: Remaining point
  - id: a.local
    target_version: "0.2.0+build"
    implemented: []
    partial: []
    remaining:
      - id: A-000004
        description: Explicit override
        target_version: "0.8.0"
      - id: A-000005
        description: Inherited build target
`)
	writeDiscoveryFile(t, ledger, "b.yaml", `schema_version: 2
area: library
purpose: Move destination
target_version: "0.3.0"
integrations:
  - id: b.destination
    target_version: "0.4.0"
    rules: [rules/destination.md, rules/shared.md]
    code: [internal/destination.go, internal/shared.go]
    tests: [internal/destination_test.go]
    relationships:
      references: [Historical destination relationship]
    implemented: []
    partial: []
    remaining:
      - id: B-000001
        description: Existing library work
`)
	writeDiscoveryFile(t, ledger, "c.yaml", `schema_version: 2
area: compiler
purpose: Index default context
integrations:
  - id: c.context
    implemented: []
    partial: []
    remaining:
      - id: C-000001
        description: Index-inherited work
      - id: C-000002
        description: Explicit work
        target_version: "0.9.0"
`)
	return ledger
}
func planningVersion(text string) *Version {
	version, err := ParseVersion(text)
	if err != nil {
		panic(err)
	}
	return &version
}
func planningQuery(t *testing.T, ledger string) *WorkspaceVersionQuery {
	t.Helper()
	d, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	q, err := FilterWorkspaceVersions(lockTestContext(t), d, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return q
}
func publishPlanning(t *testing.T, ledger string, request PointPlanningRequest) PointPlanningPreview {
	t.Helper()
	ctx := lockTestContext(t)
	preview, err := PreviewWorkspacePointPlanning(ctx, ledger, request)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "planning-test", preview.AffectedFiles)
	if err != nil {
		t.Fatal(err)
	}
	stage, preview, err := lease.StagePointPlanning(ctx, request)
	if err == nil && stage != nil {
		_, err = stage.Publish(ctx, PublishOptions{})
	}
	if closeErr := lease.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	return preview
}
func TestPointPlanningMoveAllStatesAndScopes(t *testing.T) {
	for _, id := range []string{"A-000001", "A-000002", "A-000003"} {
		for _, destination := range []string{"a.local", "b.destination"} {
			t.Run(id+destination, func(t *testing.T) {
				ledger := planningFixture(t)
				ctx := lockTestContext(t)
				before := planningQuery(t, ledger)
				index := readTestFile(t, filepath.Join(ledger, "index.yaml"))
				old := readinessPoints(before)[id]
				request := PointPlanningRequest{Operation: "move", Target: id, Destination: destination}
				if id == "A-000002" {
					request.Target = "legacy-move"
					request.Legacy = true
				}
				preview, err := PreviewWorkspacePointPlanning(ctx, ledger, request)
				if err != nil || preview.Target != id || len(preview.PinnedIDs) != 1 {
					t.Fatal(preview, err)
				}
				if !reflect.DeepEqual(before.data, planningQuery(t, ledger).data) {
					t.Fatal("preview mutated source")
				}
				publishPlanning(t, ledger, request)
				after := planningQuery(t, ledger)
				moved := readinessPoints(after)[id]
				if moved.integration != destination || moved.state != old.state || after.targets[moved.point.ID].Version.String() != before.targets[old.point.ID].Version.String() {
					t.Fatal(moved)
				}
				preserved := cloneRecord(moved.point)
				preserved.TargetVersion = old.point.TargetVersion
				preserved.Rules = old.point.Rules
				preserved.Code = old.point.Code
				preserved.Tests = old.point.Tests
				if !reflect.DeepEqual(preserved, old.point) {
					t.Fatal("identity/history/relationships changed", preserved, old.point)
				}
				oldRefs, newRefs := before.references[old.point.ID], after.references[moved.point.ID]
				for _, group := range []struct{ old, new []string }{{oldRefs.Rules, newRefs.Rules}, {oldRefs.Code, newRefs.Code}, {oldRefs.Tests, newRefs.Tests}} {
					for _, reference := range group.old {
						if !containsReference(group.new, reference) {
							t.Fatal("lost inherited reference", reference)
						}
					}
				}
				if destination == "b.destination" && moved.scope != LibraryScope {
					t.Fatal("scope guessed from ID")
				}
				if readTestFile(t, filepath.Join(ledger, "index.yaml")) != index {
					t.Fatal("move changed origin/counter")
				}
				// All integration relationships/defaults/references remain in their original scopes.
				for fi, fragment := range before.data.Fragments {
					for ii, owner := range fragment.Unfiltered.Integrations {
						newOwner := after.data.Fragments[fi].Unfiltered.Integrations[ii]
						owner.Implemented = nil
						owner.Partial = nil
						owner.Remaining = nil
						newOwner.Implemented = nil
						newOwner.Partial = nil
						newOwner.Remaining = nil
						if !reflect.DeepEqual(owner, newOwner) {
							t.Fatal("integration metadata changed")
						}
					}
				}
				if id == "A-000002" && !strings.Contains(readTestFile(t, filepath.Join(ledger, moved.file)), "Move this annotation with the point") {
					t.Fatal("attached source comment lost")
				}
				again := publishPlanning(t, ledger, request)
				if !again.Unchanged {
					t.Fatal("same-owner move was not a no-op")
				}
			})
		}
	}
}
func TestPointPlanningDefaultPinsAllExistingTargets(t *testing.T) {
	for _, tc := range []struct {
		scope, target, file, owner string
		inherited                  string
	}{{"index", "", "c.yaml", "c.context", "0.1.1"}, {"fragment", "a.yaml", "a.yaml", "a.source", "0.2.0"}, {"integration", "a.source", "a.yaml", "a.source", "0.2.0"}} {
		t.Run(tc.scope, func(t *testing.T) {
			ledger := planningFixture(t)
			before := planningQuery(t, ledger)
			request := PointPlanningRequest{Operation: "default", Scope: tc.scope, Target: tc.target, Version: planningVersion("0.7.0")}
			preview := publishPlanning(t, ledger, request)
			if len(preview.PinnedIDs) == 0 {
				t.Fatal("no existing inherited point pinned")
			}
			after := planningQuery(t, ledger)
			for id, old := range before.targets {
				if after.targets[id].Version.String() != old.Version.String() {
					t.Fatal("silent reschedule", id.String())
				}
			}
			for _, origin := range before.integrity.origins.data.Origins {
				for _, newOrigin := range after.integrity.origins.data.Origins {
					if origin.Fragment.PointPrefix == newOrigin.Fragment.PointPrefix && origin.Fragment.NextPointID != newOrigin.Fragment.NextPointID {
						t.Fatal("counter changed")
					}
				}
			}
			again := publishPlanning(t, ledger, request)
			if !again.Unchanged {
				t.Fatal("default repeat not a no-op")
			}
			allocation := PointAllocationRequest{Fragment: tc.file, IntegrationID: tc.owner, Description: "New work inherits the new default"}
			lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "new-after-default", []string{"governance/index.yaml", "governance/" + tc.file})
			if err != nil {
				t.Fatal(err)
			}
			stage, created, err := lease.StagePointAllocation(lockTestContext(t), allocation)
			if err == nil {
				_, err = stage.Publish(lockTestContext(t), PublishOptions{})
			}
			if closeErr := lease.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				t.Fatal(err)
			}
			if planningQuery(t, ledger).targets[created.ID].Version.String() != "0.7.0" {
				t.Fatal("new work was pinned to old default")
			}
		})
	}
}
func TestPointPlanningExplicitRescheduleAndInheritedDefaults(t *testing.T) {
	ledger := planningFixture(t)
	before := planningQuery(t, ledger)
	publishPlanning(t, ledger, PointPlanningRequest{Operation: "reschedule", Target: "legacy-move", Legacy: true, Version: planningVersion("0.6.0")})
	after := planningQuery(t, ledger)
	id, _ := ParsePointID("A-000002")
	if after.targets[id].Version.String() != "0.6.0" {
		t.Fatal(after.targets[id])
	}
	for other, old := range before.targets {
		if other != id && after.targets[other].Version.String() != old.Version.String() {
			t.Fatal("rescheduled another point")
		}
	}
	publishPlanning(t, ledger, PointPlanningRequest{Operation: "reschedule", Target: id.String(), Inherit: true})
	if planningQuery(t, ledger).targets[id].Version.String() != "0.2.0" {
		t.Fatal("explicit inherit failed")
	}
	before = planningQuery(t, ledger)
	publishPlanning(t, ledger, PointPlanningRequest{Operation: "default", Scope: "integration", Target: "a.local", Inherit: true})
	after = planningQuery(t, ledger)
	for id, target := range before.targets {
		if target.Version.String() != after.targets[id].Version.String() {
			t.Fatal("clearing default rescheduled a point")
		}
	}
	a5, _ := ParsePointID("A-000005")
	if after.targets[a5].Version.String() != "0.2.0+build" {
		t.Fatal("equal-precedence build identity lost")
	}
}
