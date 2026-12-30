package layout

import "slices"

// CPUModel is the resolved processor of a plan: the CPU whose instructions
// generated code may require, its features, and an optional CPU to tune for.
// It is the primary processor of the plan. An accelerator would be a separate
// model with its own facts, never a feature of this one.
// The zero value belongs to a target without a registered CPU.
// Rules: rules/platform/platform_model.md — §§ 6, 8, 9.
type CPUModel struct {
	// Name is the canonical CPU name.
	Name string
	// Features are the available features, dependencies included, in order.
	Features []string
	// Tune is the canonical name of the CPU to schedule for. It never adds a
	// feature; empty tunes for Name.
	Tune string
	// Codegen are the code generator's options for this processor.
	Codegen []string
}

// Has reports whether generated code may use a CPU feature.
// Rules: rules/platform/platform_model.md — § 6.4.
func (cpu CPUModel) Has(feature string) bool {
	return slices.Contains(cpu.Features, feature)
}
