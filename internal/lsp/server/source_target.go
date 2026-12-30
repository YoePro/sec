package server

import (
	"sec/internal/ast"
	platformtarget "sec/internal/platform/target"
)

// ProgramTarget returns the target a source file selects with its
// `#target(os: ..., arch: ...)` directive, normalized through the shared
// target registry, or with a file-level `@target` that names an `os`. An
// architecture that is not named is "any". A file without such a directive
// applies to every target.
// Rules: rules/foundations/attributes.md — §§ 15, 17, 25; rules/tooling/lsp.md — "Target-aware analysis".
func ProgramTarget(program *ast.Program) (platformtarget.Target, bool) {
	if program == nil {
		return platformtarget.Target{}, false
	}
	for _, statement := range program.Statements {
		if directive, ok := statement.(*ast.TargetDirective); ok && directive != nil && directive.OS != "" {
			target := platformtarget.Target{OS: platformtarget.NormalizeOS(directive.OS), Arch: platformtarget.NormalizeArch(directive.Arch)}
			if target.Arch == "" {
				target.Arch = "any"
			}
			return target, true
		}
	}
	return platformtarget.Target{}, false
}
