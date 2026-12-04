package layout

import (
	"fmt"
	"sort"
	"strings"
)

// WaitRealization describes a complete selected-target wait implementation,
// not readiness or a prediction that this invocation will actually wait.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48.
type WaitRealization string

const (
	WaitUnknown          WaitRealization = "unknown"
	WaitTaskSuspension   WaitRealization = "task-suspension"
	WaitPhysicalBlocking WaitRealization = "physical-blocking"
	WaitUnsupported      WaitRealization = "unsupported"
)

// SchedulingWaitContract covers the entire represented operation family in
// one execution context. Task suspension promises no worker-blocking fallback;
// broad runtime capability alone cannot establish that operation-specific proof.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48; rules/concurrency/blocking.md — "Target profiles".
type SchedulingWaitContract struct {
	Operation          string
	Context            ContextID
	Realization        WaitRealization
	Provenance, Reason string
}

// IsSchedulingWaitOperation recognizes compiler-recorded waiting families,
// never arbitrary user methods sharing one of their source spellings.
// Rules: rules/concurrency/blocking.md — "Potentially blocking operations";
// rules/concurrency/await.md §60; rules/concurrency/tasks.md §17;
// rules/concurrency/threads.md §34.
func IsSchedulingWaitOperation(operation string) bool {
	switch operation {
	case "await", "Task.join", "Thread.join", "ProcessObserver.Wait", "Sender.Send", "Sender.SendRevocable", "Receiver.Receive", "Mutex.Lock", "select without default":
		return true
	}
	return false
}

// WithSchedulingWaitContracts freezes exact operation/context realizations.
// It replaces the wait table while preserving independent declarations/bounds.
// Unknown is permitted for analysis; positive proofs require both producer
// provenance and the relevant explicit suspension/worker-blocking policy.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48.
func (p ResolvedScalarPlan) WithSchedulingWaitContracts(waits []SchedulingWaitContract) (ResolvedScalarPlan, error) {
	if err := p.Validate(); err != nil {
		return ResolvedScalarPlan{}, err
	}
	if strings.TrimSpace(p.Profile) == "" {
		return ResolvedScalarPlan{}, fmt.Errorf("wait contracts require a resolved target profile")
	}
	frozen := append([]SchedulingWaitContract(nil), waits...)
	seen := map[struct {
		operation string
		context   ContextID
	}]bool{}
	for _, w := range frozen {
		key := struct {
			operation string
			context   ContextID
		}{w.Operation, w.Context}
		if !IsSchedulingWaitOperation(w.Operation) || !w.Context.IsCanonical() || seen[key] {
			return ResolvedScalarPlan{}, fmt.Errorf("invalid or duplicate wait operation/context %s/%s", w.Operation, w.Context)
		}
		seen[key] = true
		switch w.Realization {
		case WaitUnknown:
		case WaitTaskSuspension, WaitPhysicalBlocking, WaitUnsupported:
			if strings.TrimSpace(w.Provenance) == "" {
				return ResolvedScalarPlan{}, fmt.Errorf("known wait realization requires provenance")
			}
			if w.Realization == WaitUnsupported && strings.TrimSpace(w.Reason) == "" {
				return ResolvedScalarPlan{}, fmt.Errorf("unsupported wait requires a reason")
			}
			if w.Realization == WaitTaskSuspension {
				feature, _ := p.SchedulingCapability(SchedulingTaskSuspension)
				if w.Context != ContextTask || feature.Availability != CapabilitySupported {
					return ResolvedScalarPlan{}, fmt.Errorf("task suspension wait requires Task context and an explicit suspension capability")
				}
			}
			if w.Realization == WaitPhysicalBlocking && w.Context == ContextTask {
				feature, _ := p.SchedulingCapability(SchedulingWorkerBlocking)
				if feature.Availability != CapabilitySupported {
					return ResolvedScalarPlan{}, fmt.Errorf("task worker blocking requires explicit selected-profile permission")
				}
			}
			if w.Context == ContextInterrupt && w.Realization != WaitUnsupported {
				return ResolvedScalarPlan{}, fmt.Errorf("waiting realization cannot establish interrupt safety")
			}
		default:
			return ResolvedScalarPlan{}, fmt.Errorf("invalid wait realization %q", w.Realization)
		}
	}
	sort.Slice(frozen, func(i, j int) bool {
		if frozen[i].Operation != frozen[j].Operation {
			return frozen[i].Operation < frozen[j].Operation
		}
		return frozen[i].Context < frozen[j].Context
	})
	p.Scheduling = SchedulingCapabilities{snapshot: &schedulingCapabilitySnapshot{plan: capabilityPlanBase(p), facts: p.Scheduling.Facts(), limits: p.Scheduling.Limits(), waits: frozen}}
	return p, nil
}

// WaitContracts returns detached canonical operation/context declarations.
// Rules: rules/concurrency/scheduling.md §§47–48.
func (c SchedulingCapabilities) WaitContracts() []SchedulingWaitContract {
	if c.snapshot == nil {
		return nil
	}
	return append([]SchedulingWaitContract(nil), c.snapshot.waits...)
}

// SchedulingWait queries exact implementation evidence without deriving it
// from generic suspension support, OS identity or another operation's proof.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48.
func (p ResolvedScalarPlan) SchedulingWait(operation string, context ContextID) (SchedulingWaitContract, error) {
	unknown := SchedulingWaitContract{Operation: operation, Context: context, Realization: WaitUnknown}
	if !IsSchedulingWaitOperation(operation) || !context.IsCanonical() {
		return unknown, fmt.Errorf("unresolved wait operation/context %s/%s", operation, context)
	}
	if err := p.Validate(); err != nil {
		return unknown, err
	}
	for _, w := range p.Scheduling.WaitContracts() {
		if w.Operation == operation && w.Context == context {
			return w, nil
		}
	}
	return unknown, nil
}
