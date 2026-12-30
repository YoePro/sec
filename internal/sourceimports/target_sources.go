package sourceimports

import (
	"bytes"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// ProgramMatchesTarget reports whether a source file's `#target` or file-level
// `@target` admits target. Only `os` and `arch` are decided here; Sema decides
// the other selectors from the plan. A file without a directive always matches.
// Rules: rules/foundations/attributes.md — §§ 15, 17, 25;
// rules/platform/platform_model.md — § 22; rules/projects/modules.md — § 3.
func ProgramMatchesTarget(program *ast.Program, target platformtarget.Target) bool {
	for _, directive := range program.FileTargetDirectives() {
		os, arch := platformtarget.NormalizeOS(directive.OS), platformtarget.NormalizeArch(directive.Arch)
		if os != "" && target.OS != "" && os != target.OS {
			return false
		}
		if arch != "" && (directive.Canonical || arch != "any") && target.Arch != "" && arch != target.Arch {
			return false
		}
	}
	return true
}

// TargetSources keeps the module sources that belong to target. read supplies
// the text, which for the editor includes unsaved changes; a file that cannot
// be read is kept, so that loading it reports the error.
// Rules: rules/platform/platform_model.md — § 22; rules/projects/modules.md — §§ 3, 9.
func TargetSources(files []string, target platformtarget.Target, read func(string) ([]byte, error)) []string {
	selected := []string{}
	var resolver *project.SourceModuleResolver
	for _, file := range files {
		if resolver == nil {
			resolver = project.NewSourceModuleResolver(project.CompilerSourceRootFor(files...), "")
		}
		if !resolver.PlatformSourceMatches(file, target) {
			continue
		}
		if data, err := read(file); err == nil && (bytes.Contains(data, []byte("#target")) || bytes.Contains(data, []byte("@target"))) {
			if !ProgramMatchesTarget(parser.New(lexer.NewWithFile(string(data), file)).Parse().Program, target) {
				continue
			}
		}
		selected = append(selected, file)
	}
	return selected
}
