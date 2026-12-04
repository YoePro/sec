package layout

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Every scheduling feature has independent three-state target evidence. No
// task/physical-worker, suspension/blocking or affinity/migration implication
// may fill a missing declaration.
// Rules: rules/concurrency/scheduling.md §§2,17,27–28,45–48.
func TestSchedulingCapabilityContracts(t *testing.T) {
	features := []SchedulingFeature{SchedulingTaskRuntime, SchedulingPhysicalThreads, SchedulingTaskMigration, SchedulingTaskSuspension, SchedulingWorkerBlocking, SchedulingTimerWaits, SchedulingThreadPriority, SchedulingThreadAffinity, SchedulingDeferredThreadStart, SchedulingInterruptContext, SchedulingNoAllocation, SchedulingNoBlocking}
	for _, width := range []uint16{32, 64} {
		base := atomicTestPlan()
		base.PointerWidthBits = width
		for i, feature := range features {
			for _, state := range []CapabilityAvailability{CapabilityUnknown, CapabilitySupported, CapabilityUnsupported} {
				fact := SchedulingCapability{Feature: feature, Availability: state, Provenance: "synthetic producer", Reason: "not supported by test profile"}
				input := []SchedulingCapability{fact}
				limits := []SchedulingResourceLimit{{Resource: "test.tasks", Known: true, Maximum: 8, Provenance: "synthetic bound"}}
				plan, err := base.WithSchedulingCapabilities(input, limits)
				if err != nil {
					t.Fatal(err)
				}
				input[0].Availability = CapabilityUnknown
				limits[0].Maximum = 99
				got, err := plan.SchedulingCapability(feature)
				if err != nil || got != fact {
					t.Fatal(got, err)
				}
				other := features[(i+1)%len(features)]
				if unknown, err := plan.SchedulingCapability(other); err != nil || unknown.Availability != CapabilityUnknown {
					t.Fatal("inferred missing feature", unknown, err)
				}
				out := plan.Scheduling.Facts()
				out[0].Provenance = "mutated"
				outLimits := plan.Scheduling.Limits()
				outLimits[0].Maximum = 77
				if again, _ := plan.SchedulingCapability(feature); again != fact {
					t.Fatal("mutable feature query")
				}
				if limit, ok, err := plan.SchedulingLimit("test.tasks"); err != nil || !ok || limit.Maximum != 8 {
					t.Fatal("mutable bound query", limit, ok, err)
				}
				encoded, err := json.Marshal(plan.Scheduling)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(encoded, &plan.Scheduling); err == nil {
					t.Fatal("untrusted evidence installed")
				}
				if again, _ := plan.SchedulingCapability(feature); again != fact {
					t.Fatal("JSON rejection mutated evidence")
				}
				before := plan.Fingerprints()
				fact.Provenance = "other description"
				fact.Reason = "other explanation"
				originalLimits := []SchedulingResourceLimit{{Resource: "test.tasks", Known: true, Maximum: 8, Provenance: "other description"}}
				changed, err := base.WithSchedulingCapabilities([]SchedulingCapability{fact}, originalLimits)
				if err != nil || changed.Fingerprints() != before {
					t.Fatal("description changed semantic reuse", err)
				}
				plain := base.Fingerprints()
				if before.Memory == plain.Memory || before.Runtime == plain.Runtime || before.Execution == plain.Execution || before.ABI != plain.ABI || before.Layout != plain.Layout || before.Architecture != plain.Architecture {
					t.Fatal("wrong fingerprint dependency domains")
				}
				stale := plan
				stale.Profile = "other"
				if _, err := stale.SchedulingCapability(feature); err == nil {
					t.Fatal("cross-profile evidence reuse")
				}
			}
		}
	}
}

// Missing, explicitly Unknown, zero and bounded resource capacities remain
// distinct. Unknown facts preserve reuse identity and cannot assert a bound.
// Rules: rules/concurrency/scheduling.md §§46–48.
func TestSchedulingCapabilityBoundsAndCanonicalOrder(t *testing.T) {
	base := atomicTestPlan()
	unknown, err := base.WithSchedulingCapabilities([]SchedulingCapability{{Feature: SchedulingTaskRuntime, Availability: CapabilityUnknown}}, []SchedulingResourceLimit{{Resource: "test.tasks"}})
	if err != nil || unknown.Fingerprints() != base.Fingerprints() {
		t.Fatal("Unknown changed reuse", err)
	}
	limits := []SchedulingResourceLimit{{Resource: "test.workers", Known: true, Maximum: 4, Provenance: "test"}, {Resource: "test.tasks", Known: true, Maximum: 0, Provenance: "test"}, {Resource: "test.timers"}}
	facts := []SchedulingCapability{{Feature: SchedulingWorkerBlocking, Availability: CapabilityUnsupported, Provenance: "test", Reason: "worker must not block"}, {Feature: SchedulingTaskSuspension, Availability: CapabilitySupported, Provenance: "test"}}
	a, err := base.WithSchedulingCapabilities(facts, limits)
	if err != nil {
		t.Fatal(err)
	}
	limits[0], limits[2] = limits[2], limits[0]
	facts[0], facts[1] = facts[1], facts[0]
	b, err := base.WithSchedulingCapabilities(facts, limits)
	if err != nil {
		t.Fatal(err)
	}
	if a.Fingerprints() != b.Fingerprints() || !reflect.DeepEqual(a.Scheduling.Facts(), b.Scheduling.Facts()) || !reflect.DeepEqual(a.Scheduling.Limits(), b.Scheduling.Limits()) {
		t.Fatal("input order changed contracts")
	}
	if bound, ok, err := a.SchedulingLimit("test.tasks"); err != nil || !ok || !bound.Known || bound.Maximum != 0 {
		t.Fatal(bound, ok, err)
	}
	if bound, ok, err := a.SchedulingLimit("test.timers"); err != nil || !ok || bound.Known {
		t.Fatal(bound, ok, err)
	}
	if bound, ok, err := a.SchedulingLimit("missing"); err != nil || ok || bound.Known {
		t.Fatal(bound, ok, err)
	}
	zero, err := base.WithSchedulingCapabilities(nil, []SchedulingResourceLimit{{Resource: "test.tasks", Known: true, Maximum: 0, Provenance: "synthetic zero capacity"}})
	if err != nil || zero.Fingerprints() == unknown.Fingerprints() {
		t.Fatal("known zero capacity confused with missing/Unknown", err)
	}
	if migration, err := a.SchedulingCapability(SchedulingTaskMigration); err != nil || migration.Availability != CapabilityUnknown {
		t.Fatal("suspension proved migration", migration, err)
	}
	combined, err := a.WithChannelCapabilities([]ChannelCapability{{Availability: CapabilitySupported, DefaultMaxSenders: 2, MaxSenders: 8, Provenance: "independent channel contract"}})
	if err != nil || combined.Validate() != nil {
		t.Fatal("nested independent capability snapshots", err)
	}
	if got, err := combined.SchedulingCapability(SchedulingTaskSuspension); err != nil || got.Availability != CapabilitySupported {
		t.Fatal(got, err)
	}
	var absent SchedulingCapabilities
	if err := json.Unmarshal([]byte("null"), &absent); err != nil || absent.Defined() {
		t.Fatal("absent plan JSON changed meaning", err)
	}
	if err := json.Unmarshal([]byte("null"), &a.Scheduling); err == nil {
		t.Fatal("trusted snapshot erased by JSON")
	}
}

// Malformed declarations fail atomically and mutable alignment maps cannot
// silently rewrite the target/profile contract bound into scheduling evidence.
// Rules: rules/concurrency/scheduling.md §47; rules/platform/target_profiles.md §31.
func TestSchedulingCapabilityRejectsMalformedEvidence(t *testing.T) {
	base := atomicTestPlan()
	for _, bad := range []SchedulingCapability{{Feature: "task-affinity", Availability: CapabilitySupported, Provenance: "not a portable API"}, {Feature: SchedulingTaskRuntime, Availability: "maybe"}, {Feature: SchedulingTaskRuntime, Availability: CapabilitySupported}, {Feature: SchedulingTaskRuntime, Availability: CapabilityUnsupported, Provenance: "test"}} {
		if plan, err := base.WithSchedulingCapabilities([]SchedulingCapability{bad}, nil); err == nil || !reflect.DeepEqual(plan, ResolvedScalarPlan{}) {
			t.Fatal("invalid/partial proof", bad, err)
		}
	}
	for _, bad := range []SchedulingResourceLimit{{Resource: ""}, {Resource: " bad "}, {Resource: "tasks", Maximum: 4}, {Resource: "tasks", Known: true}} {
		if _, err := base.WithSchedulingCapabilities(nil, []SchedulingResourceLimit{bad}); err == nil {
			t.Fatal("invalid limit", bad)
		}
	}
	fact := SchedulingCapability{Feature: SchedulingTaskMigration, Availability: CapabilitySupported, Provenance: "test"}
	if _, err := base.WithSchedulingCapabilities([]SchedulingCapability{fact, fact}, nil); err == nil {
		t.Fatal("duplicate feature")
	}
	limit := SchedulingResourceLimit{Resource: "tasks", Known: true, Maximum: 8, Provenance: "test"}
	if _, err := base.WithSchedulingCapabilities(nil, []SchedulingResourceLimit{limit, limit}); err == nil {
		t.Fatal("duplicate bound")
	}
	if _, err := base.SchedulingCapability("task-affinity"); err == nil {
		t.Fatal("unknown feature query")
	}
	for _, atomic := range []bool{false, true} {
		key := StorageRepresentation{Class: IntegerStorage, WidthBits: 64}
		align := ScalarAlignments{key: 8}
		if atomic {
			base.AtomicAlignments = align
		} else {
			base.Alignments = align
		}
		plan, err := base.WithSchedulingCapabilities([]SchedulingCapability{fact}, nil)
		if err != nil {
			t.Fatal(err)
		}
		align[key] = 16
		if _, err := plan.SchedulingCapability(fact.Feature); err == nil {
			t.Fatal("alignment mutation rewrote proof binding")
		}
	}
	base.Profile = ""
	if _, err := base.WithSchedulingCapabilities(nil, nil); err == nil {
		t.Fatal("missing selected profile")
	}
}
