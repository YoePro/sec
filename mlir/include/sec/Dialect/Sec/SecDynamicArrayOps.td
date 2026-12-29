#ifndef SEC_DIALECT_SEC_DYNAMICARRAYOPS_TD
#define SEC_DIALECT_SEC_DYNAMICARRAYOPS_TD

// SEC-MLIR-P18 sections 81-96: schema-14 owning dynamic arrays and the
// general storage transitions. Every operation observes or changes the owner
// through its Place; capacity, backing and descriptor fields are never
// physical values a program can read. Allocation facts are the resolved Sema
// identities; no allocator, address or layout is selected here.

// Resolved backing facts (P18 sections 21-31, 56, 59). Identities are
// non-zero i32 values; vocabularies are verified by the operations.
defvar Sec_BackingFacts = (ins
    OptionalAttr<I32Attr>:$domain,
    OptionalAttr<StrAttr>:$transition,
    OptionalAttr<I32Attr>:$allocation,
    OptionalAttr<I32Attr>:$allocation_context,
    OptionalAttr<StrAttr>:$origin,
    OptionalAttr<StrAttr>:$relation,
    OptionalAttr<StrAttr>:$authority,
    OptionalAttr<I32Attr>:$reclamation,
    OptionalAttr<StrAttr>:$stability,
    OptionalAttr<StrAttr>:$space);

// Section 83: the canonical non-allocating empty owner.
def Sec_DynamicArrayEmptyOp : Sec_Op<"dynamic_array.empty", [Pure]> {
  let summary = "Create the empty owning dynamic array without allocation";
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// Section 84: a candidate owner with at least `count` capacity and an
// established backing domain, usable only when `failed` is false.
def Sec_DynamicArrayAllocateOp : Sec_Op<"dynamic_array.allocate"> {
  let summary = "Total fallible allocation of an empty owner with capacity";
  let arguments = !con((ins Optional<AnyType>:$context, StrAttr:$count), Sec_BackingFacts);
  let results = (outs AnyType:$array, I1:$failed, AnyType:$error);
  let hasVerifier = 1;
}

class Sec_DynamicArrayObserveOp<string mnemonic, string text>
    : Sec_Op<mnemonic, [NoMemoryEffect]> {
  let summary = text;
  let arguments = (ins AnyType:$owner);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
// Sections 85-87: length as uint or proven int, and the core-internal capacity.
def Sec_DynamicArrayLenOp : Sec_DynamicArrayObserveOp<"dynamic_array.len",
    "Observe the runtime length as uint through the owner Place">;
def Sec_DynamicArrayLenIntOp : Sec_DynamicArrayObserveOp<"dynamic_array.len_int",
    "Observe the runtime length as int under the proven representability rule">;
def Sec_DynamicArrayCapacityInternalOp : Sec_DynamicArrayObserveOp<"dynamic_array.capacity_internal",
    "Observe the compiler/core-internal capacity; never ordinary member lookup">;
// Schema 25: the unsafe `.Ptr` of the owner, the address of its first element.
// It reads no element; of an empty array it is unspecified and never readable
// (sec_mlir_dialect_v25.md section 16).
def Sec_DynamicArrayDataPtrOp : Sec_DynamicArrayObserveOp<"dynamic_array.data_ptr",
    "Address of the first element as a raw pointer">;
// Sections 63-67: descriptor-state tests of the growth protocol.
def Sec_DynamicArrayHasBackingOp : Sec_DynamicArrayObserveOp<"dynamic_array.has_backing",
    "Test whether the owner has an established backing domain">;

// The number of further elements is the constant `count` or, for a list
// reservation (section 13E), the runtime uint `additional`; exactly one.
def Sec_DynamicArrayHasCapacityOp : Sec_Op<"dynamic_array.has_capacity", [NoMemoryEffect]> {
  let summary = "Test whether `count` more elements fit without growth";
  let arguments = (ins AnyType:$owner, Optional<AnyType>:$additional, OptionalAttr<StrAttr>:$count);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// Section 88: the total bounds predicate 0 <= index < length.
def Sec_DynamicArrayIndexInBoundsOp : Sec_Op<"dynamic_array.index_in_bounds", [NoMemoryEffect]> {
  let summary = "Total dynamic-array bounds predicate";
  let arguments = (ins AnyType:$owner, AnyType:$index, BoolAttr:$index_signed);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// Section 89: the guarded element Place with the owner's authority and its
// current backing-domain dependency; no pointer arithmetic is exposed.
def Sec_DynamicArrayElementPlaceOp : Sec_Op<"dynamic_array.element_place"> {
  let summary = "Form a guarded dynamic-array element Place";
  let arguments = (ins AnyType:$owner, AnyType:$index, BoolAttr:$index_signed,
                       StrAttr:$bounds_kind, StrAttr:$bounds_proof, I32Attr:$backing_domain);
  let results = (outs AnyType:$place);
  let hasVerifier = 1;
}

// Section 90: initialize the element at the old length and increment the
// length after capacity is ensured; it never allocates.
def Sec_DynamicArrayAppendPreparedOp : Sec_Op<"dynamic_array.append_prepared"> {
  let summary = "Append into ensured capacity without allocation";
  let arguments = (ins AnyType:$owner, AnyType:$element);
  let hasVerifier = 1;
}

// Section 90 extension (P18-17, collections.md section 6.7): append the
// `count` consecutive values lower, lower+1, ... of a compile-time range
// segment into capacity ensured for exactly that count. One compact
// operation, never one append per value; it never allocates.
def Sec_DynamicArrayAppendRangePreparedOp : Sec_Op<"dynamic_array.append_range_prepared"> {
  let summary = "Append a compact range segment into ensured capacity without allocation";
  let arguments = (ins AnyType:$owner, AnyType:$lower, StrAttr:$count);
  let hasVerifier = 1;
}

// Section 13B (collections.md section 6.8): Clear sets the length to zero and
// retains the backing; it never allocates or fails and changes no epoch. An
// element that needs destruction names its element destruction plan, run in
// reverse logical index order over the initialized prefix.
def Sec_DynamicArrayClearOp : Sec_Op<"dynamic_array.clear"> {
  let summary = "Clear a dynamic array, retaining its backing";
  let arguments = (ins AnyType:$owner, OptionalAttr<StrAttr>:$destruction_plan);
  let hasVerifier = 1;
}

// Section 13C (collections.md section 6.9): RemoveAt extracts the element at
// a guarded in-bounds index, shifts later elements left and decrements the
// length. It never allocates and changes no epoch. An element that is not
// trivially copyable and destructible leaves as an owned value.
def Sec_DynamicArrayRemoveAtOp : Sec_Op<"dynamic_array.remove_at"> {
  let summary = "Extract a guarded element and compact the suffix";
  let arguments = (ins AnyType:$owner, AnyType:$index, BoolAttr:$index_signed,
                       StrAttr:$bounds_kind, StrAttr:$bounds_proof);
  let results = (outs AnyType:$element);
  let hasVerifier = 1;
}

// Section 13F (collections.md section 13.10): the last live element moves to
// a guarded in-bounds index and the elements from there on shift one step
// right. It relocates within the backing: no copy, length or epoch change.
def Sec_DynamicArrayMoveLastOp : Sec_Op<"dynamic_array.move_last"> {
  let summary = "Move the last element to a guarded index";
  let arguments = (ins AnyType:$owner, AnyType:$index, BoolAttr:$index_signed,
                       StrAttr:$bounds_kind, StrAttr:$bounds_proof);
  let hasVerifier = 1;
}

// Section 13D (collections.md section 3.4): instance SizeOf is Len times the
// element layout stride of the target plan, an unchecked uint observation.
def Sec_DynamicArrayPayloadSizeOp : Sec_Op<"dynamic_array.payload_size", [NoMemoryEffect]> {
  let summary = "Observe the represented payload bytes of a dynamic array";
  let arguments = (ins AnyType:$owner, StrAttr:$stride);
  let results = (outs AnyType:$size);
  let hasVerifier = 1;
}

// Section 91: fallible backing establishment or growth with its static
// canonical transition; failure leaves the owner unchanged. The inputs are an
// optional selected allocation context, then the optional runtime number of
// further elements that replaces `count` (section 13E).
def Sec_DynamicArrayGrowBackingOp : Sec_Op<"dynamic_array.grow_backing"> {
  let summary = "Compiler/core-internal fallible backing growth";
  let arguments = !con((ins AnyType:$owner, Variadic<AnyType>:$inputs, OptionalAttr<StrAttr>:$count), Sec_BackingFacts);
  let results = (outs I1:$failed, AnyType:$error);
  let hasVerifier = 1;
  let extraClassDeclaration = [{
    ::mlir::Value getContext() {
      auto inputs = getInputs();
      return !inputs.empty() && (getCount() || inputs.size() > 1) ? inputs.front() : ::mlir::Value();
    }
    ::mlir::Value getAdditional() { return getCount() || getInputs().empty() ? ::mlir::Value() : getInputs().back(); }
  }];
}

// Sections 92-96: general storage transitions of one owner's backing domain.
class Sec_StorageTransitionOp<string mnemonic, string text> : Sec_Op<mnemonic> {
  let summary = text;
  let arguments = !con((ins AnyType:$owner), Sec_BackingFacts);
  let hasVerifier = 1;
}
def Sec_StorageEstablishDomainOp : Sec_StorageTransitionOp<"storage.establish_domain",
    "Absent -> Live(initial epoch) with origin, relation, authority, stability and space">;
def Sec_StorageAdvanceEpochOp : Sec_StorageTransitionOp<"storage.advance_epoch",
    "Live(old) -> Live(new) for the same logical domain; invalidates old dependencies">;
def Sec_StorageEndDomainOp : Sec_StorageTransitionOp<"storage.end_domain",
    "Live -> Ended; no physical deallocation by itself">;
def Sec_StorageReclaimOp : Sec_StorageTransitionOp<"storage.reclaim",
    "Consume the resolved owning-value reclamation plan; never element destruction">;

// Lowering-internal bridges (P24-48): only --sec-lower-dynamic-arrays creates
// them and --sec-lower-strings discharges them. The emitter never writes them
// and --sec-check-lowering-support refuses them as input.
// An address the lowering computed, with its semantic pointee.
def Sec_LoweredTypedAddressOp : Sec_Op<"lowered.typed_address", [Pure]> {
  let summary = "Typed view of a lowered address";
  let arguments = (ins AnyType:$address);
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}
// A dynamic-epoch reference to `address`, in the domain and epoch of the
// reference `source`: a callee returned the address of a referent it was lent.
def Sec_LoweredRebaseReferenceOp : Sec_Op<"lowered.rebase_reference", [Pure]> {
  let summary = "Dynamic-epoch reference rebuilt around a returned address";
  let arguments = (ins AnyType:$address, AnyType:$source);
  let results = (outs AnyType:$reference);
  let hasVerifier = 1;
}
// The address of a static whose LLVM global does not exist yet; its symbol
// becomes one when the static's physical type is selected.
def Sec_LoweredStaticAddressOp : Sec_Op<"lowered.static_address", [Pure]> {
  let summary = "Address of a static named through a Place";
  let arguments = (ins FlatSymbolRefAttr:$global);
  let results = (outs AnyType:$address);
}
// An integer moved between its semantic type and a signless carrier, extended
// by the source's signedness or truncated; the caller has checked the range.
def Sec_LoweredIntCarrierOp : Sec_Op<"lowered.int_carrier", [Pure]> {
  let summary = "Integer at another carrier width";
  let arguments = (ins AnyType:$value, BoolAttr:$is_signed);
  let results = (outs AnyType:$result);
}
// Grow the backing of the descriptor at `slot` for `count` more elements;
// status 0 grown, 1 refused allocation, 2 unrepresentable size.
def Sec_LoweredGrowDynamicArrayOp : Sec_Op<"lowered.grow_dynamic_array"> {
  let summary = "Fallible growth of a lowered dynamic-array descriptor";
  let arguments = (ins AnyType:$slot, AnyType:$context, AnySignlessInteger:$count,
                       AnySignlessInteger:$stride, AnySignlessInteger:$align);
  let results = (outs I8:$status);
}

#endif
