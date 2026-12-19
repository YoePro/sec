package main

import (
	"bytes"
	"os"
	"path/filepath"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/project"
	"sec/internal/sema"
)

// cliCompilationMode is the mode of the plan being compiled: production for
// every command except the TestCompilationPlan of `sec test`.
// Rules: rules/tooling/testing.md — §§ 3.1, 26.1.
var cliCompilationMode = sema.CompilationProduction

// resolveStdlibImportsWithSources loads the source closure for one target.
// Rules: rules/projects/modules.md — §§3,8–9,13.
func resolveStdlibImportsWithSources(program *ast.Program, target CompilerTarget, sourceFiles []string) {
	// TODO: Replace this source-level stdlib inclusion with compiled library metadata/artifacts.
	seen := map[string]bool{}
	resolveStdlibImportsInto(program, program, map[ast.Statement]bool{}, target, seen, sourceFiles)
}

// resolveStdlibImportsInto validates source/import layout before recursive
// loading, qualification and declaration visibility. Input files that an
// import at any depth loads leave root, so each file enters once (removed).
// Rules: rules/projects/projects.md — §15; rules/projects/modules.md — §§9,13;
// rules/tooling/testing.md — §§4.3,25,28.4 (production dependencies only).
func resolveStdlibImportsInto(root, program *ast.Program, removed map[ast.Statement]bool, target CompilerTarget, seen map[string]bool, sourceFiles []string) {
	if issues := cliProjectModuleErrors(program); len(issues) != 0 {
		for _, issue := range issues {
			printSemaError(os.Stderr, issue)
		}
		printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
		exitCLI(3)
	}
	identities := map[[2]string]*ast.ImportStatement{}
	for _, stmt := range append([]ast.Statement{}, program.Statements...) {
		importStmt, ok := stmt.(*ast.ImportStatement)
		if !ok || removed[stmt] {
			continue
		}

		sourcePaths, ok := sourceIncludePathsWithSources(importStmt.Path, target, sourceFiles)
		sourcePaths = productionDependencySources(sourcePaths)
		if !ok || len(sourcePaths) == 0 {
			printSemaError(os.Stderr, sema.UnresolvedSourceImport(importStmt))
			printDiagnosticSummary(diagnosticSummary{Errors: 1})
			exitCLI(3)
		}
		if issues := sema.ImportedModuleConflicts(importStmt, sourcePaths, os.ReadFile); len(issues) != 0 {
			for _, issue := range issues {
				printSemaError(os.Stderr, issue)
			}
			printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
			exitCLI(3)
		}
		if issues := sema.ImportIdentityIssues(importStmt, "", "", sourcePaths, identities); len(issues) != 0 {
			for _, issue := range issues {
				printSemaError(os.Stderr, issue)
			}
			printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
			exitCLI(3)
		}
		// testing.md §§ 8.1, 25.2: tests/ modules only in a test plan, never
		// as a dependency of production source.
		if issues := sema.TestOnlyImportIssues(importStmt, "", sourcePaths, cliCompilationMode); len(issues) != 0 {
			for _, issue := range issues {
				printSemaError(os.Stderr, issue)
			}
			printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
			exitCLI(3)
		}
		dropImportedInputFiles(root, sourcePaths, removed)
		imported := &ast.Program{}
		module := ""
		for _, sourcePath := range sourcePaths {
			if seen[sourcePath] {
				if module == "" {
					module = programModulePath(parseSourceInclude(sourcePath, target))
				}
				continue
			}
			seen[sourcePath] = true
			sourceProgram := parseSourceInclude(sourcePath, target)
			if module == "" {
				module = programModulePath(sourceProgram)
			}
			imported.Statements = append(imported.Statements, sourceProgram.Statements...)
			imported.RecoveredSyntax = append(imported.RecoveredSyntax, sourceProgram.RecoveredSyntax...)
		}
		if len(imported.Statements) == 0 {
			importStmt.ResolvedQualifier = module
			rewriteImportQualifier(program, importQualifier(importStmt), module)
			continue
		}

		// The imported module's own files come first; the importing sources
		// keep the entry directory (the anonymous root of a source outside a
		// Project, modules.md § 2.2) available to nested imports, independent
		// of the working directory.
		resolveStdlibImportsInto(root, imported, removed, target, seen, append(append([]string{}, sourcePaths...), sourceFiles...))
		if module == "" {
			module = programModulePath(imported)
		}
		importStmt.ResolvedQualifier = module
		rewriteImportQualifier(program, importQualifier(importStmt), module)
		qualifyImportedModule(imported, module)
		program.Statements = append(program.Statements, imported.Statements...)
		program.RecoveredSyntax = append(program.RecoveredSyntax, imported.RecoveredSyntax...)
	}
}

// compilerTargetImportSources applies the selected Target after canonical root
// resolution to library and platform sources alike.
// Rules: rules/projects/modules.md — §§8–9;
// rules/platform/platform_model.md — source selection by target.
func compilerTargetImportSources(paths []string, target CompilerTarget) []string {
	selected := []string{}
	for _, path := range paths {
		if sourcePathMatchesTarget(path, target) {
			if data, err := os.ReadFile(path); err == nil && bytes.Contains(data, []byte("#target")) {
				program := parser.New(lexer.NewWithFile(string(data), path)).ParseProgram()
				if validateProgramTarget(program, target) != nil {
					continue
				}
			}
			selected = append(selected, path)
		}
	}
	return selected
}

// cliHardwareModuleContext gives Sema the resolver-owned identity of every
// assembled source file and the modules its imports select, using the same
// import resolution that loaded the sources. The entry directory is the
// anonymous root of sources outside a Project.
// Rules: MD-111 §§2,12; rules/projects/modules.md — §§2.2,8–9;
// rules/projects/projects.md — §13(9).
func cliHardwareModuleContext(program *ast.Program, target CompilerTarget, sourceFiles []string) sema.HardwareModuleContext {
	entry := "."
	if len(sourceFiles) != 0 {
		entry = filepath.Dir(sourceFiles[0])
	}
	resolver := project.NewSourceModuleResolver(findCompilerSourceRoot(sourceFiles), entry)
	return sema.HardwareModuleContextFor(program, resolver.ModuleIdentity, func(file, path string) []string {
		paths, _ := sourceIncludePathsWithSources(path, target, []string{file})
		return paths
	})
}
