package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// AnalysisIncompleteError stops lowering of a program whose required analysis
// did not complete, or completed with an invalid or unproven required fact.
// Causes holds the errors of the owning analyses; it is empty when no analysis
// of the requested snapshot completed at all.
// Rules: rules/compiler/compiler_pipeline.md — §§ 26(1)-(2), 33(1)-(3).
type AnalysisIncompleteError struct{ Causes []Error }

// Error names the first cause and how many there are.
// Rules: rules/compiler/compiler_pipeline.md — § 33(1)-(3).
func (e *AnalysisIncompleteError) Error() string {
	if len(e.Causes) == 0 {
		return "lowering readiness Unproven: no completed analysis for this program snapshot"
	}
	return fmt.Sprintf("lowering readiness: %d required analysis errors, first: %s", len(e.Causes), e.Causes[0].Error())
}

// SemanticDiagnostics exports one mandatory occurrence per error of the owning
// analyses, at its source: an Unproven requirement stays Unproven, and a
// reported source error is Invalid. A snapshot that was never analyzed gives a
// single Unproven occurrence without a position.
// Rules: rules/compiler/compiler_pipeline.md — § 33(3); rules/compiler/compiler_analysis.md — §§ 7(4)-(8), 58(3).
func (e *AnalysisIncompleteError) SemanticDiagnostics() []Error {
	result := make([]Error, 0, len(e.Causes))
	for _, cause := range cloneSemanticErrors(e.Causes) {
		message := cause.Message
		cause.Message = "required analysis failed: " + message
		if cause.ID != "" {
			cause.Message = "required analysis failed with " + cause.ID + ": " + message
		}
		cause.Severity = diagnostics.SeverityError
		if cause.ProofState == diagnostics.ProofUnproven {
			cause.ID = diagnostics.RequiredProofUnavailable
		} else {
			cause.ID, cause.ProofState = diagnostics.RequiredAnalysisInvalid, diagnostics.ProofInvalid
		}
		cause.Help = "Correct the source violation reported by the owning semantic analysis before requesting lowering."
		if cause.EndLine == 0 {
			cause.EndLine, cause.EndColumn = cause.Line, cause.Column+1
		}
		result = append(result, cause)
	}
	if len(result) != 0 {
		return result
	}
	return []Error{{ID: diagnostics.RequiredProofUnavailable, Severity: diagnostics.SeverityError, ProofState: diagnostics.ProofUnproven,
		Message: "no completed analysis for this program snapshot",
		Help:    "Lowering requires positive analysis evidence for the current snapshot. Complete or refresh the missing analysis; this failure does not prove a source rule violation."}}
}

// ValidateLoweringReadiness is the one completion gate between analysis and
// Semantic IR. It holds for exactly the program and frozen plan this analyzer
// last completed, and only when no required fact is Invalid or Unproven.
// Warnings and other advisories never close it.
// Rules: rules/compiler/compiler_pipeline.md — §§ 26(1)-(2), 33(1)-(3), 34;
// rules/compiler/compiler_analysis.md — § 7(4)-(8).
func (a *Analyzer) ValidateLoweringReadiness(program *ast.Program, module string) error {
	if a == nil || program == nil || a.completedProgram != program {
		return &AnalysisIncompleteError{}
	}
	if len(a.completedErrors) != 0 {
		return &AnalysisIncompleteError{Causes: cloneSemanticErrors(a.completedErrors)}
	}
	return a.ValidateIteratorLoweringReadiness(program, module)
}
