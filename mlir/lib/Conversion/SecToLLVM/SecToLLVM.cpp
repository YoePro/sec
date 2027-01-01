// Basic Sec MLIR -> LLVM path: the last Sec-owned stages of the single
// compilation track Sec dialect -> standard MLIR -> LLVM dialect. Each stage
// lowers only constructs whose semantics are fully discharged; everything
// else is rejected by sec-finalize-for-llvm with the construct's name, so a
// later package widens the path by lowering more constructs before that gate
// and never by a fallback (MD-101).
//
// Rules:
//   - rules/compiler/initialization.md — §§ 20–23, 28 command entry and status
//   - rules/errors/panic.md — §§ 8.1, 12(2) root panic, minimal endpoint
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "Clocks.h"
#include "DecimalStatics.h"
#include "Destruction.h"
#include "DynamicArrays.h"
#include "References.h"
#include "Registers.h"
#include "OwnedArenas.h"

#include "mlir/Conversion/ArithToLLVM/ArithToLLVM.h"
#include "mlir/Conversion/ControlFlowToLLVM/ControlFlowToLLVM.h"
#include "mlir/Conversion/FuncToLLVM/ConvertFuncToLLVMPass.h"
#include "mlir/Conversion/MemRefToLLVM/MemRefToLLVM.h"
#include "mlir/Conversion/ReconcileUnrealizedCasts/ReconcileUnrealizedCasts.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Interfaces/FunctionInterfaces.h"
#include "mlir/Pass/PassManager.h"
#include "sec/Analysis/Passes.h"
#include "sec/Conversion/SecIntegerToArith/Passes.h"
#include "sec/Conversion/SecToCore/Passes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "sec/Dialect/Sec/TypeTraversal.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/ADT/StringSwitch.h"

namespace sec {
#define GEN_PASS_DEF_SECCHECKLOWERINGSUPPORT
#define GEN_PASS_DEF_SECLOWERFAILUREENDPOINTS
#define GEN_PASS_DEF_SECLOWERCOMMANDENTRY
#define GEN_PASS_DEF_SECLOWERSTATICSTORAGE
#define GEN_PASS_DEF_SECFINALIZEFORLLVM
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

bool isSecType(Type type) {
  bool found = false;
  type.walk([&](Type nested) {
    if (isa<sec::SecDialect>(nested.getDialect())) {
      found = true;
      return WalkResult::interrupt();
    }
    return WalkResult::advance();
  });
  return found;
}

// The i8 code of an arithmetic failure reason. Reporting the reason is a
// later panic-policy stage; the code keeps it available until then.
std::optional<int64_t> failureReasonCode(StringRef reason) {
  return llvm::StringSwitch<std::optional<int64_t>>(reason)
      .Case("none", 0)
      .Case("overflow", 1)
      .Case("division-by-zero", 2)
      .Case("invalid-shift", 3)
      .Case("scale-overflow", 4)
      .Case("precision-exhausted", 5)
      .Default(std::nullopt);
}

bool isFailureTerminator(Operation *operation) {
  return isa<sec::FailArithmeticOp, sec::FailBoundsOp, sec::FailPanicOp,
             sec::FailReferenceGenerationOp, sec::UnreachableOp>(operation);
}

// The complete currently represented P20 float operation set. Registration
// grants this native track only; schema/conversion/target-capability gates
// remain independent responsibilities.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§63–69,77–84;
// codex.md — "One compilation track" (MD-101).
bool isLoweredSecFloatOperation(Operation *operation) {
  return isa<sec::ConstFloatOp, sec::FloatNegOp, sec::FloatBinaryOp,
             sec::FloatCmpOp, sec::FloatAbsOp, sec::FloatMinimumOp,
             sec::FloatMaximumOp, sec::FloatClassifyOp, sec::FloatRoundOp,
             sec::FloatPropertyOp, sec::FloatClampCheckedOp,
             sec::FloatToBoolOp>(operation);
}

// A Result or union this track represents natively: every payload position
// is a resolved scalar, an ordinary integer enum, or again such a Result or
// union (layout.md §§ 15-16; sec-lower-tagged-values).
bool isScalarTaggedPayload(Type type);

// A fixed or owning char (chars) or rune array, the sequence forms sec-lower-strings
// formats natively (compiler_known_members.md §§ 59-61).
bool nativeSequence(Type type, bool chars) {
  if (auto owner = dyn_cast<sec::DynamicArrayType>(type))
    return chars ? isa<sec::CharType>(owner.getElementType()) : isa<sec::RuneType>(owner.getElementType());
  Type element;
  if (auto shared = dyn_cast<sec::SliceType>(type))
    element = shared.getElementType();
  else if (auto exclusive = dyn_cast<sec::SliceMutType>(type))
    element = exclusive.getElementType();
  if (element)
    return chars ? isa<sec::CharType>(element) || element.isUnsignedInteger(8)
                 : isa<sec::RuneType>(element) || element.isUnsignedInteger(32);
  auto array = dyn_cast<sec::ArrayType>(type);
  uint64_t length = 0;
  if (!array || array.getLength().getValue().getAsInteger(10, length))
    return false;
  element = array.getElementType();
  return chars ? isa<sec::CharType>(element) || element.isUnsignedInteger(8)
               : isa<sec::RuneType>(element) || element.isUnsignedInteger(32);
}

// The borrowed byte sequences strict UTF-8 decoding reads natively: a fixed or
// owning byte array or a byte slice (compiler_known_members.md § 72; MD-091).
bool nativeByteSequence(Type type) {
  if (auto owner = dyn_cast<sec::DynamicArrayType>(type))
    return owner.getElementType().isUnsignedInteger(8);
  return nativeSequence(type, true);
}

// The borrowed string sequences string.Concat joins natively: a fixed or
// owning string array or a string slice.
// Rules: rules/library/core-library.md — § 5.2A.
bool nativeStringSequence(Type type) {
  if (auto array = dyn_cast<sec::ArrayType>(type))
    return isa<sec::StringType>(array.getElementType());
  if (auto slice = dyn_cast<sec::SliceType>(type))
    return isa<sec::StringType>(slice.getElementType());
  if (auto slice = dyn_cast<sec::SliceMutType>(type))
    return isa<sec::StringType>(slice.getElementType());
  if (auto owner = dyn_cast<sec::DynamicArrayType>(type))
    return isa<sec::StringType>(owner.getElementType());
  return false;
}

bool isScalarTaggedType(Type type) {
  if (auto result = dyn_cast<sec::ResultType>(type))
    return (isa<NoneType>(result.getSuccessType()) || isScalarTaggedPayload(result.getSuccessType())) &&
           isScalarTaggedPayload(result.getErrorType());
  auto union_ = dyn_cast<sec::UnionType>(type);
  if (!union_)
    return false;
  for (Attribute attribute : union_.getVariants()) {
    auto variant = cast<sec::UnionVariantAttr>(attribute);
    if (Type payload = variant.getPayload(); payload && !isScalarTaggedPayload(payload))
      return false;
    for (Attribute field : variant.getFields())
      if (!isScalarTaggedPayload(cast<sec::UnionFieldAttr>(field).getType()))
        return false;
  }
  return true;
}

// A fixed array of represented elements with a canonical length; filling
// unrolls, so a fill is bounded separately (layout.md § 12).
bool isRepresentedArray(sec::ArrayType array) {
  uint64_t length = 0;
  return !array.getLength().getValue().getAsInteger(10, length) &&
         isScalarTaggedPayload(array.getElementType());
}

// Plain numeric data whose default is its zero representation: integers,
// floats, char, rune, integer enums, and fixed arrays and structs of them
// (default_values.md §§ 5.1-5.5; array.default, P14 § 25).
bool plainArrayDefaultElement(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto array = dyn_cast<sec::ArrayType>(type))
    return plainArrayDefaultElement(array.getElementType());
  if (auto structType = dyn_cast<sec::StructType>(type))
    return llvm::all_of(structType.getFields(), [](Attribute attribute) {
      return plainArrayDefaultElement(cast<sec::StructFieldAttr>(attribute).getType());
    });
  // The first text of a string-backed enum is not a zero representation.
  if (auto enumType = dyn_cast<sec::EnumType>(type))
    return !isa<sec::StringType>(enumType.getUnderlying());
  return isa<IntegerType, FloatType, sec::RegisterType, sec::IntType, sec::UIntType, sec::FloatType,
             sec::CharType, sec::RuneType>(type);
}

bool plainArrayDefault(sec::ArrayType array) {
  return plainArrayDefaultElement(array.getElementType());
}

// A struct value whose stored fields are all represented values (layout.md
// § 13; sec-lower-tagged-values).
bool isRepresentedStruct(Type type) {
  auto structType = dyn_cast<sec::StructType>(type);
  if (!structType)
    return false;
  for (Attribute attribute : structType.getFields())
    if (!isScalarTaggedPayload(cast<sec::StructFieldAttr>(attribute).getType()))
      return false;
  return true;
}

bool isScalarTaggedPayload(Type type) {
  // A named scalar is carried by its base (layout.md § 18).
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (isa<sec::StructType>(type))
    return isRepresentedStruct(type);
  if (auto array = dyn_cast<sec::ArrayType>(type))
    return isRepresentedArray(array);
  if (auto enumType = dyn_cast<sec::EnumType>(type))
    return isa<IntegerType, sec::IntType, sec::UIntType, sec::StringType>(enumType.getUnderlying());
  // A detached register is its exact bytes (layout.md § 17(6)-(8)).
  if (isa<sec::RegisterType>(type))
    return true;
  // A string payload is its descriptor (layout.md § 20(6)); string
  // producers stay gated on a profile that records one.
  // An owned Arena payload is its MD-168 value (layout.md § 21(8)); the
  // dynamic-epoch reference of a native Arena.New[T] is {address, domain,
  // epoch} (§ 22(6)).
  if (sec::isEpochReferenceType(type))
    return true;
  // A function value is {code, environment} (layout.md § 23A), in that form
  // once sec-lower-references has run.
  if (isa<sec::CallableType, LLVM::LLVMStructType>(type))
    return true;
  // A proven reference or slice is its address value (layout.md §§ 21-22).
  if (Type borrowed = type; sec::isBorrowedViewType(borrowed))
    return true;
  // An owning dynamic array is its descriptor (layout.md § 21(7)).
  if (auto array = dyn_cast<sec::DynamicArrayType>(type))
    return isScalarTaggedPayload(array.getElementType());
  return isa<sec::IntType, sec::UIntType, sec::FloatType, sec::CharType,
             sec::DecimalType, sec::Decimal128Type, sec::StringType,
             sec::UnitDimensionType, sec::RuneType, sec::ArenaType, sec::RawPtrType, IntegerType>(type) || sec::isBinaryFloat(type) ||
         isScalarTaggedType(type);
}

// Whether a tagged type carries a string or raw pointer anywhere, which only
// a target profile represents (layout.md § 20(6)-(8); raw_pointers.md § 33).
bool taggedCarriesString(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto enumType = dyn_cast<sec::EnumType>(type))
    type = enumType.getUnderlying();
  if (isa<sec::StringType, sec::RawPtrType>(type))
    return true;
  if (auto result = dyn_cast<sec::ResultType>(type))
    return taggedCarriesString(result.getSuccessType()) ||
           taggedCarriesString(result.getErrorType());
  if (auto structType = dyn_cast<sec::StructType>(type)) {
    for (Attribute attribute : structType.getFields())
      if (taggedCarriesString(cast<sec::StructFieldAttr>(attribute).getType()))
        return true;
    return false;
  }
  if (auto array = dyn_cast<sec::ArrayType>(type))
    return taggedCarriesString(array.getElementType());
  auto union_ = dyn_cast<sec::UnionType>(type);
  if (!union_)
    return false;
  for (Attribute attribute : union_.getVariants()) {
    auto variant = cast<sec::UnionVariantAttr>(attribute);
    if (Type payload = variant.getPayload(); payload && taggedCarriesString(payload))
      return true;
    for (Attribute field : variant.getFields())
      if (taggedCarriesString(cast<sec::UnionFieldAttr>(field).getType()))
        return true;
  }
  return false;
}

// Whether the module's target profile records a string descriptor: hosted,
// freestanding and rtos all use {ptr, byte_len} (layout.md § 20(6), owner
// decisions 2026-12-11 and 2026-12-13); a module without a recorded profile
// does not.
bool descriptorProfile(Operation *operation) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto profile = module ? module->getAttrOfType<StringAttr>("sec.target_profile") : StringAttr();
  return profile && llvm::is_contained({StringRef("hosted"), StringRef("freestanding"), StringRef("rtos")},
                                       profile.getValue());
}

// The operations sec-lower-decimal-core / sec-lower-decimals lower.
bool isDecimalOperation(Operation *operation) {
  return isa<sec::ConstDecimalOp, sec::DecimalWidenOp, sec::DecimalCmpOp,
             sec::DecimalUnaryOp, sec::DecimalBinaryCheckedOp,
             sec::DecimalScaleOp, sec::DecimalRescaleOp,
             sec::DecimalToIntegerOp, sec::DecimalToFloatOp,
             sec::DecimalConvertOp, sec::DecimalAbsOp, sec::DecimalRoundToOp,
             sec::DecimalIntegralOp, sec::DecimalNormalizeOp,
             sec::UnitConvertOp, sec::UnitToIntegerOp, sec::UnitRoundOp>(operation);
}

// The bounded exact decimal lowering emits wide (i128 and larger) and, on
// 32-bit targets, i64 integer division. LLVM may lower those to
// compiler-builtins helpers (__udivti3/__divti3/__umodti3/__modti3,
// __aeabi_uldivmod/__aeabi_ldivmod) that only the hosted profile's toolchain
// runtime is known to provide; freestanding and rtos plans declare no such
// verified helper yet, so they stop at an explicit capability boundary.
// Returns the recorded profile (or "<none>") when it is not capable.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§30–33.
std::optional<StringRef> decimalProfileGap(Operation *operation) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto profile = module ? module->getAttrOfType<StringAttr>("sec.target_profile") : StringAttr();
  if (profile && profile.getValue() == "hosted")
    return std::nullopt;
  return profile ? profile.getValue() : StringRef("<none>");
}

// P24-46 (package24 §§ 35(5), 36-37; lowering v20 §§ 9-10): from schema 20
// a Place projection, bounds test, read or write whose chain is rooted in
// ordinary local storage of a represented aggregate becomes sec.repr
// operations (sec-lower-value-representations) and byte addresses at the
// recorded offsets (sec-lower-tagged-values). Value, static and reference
// roots stay gated (physical references are P26); so do string-carrying
// values, whose descriptor storage is not addressable here.
bool isAddressablePlaceOperation(Operation *operation) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
  if (!version || version.getInt() < 20 || !module->getAttr("sec.layouts"))
    return false;
  Value place = isa<sec::PlaceStorageOp>(operation) ? operation->getResult(0) : operation->getOperand(0);
  while (Operation *definition = place.getDefiningOp()) {
    if (!isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(definition))
      break;
    place = definition->getOperand(0);
  }
  auto root = place.getDefiningOp<sec::PlaceStorageOp>();
  if (!root || root.getAddressSpace() != "ordinary")
    return false;
  Type element = cast<sec::StorageType>(root.getStorage().getType()).getElementType();
  while (auto named = dyn_cast<sec::NamedType>(element))
    element = named.getBase();
  bool aggregate = isRepresentedStruct(element) || isScalarTaggedType(element) ||
                   (isa<sec::ArrayType>(element) && isRepresentedArray(cast<sec::ArrayType>(element)));
  if (!aggregate || taggedCarriesString(element))
    return false;
  if (auto write = dyn_cast<sec::PlaceWriteOp>(operation))
    return isScalarTaggedPayload(write.getValue().getType());
  if (auto read = dyn_cast<sec::PlaceReadOp>(operation))
    return isScalarTaggedPayload(read.getResult().getType());
  return true;
}

// Whether the true edge of an enum.is_declared test of the same operand and
// enum dominates the conversion.
template <typename Conversion>
bool guardedByDeclaredValue(Conversion conversion) {
  auto function = conversion->template getParentOfType<func::FuncOp>();
  if (!function)
    return false;
  DominanceInfo dominance(function);
  for (Operation *user : conversion.getValue().getUsers()) {
    auto test = dyn_cast<sec::EnumIsDeclaredOp>(user);
    if (!test || test.getEnumType() != conversion.getResult().getType())
      continue;
    for (Operation *consumer : test.getResult().getUsers())
      if (auto branch = dyn_cast<cf::CondBranchOp>(consumer);
          branch && branch.getTrueDest() != branch.getFalseDest() &&
          branch.getTrueDest()->getSinglePredecessor() == branch->getBlock() &&
          dominance.dominates(branch.getTrueDest(), conversion->getBlock()))
        return true;
  }
  return false;
}

// The Sec operations the track lowers today. Adding lowering for a construct
// adds its operations here; nothing outside this set reaches conversion.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§63–75,79–84;
// rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback.
bool isLoweredSecOperation(Operation *operation) {
  // An owned Arena over the hosted provider (sec-lower-strings; arena.md
  // §§ 12-13, 35-46): creation, HasResetHeadroom, Reset, Release, its local
  // slot and its implicit destruction under the Arena resource plan.
  if (sec::isLoweredOwnedArenaOperation(operation))
    return true;
  // Proven references, slices, string views and the Places below them
  // (sec-lower-references; layout.md §§ 20-22; P26 §§ 13-25).
  if (sec::isLoweredReferenceOperation(operation))
    return true;
  // The shapes and tables behind interface views (sec-lower-interface-dispatch).
  if (isa<sec::InterfaceDefinitionOp, sec::InterfaceTableOp>(operation))
    return true;
  // An owning dynamic array in an Arena allocation context
  // (sec-lower-dynamic-arrays; layout.md § 21; P18 §§ 63-67, 81-97).
  if (sec::isLoweredDynamicArrayOperation(operation))
    return true;
  // A structural destruction plan that ends in Arena releases
  // (sec-lower-destruction; destruction.md §§ 7, 16-17).
  if (sec::isExpandedDestruction(operation))
    return true;
  // The stale-reference endpoint of a dynamic-epoch reference use is a
  // trap (sec-lower-failure-endpoints; reference_model.md § 45; P26-11),
  // reached only from the false edge of a lowered sec.ref.is_valid.
  if (isa<sec::FailReferenceGenerationOp>(operation)) {
    Block *block = operation->getBlock();
    return llvm::any_of(block->getPredecessors(), [](Block *predecessor) {
      auto branch = dyn_cast<cf::CondBranchOp>(predecessor->getTerminator());
      auto valid = branch ? branch.getCondition().getDefiningOp<sec::RefIsValidOp>() : sec::RefIsValidOp();
      return valid && sec::isLoweredOwnedArenaOperation(valid);
    });
  }
  // Fields and integer conversions of detached register values
  // (sec-lower-registers; layout.md § 17(6)-(8)).
  if (isa<sec::RegisterExtractOp, sec::RegisterUpdateOp, sec::RegisterFromBitsOp, sec::RegisterToBitsOp,
          sec::RegisterFitsBitsOp>(operation))
    return true;
  // Integer enums, and bit-backed enums over their selected storage
  // (rules/memory/layout.md § 14, § 14(3a); lowering v7 sections 1–6).
  if (isa<sec::EnumConstantOp, sec::EnumCmpOp, sec::EnumToIntegerOp>(operation)) {
    Type valueType = isa<sec::EnumConstantOp>(operation)
                         ? operation->getResult(0).getType()
                         : operation->getOperand(0).getType();
    // A constrained named enum compares as its enum (contracts.md § 5).
    while (auto named = dyn_cast<sec::NamedType>(valueType))
      valueType = named.getBase();
    return isa<sec::EnumType>(valueType);
  }
  if (isa<sec::EnumIsDeclaredOp>(operation))
    return true;
  // A known integer, a value of an open enum, or one on the true edge of
  // its own declared-value test becomes an enum (enums.md §§ 12.2-12.4).
  if (auto conversion = dyn_cast<sec::EnumFromIntegerOp>(operation))
    return conversion.getValue().getDefiningOp<sec::ConstIntOp>() ||
           cast<sec::EnumType>(conversion.getResult().getType()).getRepresentation() == "bit-backed" ||
           cast<sec::EnumType>(conversion.getResult().getType()).getRepresentation() == "open-integer" ||
           guardedByDeclaredValue(conversion);
  // A string-backed enum: a declared constant, a tested string or one whose
  // possible values are proven declared (checked by the verifier) becomes the
  // enum, and the enum is its string (enums.md §§ 12.5-12.6, 19).
  if (auto conversion = dyn_cast<sec::EnumFromStringOp>(operation)) {
    if (auto known = conversion.getValue().getDefiningOp<sec::ConstStringOp>())
      return llvm::any_of(cast<sec::EnumType>(conversion.getResult().getType()).getCases(), [&](Attribute attribute) {
        return cast<sec::EnumCaseAttr>(attribute).getValue().getValue() == known.getValue();
      });
    return conversion.getProven() || guardedByDeclaredValue(conversion);
  }
  if (isa<sec::EnumToStringOp>(operation))
    return true;
  // try over checked arithmetic (sec-lower-integer-enums maps the reason).
  if (auto mapping = dyn_cast<sec::ArithmeticErrorFromReasonOp>(operation)) {
    auto type = dyn_cast<sec::EnumType>(mapping.getResult().getType());
    return type && type.getRepresentation() == "integer";
  }
  // P23 phase-A string values on the recorded descriptor (sec-lower-strings,
  // layout.md § 20(6)); the MD-126 Place form of rune_len is not lowered.
  // Hosted, freestanding and rtos plans record it (layout.md § 20(6), (8)).
  // A named string reads or publishes the same descriptor. The payload
  // reads byte_at and decode_next walk the descriptor's bytes (P23 §§ 10-11).
  if (auto convert = dyn_cast<sec::NamedConvertOp>(operation);
      convert && taggedCarriesString(convert.getValue().getType()))
    return descriptorProfile(operation);
  // A constrained named fixed array is its represented array (contracts.md
  // § 9; sec-lower-tagged-values erases the identity).
  if (auto convert = dyn_cast<sec::NamedConvertOp>(operation)) {
    Type carrier = convert.getValue().getType();
    while (auto named = dyn_cast<sec::NamedType>(carrier))
      carrier = named.getBase();
    if (auto array = dyn_cast<sec::ArrayType>(carrier))
      return isRepresentedArray(array);
    if (isa<sec::StructType>(carrier))
      return isRepresentedStruct(carrier);
    if (isa<sec::UnionType>(carrier))
      return isScalarTaggedType(carrier);
  }
  if (isa<sec::ConstStringOp, sec::StringByteLenOp, sec::StringSubrangeUncheckedOp, sec::StringEqualsOp,
          sec::StringRuneLenOp, sec::StringCompareOp, sec::StringStartsWithOp,
          sec::StringEndsWithOp, sec::StringContainsOp, sec::StringIndexOfOp,
          sec::StringLastIndexOfOp, sec::StringByteAtOp, sec::StringDecodeNextOp>(operation)) {
    if (!descriptorProfile(operation))
      return false;
    if (auto runes = dyn_cast<sec::StringRuneLenOp>(operation))
      return isa<sec::StringType>(runes.getSource().getType());
    return true;
  }
  // Runtime concatenation through the hosted implicit Arena
  // (sec-lower-strings; allocation.md § 28A(4); P23 §§ 19, 21): the
  // target-provided hosted context and panic- or try-policy materialization
  // of string, char and rune segments and of bool, integer, float and
  // decimal builtin-formatted segments (compiler_known_members.md §§ 55-56;
  // core-library.md § 10.7) and fixed, owning and sliced char/rune arrays (§§ 59-61, 73).
  // Every other context origin remain unlowered.
  if (isa<sec::AllocContextAbsentOp>(operation))
    return true;
  if (auto target = dyn_cast<sec::AllocContextTargetOp>(operation))
    return target.getOriginPlan() == "target-provided:hosted" && descriptorProfile(operation);
  if (auto materialize = dyn_cast<sec::StringMaterializeOp>(operation)) {
    if (!descriptorProfile(operation))
      return false;
    std::optional<ArrayAttr> formatters = materialize.getFormatters();
    for (auto [index, kind] : llvm::enumerate(materialize.getSegmentKinds())) {
      StringRef name = cast<StringAttr>(kind).getValue();
      if (name == "builtin-formatted") {
        StringRef formatter = formatters ? cast<StringAttr>((*formatters)[index]).getValue() : StringRef();
        Value segment = materialize.getSegments()[index];
        Type type = segment.getType();
        if (sec::isOwnedArrayPlace(segment))
          type = cast<sec::PlaceType>(type).getElementType();
        bool isBool = type.isSignlessInteger(1);
        bool integer = isa<sec::IntType, sec::UIntType>(type) ||
                       (isa<IntegerType>(type) && !isBool && cast<IntegerType>(type).getWidth() <= 64);
        bool real = isa<sec::FloatType>(type) || type.isF32() || type.isF64();
        if (formatter == "CKM-TOSTRING-BOOL" ? isBool
            : formatter == "CKM-TOSTRING-SIGNED-INTEGER" || formatter == "CKM-TOSTRING-UNSIGNED-INTEGER" ? integer
            : formatter == "CKM-TOSTRING-FLOAT" ? real
            : formatter == "CKM-TOSTRING-DECIMAL" ? isa<sec::DecimalType, sec::Decimal128Type>(type)
            : formatter == "CKM-TOSTRING-CHAR-SEQUENCE" ? nativeSequence(type, true)
            : formatter == "CKM-STRING-FROMBYTEARRAY" ? nativeByteSequence(type)
            : formatter == "CKM-STRING-CONCAT" ? nativeStringSequence(type)
            : formatter == "CKM-TOSTRING-RUNE-SEQUENCE" ? nativeSequence(type, false)
            : false)
          continue;
        return false;
      }
      if (!llvm::is_contained({StringRef("constant-string"), StringRef("string"), StringRef("fallible-text"),
                               StringRef("materialized-string"), StringRef("char"), StringRef("rune"),
                               StringRef("repeat-count")},
                              name))
        return false;
    }
    // The try result is Result[string, StringError] over scalar payloads.
    return materialize.getFailure() == "panic" || isScalarTaggedType(materialize.getResult().getType());
  }
  // The raw-pointer boundary over the recorded string descriptor
  // (sec-lower-strings; raw_pointers.md §§ 9, 32-33).
  if (isa<sec::StringDataPtrOp, sec::RawPtrToUIntOp, sec::RawPtrCmpOp>(operation))
    return descriptorProfile(operation);
  // Typed raw-pointer access and arithmetic (raw_pointers.md §§ 9, 11-14).
  if (isa<sec::RawPtrReadOp, sec::RawPtrWriteOp, sec::VolatileReadOp, sec::VolatileWriteOp, sec::RawPtrOffsetOp, sec::RawPtrAddBytesOp,
          sec::RawPtrDifferenceOp, sec::RawPtrFromUIntOp, sec::StorageAddressOp,
          sec::RawPtrNullOp, sec::RawPtrViewOp, sec::RawPtrFieldOp, sec::RawPtrElementOp,
          sec::ABICallbackAddressOp>(operation))
    return descriptorProfile(operation);
  // The checked record of a callback bridge ends at sec-bind-foreign-symbols.
  if (isa<sec::ABICallbackBridgeOp>(operation))
    return true;
  // Structured inline asm (sec-lower-strings; inline_assembly.md §§ 15, 40).
  if (isa<sec::AsmOp>(operation))
    return true;
  // Atomic accesses and fences (sec-lower-atomics, sec-lower-strings).
  if (isa<sec::LoweredAtomicOp, sec::AtomicFenceOp>(operation))
    return true;
  // testing.md § 36: test events become hosted records (sec-lower-test-harness).
  if (isa<sec::TestEventOp>(operation))
    return true;
  // Result and union values with scalar payloads (sec-lower-tagged-values).
  if (isa<sec::ResultOkOp, sec::ResultErrOp, sec::ResultIsErrOp,
          sec::ResultUnwrapOkOp, sec::ResultUnwrapErrOp, sec::UnionConstructOp,
          sec::UnionIsVariantOp, sec::UnionUnwrapPayloadOp,
          sec::UnionUnwrapFieldOp>(operation)) {
    Type tagged = isa<sec::ResultOkOp, sec::ResultErrOp, sec::UnionConstructOp>(operation)
                      ? operation->getResult(0).getType()
                      : operation->getOperand(0).getType();
    // A string payload is its descriptor (P23 § 26 identity ToString).
    return isScalarTaggedType(tagged) &&
           (!taggedCarriesString(tagged) || descriptorProfile(operation));
  }
  // Struct values with represented fields (sec-lower-tagged-values).
  if (isa<sec::StructConstructOp, sec::ForeignUnionConstructOp, sec::StructExtractOp, sec::StructReplaceFieldOp,
          sec::StructSpreadFieldsOp>(operation)) {
    Type aggregate = isa<sec::StructConstructOp, sec::ForeignUnionConstructOp>(operation)
                         ? operation->getResult(0).getType()
                         : operation->getOperand(0).getType();
    return isRepresentedStruct(aggregate) &&
           (!taggedCarriesString(aggregate) || descriptorProfile(operation));
  }
  // array.default of plain numeric elements (sec-lower-tagged-values): the
  // zero representation default or a copied plain template element.
  if (auto defaults = dyn_cast<sec::ArrayDefaultOp>(operation)) {
    auto array = dyn_cast<sec::ArrayType>(defaults.getResult().getType());
    return array && isRepresentedArray(array) && plainArrayDefault(array);
  }
  // Fixed arrays of represented elements (sec-lower-tagged-values).
  if (isa<sec::ArrayConstructOp, sec::ArrayFillOp, sec::ArrayLenOp,
          sec::ArrayIndexInBoundsOp, sec::ArrayExtractOp, sec::ArrayReplaceOp>(operation)) {
    Type aggregate = isa<sec::ArrayConstructOp, sec::ArrayFillOp>(operation)
                         ? operation->getResult(0).getType()
                         : operation->getOperand(0).getType();
    auto array = dyn_cast<sec::ArrayType>(aggregate);
    uint64_t length = 0;
    if (!array || !isRepresentedArray(array) ||
        (taggedCarriesString(aggregate) && !descriptorProfile(operation)))
      return false;
    // A fill is unrolled into one insert per element.
    return !isa<sec::ArrayFillOp>(operation) ||
           (!array.getLength().getValue().getAsInteger(10, length) && length <= 1024);
  }
  // A Place directly on a string local is its descriptor slot (string +=,
  // MD-039; sec-lower-strings).
  if (isa<sec::PlaceStorageOp, sec::PlaceReadOp, sec::PlaceWriteOp>(operation)) {
    Value place = isa<sec::PlaceStorageOp>(operation) ? operation->getResult(0) : operation->getOperand(0);
    auto type = dyn_cast<sec::PlaceType>(place.getType());
    auto root = place.getDefiningOp<sec::PlaceStorageOp>();
    Type element = type ? type.getElementType() : Type();
    while (auto named = dyn_cast_or_null<sec::NamedType>(element))
      element = named.getBase();
    if (element && isa<sec::StringType>(element) && root && root.getAddressSpace() == "ordinary")
      return descriptorProfile(operation);
    // The slot of an owned Arena local holds its value.
    if (isa<sec::PlaceStorageOp>(operation) && sec::isArenaSlotPlace(place))
      return true;
  }
  if (isa<sec::PlaceStorageOp, sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp,
          sec::PlaceArrayIndexInBoundsOp, sec::PlaceReadOp, sec::PlaceWriteOp>(operation))
    return isAddressablePlaceOperation(operation);
  // Storage of a Result or union needs its value representation too.
  if (isa<sec::StorageDeclareOp, sec::StorageInitOp, sec::StorageLoadOp,
          sec::StorageStoreOp, sec::StorageInitEmptyOp, sec::StorageIsEmptyOp>(operation)) {
    Value storage = isa<sec::StorageDeclareOp>(operation)
                        ? operation->getResult(0)
                        : operation->getOperand(0);
    Type element = cast<sec::StorageType>(storage.getType()).getElementType();
    // A stored string is its descriptor slot (sec-lower-strings).
    bool strings = !taggedCarriesString(element) || descriptorProfile(operation);
    Type carrier = element;
    while (auto named = dyn_cast<sec::NamedType>(carrier))
      carrier = named.getBase();
    if (isa<sec::StringType>(carrier))
      return descriptorProfile(operation);
    // An owned Arena local is a slot holding its value (sec-lower-strings).
    if (isa<sec::ArenaType>(carrier))
      return true;
    if (isa<sec::ResultType, sec::UnionType>(element))
      return isScalarTaggedType(element) && strings;
    if (isa<sec::StructType>(element))
      return isRepresentedStruct(element) && strings;
    if (auto array = dyn_cast<sec::ArrayType>(element))
      return isRepresentedArray(array) && strings;
  }
  // Decimal constants, widening and comparison (sec-lower-decimals); the
  // profile capability is checked separately (decimalProfileGap).
  if (isDecimalOperation(operation))
    return true;
  // UnitDimension values (MD-062 § 7(12); sec-lower-unit-dimensions).
  if (isa<sec::UnitDimensionConstantOp, sec::UnitDimensionCompareOp,
          sec::UnitDimensionAxisCountOp, sec::UnitDimensionIsDimensionlessOp>(
          operation))
    return true;
  // The UTC wall clock of the hosted targets (sec-lower-clock).
  if (isa<sec::ClockReadUTCOp>(operation))
    return sec::hasLoweredWallClock(operation);
  // A static holding strings needs the plan's string descriptor.
  if (isa<sec::StaticGlobalOp, sec::StaticLoadOp, sec::StaticStoreOp>(operation)) {
    Type held = isa<sec::StaticGlobalOp>(operation) ? cast<sec::StaticGlobalOp>(operation).getType()
                : isa<sec::StaticLoadOp>(operation) ? operation->getResult(0).getType()
                                                    : operation->getOperand(0).getType();
    return !taggedCarriesString(held) || descriptorProfile(operation);
  }
  return isLoweredSecFloatOperation(operation) ||
         isa<sec::ConstIntOp, sec::ConstBoolOp, sec::StorageDeclareOp,
             sec::StorageInitOp, sec::StorageLoadOp, sec::StorageStoreOp,
             sec::CallDirectOp, sec::CallForeignOp, sec::IntUnaryPlusOp, sec::IntNegCheckedOp,
             sec::IntBinaryCheckedOp, sec::IntBitNotOp, sec::IntBitwiseOp,
             sec::IntShiftCheckedOp, sec::IntCmpOp, sec::IntBitExtractOp,
             sec::NumericConvertExactOp, sec::ABIVarargPromoteOp,
             sec::NumericConvertCheckedOp, sec::NamedConvertOp,
             sec::ArithmeticFailureReasonConstantOp, sec::FailArithmeticOp, sec::FailBoundsOp,
             sec::FailPanicOp, sec::StaticGlobalOp, sec::StaticLoadOp,
             sec::StaticStoreOp,
             sec::UnreachableOp>(operation);
}

} // namespace

bool sec::isRepresentedPayloadType(Type type) { return isScalarTaggedPayload(type); }

namespace {
struct CheckLoweringSupportPass
    : sec::impl::SecCheckLoweringSupportBase<CheckLoweringSupportPass> {
  void runOnOperation() override {
    bool failed = false;
    bool registers = sec::hasRegisterStorage(getOperation());
    getOperation().walk([&](Operation *operation) {
      // Recognizing the MD-077 type syntax does not select a physical
      // representation or enable hardware lowering. Check signatures, nested
      // attributes and block arguments as well as SSA operands/results before
      // conversion can fail with a materialization error.
      // Rules: rules/mlir/sec_mlir_dialect.md, v11.41.1 "Types" and
      // "Effects and verification"; codex.md, "One compilation track".
      Type unsupportedRegisterType = sec::findOperationType(
          operation, [&](Type type) {
            return isa<sec::HardwareInstanceType>(type) || (!registers && isa<sec::RegisterType>(type));
          });
      if (unsupportedRegisterType) {
        operation->emitError()
            << "[unsupported-lowering] the Sec MLIR -> LLVM track does not lower type "
            << unsupportedRegisterType << " yet; register/hardware physical lowering requires a verified representation and target plan";
        failed = true;
      }
      // Lexeme-only constants can round-trip historically, but have no
      // canonical physical value for P20. Reject at entry, before rewriting.
      // Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§18,76,84.
      if (auto constant = dyn_cast<sec::ConstFloatOp>(operation)) {
        if (!constant.getBitsAttr() && !constant.getWideBitsAttr()) {
          constant.emitError()
              << "[unsupported-lowering] sec.const.float requires canonical bits before native lowering";
          failed = true;
        }
      }
      // The decimal parts are lowering-internal (dialect v17 § 13(10)): only
      // sec-lower-decimal-core creates them after this gate, so input that
      // already carries them did not come from verified emission.
      if (isa<sec::DecimalPartsOp, sec::DecimalFromPartsOp>(operation)) {
        operation->emitError()
            << "[unsupported-lowering] '" << operation->getName()
            << "' is internal to sec-lower-decimal-core and is not accepted as "
               "lowering input";
        failed = true;
        return;
      }
      if (isDecimalOperation(operation)) {
        if (auto gap = decimalProfileGap(operation)) {
          operation->emitError()
              << "[unsupported-lowering] exact decimal and unit lowering on target profile '"
              << *gap
              << "' needs wide-integer division helpers (compiler builtins) "
                 "that the profile does not provide as a verified capability";
          failed = true;
          return;
        }
      }
      if (isa<sec::SecDialect>(operation->getDialect()) &&
          !isLoweredSecOperation(operation)) {
        operation->emitError()
            << "[unsupported-lowering] the Sec MLIR -> LLVM track does not lower '"
            << operation->getName() << "' yet";
        failed = true;
      }
    });
    if (failed)
      signalPassFailure();
  }
};

struct LowerFailureEndpointsPass
    : sec::impl::SecLowerFailureEndpointsBase<LowerFailureEndpointsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = module.getContext();
    Type code = IntegerType::get(context, 8);

    // A reason may flow only to a failure endpoint here; any other Sec
    // consumer (for example a Result error mapping) is not lowered yet.
    bool failed = false;
    auto checkReasonUses = [&](Value value) {
      for (Operation *user : value.getUsers()) {
        if (isa<sec::SecDialect>(user->getDialect()) &&
            !isa<sec::FailArithmeticOp, sec::ArithmeticErrorFromReasonOp>(user)) {
          user->emitError() << "the Sec MLIR -> LLVM track does not "
                               "lower '"
                            << user->getName()
                            << "' over an arithmetic failure reason yet";
          failed = true;
        }
      }
    };
    module.walk([&](Operation *operation) {
      for (Region &region : operation->getRegions())
        for (Block &block : region)
          for (BlockArgument argument : block.getArguments())
            if (isa<sec::ArithmeticFailureReasonType>(argument.getType()))
              checkReasonUses(argument);
      for (Value result : operation->getResults())
        if (isa<sec::ArithmeticFailureReasonType>(result.getType()))
          checkReasonUses(result);
    });
    if (failed)
      return signalPassFailure();

    SmallVector<sec::ArithmeticFailureReasonConstantOp> constants;
    module.walk([&](sec::ArithmeticFailureReasonConstantOp constant) {
      constants.push_back(constant);
    });
    for (sec::ArithmeticFailureReasonConstantOp constant : constants) {
      std::optional<int64_t> value = failureReasonCode(constant.getValue());
      if (!value) {
        constant.emitError("unknown arithmetic failure reason");
        return signalPassFailure();
      }
      OpBuilder builder(constant);
      Value replacement = builder.create<arith::ConstantOp>(
          constant.getLoc(), code, builder.getIntegerAttr(code, *value));
      constant.getResult().replaceAllUsesWith(replacement);
      constant.erase();
    }
    module.walk([&](Operation *operation) {
      for (Region &region : operation->getRegions())
        for (Block &block : region)
          for (BlockArgument argument : block.getArguments())
            if (isa<sec::ArithmeticFailureReasonType>(argument.getType()))
              argument.setType(code);
      for (Value result : operation->getResults())
        if (isa<sec::ArithmeticFailureReasonType>(result.getType()))
          result.setType(code);
    });

    // try over checked arithmetic: the i8 reason code selects the core
    // ArithmeticError case of the same name (operators.md § 27.4;
    // errorhandling.md § 3.4).
    SmallVector<sec::ArithmeticErrorFromReasonOp> mappings;
    module.walk([&](sec::ArithmeticErrorFromReasonOp mapping) { mappings.push_back(mapping); });
    for (sec::ArithmeticErrorFromReasonOp mapping : mappings) {
      auto cases = mapping->getAttrOfType<DictionaryAttr>("sec.arithmetic_error_cases");
      auto carrier = dyn_cast<IntegerType>(mapping.getResult().getType());
      if (!cases || !carrier) {
        mapping.emitError() << "the Sec MLIR -> LLVM track does not lower "
                               "'sec.arithmetic_error.from_reason' without an integer "
                               "core::ArithmeticError carrier";
        return signalPassFailure();
      }
      OpBuilder builder(mapping);
      Location location = mapping.getLoc();
      auto caseValue = [&](StringRef name) -> Value {
        auto text = cases.getAs<StringAttr>(name);
        if (!text)
          return Value();
        auto signless = IntegerType::get(context, carrier.getWidth());
        Value value = builder.create<arith::ConstantOp>(
            location, signless,
            builder.getIntegerAttr(signless, APInt(carrier.getWidth(), text.getValue(), 10)));
        if (signless == carrier)
          return value;
        return builder.create<UnrealizedConversionCastOp>(location, carrier, value).getResult(0);
      };
      Value result = caseValue("Overflow");
      if (!result) {
        mapping.emitError("core::ArithmeticError lacks its Overflow case");
        return signalPassFailure();
      }
      const std::pair<StringRef, StringRef> names[] = {{"division-by-zero", "DivisionByZero"},
                                                       {"invalid-shift", "InvalidShift"},
                                                       {"scale-overflow", "ScaleOverflow"},
                                                       {"precision-exhausted", "PrecisionExhausted"}};
      for (auto [reason, name] : names) {
        Value candidate = caseValue(name);
        if (!candidate)
          continue;
        Value matches = builder.create<arith::CmpIOp>(
            location, arith::CmpIPredicate::eq, mapping.getReason(),
            builder.create<arith::ConstantOp>(location, code,
                                              builder.getIntegerAttr(code, *failureReasonCode(reason))));
        result = builder.create<arith::SelectOp>(location, matches, candidate, result);
      }
      mapping.getResult().replaceAllUsesWith(result);
      mapping.erase();
    }

    SmallVector<Operation *> endpoints;
    module.walk([&](Operation *operation) {
      if (isFailureTerminator(operation))
        endpoints.push_back(operation);
    });
    for (Operation *endpoint : endpoints) {
      OpBuilder builder(endpoint);
      builder.create<LLVM::Trap>(endpoint->getLoc());
      builder.create<LLVM::UnreachableOp>(endpoint->getLoc());
      endpoint->erase();
    }
  }
};

// How many bits of a termination status the system reports to whoever waits
// for the program: a POSIX system keeps the low eight, read as 0..255, and
// Windows keeps all 32. Both have 1 as the ordinary failure status
// (EXIT_FAILURE). A system without a known mapping gets none
// (initialization.md § 23).
std::optional<unsigned> terminationStatusBits(StringRef os) {
  if (os == "windows")
    return 32;
  if (llvm::is_contained({"linux", "macos", "freebsd", "openbsd", "netbsd"}, os))
    return 8;
  return std::nullopt;
}

struct LowerCommandEntryPass
    : sec::impl::SecLowerCommandEntryBase<LowerCommandEntryPass> {
  using SecLowerCommandEntryBase::SecLowerCommandEntryBase;

  void runOnOperation() override {
    ModuleOp module = getOperation();
    func::FuncOp source;
    module.walk([&](func::FuncOp function) {
      auto identity = function->getAttrOfType<StringAttr>("sec.function_id");
      if (identity && identity.getValue() == entry)
        source = function;
    });
    if (!source) {
      module.emitError() << "command entry '" << entry
                         << "' is not defined in this module";
      return signalPassFailure();
    }
    FunctionType type = source.getFunctionType();
    auto status = type.getNumResults() == 1
                      ? dyn_cast<IntegerType>(type.getResult(0))
                      : IntegerType();
    if (type.getNumInputs() != 0 || !status) {
      source.emitError() << "the Sec MLIR -> LLVM track supports only "
                            "the command entry `fn main() int`, got "
                         << type;
      return signalPassFailure();
    }
    if (SymbolTable::lookupSymbolIn(module, "main")) {
      module.emitError("the platform entry symbol 'main' is already defined");
      return signalPassFailure();
    }

    auto os = module->getAttrOfType<StringAttr>("sec.target_os");
    std::optional<unsigned> statusBits = terminationStatusBits(os ? os.getValue() : StringRef());
    if (!statusBits) {
      source.emitError() << "no command termination status mapping is defined for the target system '"
                         << (os ? os.getValue() : StringRef("unknown")) << "'";
      return signalPassFailure();
    }

    // The hosted startup adapter maps the logical termination status to the
    // C int of the target (initialization.md § 23; MD-101).
    MLIRContext *context = module.getContext();
    Type cInt = IntegerType::get(context, 32);
    OpBuilder builder = OpBuilder::atBlockEnd(module.getBody());
    auto adapter = builder.create<func::FuncOp>(
        source.getLoc(), "main", FunctionType::get(context, {}, {cInt}));
    Block *body = adapter.addEntryBlock();
    builder.setInsertionPointToStart(body);
    Value result =
        builder.create<func::CallOp>(source.getLoc(), source, ValueRange{})
            .getResult(0);
    // ProgramShutdown begins once the entry has cleaned up its own scope; the
    // status is returned after it (initialization.md §§ 29, 31).
    module.walk([&](func::FuncOp function) {
      if (function->hasAttr("sec.static_teardown"))
        builder.create<func::CallOp>(source.getLoc(), function, ValueRange{});
    });
    // A status the system cannot report is replaced by its failure status
    // before the narrowing, so that no nonzero status becomes zero.
    Location loc = source.getLoc();
    auto constant = [&](int64_t value) -> Value {
      return builder.create<arith::ConstantIntOp>(loc, value, status.getWidth());
    };
    if (*statusBits < status.getWidth()) {
      Value direct;
      if (*statusBits == 8) {
        direct = builder.create<arith::CmpIOp>(loc, arith::CmpIPredicate::ule, result, constant(255));
      } else {
        Value narrowed = builder.create<arith::TruncIOp>(loc, builder.getIntegerType(*statusBits), result);
        Value widened = builder.create<arith::ExtSIOp>(loc, status, narrowed);
        direct = builder.create<arith::CmpIOp>(loc, arith::CmpIPredicate::eq, widened, result);
      }
      result = builder.create<arith::SelectOp>(loc, direct, result, constant(1));
    }
    if (status.getWidth() > 32)
      result = builder.create<arith::TruncIOp>(loc, cInt, result);
    else if (status.getWidth() < 32)
      result = builder.create<arith::ExtSIOp>(loc, cInt, result);
    builder.create<func::ReturnOp>(source.getLoc(), result);
  }
};

// The resolved representation of a static: signless builtin integers keep
// their width, bool is i1, and target-sized int/uint take the plan's index
// width (rules/memory/layout.md; the data layout carries the plan).
Type resolvedStaticType(Type type, unsigned indexBits) {
  MLIRContext *context = type.getContext();
  // A named scalar is stored as its base (layout.md § 18).
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto integer = dyn_cast<IntegerType>(type))
    return IntegerType::get(context, integer.getWidth());
  if (isa<sec::IntType, sec::UIntType>(type))
    return IntegerType::get(context, indexBits);
  // P20 § 76: binary32/binary64 statics; plain float follows the plan width.
  if (sec::isBinaryFloat(type))
    return type;
  if (isa<sec::FloatType>(type))
    return indexBits == 32 ? Type(Float32Type::get(context)) : Type(Float64Type::get(context));
  return Type();
}

// Whether every leaf of an aggregate static is a resolved integer, bool,
// binary32, binary64, decimal or string, so its initializer tree is plain constant data.
bool isPlainStaticAggregate(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto array = dyn_cast<sec::ArrayType>(type)) {
    uint64_t length = 0;
    return !array.getLength().getValue().getAsInteger(10, length) && isPlainStaticAggregate(array.getElementType());
  }
  if (auto structType = dyn_cast<sec::StructType>(type))
    return llvm::all_of(structType.getFields(), [](Attribute attribute) {
      return isPlainStaticAggregate(cast<sec::StructFieldAttr>(attribute).getType());
    });
  // The active variant and its payload are plain data too.
  if (auto result = dyn_cast<sec::ResultType>(type))
    return (isa<NoneType>(result.getSuccessType()) || isPlainStaticAggregate(result.getSuccessType())) &&
           isPlainStaticAggregate(result.getErrorType());
  if (auto unionType = dyn_cast<sec::UnionType>(type))
    return llvm::all_of(unionType.getVariants(), [](Attribute attribute) {
      auto variant = cast<sec::UnionVariantAttr>(attribute);
      return (!variant.getPayload() || isPlainStaticAggregate(variant.getPayload())) &&
             llvm::all_of(variant.getFields(), [](Attribute field) {
               return isPlainStaticAggregate(cast<sec::UnionFieldAttr>(field).getType());
             });
    });
  // A decimal is its carrier struct since sec-lower-decimals.
  return isa<IntegerType, sec::StringType>(type) || sec::isBinaryFloat(type) ||
         sec::isDecimalCarrier(dyn_cast<LLVM::LLVMStructType>(type)) ||
         sec::isDimensionValue(dyn_cast<LLVM::LLVMStructType>(type));
}

// Statics whose physical value a later pass selects: arrays, structs,
// strings, dimensions, Results and unions.
bool isStaticAggregate(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::ArrayType, sec::StructType, sec::StringType, sec::ResultType, sec::UnionType>(type) ||
         sec::isDimensionValue(dyn_cast<LLVM::LLVMStructType>(type));
}

struct LowerStaticStoragePass
    : sec::impl::SecLowerStaticStorageBase<LowerStaticStoragePass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = module.getContext();
    unsigned indexBits = DataLayout(module).getTypeSizeInBits(IndexType::get(context));
    auto pointer = LLVM::LLVMPointerType::get(context);
    SmallVector<sec::StaticGlobalOp> globals;
    module.walk([&](sec::StaticGlobalOp op) { globals.push_back(op); });
    llvm::StringSet<> constants;
    llvm::StringSet<> placed;
    module.walk([&](sec::PlaceStaticOp op) { placed.insert(op.getGlobal()); });
    for (sec::StaticGlobalOp global : globals) {
      // sec-lower-references turned every Place it can represent into an
      // address. A static that still has one is rejected, never erased
      // (MD-116 § 7(6)).
      if (placed.contains(global.getSymName())) {
        global.emitError() << "the Sec MLIR -> LLVM track does not lower "
                              "reference-dependent static storage yet";
        return signalPassFailure();
      }
      // An aggregate of plain data keeps its declaration, loads and stores for
      // sec-lower-tagged-values, which selects its physical type (layout.md
      // §§ 11-13); a load of an immutable one is marked so an element read
      // addresses the element instead of copying the whole table.
      if (isPlainStaticAggregate(global.getType()) && isStaticAggregate(global.getType())) {
        if (!global.getIsMutable())
          constants.insert(global.getSymName());
        continue;
      }
      Type type = resolvedStaticType(global.getType(), indexBits);
      if (!type) {
        global.emitError() << "the Sec MLIR -> LLVM track does not lower static "
                              "storage of "
                           << global.getType() << " yet";
        return signalPassFailure();
      }
      StringRef initial = global.getInitial();
      OpBuilder builder(global);
      Attribute initialValue;
      if (auto floatType = dyn_cast<FloatType>(type)) {
        // The canonical bit pattern, never a reparsed lexeme (P20 § 76).
        StringRef digits = initial;
        digits.consume_front("bits:");
        APInt bits(floatType.getWidth(), digits, 10);
        initialValue = builder.getFloatAttr(type, APFloat(floatType.getFloatSemantics(), bits));
      } else {
        unsigned width = cast<IntegerType>(type).getWidth();
        APInt value = initial == "true"    ? APInt(1, 1)
                      : initial == "false" ? APInt(1, 0)
                                           : APInt(width, initial, 10);
        initialValue = builder.getIntegerAttr(type, value);
      }
      builder.create<LLVM::GlobalOp>(global.getLoc(), type, !global.getIsMutable(),
                                     sec::staticLinkage(global), global.getSymName(), initialValue);
      global.erase();
    }
    SmallVector<Operation *> accesses;
    module.walk([&](Operation *op) {
      if (isa<sec::StaticLoadOp, sec::StaticStoreOp>(op))
        accesses.push_back(op);
    });
    for (Operation *op : accesses) {
      OpBuilder builder(op);
      Type accessed = isa<sec::StaticLoadOp>(op) ? op->getResult(0).getType() : op->getOperand(0).getType();
      if (isStaticAggregate(accessed)) {
        if (auto load = dyn_cast<sec::StaticLoadOp>(op); load && constants.contains(load.getGlobal()))
          load->setAttr("sec.static_constant", builder.getUnitAttr());
        continue;
      }
      if (auto load = dyn_cast<sec::StaticLoadOp>(op)) {
        Value address = builder.create<LLVM::AddressOfOp>(load.getLoc(), pointer, load.getGlobal());
        Value value = builder.create<LLVM::LoadOp>(load.getLoc(), load.getResult().getType(), address);
        load.getResult().replaceAllUsesWith(value);
      } else {
        auto store = cast<sec::StaticStoreOp>(op);
        Value address = builder.create<LLVM::AddressOfOp>(store.getLoc(), pointer, store.getGlobal());
        builder.create<LLVM::StoreOp>(store.getLoc(), store.getValue(), address);
      }
      op->erase();
    }
  }
};

struct FinalizeForLLVMPass
    : sec::impl::SecFinalizeForLLVMBase<FinalizeForLLVMPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    // The address of a static named through a Place (sec-lower-references).
    SmallVector<sec::LoweredStaticAddressOp> addresses;
    module.walk([&](sec::LoweredStaticAddressOp op) { addresses.push_back(op); });
    for (sec::LoweredStaticAddressOp op : addresses) {
      Value address = OpBuilder(op).create<LLVM::AddressOfOp>(op.getLoc(), op.getAddress().getType(), op.getGlobalAttr());
      op.getAddress().replaceAllUsesWith(address);
      op.erase();
    }
    bool failed = false;
    auto reject = [&](Operation *operation, const Twine &what) {
      operation->emitError() << "the Sec MLIR -> LLVM track does not "
                                "lower "
                             << what << " yet";
      failed = true;
    };
    module.walk([&](Operation *operation) {
      if (isa<sec::SecDialect>(operation->getDialect())) {
        reject(operation, "'" + operation->getName().getStringRef() + "'");
        return;
      }
      for (Type type : operation->getResultTypes())
        if (isSecType(type)) {
          std::string text;
          llvm::raw_string_ostream(text) << type;
          reject(operation, "values of type " + text);
          return;
        }
      for (Region &region : operation->getRegions())
        for (Block &block : region)
          for (BlockArgument argument : block.getArguments())
            if (isSecType(argument.getType())) {
              std::string text;
              llvm::raw_string_ostream(text) << argument.getType();
              reject(operation, "values of type " + text);
              return;
            }
      if (auto function = dyn_cast<FunctionOpInterface>(operation))
        if (isSecType(function.getFunctionType())) {
          reject(operation, "this function signature");
          return;
        }
    });
    if (failed)
      return signalPassFailure();

    MLIRContext *context = module.getContext();
    // The selected processor is a physical requirement, not a call-ABI
    // decision. Keep it as Sec metadata until this final boundary, then give
    // LLVM every definition's requirement for cross-unit inlining and LTO.
    // Rules: platform_model.md §§ 6, 8-9; inline_assembly.md §§ 110-117;
    // sec_mlir_dialect_v20.md § 1, processor metadata.
    SmallVector<Attribute> processor;
    for (auto [source, target] : {
             std::pair{"sec.processor_cpu", "target-cpu"},
             std::pair{"sec.processor_features", "target-features"},
             std::pair{"sec.processor_tune", "tune-cpu"}}) {
      if (Attribute attribute = module->getAttr(source)) {
        auto value = dyn_cast<StringAttr>(attribute);
        if (!value || value.getValue().empty()) {
          module.emitError() << source << " must be a nonempty selected processor string";
          return signalPassFailure();
        }
        processor.push_back(ArrayAttr::get(context, {StringAttr::get(context, target), value}));
      }
    }
    if (auto triple = module->getAttrOfType<StringAttr>("sec.target_triple"))
      module->setAttr(LLVM::LLVMDialect::getTargetTripleAttrName(), triple);
    // LLVM folds constant addresses with the module's data layout; without
    // the target's it would use its own default offsets (layout.md § 47.5).
    if (auto layout = module->getAttrOfType<StringAttr>("sec.target_data_layout"))
      module->setAttr(LLVM::LLVMDialect::getDataLayoutAttrName(), layout);
    // The LLVM module keeps the Sec module identity as its ModuleID and
    // source_filename, so each object of a multi-module program names the
    // module it was compiled from (compiler_pipeline.md § 86).
    if (auto identity = module->getAttrOfType<StringAttr>("sec.module_id"))
      if (!module.getSymName())
        module.setSymName(identity.getValue());
    auto stripped = [](Operation *operation) {
      SmallVector<StringAttr> names;
      for (NamedAttribute attribute : operation->getDiscardableAttrs())
        if (attribute.getName().strref().starts_with("sec."))
          names.push_back(attribute.getName());
      for (StringAttr name : names)
        operation->removeDiscardableAttr(name);
    };
    auto strippedDictionary = [&](DictionaryAttr dictionary) {
      SmallVector<NamedAttribute> kept;
      for (NamedAttribute attribute : dictionary)
        if (!attribute.getName().strref().starts_with("sec."))
          kept.push_back(attribute);
      return DictionaryAttr::get(context, kept);
    };
    auto attachProcessor = [&](Operation *function, StringRef attribute) {
      if (processor.empty())
        return;
      SmallVector<Attribute> attributes;
      if (auto existing = function->getAttrOfType<ArrayAttr>(attribute))
        llvm::append_range(attributes, existing);
      llvm::append_range(attributes, processor);
      function->setAttr(attribute, ArrayAttr::get(context, attributes));
    };
    module.walk([&](Operation *operation) {
      stripped(operation);
      // Entry wrappers and generated helpers may already be LLVM functions.
      if (auto function = dyn_cast<LLVM::LLVMFuncOp>(operation))
        if (!function.isExternal())
          attachProcessor(function, "passthrough");
      if (auto function = dyn_cast<func::FuncOp>(operation)) {
        if (!function.isExternal())
          attachProcessor(function, "llvm.passthrough");
        // A private definition is local to this module's object, such as a
        // specialization every demanding module instantiates; internal
        // linkage keeps equal copies in different objects from colliding
        // (linking.md §§ 15, 23-24).
        if (function.isPrivate() && !function.isExternal())
          function->setAttr("llvm.linkage",
                            LLVM::LinkageAttr::get(context,
                                                   LLVM::Linkage::Internal));
        for (unsigned index = 0; index < function.getNumArguments(); ++index)
          if (DictionaryAttr attributes = function.getArgAttrDict(index))
            function.setArgAttrs(index, strippedDictionary(attributes));
        for (unsigned index = 0; index < function.getNumResults(); ++index)
          if (DictionaryAttr attributes = function.getResultAttrDict(index))
            function.setResultAttrs(index, strippedDictionary(attributes));
      }
    });
  }
};

} // namespace

namespace {
// An empty entry lowers a module without a program entry (library or
// firmware targets are not supported by the basic path yet).
struct LowerToLLVMOptions : public PassPipelineOptions<LowerToLLVMOptions> {
  Option<std::string> entry{*this, "entry",
                            llvm::cl::desc("Sec function identity of the "
                                           "command entry; empty for none"),
                            llvm::cl::init("main::main()")};
  // testing.md § 32: a test artifact's entry is the generated harness.
  Option<bool> testHarness{*this, "test-harness",
                           llvm::cl::desc("Generate the static test harness "
                                          "instead of a command entry"),
                           llvm::cl::init(false)};
  // testing.md §§ 26.3, 32: one harness for a multi-module test plan.
  Option<std::string> testRunner{*this, "test-runner",
                                 llvm::cl::desc("Lower the test entries to this "
                                                "runner function instead of main"),
                                 llvm::cl::init("")};
  Option<std::string> testRunners{*this, "test-runners",
                                  llvm::cl::desc("Comma-separated runner functions "
                                                 "main calls after its own entries"),
                                  llvm::cl::init("")};
  Option<int64_t> testCount{*this, "test-count",
                            llvm::cl::desc("Tests the whole run reports; -1 "
                                           "counts this module's entries"),
                            llvm::cl::init(-1)};
};
} // namespace

void sec::registerSecToLLVMPipelines() {
  static PassPipelineRegistration<LowerToLLVMOptions> pipeline(
      "sec-lower-to-llvm",
      "Lower verified Sec MLIR through standard MLIR to the LLVM dialect",
      [](OpPassManager &manager, const LowerToLLVMOptions &options) {
        // testing.md § 36: test events become ordinary sink calls first.
        if (options.testHarness)
          manager.addPass(sec::createSecOutlineTestEvents());
        // atomics.md § 47: atomic objects become their element.
        manager.addPass(sec::createSecLowerAtomics());
        // MD-143: constant BuildInfo projections fold before the entry gate.
        manager.addPass(sec::createSecExpandCVariadics());
        manager.addPass(sec::createSecFoldStructProjections());
        // package22 § 25: verified contract markers become ordinary values.
        manager.addPass(sec::createSecLowerNamedContractPredicates());
        // P17 §§ 38-44, 99-102: cleanup registrations become flags, defers
        // inlined bodies and owned values explicit destroy operations.
        manager.addPass(sec::createSecLowerCleanups());
        manager.addPass(sec::createSecCheckLoweringSupport());
        // The type conversions visit reachable blocks only; the join of a
        // match or if expression whose arms all leave has no predecessor.
        manager.addPass(sec::createSecEraseUnreachableBlocks());
        // temporal.md § 3: _now reads become calls of the clock helper.
        manager.addPass(sec::createSecLowerClock());
        // layout.md §§ 14(3a), 17(6)-(8): bit-backed enums and detached
        // registers become their storage.
        manager.addPass(sec::createSecLowerRegisters());
        // P17 §§ 19-27: destruction plans become one function each. A custom
        // free borrows the value, so the borrow is lowered below.
        manager.addPass(sec::createSecLowerDestruction());
        // P26 §§ 13-25: proven references and slices become addresses and
        // {data, len} values at the recorded offsets and strides.
        manager.addPass(sec::createSecLowerReferences());
        // P29: calls through a view read the code address from its table.
        manager.addPass(sec::createSecLowerInterfaceDispatch());
        // P24-48: owning arrays become descriptors and raw element accesses
        // while their layout records still name the semantic types.
        manager.addPass(sec::createSecLowerDynamicArrays());
        // P24-46: schema-20 Places become sec.repr operations while the
        // types are still semantic (a no-op below schema 20); each names its
        // record by id, the type passes carry the types and the tagged pass
        // turns them into byte addresses.
        manager.addPass(sec::createSecLowerValueRepresentationsPass());
        manager.addPass(sec::createSecLowerTrivialCorePass());
        manager.addPass(sec::createSecResolveScalarLayoutPass());
        manager.addPass(sec::createSecLowerIntegerEnums());
        manager.addPass(sec::createSecLowerFloats());
        // package21 § 31: exact decimal operations first, then the carrier.
        manager.addPass(sec::createSecLowerDecimalCore());
        manager.addPass(sec::createSecLowerDecimals());
        manager.addPass(sec::createSecLowerTrivialCorePass());
        manager.addPass(sec::createSecLowerCheckedIntegersPass());
        manager.addPass(sec::createSecLowerUnitDimensions());
        manager.addPass(sec::createSecLowerStaticStorage());
        manager.addPass(sec::createSecLowerFailureEndpoints());
        if (options.testHarness)
          manager.addPass(sec::createSecLowerTestHarness(sec::SecLowerTestHarnessOptions{
              options.testRunner.getValue(), options.testRunners.getValue(),
              options.testCount.getValue()}));
        else if (!options.entry.getValue().empty())
          manager.addPass(sec::createSecLowerCommandEntry(
              sec::SecLowerCommandEntryOptions{options.entry.getValue()}));
        manager.addPass(sec::createSecLowerStrings());
        manager.addPass(sec::createSecLowerTaggedValues());
        manager.addPass(sec::createSecPruneProvenBranches());
        // P25 §§ 33-44: every value has its physical type now, so the call
        // plans of schema 21 decide how it crosses each call (a no-op below).
        manager.addPass(sec::createSecLowerCallABI());
        manager.addPass(sec::createSecVerifyABILowering());
        manager.addPass(sec::createSecLowerABITransport());
        manager.addPass(sec::createSecBindForeignSymbols());
        manager.addPass(sec::createSecLowerInterfaceTables());
        manager.addPass(sec::createSecFinalizeForLLVM());
        manager.addPass(createArithToLLVMConversionPass());
        manager.addPass(createConvertControlFlowToLLVMPass());
        manager.addPass(createFinalizeMemRefToLLVMConversionPass());
        manager.addPass(createConvertFuncToLLVMPass());
        manager.addPass(sec::createSecAttachCallTransport());
        manager.addPass(sec::createSecDropUnusedHelpers());
        manager.addPass(sec::createSecHideModuleSymbols());
        manager.addPass(createReconcileUnrealizedCastsPass());
        manager.addPass(sec::createSecLowerAggregateMemory());
        // Dialect v25 § 17: exact f80 and f128 constants in the text form.
        manager.addPass(sec::createSecKeepWideFloatConstants());
      });
  (void)pipeline;
}
