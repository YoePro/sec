package semantic

import (
	"math/big"
	"os"
	"strings"
	"testing"

	"sec/internal/sema"
)

// TestDecimalStaticInitializers preserves coefficient AND scale from source CTE,
// including equal values with different scales, named grids and aggregate leaves.
// Rules: rules/compiler/semantic_ir.md — §§12,28,128;
// rules/compiler/compile_time_evaluation.md — §32; MD-049 §13(1).
func TestDecimalStaticInitializers(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/decimal_statics/matrix.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(data), 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{"decimal.coefficient=120/scale=2", "decimal.coefficient=12/scale=1", "decimal.coefficient=0/scale=3", "decimal.coefficient=-1230/scale=2", "decimal.coefficient=1/scale=-3", "decimal.coefficient=922337203685477580812345/scale=0", "decimal.coefficient=150/scale=2", "{decimal.coefficient=120/scale=2, decimal.coefficient=2300/scale=3}"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s: %s", want, text)
		}
	}
	encoded, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if Format(restored) != text {
		t.Fatal("decimal static changed in transport")
	}
	for i := range restored.Statics {
		if decimal := restored.Statics[i].Initializer.Decimal; decimal != nil {
			decimal.Coefficient.SetInt64(999)
		}
	}
	if Format(module) != text {
		t.Fatal("transport aliases coefficients")
	}
}

// TestDecimalStaticVerifier rejects wrong leaf kinds, carrier overflow, missing
// coefficients and named grid violations; extreme valid i32 scales need no
// exponentiation or conversion to host-sized numerics.
// Rules: rules/compiler/semantic_ir.md — §§12,28,128(3); layout.md — decimal carriers.
func TestDecimalStaticVerifier(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/decimal_statics/matrix.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := analyzedModule(t, string(data), 21)
	if err != nil {
		t.Fatal(err)
	}
	var scalar, wide, fixed Static
	for _, s := range module.Statics {
		switch {
		case strings.HasSuffix(s.Name, "::Scaled"):
			scalar = s
		case strings.HasSuffix(s.Name, "::Wide"):
			wide = s
		case strings.HasSuffix(s.Name, "::Fixed"):
			fixed = s
		}
	}
	if scalar.ID == 0 || wide.ID == 0 || fixed.ID == 0 {
		t.Fatal("missing fixture statics")
	}
	for _, test := range []struct {
		name  string
		typ   TypeID
		value *DecimalConstant
	}{
		{"missing", scalar.Type, &DecimalConstant{}},
		{"overflow64", scalar.Type, &DecimalConstant{Coefficient: new(big.Int).Lsh(big.NewInt(1), 63)}},
		{"underflow64", scalar.Type, &DecimalConstant{Coefficient: new(big.Int).Sub(new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 63)), big.NewInt(1))}},
		{"overflow128", wide.Type, &DecimalConstant{Coefficient: new(big.Int).Lsh(big.NewInt(1), 127)}},
		{"wrong-scale", fixed.Type, &DecimalConstant{Coefficient: big.NewInt(15), Scale: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := verifyStaticInitializer(module, test.typ, StaticInitializer{Decimal: test.value}); err == nil {
				t.Fatal("invalid decimal initializer accepted")
			}
		})
	}
	integer := module.Types.Intern(Type{Kind: TypeInt, BitWidth: 64, Signed: true})
	if verifyStaticInitializer(module, integer, scalar.Initializer) == nil {
		t.Fatal("decimal on integer type accepted")
	}
	both := scalar.Initializer
	both.Integer = big.NewInt(120)
	if verifyStaticInitializer(module, scalar.Type, both) == nil {
		t.Fatal("two initializer kinds accepted")
	}
	for _, scale := range []int32{-2147483648, 2147483647} {
		if err := verifyStaticInitializer(module, scalar.Type, StaticInitializer{Decimal: &DecimalConstant{Coefficient: big.NewInt(1), Scale: scale}}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDecimalStaticConsumesScaleBearingCTE proves the literal text and equal
// rational are not substitutes for the stored pair and snapshots are detached.
// Rules: rules/compiler/compile_time_evaluation.md — §32; MD-049 §13(1).
func TestDecimalStaticConsumesScaleBearingCTE(t *testing.T) {
	module := &Module{Types: NewTypeTable()}
	typ := module.Types.Intern(Type{Kind: TypeDecimal})
	b := builder{module: module}
	value := sema.DefaultConstant{Kind: sema.DecimalType, Lexeme: "not decimal text", Exact: big.NewRat(6, 5), Decimal: &sema.DecimalValue{Coefficient: big.NewInt(120), Scale: 2}, DecimalBits: 64}
	got, ok := b.staticDecimalConstant(value, typ)
	if !ok || got.Coefficient.Int64() != 120 || got.Scale != 2 {
		t.Fatal(got, ok)
	}
	value.Decimal.Coefficient.SetInt64(7)
	if got.Coefficient.Int64() != 120 {
		t.Fatal("coefficient aliases Sema")
	}
	value.Decimal = nil
	if _, ok := b.staticDecimalConstant(value, typ); ok {
		t.Fatal("missing pair reconstructed from rational/text")
	}
}
