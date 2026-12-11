#ifndef SEC_DIALECT_SEC_SLICEOPS_TD
#define SEC_DIALECT_SEC_SLICEOPS_TD

// P16 sections 91-103: high-level bounded-reference operations. Length and
// provenance are values/metadata, never descriptor layout or type parameters.
defvar Sec_SliceRangeOperands = (ins AnyType:$source_length, Variadic<AnyType>:$bounds,
    BoolAttr:$start_present, BoolAttr:$end_present, BoolAttr:$end_exclusive,
    BoolAttr:$start_signed, BoolAttr:$end_signed);
// No memory effects does not grant unrestricted speculation: a normalization
// may depend on a dominating proof. Slice observations likewise stay behind
// their source-validity guard (P16 sections 45-46,105-110).
class Sec_SliceRangeOp<string mnemonic> : Sec_Op<mnemonic, [NoMemoryEffect]> {
  let arguments = Sec_SliceRangeOperands;
  let hasVerifier = 1;
}
def Sec_SliceRangeNormalizeOp : Sec_SliceRangeOp<"slice.range_normalize"> {
  let summary = "Normalize a proven-safe range in its original integer carriers";
  let arguments = !con(Sec_SliceRangeOperands, (ins StrAttr:$proof_kind));
  let results = (outs AnyType:$start, AnyType:$length);
}
def Sec_SliceRangeCheckOp : Sec_SliceRangeOp<"slice.range_check"> {
  let summary = "Total range validation with normalized uints and canonical RangeError";
  let results = (outs AnyType:$start, AnyType:$length, I1:$failed, AnyType:$error);
}

class Sec_SliceBorrowOp<string mnemonic> : Sec_Op<mnemonic> {
  let arguments = !con(Sec_ReferenceMetadata,
    (ins AnyType:$source, AnyType:$start, AnyType:$length));
  let results = (outs AnyType:$slice);
  let hasVerifier = 1;
}
def Sec_SliceBorrowSharedOp : Sec_SliceBorrowOp<"slice.borrow_shared">;
def Sec_SliceBorrowMutOp : Sec_SliceBorrowOp<"slice.borrow_mut">;
def Sec_SliceReborrowSharedOp : Sec_SliceBorrowOp<"slice.reborrow_shared">;
def Sec_SliceReborrowMutOp : Sec_SliceBorrowOp<"slice.reborrow_mut">;

class Sec_SliceTransferOp<string mnemonic> : Sec_Op<mnemonic> {
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source));
  let results = (outs AnyType:$slice);
  let hasVerifier = 1;
}
def Sec_SliceCopySharedOp : Sec_SliceTransferOp<"slice.copy_shared">;
def Sec_SliceMoveMutOp : Sec_SliceTransferOp<"slice.move_mut">;

// MD-126: a string range over a string Place. The normalized rune tuple
// comes from slice.range_normalize/range_check whose source length is the
// static rune count or sec.string.rune_len of the same Place.
// Rules: rules/collections/collections.md 7.10; rules/compiler/semantic_ir.md 17(9).
def Sec_StringViewBorrowOp : Sec_SliceBorrowOp<"string.view_borrow">;
def Sec_StringRuneLenOp : Sec_Op<"string.rune_len"> {
  let summary = "Observe the Unicode-scalar count of a string Place without reading it";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}

// MD-126: decode the Unicode scalar at a hidden view-relative UTF-8 cursor.
// The rune is a value; no text is copied. The cursor is not a source index.
// Rules: rules/control-flow/flowcontrol_for.md 19; rules/compiler/semantic_ir.md 17(10).
def Sec_StringViewDecodeNextOp : Sec_Op<"string_view.decode_next"> {
  let summary = "Decode the next rune of a StringView by value";
  let arguments = (ins AnyType:$view, AnyType:$cursor);
  let results = (outs I1:$has, AnyType:$value, AnyType:$next);
  let hasVerifier = 1;
}

// P23 §§ 5, 10, 12 (phase A): read-only observations of an immutable string
// value. The byte count is value.SizeOf (MD-058); sec.string.rune_len also
// accepts a !sec.string value for string.Len. Equality is ordinal content
// equality of the valid UTF-8 payload, never descriptor identity. None of
// them allocates or reads past the payload; the physical form is the plan's
// string descriptor (layout.md § 20(6)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 10, 12, 33-35.
def Sec_StringByteLenOp : Sec_Op<"string.byte_len", [Pure]> {
  let summary = "UTF-8 payload byte count of a string value (value.SizeOf)";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}
def Sec_StringEqualsOp : Sec_Op<"string.equals", [Pure]> {
  let summary = "Ordinal content equality of two string values";
  let arguments = (ins AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// MD-126: UTF-8 byte count within a view (StringView.SizeOf), observe only.
def Sec_StringViewByteLenOp : Sec_Op<"string_view.byte_len"> {
  let summary = "Observe the UTF-8 byte count of a StringView";
  let arguments = (ins AnyType:$view);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}

def Sec_SliceLenOp : Sec_Op<"slice.len"> {
  let summary = "Observe an unsigned element count without reading elements";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}
// collections.md section 7.9: Fill replaces every element of a mutable slice
// with a trivial copy of one value, in increasing index order, behind the
// source-validity guard; Len and storage identity are unchanged.
def Sec_SliceFillOp : Sec_Op<"slice.fill"> {
  let summary = "Replace every element of a mutable slice with one value";
  let arguments = (ins AnyType:$source, AnyType:$value);
  let hasVerifier = 1;
}
def Sec_SliceIndexInBoundsOp : Sec_Op<"slice.index_in_bounds", [NoMemoryEffect]> {
  let arguments = (ins AnyType:$source, AnyType:$index, BoolAttr:$index_signed);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
def Sec_SliceElementPlaceOp : Sec_Op<"slice.element_place"> {
  let summary = "Form a proven or guarded element Place with source authority";
  let arguments = !con(Sec_ReferenceMetadata, (ins AnyType:$source, AnyType:$index,
    BoolAttr:$index_signed, StrAttr:$bounds_kind, StrAttr:$bounds_proof));
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}
#endif
