package secmlir

import (
	"fmt"
	"sort"

	"sec/internal/ir/semantic"
)

// emitDecimalFixedScaleTable writes the frozen fixed scale of every
// fixed-scale named decimal type of the module as the module attribute
// sec.decimal_fixed_scales = {"<identity>" = S : i32, ...}, sorted by
// identity. The named type keeps its identity; the table carries the scale
// obligation (MD-049 § 44(2)) so --sec-verify-decimal-values can reject a
// constant, static or unchecked nominal conversion off the grid. A module
// without such a type writes nothing.
// Rules: rules/mlir/sec_mlir_dialect.md — § 44(2);
// rules/compiler/semantic_ir.md — § 128(2).
func (e *emitter) emitDecimalFixedScaleTable() {
	scales := map[string]int32{}
	for _, typ := range e.module.Types.All() {
		if typ.Kind == semantic.TypeNamed && typ.FixedScale != nil && typ.Identity != "" {
			scales[typ.Identity] = typ.FixedScale.Scale
		}
	}
	if len(scales) == 0 {
		return
	}
	identities := make([]string, 0, len(scales))
	for identity := range scales {
		identities = append(identities, identity)
	}
	sort.Strings(identities)
	e.out.WriteString("sec.decimal_fixed_scales = {")
	for index, identity := range identities {
		if index > 0 {
			e.out.WriteString(", ")
		}
		fmt.Fprintf(&e.out, "%s = %d : i32", mlirString(identity), scales[identity])
	}
	e.out.WriteString("}, ")
}
