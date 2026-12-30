package main

import (
	"errors"

	mlirtoolchain "sec/internal/mlir"
	"sec/internal/sema"
)

// asmSourceFailure holds the source places of assembler errors.
type asmSourceFailure struct {
	error
	found []sema.Error
}

func (f asmSourceFailure) SemanticDiagnostics() []sema.Error { return f.found }

// withAsmSource replaces a tool failure about inline assembly with errors at
// the assembly's places in the source. Any other failure stays as it is.
// Rules: rules/platform/inline_assembly.md — §§ 123, 125, 127–128.
func withAsmSource(analyzer *sema.Analyzer, err error) error {
	var assembly *mlirtoolchain.AssemblyError
	if analyzer == nil || !errors.As(err, &assembly) {
		return err
	}
	failure := asmSourceFailure{error: err}
	for _, problem := range assembly.Problems {
		places := analyzer.AssemblerErrors(problem.Template, problem.Offset, problem.Message)
		if len(places) == 0 {
			return err
		}
		failure.found = append(failure.found, places...)
	}
	return failure
}
