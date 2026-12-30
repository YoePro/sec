package main

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// validateBuildEntry checks the entry contract of the Target that sec build
// links. The Target kind comes from the nearest project manifest when the
// input file belongs to a declared Target; otherwise the linked executable is
// a command. The entry module is the input file's module. The returned plans are
// what the link plan consumes (linking.md § 17).
//
// Rules:
//   - rules/compiler/initialization.md — § 20 "Target entry contracts", § 21, § 25, § 26
//   - rules/projects/projects.md — § 17 "Targets"
func validateBuildEntry(analyzed analyzedProgram, inputFile string) (*sema.ProgramInitializationPlan, *sema.ProgramShutdownPlan, []sema.Error) {
	if analyzed.Analyzer == nil || analyzed.Program == nil {
		return nil, nil, nil
	}
	module, anchor := entryModuleOf(analyzed.Program, inputFile)
	// Every executable Target's build resolves its canonical initialization
	// and shutdown plans; entry-contract failures reject it before lowering
	// (initialization.md §§ 8, 9, 38–39).
	return analyzed.Analyzer.ProgramPlans(buildTargetKind(inputFile), module, anchor)
}

// buildTargetKind is the declared kind of the Target owning a source file; a
// source without one is a command.
// Rules: rules/projects/projects.md — §§17,49(1–2).
func buildTargetKind(sourceFile string) sema.ProgramTargetKind {
	if kind, owned := cliPlanRequest([]string{sourceFile}, CompilerTarget{}).TargetKind(); owned {
		return kind
	}
	return sema.ProgramTargetCommand
}

// entryModuleOf returns the module the input file declares and the
// declaration token that locates a missing-entry diagnostic. Core and
// imported sources assembled into the same program declare other modules.
func entryModuleOf(program *ast.Program, inputFile string) (string, lexer.Token) {
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil && module.Token.File == inputFile {
			return module.Path, module.Token
		}
	}
	return "", lexer.Token{}
}
