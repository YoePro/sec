package target

import (
	"reflect"
	"slices"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// VerifyPlan checks a complete plan against the registry before it is used:
// its identities and representation facts are the definition's own, its CPU
// and features are registered and legal together, its policies are resolved
// and keep the platform's constraints. A plan is not changed afterwards.
// Rules: rules/platform/platform_model.md — §§ 6, 20(11), 21, 23;
// rules/platform/target_profiles.md — §§ 38, 41B, 41C.
func (definition Definition) VerifyPlan(plan layout.ResolvedScalarPlan) error {
	name := definition.OS + "-" + definition.Arch
	invalid := func(format string, args ...any) error {
		return diagnostics.PlatformErrorf(diagnostics.RegistryDefinitionError, "target "+name+" has no valid plan: "+format, args...)
	}
	if err := plan.Validate(); err != nil {
		return invalid("%w", err)
	}
	alignments, err := definition.ScalarAlignments()
	if err != nil {
		return invalid("%w", err)
	}
	dataLayout, _ := definition.DataLayout()
	for _, fact := range []struct {
		name           string
		got, canonical any
	}{
		{"operating system", plan.TargetOS, definition.OS},
		{"architecture", plan.TargetArch, definition.Arch},
		{"triple", plan.LLVMTriple, definition.LLVMTriple},
		{"ABI", plan.ABI, definition.ABI},
		{"C ABI model", plan.CABI, definition.CABI},
		{"profile", plan.Profile, definition.Profile},
		{"pointer width", plan.PointerWidthBits, definition.PointerWidthBits},
		{"byte order", plan.Endianness, definition.Endianness},
		{"data layout", plan.DataLayout, dataLayout},
		{"scalar alignments", plan.Alignments, alignments},
	} {
		if !reflect.DeepEqual(fact.got, fact.canonical) {
			return invalid("its %s is %v, and the registry has %v", fact.name, fact.got, fact.canonical)
		}
	}
	if plan.LLVMTriple == "" || plan.ABI == "" {
		return invalid("the registry has no triple or ABI")
	}
	if _, err := definition.ProfileFamily(); err != nil {
		return invalid("%w", err)
	}
	if !plan.Capabilities.Resolved() {
		return invalid("its profile capabilities are not resolved")
	}
	if err := definition.verifyHeapBinding(plan.Heap); err != nil {
		return invalid("%w", err)
	}
	if plan.Heap.Present() && !plan.Capabilities.State(layout.CapabilityHeapAllocation).AllowsUse() {
		return invalid("it has a heap provider, but its profile does not allow heap allocation")
	}
	allocation := plan.AllocationCapabilities()
	if allocation.DynamicAllocation.AllowsUse() != plan.Capabilities.State(layout.CapabilityHeapAllocation).AllowsUse() {
		return invalid("its allocation facts and its profile capabilities disagree")
	}
	if plan.Heap.Present() && allocation.Provider != plan.Heap.Contract {
		return invalid("its allocation facts name provider %q, and its heap is %q", allocation.Provider, plan.Heap.Contract)
	}
	if err := definition.verifyCPU(plan.CPU); err != nil {
		return invalid("%w", err)
	}
	if err := validateBoundedMemory(definition, plan.BoundedMemory); err != nil {
		return invalid("%w", err)
	}
	if err := validateOwnershipBookkeeping(definition, plan.Ownership); err != nil {
		return invalid("%w", err)
	}
	return nil
}

// verifyCPU checks that a resolved processor is one the target can have: every
// name is registered, and the features include the baseline and all that they
// themselves require.
// Rules: rules/platform/platform_model.md — §§ 6.2–6.4, 21.
func (definition Definition) verifyCPU(cpu layout.CPUModel) error {
	family := cpuFamilies[definition.Arch]
	if len(family.cpus) == 0 {
		if !reflect.DeepEqual(cpu, layout.CPUModel{}) {
			return diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "it has CPU %q, but no CPU is registered for %s", cpu.Name, definition.Arch)
		}
		return nil
	}
	if !slices.Contains(definition.CPUs(), cpu.Name) {
		return diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not a CPU of %s", cpu.Name, definition.Arch)
	}
	if cpu.Tune != "" && !slices.Contains(definition.CPUs(), cpu.Tune) {
		return diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not a CPU of %s to tune for", cpu.Tune, definition.Arch)
	}
	if !slices.IsSorted(cpu.Features) || len(slices.Compact(slices.Clone(cpu.Features))) != len(cpu.Features) {
		return diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "its CPU features are not in canonical order")
	}
	for feature := range family.closure(append(slices.Clone(family.baseline), cpu.Features...)) {
		if _, known := family.features[feature]; !known {
			return diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%q is not a CPU feature of %s", feature, definition.Arch)
		}
		if !cpu.Has(feature) {
			return diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "its CPU features need %q, which is missing", feature)
		}
	}
	return nil
}
