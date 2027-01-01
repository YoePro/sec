package secmlir

import (
	"testing"

	"sec/internal/layout"
)

// TestProcessorModuleAttributes preserves code-generation requirements in
// pre-ABI target metadata, including negative features and tuning-only plans.
// Rules: rules/platform/platform_model.md — §§ 6, 8–9;
// rules/platform/inline_assembly.md — § 115.
func TestProcessorModuleAttributes(t *testing.T) {
	for _, test := range []struct {
		name    string
		options []string
		want    string
	}{
		{"baseline", nil, ""},
		{"cpu", []string{"-mcpu=x86-64-v2"}, `sec.processor_cpu = "x86-64-v2", `},
		{"features", []string{"-mattr=+popcnt,-avx"}, `sec.processor_features = "+popcnt,-avx", `},
		{"tuning", []string{"-mtune=raptorlake"}, `sec.processor_tune = "raptorlake", `},
		{"canonical order", []string{"-mtune=raptorlake", "-mattr=-popcnt", "-mcpu=x86-64-v2"}, `sec.processor_cpu = "x86-64-v2", sec.processor_features = "-popcnt", sec.processor_tune = "raptorlake", `},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := processorModuleAttributes(layout.CPUModel{Codegen: test.options})
			if err != nil || got != test.want {
				t.Fatalf("got %s, %v; want %s", got, err, test.want)
			}
		})
	}
	for _, option := range [][]string{{"-unknown=x"}, {"-mcpu="}, {"-mtune"}, {"-mcpu=a", "-mcpu=b"}} {
		if got, err := processorModuleAttributes(layout.CPUModel{Codegen: option}); err == nil || got != "" {
			t.Fatalf("unrepresentable processor silently accepted: %v: %s %v", option, got, err)
		}
	}
}
