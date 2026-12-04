package target

import (
	"sec/internal/layout"
	"testing"
)

// Selected target projection preserves producer declarations without guessing
// scheduling support or resource limits for any registered target.
// Rules: rules/concurrency/scheduling.md §§45–48.
func TestSchedulingCapabilityTargetProjection(t *testing.T) {
	for _, definition := range Definitions() {
		if definition.Scheduling.Defined() {
			t.Fatal("unqualified registered scheduling support", definition.OS, definition.Arch)
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			continue
		}
		for _, feature := range []layout.SchedulingFeature{layout.SchedulingTaskRuntime, layout.SchedulingPhysicalThreads, layout.SchedulingTaskMigration, layout.SchedulingTaskSuspension, layout.SchedulingWorkerBlocking} {
			got, err := plan.SchedulingCapability(feature)
			if err != nil || got.Availability != layout.CapabilityUnknown {
				t.Fatal(got, err)
			}
		}
		if bound, ok, err := plan.SchedulingLimit("workers"); err != nil || ok || bound.Known {
			t.Fatal("invented resource bound", bound, ok, err)
		}
	}
	definition, ok := Find(Target{OS: "linux", Arch: "armv7"})
	if !ok {
		t.Fatal("missing test target")
	}
	base, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	fact := layout.SchedulingCapability{Feature: layout.SchedulingTaskMigration, Availability: layout.CapabilityUnsupported, Provenance: "synthetic test policy", Reason: "migration forbidden by test profile"}
	bound, err := base.WithSchedulingCapabilities([]layout.SchedulingCapability{fact}, []layout.SchedulingResourceLimit{{Resource: "test.workers", Known: true, Maximum: 2, Provenance: "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	definition.Scheduling = bound.Scheduling
	projected, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := projected.SchedulingCapability(fact.Feature); err != nil || got != fact {
		t.Fatal(got, err)
	}
	if limit, ok, err := projected.SchedulingLimit("test.workers"); err != nil || !ok || limit.Maximum != 2 {
		t.Fatal(limit, ok, err)
	}
	definition.OS = "other"
	if _, err := definition.ScalarPlan(); err == nil {
		t.Fatal("foreign target retained scheduling proof")
	}
}
