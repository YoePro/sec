#include "sec/Dialect/Sec/SecTypes.h"

#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "llvm/ADT/APInt.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/ADT/TypeSwitch.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/DialectImplementation.h"
#include "mlir/IR/Diagnostics.h"

using namespace mlir;
using namespace sec;

#define GET_TYPEDEF_CLASSES
#include "sec/Dialect/Sec/SecTypes.cpp.inc"

// Validate nominal spelling without choosing register-table serialization.
// Module-level identity resolution remains a separate admission obligation.
// Rules: rules/corrections/applied/md077-register-semantic-ir-final-decision-20261022.md
// section 19(1)-(2), (9).
LogicalResult RegisterType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.register identity must not be empty";
  return success();
}

// Preserve the distinct software-instance identity, without endpoint layout.
// Rules: rules/corrections/applied/md077-register-semantic-ir-final-decision-20261022.md
// section 19(1)-(2).
LogicalResult HardwareInstanceType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.hw_instance identity must not be empty";
  return success();
}

static LogicalResult verifyIdentityType(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity,
    Type base, StringRef typeName) {
  if (!identity || identity.getValue().empty())
    return emitError() << typeName << " identity must not be empty";
  if (!base)
    return emitError() << typeName << " base type must be present";
  if (isa<NoneType>(base))
    return emitError() << typeName << " base type must not be none";
  return success();
}

LogicalResult NamedType::verify(function_ref<InFlightDiagnostic()> emitError,
                                StringAttr identity, Type base) {
  return verifyIdentityType(emitError, identity, base, "sec.named");
}

LogicalResult
DistinctType::verify(function_ref<InFlightDiagnostic()> emitError,
                     StringAttr identity, Type base) {
  return verifyIdentityType(emitError, identity, base, "sec.distinct");
}

LogicalResult
StorageType::verify(function_ref<InFlightDiagnostic()> emitError,
                    Type elementType) {
  if (!elementType || isa<NoneType>(elementType))
    return emitError() << "sec.storage element type must be non-void";
  if (isa<StorageType>(elementType))
    return emitError() << "sec.storage cannot contain another sec.storage";
  return success();
}

// Places and references are typed views of an ordinary referent: the
// referent is never void, storage or a Place, a reference never views
// another reference, and Place authority is exactly "ro" or "rw"
// (sec_mlir_dialect_v11.md sections 2-5). A Place may address a reference
// holder's own location, such as a holder kept in mutable storage, which its
// uses read out with `sec.place.read` action "holder" (P17).
static LogicalResult verifyReferentType(function_ref<InFlightDiagnostic()> emitError,
                                        StringRef kind, Type elementType,
                                        bool holderPlace = false) {
  if (!elementType || isa<NoneType>(elementType))
    return emitError() << kind << " referent type must be non-void";
  if (isa<StorageType, PlaceType>(elementType) ||
      (!holderPlace && isa<RefType, RefMutType>(elementType)))
    return emitError() << kind
                       << " referent must be an ordinary value type, not storage, a Place or a reference";
  return success();
}

LogicalResult PlaceType::verify(function_ref<InFlightDiagnostic()> emitError,
                                Type elementType, StringAttr authority) {
  if (!authority || (authority.getValue() != "ro" && authority.getValue() != "rw"))
    return emitError() << "sec.place authority must be \"ro\" or \"rw\"";
  return verifyReferentType(emitError, "sec.place", elementType, /*holderPlace=*/true);
}

LogicalResult RefType::verify(function_ref<InFlightDiagnostic()> emitError,
                              Type elementType) {
  return verifyReferentType(emitError, "sec.ref", elementType);
}

LogicalResult RefMutType::verify(function_ref<InFlightDiagnostic()> emitError,
                                 Type elementType) {
  return verifyReferentType(emitError, "sec.ref_mut", elementType);
}

// verifySliceElementType validates a non-void semantic value element without
// choosing layout or copy/move support. Shared/mutable reference and nested
// slice values retain their own identities; compiler-only Places/storage and
// function signatures are not slice elements, including through nominal bases.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md sections 31-32,88-90;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md sections 2-4.
static LogicalResult verifySliceElementType(
    function_ref<InFlightDiagnostic()> emitError, StringRef kind,
    Type elementType) {
  Type value = elementType;
  while (value) {
    if (auto named = dyn_cast<NamedType>(value)) {
      value = named.getBase();
      continue;
    }
    if (auto distinct = dyn_cast<DistinctType>(value)) {
      value = distinct.getBase();
      continue;
    }
    break;
  }
  if (!value || isa<NoneType, NeverType, FunctionType, StorageType, PlaceType>(value))
    return emitError() << kind << " element must be a non-void semantic value, not a Place, storage, never or function signature";
  return success();
}

// SliceType::verify preserves shared slice identity by element type alone.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 2.
LogicalResult SliceType::verify(function_ref<InFlightDiagnostic()> emitError,
                                Type elementType) {
  return verifySliceElementType(emitError, "sec.slice", elementType);
}

// SliceMutType::verify retains exclusive move-only slice authority as a
// distinct type, without embedding bounds, storage or physical representation.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md section 3.
LogicalResult SliceMutType::verify(function_ref<InFlightDiagnostic()> emitError,
                                   Type elementType) {
  return verifySliceElementType(emitError, "sec.slice_mut", elementType);
}

// DynamicArrayType::verify keeps the owning array's identity by element type
// alone; capacity, backing and descriptor layout are never type parameters.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md section 82.
LogicalResult DynamicArrayType::verify(function_ref<InFlightDiagnostic()> emitError,
                                       Type elementType) {
  return verifySliceElementType(emitError, "sec.dynamic_array", elementType);
}

LogicalResult CoreErrorType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.core_error identity must not be empty";
  return success();
}

LogicalResult ResultType::verify(
    function_ref<InFlightDiagnostic()> emitError, Type successType,
    Type errorType) {
  // Dialect v5 § 6: Result[void, E] uses the void-success convention, the
  // builtin `none` as its success type; the error type is never void.
  if (!successType || !errorType || isa<NoneType>(errorType))
    return emitError() << "sec.result requires a success type (none for void) and a non-void error type";
  return success();
}

namespace {
bool isEnumUnderlying(Type type) {
  if (isa<IntType, UIntType>(type))
    return true;
  auto integer = dyn_cast<IntegerType>(type);
  return integer && integer.getWidth() >= 1 && integer.getWidth() <= 256 &&
         !integer.isSignless();
}

bool enumValueFits(StringRef spelling, Type underlying, uint32_t bitWidth) {
  bool negative = spelling.consume_front("-");
  spelling.consume_front("+");
  unsigned required = std::max(1u, APInt::getBitsNeeded(spelling, 10));
  APInt magnitude(required, spelling, 10);
  if (bitWidth != 0)
    return !negative && magnitude.getActiveBits() <= bitWidth;
  auto integer = dyn_cast<IntegerType>(underlying);
  if (!integer || isa<IntType, UIntType>(underlying))
    return true;
  if (integer.isUnsigned())
    return !negative && magnitude.getActiveBits() <= integer.getWidth();
  if (!negative)
    return magnitude.getActiveBits() < integer.getWidth();
  return magnitude.getActiveBits() < integer.getWidth() ||
         (magnitude.getActiveBits() == integer.getWidth() &&
          magnitude.isPowerOf2());
}
} // namespace

LogicalResult EnumType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity,
    Type underlying, StringAttr representation, uint32_t bitWidth,
    ArrayAttr cases) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.enum identity must not be empty";
  if (!representation)
    return emitError() << "sec.enum representation must be present";
  // A string-backed enum is closed over its declared texts (enums.md § 19).
  bool text = representation.getValue() == "string";
  if (text && (!isa<StringType>(underlying) || bitWidth != 0))
    return emitError() << "string sec.enum requires underlying !sec.string and bitWidth = 0";
  if (!text && !isEnumUnderlying(underlying))
    return emitError() << "sec.enum underlying type must be a semantic integer";
  // An open C enum holds every value of its integer (dialect v25 § 10).
  if (representation.getValue() == "integer" || representation.getValue() == "open-integer") {
    if (bitWidth != 0)
      return emitError() << "integer sec.enum requires bit_width = 0";
  } else if (representation.getValue() == "bit-backed") {
    if (bitWidth == 0 || bitWidth > 256)
      return emitError() << "bit-backed sec.enum width must be 1 through 256";
    auto integer = dyn_cast<IntegerType>(underlying);
    if (!integer || !integer.isUnsigned() || integer.getWidth() != bitWidth)
      return emitError()
             << "bit-backed sec.enum underlying type must be unsigned and "
                "match bitWidth";
  } else if (!text) {
    return emitError() << "sec.enum representation must be integer, open-integer, bit-backed or string";
  }
  llvm::StringSet<> names;
  for (auto [ordinal, attribute] : llvm::enumerate(cases)) {
    auto enumCase = dyn_cast<EnumCaseAttr>(attribute);
    if (!enumCase)
      return emitError() << "enum cases must be #sec.enum_case attributes";
    if (enumCase.getOrdinal() != ordinal)
      return emitError() << "sec.enum case ordinals must be contiguous from zero";
    if (!names.insert(enumCase.getName().getValue()).second)
      return emitError() << "sec.enum case names must be unique";
    if (text)
      continue;
    StringRef digits = enumCase.getValue().getValue();
    if (!digits.consume_front("-"))
      digits.consume_front("+");
    if (digits.empty() || !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }))
      return emitError() << "enum case value must be a base-10 integer string";
    if (!enumValueFits(enumCase.getValue().getValue(), underlying, bitWidth))
      return emitError() << "sec.enum case value is not representable";
  }
  return success();
}

LogicalResult UnionType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity,
    ArrayAttr typeArguments, ArrayAttr variants) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.union identity must not be empty";
  if (variants.empty())
    return emitError() << "sec.union requires at least one variant";
  for (Attribute argument : typeArguments)
    if (!isa<TypeAttr>(argument))
      return emitError() << "sec.union type arguments must be type attributes";
  llvm::StringSet<> names;
  for (auto [index, attribute] : llvm::enumerate(variants)) {
    auto variant = dyn_cast<UnionVariantAttr>(attribute);
    if (!variant)
      return emitError() << "union variants must be #sec.union_variant attributes";
    if (variant.getIndex() != index)
      return emitError() << "sec.union variant indices must be contiguous from zero";
    if (!names.insert(variant.getName().getValue()).second)
      return emitError() << "sec.union variant names must be unique";
  }
  return success();
}

LogicalResult StructType::verify(
    function_ref<InFlightDiagnostic()> emitError, StringAttr identity,
    ArrayAttr typeArguments, ArrayAttr fields) {
  if (!identity || identity.getValue().empty())
    return emitError() << "sec.struct identity must not be empty";
  for (Attribute argument : typeArguments) {
    auto typeAttribute = dyn_cast<TypeAttr>(argument);
    if (!typeAttribute || isa<NoneType>(typeAttribute.getValue()))
      return emitError() << "sec.struct type arguments must be concrete type attributes";
  }
  llvm::StringSet<> names;
  for (auto [ordinal, attribute] : llvm::enumerate(fields)) {
    auto field = dyn_cast<StructFieldAttr>(attribute);
    if (!field)
      return emitError() << "struct fields must be #sec.struct_field attributes";
    if (field.getOrdinal() != ordinal)
      return emitError() << "sec.struct field ordinals must be contiguous from zero";
    if (!names.insert(field.getName().getValue()).second)
      return emitError() << "sec.struct field names must be unique";
  }
  return success();
}

// ArrayType::verify preserves the canonical arbitrary-precision fixed length
// and high-level element boundary from
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 59-61 and
// rules/mlir/dialect-versions/sec_mlir_dialect_v10.md sections 2-6.
LogicalResult ArrayType::verify(
    function_ref<InFlightDiagnostic()> emitError, Type elementType,
    StringAttr length) {
  if (!elementType || isa<NoneType, FunctionType, StorageType>(elementType))
    return emitError()
           << "sec.array element type must be a sized semantic value type";
  if (!length)
    return emitError() << "sec.array length must be present";

  StringRef spelling = length.getValue();
  if (spelling.empty())
    return emitError() << "sec.array length must be canonical unsigned decimal";
  if (spelling.size() > 1 && spelling.front() == '0')
    return emitError()
           << "sec.array length must not contain unnecessary leading zeroes";
  if (!llvm::all_of(spelling, [](char value) {
        return value >= '0' && value <= '9';
      }))
    return emitError() << "sec.array length must be canonical unsigned decimal";
  return success();
}

void SecDialect::registerTypes() {
  addTypes<
#define GET_TYPEDEF_LIST
#include "sec/Dialect/Sec/SecTypes.cpp.inc"
      >();
}
