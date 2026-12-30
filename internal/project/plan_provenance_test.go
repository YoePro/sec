package project

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/platform/target"
)

// Every fact of a plan names what decided it: the registry, the profile's
// baseline, a scope of the manifest, the command line, or a constraint of the
// platform that no scope can change.
// Rules: rules/platform/platform_model.md — §§ 20, 24; rules/projects/projects.md — § 25(2).
func TestPlanFactsHaveProvenance(t *testing.T) {
	const manifest = `[profile.small]
ownership_bookkeeping = "forbidden"

[variant.desktop]
os = "linux"
arch = "amd64"
abi = "gnu"
features = ["aes"]

[target.demo]
kind = "library"
source = "."
profile = "hosted"
cpu = "x86-64-v2"

[target.demo.variant.desktop.allocation]
mode = "noalloc"
bounded_memory = "strict"
`
	linux, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	// plan spells each fact as value|origin|source.
	plan := func(definition target.Definition, selection PlanSelection) map[string]string {
		t.Helper()
		profile, err := selection.ResolveTargetProfile(definition)
		if err != nil {
			t.Fatal(err)
		}
		cpu, err := selection.ResolvePlatform(definition)
		if err != nil {
			t.Fatal(err)
		}
		facts := map[string]string{}
		for _, fact := range selection.Provenance(definition, profile, cpu, "[variant.desktop]") {
			if facts[fact.Fact] != "" || fact.Value == "" || fact.Origin == "" || fact.Source == "" || fact.Mutability == "" {
				t.Errorf("incomplete or repeated: %+v", fact)
			}
			facts[fact.Fact] = strings.Join([]string{fact.Value, string(fact.Origin), fact.Source}, "|")
		}
		return facts
	}
	expect := func(got, want map[string]string) {
		t.Helper()
		for fact, text := range want {
			if got[fact] != text {
				t.Errorf("%s = %q, want %q", fact, got[fact], text)
			}
		}
	}
	expect(plan(linux, PlanSelection{}), map[string]string{
		"os": "linux|variant|[variant.desktop]", "abi": "gnu|target-registry|target registry linux-amd64",
		"cpu": "generic-amd64|target-registry|target registry linux-amd64", "cpu-features": "sse2|target-registry|cpu generic-amd64",
		"pointer-width": "64|target-registry|target registry linux-amd64", "allocation-mode": "hosted|target-profile|target profile hosted",
		"bounded-memory": "permissive|compiler-default|default", "ownership-bookkeeping": "allowed|compiler-default|default",
	})
	selection, errs := ResolvePlanSelectionForProfile(manifest, "demo", "desktop", "small")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	selected := plan(linux, selection)
	expect(selected, map[string]string{
		"abi": "gnu|variant|variant.desktop", "cpu": "x86-64-v2|target|[target.demo].cpu", "profile": "hosted|target|target.demo",
		"allocation-mode":       "noalloc|target-variant|target.demo.variant.desktop.allocation",
		"bounded-memory":        "strict|target-variant|target.demo.variant.desktop.allocation",
		"ownership-bookkeeping": "forbidden|build-profile|profile.small",
	})
	if !strings.HasSuffix(selected["cpu-features"], "|variant|[variant.desktop].features") {
		t.Errorf("cpu-features = %q", selected["cpu-features"])
	}
	selection.CPU.CPU, selection.CPU.CPUScope = "raptorlake", "--cpu"
	constrained := linux
	constrained.MandatoryBoundedMemoryStrict = "platform safety rule"
	expect(plan(constrained, selection), map[string]string{
		"cpu": "raptorlake|command-line|--cpu", "bounded-memory": "strict|target-constraint|platform safety rule",
	})
	// The order is fixed, so output and diagnostics never vary.
	profile, _ := selection.ResolveTargetProfile(linux)
	cpu, _ := selection.ResolvePlatform(linux)
	first := selection.Provenance(linux, profile, cpu, "--target")
	if again := selection.Provenance(linux, profile, cpu, "--target"); !slices.Equal(first, again) || first[0].Origin != target.OriginCommandLine {
		t.Errorf("%+v, then %+v", first, again)
	}
}

// Precedence picks a value; it never makes an illegal combination legal. Each
// incompatible value is rejected in every scope that can set it.
// Rules: rules/platform/platform_model.md — §§ 6, 13.1, 20; rules/platform/target_profiles.md — § 41(2).
func TestIncompatibleSelectionsAreRejectedInEveryScope(t *testing.T) {
	const manifest = `[variant.desktop]
os = "linux"
arch = "amd64"
#variant

[target.demo]
kind = "library"
source = "."
#target

[target.demo.variant.desktop]
#both
`
	linux, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	every := []string{"#variant", "#target", "#both"}
	for _, test := range []struct {
		line, contains string
		scopes         []string
	}{
		{`cpu = "cortex-m4"`, "is not a CPU of target linux-amd64", every},
		{`features = ["neon"]`, "is not a CPU feature of target linux-amd64", every},
		{`abi = "msvc"`, "is not the ABI of target linux-amd64", every[:1]},
		{`profile = "rtos"`, "would reclassify it", every},
		{`profile = "baremetal"`, "would reclassify it", every},
		{`allocation = { mode = "embedded-arena" }`, "no provider is named", every},
		{`allocation = { mode = "hosted", provider = "acme" }`, "is not in the verified provider catalog", every},
	} {
		for _, scope := range test.scopes {
			selection, errs := ResolvePlanSelection(strings.Replace(manifest, scope, test.line, 1), "demo", "desktop")
			if len(errs) != 0 {
				t.Fatal(test.line, scope, errs)
			}
			_, err := selection.ResolveTargetProfile(linux)
			if err == nil {
				_, err = selection.ResolvePlatform(linux)
			}
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Errorf("%s in %s: %v", test.line, scope, err)
			}
		}
	}
}

// The CPU, the profile and the policies are resolved from the registry and
// their own selection only. No domain waits for another, so the order of
// resolution never matters, and the checks between them run on finished facts.
// Rules: rules/platform/platform_model.md — § 20.
func TestDomainsResolveIndependently(t *testing.T) {
	linux, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	cpus := []target.CPUSelection{{}, {CPU: "x86-64-v3"}, {Enable: []string{"aes"}, Disable: []string{"sse3"}}, {CPU: "cortex-m4"}}
	policies := []PlanSelection{{}, {AllocationMode: AllocationModeNoalloc}, {BoundedMemory: layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: "variant.a.allocation"}}, {Profile: "rtos"}}
	text := func(value any, err error) string { return fmt.Sprintf("%+v %v", value, err) }
	for _, cpu := range cpus {
		alone := text((PlanSelection{CPU: cpu}).ResolvePlatform(linux))
		for _, policy := range policies {
			together := policy
			together.CPU = cpu
			if got := text(together.ResolvePlatform(linux)); got != alone {
				t.Errorf("CPU %+v with %+v: %s, alone %s", cpu, policy, got, alone)
			}
			if got, want := text(together.ResolveTargetProfile(linux)), text(policy.ResolveTargetProfile(linux)); got != want {
				t.Errorf("profile %+v with %+v: %s, alone %s", policy, cpu, got, want)
			}
		}
	}
}

// Each scope takes over from the one before it, a mandatory rule of the
// platform stands above them all, and only an overridable fact changes.
// Rules: rules/platform/target_profiles.md — §§ 21, 25–27; rules/projects/projects.md — § 25(2).
func TestPlanPrecedenceAndMutability(t *testing.T) {
	linux, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	facts := func(definition target.Definition, selection PlanSelection) map[string]target.FactProvenance {
		t.Helper()
		profile, err := selection.ResolveTargetProfile(definition)
		if err != nil {
			t.Fatal(err)
		}
		cpu, err := selection.ResolvePlatform(definition)
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]target.FactProvenance{}
		for _, fact := range selection.Provenance(definition, profile, cpu, "--target") {
			result[fact.Fact] = fact
		}
		return result
	}
	// The scopes from the least to the most specific, with the CPU and the
	// policies that each one selects.
	steps := []struct {
		table, cpu, bounded, ownership string
		origin                         target.FactOrigin
	}{
		{"build", "", "", "forbidden", target.OriginProject},
		{"profile.small", "", "", "allowed", target.OriginBuildProfile},
		{"variant.desktop", "x86-64-v2", "strict", "forbidden", target.OriginVariant},
		{"target.demo", "x86-64-v3", "permissive", "allowed", target.OriginTarget},
		{"target.demo.variant.desktop", "x86-64-v4", "strict", "forbidden", target.OriginTargetVariant},
	}
	manifest := ""
	var last PlanSelection
	for _, step := range steps {
		manifest += "[" + step.table + "]\n"
		switch step.table {
		case "variant.desktop":
			manifest += "os = \"linux\"\narch = \"amd64\"\n"
		case "target.demo":
			manifest += "kind = \"library\"\nsource = \".\"\n"
		}
		manifest += "ownership_bookkeeping = \"" + step.ownership + "\"\n"
		if step.cpu != "" {
			manifest += "cpu = \"" + step.cpu + "\"\nallocation = { bounded_memory = \"" + step.bounded + "\" }\n"
		}
		selection, errs := ResolvePlanSelectionForProfile(manifest, "demo", "desktop", "small")
		if len(errs) != 0 {
			t.Fatalf("%s: %v", step.table, errs)
		}
		got := facts(linux, selection)
		if fact := got["ownership-bookkeeping"]; fact.Value != step.ownership || fact.Origin != step.origin || fact.Source != step.table {
			t.Errorf("%s: %+v", step.table, fact)
		}
		if step.cpu != "" && (got["cpu"].Value != step.cpu || got["cpu"].Origin != step.origin || got["bounded-memory"].Value != step.bounded || got["bounded-memory"].Origin != step.origin) {
			t.Errorf("%s: %+v, %+v", step.table, got["cpu"], got["bounded-memory"])
		}
		last = selection
	}
	last.CPU.CPU, last.CPU.CPUScope = "raptorlake", "--cpu"
	got := facts(linux, last)
	if got["cpu"].Value != "raptorlake" || got["cpu"].Origin != target.OriginCommandLine {
		t.Errorf("the command line: %+v", got["cpu"])
	}
	for name, want := range map[string]target.FactMutability{
		"triple": target.MutableDerived, "pointer-width": target.MutableDerived, "abi": target.MutableFixedByTarget,
		"profile": target.MutableFixedByTarget, "cpu": target.MutableOverridable, "ownership-bookkeeping": target.MutableOverridable,
	} {
		if got[name].Mutability != want {
			t.Errorf("%s is %s, want %s", name, got[name].Mutability, want)
		}
	}
	// A scope that allows what the platform forbids is an error, also when a
	// more specific scope forbids it again.
	forbidding := linux
	forbidding.MandatoryOwnershipBookkeepingForbidden = "platform safety rule"
	if _, err := last.ResolveTargetProfile(forbidding); err == nil || diagnostics.PlatformCauseOf(err) != diagnostics.UnsupportedCombination {
		t.Errorf("a mandatory rule was weakened: %v", err)
	}
	if fact := facts(forbidding, PlanSelection{})["ownership-bookkeeping"]; fact.Value != "forbidden" || fact.Mutability != target.MutableFixedByTarget || fact.Source != "platform safety rule" {
		t.Errorf("%+v", fact)
	}
}
