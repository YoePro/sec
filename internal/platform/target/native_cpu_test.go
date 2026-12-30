package target

import (
	"strings"
	"testing"
)

// A host description becomes a registered CPU and features. It is refused for
// another target and when it says nothing.
// Rules: rules/platform/platform_model.md — §§ 6.5, 26.
func TestNativeCPUDiscovery(t *testing.T) {
	amd64, arm64 := Target{OS: "linux", Arch: "amd64"}, Target{OS: "linux", Arch: "arm64"}
	const level2 = "sse2 pni ssse3 sse4_1 sse4_2 popcnt cx16"
	const level3 = level2 + " avx avx2 f16c fma bmi1 bmi2 abm movbe"
	for _, test := range []struct {
		name         string
		target, host Target
		cpuinfo      string
		cpu          string
		has, lacks   string
		err          string
	}{
		{name: "old", target: amd64, host: amd64, cpuinfo: "processor\t: 0\nflags\t\t: fpu sse2\n", cpu: "generic-amd64", has: "sse2", lacks: "sse3"},
		{name: "level and more", target: amd64, host: amd64, cpuinfo: "flags : " + level3 + " aes pclmulqdq sha_ni\n", cpu: "x86-64-v3", has: "avx2 aes pclmul sha", lacks: "avx512f vaes"},
		{name: "feature without its base", target: amd64, host: amd64, cpuinfo: "flags : " + level2 + " avx2\n", cpu: "x86-64-v2", has: "sse4.2", lacks: "avx avx2"},
		{name: "arm", target: arm64, host: arm64, cpuinfo: "Features\t: fp asimd aes sha2 crc32 atomics\n", cpu: "cortex-a72", has: "neon lse", lacks: "dotprod"},
		{name: "another target", target: arm64, host: amd64, cpuinfo: "flags : " + level3, err: "not target linux-arm64"},
		{name: "no description", target: amd64, host: amd64, cpuinfo: "", err: "cannot read"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, _ := Find(test.target)
			selection, err := definition.DiscoverCPU(test.host, test.cpuinfo)
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Fatalf("%v, want %q", err, test.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cpu, err := definition.ResolveCPU(selection)
			if err != nil || cpu.Name != test.cpu {
				t.Fatalf("%+v, %v", cpu, err)
			}
			for _, feature := range strings.Fields(test.has) {
				if !cpu.Has(feature) {
					t.Errorf("lacks %s: %v", feature, cpu.Features)
				}
			}
			for _, feature := range strings.Fields(test.lacks) {
				if cpu.Has(feature) {
					t.Errorf("has %s: %v", feature, cpu.Features)
				}
			}
		})
	}
}
