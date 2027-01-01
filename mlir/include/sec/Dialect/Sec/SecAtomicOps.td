// Schema 20: atomic objects and fences (atomics.md §§ 12-26, 40, 47;
// semantic_ir.md §§ 123-123A). An object operand is a Place or a reference of
// !sec.atomic<T>, which names the storage. Every operation reads and writes
// memory as far as other passes know, so none of them removes, merges, hoists
// or reorders it. Orders are the source orders.
#ifndef SEC_DIALECT_SEC_ATOMIC_OPS_TD
#define SEC_DIALECT_SEC_ATOMIC_OPS_TD

// Atomic(value): one unpublished atomic object with its initial value.
def Sec_AtomicNewOp : Sec_Op<"atomic.new", [Pure]> {
  let summary = "Atomic object initialized from one value";
  let arguments = (ins AnyType:$value);
  let results = (outs AnyType:$object);
  let hasVerifier = 1;
}

def Sec_AtomicLoadOp : Sec_Op<"atomic.load", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Atomic read";
  let arguments = (ins AnyType:$object, StrAttr:$order);
  let results = (outs AnyType:$value);
  let hasVerifier = 1;
}

def Sec_AtomicStoreOp : Sec_Op<"atomic.store", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Atomic write";
  let arguments = (ins AnyType:$object, AnyType:$value, StrAttr:$order);
  let hasVerifier = 1;
}

// Returns the value the same modification replaced.
def Sec_AtomicRMWOp : Sec_Op<"atomic.rmw", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Atomic read-modify-write";
  let arguments = (ins AnyType:$object, AnyType:$value, StrAttr:$access, StrAttr:$order);
  let results = (outs AnyType:$previous);
  let hasVerifier = 1;
}

// Strong compare-exchange. The result is CompareExchangeResult[T]: variant 0
// Exchanged, variant 1 NotExchanged with the value this operation observed.
def Sec_AtomicCompareExchangeOp : Sec_Op<"atomic.compare_exchange", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Strong atomic compare-exchange";
  let arguments = (ins AnyType:$object, AnyType:$expected, AnyType:$desired,
                       StrAttr:$success_order, StrAttr:$failure_order);
  let results = (outs AnyType:$result);
  let hasVerifier = 1;
}

def Sec_AtomicFenceOp : Sec_Op<"atomic.fence", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Explicit memory-ordering fence";
  let arguments = (ins StrAttr:$order);
  let hasVerifier = 1;
}

// Internal to --sec-lower-atomics, which creates it, and
// --sec-lower-strings, which turns it into the LLVM operation: one access of
// the element at a lowered address. A compare-exchange yields the observed
// value and whether it exchanged.
def Sec_LoweredAtomicOp : Sec_Op<"lowered.atomic", [MemoryEffects<[MemRead, MemWrite]>]> {
  let summary = "Atomic access of a lowered address";
  let arguments = (ins AnyType:$address, Variadic<AnyType>:$values, StrAttr:$access,
                       StrAttr:$order, OptionalAttr<StrAttr>:$failure_order);
  let results = (outs Variadic<AnyType>:$results);
}

#endif // SEC_DIALECT_SEC_ATOMIC_OPS_TD
