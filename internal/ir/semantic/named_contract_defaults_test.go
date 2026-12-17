package semantic

import (
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"

	"sec/internal/sema"
)

// Named defaults and omitted aggregate fields use canonical prevalidated values.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/default_values.md — §§ 4, 6–10, 20–23, 28.
func TestNamedContractDefaults(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/named_contract_defaults.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(data), 22)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	bytes, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Deserialize(bytes); err != nil {
		t.Fatal(err)
	}
	foundTemplate := false
	for _, fn := range module.Functions {
		producers := map[ValueID]Operation{}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				for _, result := range op.Results {
					producers[result.ID] = op
				}
			}
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				element, _ := module.Types.Lookup(op.ArrayElementType)
				if op.Kind == OpArrayFill && element.Identity == "main::Positive" {
					template := producers[op.Operands[0]]
					if template.Kind != OpConstInt || template.Integer.String() != "1" || template.DefaultOrigin == nil || template.DefaultOrigin.Context != DefaultContextArrayElement {
						t.Fatalf("constrained array element lost its resolved default: %+v", template)
					}
					foundTemplate = true
				}
			}
		}
	}
	if !foundTemplate {
		t.Fatal("missing constrained element default template")
	}
	values := map[string]string{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpConstInt && len(op.Results) == 1 {
					typ, _ := module.Types.Lookup(op.Results[0].Type)
					values[typ.Identity] = op.Integer.String()
				}
				if op.Kind == OpNamedConvert && op.DefaultOrigin != nil {
					typ, _ := module.Types.Lookup(op.Results[0].Type)
					if typ.Identity == "main::Some3" {
						values[typ.Identity] = "prevalidated-array"
					}
				}
			}
		}
	}
	for key, want := range map[string]string{"main::Positive": "1", "main::Port": "8080", "main::Some3": "prevalidated-array"} {
		if values[key] != want {
			t.Fatalf("%s default = %s, want %s", key, values[key], want)
		}
	}
}

// Invalid explicit defaults and unavailable resolutions are rejected even if a
// caller presents a synthesized fallback; no partial value is emitted.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/default_values.md — §§ 9(7)–(8).
func TestNamedContractDefaultRejectsFallback(t *testing.T) {
	for _, tt := range []struct {
		typ        sema.Type
		resolution sema.DefaultResolution
	}{
		{sema.Type{Name: "Bad", Kind: sema.IntType, InvalidExplicitDefault: true}, sema.DefaultResolution{Kind: sema.NamedDefault, Value: sema.DefaultConstant{Integer: big.NewInt(1)}}},
		{sema.Type{Name: "Missing", Kind: sema.IntType}, sema.DefaultResolution{Kind: sema.NoDefault}},
	} {
		fb := functionBuilder{owner: &builder{module: &Module{Types: NewTypeTable()}, maxPackage: 22}}
		_, err := fb.buildResolvedDefault(tt.typ, tt.resolution, Location{})
		var unsupported *UnsupportedFeatureError
		if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "invalid or unavailable resolved default") {
			t.Fatalf("fallback accepted: %v", err)
		}
	}
}

// The standalone IR verifier independently rejects forged nominal default
// facts; scalar/template constants remain checked against their own contracts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/contracts.md — §§ 9, 12(1).
func TestNamedContractDefaultVerifier(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/named_contract_defaults.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		mutate func(*Module) bool
	}{
		{"length", func(m *Module) bool {
			for i := range m.Types.types {
				if m.Types.types[i].Identity == "main::Some3" {
					m.Types.types[i].Contracts[0].Length = "4"
					return true
				}
			}
			return false
		}},
		{"unique", func(m *Module) bool {
			for i := range m.Types.types {
				if m.Types.types[i].Identity == "main::Some3" {
					m.Types.types[i].Contracts = append(m.Types.types[i].Contracts, ContractFact{Kind: "unique", DeclarationIndex: 2})
					return true
				}
			}
			return false
		}},
		{"element", func(m *Module) bool {
			for _, fn := range m.Functions {
				for _, b := range fn.Blocks {
					for i := range b.Operations {
						op := &b.Operations[i]
						if op.Kind == OpConstInt && len(op.Results) == 1 {
							typ, _ := m.Types.Lookup(op.Results[0].Type)
							if typ.Identity == "main::Positive" {
								op.Integer = big.NewInt(0)
								return true
							}
						}
					}
				}
			}
			return false
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			module, err := analyzedModule(t, string(data), 22)
			if err != nil {
				t.Fatal(err)
			}
			if !tt.mutate(module) {
				t.Fatal("fixture did not exercise mutation")
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), "violates contract") {
				t.Fatalf("invalid prevalidated default: %v", err)
			}
		})
	}
}

// A legal non-trivial named array is not materialized by relabelling an owned
// carrier as an immediate value: its nominal ownership transfer must exist.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/mlir/packages/sec-mlir-dialect_package17.md — ownership transfer.
func TestNamedContractDefaultOwnershipBoundary(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/named_contract_defaults_unsupported.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, err = hostedModule(t, string(data), 22)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "nominal ownership transfer") {
		t.Fatalf("ownership gate: %v", err)
	}
}
