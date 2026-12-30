// Package targetplan resolves canonical scalar facts shared by legacy backends.
package targetplan

import (
	"fmt"
	"sec/internal/layout"
	platformtarget "sec/internal/platform/target"
)

// Plan resolves a triple by exact registry identity, without interpreting its
// architecture spelling. No triple is an error; the host is never assumed.
// Rules: rules/projects/projects.md — "Compilation plans and target lowering";
// rules/types/types.md — "int and uint"; correction5.md — target scalar facts.
func Plan(triple string) (layout.ResolvedScalarPlan, error) {
	for _, definition := range platformtarget.Definitions() {
		if triple != "" && definition.LLVMTriple == triple {
			return definition.ScalarPlan()
		}
	}
	return layout.ResolvedScalarPlan{}, fmt.Errorf("legacy lowering requires a canonical scalar plan for target %q", triple)
}
