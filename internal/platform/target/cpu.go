package target

import (
	"maps"
	"slices"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// CPUSelection is what a project and an invocation ask for. Empty fields take
// the target's defaults. The Scope fields name where a value was written.
// Rules: rules/platform/platform_model.md — §§ 6, 20.
type CPUSelection struct {
	CPU, CPUScope   string
	Tune, TuneScope string
	// Enable and Disable change the features of the selected CPU.
	Enable, Disable []string
	FeatureScope    string
}

// cpuDefinition is one processor: its code generator name and every modelled
// feature it has beyond the architecture's baseline.
type cpuDefinition struct {
	name, codegen string
	features      []string
}

// cpuFamily holds the processors and features of one architecture. The first
// processor is the default, so an omitted CPU never depends on the compiler's
// host. A baseline feature is part of the architecture's ABI.
type cpuFamily struct {
	cpus     []cpuDefinition
	baseline []string
	// features maps a feature to the features it directly requires. Feature
	// names are the code generator's.
	features map[string][]string
}

var amd64Level2 = []string{"cx16", "popcnt", "sse4.2"}
var amd64Level3 = append([]string{"avx2", "bmi", "bmi2", "f16c", "fma", "lzcnt", "movbe"}, amd64Level2...)

// cpuFamilies is the registry of processors by architecture. The generic
// processor has no code generator name: the code generator's own baseline for
// the target triple applies.
// Rules: rules/platform/platform_model.md — §§ 6.2, 7, 16.
var cpuFamilies = map[string]cpuFamily{
	"amd64": {
		cpus: []cpuDefinition{
			{name: "generic-amd64"},
			{"x86-64-v2", "x86-64-v2", amd64Level2},
			{"x86-64-v3", "x86-64-v3", amd64Level3},
			{"x86-64-v4", "x86-64-v4", append([]string{"avx512bw", "avx512cd", "avx512dq", "avx512vl"}, amd64Level3...)},
			{"raptorlake", "raptorlake", append([]string{"adx", "gfni", "sha", "vaes", "vpclmulqdq"}, amd64Level3...)},
		},
		baseline: []string{"sse2"},
		features: map[string][]string{
			"sse2": nil, "sse3": {"sse2"}, "ssse3": {"sse3"}, "sse4.1": {"ssse3"}, "sse4.2": {"sse4.1"},
			"avx": {"sse4.2"}, "avx2": {"avx"}, "f16c": {"avx"}, "fma": {"avx"},
			"avx512f": {"avx2", "f16c", "fma"}, "avx512bw": {"avx512f"}, "avx512cd": {"avx512f"}, "avx512dq": {"avx512f"}, "avx512vl": {"avx512f"},
			"aes": {"sse2"}, "pclmul": {"sse2"}, "sha": {"sse2"}, "gfni": {"sse2"}, "vaes": {"aes", "avx2"}, "vpclmulqdq": {"avx", "pclmul"},
			"adx": nil, "bmi": nil, "bmi2": nil, "cx16": nil, "lzcnt": nil, "movbe": nil, "popcnt": nil,
		},
	},
	"arm64": {
		cpus: []cpuDefinition{
			{name: "generic-arm64"},
			{"cortex-a72", "cortex-a72", []string{"aes", "crc", "sha2"}},
			{"cortex-a76", "cortex-a76", []string{"aes", "crc", "dotprod", "lse", "sha2"}},
		},
		baseline: []string{"neon"},
		features: map[string][]string{"neon": nil, "aes": {"neon"}, "crc": nil, "dotprod": {"neon"}, "lse": nil, "sha2": {"neon"}},
	},
	"armv6":     {cpus: []cpuDefinition{{name: "generic-armv6"}}},
	"armv7":     {cpus: []cpuDefinition{{name: "generic-armv7"}}},
	"riscv32":   {cpus: []cpuDefinition{{name: "generic-riscv32"}}},
	"riscv64":   {cpus: []cpuDefinition{{name: "generic-riscv64"}}},
	"cortex-m0": {cpus: []cpuDefinition{{name: "cortex-m0", codegen: "cortex-m0"}}},
	"cortex-m3": {cpus: []cpuDefinition{{name: "cortex-m3", codegen: "cortex-m3"}}},
	"cortex-m4": {cpus: []cpuDefinition{{name: "cortex-m4", codegen: "cortex-m4"}}},
	"cortex-m7": {cpus: []cpuDefinition{{name: "cortex-m7", codegen: "cortex-m7"}}},
}

// CPUs are the canonical names of the target's processors, the default first.
// Rules: rules/platform/platform_model.md — §§ 6.2, 16.
func (definition Definition) CPUs() []string {
	var names []string
	for _, cpu := range cpuFamilies[definition.Arch].cpus {
		names = append(names, cpu.name)
	}
	return names
}

// CPUArchitectures are the architectures that have a processor of this name.
// Rules: rules/platform/platform_model.md — §§ 6.2, 16.
func CPUArchitectures(name string) []string {
	var owners []string
	for _, arch := range slices.Sorted(maps.Keys(cpuFamilies)) {
		if slices.ContainsFunc(cpuFamilies[arch].cpus, func(cpu cpuDefinition) bool { return cpu.name == name }) {
			owners = append(owners, arch)
		}
	}
	return owners
}

// ResolveCPU turns a selection into the plan's processor. Precedence has
// already picked each value; here only compatibility decides, so no scope
// makes an illegal combination legal. The compiler's host is never read.
// Rules: rules/platform/platform_model.md — §§ 6, 20, 26.
func (definition Definition) ResolveCPU(selection CPUSelection) (layout.CPUModel, error) {
	family, target := cpuFamilies[definition.Arch], definition.OS+"-"+definition.Arch
	if len(family.cpus) == 0 {
		if selection.CPU != "" || selection.Tune != "" || len(selection.Enable)+len(selection.Disable) != 0 {
			return layout.CPUModel{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "target %s has no selectable CPU%s", target, inScope(selection.CPUScope))
		}
		return layout.CPUModel{}, nil
	}
	find := func(name, scope string) (cpuDefinition, error) {
		for _, cpu := range family.cpus {
			if cpu.name == name {
				return cpu, nil
			}
		}
		cause := diagnostics.UnknownDefinition
		if len(CPUArchitectures(name)) != 0 {
			cause = diagnostics.UnsupportedCombination
		}
		return cpuDefinition{}, diagnostics.PlatformErrorf(cause, "%q%s is not a CPU of target %s; use one of %s", name, inScope(scope), target, strings.Join(definition.CPUs(), ", "))
	}
	cpu := family.cpus[0]
	if selection.CPU != "" {
		found, err := find(selection.CPU, selection.CPUScope)
		if err != nil {
			return layout.CPUModel{}, err
		}
		cpu = found
	}
	scope := inScope(selection.FeatureScope)
	for _, feature := range append(slices.Clone(selection.Enable), selection.Disable...) {
		if _, known := family.features[feature]; !known {
			return layout.CPUModel{}, diagnostics.PlatformErrorf(featureCause(feature), "%q%s is not a CPU feature of target %s", feature, scope, target)
		}
	}
	wanted := family.closure(selection.Enable)
	for _, feature := range selection.Disable {
		if family.closure(family.baseline)[feature] {
			return layout.CPUModel{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "CPU feature %q%s cannot be disabled: every %s target requires it", feature, scope, definition.Arch)
		}
		if wanted[feature] {
			return layout.CPUModel{}, diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "CPU feature %q%s is disabled, but an enabled feature requires it", feature, scope)
		}
	}
	defaults := family.closure(append(slices.Clone(family.baseline), cpu.features...))
	resolved := map[string]bool{}
	for feature := range family.features {
		// A CPU's own feature goes when a feature it requires is disabled.
		needs := family.closure([]string{feature})
		available := (defaults[feature] || wanted[feature]) && !slices.ContainsFunc(selection.Disable, func(name string) bool { return needs[name] })
		if available {
			resolved[feature] = true
		}
	}
	model := layout.CPUModel{Name: cpu.name, Features: slices.Sorted(maps.Keys(resolved))}
	if cpu.codegen != "" {
		model.Codegen = append(model.Codegen, "-mcpu="+cpu.codegen)
	}
	var changes []string
	for _, feature := range slices.Sorted(maps.Keys(family.features)) {
		switch {
		case resolved[feature] && !defaults[feature]:
			changes = append(changes, "+"+feature)
		case defaults[feature] && !resolved[feature]:
			changes = append(changes, "-"+feature)
		}
	}
	if len(changes) != 0 {
		model.Codegen = append(model.Codegen, "-mattr="+strings.Join(changes, ","))
	}
	if selection.Tune != "" {
		tune, err := find(selection.Tune, selection.TuneScope)
		if err != nil {
			return layout.CPUModel{}, err
		}
		if tune.name != cpu.name && tune.codegen != "" {
			model.Tune = tune.name
			model.Codegen = append(model.Codegen, "-mtune="+tune.codegen)
		}
	}
	return model, nil
}

// featureCause tells a feature of another architecture from an unknown name.
// Rules: rules/platform/platform_model.md — §§ 6.4, 24.
func featureCause(feature string) diagnostics.PlatformCause {
	for _, family := range cpuFamilies {
		if _, known := family.features[feature]; known {
			return diagnostics.UnsupportedCombination
		}
	}
	return diagnostics.UnknownDefinition
}

// closure adds every feature that the given ones require.
// Rules: rules/platform/platform_model.md — § 6.4.
func (family cpuFamily) closure(features []string) map[string]bool {
	closed := map[string]bool{}
	var add func(string)
	add = func(feature string) {
		if closed[feature] {
			return
		}
		closed[feature] = true
		for _, required := range family.features[feature] {
			add(required)
		}
	}
	for _, feature := range features {
		add(feature)
	}
	return closed
}

func inScope(scope string) string {
	if scope == "" {
		return ""
	}
	return " (" + scope + ")"
}
