package layout

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Exact operation/context contracts are independent of broad support and
// preserve semantic wait intent without claiming that ready calls must wait.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48.
func TestSchedulingWaitContracts(t *testing.T) {
	base := atomicTestPlan()
	plan, err := base.WithSchedulingCapabilities([]SchedulingCapability{{Feature: SchedulingTaskSuspension, Availability: CapabilitySupported, Provenance: "synthetic"}, {Feature: SchedulingWorkerBlocking, Availability: CapabilitySupported, Provenance: "synthetic"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"await", "Task.join", "Thread.join", "ProcessObserver.Wait", "Sender.Send", "Sender.SendRevocable", "Receiver.Receive", "Mutex.Lock", "select without default"} {
		missing, err := plan.SchedulingWait(operation, ContextTask)
		if err != nil || missing.Realization != WaitUnknown {
			t.Fatal("broad support proved realization", missing, err)
		}
		for _, mode := range []WaitRealization{WaitUnknown, WaitTaskSuspension, WaitPhysicalBlocking, WaitUnsupported} {
			fact := SchedulingWaitContract{Operation: operation, Context: ContextTask, Realization: mode, Provenance: "synthetic implementation", Reason: "not implemented"}
			input := []SchedulingWaitContract{fact}
			bound, err := plan.WithSchedulingWaitContracts(input)
			if err != nil {
				t.Fatal(err)
			}
			input[0].Realization = WaitUnknown
			out := bound.Scheduling.WaitContracts()
			out[0].Provenance = "changed"
			if got, err := bound.SchedulingWait(operation, ContextTask); err != nil || got != fact {
				t.Fatal(got, err)
			}
			if got, err := bound.SchedulingWait(operation, ContextThread); err != nil || got.Realization != WaitUnknown {
				t.Fatal("cross-context proof", got, err)
			}
			if mode == WaitUnknown && bound.Fingerprints() != plan.Fingerprints() {
				t.Fatal("Unknown changed semantic reuse")
			}
			changed := fact
			changed.Provenance = "other evidence"
			changed.Reason = "other explanation"
			other, err := plan.WithSchedulingWaitContracts([]SchedulingWaitContract{changed})
			if err != nil || bound.Fingerprints() != other.Fingerprints() {
				t.Fatal("description changed reuse", err)
			}
			data, err := json.Marshal(bound.Scheduling)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(data, &bound.Scheduling); err == nil {
				t.Fatal("JSON installed evidence")
			}
			stale := bound
			stale.Profile = "other"
			if _, err := stale.SchedulingWait(operation, ContextTask); err == nil {
				t.Fatal("stale contract accepted")
			}
		}
	}
	for _, bad := range []SchedulingWaitContract{
		{Operation: "TryReceive", Context: ContextTask, Realization: WaitPhysicalBlocking, Provenance: "test"},
		{Operation: "await", Context: "Worker", Realization: WaitPhysicalBlocking, Provenance: "test"},
		{Operation: "await", Context: ContextOrdinary, Realization: WaitTaskSuspension, Provenance: "test"},
		{Operation: "await", Context: ContextTask, Realization: WaitTaskSuspension},
		{Operation: "await", Context: ContextInterrupt, Realization: WaitPhysicalBlocking, Provenance: "test"},
		{Operation: "await", Context: ContextTask, Realization: WaitUnsupported, Provenance: "test"},
		{Operation: "await", Context: ContextTask, Realization: "sometimes"},
	} {
		if got, err := plan.WithSchedulingWaitContracts([]SchedulingWaitContract{bad}); err == nil || !reflect.DeepEqual(got, ResolvedScalarPlan{}) {
			t.Fatal("bad or partial proof accepted", bad, err)
		}
	}
	fact := SchedulingWaitContract{Operation: "await", Context: ContextTask, Realization: WaitTaskSuspension, Provenance: "test"}
	if _, err := base.WithSchedulingWaitContracts([]SchedulingWaitContract{fact}); err == nil {
		t.Fatal("missing suspension policy")
	}
	fact.Realization = WaitPhysicalBlocking
	if _, err := base.WithSchedulingWaitContracts([]SchedulingWaitContract{fact}); err == nil {
		t.Fatal("missing worker-blocking permission")
	}
	if _, err := plan.WithSchedulingWaitContracts([]SchedulingWaitContract{fact, fact}); err == nil {
		t.Fatal("duplicate contract")
	}
}
