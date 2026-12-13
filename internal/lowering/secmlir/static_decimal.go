package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
)

// staticDecimalText transports the verified coefficient and signed scale without
// reparsing a lexeme, rescaling, narrowing or normalizing the representation.
// Rules: rules/mlir/sec_mlir_dialect.md — §44(3);
// rules/compiler/semantic_ir.md — §§12,28; rules/memory/layout.md — §19.
func staticDecimalText(value semantic.DecimalConstant) string {
	return fmt.Sprintf("{decimal = {coefficient = %s, scale = %d : i32}}", mlirString(value.Coefficient.String()), value.Scale)
}
