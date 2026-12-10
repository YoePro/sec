package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// MD-048 L06: there is no `Reference[T]:` metadata form; the carrier is
// written in the ordinary typed value. The rejected member is recovered and
// the following metadata is kept.
// Rules: rules/types/units.md — § 22.2(1)–(2).
func TestUnitMetadataTypeArgumentRejected(t *testing.T) {
	result := New(lexer.New(`module main
unit dBm ratio
impl <dBm> {
    Transform: UnitTransform.Logarithmic
    Reference[decimal128]: 0.001<W>
    LogBase: 10
}
`)).Parse()
	if !result.HasErrors {
		t.Fatal("Reference[T]: was accepted")
	}
	found := false
	for _, diagnostic := range result.Diagnostics {
		if strings.Contains(diagnostic.Message, "unit metadata Reference takes no [T] type argument") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing focused diagnostic: %+v", result.Diagnostics)
	}
	impl := result.Program.Statements[len(result.Program.Statements)-1].(*ast.ImplStatement)
	names := []string{}
	for _, member := range impl.Members {
		if metadata, ok := member.(*ast.UnitMetadataDeclaration); ok {
			names = append(names, metadata.Name)
		}
	}
	if strings.Join(names, ",") != "Transform,LogBase" {
		t.Fatalf("recovered metadata = %v", names)
	}
}
