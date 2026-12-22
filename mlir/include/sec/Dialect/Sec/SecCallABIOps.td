#ifndef SEC_DIALECT_SEC_CALLABIOPS_TD
#define SEC_DIALECT_SEC_CALLABIOPS_TD

// SEC-MLIR-P25 schema-21 transport operations (sec_mlir_dialect_v21.md §§ 4-13;
// sec-mlir-dialect_package25.md §§ 39-41). --sec-lower-call-abi creates them
// around calls, entries and returns. Each names one record of
// sec.abi.call_plans and the source ordinal of the value it moves; the parts
// are transport only, never separate Sec values, owners or borrows. The
// ABI-lowered function and call themselves stay func.func and func.call with
// the sec.abi.call_plan reference, which already carry that contract.

class Sec_CallABIOp<string mnemonic, list<Trait> traits = []> : Sec_Op<mnemonic, traits> {
  let hasVerifier = 1;
}

// § 5: one prepared argument to its direct ABI parts.
def Sec_ABIPackArgOp : Sec_CallABIOp<"abi.pack_arg", [Pure]> {
  let summary = "Split one evaluated argument into its ABI parts";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, I32Attr:$ordinal, AnyType:$value);
  let results = (outs Variadic<AnyType>:$parts);
}

// § 6: the parts, or the address of indirect storage, back to one parameter.
def Sec_ABIUnpackArgOp : Sec_CallABIOp<"abi.unpack_arg"> {
  let summary = "Rebuild one semantic parameter from its ABI transport";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, I32Attr:$ordinal, Variadic<AnyType>:$parts);
  let results = (outs AnyType:$value);
}

// § 7: compiler-owned storage of one argument, valid for one call.
def Sec_ABIPrepareIndirectOp : Sec_CallABIOp<"abi.prepare_indirect"> {
  let summary = "Place one evaluated argument in its call-scoped ABI storage";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, I32Attr:$ordinal, AnyType:$value);
  let results = (outs AnyType:$storage);
}

// § 8: uninitialized storage the callee initializes exactly once.
def Sec_ABIPrepareReturnOp : Sec_CallABIOp<"abi.prepare_return"> {
  let summary = "Provide hidden return storage for one call";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, TypeAttr:$type);
  let results = (outs AnyType:$storage);
}

// § 9: one transferred result to its parts or to the hidden storage.
def Sec_ABIPackReturnOp : Sec_CallABIOp<"abi.pack_return"> {
  let summary = "Move one semantic result to its ABI transport";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, AnyType:$value, Optional<AnyType>:$storage);
  let results = (outs Variadic<AnyType>:$parts);
}

def Sec_ABIUnpackReturnOp : Sec_CallABIOp<"abi.unpack_return"> {
  let summary = "Rebuild one semantic result from its ABI transport";
  let arguments = (ins Sec_CallPlanRefAttr:$plan, Variadic<AnyType>:$parts);
  let results = (outs AnyType:$value);
}

// § 12: the contract of one private noncapturing C-facing callback thunk. It
// names both plans; it is not an export.
def Sec_ABICallbackBridgeOp : Sec_CallABIOp<"abi.callback_bridge"> {
  let summary = "Private callback thunk between a C contract and a native callable";
  let arguments = (ins SymbolNameAttr:$sym_name, FlatSymbolRefAttr:$callee,
                       Sec_CallPlanRefAttr:$foreign_plan, Sec_CallPlanRefAttr:$native_plan,
                       I32Attr:$adapter_revision, StrAttr:$attachment);
}

// § 12: the C function pointer to a private callback bridge function. It is
// never null and creates no thunk at run time (abi.md § 23).
def Sec_ABICallbackAddressOp : Sec_CallABIOp<"abi.callback_address", [Pure]> {
  let summary = "Address of a callback bridge as a C function pointer";
  let arguments = (ins FlatSymbolRefAttr:$bridge);
  let results = (outs AnyType:$pointer);
}

// § 13: one argument whose C default promotion Sema has already chosen.
def Sec_ABIVarargPromoteOp : Sec_CallABIOp<"abi.vararg_promote", [Pure]> {
  let summary = "Apply a resolved C default argument promotion";
  let arguments = (ins I32Attr:$ordinal, StrAttr:$promotion, AnyType:$value);
  let results = (outs AnyType:$result);
}

#endif
