package target

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

type CountResource string
type ByteResource string
type StackExecution string

const (
	MaximumTasks           CountResource  = "MaximumTasks"
	MaximumDetachedTasks   CountResource  = "MaximumDetachedTasks"
	MaximumTasksPerParent  CountResource  = "MaximumTasksPerParent"
	MaximumThreads         CountResource  = "MaximumThreads"
	SchedulerQueueCapacity CountResource  = "SchedulerQueueCapacity"
	MainStackBudget        ByteResource   = "MainStackBudget"
	ThreadStackBudget      ByteResource   = "ThreadStackBudget"
	TaskStackBudget        ByteResource   = "TaskStackBudget"
	InterruptStackBudget   ByteResource   = "InterruptStackBudget"
	StaticStorageBudget    ByteResource   = "StaticStorageBudget"
	HeapBudget             ByteResource   = "HeapBudget"
	MainStack              StackExecution = "main"
	ThreadStack            StackExecution = "thread"
	TaskStack              StackExecution = "task"
	InterruptStack         StackExecution = "interrupt"
)

type ResourceEnforcementMode string

const (
	StaticRequired  ResourceEnforcementMode = "StaticRequired"
	RuntimeEnforced ResourceEnforcementMode = "RuntimeEnforced"
	Advisory        ResourceEnforcementMode = "Advisory"
)

// RuntimeResourceContract is a supplying runtime/platform's declared exhaustion
// contract for one exact plan/resource/limit. It is not inferred from a name or
// the existence of a numeric budget. Trusted producers own its qualification;
// consumers still have to realize the resulting runtime enforcement obligation.
// Rules: rules/platform/target_profiles.md §§18,21,28-29.
type RuntimeResourceContract struct {
	Identity, PlanIdentity, Resource, LimitIdentity, FailureBehavior, Provenance string
	StackModelIdentity                                                           string
}

// ResourceEnforcement is a resource's independent policy. Empty Mode means no
// policy was supplied, never an implicit Advisory or runtime permission.
// Rules: rules/platform/target_profiles.md §§18,21-22.
type ResourceEnforcement struct {
	Mode       ResourceEnforcementMode
	Provenance string
	Runtime    RuntimeResourceContract
}

// StackResourceConfiguration refers to an independently resolved stack model.
// ModelIdentity is opaque to this profile: stack/ISR owners define its meaning.
// Empty means unknown, not an alias of main, thread or the compiler host stack.
// Rules: rules/platform/target_profiles.md §§16,21-22.
type StackResourceConfiguration struct {
	ModelIdentity, Provenance string
	Enforcement               ResourceEnforcement
}

// ProfileResourcePolicies carries policies independently of quantitative facts
// and activation. Tasks, detached/per-parent tasks, queue entries and threads
// remain distinct, as do heap/static bytes and four execution stack domains.
// Rules: rules/platform/target_profiles.md §§14,16-18.
type ProfileResourcePolicies struct {
	MainStack, ThreadStack, TaskStack, InterruptStack         StackResourceConfiguration
	MaximumTasks, MaximumDetachedTasks, MaximumTasksPerParent ResourceEnforcement
	MaximumThreads, SchedulerQueueCapacity                    ResourceEnforcement
	StaticStorageBudget, HeapBudget                           ResourceEnforcement
}

// ResourceConstraint is a detached, unit-qualified profile query. It contains
// facts only; it does not produce demand bounds, enable resources or provision
// storage. Only the matching owning analysis may supply an applicable bound.
// Rules: rules/platform/target_profiles.md §§14-18,29-30.
type ResourceConstraint[Unit resourceUnit] struct {
	Resource             string
	Limit                ResourceLimit[Unit]
	Enforcement          ResourceEnforcement
	StackModelIdentity   string
	StackModelProvenance string
}

// StackResourcePolicy keeps an execution's model, budget and policy together
// without making any other execution inherit them.
// Rules: rules/platform/target_profiles.md §16.
type StackResourcePolicy struct {
	Execution                 StackExecution
	ModelIdentity, Provenance string
	Constraint                ResourceConstraint[ResourceBytes]
}

// CountConstraint queries exactly one count domain, never a byte budget.
// Rules: rules/platform/target_profiles.md §§14,16,21-22.
func (profile ResolvedTargetProfile) CountConstraint(resource CountResource) (ResourceConstraint[ResourceCount], error) {
	var limit ResourceLimit[ResourceCount]
	var policy ResourceEnforcement
	switch resource {
	case MaximumTasks:
		limit, policy = profile.ResourceLimits.MaximumTasks, profile.ResourcePolicies.MaximumTasks
	case MaximumDetachedTasks:
		limit, policy = profile.ResourceLimits.MaximumDetachedTasks, profile.ResourcePolicies.MaximumDetachedTasks
	case MaximumTasksPerParent:
		limit, policy = profile.ResourceLimits.MaximumTasksPerParent, profile.ResourcePolicies.MaximumTasksPerParent
	case MaximumThreads:
		limit, policy = profile.ResourceLimits.MaximumThreads, profile.ResourcePolicies.MaximumThreads
	case SchedulerQueueCapacity:
		limit, policy = profile.ResourceLimits.SchedulerQueueCapacity, profile.ResourcePolicies.SchedulerQueueCapacity
	default:
		return ResourceConstraint[ResourceCount]{}, fmt.Errorf("unknown count resource %q", resource)
	}
	constraint := ResourceConstraint[ResourceCount]{Resource: string(resource), Limit: limit, Enforcement: policy}
	if err := constraint.validate(); err != nil {
		return ResourceConstraint[ResourceCount]{}, err
	}
	return constraint, nil
}

// ByteConstraint queries one byte domain. Stack configuration is selected only
// by its canonical execution identity, never an underlying worker-thread guess.
// Rules: rules/platform/target_profiles.md §§14,16-17,21-22.
func (profile ResolvedTargetProfile) ByteConstraint(resource ByteResource) (ResourceConstraint[ResourceBytes], error) {
	var limit ResourceLimit[ResourceBytes]
	var policy ResourceEnforcement
	var stack StackResourceConfiguration
	switch resource {
	case MainStackBudget:
		limit, stack = profile.ResourceLimits.MainStackBudget, profile.ResourcePolicies.MainStack
	case ThreadStackBudget:
		limit, stack = profile.ResourceLimits.ThreadStackBudget, profile.ResourcePolicies.ThreadStack
	case TaskStackBudget:
		limit, stack = profile.ResourceLimits.TaskStackBudget, profile.ResourcePolicies.TaskStack
	case InterruptStackBudget:
		limit, stack = profile.ResourceLimits.InterruptStackBudget, profile.ResourcePolicies.InterruptStack
	case StaticStorageBudget:
		limit, policy = profile.ResourceLimits.StaticStorageBudget, profile.ResourcePolicies.StaticStorageBudget
	case HeapBudget:
		limit, policy = profile.ResourceLimits.HeapBudget, profile.ResourcePolicies.HeapBudget
	default:
		return ResourceConstraint[ResourceBytes]{}, fmt.Errorf("unknown byte resource %q", resource)
	}
	if resource != StaticStorageBudget && resource != HeapBudget {
		policy = stack.Enforcement
	}
	constraint := ResourceConstraint[ResourceBytes]{Resource: string(resource), Limit: limit, Enforcement: policy, StackModelIdentity: stack.ModelIdentity, StackModelProvenance: stack.Provenance}
	if err := constraint.validate(); err != nil {
		return ResourceConstraint[ResourceBytes]{}, err
	}
	return constraint, nil
}

// StackPolicy queries one execution domain without a cross-kind fallback.
// Rules: rules/platform/target_profiles.md §16.
func (profile ResolvedTargetProfile) StackPolicy(execution StackExecution) (StackResourcePolicy, error) {
	var resource ByteResource
	var stack StackResourceConfiguration
	switch execution {
	case MainStack:
		resource, stack = MainStackBudget, profile.ResourcePolicies.MainStack
	case ThreadStack:
		resource, stack = ThreadStackBudget, profile.ResourcePolicies.ThreadStack
	case TaskStack:
		resource, stack = TaskStackBudget, profile.ResourcePolicies.TaskStack
	case InterruptStack:
		resource, stack = InterruptStackBudget, profile.ResourcePolicies.InterruptStack
	default:
		return StackResourcePolicy{}, fmt.Errorf("unknown stack execution %q", execution)
	}
	constraint, err := profile.ByteConstraint(resource)
	if err != nil {
		return StackResourcePolicy{}, err
	}
	return StackResourcePolicy{Execution: execution, ModelIdentity: stack.ModelIdentity, Provenance: stack.Provenance, Constraint: constraint}, nil
}

// WithResourcePolicies publishes a detached profile value only after validating
// every supplied resource policy. No partial result escapes on failure.
// Rules: rules/platform/target_profiles.md §§18,21,23,28.
func (profile ResolvedTargetProfile) WithResourcePolicies(policies ProfileResourcePolicies) (ResolvedTargetProfile, error) {
	profile.ResourcePolicies = policies
	for _, resource := range []CountResource{MaximumTasks, MaximumDetachedTasks, MaximumTasksPerParent, MaximumThreads, SchedulerQueueCapacity} {
		if _, err := profile.CountConstraint(resource); err != nil {
			return ResolvedTargetProfile{}, err
		}
	}
	for _, resource := range []ByteResource{MainStackBudget, ThreadStackBudget, TaskStackBudget, InterruptStackBudget, StaticStorageBudget, HeapBudget} {
		if _, err := profile.ByteConstraint(resource); err != nil {
			return ResolvedTargetProfile{}, err
		}
	}
	return profile, nil
}

// LimitIdentity binds runtime enforcement to semantic unit/state/value. Numeric
// limits with a different descriptive provenance retain the same meaning.
// This is not a replacement for the supplied complete CompilationPlan identity.
// Rules: rules/platform/target_profiles.md §§15,18,21,33.
func (constraint ResourceConstraint[Unit]) LimitIdentity() string {
	snapshot := constraint.Limit.Snapshot()
	snapshot.Provenance = ""
	data, _ := json.Marshal(snapshot)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("sec.resource-limit.v1\x00"), data...)))
}

// validate rejects invalid/ambiguous policy facts before assessment or profile
// publication. An omitted policy remains unknown, without granting permission.
// Rules: rules/platform/target_profiles.md §§18,21-23,28.
func (constraint ResourceConstraint[Unit]) validate() error {
	validResource := false
	if resourceLimitUnit[Unit]() == "count" {
		switch CountResource(constraint.Resource) {
		case MaximumTasks, MaximumDetachedTasks, MaximumTasksPerParent, MaximumThreads, SchedulerQueueCapacity:
			validResource = constraint.StackModelIdentity == "" && constraint.StackModelProvenance == ""
		}
	} else {
		switch ByteResource(constraint.Resource) {
		case MainStackBudget, ThreadStackBudget, TaskStackBudget, InterruptStackBudget:
			validResource = true
		case StaticStorageBudget, HeapBudget:
			validResource = constraint.StackModelIdentity == "" && constraint.StackModelProvenance == ""
		}
	}
	if !validResource {
		return fmt.Errorf("resource %q does not belong to this quantitative domain", constraint.Resource)
	}
	if constraint.StackModelIdentity != "" && (strings.TrimSpace(constraint.StackModelIdentity) == "" || strings.TrimSpace(constraint.StackModelProvenance) == "") {
		return fmt.Errorf("%s requires a resolved stack model with provenance", constraint.Resource)
	}
	policy := constraint.Enforcement
	switch policy.Mode {
	case "":
		if policy.Provenance != "" || policy.Runtime != (RuntimeResourceContract{}) {
			return fmt.Errorf("%s has policy facts without an enforcement mode", constraint.Resource)
		}
		return nil
	case StaticRequired, RuntimeEnforced, Advisory:
		if strings.TrimSpace(policy.Provenance) == "" {
			return fmt.Errorf("%s enforcement policy requires provenance", constraint.Resource)
		}
	default:
		return fmt.Errorf("%s has unknown resource enforcement %q", constraint.Resource, policy.Mode)
	}
	if policy.Mode == RuntimeEnforced && policy.Runtime == (RuntimeResourceContract{}) {
		return fmt.Errorf("%s RuntimeEnforced policy requires a runtime/platform exhaustion contract", constraint.Resource)
	}
	if policy.Runtime != (RuntimeResourceContract{}) {
		contract := policy.Runtime
		if policy.Mode != RuntimeEnforced || strings.TrimSpace(contract.Identity) == "" || strings.TrimSpace(contract.PlanIdentity) == "" ||
			contract.Resource != constraint.Resource || contract.LimitIdentity != constraint.LimitIdentity() ||
			contract.StackModelIdentity != constraint.StackModelIdentity ||
			strings.TrimSpace(contract.FailureBehavior) == "" || strings.TrimSpace(contract.Provenance) == "" {
			return fmt.Errorf("%s has an incomplete, mismatched or inapplicable runtime enforcement contract", constraint.Resource)
		}
	}
	return nil
}

type ResourceAssessmentKind string

const (
	ResourceStaticallyProven   ResourceAssessmentKind = "StaticallyProven"
	ResourceNoFiniteConstraint ResourceAssessmentKind = "NoFiniteConstraint"
	ResourceRuntimeRequired    ResourceAssessmentKind = "RuntimeEnforcementRequired"
	ResourceAdvisoryOnly       ResourceAssessmentKind = "AdvisoryOnly"
)

// ResourceAssessment is a policy decision for one supplied plan/resource. A
// runtime-required result is an obligation to materialize the declared contract,
// not a completed static enforcement decision. FiniteBoundProven reports only
// the numeric comparison and never discharges RuntimeEnforced. Advisory never
// decides language validity.
// Rules: rules/platform/target_profiles.md §§16-18,29.
type ResourceAssessment struct {
	Kind                   ResourceAssessmentKind
	PlanIdentity, Resource string
	FiniteBoundProven      bool
	Runtime                RuntimeResourceContract
}

// Assess applies policy to an applicable verified upper bound supplied by the
// owning analysis (nil means no proven finite bound). It does not derive demand
// from source, estimate stack size, or implement runtime counters. A runtime
// policy needs a qualified producer contract for this exact plan/resource/limit;
// unknown policy, missing proof and absent/mismatched runtime support fail closed.
// An upper bound above a limit is failure to prove safety, not definite excess.
// Rules: rules/platform/target_profiles.md §§15-18,29.
func (constraint ResourceConstraint[Unit]) Assess(planIdentity string, provenUpperBound *big.Int) (ResourceAssessment, error) {
	if err := constraint.validate(); err != nil {
		return ResourceAssessment{}, err
	}
	if strings.TrimSpace(planIdentity) == "" || (provenUpperBound != nil && provenUpperBound.Sign() < 0) {
		return ResourceAssessment{}, fmt.Errorf("resource assessment requires an explicit plan identity and a nonnegative proven upper bound, when supplied")
	}
	result := ResourceAssessment{PlanIdentity: planIdentity, Resource: constraint.Resource}
	proven := constraint.Limit.ProvesWithinFiniteLimit(provenUpperBound)
	policy := constraint.Enforcement
	if policy.Mode == Advisory {
		result.Kind, result.FiniteBoundProven = ResourceAdvisoryOnly, proven
		return result, nil
	}
	if policy.Mode == "" {
		return ResourceAssessment{}, fmt.Errorf("%s has no resolved enforcement policy", constraint.Resource)
	}
	if isStackResource(constraint.Resource) && constraint.StackModelIdentity == "" {
		return ResourceAssessment{}, fmt.Errorf("%s has no resolved stack model", constraint.Resource)
	}
	if policy.Mode == StaticRequired && proven {
		result.Kind, result.FiniteBoundProven = ResourceStaticallyProven, true
		return result, nil
	}
	switch policy.Mode {
	case StaticRequired:
		if constraint.Limit.State() == NoDeclaredLimit {
			result.Kind = ResourceNoFiniteConstraint
			return result, nil
		}
		return ResourceAssessment{}, fmt.Errorf("%s requires a static bound proof; no applicable finite-demand proof fits the declared limit", constraint.Resource)
	case RuntimeEnforced:
		if policy.Runtime.Identity == "" || policy.Runtime.PlanIdentity != planIdentity {
			return ResourceAssessment{}, fmt.Errorf("%s requires a runtime/platform exhaustion contract for plan %s", constraint.Resource, planIdentity)
		}
		result.Kind, result.Runtime, result.FiniteBoundProven = ResourceRuntimeRequired, policy.Runtime, proven
		return result, nil
	}
	return ResourceAssessment{}, fmt.Errorf("unresolved enforcement policy")
}

// isStackResource distinguishes physical execution stack budgets from other
// byte resources without inferring identity from arbitrary producer labels.
// Rules: rules/platform/target_profiles.md §§14,16.
func isStackResource(resource string) bool {
	switch ByteResource(resource) {
	case MainStackBudget, ThreadStackBudget, TaskStackBudget, InterruptStackBudget:
		return true
	}
	return false
}
