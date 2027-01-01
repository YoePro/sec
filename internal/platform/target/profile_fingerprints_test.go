package target

import (
	"math/big"
	"reflect"
	"testing"
)

// profileFingerprintFixture resolves a real registry baseline without qualifying
// an allocator or inventing resource/stack facts.
// Rules: rules/platform/target_profiles.md §§23,33,41.
func profileFingerprintFixture(t *testing.T) (Definition, ResolvedTargetProfile) {
	t.Helper()
	definition := targetByOSArch(t, "linux", "amd64")
	profile, err := ResolveTargetProfile(definition, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return definition, profile
}

// requireProfileFingerprints requires validated hashes without changing input.
// Rules: rules/platform/target_profiles.md §§28,33.
func requireProfileFingerprints(t *testing.T, definition Definition, profile ResolvedTargetProfile) ProfileFingerprints {
	t.Helper()
	before := profile
	fingerprints, err := definition.ProfileFingerprints(profile)
	if err != nil {
		t.Fatal(err)
	}
	if profile != before || len(fingerprints.Profile) != 64 || len(fingerprints.ResourceConstraints) != 11 {
		t.Fatalf("mutated input or incomplete fingerprint result: %+v", fingerprints)
	}
	return fingerprints
}

// requireResourceFingerprintChange checks selective invalidation evidence: one
// resource changes while unrelated resource and allocation keys remain reusable.
// Rules: rules/platform/target_profiles.md §§33-34.
func requireResourceFingerprintChange(t *testing.T, before, after ProfileFingerprints, resource string) {
	t.Helper()
	if before.Identity != after.Identity || before.Allocation != after.Allocation || before.Safety != after.Safety || before.Resources == after.Resources || before.Profile == after.Profile {
		t.Fatalf("wrong dependency domains for %s", resource)
	}
	for key, value := range before.ResourceConstraints {
		changed := value != after.ResourceConstraints[key]
		if changed != (key == resource) {
			t.Fatalf("changing %s affected resource %s: %v", resource, key, changed)
		}
	}
}

// TestProfileFingerprintResourceDependencies covers every count/byte field,
// including arbitrary-precision bounds and the distinct zero/unknown/no-limit
// states. Resource assignments and producer provenance cannot create order keys.
// Rules: rules/platform/target_profiles.md §§14-17,21-22,33-34.
func TestProfileFingerprintResourceDependencies(t *testing.T) {
	definition, baseline := profileFingerprintFixture(t)
	before := requireProfileFingerprints(t, definition, baseline)
	fields := reflect.TypeFor[ProfileResourceLimits]()
	for i := 0; i < fields.NumField(); i++ {
		field := fields.Field(i)
		t.Run(field.Name, func(t *testing.T) {
			profile := baseline
			slot := reflect.ValueOf(&profile.ResourceLimits).Elem().Field(i)
			previous := before.ResourceConstraints[field.Name]
			for _, n := range []*big.Int{big.NewInt(0), new(big.Int).Lsh(big.NewInt(1), 100)} {
				switch field.Type {
				case reflect.TypeFor[ResourceLimit[ResourceCount]]():
					limit, err := NewKnownResourceLimit[ResourceCount](n, "synthetic bound")
					if err != nil {
						t.Fatal(err)
					}
					slot.Set(reflect.ValueOf(limit))
				case reflect.TypeFor[ResourceLimit[ResourceBytes]]():
					limit, err := NewKnownResourceLimit[ResourceBytes](n, "synthetic bound")
					if err != nil {
						t.Fatal(err)
					}
					slot.Set(reflect.ValueOf(limit))
				default:
					t.Fatalf("new resource field needs dependency coverage: %s", field.Name)
				}
				after := requireProfileFingerprints(t, definition, profile)
				requireResourceFingerprintChange(t, before, after, field.Name)
				if after.ResourceConstraints[field.Name] == previous {
					t.Fatal("changing the finite numeric bound did not change its resource key")
				}
				previous = after.ResourceConstraints[field.Name]
			}
		})
	}
	profile := baseline
	profile.ResourceLimits.MaximumTasks = NewUnknownResourceLimit[ResourceCount]("different producer")
	if got := requireProfileFingerprints(t, definition, profile); !reflect.DeepEqual(before, got) {
		t.Fatal("explicit unknown or descriptive provenance changed meaning")
	}
	limit, err := NewNoDeclaredResourceLimit[ResourceCount]("synthetic policy")
	if err != nil {
		t.Fatal(err)
	}
	profile.ResourceLimits.MaximumTasks = limit
	requireResourceFingerprintChange(t, before, requireProfileFingerprints(t, definition, profile), string(MaximumTasks))
	// Each result owns its map; editing a DTO cannot change another query or plan.
	before.ResourceConstraints[string(MaximumTasks)] = "caller edit"
	if fresh := requireProfileFingerprints(t, definition, baseline); fresh.ResourceConstraints[string(MaximumTasks)] == "caller edit" {
		t.Fatal("fingerprint output aliases retained plan state")
	}
}

// TestProfileFingerprintCanonicalResourceMeaning distinguishes semantic model
// identities from descriptive provenance and producer assignment order.
// Rules: rules/platform/target_profiles.md §§16,21,33; rules/platform/platform_model.md §23.
func TestProfileFingerprintCanonicalResourceMeaning(t *testing.T) {
	definition, baseline := profileFingerprintFixture(t)
	first, second := baseline, baseline
	first.ResourceLimits.MaximumTasks, _ = NewKnownResourceLimit[ResourceCount](big.NewInt(9), "first origin")
	first.ResourcePolicies.TaskStack = StackResourceConfiguration{
		ModelIdentity: "test-task-model", Provenance: "first model origin",
		Enforcement: ResourceEnforcement{Mode: Advisory, Provenance: "first policy origin"},
	}
	second.ResourcePolicies.TaskStack = first.ResourcePolicies.TaskStack
	second.ResourcePolicies.TaskStack.Provenance = "second model origin"
	second.ResourcePolicies.TaskStack.Enforcement.Provenance = "second policy origin"
	second.ResourceLimits.MaximumTasks, _ = NewKnownResourceLimit[ResourceCount](big.NewInt(9), "second origin")
	before := requireProfileFingerprints(t, definition, first)
	if got := requireProfileFingerprints(t, definition, second); !reflect.DeepEqual(before, got) {
		t.Fatal("descriptive provenance or assignment order changed resolved meaning")
	}
	second.ResourcePolicies.TaskStack.ModelIdentity = "different-task-model"
	requireResourceFingerprintChange(t, before, requireProfileFingerprints(t, definition, second), string(TaskStackBudget))
}

// TestProfileFingerprintPolicyDependencies covers every independent enforcement
// and stack model field, with no incidental allocation or ABI dependency.
// Rules: rules/platform/target_profiles.md §§16-18,33-34.
func TestProfileFingerprintPolicyDependencies(t *testing.T) {
	definition, baseline := profileFingerprintFixture(t)
	before := requireProfileFingerprints(t, definition, baseline)
	fields := reflect.TypeFor[ProfileResourcePolicies]()
	for i := 0; i < fields.NumField(); i++ {
		field := fields.Field(i)
		t.Run(field.Name, func(t *testing.T) {
			profile := baseline
			policy := ResourceEnforcement{Mode: Advisory, Provenance: "synthetic enforcement"}
			slot := reflect.ValueOf(&profile.ResourcePolicies).Elem().Field(i)
			resource := field.Name
			switch field.Type {
			case reflect.TypeFor[ResourceEnforcement]():
				slot.Set(reflect.ValueOf(policy))
			case reflect.TypeFor[StackResourceConfiguration]():
				slot.Set(reflect.ValueOf(StackResourceConfiguration{ModelIdentity: "synthetic/" + field.Name, Provenance: "model evidence", Enforcement: policy}))
				resource += "Budget"
			default:
				t.Fatalf("new policy field needs dependency coverage: %s", field.Name)
			}
			requireResourceFingerprintChange(t, before, requireProfileFingerprints(t, definition, profile), resource)
		})
	}
}

// TestProfileFingerprintRuntimeContracts retains every binding/failure fact and
// rejects mismatched contracts instead of publishing a reusable positive key.
// Rules: rules/platform/target_profiles.md §§18,28,33-34.
func TestProfileFingerprintRuntimeContracts(t *testing.T) {
	definition, profile := profileFingerprintFixture(t)
	constraint, err := profile.ByteConstraint(HeapBudget)
	if err != nil {
		t.Fatal(err)
	}
	profile.ResourcePolicies.HeapBudget = ResourceEnforcement{
		Mode: RuntimeEnforced, Provenance: "policy evidence", Runtime: runtimeContractForTest(constraint),
	}
	before := requireProfileFingerprints(t, definition, profile)
	for _, name := range []string{"Identity", "PlanIdentity", "FailureBehavior", "Resource", "LimitIdentity", "StackModelIdentity", "Provenance"} {
		t.Run(name, func(t *testing.T) {
			changed := profile
			reflect.ValueOf(&changed.ResourcePolicies.HeapBudget.Runtime).Elem().FieldByName(name).SetString("different")
			after, err := definition.ProfileFingerprints(changed)
			switch name {
			case "Resource", "LimitIdentity", "StackModelIdentity":
				if err == nil || !reflect.DeepEqual(after, ProfileFingerprints{}) {
					t.Fatalf("invalid runtime binding published: %+v, %v", after, err)
				}
			case "Provenance":
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Fatalf("provenance changed meaning: %+v, %v", after, err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				requireResourceFingerprintChange(t, before, after, string(HeapBudget))
			}
		})
	}
}

// TestProfileFingerprintAllocationMeaning proves canonical selection equivalence,
// provider-identity sensitivity and separation from resource constraints.
// Rules: rules/platform/target_profiles.md §§21,33-34,41(3)-(7).
func TestProfileFingerprintAllocationMeaning(t *testing.T) {
	definition, _ := profileFingerprintFixture(t)
	providers := []AllocationProvider{
		{ID: "test-first", Default: true, Modes: []string{"hosted"}, Provenance: "first evidence"},
		{ID: "test-second", Modes: []string{"hosted"}, Provenance: "second evidence"},
	}
	withProviders(t, definition.LLVMTriple, providers)
	baseline, err := ResolveTargetProfile(definition, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := ResolveTargetProfile(definition, "hosted", "hosted", "test-first")
	if err != nil {
		t.Fatal(err)
	}
	before := requireProfileFingerprints(t, definition, baseline)
	if got := requireProfileFingerprints(t, definition, explicit); !reflect.DeepEqual(before, got) {
		t.Fatal("equivalent baseline/explicit policy changed keys")
	}
	providers[0].Provenance = "new descriptive origin"
	providers[0], providers[1] = providers[1], providers[0]
	withProviders(t, definition.LLVMTriple, providers)
	equivalent, err := ResolveTargetProfile(definition, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := requireProfileFingerprints(t, definition, equivalent); !reflect.DeepEqual(before, got) {
		t.Fatal("provider order/provenance changed keys")
	}
	for _, mode := range []string{"hosted", "noalloc"} {
		provider := "test-second"
		if mode == "noalloc" {
			provider = ""
		}
		changed, err := ResolveTargetProfile(definition, "", mode, provider)
		if err != nil {
			t.Fatal(err)
		}
		after := requireProfileFingerprints(t, definition, changed)
		if before.Identity != after.Identity || before.Resources != after.Resources || before.Safety != after.Safety || before.Allocation == after.Allocation || before.Profile == after.Profile {
			t.Fatalf("allocation change crossed dependency domains: %+v", after)
		}
	}
	invalid := equivalent
	invalid.AllocationActivation = "enabled-if-supported"
	if got, err := definition.ProfileFingerprints(invalid); err == nil || !reflect.DeepEqual(got, ProfileFingerprints{}) {
		t.Fatalf("invalid profile published keys: %+v, %v", got, err)
	}
}

// TestProfileFingerprintFactCoverage forces new profile/provider contract fields
// to receive a dependency review before they can silently escape cache keys.
// Rules: rules/platform/target_profiles.md §33; rules/platform/platform_model.md §23.
func TestProfileFingerprintFactCoverage(t *testing.T) {
	for typ, reviewed := range map[reflect.Type]map[string]string{
		reflect.TypeFor[ResolvedTargetProfile](): {
			"TargetProfileIdentity": "identity", "BaseProfileFamily": "identity",
			"AllocationPolicy": "allocation", "AllocationAvailability": "allocation",
			"AllocationActivation": "allocation", "AllocationContextKind": "allocation",
			"ProviderIdentity": "allocation", "ResourceLimits": "each resource",
			"ResourcePolicies": "each resource", "PolicyFromBaseline": "selection origin only",
			"ProviderProvenance":   "descriptive provenance only",
			"BoundedMemory":        "identity and allocation (including provenance)",
			"OwnershipBookkeeping": "identity (including provenance)",
			"Capabilities":         "capabilities",
			"Heap":                 "allocation (record identity and digest)",
		},
		reflect.TypeFor[RuntimeResourceContract](): {
			"Identity": "resource", "PlanIdentity": "resource", "Resource": "resource",
			"LimitIdentity": "resource", "FailureBehavior": "resource", "StackModelIdentity": "resource",
			"Provenance": "descriptive provenance only",
		},
		reflect.TypeFor[ResourceEnforcement](): {
			"Mode": "resource", "Runtime": "resource", "Provenance": "descriptive provenance only",
		},
		reflect.TypeFor[StackResourceConfiguration](): {
			"ModelIdentity": "resource", "Enforcement": "resource", "Provenance": "descriptive provenance only",
		},
	} {
		for i := 0; i < typ.NumField(); i++ {
			if reviewed[typ.Field(i).Name] == "" {
				t.Errorf("new %s.%s requires profile fingerprint dependency coverage", typ.Name(), typ.Field(i).Name)
			}
		}
	}
}

// TestProfileFingerprintFamilyIdentity keeps canonical family identity separate
// from otherwise equal unknown resource facts on unrelated architecture plans.
// Rules: rules/platform/target_profiles.md §§4,33-34.
func TestProfileFingerprintFamilyIdentity(t *testing.T) {
	hostedDefinition, hosted := profileFingerprintFixture(t)
	bareDefinition := targetByOSArch(t, "baremetal", "cortex-m4")
	bare, err := ResolveTargetProfile(bareDefinition, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	before := requireProfileFingerprints(t, hostedDefinition, hosted)
	after := requireProfileFingerprints(t, bareDefinition, bare)
	if before.Identity == after.Identity || before.Profile == after.Profile || before.Resources != after.Resources {
		t.Fatal("family identity was lost or invented unknown resource differences")
	}
}
