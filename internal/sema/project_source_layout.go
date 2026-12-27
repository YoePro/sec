package sema

import (
	"fmt"
	"path/filepath"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/project"
	"sec/internal/sourceimports"
)

// ValidateProjectSourceLayout shares represented-source directory and import
// access validation between CLI and LSP before ordinary body analysis. Whole
// project discovery/validation remains a separate consumer of these rules.
// read supplies source text, so an editor can include unsaved files.
// Rules: rules/projects/projects.md — §§14,15,48(2);
// rules/projects/modules.md — §13 "internal module access".
func ValidateProjectSourceLayout(program *ast.Program, manifestPath string, read func(string) ([]byte, error)) []Error {
	if program == nil {
		return nil
	}
	absolute, err := filepath.Abs(manifestPath)
	if err != nil {
		return nil
	}
	root := filepath.Dir(filepath.Dir(absolute))
	var failures []Error
	directories := map[string]bool{}
	for _, statement := range program.Statements {
		var token lexer.Token
		var failure error
		var arguments map[string]string
		switch declaration := statement.(type) {
		case *ast.ModuleStatement:
			token = declaration.NameToken
			if token.Line == 0 {
				token = declaration.Token
			}
			if token.File == "" {
				continue
			}
			var directory string
			directory, failure = project.SourceLocation(root, token.File)
			if failure == nil && directory != "" && !fixtureDirectory(directory) && userProvenance(program, token) && !directories[directory] {
				directories[directory] = true
				failures = append(failures, inconsistentSiblingModules(declaration.Path, token, read)...)
			}
			if expected := directoryModuleName(directory); failure == nil && expected != "" && declaration.Path != expected && declaration.Path != entryModuleName && !fileModule(token) && userProvenance(program, token) {
				endLine, endColumn := token.EndPosition()
				failures = append(failures, Error{ID: diagnostics.ImportedModuleMismatch, Severity: diagnostics.SeverityError,
					Message: fmt.Sprintf("source directory %s requires module %s, but this file declares module %s", directory, expected, declaration.Path),
					Help:    "Name the module after its directory, or move the file to the directory of its module.",
					File:    token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn})
			}
		case *ast.ImportStatement:
			token = declaration.PathToken
			if token.Line == 0 {
				token = declaration.Token
			}
			if token.File == "" {
				continue
			}
			if failure = project.ProjectImportAccess(root, token.File, declaration.Path); failure != nil {
				arguments = importArguments(declaration)
				arguments[importAccessArgument] = project.ImportAccessCause(declaration.Path)
			}
		default:
			continue
		}
		if failure == nil || !userProvenance(program, token) {
			continue
		}
		endLine, endColumn := token.EndPosition()
		failures = append(failures, Error{ID: diagnostics.ProjectSourceLayout, Severity: diagnostics.SeverityError,
			Arguments: arguments, Message: failure.Error(), Help: "Keep source modules in ordinary project directories or cmd child directories. Import an internal module only from its owning subtree; bin and .sec hold outputs and metadata.",
			File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn})
	}
	return failures
}

// ProjectModuleDirectory reports whether the directory of source is a module
// directory of the project at root, rather than fixture data or a location
// where no module may be.
// Rules: rules/projects/modules.md — §3; rules/projects/projects.md — §15.
func ProjectModuleDirectory(root, source string) bool {
	directory, err := project.SourceLocation(root, source)
	return err == nil && directory != "" && !fixtureDirectory(directory)
}

// userProvenance reports a source that the project owns, not the compiler.
// Rules: rules/projects/projects.md — § 15.
func userProvenance(program *ast.Program, token lexer.Token) bool {
	provenance := program.SourceProvenance[token.File]
	return provenance != ast.SourceCore && provenance != ast.SourceStdlib && provenance != ast.SourcePlatform
}

// directoryModuleName is the ModuleName that a project source directory
// requires: its final component. The project root follows the root-module
// rules, a directory below cmd holds an entry module, and tests/ itself is
// the test root; those return the empty string. An entry module may also
// declare `main` in any directory, because a Target names its own source.
// Rules: rules/projects/modules.md — §§ 3-4; rules/projects/projects.md —
// §§ 14, 15.2, 17(5); rules/tooling/testing.md — § 8.2.
func directoryModuleName(directory string) string {
	if directory == "" || directory == "." || directory == "tests" || strings.HasPrefix(directory, "cmd/") {
		return ""
	}
	if fixtureDirectory(directory) {
		return ""
	}
	return directory[strings.LastIndex(directory, "/")+1:]
}

// fixtureDirectory reports a directory at or below testdata. Its sources are
// standalone input for tests, not modules of the project.
// Rules: rules/projects/projects.md — § 15.6.
func fixtureDirectory(directory string) bool {
	for _, component := range strings.Split(directory, "/") {
		if component == "testdata" {
			return true
		}
	}
	return false
}

// fileModule reports a module that is one source file named after it, such as
// lexer/token.sec with `module token`. Import resolution accepts the path
// `lexer/token` for it, so it is no part of its directory's module.
// name is the module name in the file; main.sec with `module main` is an
// ordinary file of an entry module.
// Rules: rules/projects/modules.md — § 9.
func fileModule(name lexer.Token) bool {
	return name.Lexeme != "" && name.Lexeme != entryModuleName && filepath.Base(name.File) == name.Lexeme+".sec"
}

// inconsistentSiblingModules reports source files that share a directory but
// declare different modules. token is the module name in one of the files.
// Rules: rules/projects/modules.md — §§ 3-4, 21; rules/projects/projects.md — § 14(9).
func inconsistentSiblingModules(module string, token lexer.Token, read func(string) ([]byte, error)) []Error {
	if fileModule(token) {
		return nil
	}
	siblings, err := filepath.Glob(filepath.Join(filepath.Dir(token.File), "*.sec"))
	if err != nil {
		return nil
	}
	_, conflicts := sourceimports.ModuleConflicts(siblings, module, read)
	for _, conflict := range conflicts {
		if conflict.Missing || fileModule(conflict.Actual) {
			continue // The file reports its own missing declaration.
		}
		endLine, endColumn := token.EndPosition()
		return []Error{{ID: diagnostics.ImportedModuleMismatch, Severity: diagnostics.SeverityError,
			Message: fmt.Sprintf("source files of one directory declare different modules: this file declares %s, but %s declares %s", module, filepath.Base(conflict.Actual.File), conflict.Actual.Lexeme),
			Help:    "All source files in one directory form one module. Give them the same module name, or move the other file to its own directory.",
			File:    token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn,
			PreviousFile: conflict.Actual.File, PreviousLine: conflict.Actual.Line, PreviousColumn: conflict.Actual.Column,
			RelatedLabel: "inconsistent module declaration"}}
	}
	return nil
}
