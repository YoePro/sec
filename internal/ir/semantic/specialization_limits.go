package semantic

import (
	"fmt"
	"strconv"

	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// SpecializationLimitError reports exhausted compiler work on a demand that
// may be perfectly finite. It is neither an unsupported language feature nor
// a proof of non-convergence, and leaves no partially completed module.
// Rules: rules/compiler/monomorphization.md — §§18.1,18.7–18.8,20.2–20.3.
type SpecializationLimitError struct {
	Limit, Requested int
	Template         string
	Location         Location
}

// Error reports the exhausted budget without declaring the program invalid.
// Rules: rules/compiler/monomorphization.md — §§18.7,20.3.
func (e *SpecializationLimitError) Error() string {
	return fmt.Sprintf("compiler specialization resource limit %d reached while requesting specialization %d of %s; semantic non-convergence has not been established", e.Limit, e.Requested, e.Template)
}

// SemanticDiagnostics uses the existing structured pipeline adapter to retain
// source and resource evidence under wrapping. It intentionally supplies no
// Invalid/Unproven language-validity proof or compiler-capability category.
// Rules: rules/compiler/monomorphization.md — §§18.7,20.3;
// rules/tooling/diagnostics.md — §§9,14,28.
func (e *SpecializationLimitError) SemanticDiagnostics() []sema.Error {
	return []sema.Error{{ID: diagnostics.SpecializationResourceLimit, Severity: diagnostics.SeverityError,
		Message: e.Error(), File: e.Location.File, Line: e.Location.Line, Column: e.Location.Column,
		Help:      "Reduce demanded specialization work or use a larger compiler specialization budget. Reaching this budget does not prove an infinite instantiation graph.",
		Arguments: map[string]string{"diagnostic_class": "resource-limit", "resource": "generic-specializations", "limit": strconv.Itoa(e.Limit), "requested": strconv.Itoa(e.Requested), "template": e.Template}}}
}
