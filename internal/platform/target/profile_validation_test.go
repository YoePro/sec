package target

import (
	"encoding/json"
	"math/big"
	"testing"

	"sec/internal/layout"
)

// TestValidateResolvedTargetProfiles ensures all modeled registered baselines
// pass the explicit phase, while unmapped target families never publish a result.
// Independent resource producers retain their facts without enabling allocation.
// Rules: rules/platform/target_profiles.md §§14-18,23,28-29,41.
func TestValidateResolvedTargetProfiles(t *testing.T) {
	limit, err := NewKnownResourceLimit[ResourceBytes](big.NewInt(4096), "synthetic resource producer")
	if err != nil {
		t.Fatal(err)
	}
	for _, definition := range Definitions() {
		profile, err := ResolveTargetProfile(definition, "", "", "")
		if definition.Profile == "" {
			if err == nil || profile != (ResolvedTargetProfile{}) {
				t.Fatal("unmapped target published a profile", definition, profile, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(definition, err)
		}
		profile.ResourceLimits.HeapBudget = limit
		profile.ResourcePolicies.HeapBudget = ResourceEnforcement{Mode: StaticRequired, Provenance: "synthetic project resource policy"}
		before := profile
		withoutResources, _ := ResolveTargetProfile(definition, "", "", "")
		if err := ValidateTargetProfile(definition, profile); err != nil || profile != before {
			t.Fatal("validation changed/rejected independent facts", definition, profile, err)
		}
		if profile.AllocationActivation != withoutResources.AllocationActivation || profile.ProviderIdentity != withoutResources.ProviderIdentity {
			t.Fatal("resource fact activated allocation", definition, profile)
		}
	}
}

// TestValidateTargetProfileRejectsContradictoryFacts checks imported or modified
// drafts against canonical resolution rather than trusting public struct fields.
// Rules: rules/platform/target_profiles.md §§22-23,28,41(1)-(9).
func TestValidateTargetProfileRejectsContradictoryFacts(t *testing.T) {
	definition := targetByOSArch(t, "linux", "amd64")
	valid, err := ResolveTargetProfile(definition, "hosted", "noalloc", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*ResolvedTargetProfile){
		"missing identity":           func(p *ResolvedTargetProfile) { p.TargetProfileIdentity = "" },
		"invented identity":          func(p *ResolvedTargetProfile) { p.TargetProfileIdentity = "release" },
		"missing family":             func(p *ResolvedTargetProfile) { p.BaseProfileFamily = "" },
		"different family":           func(p *ResolvedTargetProfile) { p.BaseProfileFamily = FamilyRTOS },
		"unresolved policy":          func(p *ResolvedTargetProfile) { p.AllocationPolicy = "" },
		"invented policy":            func(p *ResolvedTargetProfile) { p.AllocationPolicy = "automatic" },
		"wrong baseline provenance":  func(p *ResolvedTargetProfile) { p.PolicyFromBaseline = true },
		"unsupported availability":   func(p *ResolvedTargetProfile) { p.AllocationAvailability = layout.AllocationUnsupported },
		"unproved support":           func(p *ResolvedTargetProfile) { p.AllocationAvailability = layout.AllocationSupported },
		"unresolved activation":      func(p *ResolvedTargetProfile) { p.AllocationActivation = layout.AllocationActivationUnknown },
		"activation under noalloc":   func(p *ResolvedTargetProfile) { p.AllocationActivation = layout.AllocationEnabled },
		"invented context":           func(p *ResolvedTargetProfile) { p.AllocationContextKind = layout.AllocationCompilerContext },
		"provider under noalloc":     func(p *ResolvedTargetProfile) { p.ProviderIdentity = "invented" },
		"orphan provider provenance": func(p *ResolvedTargetProfile) { p.ProviderProvenance = "invented" },
		"invalid resource mode": func(p *ResolvedTargetProfile) {
			p.ResourcePolicies.HeapBudget = ResourceEnforcement{Mode: "unchecked", Provenance: "test"}
		},
		"missing runtime contract": func(p *ResolvedTargetProfile) {
			p.ResourcePolicies.HeapBudget = ResourceEnforcement{Mode: RuntimeEnforced, Provenance: "test"}
		},
		"missing stack model provenance": func(p *ResolvedTargetProfile) { p.ResourcePolicies.TaskStack.ModelIdentity = "test-stack" },
	} {
		t.Run(name, func(t *testing.T) {
			draft := valid
			mutate(&draft)
			before := draft
			if err := ValidateTargetProfile(definition, draft); err == nil || draft != before {
				t.Fatal("contradictory draft accepted or mutated", draft, err)
			}
		})
	}
	if err := ValidateTargetProfile(definition, ResolvedTargetProfile{}); err == nil {
		t.Fatal("zero draft became a frozen profile")
	}
	// JSON transport is not proof: canonical family spelling cannot authorize
	// a fabricated allocation activation imported in the other public fields.
	data, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	var imported ResolvedTargetProfile
	if err := json.Unmarshal(data, &imported); err != nil {
		t.Fatal(err)
	}
	imported.AllocationActivation = layout.AllocationEnabled
	if err := ValidateTargetProfile(definition, imported); err == nil {
		t.Fatal("transported draft bypassed validation")
	}
	if err := ValidateTargetProfile(targetByOSArch(t, "baremetal", "cortex-m4"), valid); err == nil {
		t.Fatal("hosted profile validated for a bare-metal definition")
	}
}

// TestTargetProfileValidationProviderFreshness validates catalog identity,
// provenance, mode and baseline nomination without changing an older snapshot.
// An explicit provider does not depend on default nomination.
// Rules: rules/platform/target_profiles.md §§23,28,41(4)-(7).
func TestTargetProfileValidationProviderFreshness(t *testing.T) {
	definition := targetByOSArch(t, "linux", "amd64")
	providers := []AllocationProvider{
		{ID: "test:a", Modes: []string{"hosted"}, Default: true, Provenance: "synthetic:a"},
		{ID: "test:b", Modes: []string{"hosted", "embedded-arena"}, Provenance: "synthetic:b"},
	}
	withProviders(t, definition.LLVMTriple, providers)
	baseline, err := ResolveTargetProfile(definition, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := ResolveTargetProfile(definition, "hosted", "hosted", "test:a")
	if err != nil {
		t.Fatal(err)
	}
	arena, err := ResolveTargetProfile(definition, "hosted", "embedded-arena", "test:b")
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateTargetProfile(definition, arena); err != nil || arena.AllocationContextKind != layout.AllocationSuppliedContext {
		t.Fatal(arena, err)
	}
	wrong := explicit
	wrong.ProviderProvenance = "not the catalog proof"
	if err := ValidateTargetProfile(definition, wrong); err == nil {
		t.Fatal("provider provenance was trusted without the catalog")
	}
	providers[0].Default, providers[1].Default = false, true
	if err := ValidateTargetProfile(definition, baseline); err == nil {
		t.Fatal("obsolete baseline nomination was accepted")
	}
	if err := ValidateTargetProfile(definition, explicit); err != nil {
		t.Fatal("default change invalidated explicit selection", err)
	}
	providers[0].Modes = []string{"embedded-arena"}
	if err := ValidateTargetProfile(definition, explicit); err == nil {
		t.Fatal("obsolete provider mode was accepted")
	}
	allocationProviderCatalogs[definition.LLVMTriple] = nil
	if err := ValidateTargetProfile(definition, arena); err == nil {
		t.Fatal("removed provider retained positive permission")
	}
	if baseline.ProviderIdentity != "test:a" || explicit.ProviderProvenance != "synthetic:a" {
		t.Fatal("validation rewrote earlier snapshots", baseline, explicit)
	}
	fresh, err := ResolveTargetProfile(definition, "", "", "")
	if err != nil || fresh.AllocationActivation != layout.AllocationDisabled || fresh.ProviderIdentity != "" {
		t.Fatal("fresh resolution fabricated a removed provider", fresh, err)
	}
}

// TestProfilePublicationRejectsUnqualifiedProvider rejects malformed purported
// verified catalog entries during resolution, without waiting for source use.
// Rules: rules/platform/target_profiles.md §§23,28,41(4),(7),(9).
func TestProfilePublicationRejectsUnqualifiedProvider(t *testing.T) {
	definition := targetByOSArch(t, "linux", "amd64")
	for _, entry := range []AllocationProvider{
		{ID: "test:heap", Modes: []string{"hosted"}, Default: true},
		{ID: "test:heap", Modes: []string{"hosted"}, Default: true, Provenance: " \t"},
		{Modes: []string{"hosted"}, Default: true, Provenance: "synthetic entry without identity"},
	} {
		t.Run(entry.ID+entry.Provenance, func(t *testing.T) {
			withProviders(t, definition.LLVMTriple, []AllocationProvider{entry})
			for _, mode := range []string{"", "hosted"} {
				profile, err := ResolveTargetProfile(definition, "hosted", mode, "")
				if err == nil || profile != (ResolvedTargetProfile{}) {
					t.Fatal("unqualified provider published positive facts", profile, err)
				}
			}
		})
	}
}
