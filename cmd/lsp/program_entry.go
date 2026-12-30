package main

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// lspProgramEntryErrors checks the entry contract while editing a source of a
// command or firmware Target declared in the project manifest, so a missing,
// invalid, or duplicate main is shown before a build. Sources outside every
// declared Target, library Targets, and projects without a manifest are not
// checked: there the entry module is not designated.
//
// Rules:
//   - rules/compiler/initialization.md — § 20 "Target entry contracts", § 42 "Diagnostics"
//   - rules/tooling/lsp.md — diagnostics parity with the compiler
func lspProgramEntryErrors(analyzer *sema.Analyzer, program *ast.Program, sourcePath string, text string, overlay sourceOverlay) []sema.Error {
	if analyzer == nil || program == nil || sourcePath == "" {
		return nil
	}
	kind, found := lspSourceTargetKind(sourcePath, overlay)
	if !found {
		return nil
	}
	if kind != sema.ProgramTargetCommand && kind != sema.ProgramTargetFirmware {
		return nil
	}
	module, anchor := "", lexer.Token{}
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok && declaration != nil &&
			normalizedSourcePath(declaration.Token.File) == normalizedSourcePath(sourcePath) {
			module, anchor = declaration.Path, declaration.Token
			break
		}
	}
	if module == "" {
		return nil
	}
	return analyzer.ValidateProgramEntry(kind, module, anchor)
}

// lspSourceTargetKind is the kind of the project Target that owns a source, as
// the analyzer of the document has it.
// Rules: rules/projects/projects.md — §§ 17, 49(1–2); rules/compiler/initialization.md — § 26.
func lspSourceTargetKind(sourcePath string, overlay sourceOverlay) (sema.ProgramTargetKind, bool) {
	return lspPlanRequest(sourcePath, overlay, platformtarget.Target{}).TargetKind()
}
