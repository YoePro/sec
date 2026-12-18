#ifndef SEC_DIALECT_SEC_LAYOUTOPS_TD
#define SEC_DIALECT_SEC_LAYOUTOPS_TD

// SEC-MLIR-P24 schema-20 operations (sec_mlir_dialect_v20.md §§ 4-9;
// sec-mlir-dialect_package24.md §§ 34-39, 42). Every operation except the
// discharge record names one complete record of the module table sec.layouts
// through its `layout` attribute (#sec.layout<id, plan>) and repeats the
// recorded fact it relies on, which the verifier checks against the record:
// no operation derives an offset, stride or tag from the type at backend
// time. Representation lowering produces these operations; the high-level
// emitter keeps the earlier Place and value operations.

// § 4: a resolved compile-time layout query of the active plan.
class Sec_LayoutQueryOp<string mnemonic> : Sec_Op<mnemonic, [Pure]> {
  let arguments = (ins AnyAttr:$layout, I64Attr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_LayoutSizeOfOp : Sec_LayoutQueryOp<"layout.size_of"> {
  let summary = "Resolved byte size of a layout";
}
def Sec_LayoutAlignOfOp : Sec_LayoutQueryOp<"layout.align_of"> {
  let summary = "Resolved byte alignment of a layout";
}
def Sec_LayoutStrideOfOp : Sec_LayoutQueryOp<"layout.stride_of"> {
  let summary = "Resolved byte stride of a layout";
}
def Sec_LayoutFieldOffsetOp : Sec_Op<"layout.field_offset", [Pure]> {
  let summary = "Resolved byte offset of a struct field, by field identity";
  let arguments = (ins AnyAttr:$layout, I32Attr:$field, I64Attr:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// § 5: the value now has the plan's representation (stage 4 of § 35).
def Sec_ReprMaterializeOp : Sec_Op<"repr.materialize", [Pure]> {
  let summary = "Materialize a value under its complete resolved layout";
  let arguments = (ins AnyAttr:$layout, AnyType:$value);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// § 6 / § 36: a field Place at the recorded offset of its field identity.
def Sec_ReprProjectFieldOp : Sec_Op<"repr.project_field", [Pure]> {
  let summary = "Project a struct field Place at its recorded offset";
  let arguments = (ins AnyAttr:$layout, I32Attr:$field, I64Attr:$offset, AnyType:$base);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

// § 6 / § 37: an element Place at index x recorded stride under a bounds
// proof; a zero-length array has no element.
def Sec_ReprProjectElementOp : Sec_Op<"repr.project_element", [Pure]> {
  let summary = "Project a fixed-array element Place at index times its recorded stride";
  let arguments = (ins AnyAttr:$layout, I64Attr:$stride, StrAttr:$bounds_kind,
                       StrAttr:$bounds_proof, AnyType:$base, AnyType:$index);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

// § 7 / § 38: the active payload Place at its recorded tag and offset.
def Sec_ReprProjectVariantOp : Sec_Op<"repr.project_variant", [Pure]> {
  let summary = "Project the active variant payload Place at its recorded tag and offset";
  let arguments = (ins AnyAttr:$layout, I32Attr:$variant, I64Attr:$tag, I64Attr:$offset,
                       StrAttr:$active_proof, AnyType:$base);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

// § 5: typed load/store at a Place under the recorded load admission.
def Sec_ReprLoadValidatedOp : Sec_Op<"repr.load_validated"> {
  let summary = "Load a value of its resolved layout and admission from a Place";
  let arguments = (ins AnyAttr:$layout, StrAttr:$admission, AnyType:$place);
  let results = (outs AnyType:$value);
  let hasVerifier = 1;
}
def Sec_ReprStoreValidatedOp : Sec_Op<"repr.store_validated"> {
  let summary = "Store a valid value of its resolved layout to a writable Place";
  let arguments = (ins AnyAttr:$layout, AnyType:$place, AnyType:$value);
  let hasVerifier = 1;
}

// § 5: the bit-pattern validity test of a decidable admission.
def Sec_ReprCheckValidityOp : Sec_Op<"repr.check_validity", [Pure]> {
  let summary = "Test the representation validity of a value of its resolved layout";
  let arguments = (ins AnyAttr:$layout, AnyType:$value);
  let results = (outs I1:$valid);
  let hasVerifier = 1;
}

// § 9 / § 42: the explicit proof record of one erased high-level obligation.
def Sec_ReprDischargeOp : Sec_Op<"repr.discharge"> {
  let summary = "Record how one high-level obligation is discharged";
  let arguments = (ins StrAttr:$obligation, StrAttr:$outcome,
                       OptionalAttr<StrAttr>:$proof, OptionalAttr<StrAttr>:$lower_op,
                       OptionalAttr<StrAttr>:$contract, Variadic<I1>:$guard);
  let hasVerifier = 1;
}

#endif // SEC_DIALECT_SEC_LAYOUTOPS_TD
