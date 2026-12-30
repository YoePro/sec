package semantic

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// unsupportedMLIRBody names the boundary for a function whose body is written
// in MLIR. Such a body never becomes an empty function.
//
// Rules: rules/compiler/semantic_ir.md — § 131
func (b *builder) unsupportedMLIRBody(declaration *ast.FunctionDeclaration) error {
	boundary := &UnsupportedFeatureError{Feature: "MLIR body of function " + declaration.Name.Value, Package: b.maxPackage, Location: location(declaration.MLIRBody.Marker)}
	diagnostic := sema.MLIRDiagnostic(diagnostics.MLIRLoweringUnavailable, boundary.Error(),
		diagnostics.MLIRDiagnosticContext{Callable: declaration.Name.Value}, declaration.MLIRBody.Marker)
	diagnostic.Help = "The callable signature is recognized, but this compiler cannot lower its MLIR body yet. This is a compiler capability limitation."
	return &mlirBodyBoundary{UnsupportedFeatureError: boundary, diagnostic: diagnostic}
}

// mlirBodyBoundary keeps the existing typed capability error available to
// callers while carrying the registered Sec occurrence to the normal reporter.
// Rules: MD-052 §10; rules/compiler/compiler_pipeline.md §32.
type mlirBodyBoundary struct {
	*UnsupportedFeatureError
	diagnostic sema.Error
}

// Unwrap preserves errors.As compatibility with the original capability gate.
// Rules: rules/compiler/compiler_pipeline.md §32; MD-052 §10(2).
func (e *mlirBodyBoundary) Unwrap() error { return e.UnsupportedFeatureError }

// SemanticDiagnostics publishes the existing Sec diagnostic shape, including
// the original MLIR boundary detail, without asserting source invalidity.
// Rules: MD-052 §10(2); rules/tooling/diagnostics.md §§8,10,14.
func (e *mlirBodyBoundary) SemanticDiagnostics() []sema.Error {
	value := e.diagnostic
	value.Arguments = make(map[string]string, len(e.diagnostic.Arguments))
	for key, argument := range e.diagnostic.Arguments {
		value.Arguments[key] = argument
	}
	return []sema.Error{value}
}
