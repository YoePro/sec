package semantic

import (
	"errors"
	"math/big"
	"os"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
	"strings"
	"testing"
)

// Exercise real source analysis through IR verification and serialization:
// extent proofs elide length checks; unique uses direct represented equality.
// Rules: rules/types/contracts.md — § 9(8);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 16, 30.
func TestNamedCollectionContractMatrix(t *testing.T) {
	template, err := os.ReadFile("../../../testdata/semantic_ir/named_collection_contract_matrix.sec.in")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, prelude, carrier, contracts, value, operation, unsupported string }{
		{"bool", "", "bool[2]", "unique", "value", "bool.not", ""},
		{"byte", "", "byte[2]", "unique", "value", "int.compare eq", ""},
		{"char", "", "char[2]", "unique", "value", "int.compare eq", ""},
		{"rune", "", "rune[2]", "unique", "value", "int.compare eq", ""},
		{"wide signed", "", "int256[2]", "unique", "value", "int.compare eq", ""},
		{"wide unsigned", "", "uint256[2]", "unique", "value", "int.compare eq", ""},
		{"enum", "enum Code int8 { Low = -1, High = 2 }", "Code[2]", "unique", "value", "enum.compare", ""},
		{"float32", "", "float32[2]", "unique", "value", "float.compare", ""},
		{"float64", "", "float64[2]", "unique", "value", "float.compare", ""},
		{"extent", "", "int[3]", "notEmpty minLen 2 maxLen 4 exactLen 3", "value", "", ""},
		{"empty text", "", "string[0]", "exactLen 0 unique", "value", "", ""},
		{"singleton text", "", "string[1]", "notEmpty unique", "value", "", ""},
		{"text equality", "", "string[2]", "unique", "value", "string.equals", ""},
		{"nested equality", "type Row int[2]", "Row[2]", "unique", "value", "int.compare eq", ""},
		{"struct equality", "type Point struct { x: int }", "Point[2]", "unique", "value", "int.compare eq", ""},
		{"zero-width equality", "type Unit struct {}", "Unit[2]", "unique", "value", "array.extract", ""},
		{"nominal integer equality", "type Score int", "Score[2]", "unique", "value", "int.compare eq", ""},
		{"nominal float equality", "type Score float64", "Score[2]", "unique", "value", "float.compare", ""},
		{"nominal bool read", "type Flag bool", "Flag[2]", "unique", "value", "bool.not", ""},
		{"decimal equality", "", "decimal[2]", "unique", "value", "decimal.compare", ""},
		{"nominal char equality", "type Code char", "Code[2]", "unique", "value", "int.compare eq", ""},
		{"nominal rune equality", "type Letter rune", "Letter[2]", "unique", "value", "int.compare eq", ""},
		{"dynamic", "", "int[]", "minLen 1 unique", "<-value", "", "constrained int[] carrier"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := strings.NewReplacer("$PRELUDE", tt.prelude, "$CARRIER", tt.carrier, "$CONTRACTS", tt.contracts, "$VALUE", tt.value).Replace(string(template))
			module, err := analyzedModule(t, source, 22)
			if tt.unsupported != "" {
				var boundary *UnsupportedFeatureError
				if !errors.As(err, &boundary) || !strings.Contains(boundary.Feature, tt.unsupported) || boundary.Location.Line == 0 {
					t.Fatalf("want structured %q boundary after valid Sema, got %v", tt.unsupported, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			encoded, err := Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Deserialize(encoded); err != nil {
				t.Fatal(err)
			}
			output := Format(module)
			if !strings.Contains(output, "named.construct-validated") {
				t.Fatal("lost nominal construction")
			}
			if tt.operation != "" {
				if !strings.Contains(output, tt.operation) || !strings.Contains(output, "array.extract") {
					t.Fatalf("missing equality %q: %s", tt.operation, output)
				}
			} else if strings.Contains(output, "array.extract") || strings.Contains(output, "panic.contract") {
				t.Fatalf("static extent/unique proof left runtime checks: %s", output)
			}
		})
	}
}

// Even a plan supplied directly cannot bypass the missing slice failure-
// ownership contract: reject before evaluating the intentionally absent operand.
// This is an IR boundary test, not a claim that reference-type declarations
// themselves accept collection contracts in source.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 16–18, 30.
func TestNamedCollectionSliceContractPreflight(t *testing.T) {
	integer := sema.Type{Name: "int", Kind: sema.IntType}
	slice := sema.Type{Name: "int[]", Kind: sema.SliceType, Element: &integer}
	for _, mutable := range []bool{false, true} {
		table := NewTypeTable()
		carrier := sema.Type{Name: "ref int[]", Kind: sema.ReferenceType, Element: &slice, ReferenceMutable: mutable}
		fb := functionBuilder{owner: &builder{module: &Module{Types: table}, maxPackage: 22}}
		call := &ast.CallExpression{Token: lexer.Token{File: "slice-contract.sec", Line: 7, Column: 9}}
		_, err := fb.buildNamedContractConversion(call, sema.ResolvedNamedContractConversion{
			CarrierType: carrier, Predicates: []sema.ResolvedContractPredicate{{Kind: "Unique"}},
		})
		var boundary *UnsupportedFeatureError
		if !errors.As(err, &boundary) || !strings.Contains(boundary.Feature, "failure-ownership") || boundary.Location.File != "slice-contract.sec" || boundary.Location.Line != 7 || boundary.Location.Column != 9 {
			t.Fatalf("mutable %v: %v", mutable, err)
		}
		if len(fb.owner.module.Functions) != 0 {
			t.Fatal("unsupported check emitted a function")
		}
	}
}

// A nominal scalar's carrier does not override its canonical noCopy policy.
// Reject before evaluating the intentionally absent source operand.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§16,25;
// rules/memory/ownership.md — copy classification and non-consuming reads.
func TestNamedCollectionNoCopyPreflight(t *testing.T) {
	base := sema.Type{Name: "int8", Kind: sema.IntType}
	element := sema.Type{Name: "Score", Module: "main", Kind: sema.IntType, Named: true, NamedBase: &base, ExplicitlyNonCopyable: true}
	fb := functionBuilder{owner: &builder{module: &Module{Types: NewTypeTable(), PointerWidthBits: 64}, analyzer: sema.NewAnalyzer(), maxPackage: 22}}
	_, err := fb.buildNamedContractConversion(&ast.CallExpression{Token: lexer.Token{Line: 4, Column: 7}}, sema.ResolvedNamedContractConversion{
		CarrierType: sema.NewFixedArrayType(element, big.NewInt(2)),
		Predicates:  []sema.ResolvedContractPredicate{{Kind: "Unique"}},
	})
	var boundary *UnsupportedFeatureError
	if !errors.As(err, &boundary) || !strings.Contains(boundary.Feature, "non-consuming element reads") || boundary.Location.Line != 4 {
		t.Fatalf("noCopy: %v", err)
	}
}
