package main

import (
	"bytes"
	"os"
	"path/filepath"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/modules"
	"sec/internal/parser"
	"sec/internal/project"
	"sec/internal/sema"
	"sec/internal/sourceimports"
)

// cliCompilationMode is the mode of the plan being compiled: production for
// every command except the TestCompilationPlan of `sec test`.
// Rules: rules/tooling/testing.md — §§ 3.1, 26.1.
var cliCompilationMode = sema.CompilationProduction

// resolveStdlibImportsWithSources loads the source closure for one target.
// Rules: rules/projects/modules.md — §§3,8–14.
func resolveStdlibImportsWithSources(program *ast.Program, target CompilerTarget, sourceFiles []string) {
	// TODO: Replace this source-level stdlib inclusion with compiled library metadata/artifacts.
	entry := "."
	if len(sourceFiles) != 0 {
		entry = filepath.Dir(sourceFiles[0])
	}
	loader := &cliImportLoader{
		root: program, target: target, linker: sourceimports.NewLinker(target.String(), program.Statements),
		removed: map[ast.Statement]bool{}, seen: map[string]bool{},
		resolver: project.NewSourceModuleResolver(findCompilerSourceRoot(sourceFiles), entry),
	}
	loader.load(program, nil, sourceFiles)
	exitOnImportIssues(sema.WithImportFacts(sema.ImportCycleIssues(loader.linker.Cycles()), target.String(), nil))
	exitOnImportIssues(sema.UnimportedModuleIssues(loader.linker.Unimported()))
}

// cliImportLoader assembles one program from its entry sources. It stops at
// the first import that cannot be resolved, because everything after it would
// be reported against missing declarations.
type cliImportLoader struct {
	root     *ast.Program
	target   CompilerTarget
	linker   *sourceimports.Linker
	resolver *project.SourceModuleResolver
	// removed holds input statements that an import loaded as a module.
	removed map[ast.Statement]bool
	seen    map[string]bool
}

// exitOnImportIssues prints the issues and ends the command when there are any.
func exitOnImportIssues(issues []sema.Error) {
	if len(issues) == 0 {
		return
	}
	for _, issue := range issues {
		printSemaError(os.Stderr, issue)
	}
	printDiagnosticSummary(diagnosticSummary{Errors: len(issues)})
	exitCLI(3)
}

// exitOnImport ends the command when an import cannot be used, with the facts
// of that import in the diagnostic.
// Rules: rules/projects/modules.md — § 21.
func (loader *cliImportLoader) exitOnImport(identity *modules.ModuleIdentity, issues ...sema.Error) {
	exitOnImportIssues(sema.WithImportFacts(issues, loader.target.String(), identity))
}

// load validates source/import layout before recursive loading, binds each
// source file's own imports and appends the imported modules to program.
// Input files that an import at any depth loads leave root, so each file
// enters once (removed). module identifies the imported module that program
// holds; it is nil for the entry sources, where each file names its own.
// Rules: rules/projects/projects.md — §15; rules/projects/modules.md — §§9–14;
// rules/tooling/testing.md — §§4.3,25,28.4 (production dependencies only).
func (loader *cliImportLoader) load(program *ast.Program, module *modules.ModuleIdentity, sourceFiles []string) {
	exitOnImportIssues(cliProjectModuleErrors(program))
	own := append([]ast.Statement{}, program.Statements...)
	identities := map[[2]string]*ast.ImportStatement{}
	bindings := map[*ast.ImportStatement]string{}
	for _, stmt := range own {
		importStmt, ok := stmt.(*ast.ImportStatement)
		if !ok || loader.removed[stmt] {
			continue
		}
		sourcePaths, ok := sourceIncludePathsWithSources(importStmt.Path, loader.target, sourceFiles)
		sourcePaths = productionDependencySources(sourcePaths)
		if !ok || len(sourcePaths) == 0 {
			loader.exitOnImport(nil, sema.UnresolvedSourceImport(importStmt))
		}
		var resolved *modules.ModuleIdentity
		identity, known := loader.resolver.ImportedModuleIdentity(importStmt.Path, sourcePaths)
		if known {
			resolved = &identity
		}
		if sourcePaths = compilerTargetImportSources(sourcePaths, loader.target); len(sourcePaths) == 0 {
			loader.exitOnImport(resolved, sema.ImportWithoutTargetSource(importStmt, loader.target.String()))
		}
		_, compilerOwned := loader.resolver.CompilerImportSources(importStmt.Path)
		loader.exitOnImport(resolved, sema.ImportedModuleConflicts(importStmt, sourcePaths, compilerOwned, os.ReadFile)...)
		loader.exitOnImport(resolved, sema.ImportIdentityIssues(importStmt, "", "", sourcePaths, identities)...)
		// testing.md §§ 8.1, 25.2: tests/ modules only in a test plan, never
		// as a dependency of production source.
		loader.exitOnImport(resolved, sema.TestOnlyImportIssues(importStmt, "", sourcePaths, cliCompilationMode)...)
		dropImportedInputFiles(loader.root, sourcePaths, loader.removed)

		if !known {
			loader.exitOnImport(nil, sema.UnresolvedSourceImport(importStmt))
		}
		importer := module
		if importer == nil {
			owner, _ := loader.resolver.ModuleIdentity(importStmt.Token.File)
			importer = &owner
		}
		loader.linker.Import(*importer, identity, sourcePaths, importStmt)
		if qualifier, loaded := loader.linker.Loaded(identity); loaded {
			bindings[importStmt] = qualifier
			continue
		}
		reserved := false
		if !compilerOwned {
			_, reserved = loader.resolver.CompilerImportSources(importStmt.ModuleName)
		}
		qualifier := loader.linker.Qualifier(identity, importStmt, reserved)
		bindings[importStmt] = qualifier
		imported := &ast.Program{}
		for _, sourcePath := range sourcePaths {
			if loader.seen[sourcePath] {
				continue
			}
			loader.seen[sourcePath] = true
			sourceProgram := parseSourceInclude(sourcePath, loader.target)
			imported.Statements = append(imported.Statements, sourceProgram.Statements...)
			imported.RecoveredSyntax = append(imported.RecoveredSyntax, sourceProgram.RecoveredSyntax...)
		}
		declarations := append([]ast.Statement{}, imported.Statements...)
		// The imported module's own files come first; the importing sources
		// keep the entry directory (the anonymous root of a source outside a
		// Project, modules.md § 2.2) available to nested imports, independent
		// of the working directory.
		loader.load(imported, &identity, append(append([]string{}, sourcePaths...), sourceFiles...))
		loader.linker.Assemble(declarations, qualifier)
		program.Statements = append(program.Statements, imported.Statements...)
		program.RecoveredSyntax = append(program.RecoveredSyntax, imported.RecoveredSyntax...)
	}
	kept := own[:0]
	for _, stmt := range own {
		if !loader.removed[stmt] {
			kept = append(kept, stmt)
		}
	}
	loader.linker.BindProgram(program, kept, bindings)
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
