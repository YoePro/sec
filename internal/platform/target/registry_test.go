package target

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"sec/internal/layout"
)

// The registry is complete before anything is resolved from it: identities
// are unique, and every CPU and requirement names a registered feature
// without a cycle.
// Rules: rules/platform/platform_model.md — §§ 6.4, 16, 20, 27.
func TestRegistryIsConsistent(t *testing.T) {
	seen := map[Target]bool{}
	for _, definition := range Definitions() {
		identity := Target{OS: definition.OS, Arch: definition.Arch}
		if seen[identity] {
			t.Errorf("%s is registered twice", identity)
		}
		seen[identity] = true
	}
	for arch, family := range cpuFamilies {
		names := map[string]bool{}
		for _, cpu := range family.cpus {
			if names[cpu.name] {
				t.Errorf("%s: CPU %s is registered twice", arch, cpu.name)
			}
			names[cpu.name] = true
			for _, feature := range cpu.features {
				if _, known := family.features[feature]; !known {
					t.Errorf("%s: CPU %s has unknown feature %s", arch, cpu.name, feature)
				}
			}
		}
		for feature, required := range family.features {
			for _, name := range required {
				if _, known := family.features[name]; !known {
					t.Errorf("%s: %s requires unknown feature %s", arch, feature, name)
				}
				if family.closure([]string{name})[feature] {
					t.Errorf("%s: %s and %s require each other", arch, feature, name)
				}
			}
		}
	}
}

// A plan belongs to its generation: changing one, or the copy of the registry
// a caller holds, reaches neither the registry nor a later plan.
// Rules: rules/platform/platform_model.md — §§ 16, 21.
func TestPlansShareNoMutableState(t *testing.T) {
	for _, listed := range Definitions() {
		first, err := listed.ScalarPlan()
		if err != nil {
			continue
		}
		want, fingerprints := listed.OS+"-"+listed.Arch, first.Fingerprints()
		held := Definitions()
		for index := range held {
			held[index].ABI, held[index].Arch = "changed", "changed"
		}
		for index := range first.CPU.Features {
			first.CPU.Features[index] = "changed"
		}
		for index := range first.CPU.Codegen {
			first.CPU.Codegen[index] = "changed"
		}
		for index := range first.AddressDomains {
			first.AddressDomains[index].Identity = "changed"
		}
		for representation := range first.Alignments {
			first.Alignments[representation] = 1
		}
		definition, found := Find(Target{OS: listed.OS, Arch: listed.Arch})
		if !found {
			t.Fatalf("%s left the registry", want)
		}
		second, err := definition.ScalarPlan()
		if err != nil || second.Fingerprints() != fingerprints {
			t.Errorf("%s: a changed plan reached the next one (%v)", want, err)
		}
	}
}

// Neither the order of the registry nor of a selection decides a result.
// Rules: rules/platform/platform_model.md — § 27.
func TestResolutionIsOrderIndependent(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	registry := Definitions()
	amd64, _ := Find(Target{OS: "linux", Arch: "amd64"})
	enable := []string{"vaes", "bmi2", "avx512vl", "lzcnt", "sha"}
	want, err := amd64.ResolveCPU(CPUSelection{Enable: enable, Disable: []string{"movbe", "cx16"}})
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		random.Shuffle(len(registry), func(i, j int) { registry[i], registry[j] = registry[j], registry[i] })
		for _, definition := range Definitions() {
			got, err := resolveIdentity(registry, Target{OS: definition.OS, Arch: definition.Arch})
			if err != nil || got.LLVMTriple != definition.LLVMTriple {
				t.Fatalf("%s-%s resolved to %s (%v)", definition.OS, definition.Arch, got.LLVMTriple, err)
			}
		}
		shuffled := slices.Clone(enable)
		random.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		got, err := amd64.ResolveCPU(CPUSelection{Enable: shuffled, Disable: []string{"cx16", "movbe"}})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: %+v, want %+v (%v)", shuffled, got, want, err)
		}
	}
}

// A changed definition reaches only the plans that use it, and in them only
// the domains that depend on it. The fingerprints are what a cache compares.
// Rules: rules/platform/platform_model.md — §§ 23, 25.
func TestDefinitionChangeReachesOnlyItsPlans(t *testing.T) {
	plans := func(registry []Definition) map[string]layout.PlanFingerprints {
		result := map[string]layout.PlanFingerprints{}
		for _, definition := range registry {
			if plan, err := definition.ScalarPlan(); err == nil {
				result[definition.OS+"-"+definition.Arch] = plan.Fingerprints()
			}
		}
		return result
	}
	before := plans(Definitions())
	// changed lists the domains of each plan that a change reaches.
	changed := func(after map[string]layout.PlanFingerprints) map[string][]string {
		result := map[string][]string{}
		for name, was := range before {
			old, new := reflect.ValueOf(was), reflect.ValueOf(after[name])
			for index := range old.NumField() {
				if old.Field(index).String() != new.Field(index).String() {
					result[name] = append(result[name], old.Type().Field(index).Name)
				}
			}
		}
		return result
	}
	edit := func(os, arch string, change func(*Definition)) []Definition {
		registry := Definitions()
		for index := range registry {
			if registry[index].OS == os && registry[index].Arch == arch {
				change(&registry[index])
			}
		}
		return registry
	}
	for _, test := range []struct {
		name  string
		after func() map[string]layout.PlanFingerprints
		want  map[string][]string
	}{
		{"nothing", func() map[string]layout.PlanFingerprints { return plans(Definitions()) }, map[string][]string{}},
		{"support", func() map[string]layout.PlanFingerprints {
			return plans(edit("linux", "arm64", func(d *Definition) { d.CanLink, d.Status = true, Implemented }))
		}, map[string][]string{}},
		{"ABI", func() map[string]layout.PlanFingerprints {
			return plans(edit("linux", "arm64", func(d *Definition) { d.ABI = "musl" }))
		}, map[string][]string{"linux-arm64": {"ABI", "Link", "Plan"}}},
		{"CPU", func() map[string]layout.PlanFingerprints {
			family := cpuFamilies["cortex-m4"]
			defer func() { cpuFamilies["cortex-m4"] = family }()
			extended := family
			extended.features, extended.baseline = map[string][]string{"dsp": nil}, []string{"dsp"}
			cpuFamilies["cortex-m4"] = extended
			return plans(Definitions())
		}, map[string][]string{"baremetal-cortex-m4": {"Architecture", "Plan"}, "freertos-cortex-m4": {"Architecture", "Plan"}}},
	} {
		if got := changed(test.after()); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s changed %v, want %v", test.name, got, test.want)
		}
	}
}
