// Schema 20: the raw-pointer and inline-assembly boundary of unsafe code
// (raw_pointers.md §§ 9, 17(7), 32-33; inline_assembly.md). A
// !sec.raw_ptr<T> value is an unchecked address with its pointee
// interpretation only: no ownership, non-null, bounds, provenance, lifetime
// or alignment facts. The raw-pointer operations neither read nor write
// memory; sec.asm is observable.
#ifndef SEC_DIALECT_SEC_RAW_POINTER_OPS_TD
#define SEC_DIALECT_SEC_RAW_POINTER_OPS_TD

// The payload address of a string value (string.Ptr). The address of an
// empty string is unspecified and never readable (layout.md § 20(6)).
def Sec_StringDataPtrOp : Sec_Op<"string.data_ptr", [Pure]> {
  let summary = "Payload address of a string value as RawPtr[byte]";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}

// uint(ptr): the complete target-width address; never truncated
// (raw_pointers.md § 9(2), (4)).
def Sec_RawPtrToUIntOp : Sec_Op<"raw_ptr.to_uint", [Pure]> {
  let summary = "Address of a raw pointer as a target-sized uint";
  let arguments = (ins AnyType:$pointer);
  let results = (outs AnyType:$address);
  let hasVerifier = 1;
}

// Address-identity equality of two compatible raw pointers (§ 16): "eq" or
// "ne" only; ordering is not portable Sec 0.1 semantics.
def Sec_RawPtrCmpOp : Sec_Op<"raw_ptr.cmp", [Pure]> {
  let summary = "Raw-pointer address equality";
  let arguments = (ins AnyType:$lhs, AnyType:$rhs, StrAttr:$predicate);
  let results = (outs I1:$result);
  let hasVerifier = 1;
}

// Typed raw-pointer access and arithmetic (§§ 9, 11-12, 14). Read and Write
// move one scalar pointee with its ABI size and alignment; the caller's
// unsafe obligations (non-null, aligned, live, initialized) are not facts.
// Offset scales by the pointee's target size, AddBytes moves a byte pointer,
// Difference is the exact element distance and from_uint the unchecked
// address. Arithmetic does not assume the address stays in bounds.
def Sec_RawPtrReadOp : Sec_Op<"raw_ptr.read", [MemoryEffects<[MemRead]>]> {
  let summary = "Typed read through a raw pointer";
  let arguments = (ins AnyType:$pointer);
  let results = (outs AnyType:$value);
  let hasVerifier = 1;
}
def Sec_RawPtrWriteOp : Sec_Op<"raw_ptr.write", [MemoryEffects<[MemWrite]>]> {
  let summary = "Typed write through a raw pointer";
  let arguments = (ins AnyType:$pointer, AnyType:$value);
  let hasVerifier = 1;
}
// Volatile access (volatile.md §§ 9, 14-15, 20-25): exactly one machine access
// of access_bytes per execution, in program order with the other volatile
// accesses. Both operations read and write memory, so no pass removes, merges,
// hoists or reorders them.
def Sec_VolatileReadOp : Sec_Op<"volatile.read", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Observable single read through a raw pointer";
  let arguments = (ins AnyType:$pointer, I32Attr:$access_bytes);
  let results = (outs AnyType:$value);
  let hasVerifier = 1;
}
def Sec_VolatileWriteOp : Sec_Op<"volatile.write", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Observable single write through a raw pointer";
  let arguments = (ins AnyType:$pointer, AnyType:$value, I32Attr:$access_bytes);
  let hasVerifier = 1;
}
def Sec_RawPtrOffsetOp : Sec_Op<"raw_ptr.offset", [Pure]> {
  let summary = "Raw pointer moved by a number of pointee elements";
  let arguments = (ins AnyType:$pointer, AnyType:$count);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_RawPtrAddBytesOp : Sec_Op<"raw_ptr.add_bytes", [Pure]> {
  let summary = "Byte raw pointer moved by a number of bytes";
  let arguments = (ins AnyType:$pointer, AnyType:$count);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_RawPtrDifferenceOp : Sec_Op<"raw_ptr.difference", [Pure]> {
  let summary = "Element distance between two raw pointers of one type";
  let arguments = (ins AnyType:$lhs, AnyType:$rhs);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}
def Sec_RawPtrFromUIntOp : Sec_Op<"raw_ptr.from_uint", [Pure]> {
  let summary = "Unchecked raw pointer from a target-sized uint address";
  let arguments = (ins AnyType:$address);
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}

// `.Ptr` through a safe reference (raw_pointers.md § 17(7)): the address of
// the dereferenced Place, or of its first element for a fixed array. The
// pointer keeps no borrow authority.
def Sec_RawPtrFromPlaceOp : Sec_Op<"raw_ptr.from_place"> {
  let summary = "Raw address of a Place reached through a safe reference";
  let arguments = (ins AnyType:$place);
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}

// `.Ptr` of a field or fixed-array element Place (raw_pointers.md
// § 17(7)-(9)): the address of the declaration-ordinal field of a struct
// pointee, or of element `index` of a fixed-array pointee. Neither checks
// anything; the Semantic IR keeps the source index's bounds check.
def Sec_RawPtrFieldOp : Sec_Op<"raw_ptr.field", [Pure]> {
  let summary = "Raw address of a stored struct field";
  let arguments = (ins AnyType:$pointer, I32Attr:$field);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_RawPtrElementOp : Sec_Op<"raw_ptr.element", [Pure]> {
  let summary = "Raw address of a fixed-array element";
  let arguments = (ins AnyType:$pointer, AnyType:$index);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// The unsafe `null` sentinel at a !sec.raw_ptr<T> type (raw_pointers.md
// § 7(9a)); `is null` compares against it with sec.raw_ptr.cmp.
def Sec_RawPtrNullOp : Sec_Op<"raw_ptr.null", [Pure]> {
  let summary = "Null raw pointer";
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}

// The two spellings of a pointer to a type that contains such a pointer
// (dialect v25 § 9): !sec.raw_ptr<none> where it is stored or passed, and
// !sec.raw_ptr<T> where one operation needs the pointee. The address and its
// provenance are unchanged.
def Sec_RawPtrViewOp : Sec_Op<"raw_ptr.view", [Pure]> {
  let summary = "Raw pointer with or without its pointee type";
  let arguments = (ins AnyType:$pointer);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

// `.Ptr` of a scalar local (raw_pointers.md § 17(7)-(9)): the address of its
// storage slot. Before trivial-core lowering the operand is the
// !sec.storage<T>; afterwards it is that storage's rank-0 memref.
def Sec_StorageAddressOp : Sec_Op<"storage.address", [Pure]> {
  let summary = "Raw address of a scalar local storage slot";
  let arguments = (ins AnyType:$storage);
  let results = (outs AnyType:$pointer);
  let hasVerifier = 1;
}

// One structured inline-assembly operation (inline_assembly.md §§ 15, 18,
// 30, 37-42): target assembly text in the target's canonical dialect, the
// fixed physical register of each input and output in order, and exactly
// the declared clobbers ("memory" included). Nothing is implied: no default
// clobber, no width conversion. It has unknown side effects, so it is never
// removed because its outputs are unused.
// The operands are the inputs, then the address and the size of each memory
// range. An input is a register or an operand class (reg, mem, addr), and
// {alias} in the text names an input, an output, an immediate or a symbol.
// An asm with noreturn is the last operation that its block can reach.
def Sec_AsmOp : Sec_Op<"asm"> {
  let summary = "Structured inline assembly";
  let arguments = (ins Variadic<AnyType>:$operands, StrAttr:$text,
                       StrArrayAttr:$inputs, StrArrayAttr:$outputs,
                       StrArrayAttr:$clobbers,
                       OptionalAttr<StrArrayAttr>:$input_aliases,
                       OptionalAttr<StrArrayAttr>:$output_aliases,
                       OptionalAttr<DictionaryAttr>:$immediates,
                       OptionalAttr<DictionaryAttr>:$symbols,
                       OptionalAttr<StrArrayAttr>:$memory,
                       OptionalAttr<StrArrayAttr>:$trusted_claims,
                       OptionalAttr<I64Attr>:$stack, UnitAttr:$noreturn);
  let results = (outs Variadic<AnyType>:$results);
  let hasVerifier = 1;
}

#endif // SEC_DIALECT_SEC_RAW_POINTER_OPS_TD
