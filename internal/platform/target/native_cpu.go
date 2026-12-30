package target

import (
	"slices"
	"strings"

	"sec/internal/diagnostics"
)

// NativeCPU is the CPU name that asks for the computer the compiler runs on.
// Only an invocation may use it: a project that did would mean something
// else on every computer.
// Rules: rules/platform/platform_model.md — § 6.5.
const NativeCPU = "native"

// linuxCPUFlags maps the feature names of Linux to the registry's names, by
// architecture, where they differ.
var linuxCPUFlags = map[string]map[string]string{
	"amd64": {"pni": "sse3", "sse4_1": "sse4.1", "sse4_2": "sse4.2", "abm": "lzcnt", "bmi1": "bmi", "pclmulqdq": "pclmul", "sha_ni": "sha"},
	"arm64": {"asimd": "neon", "crc32": "crc", "atomics": "lse", "asimddp": "dotprod"},
}

// DiscoverCPU turns the host's processor, as Linux describes it in cpuinfo,
// into an ordinary selection: the registered CPU with the most features that
// the host has all of, and the host's other known features. The result is
// canonical; nothing later asks the host again.
// Rules: rules/platform/platform_model.md — §§ 6.5, 26.
func (definition Definition) DiscoverCPU(host Target, cpuinfo string) (CPUSelection, error) {
	if definition.OS != host.OS || definition.Arch != host.Arch {
		return CPUSelection{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "--cpu native describes this %s-%s computer, not target %s-%s; name a CPU of the target", host.OS, host.Arch, definition.OS, definition.Arch)
	}
	names, family := linuxCPUFlags[definition.Arch], cpuFamilies[definition.Arch]
	available := map[string]bool{}
	for _, line := range strings.Split(cpuinfo, "\n") {
		label, flags, found := strings.Cut(line, ":")
		if label = strings.TrimSpace(label); !found || label != "flags" && label != "Features" {
			continue
		}
		for _, flag := range strings.Fields(flags) {
			if name, renamed := names[flag]; renamed {
				flag = name
			}
			if _, known := family.features[flag]; known {
				available[flag] = true
			}
		}
		break
	}
	if len(available) == 0 {
		return CPUSelection{}, diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "--cpu native cannot read this computer's processor; name a CPU of target %s-%s", definition.OS, definition.Arch)
	}
	selection := CPUSelection{CPUScope: "--cpu native", FeatureScope: "--cpu native"}
	most := -1
	for _, cpu := range family.cpus {
		features := family.closure(append(slices.Clone(family.baseline), cpu.features...))
		missing := false
		for feature := range features {
			missing = missing || !available[feature]
		}
		if !missing && len(features) > most {
			selection.CPU, most = cpu.name, len(features)
		}
	}
	for feature := range available {
		// A virtual machine may show a feature without one that it requires.
		usable := true
		for required := range family.closure([]string{feature}) {
			usable = usable && available[required]
		}
		if usable {
			selection.Enable = append(selection.Enable, feature)
		}
	}
	slices.Sort(selection.Enable)
	return selection, nil
}
