package target

import (
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// A plan with a fact that the registry does not give the target is rejected,
// whichever fact it is, and every plan of the registry passes.
// Rules: rules/platform/platform_model.md — §§ 6, 20(11), 21; rules/platform/target_profiles.md — §§ 41B, 41C.
func TestPlanVerification(t *testing.T) {
	for _, definition := range Definitions() {
		plan, err := definition.ScalarPlan()
		if definition.Arch == "any" {
			if err == nil {
				t.Errorf("%s has a plan without an architecture", definition.OS)
			}
			continue
		}
		if err != nil || definition.VerifyPlan(plan) != nil {
			t.Errorf("%s-%s: %v, %v", definition.OS, definition.Arch, err, definition.VerifyPlan(plan))
		}
	}
	linux, _ := Find(Target{OS: "linux", Arch: "amd64"})
	arm, _ := Find(Target{OS: "linux", Arch: "arm64"})
	other, err := arm.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, contains string
		change         func(*layout.ResolvedScalarPlan)
	}{
		{"os", "operating system", func(p *layout.ResolvedScalarPlan) { p.TargetOS = "windows" }},
		{"architecture", "architecture", func(p *layout.ResolvedScalarPlan) { p.TargetArch = "arm64" }},
		{"triple", "triple", func(p *layout.ResolvedScalarPlan) { p.LLVMTriple = "" }},
		{"ABI", "ABI", func(p *layout.ResolvedScalarPlan) { p.ABI = "msvc" }},
		{"C ABI", "C ABI model", func(p *layout.ResolvedScalarPlan) { p.CABI = other.CABI }},
		{"profile", "profile", func(p *layout.ResolvedScalarPlan) { p.Profile = "freestanding" }},
		{"byte order", "byte order", func(p *layout.ResolvedScalarPlan) { p.Endianness = layout.BigEndian }},
		{"data layout", "data layout", func(p *layout.ResolvedScalarPlan) { p.DataLayout = "" }},
		{"alignments", "scalar alignments", func(p *layout.ResolvedScalarPlan) { p.Alignments = nil }},
		{"no CPU", "is not a CPU", func(p *layout.ResolvedScalarPlan) { p.CPU = layout.CPUModel{} }},
		{"other CPU", `"generic-arm64" is not a CPU`, func(p *layout.ResolvedScalarPlan) { p.CPU = other.CPU }},
		{"tuning", "to tune for", func(p *layout.ResolvedScalarPlan) { p.CPU.Tune = "cortex-a72" }},
		{"unknown feature", `"neon" is not a CPU feature`, func(p *layout.ResolvedScalarPlan) { p.CPU.Features = []string{"neon", "sse2"} }},
		{"open features", "which is missing", func(p *layout.ResolvedScalarPlan) { p.CPU.Features = []string{"avx2", "sse2"} }},
		{"no baseline", `need "sse2"`, func(p *layout.ResolvedScalarPlan) { p.CPU.Features = nil }},
		{"feature order", "canonical order", func(p *layout.ResolvedScalarPlan) { p.CPU.Features = []string{"sse2", "adx"} }},
		{"bounded memory", "bounded-memory", func(p *layout.ResolvedScalarPlan) { p.BoundedMemory = layout.BoundedMemoryFacts{} }},
		{"capabilities", "capabilities are not resolved", func(p *layout.ResolvedScalarPlan) { p.Capabilities = layout.ProfileCapabilities{} }},
		{"ownership", "ownership-bookkeeping", func(p *layout.ResolvedScalarPlan) { p.Ownership = layout.OwnershipBookkeepingFacts{} }},
	} {
		plan, err := linux.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		// Each registry fact is checked by itself; facts bound to another plan
		// have their own test (TestRegisteredAtomicFacts).
		plan.Atomics = layout.AtomicCapabilities{}
		test.change(&plan)
		err = linux.VerifyPlan(plan)
		if err == nil || !strings.Contains(err.Error(), test.contains) || diagnostics.PlatformCauseOf(err) != diagnostics.RegistryDefinitionError {
			t.Errorf("%s: %v (%s)", test.name, err, diagnostics.PlatformCauseOf(err))
		}
	}
}

// Every rejected selection says which kind of problem it is.
// Rules: rules/platform/platform_model.md — §§ 8, 14–16, 24.
func TestRejectedSelectionsHaveACause(t *testing.T) {
	linux, _ := Find(Target{OS: "linux", Arch: "amd64"})
	// This target has no record in the provider catalog.
	unqualified, _ := Find(Target{OS: "linux", Arch: "arm64"})
	cpu := func(selection CPUSelection) error { _, err := linux.ResolveCPU(selection); return err }
	identity := func(registry []Definition, os, arch string) error {
		_, err := resolveIdentity(registry, Target{OS: os, Arch: arch})
		return err
	}
	profile := func(profile, mode, provider string) error {
		_, err := ResolveTargetProfile(linux, profile, mode, provider)
		return err
	}
	_, noProvider := ResolveTargetProfile(unqualified, "", "hosted", "")
	support := linux
	support.CanLink = false
	for _, test := range []struct {
		name string
		err  error
		want diagnostics.PlatformCause
	}{
		{"unknown os", identity(definitions, "plan9", "amd64"), diagnostics.UnknownDefinition},
		{"unregistered pair", identity(definitions, "macos", "armv7"), diagnostics.UnsupportedCombination},
		{"registered twice", identity(slices.Concat(definitions, definitions[:1]), "linux", "amd64"), diagnostics.RegistryDefinitionError},
		{"unknown CPU", cpu(CPUSelection{CPU: "z80"}), diagnostics.UnknownDefinition},
		{"CPU of another target", cpu(CPUSelection{CPU: "cortex-m4"}), diagnostics.UnsupportedCombination},
		{"unknown feature", cpu(CPUSelection{Enable: []string{"mmx9"}}), diagnostics.UnknownDefinition},
		{"an accelerator is no CPU feature", cpu(CPUSelection{Enable: []string{"gpu"}}), diagnostics.UnknownDefinition},
		{"feature of another target", cpu(CPUSelection{Enable: []string{"neon"}}), diagnostics.UnsupportedCombination},
		{"required feature", cpu(CPUSelection{Disable: []string{"sse2"}}), diagnostics.UnsupportedCombination},
		{"features that contradict", cpu(CPUSelection{Enable: []string{"avx2"}, Disable: []string{"avx"}}), diagnostics.InvalidConfiguration},
		{"unknown profile", profile("console", "", ""), diagnostics.UnknownDefinition},
		{"profile of another target", profile("baremetal", "", ""), diagnostics.UnsupportedCombination},
		{"unknown mode", profile("", "pool", ""), diagnostics.UnknownDefinition},
		{"unknown provider", profile("", "hosted", "acme"), diagnostics.UnknownDefinition},
		{"no provider", noProvider, diagnostics.MissingRequiredCapability},
		{"provider without use", profile("", "noalloc", "acme"), diagnostics.InvalidConfiguration},
		{"compiler stage", support.CompilerSupport().Require(StageLinking), diagnostics.MissingCompilerSupport},
	} {
		if got := diagnostics.PlatformCauseOf(test.err); test.err == nil || got != test.want {
			t.Errorf("%s: cause %q, want %q (%v)", test.name, got, test.want, test.err)
		}
	}
}
