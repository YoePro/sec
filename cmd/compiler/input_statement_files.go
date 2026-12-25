package main

import (
	"path/filepath"
	"sort"

	"sec/internal/ast"
)

// inputStatementFiles remembers which source file each top-level statement of
// the command input came from. A directory input also walks into the
// directories of the modules it imports; those files must enter the program
// once, as the qualified imported module, never also as unqualified input.
var inputStatementFiles = map[ast.Statement]string{}

// recordInputStatements notes the file of statements appended to the input
// program.
// Rules: rules/projects/modules.md — §§ 8–9, 13 (one module identity per file).
func recordInputStatements(file string, statements []ast.Statement) {
	path, err := filepath.Abs(file)
	if err != nil {
		path = file
	}
	for _, statement := range statements {
		inputStatementFiles[statement] = path
	}
}

// sortInputStatementsByFile orders the input program by source path. The order
// of the command line and of sibling discovery then never decides which of two
// conflicting declarations is reported.
// Rules: rules/projects/modules.md — "Source directory and module membership"
// (source file order carries no meaning).
func sortInputStatementsByFile(program *ast.Program) {
	sort.SliceStable(program.Statements, func(i, j int) bool {
		return inputStatementFiles[program.Statements[i]] < inputStatementFiles[program.Statements[j]]
	})
}

// dropImportedInputFiles removes from program the input statements whose file
// an import is about to load as a qualified module, and reports the removed
// statements so the import loop skips them.
// Rules: rules/projects/modules.md — §§ 8–9, 13 (one module identity per file).
func dropImportedInputFiles(program *ast.Program, sourcePaths []string, removed map[ast.Statement]bool) {
	if len(inputStatementFiles) == 0 {
		return
	}
	imported := map[string]bool{}
	for _, path := range sourcePaths {
		if abs, err := filepath.Abs(path); err == nil {
			imported[abs] = true
		}
	}
	kept := program.Statements[:0]
	for _, statement := range program.Statements {
		if file, ok := inputStatementFiles[statement]; ok && imported[file] {
			removed[statement] = true
			delete(inputStatementFiles, statement)
			continue
		}
		kept = append(kept, statement)
	}
	program.Statements = kept
}
