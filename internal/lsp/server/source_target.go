package server

import (
	"sec/internal/ast"
	platformtarget "sec/internal/platform/target"
)

// ProgramTarget returns the concrete target for a source file whose `#target`
// names an operating system or architecture. It is plan when plan satisfies
// them; otherwise the registered target that does and shares the most with
// plan, since a partial selector list is no target identity. A file without
// such a directive applies to every target.
// Rules: rules/foundations/attributes.md — §§ 15, 17(8), 79; rules/tooling/lsp.md — "Target-aware analysis".
func ProgramTarget(program *ast.Program, plan platformtarget.Target) (platformtarget.Target, bool) {
	if program == nil {
		return platformtarget.Target{}, false
	}
	for _, directive := range program.FileTargetDirectives() {
		os, arch := platformtarget.NormalizeOS(directive.OS), platformtarget.NormalizeArch(directive.Arch)
		if ast.UnrestrictedSelector("arch", arch) {
			arch = ""
		}
		if os == "" && arch == "" {
			continue
		}
		matches := func(target platformtarget.Target) bool {
			return (os == "" || os == target.OS) && (arch == "" || arch == target.Arch)
		}
		if matches(plan) {
			return plan, true
		}
		best, score := platformtarget.Target{OS: os, Arch: arch}, -1
		for _, definition := range platformtarget.Definitions() {
			candidate := platformtarget.Target{OS: definition.OS, Arch: definition.Arch}
			if !matches(candidate) {
				continue
			}
			shared := 0
			if candidate.Arch == plan.Arch {
				shared += 2
			}
			if candidate.OS == plan.OS {
				shared++
			}
			if shared > score {
				best, score = candidate, shared
			}
		}
		return best, true
	}
	return platformtarget.Target{}, false
}
