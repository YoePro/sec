package semantic

import (
	"errors"
	"math/big"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// The readiness map admits only represented scalar predicates and direct
// element equality; extent proofs and unsupported families cannot become checks.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–17.
func TestNamedContractCapabilities(t *testing.T) {
	table := NewTypeTable()
	integer := table.Intern(Type{Kind: TypeInt, BitWidth: 256})
	text := table.Intern(Type{Kind: TypeString})
	tests := []struct {
		name            string
		typ             Type
		runtime, static []string
		dependency      string
	}{
		{"integer", Type{Kind: TypeInt, BitWidth: 256}, []string{"Range", "In", "Odd", "Even", "MultipleOf"}, nil, ""},
		{"unsigned", Type{Kind: TypeUint, BitWidth: 8}, []string{"Range", "In", "Odd", "Even", "MultipleOf"}, nil, ""},
		{"byte", Type{Kind: TypeByte, BitWidth: 8}, []string{"Range", "In", "Odd", "Even", "MultipleOf"}, nil, ""},
		{"float32", Type{Kind: TypeFloat, BitWidth: 32}, []string{"Range", "In", "Finite"}, nil, ""},
		{"float64", Type{Kind: TypeFloat, BitWidth: 64}, []string{"Range", "In", "Finite"}, nil, ""},
		{"unselected float", Type{Kind: TypeFloat, TargetSize: true}, nil, nil, "selected binary32/binary64"},
		{"array", Type{Kind: TypeArray, Element: integer, Length: "3"}, []string{"Unique"}, []string{"MinLen", "MaxLen", "ExactLen", "NotEmpty"}, ""},
		{"empty", Type{Kind: TypeArray, Element: text, Length: "0"}, nil, []string{"MinLen", "MaxLen", "ExactLen", "NotEmpty", "Unique"}, ""},
		{"singleton", Type{Kind: TypeArray, Element: text, Length: "1"}, nil, []string{"MinLen", "MaxLen", "ExactLen", "NotEmpty", "Unique"}, ""},
		{"text elements", Type{Kind: TypeArray, Element: text, Length: "3"}, nil, []string{"MinLen", "MaxLen", "ExactLen", "NotEmpty"}, "semantic equality"},
		{"bad extent", Type{Kind: TypeArray, Element: integer, Length: "-1"}, nil, nil, "nonnegative extent"},
		{"string", Type{Kind: TypeString}, []string{"MinLen", "MaxLen", "ExactLen", "NotEmpty", "MinByteLen", "MaxByteLen", "ExactByteLen"}, nil, "text equality"},
		{"slice", Type{Kind: TypeSharedSlice, Element: integer}, nil, nil, "failure-ownership"},
		{"mut slice", Type{Kind: TypeMutableSlice, Element: integer}, nil, nil, "failure-ownership"},
		{"dynamic", Type{Kind: TypeDynamicArray, Element: integer}, nil, nil, "failure-ownership"},
		{"decimal", Type{Kind: TypeDecimal}, []string{"In"}, nil, "decimal predicate"},
		{"decimal128", Type{Kind: TypeDecimal128}, []string{"In"}, nil, "decimal predicate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := table.Intern(tt.typ)
			before := len(table.All())
			capabilities := NamedContractCapabilities(table, id)
			var runtime, static []string
			foundDependency := tt.dependency == ""
			for _, c := range capabilities {
				if c.Runtime {
					runtime = append(runtime, c.Kind)
					if c.Dependency != "" || c.StaticOnly {
						t.Fatalf("contradictory capability: %+v", c)
					}
				}
				if c.StaticOnly {
					static = append(static, c.Kind)
				}
				if strings.Contains(c.Dependency, tt.dependency) {
					foundDependency = true
				}
				if c.Kind == "Regex" && (!strings.Contains(c.Dependency, "MD-010") || c.Runtime) {
					t.Fatalf("regex: %+v", c)
				}
			}
			if !reflect.DeepEqual(runtime, tt.runtime) || !reflect.DeepEqual(static, tt.static) || !foundDependency {
				t.Fatalf("runtime %v static %v capabilities %+v", runtime, static, capabilities)
			}
			capabilities[0].Runtime = !capabilities[0].Runtime
			if reflect.DeepEqual(capabilities, NamedContractCapabilities(table, id)) || len(table.All()) != before {
				t.Fatal("query mutated or shared readiness state")
			}
		})
	}
	for _, kind := range []TypeKind{TypeBool, TypeInt, TypeUint, TypeByte, TypeChar, TypeRune, TypeEnum, TypeFloat} {
		element := table.Intern(Type{Kind: kind, BitWidth: 32})
		array := table.Intern(Type{Kind: TypeArray, Element: element, Length: "2"})
		if reason := namedContractReadiness(table, array, sema.ResolvedNamedContractConversion{Predicates: []sema.ResolvedContractPredicate{{Kind: "Unique"}}}); reason != "" {
			t.Fatalf("%s equality: %s", kind, reason)
		}
	}
	if NamedContractCapabilities(nil, 0)[0].Runtime {
		t.Fatal("missing carrier admitted")
	}
}

// Unsupported predicates fail before source evaluation/CFG construction even
// if a malformed or incomplete published plan reaches the builder.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 16–18.
func TestNamedContractReadinessPreflight(t *testing.T) {
	table := NewTypeTable()
	integer := table.Intern(Type{Kind: TypeInt, BitWidth: 32})
	float := table.Intern(Type{Kind: TypeFloat, BitWidth: 64})
	array := table.Intern(Type{Kind: TypeArray, Length: "3", Element: integer})
	for _, tt := range []struct {
		id        TypeID
		predicate sema.ResolvedContractPredicate
		want      string
	}{
		{integer, sema.ResolvedContractPredicate{Kind: "Regex"}, "MD-010"},
		{integer, sema.ResolvedContractPredicate{Kind: "Future"}, "unknown contract predicate"},
		{integer, sema.ResolvedContractPredicate{Kind: "MultipleOf"}, "nonzero divisor"},
		{integer, sema.ResolvedContractPredicate{Kind: "MultipleOf", Divisor: new(big.Int)}, "nonzero divisor"},
		{integer, sema.ResolvedContractPredicate{Kind: "Range", FormatBits: 32}, "format does not match"},
		{float, sema.ResolvedContractPredicate{Kind: "Finite", FormatBits: 32}, "format does not match"},
		{array, sema.ResolvedContractPredicate{Kind: "MinLen"}, "extent proof"},
	} {
		if reason := namedContractReadiness(table, tt.id, sema.ResolvedNamedContractConversion{Predicates: []sema.ResolvedContractPredicate{tt.predicate}}); !strings.Contains(reason, tt.want) {
			t.Fatalf("%+v: %s", tt, reason)
		}
	}
	// An absent expression is intentional: evaluating it would panic. Rejection
	// must happen first, with the original call location and a typed error.
	fb := functionBuilder{owner: &builder{module: &Module{Types: table}, maxPackage: 22}}
	call := &ast.CallExpression{Token: lexer.Token{File: "boundary.sec", Line: 7, Column: 9}}
	_, err := fb.buildNamedContractConversion(call, sema.ResolvedNamedContractConversion{
		CarrierType: sema.Type{Name: "int", Kind: sema.IntType},
		TargetType:  sema.Type{Name: "Example"},
		Predicates:  []sema.ResolvedContractPredicate{{Kind: "Odd"}, {Kind: "MultipleOf"}},
	})
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "nonzero divisor") || unsupported.Location.Line != 7 {
		t.Fatalf("preflight: %v", err)
	}
	plan := sema.ResolvedNamedContractConversion{Unavailable: "source plan dependency", Predicates: []sema.ResolvedContractPredicate{{Kind: "Future"}}}
	if got := namedContractReadiness(table, integer, plan); got != plan.Unavailable {
		t.Fatalf("lost Sema boundary: %s", got)
	}
}

// Supported source conversions retain their ordinary verified CFG; readiness
// must not erase checks or turn fixed extent proofs into runtime length tests.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 11–16, 18–19.
func TestNamedContractReadinessSource(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/semantic_ir/named_contract_readiness.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(source), 22)
	if err != nil {
		t.Fatal(err)
	}
	if err = Verify(module); err != nil {
		t.Fatal(err)
	}
	foundElided := false
	for _, fn := range module.Functions {
		if fn.Name == "Elided" {
			foundElided = true
			if len(fn.Blocks) != 1 {
				t.Fatalf("proven predicate left failure CFG: %d blocks", len(fn.Blocks))
			}
		}
	}
	if !foundElided {
		t.Fatal("missing proof-elimination fixture")
	}
	output := Format(module)
	for _, want := range []string{"int.bitwise and", "float.compare", "array.extract", "named.construct-validated"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %s", want)
		}
	}
}

// Invalid/unknown proof evidence fails before evaluating a conversion operand;
// it cannot turn an unavailable predicate into successful nominal construction.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17–18.
func TestNamedContractProofPreflight(t *testing.T) {
	for _, tt := range []struct {
		class sema.ContractProofClass
		index int
		want  string
	}{
		{sema.ContractProvenFalse, 0, "source diagnostic"},
		{sema.ContractUnavailableDependency, 0, "test dependency"},
		{"unknown", 0, "unknown contract proof class"},
		{sema.ContractProvenTrue, 1, "declaration order"},
	} {
		fb := functionBuilder{owner: &builder{module: &Module{Types: NewTypeTable()}, maxPackage: 22}}
		_, err := fb.buildNamedContractConversion(&ast.CallExpression{Token: lexer.Token{Line: 3, Column: 4}}, sema.ResolvedNamedContractConversion{
			CarrierType:    sema.Type{Name: "int", Kind: sema.IntType},
			ContractProofs: []sema.ResolvedContractProof{{Kind: "Range", Class: tt.class, EffectiveIndex: tt.index, Unavailable: "test dependency"}},
		})
		var unsupported *UnsupportedFeatureError
		if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, tt.want) {
			t.Fatalf("%+v: %v", tt, err)
		}
	}
}

// Nominal scalar equality is admitted only if both its direct comparison and
// existing carrier read are represented; length-zero/one proofs need neither.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14,16,25;
// rules/compiler/semantic_ir.md — §7(4).
func TestNamedCollectionEqualityCarriers(t *testing.T) {
	table := NewTypeTable()
	for _, tt := range []struct {
		kind  TypeKind
		named bool
	}{
		{TypeInt, true}, {TypeUint, true}, {TypeByte, true}, {TypeFloat, true},
		{TypeBool, false}, {TypeChar, false}, {TypeRune, false}, {TypeEnum, false},
		{TypeString, false}, {TypeDecimal, false}, {TypeStruct, false},
	} {
		base := table.Intern(Type{Kind: tt.kind, BitWidth: 32})
		named := table.Intern(Type{Kind: TypeNamed, Identity: "main::" + string(tt.kind), Base: base})
		alias := table.Intern(Type{Kind: TypeNamed, Identity: "main::Alias" + string(tt.kind), Base: named})
		before := len(table.All())
		carrier, ready := contractElementEqualityCarrier(table, alias)
		if ready != tt.named || ready && carrier != base || len(table.All()) != before {
			t.Fatalf("%s: %d %v", tt.kind, carrier, ready)
		}
		for _, length := range []string{"0", "1", "2"} {
			array := table.Intern(Type{Kind: TypeArray, Element: alias, Length: length})
			for _, capability := range NamedContractCapabilities(table, array) {
				if capability.Kind != "Unique" {
					continue
				}
				if length == "2" {
					if capability.Runtime != tt.named {
						t.Fatalf("%s: %+v", tt.kind, capability)
					}
				} else if !capability.StaticOnly || capability.Runtime {
					t.Fatalf("extent %s: %+v", length, capability)
				}
			}
		}
	}
	if _, ready := contractElementEqualityCarrier(nil, 0); ready {
		t.Fatal("missing table admitted")
	}
}
