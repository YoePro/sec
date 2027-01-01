package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema/scheduling"
)

// A selected migration policy feeds the canonical model without completing
// the affine liveness inventory or turning physical hints into task boundaries.
// Rules: rules/concurrency/scheduling.md §§15–19,43,47–50.
func TestSchedulingTargetCapabilities(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/scheduling_point_facts_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(source), "scheduling.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	for _, width := range []uint16{32, 64} {
		base := layout.ResolvedScalarPlan{TargetOS: "test-os", TargetArch: "test-arch", Profile: "test-profile", Allocation: layout.AssumedAllocation("test-profile"), PointerWidthBits: width, Endianness: layout.LittleEndian}
		for _, state := range []layout.CapabilityAvailability{layout.CapabilityUnknown, layout.CapabilitySupported, layout.CapabilityUnsupported} {
			fact := layout.SchedulingCapability{Feature: layout.SchedulingTaskMigration, Availability: state, Provenance: "synthetic migration policy", Reason: "test profile prohibits task migration"}
			plan, err := base.WithSchedulingCapabilities([]layout.SchedulingCapability{fact}, []layout.SchedulingResourceLimit{{Resource: "test.workers", Known: true, Maximum: 2, Provenance: "synthetic bound"}})
			if err != nil {
				t.Fatal(err)
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errs := a.Analyze(program); len(errs) != 0 {
				t.Fatal(errs)
			}
			points := a.SchedulingPoints()
			if len(points) != 3 {
				t.Fatal(points)
			}
			for _, point := range points {
				if point.PlanFingerprint != plan.Fingerprints().Plan || len(point.TargetCapabilities.Facts()) != 1 || point.TargetCapabilities.Limits()[0].Maximum != 2 {
					t.Fatal("lost selected plan", point)
				}
				if !point.TaskSchedulingPoint {
					if point.Migration.State() != scheduling.NotSchedulingPoint || point.Migration.Permission().State != scheduling.Unknown || point.CurrentCancellationPoint {
						t.Fatal("physical hint became task migration", point)
					}
					continue
				}
				wantPermission, wantResolution := scheduling.Unknown, scheduling.Unknown
				if state == layout.CapabilitySupported {
					wantPermission = scheduling.Permitted
				}
				if state == layout.CapabilityUnsupported {
					wantPermission = scheduling.Forbidden
					wantResolution = scheduling.Forbidden
				}
				if point.Migration.Permission().State != wantPermission || point.Migration.State() != wantResolution || point.Migration.Requirements().Complete {
					t.Fatal("policy completed missing liveness", point.Migration)
				}
			}
			facts := points[0].TargetCapabilities.Facts()
			facts[0].Availability = layout.CapabilityUnknown
			limits := points[0].TargetCapabilities.Limits()
			limits[0].Maximum = 999
			again := a.SchedulingPoints()
			if again[0].TargetCapabilities.Facts()[0] != fact || again[0].TargetCapabilities.Limits()[0].Maximum != 2 {
				t.Fatal("mutable point snapshot")
			}
			if errs := a.Analyze(program); len(errs) != 0 || len(a.SchedulingPoints()) != 3 {
				t.Fatal("reanalysis duplicated/staled facts", errs)
			}
			changed := plan
			changed.Profile = "other"
			bad := NewAnalyzerWithScalarPlan(changed)
			errs := bad.Analyze(program)
			if len(errs) == 0 || len(bad.SchedulingPoints()) != 0 {
				t.Fatal("stale plan published scheduling evidence", errs)
			}
			found := false
			for _, e := range errs {
				if e.ID == diagnostics.CompilerCapabilityUnavailable && e.Help != "" && strings.Contains(e.Message, "different resolved target/profile") {
					found = true
				}
			}
			if !found {
				t.Fatal("missing precise stale evidence diagnostic", errs)
			}
		}
	}
}
