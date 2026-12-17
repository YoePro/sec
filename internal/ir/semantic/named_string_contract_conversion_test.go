package semantic

import (
	"errors"
	"math/big"
	"sec/internal/ast"
	"sec/internal/lexer"
	"strings"
	"testing"

	"sec/internal/sema"
)

// Missing/negative bounds are not implicit zero constraints or unchecked
// success, and membership/regex retain their separate unsupported boundaries.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–18.
func TestNamedStringLengthContractPreflight(t *testing.T) {
	table := NewTypeTable()
	carrier := table.Intern(Type{Kind: TypeString, Name: "string"})
	for _, kind := range []string{"MinLen", "MaxLen", "ExactLen", "MinByteLen", "MaxByteLen", "ExactByteLen"} {
		for _, bound := range []*big.Int{nil, big.NewInt(-1)} {
			if reason := namedContractReadiness(table, carrier, sema.ResolvedNamedContractConversion{Predicates: []sema.ResolvedContractPredicate{{Kind: kind, Length: bound}}}); !strings.Contains(reason, "nonnegative length") {
				t.Fatalf("%s: %s", kind, reason)
			}
		}
	}
	for _, kind := range []string{"In", "Regex"} {
		if reason := namedContractReadiness(table, carrier, sema.ResolvedNamedContractConversion{Predicates: []sema.ResolvedContractPredicate{{Kind: kind}}}); reason == "" {
			t.Fatalf("%s was admitted", kind)
		}
	}
	fb := functionBuilder{owner: &builder{module: &Module{Types: table}, maxPackage: 22}}
	_, err := fb.buildNamedContractConversion(&ast.CallExpression{Token: lexer.Token{Line: 3, Column: 7}}, sema.ResolvedNamedContractConversion{
		CarrierType: sema.Type{Name: "string", Kind: sema.StringType}, Predicates: []sema.ResolvedContractPredicate{{Kind: "NotEmpty"}},
	})
	var boundary *UnsupportedFeatureError
	if !errors.As(err, &boundary) || !strings.Contains(boundary.Feature, "selected uint width") {
		t.Fatalf("unknown plan: %v", err)
	}

}
