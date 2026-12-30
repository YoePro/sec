package planning

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

const cpuManifest = `[project]
name = "demo"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[variant.desktop]
os = "linux"
arch = "amd64"
cpu = "x86-64-v2"

[target.demo]
kind = "library"
source = "."
variants = ["desktop"]
features = ["avx2"]

[target.demo.variant.desktop]
cpu = "x86-64-v3"
`

// The most specific scope decides the CPU, the invocation comes before the
// manifest, and `@target(cpu:)` reads the same CPU as the plan.
// Rules: rules/platform/platform_model.md — §§ 6.5, 20; rules/projects/projects.md — §§ 19(7), 25(2);
// rules/foundations/attributes.md — § 17.
func TestCPUSelectionPrecedence(t *testing.T) {
	platform := platformtarget.Target{OS: "linux", Arch: "amd64"}
	definition, _ := platformtarget.Find(platform)
	for _, test := range []struct {
		name          string
		request       Request
		cpu, contains string
	}{
		{"no project", Request{}, "generic-amd64", ""},
		{"variant", Request{Manifest: cpuManifest, ManifestPath: ".sec/sec.toml", Variant: "desktop"}, "x86-64-v2", ""},
		{"target and variant", Request{Manifest: cpuManifest, ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop"}, "x86-64-v3", ""},
		{"invocation", Request{Manifest: cpuManifest, ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop", CPU: "raptorlake"}, "raptorlake", ""},
		{"incompatible invocation", Request{Manifest: cpuManifest, ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop", CPU: "cortex-m4"}, "", `"cortex-m4" (--cpu) is not a CPU of target linux-amd64`},
		{"incompatible manifest", Request{Manifest: strings.Replace(cpuManifest, `"x86-64-v3"`, `"cortex-a72"`, 1), ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop"}, "", `([target.demo.variant.desktop].cpu)`},
		{"another ABI", Request{Manifest: strings.Replace(cpuManifest, "cpu = \"x86-64-v2\"", "abi = \"musl\"", 1), ManifestPath: ".sec/sec.toml", Variant: "desktop"}, "", `[variant.desktop].abi "musl" is not the ABI of target linux-amd64, which is "gnu"`},
		{"the platform's ABI", Request{Manifest: strings.Replace(cpuManifest, "cpu = \"x86-64-v2\"", "abi = \"gnu\"", 1), ManifestPath: ".sec/sec.toml", Variant: "desktop"}, "generic-amd64", ""},
		{"not a name", Request{Manifest: strings.Replace(cpuManifest, `"x86-64-v3"`, `3`, 1), ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop"}, "", "is not a CPU name"},
		{"features twice", Request{Manifest: strings.Replace(cpuManifest, `["avx2"]`, `["avx2", "avx2"]`, 1), ManifestPath: ".sec/sec.toml", Target: "demo", Variant: "desktop"}, "", "[target.demo].features must be a list of distinct"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.request.Platform = platform
			plan, problems := test.request.ScalarPlan(definition)
			if test.contains != "" {
				if len(problems) == 0 || !strings.Contains(problems[0].Message, test.contains) {
					t.Fatalf("problems = %v, want %q", problems, test.contains)
				}
				return
			}
			if len(problems) != 0 || plan.CPU.Name != test.cpu {
				t.Fatalf("CPU %+v, %v", plan.CPU, problems)
			}
			if want := test.request.Target != ""; plan.CPU.Has("avx2") != want {
				t.Errorf("avx2 = %t in %v", !want, plan.CPU.Features)
			}
			if selection, _ := test.request.SourceSelection(); selection.Target["cpu"] != test.cpu {
				t.Errorf("@target reads CPU %q, the plan has %q", selection.Target["cpu"], test.cpu)
			}
		})
	}
}

// A selection that no target can match is an error wherever it is written,
// and one that another target matches is not.
// Rules: rules/foundations/attributes.md — § 20(4).
func TestImpossibleTargetSelection(t *testing.T) {
	for selectors, reason := range map[string]string{
		`os: "plan9"`:                        `"plan9" is not an operating system`,
		`arch: "mips"`:                       `"mips" is not an architecture`,
		`cpu: "cortex-m44"`:                  `"cortex-m44" is not a CPU`,
		`arch: "amd64", cpu: "cortex-m4"`:    `CPU "cortex-m4" belongs to cortex-m4, not to arch "amd64"`,
		`cpu: "raptorlake", arch: "arm64"`:   `CPU "raptorlake" belongs to amd64, not to arch "arm64"`,
		`os: "darwin"`:                       "",
		`os: "windows", arch: "arm64"`:       "",
		`arch: "arm64", cpu: "cortex-a72"`:   "",
		`arch: "arm32", cpu: "cortex-m4"`:    "",
		`cpu: "cortex-m7"`:                   "",
		`device: "ctrl", board: "bench-one"`: "",
	} {
		for form, source := range map[string]string{
			"statement": "module main\n\n@target(%s)\nfn Chosen() int { return 1 }\n",
			"file":      "@target(%s)\n\nmodule main\n\nfn Chosen() int { return 1 }\n",
		} {
			t.Run(form+" "+selectors, func(t *testing.T) {
				program := parser.New(lexer.NewWithFile(fmt.Sprintf(source, selectors), "main.sec")).Parse().Program
				selection, _ := Request{Platform: platformtarget.Target{OS: "linux", Arch: "amd64"}}.SourceSelection()
				analyzer := sema.NewAnalyzer()
				analyzer.SetSourceSelection(selection)
				var found []sema.Error
				for _, problem := range analyzer.Analyze(program) {
					if problem.ID == diagnostics.ImpossibleTargetSelection {
						found = append(found, problem)
					}
				}
				if reason == "" && len(found) != 0 || reason != "" && (len(found) != 1 || !strings.Contains(found[0].Message, reason)) {
					t.Errorf("got %+v, want %q", found, reason)
				}
			})
		}
	}
}

// The host is asked only for `native`, and only the invocation may say it.
// Rules: rules/platform/platform_model.md — §§ 6.5, 26.
func TestHostCPUIsAskedOnlyForNative(t *testing.T) {
	platform := platformtarget.Target{OS: "linux", Arch: "amd64"}
	definition, _ := platformtarget.Find(platform)
	asked := 0
	request := Request{Platform: platform, Manifest: cpuManifest, ManifestPath: ".sec/sec.toml", Variant: "desktop", Host: func() (platformtarget.Target, string) {
		asked++
		return platform, "flags : sse2\n"
	}}
	if plan, problems := request.ScalarPlan(definition); len(problems) != 0 || plan.CPU.Name != "x86-64-v2" || asked != 0 {
		t.Errorf("%+v, %v, host asked %d times", plan.CPU, problems, asked)
	}
	request.Manifest = strings.Replace(cpuManifest, `"x86-64-v2"`, `"native"`, 1)
	if _, problems := request.ScalarPlan(definition); len(problems) == 0 || asked != 0 {
		t.Errorf("the manifest took native: %v, host asked %d times", problems, asked)
	}
	request.Manifest, request.CPU = cpuManifest, "native"
	if plan, problems := request.ScalarPlan(definition); len(problems) != 0 || plan.CPU.Name != "generic-amd64" || asked == 0 {
		t.Errorf("%+v, %v", plan.CPU, problems)
	}
}

// The registry's name and the environment of the target triple name the same
// ABI; any other name is refused.
// Rules: rules/projects/projects.md — § 19(7b).
func TestVariantABINames(t *testing.T) {
	platform := platformtarget.Target{OS: "linux", Arch: "riscv64"}
	definition, _ := platformtarget.Find(platform)
	for abi, valid := range map[string]bool{"lp64d": true, "gnu": true, "musl": false, "lp64": false} {
		manifest := "[variant.board]\nos = \"linux\"\narch = \"riscv64\"\nabi = \"" + abi + "\"\n"
		_, problems := Request{Platform: platform, Manifest: manifest, ManifestPath: ".sec/sec.toml", Variant: "board"}.ScalarPlan(definition)
		if (len(problems) == 0) != valid {
			t.Errorf("abi %q: %v", abi, problems)
		}
	}
}
