package layout

import "testing"

// Tuning changes only how code is optimized; a CPU or a feature changes what
// code may require, and so the plan.
// Rules: rules/platform/platform_model.md — §§ 6.3, 23.
func TestCPUFingerprintDomains(t *testing.T) {
	plain := fingerprintTestPlan(t)
	plain.CPU = CPUModel{Name: "a", Features: []string{"x"}}
	base := plain.Fingerprints()

	tuned := plain
	tuned.CPU.Tune, tuned.CPU.Codegen = "b", []string{"-mtune=b"}
	got := tuned.Fingerprints()
	if got.Optimization == base.Optimization {
		t.Error("tuning keeps the optimization fingerprint")
	}
	got.Optimization = base.Optimization
	if got != base {
		t.Errorf("tuning changed a semantic fingerprint:\n%+v\n%+v", base, got)
	}
	for name, cpu := range map[string]CPUModel{"name": {Name: "b", Features: []string{"x"}}, "features": {Name: "a", Features: []string{"x", "y"}}} {
		changed := plain
		changed.CPU = cpu
		got := changed.Fingerprints()
		if got.Architecture == base.Architecture || got.Plan == base.Plan {
			t.Errorf("%s does not reach the architecture and the plan", name)
		}
		if got.Layout != base.Layout || got.ABI != base.ABI || got.Memory != base.Memory {
			t.Errorf("%s changed a domain that does not depend on it", name)
		}
	}
}
