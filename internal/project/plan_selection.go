package project

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/platform/target"
)

// AllocationMode is a canonical allocation policy selectable in a manifest
// `[*.allocation]` table (MD-139).
type AllocationMode string

const (
	AllocationModeHosted        AllocationMode = "hosted"
	AllocationModeEmbeddedArena AllocationMode = "embedded-arena"
	AllocationModeNoalloc       AllocationMode = "noalloc"
)

// Target-profile families selectable through a `profile` field (MD-139).
const (
	TargetProfileHosted    = "hosted"
	TargetProfileRTOS      = "rtos"
	TargetProfileBareMetal = "baremetal"
)

// PlanSelection is the project-level selection of one Target–Variant plan:
// the requested target profile and allocation policy after scope precedence,
// each remembering the most specific scope that set it. Empty fields mean
// "not selected"; the registry default and family baseline then apply.
type PlanSelection struct {
	Target, Variant string
	Profile         string
	ProfileScope    string
	AllocationMode  AllocationMode
	ModeScope       string
	Provider        string
	ProviderScope   string
	BoundedMemory   layout.BoundedMemoryFacts
	permissiveScope string
	// CPU is the processor selection; the target registry checks the names.
	CPU target.CPUSelection
	// ABI is the Variant's abi, which the platform must have.
	ABI, ABIScope string
	// ownership is the ownership_bookkeeping option of the plan's compiler
	// options; the first allowing scope stays known for a mandatory constraint.
	ownership, ownershipMandatory layout.OwnershipBookkeepingFacts
}

// SelectsOwnershipBookkeeping reports whether a scope of the plan sets
// ownership_bookkeeping, which the target may contradict.
// Rules: rules/platform/target_profiles.md — § 41C(2).
func (selection PlanSelection) SelectsOwnershipBookkeeping() bool {
	return selection.ownership.Policy != ""
}

// ResolvePlanSelection reads the target-profile and allocation selections of
// one Target–Variant pair from a manifest. Scopes apply from least to most
// specific: `[variant.V]`, `[target.T]`, `[target.T.variant.V]`; each key is
// replaced independently. Every visited table is validated: an unknown
// profile family, an unknown allocation key or mode, an empty provider, and
// provider with noalloc (in one table or after merging) are errors. An empty
// target or variant name skips that scope.
// Rules: rules/projects/projects.md — §§ 19(11)-(15), 25(2);
// rules/platform/target_profiles.md — § 41(1)-(6).
// The compiler options come from the project's own [build].profile.
func ResolvePlanSelection(text, target, variant string) (PlanSelection, []error) {
	return ResolvePlanSelectionForProfile(text, target, variant, "")
}

// ResolvePlanSelectionForProfile is ResolvePlanSelection with a build profile
// chosen by the invocation. Invalid compiler options are returned as
// ConfigurationDiagnostic values.
// Rules: rules/projects/projects.md — §§ 19(11)-(15), 22(11), 25(2), 25(5a);
// rules/platform/target_profiles.md — §§ 41(1)-(6), 41C.
func ResolvePlanSelectionForProfile(text, target, variant, buildProfile string) (PlanSelection, []error) {
	selection := PlanSelection{Target: target, Variant: variant}
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return selection, []error{err}
	}
	var errs []error
	options, problems := ResolveBuildOptions(text, target, variant, buildProfile)
	for _, problem := range problems {
		errs = append(errs, problem)
	}
	selection.ownership, selection.ownershipMandatory = options.OwnershipBookkeeping, options.MandatoryOwnershipBookkeeping()
	scopes := [][]string{}
	if variant != "" {
		scopes = append(scopes, []string{"variant", variant})
	}
	if target != "" {
		scopes = append(scopes, []string{"target", target})
		if variant != "" {
			scopes = append(scopes, []string{"target", target, "variant", variant})
		}
	}
	for _, path := range scopes {
		table, err := doc.Table(path...)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if table == nil {
			continue
		}
		scope := joinScope(path)
		if value, found := table["profile"]; found {
			profile, ok := value.(string)
			if !ok || !knownTargetProfile(profile) {
				errs = append(errs, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "[%s].profile = %v is not a target profile (hosted, rtos or baremetal); build profiles belong in [build].profile", scope, value))
			} else {
				selection.Profile, selection.ProfileScope = profile, scope
			}
		}
		if value, found := table["abi"]; found && len(path) == 2 && path[0] == "variant" {
			if name, _ := value.(string); name == "" {
				errs = append(errs, fmt.Errorf("[%s].abi = %v is not an ABI name", scope, quoteValue(value)))
			} else {
				selection.ABI, selection.ABIScope = name, scope
			}
		}
		if value, found := table["cpu"]; found {
			if name, _ := value.(string); name == "" {
				errs = append(errs, fmt.Errorf("[%s].cpu = %v is not a CPU name", scope, quoteValue(value)))
			} else {
				selection.CPU.CPU, selection.CPU.CPUScope = name, "["+scope+"].cpu"
			}
		}
		if value, found := table["features"]; found {
			if features, ok := featureNames(value); !ok {
				errs = append(errs, fmt.Errorf("[%s].features must be a list of distinct CPU feature names", scope))
			} else {
				selection.CPU.Enable, selection.CPU.FeatureScope = features, "["+scope+"].features"
			}
		}
		allocation, err := doc.Table(append(append([]string(nil), path...), "allocation")...)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if allocation == nil {
			continue
		}
		errs = append(errs, applyAllocationTable(&selection, scope+".allocation", allocation)...)
	}
	if selection.AllocationMode == AllocationModeNoalloc && selection.Provider != "" {
		errs = append(errs, fmt.Errorf("provider %q from [%s] contradicts mode \"noalloc\" from [%s]", selection.Provider, selection.ProviderScope, selection.ModeScope))
	}
	return selection, errs
}

// featureNames reads a `features` list. The names are checked when the target
// is known.
// Rules: rules/projects/projects.md — § 19(7); rules/platform/platform_model.md — § 6.4.
func featureNames(value any) ([]string, bool) {
	list, ok := value.([]any)
	names, seen := []string{}, map[string]bool{}
	for _, entry := range list {
		name, _ := entry.(string)
		if name == "" || seen[name] {
			return nil, false
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, ok
}

// applyAllocationTable validates one `[*.allocation]` table and applies its
// keys over the less specific selection.
// Rules: rules/projects/projects.md — § 19(12)-(14a); rules/platform/target_profiles.md — § 41(3)-(4).
func applyAllocationTable(selection *PlanSelection, scope string, table map[string]any) []error {
	var errs []error
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key != "mode" && key != "provider" && key != "bounded_memory" {
			errs = append(errs, fmt.Errorf("[%s] has unknown key %q; only mode, provider and bounded_memory are allowed", scope, key))
		}
	}
	if value, found := table["bounded_memory"]; found {
		text, _ := value.(string)
		policy := layout.BoundedMemoryPolicy(text)
		switch policy {
		case layout.BoundedMemoryPermissive, layout.BoundedMemoryStrict:
			selection.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: scope}
			if policy == layout.BoundedMemoryPermissive {
				selection.permissiveScope = scope
			}
		default:
			errs = append(errs, fmt.Errorf("[%s].bounded_memory = %v must be permissive or strict", scope, value))
		}
	}
	mode, hasMode := table["mode"]
	if hasMode {
		text, ok := mode.(string)
		switch AllocationMode(text) {
		case AllocationModeHosted, AllocationModeEmbeddedArena, AllocationModeNoalloc:
		default:
			ok = false
		}
		if !ok {
			errs = append(errs, fmt.Errorf("[%s].mode = %v is not hosted, embedded-arena or noalloc", scope, mode))
			hasMode = false
		} else {
			selection.AllocationMode, selection.ModeScope = AllocationMode(text), scope
		}
	}
	if provider, found := table["provider"]; found {
		text, ok := provider.(string)
		if !ok || text == "" {
			errs = append(errs, fmt.Errorf("[%s].provider must be a non-empty provider identity", scope))
		} else {
			if hasMode && AllocationMode(table["mode"].(string)) == AllocationModeNoalloc {
				errs = append(errs, fmt.Errorf("[%s] names provider %q together with mode \"noalloc\"", scope, text))
			}
			selection.Provider, selection.ProviderScope = text, scope
		}
	}
	return errs
}

// knownTargetProfile accepts the canonical target-profile families. No
// derived-profile registry exists yet, so any other name is unknown.
// Rules: rules/platform/target_profiles.md — § 41(1)-(2).
func knownTargetProfile(profile string) bool {
	return profile == TargetProfileHosted || profile == TargetProfileRTOS || profile == TargetProfileBareMetal
}

// joinScope spells a table path such as variant.board or target.app.variant.board.
// Rules: rules/projects/projects.md — § 19(14).
func joinScope(path []string) string {
	scope := path[0]
	for _, part := range path[1:] {
		scope += "." + part
	}
	return scope
}

// ResolvePlatform checks the ABI and resolves the CPU against the target
// registry. A registered platform has one ABI, so an omitted one is never
// ambiguous and another one is never replaced silently.
// Rules: rules/platform/platform_model.md — §§ 6, 13.1, 20; rules/projects/projects.md — § 19(7).
func (s PlanSelection) ResolvePlatform(definition target.Definition) (layout.CPUModel, error) {
	// linux-riscv64 calls it lp64d, and its triple ends in gnu: both name it.
	environment := definition.LLVMTriple[strings.LastIndex(definition.LLVMTriple, "-")+1:]
	if s.ABI != "" && s.ABI != definition.ABI && s.ABI != environment {
		return layout.CPUModel{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "[%s].abi %q is not the ABI of target %s-%s, which is %q", s.ABIScope, s.ABI, definition.OS, definition.Arch, definition.ABI)
	}
	return definition.ResolveCPU(s.CPU)
}

// Provenance lists what decided each fact of the resolved plan, in a fixed
// order. platform is what selected the target itself.
// Rules: rules/platform/platform_model.md — §§ 20, 24; rules/platform/target_profiles.md — §§ 21, 23, 27, 41.
func (s PlanSelection) Provenance(definition target.Definition, profile target.ResolvedTargetProfile, cpu layout.CPUModel, platform string) []target.FactProvenance {
	registry := "target registry " + definition.OS + "-" + definition.Arch
	facts := []target.FactProvenance{}
	// add records a selected value under its scope, and otherwise where the
	// value comes from when no scope selects it.
	add := func(fact, value string, mutability target.FactMutability, scope string, origin target.FactOrigin, source string) {
		if scope != "" {
			origin, source = originOfScope(scope), scope
		}
		if origin == target.OriginConstraint {
			mutability = target.MutableFixedByTarget
		}
		if value != "" {
			facts = append(facts, target.FactProvenance{Fact: fact, Value: value, Origin: origin, Source: source, Mutability: mutability})
		}
	}
	family := "target profile " + string(profile.BaseProfileFamily)
	add("os", definition.OS, target.MutableOverridable, platform, "", "")
	add("arch", definition.Arch, target.MutableOverridable, platform, "", "")
	add("triple", definition.LLVMTriple, target.MutableDerived, "", target.OriginRegistry, registry)
	add("abi", definition.ABI, target.MutableFixedByTarget, s.ABIScope, target.OriginRegistry, registry)
	add("pointer-width", fmt.Sprint(definition.PointerWidthBits), target.MutableDerived, "", target.OriginRegistry, registry)
	add("endianness", string(definition.Endianness), target.MutableDerived, "", target.OriginRegistry, registry)
	add("cpu", cpu.Name, target.MutableOverridable, s.CPU.CPUScope, target.OriginRegistry, registry)
	add("cpu-features", strings.Join(cpu.Features, " "), target.MutableOverridable, s.CPU.FeatureScope, target.OriginRegistry, "cpu "+cpu.Name)
	add("tune-cpu", cpu.Tune, target.MutableOverridable, s.CPU.TuneScope, target.OriginRegistry, registry)
	add("profile", profile.TargetProfileIdentity, target.MutableFixedByTarget, s.ProfileScope, target.OriginRegistry, registry)
	add("allocation-mode", profile.AllocationPolicy, target.MutableOverridable, s.ModeScope, target.OriginTargetProfile, family)
	add("allocation-provider", profile.ProviderIdentity, target.MutableOverridable, s.ProviderScope, target.OriginTargetProfile, family)
	add("bounded-memory", string(profile.BoundedMemory.Policy), target.MutableOverridable, profile.BoundedMemory.Provenance, "", "")
	add("ownership-bookkeeping", string(profile.OwnershipBookkeeping.Policy), target.MutableOverridable, profile.OwnershipBookkeeping.Provenance, "", "")
	return facts
}

// originOfScope is the kind of source that a scope names: an option, a table
// spelled by joinScope, `default`, or else a constraint of the platform.
// Rules: rules/platform/platform_model.md — § 20; rules/projects/projects.md — § 25(2).
func originOfScope(scope string) target.FactOrigin {
	table := strings.TrimPrefix(scope, "[")
	switch {
	case strings.HasPrefix(scope, "--"):
		return target.OriginCommandLine
	case scope == "default":
		return target.OriginCompilerDefault
	case table == "build":
		return target.OriginProject
	case strings.HasPrefix(table, "profile."):
		return target.OriginBuildProfile
	case strings.HasPrefix(table, "variant."):
		return target.OriginVariant
	case strings.HasPrefix(table, "target.") && strings.Contains(table, ".variant."):
		return target.OriginTargetVariant
	case strings.HasPrefix(table, "target."):
		return target.OriginTarget
	}
	return target.OriginConstraint
}

// ResolveTargetProfile freezes this selection using the target registry. A
// mandatory constraint applies to every scope, even overridden scopes.
// Rules: rules/projects/projects.md §19(14a); rules/platform/target_profiles.md §41B.
func (s PlanSelection) ResolveTargetProfile(definition target.Definition) (target.ResolvedTargetProfile, error) {
	policy := s.BoundedMemory
	if definition.MandatoryBoundedMemoryStrict != "" && s.permissiveScope != "" {
		policy = layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryPermissive, Provenance: s.permissiveScope}
	}
	ownership := s.ownership
	if definition.MandatoryOwnershipBookkeepingForbidden != "" {
		ownership = s.ownershipMandatory
	}
	return target.ResolveTargetProfileWithPolicies(definition, s.Profile, string(s.AllocationMode), s.Provider, policy, ownership)
}
