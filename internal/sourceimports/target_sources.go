package sourceimports

import (
	"bytes"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// TargetSources divides the sources of a module into those that belong to
// target and those that their `#target` excludes. fileActive is the plan's
// source selection. read supplies the text, which for the editor includes
// unsaved changes; a file that cannot be read is kept, so that loading it
// reports the error. A file of another platform's package tree is in neither.
// Rules: rules/platform/platform_model.md — § 22; rules/projects/modules.md — §§ 3, 9;
// rules/foundations/attributes.md — §§ 13, 31.
func TargetSources(files []string, target platformtarget.Target, read func(string) ([]byte, error), fileActive func(*ast.Program) bool) (selected, excluded []string) {
	selected = []string{}
	var resolver *project.SourceModuleResolver
	for _, file := range files {
		if resolver == nil {
			resolver = project.NewSourceModuleResolver(project.CompilerSourceRootFor(files...), "")
		}
		if !resolver.PlatformSourceMatches(file, target) {
			continue
		}
		// Only a file that mentions a directive can have one.
		if data, err := read(file); err == nil && (bytes.Contains(data, []byte("#target")) || bytes.Contains(data, []byte("@target"))) &&
			!fileActive(parser.New(lexer.NewWithFile(string(data), file)).Parse().Program) {
			excluded = append(excluded, file)
			continue
		}
		selected = append(selected, file)
	}
	return selected, excluded
}
