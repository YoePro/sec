#include "sec/Dialect/Sec/SecOps.h"
#include "OperationContracts.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include <string>
#include <utility>

using namespace mlir;
using namespace sec;
using namespace sec::detail;

namespace {
// requireSliceSchema gates every P16 operation, including scalar-only range
// checks whose operand types alone cannot expose an obsolete module schema.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 87.
LogicalResult requireSliceSchema(Operation *op) {
  auto module = op->getParentOfType<ModuleOp>();
  auto version = module
      ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 12)
    return op->emitOpError("slice operations require schema 12");
  return success();
}

// isCountType admits uint and its P6-resolved target-width unsigned carrier,
// never a signed result or an integer chosen from the element's width.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 47-49,112.
bool isCountType(Operation *op, Type type) {
  if (isa<UIntType>(type))
    return true;
  auto integer = dyn_cast<IntegerType>(type);
  auto module = op->getParentOfType<ModuleOp>();
  if (!integer || !integer.isUnsigned() || !module)
    return false;
  auto width = DataLayout(module).getTypeSizeInBits(
      IndexType::get(op->getContext()));
  return !width.isScalable() && integer.getWidth() == width.getFixedValue();
}

// canonicalNonnegative retains exact decimal provenance without a host-sized
// parse, sign, leading zero or precision cap.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v12.md — section 6.
bool canonicalNonnegative(StringRef value) {
  return !value.empty() && (value.size() == 1 || value.front() != '0') &&
         llvm::all_of(value, [](char c) { return c >= '0' && c <= '9'; });
}

// verifySliceProvenance validates optional symbolic/exact range metadata;
// dominance, origin binding and lifetime flow remain whole-function checks.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 25-30,91;
// rules/mlir/dialect-versions/sec_mlir_dialect_v12.md — section 6.
LogicalResult verifySliceProvenance(Operation *op) {
  StringAttr start, end;
  for (StringRef key : {"sec.slice_static_start", "sec.slice_static_end_exclusive"}) {
    if (auto value = op->getAttr(key)) {
      auto text = dyn_cast<StringAttr>(value);
      if (!text || !canonicalNonnegative(text.getValue()))
        return op->emitOpError("static slice bounds must be canonical non-negative decimal strings");
      (key == "sec.slice_static_start" ? start : end) = text;
    }
  }
  if (start && end) {
    StringRef a = start.getValue(), b = end.getValue();
    if (a.size() > b.size() || (a.size() == b.size() && a > b))
      return op->emitOpError("static slice start exceeds its exclusive end");
  }
  if (auto value = op->getAttr("sec.slice_range_id")) {
    auto id = dyn_cast<IntegerAttr>(value);
    if (!id || !id.getType().isInteger(32) || id.getValue().isZero())
      return op->emitOpError("slice_range_id must be a non-zero i32");
  }
  return success();
}

// sliceElement identifies bounded references only; arrays, raw pointers and
// direct element references cannot acquire slice operations implicitly.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 31-32,88-90.
Type sliceElement(Type type) {
  if (auto shared = dyn_cast<SliceType>(type)) return shared.getElementType();
  if (auto mut = dyn_cast<SliceMutType>(type)) return mut.getElementType();
  return {};
}

// boundedSource accepts every bounded view whose holder operations are
// shared with slices: slices and the MD-126 StringView.
bool boundedSource(Type type) { return sliceElement(type) || isa<StringViewType>(type); }

// stringPlace recognizes a Place whose referent is a string.
bool stringPlace(Type type) {
  auto place = dyn_cast<PlaceType>(type);
  return place && isa<StringType>(place.getElementType());
}

// verifyRange preserves the original present endpoint carriers/signedness and
// exact uint outputs. This validates the operation, not Sema's range proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 35,78-80,92-93.
template <typename Op> LogicalResult verifyRange(Op op) {
  if (failed(requireSliceSchema(op)) || failed(verifySliceProvenance(op)))
    return failure();
  if (!isCountType(op, op.getSourceLength().getType()) ||
      op.getStart().getType() != op.getSourceLength().getType() ||
      op.getLength().getType() != op.getSourceLength().getType())
    return op.emitOpError("source length and normalized outputs must have the same uint count type");
  if (op.getBounds().size() != unsigned(op.getStartPresent()) + unsigned(op.getEndPresent()))
    return op.emitOpError("bound presence must match the original endpoint operands");
  unsigned next = 0;
  for (auto [present, signedValue] : {std::pair{op.getStartPresent(), op.getStartSigned()}, std::pair{op.getEndPresent(), op.getEndSigned()}}) {
    if (!present) {
      if (signedValue)
        return op.emitOpError("an omitted endpoint has no signedness");
      continue;
    }
    Type type = semanticIntegerCarrier(op.getBounds()[next++].getType());
    if (!isBuiltinIntegerSemanticType(type) || isSignedIntegerSemanticType(type) != signedValue)
      return op.emitOpError("endpoint signedness must match its original semantic integer type");
  }
  return success();
}

// canonicalRangeError retains the P11 enum identity, declared cases and values,
// preserving P16's precedence classes without a parallel BoundsError type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 18-19,93.
bool canonicalRangeError(Type type) {
  auto error = dyn_cast<EnumType>(type);
  if (!error || error.getIdentity().getValue() != "core::RangeError" || error.getCases().size() != 3)
    return false;
  const char *names[] = {"InvalidRange", "StartAfterEnd", "OutOfBounds"};
  for (auto [i, attr] : llvm::enumerate(error.getCases())) {
    auto entry = dyn_cast<EnumCaseAttr>(attr);
    if (!entry || entry.getOrdinal() != i || entry.getName().getValue() != names[i] || entry.getValue().getValue() != std::to_string(i))
      return false;
  }
  return true;
}

// verifyBorrow checks the contiguous source boundary, element/authority and
// canonical P15 identities. Actual narrowing/guard/lifetime relations are P43.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 91,94-97.
template <typename Op>
LogicalResult verifyBorrow(Op op, bool mutableResult, bool reborrow) {
  if (failed(requireSliceSchema(op)) || failed(verifyReferenceMetadata(op)) ||
      failed(verifySliceProvenance(op)))
    return failure();
  Type element;
  bool writable;
  if (reborrow && isa<StringViewType>(op.getSource().getType())) {
    // MD-126: a view of a view narrows the same UTF-8 origin.
    if (!op.getSourceBorrow() || *op.getSourceBorrow() == 0 || *op.getSourceBorrow() == op.getBorrowId())
      return op.emitOpError("reborrow requires a distinct non-zero source_borrow");
    if (mutableResult || !isa<StringViewType>(op.getSlice().getType()))
      return op.emitOpError("a StringView reborrow must produce a shared StringView");
    if (!isCountType(op, op.getStart().getType()) || op.getStart().getType() != op.getLength().getType())
      return op.emitOpError("normalized start and length must have the same uint count type");
    return success();
  }
  if (reborrow) {
    element = sliceElement(op.getSource().getType());
    writable = isa<SliceMutType>(op.getSource().getType());
    if (!element)
      return op.emitOpError("reborrow source must be a bounded slice");
    if (!op.getSourceBorrow() || *op.getSourceBorrow() == 0 || *op.getSourceBorrow() == op.getBorrowId())
      return op.emitOpError("reborrow requires a distinct non-zero source_borrow");
  } else {
    auto place = dyn_cast<PlaceType>(op.getSource().getType());
    // A named array has the elements of the array it names
    // (rules/types/types.md § 22.1).
    Type viewed = place ? place.getElementType() : Type{};
    while (auto named = dyn_cast_or_null<NamedType>(viewed))
      viewed = named.getBase();
    auto array = dyn_cast_or_null<ArrayType>(viewed);
    // P18 section 101: an owning dynamic-array Place is a contiguous source
    // from schema 14; its range length is the runtime length.
    auto dynamic = place ? dyn_cast<DynamicArrayType>(place.getElementType()) : DynamicArrayType{};
    if (dynamic) {
      auto module = op->template getParentOfType<ModuleOp>();
      auto version = module ? module->template getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
      if (!version || version.getInt() < 14)
        return op.emitOpError("a dynamic-array slice source requires schema 14");
    }
    if (!array && !dynamic)
      return op.emitOpError("slice borrow source must be a fixed-array or dynamic-array Place");
    element = array ? array.getElementType() : dynamic.getElementType();
    writable = place.getAuthority().getValue() == "rw";
    // A fixed-array Place may itself be rooted in a P15 reference. Preserve
    // that granting borrow rather than dropping it at the slice boundary.
    // Rules: rules/compiler/semantic_ir.md — section 126.7;
    // rules/mlir/packages/sec-mlir-dialect_package16.md — sections 44,91,94-95.
    if (op.getSourceBorrow() && (*op.getSourceBorrow() == 0 ||
                                *op.getSourceBorrow() == op.getBorrowId()))
      return op.emitOpError("a granting source_borrow must be distinct and non-zero");
  }
  Type result = op.getSlice().getType();
  if (sliceElement(result) != element ||
      isa<SliceMutType>(result) != mutableResult || (mutableResult && !writable))
    return op.emitOpError("slice borrow must preserve element type and cannot increase authority");
  if (!isCountType(op, op.getStart().getType()) || op.getStart().getType() != op.getLength().getType())
    return op.emitOpError("normalized start and length must have the same uint count type");
  return success();
}

// verifyTransfer preserves the bounded value's type/authority and P15 borrow
// identity; copying elements or manufacturing mutable copies is not admitted.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 98-99.
template <typename Op> LogicalResult verifyTransfer(Op op, bool mut) {
  if (failed(requireSliceSchema(op)) || failed(verifyReferenceMetadata(op)) ||
      failed(verifySliceProvenance(op)))
    return failure();
  Type source = op.getSource().getType();
  if (!boundedSource(source) || isa<SliceMutType>(source) != mut || op.getSlice().getType() != source)
    return op.emitOpError("holder transfer requires matching slice type and authority");
  // MD-084 section 3(3): omission means the unchanged borrow_id for a
  // copy/move, while an explicit source identity must still agree.
  if (op.getSourceBorrow() && *op.getSourceBorrow() != op.getBorrowId())
    return op.emitOpError("holder transfer must preserve source_borrow");
  return success();
}

// verifyIndex keeps an original signed/unsigned integer beside its slice
// source; no element width or target count conversion narrows that index.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 52,102-103.
template <typename Op> LogicalResult verifyIndex(Op op) {
  if (failed(requireSliceSchema(op)) || failed(verifySliceProvenance(op)))
    return failure();
  if (!sliceElement(op.getSource().getType()))
    return op.emitOpError("index source must be a bounded slice");
  Type index = semanticIntegerCarrier(op.getIndex().getType());
  if (!isBuiltinIntegerSemanticType(index) || op.getIndexSigned() != isSignedIntegerSemanticType(index))
    return op.emitOpError("index_signed must match the original semantic integer type");
  return success();
}
} // namespace

// Verify proven versus checked normalization using the same local contract.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 92-93.
LogicalResult SliceRangeNormalizeOp::verify() {
  if (failed(verifyRange(*this)))
    return failure();
  if (!isOneOf(getProofKind(), {"constant", "range", "branch", "contract", "analysis", "source-open-bound"}))
    return emitOpError("range normalization requires a resolved proof_kind");
  if (getProofKind() == "source-open-bound" && (getStartPresent() || getEndPresent()))
    return emitOpError("source-open-bound proof requires both endpoints omitted");
  return success();
}
// Checked normalization is total and cannot carry an assumed safe proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 93.
LogicalResult SliceRangeCheckOp::verify() {
  if (failed(verifyRange(*this)))
    return failure();
  if ((*this)->getAttr("proof_kind"))
    return emitOpError("checked range cannot carry an assumed proof_kind");
  if (!canonicalRangeError(getError().getType()))
    return emitOpError("checked range requires canonical core::RangeError");
  return success();
}
// Require a compatible fixed-array Place and shared bounded result.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 94.
LogicalResult SliceBorrowSharedOp::verify() {
  return verifyBorrow(*this, false, false);
}
// Require a writable fixed-array Place and exclusive bounded result.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 95.
LogicalResult SliceBorrowMutOp::verify() {
  return verifyBorrow(*this, true, false);
}
// Shared reborrow cannot change elements or increase source authority.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 96.
LogicalResult SliceReborrowSharedOp::verify() {
  return verifyBorrow(*this, false, true);
}
// Exclusive reborrow requires an already exclusive source.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 97.
LogicalResult SliceReborrowMutOp::verify() {
  return verifyBorrow(*this, true, true);
}
// Shared holder copying has no element ownership operation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 98.
LogicalResult SliceCopySharedOp::verify() {
  return verifyTransfer(*this, false);
}
// An exclusive holder transfers only with its existing type/borrow identity.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 99.
LogicalResult SliceMoveMutOp::verify() {
  return verifyTransfer(*this, true);
}
// The only slice length observation is uint, before or after P6 resolution.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — sections 100-101,112.
LogicalResult SliceLenOp::verify() {
  if (failed(requireSliceSchema(*this)) || failed(verifySliceProvenance(*this)))
    return failure();
  if (!boundedSource(getSource().getType()) || !isCountType(*this, getLength().getType()))
    return emitOpError("slice length requires a bounded slice and uint count result");
  return success();
}
// sec_mlir_dialect_v25.md section 16: the pointer has the element type.
LogicalResult SliceDataPtrOp::verify() {
  if (failed(requireSliceSchema(*this)) || failed(verifySliceProvenance(*this)))
    return failure();
  auto module = getOperation()->getParentOfType<ModuleOp>();
  if (module->getAttrOfType<IntegerAttr>("sec.dialect_version").getInt() < 25)
    return emitOpError("requires schema 25");
  Type element;
  if (auto shared = dyn_cast<SliceType>(getSource().getType()))
    element = shared.getElementType();
  else if (auto exclusive = dyn_cast<SliceMutType>(getSource().getType()))
    element = exclusive.getElementType();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  if (!element || !pointer || pointer.getElementType() != element)
    return emitOpError("takes a slice and produces a !sec.raw_ptr to its element type");
  return success();
}
// collections.md section 7.9 (v12 section 25A): Fill writes through a
// mutable slice only; the value has the element type and is copied trivially.
LogicalResult SliceFillOp::verify() {
  if (failed(requireSliceSchema(*this)) || failed(verifySliceProvenance(*this)))
    return failure();
  auto slice = dyn_cast<SliceMutType>(getSource().getType());
  if (!slice)
    return emitOpError("fill requires a mutable slice");
  if (getValue().getType() != slice.getElementType())
    return emitOpError("fill value must have the slice element type");
  return success();
}
// MD-126: a StringView over a string Place, shared only.
// Rules: rules/collections/collections.md 7.10; rules/memory/borrowing.md 5.5.
LogicalResult StringViewBorrowOp::verify() {
  if (failed(requireSliceSchema(*this)) || failed(verifyReferenceMetadata(*this)) ||
      failed(verifySliceProvenance(*this)))
    return failure();
  if (!stringPlace(getSource().getType()))
    return emitOpError("string view source must be a string Place");
  if (getSourceBorrow() && (*getSourceBorrow() == 0 || *getSourceBorrow() == getBorrowId()))
    return emitOpError("a granting source_borrow must be distinct and non-zero");
  if (!isa<StringViewType>(getSlice().getType()))
    return emitOpError("string view borrow must produce !sec.string_view");
  if (!isCountType(*this, getStart().getType()) || getStart().getType() != getLength().getType())
    return emitOpError("normalized start and length must have the same uint count type");
  return success();
}
// MD-126: the byte count of a view is a uint observation.
LogicalResult StringViewByteLenOp::verify() {
  if (failed(requireSliceSchema(*this)))
    return failure();
  if (!isa<StringViewType>(getView().getType()) || !isCountType(*this, getLength().getType()))
    return emitOpError("byte_len requires a StringView and uint count result");
  return success();
}
// The text of a view may not outlive the view's borrow, so only the string
// observations and a materialization of the same evaluation read it.
// Rules: rules/library/core-library.md 5.8; rules/memory/borrowing.md 5.5.
LogicalResult StringViewTextOp::verify() {
  if (failed(requireSliceSchema(*this)))
    return failure();
  if (!isa<StringViewType>(getView().getType()) || !isa<StringType>(getText().getType()))
    return emitOpError("text requires a StringView and a !sec.string result");
  for (Operation *user : getText().getUsers())
    if (!isa<StringByteAtOp, StringDecodeNextOp, StringStartsWithOp, StringMaterializeOp>(user))
      return emitOpError("the text of a view may only feed a string observation or materialization");
  return success();
}
// MD-126: rune-by-value traversal over a view with a count-typed cursor.
// Rules: rules/control-flow/flowcontrol_for.md 19.
LogicalResult StringViewDecodeNextOp::verify() {
  if (failed(requireSliceSchema(*this)))
    return failure();
  if (!isa<StringViewType>(getView().getType()) || !isa<RuneType>(getValue().getType()) ||
      !isCountType(*this, getCursor().getType()) || getNext().getType() != getCursor().getType())
    return emitOpError("decode_next requires a StringView, a uint cursor and a rune result");
  return success();
}
// MD-126: the rune count observes a string Place without reading its value.
// P23 phase A: it also counts the scalars of a string value (string.Len),
// which needs no P16 Place and therefore no slice schema.
// Rules: rules/compiler/semantic_ir.md 17(9);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 10-11.
LogicalResult StringRuneLenOp::verify() {
  if (isa<StringType>(getSource().getType())) {
    if (!isCountType(*this, getLength().getType()))
      return emitOpError("rune length of a string value requires a uint count result");
    return success();
  }
  if (failed(requireSliceSchema(*this)))
    return failure();
  if (!stringPlace(getSource().getType()) || !isCountType(*this, getLength().getType()))
    return emitOpError("rune length requires a string Place and uint count result");
  return success();
}
// P23 § 5 (MD-058): value.SizeOf counts UTF-8 payload bytes as uint.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 10.
LogicalResult StringByteLenOp::verify() {
  if (!isa<StringType>(getSource().getType()) || !isCountType(*this, getLength().getType()))
    return emitOpError("byte length requires a !sec.string value and uint count result");
  return success();
}
// Schema 19 § 8: both bounds are uint byte offsets.
LogicalResult StringSubrangeUncheckedOp::verify() {
  if (!isa<StringType>(getSource().getType()) || !isa<StringType>(getResult().getType()))
    return emitOpError("string subrange requires a !sec.string value and result");
  if (!isCountType(*this, getStart().getType()) || !isCountType(*this, getEnd().getType()))
    return emitOpError("string subrange requires uint byte offsets");
  return success();
}
// P23 § 12: both operands are string values; the result is i1.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12.
LogicalResult StringEqualsOp::verify() {
  if (!isa<StringType>(getLeft().getType()) || !isa<StringType>(getRight().getType()))
    return emitOpError("string equality requires two !sec.string values");
  return success();
}
// Ordinal order returns the signed int sign (P23 § 12).
LogicalResult StringCompareOp::verify() {
  if (!isa<StringType>(getLeft().getType()) || !isa<StringType>(getRight().getType()))
    return emitOpError("string comparison requires two !sec.string values");
  Type result = getResult().getType();
  auto integer = dyn_cast<IntegerType>(result);
  if (!isa<IntType>(result) && !(integer && integer.isSigned()))
    return emitOpError("string comparison must return a signed int");
  return success();
}
namespace {
// The byte-content tests read two string values (P23 § 13).
LogicalResult verifyStringNeedle(Operation *op, Value source, Value needle) {
  if (!isa<StringType>(source.getType()) || !isa<StringType>(needle.getType()))
    return op->emitOpError("requires two !sec.string values");
  return success();
}
} // namespace
LogicalResult StringStartsWithOp::verify() {
  return verifyStringNeedle(*this, getSource(), getNeedle());
}
LogicalResult StringEndsWithOp::verify() {
  return verifyStringNeedle(*this, getSource(), getNeedle());
}
LogicalResult StringContainsOp::verify() {
  return verifyStringNeedle(*this, getSource(), getNeedle());
}
// The rune-position searches take a uint start and yield a uint rune index
// (P23 §§ 13-14).
LogicalResult StringIndexOfOp::verify() {
  if (failed(verifyStringNeedle(*this, getSource(), getNeedle())))
    return failure();
  if (!isCountType(*this, getStart().getType()) || !isCountType(*this, getIndex().getType()))
    return emitOpError("requires a uint start and a uint rune index result");
  return success();
}
LogicalResult StringLastIndexOfOp::verify() {
  if (failed(verifyStringNeedle(*this, getSource(), getNeedle())))
    return failure();
  if (!isCountType(*this, getIndex().getType()))
    return emitOpError("requires a uint rune index result");
  return success();
}
// The payload reads take a string value and a uint byte offset and yield a
// next offset of the same type; byte_at yields ui8 or !sec.char and
// decode_next !sec.rune, or its resolved ui32 carrier after scalar layout
// (core-library.md § 5.3; P23 §§ 5, 10-11).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
namespace {
LogicalResult verifyPayloadRead(Operation *op, Value source, Value offset, Value next) {
  if (!isa<StringType>(source.getType()))
    return op->emitOpError("requires a !sec.string source");
  if (!isCountType(op, offset.getType()) || next.getType() != offset.getType())
    return op->emitOpError("requires a uint byte offset and a next offset of the same type");
  return success();
}
} // namespace
LogicalResult StringByteAtOp::verify() {
  if (failed(verifyPayloadRead(*this, getSource(), getOffset(), getNext())))
    return failure();
  auto integer = dyn_cast<IntegerType>(getValue().getType());
  if (!isa<CharType>(getValue().getType()) && !(integer && integer.getWidth() == 8 && integer.isUnsigned()))
    return emitOpError("byte_at must yield ui8 or !sec.char");
  return success();
}
LogicalResult StringDecodeNextOp::verify() {
  if (failed(verifyPayloadRead(*this, getSource(), getOffset(), getNext())))
    return failure();
  // Scalar layout resolution leaves the rune's ui32 carrier.
  auto integer = dyn_cast<IntegerType>(getValue().getType());
  if (!isa<RuneType>(getValue().getType()) && !(integer && integer.getWidth() == 32 && integer.isUnsigned()))
    return emitOpError("decode_next must yield !sec.rune");
  return success();
}
// isFormattedScalar admits the carriers a compiler-known ToString formats
// directly into a materialization: bool, integers, floats, decimals, char,
// rune and string, also behind named identities, and char or rune sequences
// (fixed arrays, slices and owning dynamic arrays); an owning array may also be
// borrowed through its Place, which this operation only reads.
// Rules: rules/foundations/operators.md — § 29.4;
// rules/compiler/compiler_known_members.md — § 8(4).
static bool isFormattedScalar(Type type) {
  if (auto named = dyn_cast<NamedType>(type))
    return isFormattedScalar(named.getBase());
  if (auto place = dyn_cast<PlaceType>(type))
    return isa<DynamicArrayType>(place.getElementType()) && isFormattedScalar(place.getElementType());
  Type element;
  if (auto array = dyn_cast<sec::ArrayType>(type))
    element = array.getElementType();
  else if (auto slice = dyn_cast<SliceType>(type))
    element = slice.getElementType();
  else if (auto slice = dyn_cast<SliceMutType>(type))
    element = slice.getElementType();
  else if (auto owner = dyn_cast<DynamicArrayType>(type))
    element = owner.getElementType();
  // After scalar resolution a char or rune element is its unsigned 8- or
  // 32-bit carrier (layout.md § 20; SecToCore).
  if (element)
    return isa<sec::CharType, sec::RuneType>(element) || element.isUnsignedInteger(8) ||
           element.isUnsignedInteger(32);
  // A decimal keeps its kind after sec-lower-decimals resolves it to the
  // {coefficient, scale} LLVM carrier (layout.md § 19); sec-lower-strings
  // checks the exact carrier shape.
  if (type.getDialect().getNamespace() == "llvm")
    return true;
  return isa<IntegerType, mlir::FloatType, sec::IntType, sec::UIntType, sec::FloatType, sec::DecimalType,
             sec::Decimal128Type, sec::CharType, sec::RuneType, sec::StringType>(type);
}

// isStringSequence admits the borrowed string sequence string.Concat joins: a
// fixed array, slice or owning array, or the Place of an owning one. Lowering
// passes resolve the sequence to its LLVM descriptor first.
// Rules: rules/library/core-library.md — § 5.2A.
static bool isStringSequence(Type type) {
  if (auto place = dyn_cast<PlaceType>(type))
    return isa<DynamicArrayType>(place.getElementType()) && isStringSequence(place.getElementType());
  if (auto array = dyn_cast<sec::ArrayType>(type))
    return isa<StringType>(array.getElementType());
  if (auto slice = dyn_cast<SliceType>(type))
    return isa<StringType>(slice.getElementType());
  if (auto slice = dyn_cast<SliceMutType>(type))
    return isa<StringType>(slice.getElementType());
  if (auto owner = dyn_cast<DynamicArrayType>(type))
    return isa<StringType>(owner.getElementType());
  return type.getDialect().getNamespace() == "llvm";
}

// One concatenation or interpolation materialization: the selected context
// first, one kind per segment with its exact type, a formatter exactly for the
// builtin-formatted segments, and a result shaped by the failure mode.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — sections 19, 21-22, 34;
// rules/corrections/applied/MD-004-MD-039-string-concatenation-try-or-panic-correction-20261031-20261121.md — §§ 2-4.
LogicalResult StringMaterializeOp::verify() {
  if (!isa<AllocContextType>(getContext().getType()))
    return emitOpError("requires the selected !sec.alloc_context as its first operand");
  ArrayAttr kinds = getSegmentKinds();
  if (getSegments().empty() || kinds.size() != getSegments().size())
    return emitOpError("requires one segment kind per segment and at least one segment");
  std::optional<ArrayAttr> formatters = getFormatters();
  if (formatters && formatters->size() != kinds.size())
    return emitOpError("requires one formatters entry per segment");
  for (auto [index, pair] : llvm::enumerate(llvm::zip(kinds, getSegments()))) {
    auto [kind, segment] = pair;
    StringRef name = cast<StringAttr>(kind).getValue();
    StringRef formatter = formatters ? cast<StringAttr>((*formatters)[index]).getValue() : StringRef();
    if ((name == "builtin-formatted") != !formatter.empty())
      return emitOpError("requires a formatter exactly for builtin-formatted segments");
    Type type = segment.getType();
    bool matches = false;
    // Strict UTF-8 decoding is a whole materialization of its own: only its
    // Result can carry InvalidUtf8(offset).
    if (formatter == "CKM-STRING-FROMBYTEARRAY" && (kinds.size() != 1 || getFailure() != "try"))
      return emitOpError("requires the UTF-8 decoding formatter to be the only segment of a \"try\" materialization");
    // string.Concat likewise joins the one sequence it borrows.
    bool joins = formatter == "CKM-STRING-CONCAT";
    if (joins && (kinds.size() != 1 || getFailure() != "try"))
      return emitOpError("requires the Concat formatter to be the only segment of a \"try\" materialization");
    if (name == "builtin-formatted")
      matches = joins ? isStringSequence(type) : isFormattedScalar(type);
    else if (name == "constant-string" || name == "string" || name == "fallible-text" ||
             name == "materialized-string")
      matches = isa<StringType>(type);
    // A char or rune keeps its kind after scalar resolution to its unsigned
    // 8- or 32-bit carrier (layout.md § 20; SecToCore).
    else if (name == "char")
      matches = isa<CharType>(type) || type.isUnsignedInteger(8);
    else if (name == "rune")
      matches = isa<RuneType>(type) || type.isUnsignedInteger(32);
    // The count of a string fill repeats the one text segment before it
    // (compiler_known_members.md § 50(2)).
    else if (name == "repeat-count") {
      if (index != 1 || kinds.size() != 2 || getFailure() != "try" || formatters)
        return emitOpError("requires repeat-count to follow the one text segment of a \"try\" materialization");
      matches = isa<UIntType>(type) || type.isUnsignedInteger();
    } else
      return emitOpError("has unsupported segment kind '") << name << "'";
    if (!matches)
      return emitOpError("segment kind '") << name << "' does not match its operand type " << type;
  }
  Type result = getResult().getType();
  if (getFailure() == "panic") {
    if (!isa<StringType>(result) || !getPanicReason())
      return emitOpError("with failure \"panic\" requires a !sec.string result and a panic_reason");
    return success();
  }
  if (getFailure() == "try") {
    auto carrier = dyn_cast<ResultType>(result);
    auto error = carrier ? dyn_cast<UnionType>(carrier.getErrorType()) : UnionType{};
    if (!carrier || !isa<StringType>(carrier.getSuccessType()) || !error ||
        error.getIdentity().getValue() != "core::StringError" || getPanicReason())
      return emitOpError("with failure \"try\" requires a !sec.result<!sec.string, core::StringError> result and no panic_reason");
    return success();
  }
  return emitOpError("requires failure \"panic\" or \"try\"");
}
// The bounds predicate does not read elements or compute physical addresses.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 102.
LogicalResult SliceIndexInBoundsOp::verify() {
  return verifyIndex(*this);
}
// Element Places preserve exact element type and source read/write authority.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — section 103.
LogicalResult SliceElementPlaceOp::verify() {
  if (failed(verifyIndex(*this)) || failed(verifyReferenceMetadata(*this)) ||
      failed(verifyArrayBoundsMetadata(*this, getBoundsKind(), getBoundsProof())))
    return failure();
  auto place = dyn_cast<PlaceType>(getPlace().getType());
  bool mut = isa<SliceMutType>(getSource().getType());
  if (!place || place.getElementType() != sliceElement(getSource().getType()) ||
      (place.getAuthority().getValue() == "rw") != mut)
    return emitOpError("element Place must preserve slice element type and authority");
  return success();
}
