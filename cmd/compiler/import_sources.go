package main

import (
	"os"

	"sec/internal/ast"
	"sec/internal/compiler/planning"
	"sec/internal/modules"
	"sec/internal/project"
	"sec/internal/sema"
)

// cliCompilationMode is the mode of the plan being compiled: production for
// every command except the TestCompilationPlan of `sec test`.
// Rules: rules/tooling/testing.md — §§ 3.1, 26.1.
var cliCompilationMode = sema.CompilationProduction

// resolveStdlibImportsWithSources loads the source closure for one target. It
// ends the command at the first import that cannot be used.
// Rules: rules/projects/modules.md — §§3,8–14,21.
func resolveStdlibImportsWithSources(program *ast.Program, target CompilerTarget, sourceFiles []string) {
	resolveStdlibImportsWithObserver(program, target, sourceFiles, nil)
}

// resolveStdlibImportsWithObserver exposes the ordinary resolved production
// import graph to default test selection, retaining the same source loader.
// Rules: rules/projects/modules.md — §§9–14; rules/tooling/cli.md — §12.3.2.
func resolveStdlibImportsWithObserver(program *ast.Program, target CompilerTarget, sourceFiles []string, observe func(modules.ModuleIdentity)) {
	// TODO: Replace this source-level stdlib inclusion with compiled library metadata/artifacts.
	imports := planning.Imports{
		Target: target, Selection: cliSourceSelection(program, target), Sources: sourceFiles, StopAtFirst: true, Read: os.ReadFile,
		Parse:    func(path string) (*ast.Program, bool) { return parseSourceInclude(path, target), true },
		Layout:   func(program *ast.Program, _ []string) []sema.Error { return cliProjectModuleErrors(program) },
		Mode:     func(string) sema.CompilationMode { return cliCompilationMode },
		Resolved: observe,
		Take: func(files []string, removed map[ast.Statement]bool) {
			dropImportedInputFiles(program, files, removed)
		},
	}
	issues := imports.Load(program)
	if len(issues) == 0 {
		return
	}
	for _, issue := range issues {
		printSemaError(os.Stderr, issue)
	}
	printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
	exitCLI(3)
}

// platformSourceMatches applies the platform package tree of the compiler to an
// input file or a file beside it.
// Rules: rules/platform/platform_model.md — § 22.
func platformSourceMatches(file string, target CompilerTarget) bool {
	return project.NewSourceModuleResolver(project.CompilerSourceRootFor(file), "").PlatformSourceMatches(file, target)
}
