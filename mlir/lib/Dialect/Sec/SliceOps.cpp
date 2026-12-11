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
    auto array = place ? dyn_cast<ArrayType>(place.getElementType()) : ArrayType{};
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
// P23 § 12: both operands are string values; the result is i1.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12.
LogicalResult StringEqualsOp::verify() {
  if (!isa<StringType>(getLeft().getType()) || !isa<StringType>(getRight().getType()))
    return emitOpError("string equality requires two !sec.string values");
  return success();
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
