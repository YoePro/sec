package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/sema"
)

// staticDecimalConstant consumes the already validated, scale-bearing CTE
// value. Equal rationals (1.2 and 1.20) may have different represented scales;
// neither Exact nor Lexeme may reconstruct or normalize that representation.
// Rules: rules/compiler/semantic_ir.md — §§12,28(5);
// rules/compiler/compile_time_evaluation.md — §32;
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §13(1).
func (b *builder) staticDecimalConstant(value sema.DefaultConstant, typeID TypeID) (*DecimalConstant, bool) {
	if value.Kind != sema.DecimalType || value.Decimal == nil || value.Decimal.Coefficient == nil {
		return nil, false
	}
	bits := decimalCoefficientBitsOf(b.module.Types, typeID)
	if value.DecimalBits != 0 && value.DecimalBits != bits {
		return nil, false
	}
	decimal := &DecimalConstant{Coefficient: new(big.Int).Set(value.Decimal.Coefficient), Scale: value.Decimal.Scale}
	if verifyStaticDecimalInitializer(b.module, typeID, decimal) != nil {
		return nil, false
	}
	return decimal, true
}

// verifyStaticDecimalInitializer checks the exact carrier coefficient and any
// frozen named scale. A wider carrier is not permission to normalize a too-wide
// coefficient or move it to a different scale. No host-sized conversion occurs.
// Rules: rules/compiler/semantic_ir.md — §§12,28,128(3);
// rules/memory/layout.md — decimal carriers; rules/mlir/sec_mlir_dialect.md — §44(2).
func verifyStaticDecimalInitializer(module *Module, typeID TypeID, decimal *DecimalConstant) error {
	if decimal == nil || decimal.Coefficient == nil || !typeHasKind(module.Types, typeID, TypeDecimal) && !typeHasKind(module.Types, typeID, TypeDecimal128) {
		return fmt.Errorf("decimal initializer requires a scale-bearing decimal value")
	}
	bits := decimalCoefficientBitsOf(module.Types, typeID)
	limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	if decimal.Coefficient.Cmp(new(big.Int).Neg(new(big.Int).Set(limit))) < 0 || decimal.Coefficient.Cmp(limit) >= 0 {
		return fmt.Errorf("decimal initializer coefficient is outside its %d-bit carrier", bits)
	}
	if scale, fixed := fixedDecimalScale(module.Types, typeID); fixed && decimal.Scale != scale.Scale {
		return fmt.Errorf("decimal initializer of a fixed-scale type has scale %d, want %d", decimal.Scale, scale.Scale)
	}
	return nil
}
