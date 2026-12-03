package target

import (
	"encoding/json"
	"math/big"
	"strings"
	"sync"
	"testing"

	"sec/internal/layout"
)

// TestSeparateExecutionStackPolicies keeps model, budget and enforcement
// independent across main, physical thread, logical task and interrupt stacks.
// Rules: rules/platform/target_profiles.md §§14,16,18,21-22.
func TestSeparateExecutionStackPolicies(t *testing.T) {
	known := func(n int64) ResourceLimit[ResourceBytes] {
		limit, err := NewKnownResourceLimit[ResourceBytes](big.NewInt(n), "test stack budget")
		if err != nil {
			t.Fatal(err)
		}
		return limit
	}
	profile := ResolvedTargetProfile{ResourceLimits: ProfileResourceLimits{
		MainStackBudget: known(100), ThreadStackBudget: known(200), TaskStackBudget: known(300), InterruptStackBudget: known(400),
	}}
	configuration := func(id string, mode ResourceEnforcementMode) StackResourceConfiguration {
		return StackResourceConfiguration{ModelIdentity: id, Provenance: "test-only stack model",
			Enforcement: ResourceEnforcement{Mode: mode, Provenance: "test-only enforcement"}}
	}
	policies := ProfileResourcePolicies{
		MainStack: configuration("model/main", StaticRequired), ThreadStack: configuration("model/thread", RuntimeEnforced),
		TaskStack: configuration("model/task", Advisory), InterruptStack: configuration("model/interrupt", StaticRequired),
	}
	policies.ThreadStack.Enforcement.Runtime = runtimeContractForTest(ResourceConstraint[ResourceBytes]{
		Resource: string(ThreadStackBudget), Limit: profile.ResourceLimits.ThreadStackBudget, StackModelIdentity: "model/thread",
	})
	profile, err := profile.WithResourcePolicies(policies)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		execution    StackExecution
		model, bound string
		mode         ResourceEnforcementMode
	}{
		{MainStack, "model/main", "100", StaticRequired}, {ThreadStack, "model/thread", "200", RuntimeEnforced},
		{TaskStack, "model/task", "300", Advisory}, {InterruptStack, "model/interrupt", "400", StaticRequired},
	} {
		policy, err := profile.StackPolicy(test.execution)
		if err != nil {
			t.Fatal(err)
		}
		bound, known := policy.Constraint.Limit.FiniteBound()
		if !known || bound.String() != test.bound || policy.ModelIdentity != test.model || policy.Constraint.Enforcement.Mode != test.mode || policy.Constraint.StackModelIdentity != test.model {
			t.Fatalf("%s got %+v, bound %v", test.execution, policy, bound)
		}
	}
	policies.TaskStack.ModelIdentity = "mutated input"
	copy := profile
	copy.ResourcePolicies.TaskStack.ModelIdentity = "mutated copy"
	policy, _ := profile.StackPolicy(TaskStack)
	if policy.ModelIdentity != "model/task" {
		t.Fatal("profile policy snapshot changed")
	}
	policy.Constraint.Enforcement.Mode = StaticRequired
	policy, _ = profile.StackPolicy(TaskStack)
	if policy.Constraint.Enforcement.Mode != Advisory {
		t.Fatal("query modified the profile")
	}
	profile.ResourcePolicies.TaskStack = StackResourceConfiguration{}
	profile.ResourceLimits.TaskStackBudget = ResourceLimit[ResourceBytes]{}
	policy, err = profile.StackPolicy(TaskStack)
	if err != nil || policy.ModelIdentity != "" || policy.Constraint.Limit.State() != UnknownLimit || policy.Constraint.Enforcement.Mode != "" {
		t.Fatal("task stack inherited a physical worker or main stack", policy, err)
	}
	if _, err := profile.StackPolicy("ordinary"); err == nil {
		t.Fatal("invented stack context accepted")
	}
	profile.ResourcePolicies.TaskStack.Enforcement = ResourceEnforcement{Mode: StaticRequired, Provenance: "test"}
	profile.ResourceLimits.TaskStackBudget = known(10)
	policy, _ = profile.StackPolicy(TaskStack)
	if _, err := policy.Constraint.Assess("plan/task", big.NewInt(0)); err == nil {
		t.Fatal("unknown stack model supported a mandatory proof")
	}
}

// TestIndependentExecutionResourceConstraints prevents task/thread/count/byte
// coupling and keeps resource facts independent from allocation activation.
// Rules: rules/platform/target_profiles.md §§14,16-18.
func TestIndependentExecutionResourceConstraints(t *testing.T) {
	count := func(n int64) ResourceLimit[ResourceCount] {
		value, _ := NewKnownResourceLimit[ResourceCount](big.NewInt(n), "test count")
		return value
	}
	bytes := func(n int64) ResourceLimit[ResourceBytes] {
		value, _ := NewKnownResourceLimit[ResourceBytes](big.NewInt(n), "test bytes")
		return value
	}
	profile, err := ResolveTargetProfile(targetByOSArch(t, "linux", "amd64"), "", "noalloc", "")
	if err != nil {
		t.Fatal(err)
	}
	profile.ResourceLimits = ProfileResourceLimits{MaximumTasks: count(2), MaximumDetachedTasks: count(3), MaximumTasksPerParent: count(4), MaximumThreads: count(5), SchedulerQueueCapacity: count(6), HeapBudget: bytes(7), StaticStorageBudget: bytes(8)}
	for _, test := range []struct {
		resource CountResource
		bound    string
	}{
		{MaximumTasks, "2"}, {MaximumDetachedTasks, "3"}, {MaximumTasksPerParent, "4"}, {MaximumThreads, "5"}, {SchedulerQueueCapacity, "6"},
	} {
		constraint, err := profile.CountConstraint(test.resource)
		if err != nil {
			t.Fatal(err)
		}
		bound, _ := constraint.Limit.FiniteBound()
		if bound.String() != test.bound || constraint.Resource != string(test.resource) {
			t.Fatalf("wrong count domain: %+v", constraint)
		}
		if _, err := constraint.Assess("plan/counts", big.NewInt(0)); err == nil {
			t.Fatal("missing policy became implicit permission")
		}
	}
	for _, test := range []struct {
		resource ByteResource
		bound    string
	}{{HeapBudget, "7"}, {StaticStorageBudget, "8"}} {
		constraint, err := profile.ByteConstraint(test.resource)
		if err != nil {
			t.Fatal(err)
		}
		bound, _ := constraint.Limit.FiniteBound()
		if bound.String() != test.bound {
			t.Fatalf("wrong byte domain %s: %v", test.resource, bound)
		}
	}
	if _, err := profile.CountConstraint(CountResource(HeapBudget)); err == nil {
		t.Fatal("byte resource accepted as a count")
	}
	if _, err := profile.ByteConstraint(ByteResource(MaximumTasks)); err == nil {
		t.Fatal("count resource accepted as bytes")
	}
	forged := ResourceConstraint[ResourceBytes]{Resource: string(MaximumTasks), Limit: bytes(1), Enforcement: ResourceEnforcement{Mode: StaticRequired, Provenance: "test"}}
	if _, err := forged.Assess("plan", big.NewInt(0)); err == nil {
		t.Fatal("forged resource/unit mismatch accepted")
	}
	if profile.AllocationActivation != layout.AllocationDisabled || profile.ProviderIdentity != "" {
		t.Fatal("heap budget enabled allocation")
	}
	profile.ResourceLimits.MaximumThreads = ResourceLimit[ResourceCount]{}
	threads, _ := profile.CountConstraint(MaximumThreads)
	tasks, _ := profile.CountConstraint(MaximumTasks)
	if threads.Limit.State() != UnknownLimit || !tasks.Limit.ProvesWithinFiniteLimit(big.NewInt(2)) {
		t.Fatal("task budget was coupled to thread count")
	}
}

// TestResourceEnforcementPolicies checks policy decisions, not source-demand
// inference: upper bounds are supplied facts, runtime contracts are test-only
// producer records, and no dynamic obligation becomes a static capacity proof.
// Rules: rules/platform/target_profiles.md §§15-18,29.
func TestResourceEnforcementPolicies(t *testing.T) {
	finite, _ := NewKnownResourceLimit[ResourceBytes](big.NewInt(10), "test budget")
	unlimited, _ := NewNoDeclaredResourceLimit[ResourceBytes]("test policy")
	for _, test := range []struct {
		name    string
		mode    ResourceEnforcementMode
		limit   ResourceLimit[ResourceBytes]
		upper   *big.Int
		runtime bool
		kind    ResourceAssessmentKind
		proof   bool
		failure bool
	}{
		{"static below", StaticRequired, finite, big.NewInt(9), false, ResourceStaticallyProven, true, false},
		{"static equal", StaticRequired, finite, big.NewInt(10), false, ResourceStaticallyProven, true, false},
		{"static upper above", StaticRequired, finite, big.NewInt(11), false, "", false, true},
		{"static unknown demand", StaticRequired, finite, nil, false, "", false, true},
		{"unknown limit not zero", StaticRequired, ResourceLimit[ResourceBytes]{}, big.NewInt(0), false, "", false, true},
		{"no finite static constraint", StaticRequired, unlimited, nil, false, ResourceNoFiniteConstraint, false, false},
		{"runtime proof cannot bypass failure contract", RuntimeEnforced, finite, big.NewInt(10), false, "", false, true},
		{"runtime retains proof and contract", RuntimeEnforced, finite, big.NewInt(10), true, ResourceRuntimeRequired, true, false},
		{"runtime lacks contract", RuntimeEnforced, finite, nil, false, "", false, true},
		{"runtime with declared failure", RuntimeEnforced, finite, nil, true, ResourceRuntimeRequired, false, false},
		{"runtime cannot prove upper fits", RuntimeEnforced, finite, big.NewInt(11), true, ResourceRuntimeRequired, false, false},
		{"runtime opaque capacity", RuntimeEnforced, ResourceLimit[ResourceBytes]{}, nil, true, ResourceRuntimeRequired, false, false},
		{"advisory upper above", Advisory, finite, big.NewInt(11), false, ResourceAdvisoryOnly, false, false},
		{"advisory known", Advisory, finite, big.NewInt(9), false, ResourceAdvisoryOnly, true, false},
		{"advisory unknown", Advisory, ResourceLimit[ResourceBytes]{}, nil, false, ResourceAdvisoryOnly, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			constraint := ResourceConstraint[ResourceBytes]{Resource: string(HeapBudget), Limit: test.limit, Enforcement: ResourceEnforcement{Mode: test.mode, Provenance: "test mode"}}
			if test.runtime {
				constraint.Enforcement.Runtime = runtimeContractForTest(constraint)
			}
			result, err := constraint.Assess("plan/test", test.upper)
			if (err != nil) != test.failure {
				t.Fatalf("got %+v, %v", result, err)
			}
			if test.failure {
				if result != (ResourceAssessment{}) {
					t.Fatal("failed policy published a partial decision")
				}
				return
			}
			if result.Kind != test.kind || result.FiniteBoundProven != test.proof || result.Resource != string(HeapBudget) || result.PlanIdentity != "plan/test" {
				t.Fatalf("wrong decision %+v", result)
			}
			if test.kind == ResourceRuntimeRequired && result.Runtime.FailureBehavior != "checked resource exhaustion" {
				t.Fatal("runtime obligation lost declared failure behavior")
			}
			if _, err := constraint.Assess("", test.upper); err == nil {
				t.Fatal("implicit host plan accepted")
			}
			if _, err := constraint.Assess("plan/test", big.NewInt(-1)); err == nil {
				t.Fatal("negative demand accepted")
			}
		})
	}
}

// runtimeContractForTest supplies an explicitly synthetic qualified record;
// it never registers support for a real target/runtime.
// Rules: rules/platform/target_profiles.md §§18,21.
func runtimeContractForTest(constraint ResourceConstraint[ResourceBytes]) RuntimeResourceContract {
	return RuntimeResourceContract{Identity: "test-only/runtime-contract", PlanIdentity: "plan/test", Resource: constraint.Resource, LimitIdentity: constraint.LimitIdentity(), FailureBehavior: "checked resource exhaustion", Provenance: "test-only runtime producer", StackModelIdentity: constraint.StackModelIdentity}
}

// TestResourcePolicyInvalidation rejects incomplete/mismatched runtime support
// and invalid policies before publishing a profile or positive decision.
// Rules: rules/platform/target_profiles.md §§18,21,23,28-29.
func TestResourcePolicyInvalidation(t *testing.T) {
	limit, _ := NewKnownResourceLimit[ResourceBytes](big.NewInt(10), "test")
	constraint := ResourceConstraint[ResourceBytes]{Resource: string(HeapBudget), Limit: limit, Enforcement: ResourceEnforcement{Mode: RuntimeEnforced, Provenance: "test"}}
	constraint.Enforcement.Runtime = runtimeContractForTest(constraint)
	for _, change := range []func(*ResourceConstraint[ResourceBytes]){
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime = RuntimeResourceContract{} },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Mode = "invented" },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Provenance = " " },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Mode = Advisory },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime.FailureBehavior = "" },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime.Provenance = "" },
		func(c *ResourceConstraint[ResourceBytes]) {
			c.Enforcement.Runtime.Resource = string(StaticStorageBudget)
		},
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime.LimitIdentity = "stale" },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime.PlanIdentity = "plan/other" },
		func(c *ResourceConstraint[ResourceBytes]) { c.Enforcement.Runtime.StackModelIdentity = "foreign-stack" },
		func(c *ResourceConstraint[ResourceBytes]) {
			c.Limit, _ = NewKnownResourceLimit[ResourceBytes](big.NewInt(11), "changed")
		},
	} {
		copy := constraint
		change(&copy)
		if result, err := copy.Assess("plan/test", nil); err == nil || result != (ResourceAssessment{}) {
			t.Fatalf("stale/invalid policy accepted: %+v %v", result, err)
		}
	}
	profile := ResolvedTargetProfile{ResourceLimits: ProfileResourceLimits{HeapBudget: limit}}
	policies := ProfileResourcePolicies{HeapBudget: constraint.Enforcement}
	resolved, err := profile.WithResourcePolicies(policies)
	if err != nil {
		t.Fatal(err)
	}
	missingRuntime := policies
	missingRuntime.HeapBudget.Runtime = RuntimeResourceContract{}
	if got, err := profile.WithResourcePolicies(missingRuntime); err == nil || got != (ResolvedTargetProfile{}) {
		t.Fatal("runtime policy published without declared failure behavior", got, err)
	}
	policies.HeapBudget.Mode = "invented"
	if got, err := profile.WithResourcePolicies(policies); err == nil || got != (ResolvedTargetProfile{}) {
		t.Fatal("invalid policy partially published", got, err)
	}
	if resolved.ResourcePolicies.HeapBudget.Mode != RuntimeEnforced || profile.ResourcePolicies.HeapBudget.Mode != "" {
		t.Fatal("profile inputs share mutable policy state")
	}
	data, err := json.Marshal(resolved)
	if err != nil {
		t.Fatal(err)
	}
	var restored ResolvedTargetProfile
	if err := json.Unmarshal(data, &restored); err != nil || restored != resolved {
		t.Fatal("profile transport erased resource policy", err)
	}
	query, err := restored.ByteConstraint(HeapBudget)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 20; j++ {
				result, err := query.Assess("plan/test", nil)
				if err != nil || result.Kind != ResourceRuntimeRequired {
					t.Error(result, err)
				}
			}
		}()
	}
	workers.Wait()
	data = []byte(strings.Replace(string(data), "RuntimeEnforced", "arbitrary", 1))
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if got, err := restored.ByteConstraint(HeapBudget); err == nil || got != (ResourceConstraint[ResourceBytes]{}) {
		t.Fatal("unvalidated imported policy queried successfully", got, err)
	}
}
