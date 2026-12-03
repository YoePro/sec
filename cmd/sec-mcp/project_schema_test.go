package main

import (
	"encoding/json"
	"math/big"
	"testing"

	"sec/internal/platform/target"
)

// TestProjectResourcePolicySchema retains enforcement and runtime obligations
// in the SDK's profile schema without treating transport as target qualification.
// Rules: rules/platform/target_profiles.md §§16-18,21-22; harness notes §5(7).
func TestProjectResourcePolicySchema(t *testing.T) {
	schema, err := projectToolSchema[target.ResolvedTargetProfile]().Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	limit, _ := target.NewKnownResourceLimit[target.ResourceBytes](big.NewInt(10), "test-only profile fact")
	for _, mode := range []target.ResourceEnforcementMode{target.StaticRequired, target.RuntimeEnforced, target.Advisory} {
		profile := target.ResolvedTargetProfile{ResourceLimits: target.ProfileResourceLimits{HeapBudget: limit}}
		constraint, err := profile.ByteConstraint(target.HeapBudget)
		if err != nil {
			t.Fatal(err)
		}
		policy := target.ResourceEnforcement{Mode: mode, Provenance: "test policy"}
		if mode == target.RuntimeEnforced {
			policy.Runtime = target.RuntimeResourceContract{Identity: "test-only/runtime", PlanIdentity: "test-plan", Resource: string(target.HeapBudget), LimitIdentity: constraint.LimitIdentity(), FailureBehavior: "checked exhaustion", Provenance: "test-only runtime contract"}
		}
		profile, err = profile.WithResourcePolicies(target.ProfileResourcePolicies{HeapBudget: policy})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		var transport any
		if err := json.Unmarshal(data, &transport); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(transport); err != nil {
			t.Fatalf("schema erased %s: %v", mode, err)
		}
		var restored target.ResolvedTargetProfile
		if err := json.Unmarshal(data, &restored); err != nil || restored != profile {
			t.Fatal("profile lost enforcement in transport", err)
		}
		constraint, err = restored.ByteConstraint(target.HeapBudget)
		if err != nil {
			t.Fatal(err)
		}
		result, err := constraint.Assess("test-plan", big.NewInt(5))
		if err != nil {
			t.Fatal(err)
		}
		if mode == target.RuntimeEnforced && (result.Kind != target.ResourceRuntimeRequired || result.Runtime != policy.Runtime) {
			t.Fatal("SDK profile transport erased runtime obligation", result)
		}
		if mode == target.Advisory && result.Kind != target.ResourceAdvisoryOnly {
			t.Fatal("advisory changed validity", result)
		}
	}
}

// TestProjectResourceLimitSchema validates all canonical fact states through
// the same schema the MCP tools publish, including finite values beyond host
// widths, while rejecting erased units, unit swaps and invented states/fields.
// Rules: rules/platform/target_profiles.md §§14-15,21-22; harness notes §5(7).
func TestProjectResourceLimitSchema(t *testing.T) {
	schema, err := projectToolSchema[target.ResolvedTargetProfile]().Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	known, _ := target.NewKnownResourceLimit[target.ResourceBytes](new(big.Int).Lsh(big.NewInt(1), 200), "test-only target fact")
	noLimit, _ := target.NewNoDeclaredResourceLimit[target.ResourceBytes]("test-only profile policy")
	for _, limit := range []target.ResourceLimit[target.ResourceBytes]{known, noLimit, {}} {
		profile := target.ResolvedTargetProfile{ResourceLimits: target.ProfileResourceLimits{HeapBudget: limit}}
		data, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(value); err != nil {
			t.Fatalf("schema rejects canonical %s: %v", limit.State(), err)
		}
		resources := value["ResourceLimits"].(map[string]any)
		for _, field := range []string{"HeapBudget", "MaximumTasks"} {
			record := resources[field].(map[string]any)
			for _, mutation := range []struct{ field, wrong string }{
				{"unit", "invalid-domain"}, {"state", "UnlimitedPhysicalCapacity"}, {"extra", "unsupported-field"},
			} {
				previous, existed := record[mutation.field]
				record[mutation.field] = mutation.wrong
				if err := schema.Validate(value); err == nil {
					t.Fatalf("accepted invented %s in %s", mutation.field, field)
				}
				if existed {
					record[mutation.field] = previous
				} else {
					delete(record, mutation.field)
				}
			}
			unit := record["unit"]
			record["unit"] = "count"
			if field == "MaximumTasks" {
				record["unit"] = "bytes"
			}
			if err := schema.Validate(value); err == nil {
				t.Fatalf("accepted cross-domain resource %s", field)
			}
			delete(record, "unit")
			if err := schema.Validate(value); err == nil {
				t.Fatalf("accepted missing resource unit in %s", field)
			}
			record["unit"] = unit
		}
	}
}

// TestProjectProfileFamilySchema preserves the compiler's family vocabulary at
// the SDK boundary, while keeping partial inspection's empty state unresolved.
// Rules: rules/platform/target_profiles.md §§4,22-23,41; harness notes §5(7).
func TestProjectProfileFamilySchema(t *testing.T) {
	schema, err := projectToolSchema[target.ResolvedTargetProfile]().Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range []target.ProfileFamily{"", target.FamilyHosted, target.FamilyRTOS, target.FamilyBareMetal} {
		profile := target.ResolvedTargetProfile{BaseProfileFamily: family}
		data, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(value); err != nil {
			t.Fatal("SDK lost canonical family", family, err)
		}
		var restored target.ResolvedTargetProfile
		if err := json.Unmarshal(data, &restored); err != nil || restored != profile {
			t.Fatal("SDK family transport changed facts", restored, err)
		}
		for _, invalid := range []any{nil, true, 1, "Hosted", "freestanding", "debug", "embedded-arena", "unknown"} {
			value["BaseProfileFamily"] = invalid
			if err := schema.Validate(value); err == nil {
				t.Fatal("SDK accepted invalid profile family", invalid)
			}
		}
	}
}
