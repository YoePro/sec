#ifndef SEC_DIALECT_SEC_TYPES_TD
#define SEC_DIALECT_SEC_TYPES_TD

include "mlir/IR/AttrTypeBase.td"
include "sec/Dialect/Sec/SecDialect.td"
include "sec/Dialect/Sec/SecAttributes.td"

class Sec_Type<string name, string typeMnemonic>
    : TypeDef<Sec_Dialect, name> {
  let mnemonic = typeMnemonic;
}

class Sec_SingletonType<string name, string typeMnemonic>
    : Sec_Type<name, typeMnemonic> {
  let assemblyFormat = "";
}

def Sec_IntType : Sec_SingletonType<"Int", "int"> {
  let summary = "Sec target-sized signed integer";
}

def Sec_UIntType : Sec_SingletonType<"UInt", "uint"> {
  let summary = "Sec target-sized unsigned integer";
}

def Sec_FloatType : Sec_SingletonType<"Float", "float"> {
  let summary = "Sec default semantic floating-point type";
}

def Sec_CharType : Sec_SingletonType<"Char", "char"> {
  let summary = "Sec character type";
}

def Sec_RuneType : Sec_SingletonType<"Rune", "rune"> {
  let summary = "Sec Unicode scalar type";
}

def Sec_StringType : Sec_SingletonType<"String", "string"> {
  let summary = "Sec high-level string type";
}

// MD-062 § 7: the opaque compiler-known UnitDimension value. It is copyable
// and immutable, carries no owned resource and has no public data layout or
// foreign ABI; its values are canonical normalized axis mappings.
def Sec_UnitDimensionType : Sec_SingletonType<"UnitDimension", "unit_dimension"> {
  let summary = "Sec opaque normalized unit dimension";
}

// MD-126: shared, non-owning bounded view over valid UTF-8 string backing in
// rune coordinates. It has no element type and is never a rune slice; its
// holders reuse the shared bounded-view slice operations (len/copy/reborrow).
// Rules: rules/types/types.md StringView; rules/compiler/semantic_ir.md 17(9)-(10).
def Sec_StringViewType : Sec_SingletonType<"StringView", "string_view"> {
  let summary = "Sec borrowed UTF-8 string view (MD-126)";
}

// SEC-MLIR-P19 sections 105-106: the one high-level source Arena type. It is
// MoveOnly; backing and growth policy are operation facts, not parameters.
def Sec_ArenaType : Sec_SingletonType<"Arena", "arena"> {
  let summary = "Sec Arena owner (schema 15)";
}

// SEC-MLIR-P19 section 107: the compiler-internal allocation capability. It
// never appears in source data structures or source-visible signatures.
def Sec_AllocContextType : Sec_SingletonType<"AllocContext", "alloc_context"> {
  let summary = "Sec compiler-internal allocation context (schema 15)";
}

def Sec_ArithmeticFailureReasonType
    : Sec_SingletonType<"ArithmeticFailureReason", "arithmetic_failure_reason"> {
  let summary = "Typed reason produced by checked Sec integer arithmetic";
}

def Sec_CoreErrorType : Sec_Type<"CoreError", "core_error"> {
  let summary = "Compiler-known core error identity without physical layout";
  let parameters = (ins "::mlir::StringAttr":$identity);
  let assemblyFormat = "`<` $identity `>`";
  let genVerifyDecl = 1;
}

// MD-077 section 19(1)-(2): nominal identities only, never physical layout.
def Sec_RegisterType : Sec_Type<"Register", "register"> {
  let summary = "Detached nominal Sec register value";
  let parameters = (ins "::mlir::StringAttr":$identity);
  let assemblyFormat = "`<` $identity `>`";
  let genVerifyDecl = 1;
}

def Sec_HardwareInstanceType : Sec_Type<"HardwareInstance", "hw_instance"> {
  let summary = "Sec software hardware-instance authority descriptor";
  let parameters = (ins "::mlir::StringAttr":$identity);
  let assemblyFormat = "`<` $identity `>`";
  let genVerifyDecl = 1;
}

def Sec_ResultType : Sec_Type<"Result", "result"> {
  let summary = "Semantic Sec Result success and error identity";
  let parameters = (ins "::mlir::Type":$successType,
                         "::mlir::Type":$errorType);
  let assemblyFormat = "`<` $successType `,` $errorType `>`";
  let genVerifyDecl = 1;
}

def Sec_EnumType : Sec_Type<"Enum", "enum"> {
  let summary = "Nominal Sec enum with semantic underlying representation";
  let parameters = (ins
    "::mlir::StringAttr":$identity,
    "::mlir::Type":$underlying,
    "::mlir::StringAttr":$representation,
    "uint32_t":$bitWidth,
    "::mlir::ArrayAttr":$cases
  );
  let assemblyFormat = "`<` struct(params) `>`";
  let genVerifyDecl = 1;
}

def Sec_UnionType : Sec_Type<"Union", "union"> {
  let summary = "Nominal Sec tagged union without selected physical layout";
  let parameters = (ins
    "::mlir::StringAttr":$identity,
    "::mlir::ArrayAttr":$typeArguments,
    "::mlir::ArrayAttr":$variants
  );
  let assemblyFormat = "`<` struct(params) `>`";
  let genVerifyDecl = 1;
}

def Sec_StructType : Sec_Type<"Struct", "struct"> {
  let summary = "Nominal Sec struct semantic value without physical layout";
  let parameters = (ins
    "::mlir::StringAttr":$identity,
    "::mlir::ArrayAttr":$typeArguments,
    "::mlir::ArrayAttr":$fields
  );
  let assemblyFormat = "`<` struct(params) `>`";
  let genVerifyDecl = 1;
}

def Sec_ArrayType : Sec_Type<"Array", "array"> {
  let summary = "Fixed Sec array semantic value without physical layout";
  let parameters = (ins
    "::mlir::Type":$elementType,
    "::mlir::StringAttr":$length
  );
  let assemblyFormat = "`<` $elementType `,` $length `>`";
  let genVerifyDecl = 1;
}

def Sec_DecimalType : Sec_SingletonType<"Decimal", "decimal"> {
  let summary = "Sec exact decimal type";
}

def Sec_Decimal128Type : Sec_SingletonType<"Decimal128", "decimal128"> {
  let summary = "Sec exact decimal type with a 128-bit coefficient family";
}

def Sec_NeverType : Sec_SingletonType<"Never", "never"> {
  let summary = "Sec never type";
}

def Sec_StorageType : Sec_Type<"Storage", "storage"> {
  let summary = "Sec semantic storage identity";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

def Sec_NamedType : Sec_Type<"Named", "named"> {
  let summary = "Sec named type identity over a selected base representation";
  let parameters = (ins
    "::mlir::StringAttr":$identity,
    "::mlir::Type":$base
  );
  let assemblyFormat = "`<` $identity `,` $base `>`";
  let genVerifyDecl = 1;
}

def Sec_DistinctType : Sec_Type<"Distinct", "distinct"> {
  let summary = "Sec distinct type identity over a selected base representation";
  let parameters = (ins
    "::mlir::StringAttr":$identity,
    "::mlir::Type":$base
  );
  let assemblyFormat = "`<` $identity `,` $base `>`";
  let genVerifyDecl = 1;
}

// Schema 11 (SEC-MLIR-P15): compiler-internal Places and high-level direct
// safe references. Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v11.md
// sections 2-5; rules/mlir/packages/sec-mlir-dialect_package15.md.
def Sec_PlaceType : Sec_Type<"Place", "place"> {
  let summary = "Sec compiler-internal Place with read-only or read/write authority";
  let parameters = (ins
    "::mlir::Type":$elementType,
    "::mlir::StringAttr":$authority
  );
  let assemblyFormat = "`<` $elementType `,` $authority `>`";
  let genVerifyDecl = 1;
}

def Sec_RefType : Sec_Type<"Ref", "ref"> {
  let summary = "Sec high-level safe shared reference";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

def Sec_RefMutType : Sec_Type<"RefMut", "ref_mut"> {
  let summary = "Sec high-level safe exclusive mutable reference";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

// Schema 20: an unchecked raw address with its pointee interpretation only
// (raw_pointers.md §§ 2, 32-33). It lowers to an opaque pointer.
def Sec_RawPtrType : Sec_Type<"RawPtr", "raw_ptr"> {
  let summary = "Sec unsafe raw pointer (schema 20)";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
}

// Schema 20: one atomic object that holds a T (atomics.md §§ 4, 7). Only the
// sec.atomic operations access the value it holds.
def Sec_AtomicType : Sec_Type<"Atomic", "atomic"> {
  let summary = "Sec atomic object (schema 20)";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

// Schema 21: the pointee of a C function pointer, named by its canonical
// source signature (ffi.md § 24; abi.md § 22). No value has this type.
def Sec_CSignatureType : Sec_Type<"CSignature", "c_signature"> {
  let summary = "C signature behind a C function pointer (schema 21)";
  let parameters = (ins "::mlir::StringAttr":$signature);
  let assemblyFormat = "`<` $signature `>`";
}

// Schema 24: the referent of a borrowed interface view, named by the canonical
// identity of the complete interface instance (interfaces.md § 7.2). No value
// has this type; only !sec.ref and !sec.ref_mut of it exist.
def Sec_InterfaceType : Sec_Type<"Interface", "interface"> {
  let summary = "Interface behind a borrowed view (schema 24)";
  let parameters = (ins "::mlir::StringAttr":$identity);
  let assemblyFormat = "`<` $identity `>`";
}

// Schema 25: a function value of one callable type, named by its canonical
// source type (lambda-functions.md §§ 7, 11, 38). Its representation is chosen
// by lowering.
def Sec_CallableType : Sec_Type<"Callable", "callable"> {
  let summary = "Sec function value (schema 25)";
  let parameters = (ins "::mlir::StringAttr":$identity);
  let assemblyFormat = "`<` $identity `>`";
}

// Schema 12 (SEC-MLIR-P16): bounded non-owning reference values. Runtime
// length, origin and epoch are value facts, never type parameters.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md sections 88-90;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md sections 2-4.
def Sec_SliceType : Sec_Type<"Slice", "slice"> {
  let summary = "Sec high-level shared bounded slice";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

def Sec_SliceMutType : Sec_Type<"SliceMut", "slice_mut"> {
  let summary = "Sec high-level exclusive mutable bounded slice";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

// P18 section 82: the high-level owning dynamic array `T[]`: owned,
// move-only, runtime length, internal capacity, non-trivial destruction and
// possibly separate backing. No physical descriptor field is a parameter.
def Sec_DynamicArrayType : Sec_Type<"DynamicArray", "dynamic_array"> {
  let summary = "Sec high-level owning dynamic array";
  let parameters = (ins "::mlir::Type":$elementType);
  let assemblyFormat = "`<` $elementType `>`";
  let genVerifyDecl = 1;
}

#endif // SEC_DIALECT_SEC_TYPES_TD
