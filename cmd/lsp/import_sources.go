package main

import (
	"os"
	"path/filepath"

	"sec/internal/ast"
	"sec/internal/compiler/planning"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/sema"
)

// resolveSourceImportsForTarget loads the imports of the open document as the
// commands do, from the editor's text, and goes on after a problem. A test
// document is in the test view and every other file in the production view.
// Rules: rules/projects/modules.md — §§3,8–14; rules/errors/panic.md — §28(8);
// rules/tooling/lsp.md — "Snapshots"; rules/tooling/testing.md — §§8.1,25.2.
func resolveSourceImportsForTarget(program *ast.Program, sourceFile string, target platformtarget.Target, overlay sourceOverlay) []sema.Error {
	imports := planning.Imports{
		Target: target, Selection: lspSourceSelection(sourceFile, overlay, target), Sources: []string{sourceFile}, Document: sourceFile,
		Read:    overlayReader(overlay),
		Parse:   func(path string) (*ast.Program, bool) { return parseSourceInclude(path, overlay) },
		Unsaved: func(files []string) []string { return unsavedModuleSources(files, overlay) },
		Layout: func(program *ast.Program, sources []string) []sema.Error {
			return lspProjectSourceLayoutErrors(program, sources[0], overlay)
		},
		Mode: func(importer string) sema.CompilationMode {
			if sema.IsTestOnlySource(importer) {
				return sema.CompilationTest
			}
			return sema.CompilationProduction
		},
	}
	return imports.Load(program)
}

// unsavedModuleSources are the open documents without a file that declare the
// same module as files, in the same directory.
// Rules: rules/projects/modules.md — §3; rules/tooling/lsp.md — "Snapshots".
func unsavedModuleSources(files []string, overlay sourceOverlay) []string {
	directory := normalizedSourcePath(filepath.Dir(files[0]))
	module, known := "", false
	var unsaved []string
	for path := range overlay.Sources {
		if filepath.Ext(path) != ".sec" || filepath.Dir(path) != directory {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if !known {
			known = true
			if program, ok := parseSourceInclude(files[0], overlay); ok {
				module = programModulePath(program)
			}
		}
		if program, ok := parseSourceInclude(path, overlay); ok && module != "" && programModulePath(program) == module {
			unsaved = append(unsaved, path)
		}
	}
	return unsaved
}

// importSources returns the files of an imported module as every command sees
// them.
// Rules: rules/projects/projects.md — § 16; rules/projects/modules.md — §§ 8–9.
func importSources(path, sourceFile string) []string {
	files, _ := project.ImportSources(path, sourceFile)
	return files
}
