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
// Schema 19 § 8: the core-private subrange behind Trim and Split. Core proves
// start <= end <= byte length and scalar alignment; the result shares the
// source's backing, so nothing is checked, copied or allocated.
def Sec_StringSubrangeUncheckedOp : Sec_Op<"string.subrange_unchecked", [Pure]> {
  let summary = "Core-proven byte subrange sharing a string value's backing";
  let arguments = (ins AnyType:$source, AnyType:$start, AnyType:$end);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_StringEqualsOp : Sec_Op<"string.equals", [Pure]> {
  let summary = "Ordinal content equality of two string values";
  let arguments = (ins AnyType:$left, AnyType:$right);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
// P23 §§ 12-13: ordinal order and the core byte-content tests. Compare
// yields a negative, zero or positive int; StartsWith/EndsWith reject an
// empty needle and Contains accepts it, exactly as the core source defines.
def Sec_StringCompareOp : Sec_Op<"string.compare", [Pure]> {
  let summary = "Ordinal lexicographic order of two string values";
  let arguments = (ins AnyType:$left, AnyType:$right);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_StringStartsWithOp : Sec_Op<"string.starts_with", [Pure]> {
  let summary = "Whether a string value begins with a non-empty prefix";
  let arguments = (ins AnyType:$source, AnyType:$needle);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
def Sec_StringEndsWithOp : Sec_Op<"string.ends_with", [Pure]> {
  let summary = "Whether a string value ends with a non-empty suffix";
  let arguments = (ins AnyType:$source, AnyType:$needle);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
def Sec_StringContainsOp : Sec_Op<"string.contains", [Pure]> {
  let summary = "Whether a string value contains a needle (empty matches)";
  let arguments = (ins AnyType:$source, AnyType:$needle);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}
// P23 §§ 13-14, types.md § 9.5(10): rune-position searches. index_of
// searches from the rune start; both yield the matched rune index and a
// found flag (an empty needle matches at start, or at .Len for last_index_of).
def Sec_StringIndexOfOp : Sec_Op<"string.index_of", [Pure]> {
  let summary = "First rune index of a needle at or after a rune start";
  let arguments = (ins AnyType:$source, AnyType:$needle, AnyType:$start);
  let results = (outs AnyType:$index, I1:$found);
  let hasVerifier = 1;
}
def Sec_StringLastIndexOfOp : Sec_Op<"string.last_index_of", [Pure]> {
  let summary = "Last rune index of a needle";
  let arguments = (ins AnyType:$source, AnyType:$needle);
  let results = (outs AnyType:$index, I1:$found);
  let hasVerifier = 1;
}
// core-library.md § 5.3, P23 §§ 5, 10-11: the sequential payload reads of
// the core string-to-array materializations. Both take a string value and a
// hidden uint byte offset and yield (has, element, next offset): byte_at reads
// one encoded UTF-8 byte as ui8 or !sec.char (same numeric value),
// decode_next decodes the Unicode scalar at the offset as !sec.rune. At or
// past the payload end has is false. They read only within the payload.
def Sec_StringByteAtOp : Sec_Op<"string.byte_at", [Pure]> {
  let summary = "Read one UTF-8 byte of a string value at a byte offset";
  let arguments = (ins AnyType:$source, AnyType:$offset);
  let results = (outs I1:$has, AnyType:$value, AnyType:$next);
  let hasVerifier = 1;
}
def Sec_StringDecodeNextOp : Sec_Op<"string.decode_next", [Pure]> {
  let summary = "Decode the Unicode scalar of a string value at a byte offset";
  let arguments = (ins AnyType:$source, AnyType:$offset);
  let results = (outs I1:$has, AnyType:$value, AnyType:$next);
  let hasVerifier = 1;
}

// P23 sections 19, 21-22, 34 (MD-004, MD-039): one runtime concatenation as a
// single materialization through the Sema-selected allocation context. The
// segments are the already evaluated pieces in source order: constant-string,
// string, fallible-text and materialized-string (the successful result of a
// user ToString hole) are !sec.string,
// char and rune their scalars. A builtin-formatted segment is an interpolation
// hole's scalar value (bool, integer, float, decimal, char, rune or a named
// string) whose text the Sema-selected compiler-known ToString named in the
// parallel formatters array writes into the same materialization; every other
// formatters entry is empty. failure "panic" yields !sec.string and panics
// with panic_reason; "try" yields !sec.result<!sec.string, StringError>. No
// allocator, byte layout or copy protocol is chosen here.
def Sec_StringMaterializeOp : Sec_Op<"string.materialize"> {
  let summary = "Materialize one concatenation through an allocation context";
  let arguments = (ins AnyType:$context, Variadic<AnyType>:$segments,
                       StrArrayAttr:$segment_kinds, StrAttr:$failure,
                       OptionalAttr<I32Attr>:$panic_reason,
                       OptionalAttr<StrArrayAttr>:$formatters);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// MD-126: UTF-8 byte count within a view (StringView.SizeOf), observe only.
def Sec_StringViewByteLenOp : Sec_Op<"string_view.byte_len"> {
  let summary = "Observe the UTF-8 byte count of a StringView";
  let arguments = (ins AnyType:$view);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}

// core-library.md section 5.8: the text of a view as a string value sharing
// the view's bytes. Only string observations and a materialization read it.
def Sec_StringViewTextOp : Sec_Op<"string_view.text"> {
  let summary = "Observe the UTF-8 text of a StringView";
  let arguments = (ins AnyType:$view);
  let results = (outs AnyType:$text);
  let hasVerifier = 1;
}

def Sec_SliceLenOp : Sec_Op<"slice.len"> {
  let summary = "Observe an unsigned element count without reading elements";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$length);
  let hasVerifier = 1;
}
// Schema 25: the unsafe `.Ptr` of a slice, the address of its first element,
// behind the source-validity guard. It reads no element and ends no borrow
// (sec_mlir_dialect_v25.md section 16).
def Sec_SliceDataPtrOp : Sec_Op<"slice.data_ptr"> {
  let summary = "Address of the first slice element as a raw pointer";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$pointer);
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
