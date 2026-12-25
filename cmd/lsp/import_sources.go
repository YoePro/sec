package main

import (
	"bytes"
	"path/filepath"
	"sec/internal/ast"
	lspserver "sec/internal/lsp/server"
	"sec/internal/modules"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/sema"
	"sec/internal/sourceimports"
	"slices"
	"strings"
)

// resolveSourceImports loads the compiler source closure for the host plan.
// Rules: rules/projects/modules.md — §§3,9; rules/tooling/lsp.md — "Project and source integration".
func resolveSourceImports(program *ast.Program, seen map[string]bool, sourceFile string, overlays ...sourceOverlay) []sema.Error {
	return resolveSourceImportsForTarget(program, seen, sourceFile, platformtarget.Host(), overlays...)
}

// resolveSourceImportsForTarget includes the sources of every imported module
// that belong to target; a file whose `#target` selects another platform is
// left out, as the compiler does. Imported modules include unsaved siblings.
// Rules: rules/projects/modules.md — §3 "Source directory and module membership";
// rules/errors/panic.md — §28(8); rules/tooling/lsp.md — "Snapshots".
func resolveSourceImportsForTarget(program *ast.Program, seen map[string]bool, sourceFile string, target platformtarget.Target, overlays ...sourceOverlay) []sema.Error {
	linker := sourceimports.NewLinker(target.OS+"-"+target.Arch, program.Statements)
	resolver := project.NewSourceModuleResolver(findSecSourceRoot(sourceFile), filepath.Dir(sourceFile))
	module, _ := resolver.ModuleIdentity(sourceFile)
	issues := loadSourceImports(program, seen, sourceFile, module, target, linker, resolver, firstSourceOverlay(overlays))
	if cycles := sema.ImportCycleIssues(cyclesFrom(linker.Cycles(), sourceFile)); len(cycles) != 0 {
		return append(issues, cycles...)
	}
	return append(issues, sema.UnimportedModuleIssues(linker.Unimported())...)
}

// cyclesFrom starts each import cycle that passes through sourceFile at the
// import written there, so the open document shows its own part of it.
// Rules: rules/projects/modules.md — §§14, 14.1; rules/tooling/lsp.md — Diagnostics.
func cyclesFrom(cycles []sourceimports.Cycle, sourceFile string) []sourceimports.Cycle {
	for index, cycle := range cycles {
		first := slices.IndexFunc(cycle.Imports, func(imported *ast.ImportStatement) bool {
			return imported != nil && normalizedSourcePath(imported.PathToken.File) == normalizedSourcePath(sourceFile)
		})
		if first <= 0 || len(cycle.Path) != len(cycle.Imports)+1 {
			continue
		}
		steps := cycle.Path[:len(cycle.Imports)]
		path := append(slices.Clone(steps[first:]), steps[:first]...)
		cycles[index] = sourceimports.Cycle{
			Path:    append(path, path[0]),
			Imports: append(slices.Clone(cycle.Imports[first:]), cycle.Imports[:first]...),
		}
	}
	return cycles
}

// loadSourceImports loads the modules that program's own source files import,
// binds each file's qualifiers and appends the modules to program. It reports
// what it cannot resolve and goes on with the remaining imports.
// Rules: rules/projects/modules.md — §§9–14; rules/tooling/lsp.md — "Snapshots".
func loadSourceImports(program *ast.Program, seen map[string]bool, sourceFile string, module modules.ModuleIdentity, target platformtarget.Target, linker *sourceimports.Linker, resolver *project.SourceModuleResolver, overlay sourceOverlay) []sema.Error {
	issues := lspProjectSourceLayoutErrors(program, sourceFile, overlay)
	if len(issues) != 0 {
		return issues
	}
	own := append([]ast.Statement{}, program.Statements...)
	bindings := map[*ast.ImportStatement]string{}
	identities := map[[2]string]*ast.ImportStatement{}
	importerModule := ""
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			importerModule = module.Path
			break
		}
	}
	for _, stmt := range own {
		importStmt, ok := stmt.(*ast.ImportStatement)
		if !ok || importStmt == nil {
			continue
		}
		if !canonicalLSPImportPath(importStmt.Path) {
			continue
		}
		sourcePaths := sourceIncludePaths(importStmt.Path, sourceFile)
		if len(sourcePaths) == 0 {
			issues = append(issues, unresolvedImportError(importStmt))
			continue
		}
		_, compilerOwned := resolver.CompilerImportSources(importStmt.Path)
		if conflicts := sema.ImportedModuleConflicts(importStmt, sourcePaths, compilerOwned, func(path string) ([]byte, error) {
			data, err := lspserver.ReadSource(path, overlay.Sources)
			if err == nil && bytes.Contains(data, []byte("#target")) {
				program, _ := lspserver.ParseSource(path, overlay.Sources)
				if !lspserver.ProgramMatchesTarget(program, target) {
					return nil, nil
				}
			}
			return data, err
		}); len(conflicts) != 0 {
			issues = append(issues, conflicts...)
			continue
		}
		if identityIssues := sema.ImportIdentityIssues(importStmt, sourceFile, importerModule, sourcePaths, identities); len(identityIssues) != 0 {
			issues = append(issues, identityIssues...)
			continue
		}
		// testing.md §§ 8.1, 25.2: the editor shows a test-only file in its
		// test view and every other file in the production view.
		importer := importStmt.Token.File
		if importer == "" {
			importer = sourceFile
		}
		mode := sema.CompilationProduction
		if sema.IsTestOnlySource(importer) {
			mode = sema.CompilationTest
		}
		if testIssues := sema.TestOnlyImportIssues(importStmt, sourceFile, sourcePaths, mode); len(testIssues) != 0 {
			issues = append(issues, testIssues...)
			continue
		}
		identity, known := resolver.ImportedModuleIdentity(importStmt.Path, sourcePaths)
		if !known {
			issues = append(issues, unresolvedImportError(importStmt))
			continue
		}
		linker.Import(module, identity, sourcePaths, importStmt)
		if qualifier, loaded := linker.Loaded(identity); loaded {
			bindings[importStmt] = qualifier
			continue
		}
		reserved := false
		if !compilerOwned {
			_, reserved = resolver.CompilerImportSources(importStmt.ModuleName)
		}
		qualifier := linker.Qualifier(identity, importStmt, reserved)
		resolved, selected := false, false
		declarations, nested := []ast.Statement{}, []ast.Statement{}
		for _, sourcePath := range sourcePaths {
			if seen[sourcePath] {
				resolved, selected = true, true
				continue
			}
			seen[sourcePath] = true

			imported, ok := parseSourceInclude(sourcePath, overlay)
			if !ok {
				continue
			}
			resolved = true
			if !lspserver.ProgramMatchesTarget(imported, target) {
				continue
			}
			selected = true
			lspserver.AssembleModuleForTarget(imported, sourcePath, overlay.Sources, target)
			// Production import surfaces exclude test-only siblings assembled
			// for editor tooling. Rules: rules/tooling/testing.md §25; rules/projects/modules.md §§3,9.
			if !strings.HasSuffix(sourceFile, "_test.sec") {
				production := imported.Statements[:0]
				for _, declaration := range imported.Statements {
					if token, known := lspStatementTokenForSource(declaration); known && strings.HasSuffix(token.File, "_test.sec") {
						continue
					}
					production = append(production, declaration)
				}
				imported.Statements = production
			}
			for _, declaration := range imported.Statements {
				if token, known := lspStatementTokenForSource(declaration); known && token.File != "" {
					seen[token.File] = true
				}
			}
			count := len(imported.Statements)
			issues = append(issues, loadSourceImports(imported, seen, sourcePath, identity, target, linker, resolver, overlay)...)
			declarations = append(declarations, imported.Statements[:count]...)
			nested = append(nested, imported.Statements[count:]...)
			program.RecoveredSyntax = append(program.RecoveredSyntax, imported.RecoveredSyntax...)
		}
		if !resolved {
			issues = append(issues, unresolvedImportError(importStmt))
			continue
		}
		if !selected && !compilerOwned {
			issues = append(issues, sema.ImportWithoutTargetSource(importStmt, target.OS+"-"+target.Arch))
			continue
		}
		linker.Assemble(declarations, qualifier)
		bindings[importStmt] = qualifier
		program.Statements = append(append(program.Statements, declarations...), nested...)
	}
	linker.BindProgram(program, own, bindings)
	return issues
}
