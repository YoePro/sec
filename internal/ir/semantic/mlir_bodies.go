package semantic

import "sec/internal/ast"

// unsupportedMLIRBody names the boundary for a function whose body is written
// in MLIR. Such a body never becomes an empty function.
//
// Rules: rules/compiler/semantic_ir.md — § 131
func (b *builder) unsupportedMLIRBody(declaration *ast.FunctionDeclaration) error {
	return &UnsupportedFeatureError{Feature: "MLIR body of function " + declaration.Name.Value, Package: b.maxPackage, Location: location(declaration.MLIRBody.Marker)}
}
