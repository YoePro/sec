package main

import (
	"os"
	"strings"

	"sec/internal/ast"
	"sec/internal/modules"
	"sec/internal/sema"
)

// validateProductionGraph checks production independently of white-box tests.
// Rules: rules/tooling/testing.md — §§25.1–25.3,26.2.
func validateProductionGraph(testProgram *ast.Program, target CompilerTarget) int {
	return validateProductionGraphWithModules(testProgram, target, nil)
}

// validateProductionGraphWithModules analyzes the production sources of the tested
// directory module on their own, before the TestCompilationPlan adds test
// source: test-only declarations and test-only imports therefore cannot make
// production source valid. A module without production source has nothing
// to validate. It returns the number of reported diagnostics.
//
// Rules:
//   - rules/tooling/testing.md — § 25.1 "Production must remain independently valid", § 25.3 "Test-only imports", § 26.2 "Production graph"
//   - rules/tooling/testing.md — § 4.3 "Production builds exclude test files"
func validateProductionGraphWithModules(testProgram *ast.Program, target CompilerTarget, observe func(modules.ModuleIdentity)) int {
	var module *ast.ModuleStatement
	for _, statement := range testProgram.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok && declaration.Token.File != "" {
			module = declaration
			break
		}
	}
	if module == nil {
		return 0
	}
	// § 26.2: the production graph resolves as a production plan, so a
	// production import of a tests/ module fails here as in sec build.
	mode := cliCompilationMode
	cliCompilationMode = sema.CompilationProduction
	defer func() { cliCompilationMode = mode }()
	production := &ast.Program{Statements: []ast.Statement{module}}
	anchorOnly := strings.HasSuffix(module.Token.File, "_test.sec")
	if !anchorOnly {
		// A named Target may supply its actual production entry, rather than a
		// test-file anchor. Keep that file's declarations: sibling assembly
		// correctly considers its module declaration already loaded.
		production.Statements = append([]ast.Statement(nil), testProgram.Statements...)
		production.RecoveredSyntax = append(production.RecoveredSyntax, testProgram.RecoveredSyntax...)
	}
	siblings := assembleCLIModuleSources(production, target)
	if siblings.Errors > 0 {
		return siblings.Errors
	}
	if anchorOnly && len(production.Statements) == 1 {
		return 0
	}
	if anchorOnly {
		production.Statements = production.Statements[1:]
	}
	files := []string{}
	seen := map[string]bool{}
	for _, statement := range production.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok && !seen[declaration.Token.File] {
			seen[declaration.Token.File] = true
			files = append(files, declaration.Token.File)
		}
	}
	resolveCoreLibraryWithSources(production, files)
	resolveStdlibImportsWithObserver(production, target, files, observe)
	definition, ok := findTargetDefinition(target)
	if !ok {
		return 0
	}
	// The test plan reports a rejected plan selection; it is the same one.
	analyzer, problems := newPlanAnalyzer(production, target, definition, files, sema.AnalysisStandard)
	if len(problems) != 0 {
		return 0
	}
	errors := analyzer.Analyze(production)
	for _, err := range errors {
		printSemaError(os.Stderr, err)
	}
	return len(errors)
}
