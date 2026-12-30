package planning

import (
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/sourceimports"
)

// LoadCore marks the sources of program that belong to the compiler's core
// directory and, unless program is core itself, puts the core declarations
// before its own. parse supplies one source, or false to leave it out.
// Core's own tests are never part of another compilation.
// Rules: rules/library/core-library.md; rules/tooling/testing.md — §§ 4.3–4.4, 28.4;
// rules/tooling/lsp.md — § 4.2.
func LoadCore(program *ast.Program, directory string, parse func(path string) (*ast.Program, bool)) {
	if program == nil {
		return
	}
	markCoreSources(program, directory)
	if ContainsCore(program) {
		return
	}
	files, err := filepath.Glob(filepath.Join(directory, "*.sec"))
	if err != nil {
		return
	}
	files = slices.DeleteFunc(files, func(file string) bool { return strings.HasSuffix(file, "_test.sec") })
	slices.Sort(files)
	core := &ast.Program{}
	for _, file := range files {
		source, ok := parse(file)
		if !ok {
			continue
		}
		core.Statements = append(core.Statements, source.Statements...)
		program.RecoveredSyntax = append(program.RecoveredSyntax, source.RecoveredSyntax...)
		program.Documentation = append(program.Documentation, source.Documentation...)
	}
	markCoreSources(core, directory)
	for file, provenance := range core.SourceProvenance {
		if program.SourceProvenance == nil {
			program.SourceProvenance = map[string]ast.SourceProvenance{}
		}
		program.SourceProvenance[file] = provenance
	}
	program.Statements = append(core.Statements, program.Statements...)
}

// markCoreSources is the loader's trust boundary. A resolved path inside the
// compiler's core directory becomes explicit provenance; Sema never grants a
// privilege from how a path is spelled.
// Rules: rules/library/core-library.md.
func markCoreSources(program *ast.Program, directory string) {
	root, ok := resolvedPath(directory)
	if !ok {
		return
	}
	decided := map[string]bool{"": true}
	for _, statement := range program.Statements {
		file := sourceimports.StatementFile(statement)
		if decided[file] {
			continue
		}
		decided[file] = true
		path, ok := resolvedPath(file)
		if !ok {
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		if program.SourceProvenance == nil {
			program.SourceProvenance = map[string]ast.SourceProvenance{}
		}
		program.SourceProvenance[file] = ast.SourceCore
	}
}

// ContainsCore reports whether program holds core sources already, so they
// are not loaded a second time.
// Rules: rules/library/core-library.md.
func ContainsCore(program *ast.Program) bool {
	for _, statement := range program.Statements {
		file := filepath.ToSlash(filepath.Clean(sourceimports.StatementFile(statement)))
		if strings.Contains(file, "/sec/core/") || strings.HasPrefix(file, "sec/core/") {
			return true
		}
	}
	return false
}

// resolvedPath is an absolute path without symbolic links where they resolve.
// Rules: rules/library/core-library.md.
func resolvedPath(path string) (string, bool) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	return absolute, true
}
