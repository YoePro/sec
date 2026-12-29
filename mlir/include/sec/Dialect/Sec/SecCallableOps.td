#ifndef SEC_DIALECT_SEC_CALLABLEOPS_TD
#define SEC_DIALECT_SEC_CALLABLEOPS_TD

// Schema-25 function values (sec_mlir_dialect_v25.md;
// rules/declarations/lambda-functions.md §§ 7-28, 38). A call through a value
// is a sec.call.direct of the declaration of its callable type, with the value
// as the first operand after the allocation context, so its arguments, borrows
// and ABI follow the ordinary rules.

// § 4: the value of a function that needs no environment.
def Sec_CallableFunctionOp : Sec_Op<"callable.function", [Pure]> {
  let summary = "Make a function value from a function without an environment";
  let arguments = (ins FlatSymbolRefAttr:$target);
  let results = (outs AnyType:$callable);
  let hasVerifier = 1;
}

// § 6: the value of a lambda with captures. The modes are those of the source,
// and the offsets the places of the captures in the environment. With `frame`,
// {size, align}, the environment lies in the frame of this function and the
// value holds its address.
def Sec_CallableClosureOp : Sec_Op<"callable.closure", []> {
  let summary = "Make a function value that holds captured values";
  let arguments = (ins Variadic<AnyType>:$captures, FlatSymbolRefAttr:$target, ArrayAttr:$modes, DenseI64ArrayAttr:$offsets, OptionalAttr<DenseI64ArrayAttr>:$frame);
  let results = (outs AnyType:$callable);
  let hasVerifier = 1;
}

// § 6: one capture, read in the function a closure names. With `in_place` the
// result is a mutable reference to the capture where the frame holds it.
def Sec_CallableCaptureOp : Sec_Op<"callable.capture", []> {
  let summary = "Read a captured value of the closure being called";
  let arguments = (ins AnyType:$environment, I32Attr:$index, I64Attr:$offset, OptionalAttr<DenseI64ArrayAttr>:$frame, UnitAttr:$in_place);
  let results = (outs AnyType:$value);
  let hasVerifier = 1;
  let extraClassDeclaration = [{ ::mlir::Type held(); }];
}

// § 5: the same value under a type that asks more of its caller.
def Sec_CallableStrengthenOp : Sec_Op<"callable.strengthen", [Pure]> {
  let summary = "Give a function value a type with a stricter capability";
  let arguments = (ins AnyType:$source);
  let results = (outs AnyType:$callable);
  let hasVerifier = 1;
}

// Lowering v26 § 3: the address of a function whose signature is not yet
// physical.
def Sec_LoweredCodeAddressOp : Sec_Op<"lowered.code_address", [Pure]> {
  let summary = "Address of the function a value names";
  let arguments = (ins FlatSymbolRefAttr:$target);
  let results = (outs AnyType:$address);
}

#endif
