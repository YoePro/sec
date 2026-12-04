package layout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// SchedulingFeature identifies an independent selected-runtime contract.
// Availability of a feature is not proof of any particular operation, requested
// priority/CPU set, interrupt context or allocation/blocking-sensitive call.
// No task affinity API or source-level scheduler algorithm is introduced.
// Rules: rules/concurrency/scheduling.md §§2,17,27–28,32–47.
type SchedulingFeature string

const (
	SchedulingTaskRuntime         SchedulingFeature = "task-runtime"
	SchedulingPhysicalThreads     SchedulingFeature = "physical-thread-runtime"
	SchedulingTaskMigration       SchedulingFeature = "task-migration"
	SchedulingTaskSuspension      SchedulingFeature = "task-suspension"
	SchedulingWorkerBlocking      SchedulingFeature = "physical-worker-blocking"
	SchedulingTimerWaits          SchedulingFeature = "timer-wait-integration"
	SchedulingThreadPriority      SchedulingFeature = "thread-priority"
	SchedulingThreadAffinity      SchedulingFeature = "thread-affinity"
	SchedulingDeferredThreadStart SchedulingFeature = "deferred-thread-start"
	SchedulingInterruptContext    SchedulingFeature = "interrupt-context"
	SchedulingNoAllocation        SchedulingFeature = "no-allocation"
	SchedulingNoBlocking          SchedulingFeature = "no-blocking"
)

// SchedulingCapability retains independent availability and producer evidence.
// TaskMigration describes the profile's permission to migrate logical tasks;
// Unsupported forbids it, without proving that backend enforcement exists.
// Rules: rules/concurrency/scheduling.md §§16–19,42–48.
type SchedulingCapability struct {
	Feature            SchedulingFeature
	Availability       CapabilityAvailability
	Provenance, Reason string
}

// SchedulingResourceLimit carries one runtime-owned resource identity and a
// proven upper bound. Unknown is distinct from a known zero limit; neither
// absence nor an unknown bound means unlimited capacity or creation success.
// Rules: rules/concurrency/scheduling.md §§46–48.
type SchedulingResourceLimit struct {
	Resource   string
	Known      bool
	Maximum    uint64
	Provenance string
}

// SchedulingCapabilities freezes the scheduling declarations of one complete
// selected target/profile. No scheduler fact is inferred from host behavior,
// scalar widths, physical identity support, affinity or ordinary atomics.
// Rules: rules/concurrency/scheduling.md §§17–18,45–48.
type SchedulingCapabilities struct{ snapshot *schedulingCapabilitySnapshot }
type schedulingCapabilitySnapshot struct {
	plan   ResolvedScalarPlan
	facts  []SchedulingCapability
	limits []SchedulingResourceLimit
	waits  []SchedulingWaitContract
}

// valid recognizes the closed internal set, independently of source spelling.
// Rules: rules/concurrency/scheduling.md §47(2).
func (f SchedulingFeature) valid() bool {
	switch f {
	case SchedulingTaskRuntime, SchedulingPhysicalThreads, SchedulingTaskMigration, SchedulingTaskSuspension, SchedulingWorkerBlocking, SchedulingTimerWaits, SchedulingThreadPriority, SchedulingThreadAffinity, SchedulingDeferredThreadStart, SchedulingInterruptContext, SchedulingNoAllocation, SchedulingNoBlocking:
		return true
	}
	return false
}

// WithSchedulingCapabilities validates all declarations before publishing a
// detached canonical snapshot. Related capabilities remain independent: task
// suspension does not imply nonblocking workers, and affinity does not imply
// nonmigration or stable physical-thread identity.
// Replacing declarations clears dependent wait-realization proofs; producers
// must qualify them again against the new policy.
// Rules: rules/concurrency/scheduling.md §§17–18,27–28,35–47.
func (p ResolvedScalarPlan) WithSchedulingCapabilities(facts []SchedulingCapability, limits []SchedulingResourceLimit) (ResolvedScalarPlan, error) {
	if err := p.Validate(); err != nil {
		return ResolvedScalarPlan{}, err
	}
	if strings.TrimSpace(p.Profile) == "" {
		return ResolvedScalarPlan{}, fmt.Errorf("scheduling capabilities require a resolved target profile")
	}
	frozen := append([]SchedulingCapability(nil), facts...)
	seen := map[SchedulingFeature]bool{}
	for _, f := range frozen {
		if !f.Feature.valid() || seen[f.Feature] {
			return ResolvedScalarPlan{}, fmt.Errorf("invalid or duplicate scheduling feature %q", f.Feature)
		}
		seen[f.Feature] = true
		switch f.Availability {
		case CapabilityUnknown:
		case CapabilitySupported, CapabilityUnsupported:
			if strings.TrimSpace(f.Provenance) == "" {
				return ResolvedScalarPlan{}, fmt.Errorf("known scheduling capability requires provenance")
			}
			if f.Availability == CapabilityUnsupported && strings.TrimSpace(f.Reason) == "" {
				return ResolvedScalarPlan{}, fmt.Errorf("unsupported scheduling capability requires a reason")
			}
		default:
			return ResolvedScalarPlan{}, fmt.Errorf("invalid scheduling availability %q", f.Availability)
		}
	}
	bound := append([]SchedulingResourceLimit(nil), limits...)
	resources := map[string]bool{}
	for _, limit := range bound {
		if limit.Resource == "" || strings.TrimSpace(limit.Resource) != limit.Resource || resources[limit.Resource] {
			return ResolvedScalarPlan{}, fmt.Errorf("invalid or duplicate scheduler resource %q", limit.Resource)
		}
		resources[limit.Resource] = true
		if limit.Known && strings.TrimSpace(limit.Provenance) == "" {
			return ResolvedScalarPlan{}, fmt.Errorf("known scheduler resource limit requires provenance")
		}
		if !limit.Known && limit.Maximum != 0 {
			return ResolvedScalarPlan{}, fmt.Errorf("unknown scheduler resource limit cannot assert a maximum")
		}
	}
	sort.Slice(frozen, func(i, j int) bool { return frozen[i].Feature < frozen[j].Feature })
	sort.Slice(bound, func(i, j int) bool { return bound[i].Resource < bound[j].Resource })
	p.Scheduling = SchedulingCapabilities{snapshot: &schedulingCapabilitySnapshot{plan: capabilityPlanBase(p), facts: frozen, limits: bound}}
	return p, nil
}

// Defined distinguishes an explicit bound snapshot from missing declarations.
// Rules: rules/concurrency/scheduling.md §47.
func (c SchedulingCapabilities) Defined() bool { return c.snapshot != nil }

// validateFor rejects stale evidence after a target/profile/layout change.
// Rules: rules/concurrency/scheduling.md §47; rules/platform/target_profiles.md §31.
func (c SchedulingCapabilities) validateFor(p ResolvedScalarPlan) error {
	if c.snapshot != nil && !reflect.DeepEqual(capabilityPlanBase(p), c.snapshot.plan) {
		return fmt.Errorf("scheduling capability snapshot belongs to a different resolved target/profile plan")
	}
	return nil
}

// Facts returns detached capability declarations, never execution proofs.
// Rules: rules/concurrency/scheduling.md §§47–48.
func (c SchedulingCapabilities) Facts() []SchedulingCapability {
	if c.snapshot == nil {
		return nil
	}
	return append([]SchedulingCapability(nil), c.snapshot.facts...)
}

// Limits returns detached bounds without inventing unknown resource capacity.
// Rules: rules/concurrency/scheduling.md §§46–48.
func (c SchedulingCapabilities) Limits() []SchedulingResourceLimit {
	if c.snapshot == nil {
		return nil
	}
	return append([]SchedulingResourceLimit(nil), c.snapshot.limits...)
}

// SchedulingCapability queries exact selected-runtime evidence; no other
// feature can supply a missing fact or upgrade Unknown to support.
// Rules: rules/concurrency/scheduling.md §§17,27–28,45–48.
func (p ResolvedScalarPlan) SchedulingCapability(feature SchedulingFeature) (SchedulingCapability, error) {
	unknown := SchedulingCapability{Feature: feature, Availability: CapabilityUnknown}
	if !feature.valid() {
		return unknown, fmt.Errorf("invalid scheduling feature %q", feature)
	}
	if err := p.Validate(); err != nil {
		return unknown, err
	}
	for _, f := range p.Scheduling.Facts() {
		if f.Feature == feature {
			return f, nil
		}
	}
	return unknown, nil
}

// SchedulingLimit queries a runtime-owned identity; the boolean distinguishes
// a missing declaration from an explicitly Unknown limit or known zero.
// Rules: rules/concurrency/scheduling.md §§46–48.
func (p ResolvedScalarPlan) SchedulingLimit(resource string) (SchedulingResourceLimit, bool, error) {
	if err := p.Validate(); err != nil {
		return SchedulingResourceLimit{}, false, err
	}
	for _, limit := range p.Scheduling.Limits() {
		if limit.Resource == resource {
			return limit, true, nil
		}
	}
	return SchedulingResourceLimit{Resource: resource}, false, nil
}

// MarshalJSON exposes scheduling evidence for read-only inspection.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/scheduling.md §47.
func (c SchedulingCapabilities) MarshalJSON() ([]byte, error) {
	if !c.Defined() {
		return []byte("null"), nil
	}
	return json.Marshal(struct {
		Facts  []SchedulingCapability
		Limits []SchedulingResourceLimit
		Waits  []SchedulingWaitContract
	}{c.Facts(), c.Limits(), c.WaitContracts()})
}

// UnmarshalJSON preserves absent data compatibility but cannot install or
// overwrite a trusted capability snapshot.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/scheduling.md §47.
func (c *SchedulingCapabilities) UnmarshalJSON(data []byte) error {
	if !c.Defined() && bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	return fmt.Errorf("scheduling capability evidence is read-only")
}

// semanticFacts excludes descriptive evidence and explicit Unknown from reuse.
// Rules: rules/platform/platform_model.md §23; rules/concurrency/scheduling.md §47.
func (c SchedulingCapabilities) semanticFacts() any {
	var facts []SchedulingCapability
	var limits []SchedulingResourceLimit
	var waits []SchedulingWaitContract
	for _, f := range c.Facts() {
		if f.Availability != CapabilityUnknown {
			f.Provenance = ""
			f.Reason = ""
			facts = append(facts, f)
		}
	}
	for _, limit := range c.Limits() {
		if limit.Known {
			limit.Provenance = ""
			limits = append(limits, limit)
		}
	}
	for _, wait := range c.WaitContracts() {
		if wait.Realization != WaitUnknown {
			wait.Provenance, wait.Reason = "", ""
			waits = append(waits, wait)
		}
	}
	if len(facts) == 0 && len(limits) == 0 && len(waits) == 0 {
		return nil
	}
	return struct {
		Facts  []SchedulingCapability
		Limits []SchedulingResourceLimit
		Waits  []SchedulingWaitContract
	}{facts, limits, waits}
}
