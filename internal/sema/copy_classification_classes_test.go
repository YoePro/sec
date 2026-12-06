package sema

import "testing"

// Sec has no semantically copyable classification: a value is trivially
// copyable, conditionally copyable, move-only or non-copyable, and no
// type-defined operation runs for an implicit copy. Every builtin type and
// every aggregate over one classifies into exactly those four classes.
// Rules: rules/memory/copy_move.md — §§ 3.1–3.4;
// rules/mlir/sec_mlir_dialect.md — amendment v11.41.8.
func TestCopyClassificationHasNoSemanticClass(t *testing.T) {
	known := map[CopyClassification]bool{CopyTrivial: true, CopyConditional: true, CopyMoveOnly: true, CopyNonCopyable: true}
	for name, typ := range builtinTypes() {
		element := typ
		for _, candidate := range []Type{
			typ,
			{Kind: ArrayType, Element: &element, ArrayLengthDecimal: "2", ArrayLength: 2},
			{Kind: StructType, Name: "Holder", Fields: []StructField{{Name: "value", Type: typ}}},
			{Kind: ResultType, TypeArgs: []Type{typ, builtinType("CollectionError")}},
		} {
			if class := CopyClassificationOf(candidate); !known[class] {
				t.Errorf("%s (%s) classifies as %q, outside trivial, conditional, move-only and non-copyable", name, candidate.Kind, class)
			}
		}
	}
}
