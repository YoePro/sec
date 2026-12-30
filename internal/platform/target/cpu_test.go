package target

import (
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Every target has one generic processor until something is selected, and the
// compiler's host is never a default.
// Rules: rules/platform/platform_model.md — §§ 6.5, 20(4), 26.
func TestDefaultCPUIsTheTargetsOwn(t *testing.T) {
	for _, definition := range Definitions() {
		if definition.LLVMTriple == "" || definition.PointerWidthBits == 0 || strings.HasPrefix(definition.Arch, "wasm") || definition.OS == "unknown" {
			continue
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		if want := definition.CPUs(); len(want) == 0 || plan.CPU.Name != want[0] || plan.CPU.Tune != "" {
			t.Errorf("%s-%s: CPU %+v of %v", definition.OS, definition.Arch, plan.CPU, want)
		}
		if strings.HasPrefix(plan.CPU.Name, "generic-") && len(plan.CPU.Codegen) != 0 {
			t.Errorf("%s-%s: the generic CPU asks for %v", definition.OS, definition.Arch, plan.CPU.Codegen)
		}
	}
	if _, err := (Definition{OS: "linux", Arch: "amd64"}).ResolveCPU(CPUSelection{CPU: runtime.GOARCH}); err == nil {
		t.Error("the host's architecture is a CPU name")
	}
}

// Features close over what they require, and compatibility decides whatever
// scope a value came from.
// Rules: rules/platform/platform_model.md — §§ 6.2–6.4, 20.
func TestCPUResolution(t *testing.T) {
	amd64, _ := Find(Target{OS: "linux", Arch: "amd64"})
	for _, test := range []struct {
		name         string
		selection    CPUSelection
		has, lacks   []string
		codegen, err string
	}{
		{name: "default", has: []string{"sse2"}, lacks: []string{"sse3", "avx2"}},
		{name: "cpu", selection: CPUSelection{CPU: "x86-64-v3"}, has: []string{"avx2", "avx", "sse4.1", "fma"}, lacks: []string{"avx512f", "aes"}, codegen: "-mcpu=x86-64-v3"},
		{name: "enabled features bring what they need", selection: CPUSelection{Enable: []string{"avx2"}}, has: []string{"avx2", "avx", "sse4.2", "sse3"}, lacks: []string{"fma"},
			codegen: "-mattr=+avx,+avx2,+sse3,+sse4.1,+sse4.2,+ssse3"},
		{name: "a feature the CPU already has", selection: CPUSelection{CPU: "x86-64-v3", Enable: []string{"avx"}}, has: []string{"avx"}, codegen: "-mcpu=x86-64-v3"},
		{name: "disabling takes the CPU's dependents", selection: CPUSelection{CPU: "x86-64-v3", Disable: []string{"avx"}}, has: []string{"sse4.2", "bmi2"}, lacks: []string{"avx", "avx2", "fma", "f16c"},
			codegen: "-mcpu=x86-64-v3 -mattr=-avx,-avx2,-f16c,-fma"},
		{name: "tuning adds no feature", selection: CPUSelection{Tune: "raptorlake"}, has: []string{"sse2"}, lacks: []string{"sse3", "avx2"}, codegen: "-mtune=raptorlake"},
		{name: "tuning for the CPU itself", selection: CPUSelection{CPU: "raptorlake", Tune: "raptorlake"}, has: []string{"vaes"}, codegen: "-mcpu=raptorlake"},
		{name: "unknown", selection: CPUSelection{CPU: "cortex-m4", CPUScope: "--cpu"}, err: `"cortex-m4" (--cpu) is not a CPU of target linux-amd64; use one of generic-amd64, x86-64-v2, x86-64-v3, x86-64-v4, raptorlake`},
		{name: "unknown feature", selection: CPUSelection{Enable: []string{"neon"}}, err: `"neon" is not a CPU feature`},
		{name: "unknown tuning", selection: CPUSelection{Tune: "native"}, err: `"native" is not a CPU`},
		{name: "baseline", selection: CPUSelection{Disable: []string{"sse2"}}, err: "cannot be disabled"},
		{name: "conflict", selection: CPUSelection{Enable: []string{"avx2"}, Disable: []string{"sse4.1"}}, err: "an enabled feature requires it"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cpu, err := amd64.ResolveCPU(test.selection)
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Fatalf("got %v, want %q", err, test.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, feature := range test.has {
				if !cpu.Has(feature) {
					t.Errorf("lacks %s: %v", feature, cpu.Features)
				}
			}
			for _, feature := range test.lacks {
				if cpu.Has(feature) {
					t.Errorf("has %s: %v", feature, cpu.Features)
				}
			}
			if got := strings.Join(cpu.Codegen, " "); got != test.codegen {
				t.Errorf("code generator options %q, want %q", got, test.codegen)
			}
		})
	}
	wasm, _ := Find(Target{OS: "unknown", Arch: "wasm32"})
	if _, err := wasm.ResolveCPU(CPUSelection{CPU: "generic-amd64"}); err == nil {
		t.Error("WebAssembly accepted a CPU")
	}
}

// The registry claims nothing that LLVM does not know: every CPU has the
// modelled features, and every feature brings the ones it requires.
// Rules: rules/platform/platform_model.md — §§ 6.2, 6.4, 16.
func TestCPURegistryAgreesWithLLVM(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	attribute := regexp.MustCompile(`"target-features"="([^"]*)"`)
	features := func(triple string, options ...string) []string {
		t.Helper()
		command := exec.Command(clang, append([]string{"--target=" + triple, "-S", "-emit-llvm", "-x", "c", "-o", "-", "-"}, options...)...)
		command.Stdin = strings.NewReader("void f(void) {}\n")
		output, err := command.CombinedOutput()
		found := attribute.FindSubmatch(output)
		if err != nil || found == nil {
			t.Skipf("this clang does not generate code for %s: %v\n%s", triple, err, output)
		}
		return strings.Split(string(found[1]), ",")
	}
	for arch, option := range map[string]string{"amd64": "-march=", "arm64": "-mcpu="} {
		t.Run(arch, func(t *testing.T) {
			definition, _ := Find(Target{OS: "linux", Arch: arch})
			family := cpuFamilies[arch]
			for index, cpu := range family.cpus {
				model, err := definition.ResolveCPU(CPUSelection{CPU: cpu.name})
				if err != nil {
					t.Fatal(err)
				}
				var options []string
				if index != 0 {
					options = append(options, option+cpu.codegen)
				}
				known := features(definition.LLVMTriple, options...)
				for name := range family.features {
					if model.Has(name) != slices.Contains(known, "+"+name) {
						t.Errorf("%s: registry has %s = %t, LLVM says %v", cpu.name, name, model.Has(name), known)
					}
				}
			}
			if arch != "amd64" {
				return
			}
			for name := range family.features {
				known := features(definition.LLVMTriple, "-m"+name)
				for required := range family.closure([]string{name}) {
					if !slices.Contains(known, "+"+required) {
						t.Errorf("%s does not bring %s in LLVM: %v", name, required, known)
					}
				}
			}
		})
	}
}
