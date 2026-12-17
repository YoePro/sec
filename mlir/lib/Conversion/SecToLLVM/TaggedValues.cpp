// Select the native representation of semantic Result and union values whose
// payloads are already resolved scalars, in the final binary track only. A
// value becomes an LLVM literal struct holding the smallest integer tag
// followed by one payload area shared by every variant (layout.md § 15(9)),
// placed with the verified target data layout; bytes outside the active
// payload are undefined and never read, because every projection sits on its
// verified guard edge. Earlier package pipelines keep the nominal types.
//
// Rules:
//   - rules/memory/layout.md — §§ 15(1)–15(9), 16(1)–16(5), 47.5
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback
//   - rules/mlir/sec_mlir_dialect.md — v11.41.4 (error-variant patterns)

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Target/LLVMIR/TypeToLLVM.h"
#include "llvm/IR/DataLayout.h"
#include "llvm/IR/LLVMContext.h"
#include "llvm/ADT/ScopeExit.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERTAGGEDVALUES
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The canonical decimal length of a fixed array type.
std::optional<uint64_t> fixedArrayLength(sec::ArrayType array) {
  uint64_t length = 0;
  if (array.getLength().getValue().getAsInteger(10, length))
    return std::nullopt;
  return length;
}

// The slot type of one resolved scalar payload, or null for a payload this
// slice does not represent (strings, structs, arrays, references, ...).
Type physicalType(Type type);

// The verified target data layout of the module being lowered
// (sec.target_data_layout), set for the duration of one pass run. Tagged
// placement uses the same facts as the canonical layout resolver
// (layout.md § 47.5); without them no tagged layout is selected.
struct TargetFacts {
  llvm::LLVMContext context;
  std::optional<llvm::DataLayout> dataLayout;

  // Size and ABI alignment of a physical (LLVM dialect) type.
  std::optional<std::pair<uint64_t, uint64_t>> sizeAlign(Type type) {
    if (!dataLayout)
      return std::nullopt;
    LLVM::TypeToLLVMIRTranslator translator(context);
    llvm::Type *translated = translator.translateType(type);
    if (!translated)
      return std::nullopt;
    return std::make_pair(
        static_cast<uint64_t>(dataLayout->getTypeAllocSize(translated).getFixedValue()),
        static_cast<uint64_t>(dataLayout->getABITypeAlign(translated).value()));
  }
};
thread_local TargetFacts *currentFacts = nullptr;

// The layout of one tagged type (layout.md § 15(9), owner decision
// 2026-12-14): the smallest integer tag holding the variant count first, then
// one payload area shared by every variant. The area is padding-free so an
// SSA load/store of the whole value preserves every payload byte: [k x iA]
// with iA the integer whose size and ABI alignment both equal the largest
// payload alignment, then [r x i8] up to the largest payload size. The target
// data layout places it at AlignUp(tag, payloadAlign) and sizes the value
// AlignUp(payloadOffset + payloadSize, alignment) exactly as the canonical
// resolver does. No niche. Without such an integer the layout is refused.
struct TaggedLayout {
  LLVM::LLVMStructType structType;
  IntegerType tagType;
  // Physical payload type per variant key (Result: 0 = Ok, 1 = Err; union:
  // variant index). A multi-field variant is the literal struct of its
  // fields in declaration order.
  DenseMap<uint32_t, Type> payloadTypes;
  std::map<std::pair<uint32_t, std::string>, unsigned> fieldIndices;
  bool hasPayloadArea() const { return structType.getBody().size() > 1; }
};

IntegerType tagTypeFor(MLIRContext *context, uint64_t variants) {
  unsigned width = variants <= 256 ? 8 : variants <= 65536 ? 16 : 32;
  return IntegerType::get(context, width);
}

std::optional<TaggedLayout> taggedLayout(Type type) {
  MLIRContext *context = type.getContext();
  TaggedLayout layout;
  if (auto result = dyn_cast<sec::ResultType>(type)) {
    // layout.md § 16(5): Ok = 0, Err = 1 under § 15(9).
    Type success = physicalType(result.getSuccessType());
    Type error = physicalType(result.getErrorType());
    if (!success || !error)
      return std::nullopt;
    layout.tagType = tagTypeFor(context, 2);
    layout.payloadTypes[0] = success;
    layout.payloadTypes[1] = error;
  } else if (auto union_ = dyn_cast<sec::UnionType>(type)) {
    // layout.md § 15(2), § 15(9): the tag is the declaration-order index.
    layout.tagType = tagTypeFor(context, union_.getVariants().size());
    for (Attribute attribute : union_.getVariants()) {
      auto variant = cast<sec::UnionVariantAttr>(attribute);
      uint32_t index = variant.getIndex();
      if (Type payload = variant.getPayload()) {
        Type slot = physicalType(payload);
        if (!slot)
          return std::nullopt;
        layout.payloadTypes[index] = slot;
      }
      if (!variant.getFields().empty()) {
        SmallVector<Type> fields;
        for (Attribute fieldAttribute : variant.getFields()) {
          auto field = cast<sec::UnionFieldAttr>(fieldAttribute);
          Type slot = physicalType(field.getType());
          if (!slot)
            return std::nullopt;
          layout.fieldIndices[{index, field.getName().str()}] = fields.size();
          fields.push_back(slot);
        }
        layout.payloadTypes[index] = LLVM::LLVMStructType::getLiteral(context, fields);
      }
    }
  } else {
    return std::nullopt;
  }
  SmallVector<Type> elements{layout.tagType};
  if (!layout.payloadTypes.empty()) {
    if (!currentFacts)
      return std::nullopt;
    uint64_t maxSize = 0, maxAlign = 0;
    SmallVector<uint32_t> keys;
    for (auto &entry : layout.payloadTypes)
      keys.push_back(entry.first);
    llvm::sort(keys);
    for (uint32_t key : keys) {
      std::optional<std::pair<uint64_t, uint64_t>> facts =
          currentFacts->sizeAlign(layout.payloadTypes[key]);
      if (!facts)
        return std::nullopt;
      maxSize = std::max(maxSize, facts->first);
      maxAlign = std::max(maxAlign, facts->second);
    }
    // An all-unit payload set still has alignment 1 and size 0.
    maxAlign = std::max<uint64_t>(maxAlign, 1);
    auto unit = IntegerType::get(context, 8 * maxAlign);
    std::optional<std::pair<uint64_t, uint64_t>> unitFacts = currentFacts->sizeAlign(unit);
    if (!unitFacts || unitFacts->first != maxAlign || unitFacts->second != maxAlign)
      return std::nullopt;
    elements.push_back(LLVM::LLVMArrayType::get(unit, maxSize / maxAlign));
    if (maxSize % maxAlign != 0)
      elements.push_back(LLVM::LLVMArrayType::get(IntegerType::get(context, 8),
                                                  maxSize % maxAlign));
  }
  layout.structType = LLVM::LLVMStructType::getLiteral(context, elements);
  return layout;
}

Type physicalType(Type type) {
  // A named scalar (including a constrained one) is represented by its
  // carrier; nominal identity and contracts have no physical bits.
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (auto integer = dyn_cast<IntegerType>(type))
    return IntegerType::get(type.getContext(), integer.getWidth());
  if (isa<Float32Type, Float64Type>(type))
    return type;
  // A decimal payload already carries its {coefficient, scale} struct
  // (sec-lower-decimals runs first; layout.md § 19).
  if (isa<LLVM::LLVMStructType>(type))
    return type;
  if (isa<sec::ResultType, sec::UnionType>(type)) {
    std::optional<TaggedLayout> layout = taggedLayout(type);
    return layout ? Type(layout->structType) : Type();
  }
  // A struct value is a literal struct of its stored fields in declaration
  // order with native padding and no reordering (layout.md §§ 11, 13).
  if (auto structType = dyn_cast<sec::StructType>(type)) {
    SmallVector<Type> fields;
    for (Attribute attribute : structType.getFields()) {
      Type field = physicalType(cast<sec::StructFieldAttr>(attribute).getType());
      if (!field)
        return Type();
      fields.push_back(field);
    }
    return LLVM::LLVMStructType::getLiteral(type.getContext(), fields);
  }
  // A fixed array is exactly N element slots at the element stride, with no
  // hidden descriptor (layout.md § 12).
  if (auto array = dyn_cast<sec::ArrayType>(type)) {
    std::optional<uint64_t> length = fixedArrayLength(array);
    Type element = physicalType(array.getElementType());
    if (!length || !element)
      return Type();
    return LLVM::LLVMArrayType::get(element, *length);
  }
  return Type();
}

// Bridge a semantic siN/uiN value and its signless slot; the casts pair up
// with the checked-integer bridges and are reconciled before LLVM export.
Value bridge(OpBuilder &builder, Location location, Value value, Type type) {
  if (value.getType() == type)
    return value;
  return builder.create<UnrealizedConversionCastOp>(location, type, value)
      .getResult(0);
}

// One stack slot of `type` in the function's entry block, so a tagged value
// inside a loop does not grow the stack per iteration.
Value entrySlot(ConversionPatternRewriter &rewriter, Operation *op, Type type) {
  auto function = op->getParentOfType<func::FuncOp>();
  if (!function)
    return Value();
  OpBuilder::InsertionGuard guard(rewriter);
  rewriter.setInsertionPointToStart(&function.getBody().front());
  Location location = op->getLoc();
  Value count = rewriter.create<LLVM::ConstantOp>(location, rewriter.getI64Type(),
                                                  rewriter.getI64IntegerAttr(1));
  return rewriter.create<LLVM::AllocaOp>(
      location, LLVM::LLVMPointerType::get(rewriter.getContext()), type, count);
}

// The address of the shared payload area inside a tagged slot: element 1,
// which the target layout places at AlignUp(tag, payloadAlign).
Value payloadAddress(ConversionPatternRewriter &rewriter, Location location,
                     const TaggedLayout &layout, Value slot) {
  return rewriter.create<LLVM::GEPOp>(
      location, LLVM::LLVMPointerType::get(rewriter.getContext()),
      layout.structType, slot, ArrayRef<LLVM::GEPArg>{0, 1});
}

template <typename Op>
class TaggedPattern : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;

protected:
  // The layout of a tagged operand or result type, from the unconverted
  // semantic type.
  static std::optional<TaggedLayout> layoutOf(Type type) {
    return taggedLayout(type);
  }

  static Value tagConstant(ConversionPatternRewriter &rewriter, Location location,
                           const TaggedLayout &layout, uint64_t tag) {
    return rewriter.create<LLVM::ConstantOp>(
        location, layout.tagType, rewriter.getIntegerAttr(layout.tagType, tag));
  }

  // A fresh value with its tag and, for a payload variant, the payload
  // written into the shared area; every other byte is undefined and never
  // read (layout.md § 15(5)-(6)).
  static Value construct(ConversionPatternRewriter &rewriter, Operation *op,
                         const TaggedLayout &layout, uint64_t tag,
                         std::optional<uint32_t> key, Value payload) {
    Location location = op->getLoc();
    Value value = rewriter.create<LLVM::UndefOp>(location, layout.structType);
    value = rewriter.create<LLVM::InsertValueOp>(
        location, value, tagConstant(rewriter, location, layout, tag),
        ArrayRef<int64_t>{0});
    if (!key)
      return value;
    auto payloadType = layout.payloadTypes.find(*key);
    if (payloadType == layout.payloadTypes.end() || !layout.hasPayloadArea())
      return Value();
    Value slot = entrySlot(rewriter, op, layout.structType);
    if (!slot)
      return Value();
    rewriter.create<LLVM::StoreOp>(location, value, slot);
    rewriter.create<LLVM::StoreOp>(
        location, bridge(rewriter, location, payload, payloadType->second),
        payloadAddress(rewriter, location, layout, slot));
    return rewriter.create<LLVM::LoadOp>(location, layout.structType, slot);
  }

  // Read the payload of variant `key` from the shared area; the projection
  // sits on its verified guard edge.
  static Value loadPayload(ConversionPatternRewriter &rewriter, Operation *op,
                           const TaggedLayout &layout, Value value, uint32_t key) {
    auto payloadType = layout.payloadTypes.find(key);
    if (payloadType == layout.payloadTypes.end() || !layout.hasPayloadArea())
      return Value();
    Value slot = entrySlot(rewriter, op, layout.structType);
    if (!slot)
      return Value();
    Location location = op->getLoc();
    rewriter.create<LLVM::StoreOp>(location, value, slot);
    return rewriter.create<LLVM::LoadOp>(location, payloadType->second,
                                         payloadAddress(rewriter, location, layout, slot));
  }

  // Present a physical value with the converted type of the semantic result.
  Value present(ConversionPatternRewriter &rewriter, Location location,
                Value element, Type semanticType) const {
    Type converted = this->getTypeConverter()->convertType(semanticType);
    return bridge(rewriter, location, element, converted);
  }
};

template <typename Op, uint64_t Tag>
class ResultConstructLowering : public TaggedPattern<Op> {
public:
  using TaggedPattern<Op>::TaggedPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = this->layoutOf(op.getResult().getType());
    if (!layout)
      return failure();
    std::optional<uint32_t> key;
    Value payload;
    if (!adaptor.getPayload().empty()) {
      key = Tag;
      payload = adaptor.getPayload().front();
    }
    Value value = this->construct(rewriter, op, *layout, Tag, key, payload);
    if (!value)
      return failure();
    rewriter.replaceOp(op, value);
    return success();
  }
};

class ResultIsErrLowering : public TaggedPattern<sec::ResultIsErrOp> {
public:
  using TaggedPattern::TaggedPattern;
  LogicalResult matchAndRewrite(sec::ResultIsErrOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = layoutOf(op.getValue().getType());
    if (!layout)
      return failure();
    Location location = op.getLoc();
    Value tag = rewriter.create<LLVM::ExtractValueOp>(location, adaptor.getValue(),
                                                      ArrayRef<int64_t>{0});
    rewriter.replaceOpWithNewOp<LLVM::ICmpOp>(op, LLVM::ICmpPredicate::ne, tag,
                                              tagConstant(rewriter, location, *layout, 0));
    return success();
  }
};

template <typename Op, bool Err>
class ResultUnwrapLowering : public TaggedPattern<Op> {
public:
  using TaggedPattern<Op>::TaggedPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = this->layoutOf(op.getValue().getType());
    if (!layout)
      return failure();
    Value payload = this->loadPayload(rewriter, op, *layout, adaptor.getValue(), Err ? 1 : 0);
    if (!payload)
      return failure();
    rewriter.replaceOp(op, this->present(rewriter, op.getLoc(), payload,
                                         op.getResult().getType()));
    return success();
  }
};

class UnionConstructLowering : public TaggedPattern<sec::UnionConstructOp> {
public:
  using TaggedPattern::TaggedPattern;
  LogicalResult matchAndRewrite(sec::UnionConstructOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = layoutOf(op.getResult().getType());
    if (!layout)
      return failure();
    uint32_t variant = op.getVariant();
    Location location = op.getLoc();
    std::optional<uint32_t> key;
    Value payload;
    ArrayAttr fieldNames = op.getFieldNames();
    if (fieldNames.empty()) {
      if (!adaptor.getPayloads().empty()) {
        key = variant;
        payload = adaptor.getPayloads().front();
      }
    } else {
      auto variantType = layout->payloadTypes.find(variant);
      if (variantType == layout->payloadTypes.end())
        return failure();
      auto fields = cast<LLVM::LLVMStructType>(variantType->second);
      payload = rewriter.create<LLVM::UndefOp>(location, fields);
      for (auto [name, value] : llvm::zip(fieldNames, adaptor.getPayloads())) {
        auto index = layout->fieldIndices.find(
            {variant, cast<StringAttr>(name).getValue().str()});
        if (index == layout->fieldIndices.end())
          return failure();
        payload = rewriter.create<LLVM::InsertValueOp>(
            location, payload,
            bridge(rewriter, location, value, fields.getBody()[index->second]),
            ArrayRef<int64_t>{static_cast<int64_t>(index->second)});
      }
      key = variant;
    }
    Value value = construct(rewriter, op, *layout, variant, key, payload);
    if (!value)
      return failure();
    rewriter.replaceOp(op, value);
    return success();
  }
};

class UnionIsVariantLowering : public TaggedPattern<sec::UnionIsVariantOp> {
public:
  using TaggedPattern::TaggedPattern;
  LogicalResult matchAndRewrite(sec::UnionIsVariantOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = layoutOf(op.getValue().getType());
    if (!layout)
      return failure();
    Location location = op.getLoc();
    Value tag = rewriter.create<LLVM::ExtractValueOp>(location, adaptor.getValue(),
                                                      ArrayRef<int64_t>{0});
    rewriter.replaceOpWithNewOp<LLVM::ICmpOp>(
        op, LLVM::ICmpPredicate::eq, tag,
        tagConstant(rewriter, location, *layout, op.getVariant()));
    return success();
  }
};

class UnionUnwrapPayloadLowering
    : public TaggedPattern<sec::UnionUnwrapPayloadOp> {
public:
  using TaggedPattern::TaggedPattern;
  LogicalResult matchAndRewrite(sec::UnionUnwrapPayloadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = layoutOf(op.getValue().getType());
    if (!layout)
      return failure();
    Value payload = loadPayload(rewriter, op, *layout, adaptor.getValue(), op.getVariant());
    if (!payload)
      return failure();
    rewriter.replaceOp(op, present(rewriter, op.getLoc(), payload, op.getResult().getType()));
    return success();
  }
};

class UnionUnwrapFieldLowering : public TaggedPattern<sec::UnionUnwrapFieldOp> {
public:
  using TaggedPattern::TaggedPattern;
  LogicalResult matchAndRewrite(sec::UnionUnwrapFieldOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<TaggedLayout> layout = layoutOf(op.getValue().getType());
    if (!layout)
      return failure();
    auto index = layout->fieldIndices.find({op.getVariant(), op.getField().str()});
    if (index == layout->fieldIndices.end())
      return failure();
    Value fields = loadPayload(rewriter, op, *layout, adaptor.getValue(), op.getVariant());
    if (!fields)
      return failure();
    Value element = rewriter.create<LLVM::ExtractValueOp>(
        op.getLoc(), fields, ArrayRef<int64_t>{static_cast<int64_t>(index->second)});
    rewriter.replaceOp(op, present(rewriter, op.getLoc(), element, op.getResult().getType()));
    return success();
  }
};

// Struct values (layout.md § 13): construction inserts every stored field in
// declaration order, extraction and functional replacement address the
// field's position, and spreading reads every field once.
class StructConstructLowering : public OpConversionPattern<sec::StructConstructOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StructConstructOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMStructType>(physicalType(op.getResult().getType()));
    if (!type || type.getBody().size() != adaptor.getFields().size())
      return failure();
    Location location = op.getLoc();
    Value value = rewriter.create<LLVM::UndefOp>(location, type);
    for (auto [index, field] : llvm::enumerate(adaptor.getFields()))
      value = rewriter.create<LLVM::InsertValueOp>(
          location, value, bridge(rewriter, location, field, type.getBody()[index]),
          ArrayRef<int64_t>{static_cast<int64_t>(index)});
    rewriter.replaceOp(op, value);
    return success();
  }
};

// The position of the stored field with this ordinal.
std::optional<int64_t> structFieldPosition(Type type, uint32_t ordinal) {
  auto structType = dyn_cast<sec::StructType>(type);
  if (!structType)
    return std::nullopt;
  for (auto [index, attribute] : llvm::enumerate(structType.getFields()))
    if (cast<sec::StructFieldAttr>(attribute).getOrdinal() == ordinal)
      return static_cast<int64_t>(index);
  return std::nullopt;
}

class StructExtractLowering : public OpConversionPattern<sec::StructExtractOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StructExtractOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<int64_t> position = structFieldPosition(op.getSource().getType(), op.getField());
    Type converted = getTypeConverter()->convertType(op.getResult().getType());
    if (!position || !converted)
      return failure();
    Value element = rewriter.create<LLVM::ExtractValueOp>(
        op.getLoc(), adaptor.getSource(), ArrayRef<int64_t>{*position});
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), element, converted));
    return success();
  }
};

class StructReplaceFieldLowering : public OpConversionPattern<sec::StructReplaceFieldOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StructReplaceFieldOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<int64_t> position = structFieldPosition(op.getSource().getType(), op.getField());
    auto type = dyn_cast_or_null<LLVM::LLVMStructType>(physicalType(op.getSource().getType()));
    if (!position || !type)
      return failure();
    Value replacement = bridge(rewriter, op.getLoc(), adaptor.getReplacement(),
                               type.getBody()[*position]);
    rewriter.replaceOpWithNewOp<LLVM::InsertValueOp>(
        op, adaptor.getSource(), replacement, ArrayRef<int64_t>{*position});
    return success();
  }
};

class StructSpreadFieldsLowering : public OpConversionPattern<sec::StructSpreadFieldsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StructSpreadFieldsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    SmallVector<Value> fields;
    for (auto [index, result] : llvm::enumerate(op.getFields())) {
      Type converted = getTypeConverter()->convertType(result.getType());
      if (!converted)
        return failure();
      Value element = rewriter.create<LLVM::ExtractValueOp>(
          op.getLoc(), adaptor.getSource(), ArrayRef<int64_t>{static_cast<int64_t>(index)});
      fields.push_back(bridge(rewriter, op.getLoc(), element, converted));
    }
    rewriter.replaceOp(op, fields);
    return success();
  }
};

// Fixed arrays (layout.md § 12). Construction inserts element and spread
// segments in order; length is the type's constant; element access with a
// runtime index goes through one entry-block stack slot. Bounds are already
// proven or guarded upstream (array.index_in_bounds and fail.bounds).
class ArrayConstructLowering : public OpConversionPattern<sec::ArrayConstructOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayConstructOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMArrayType>(physicalType(op.getResult().getType()));
    if (!type)
      return failure();
    Location location = op.getLoc();
    Type element = type.getElementType();
    Value value = rewriter.create<LLVM::UndefOp>(location, type);
    int64_t position = 0;
    for (auto [kind, segment, original] :
         llvm::zip(op.getSegmentKinds(), adaptor.getSegments(), op.getSegments())) {
      if (cast<StringAttr>(kind).getValue() == "element") {
        value = rewriter.create<LLVM::InsertValueOp>(
            location, value, bridge(rewriter, location, segment, element),
            ArrayRef<int64_t>{position++});
        continue;
      }
      auto spread = dyn_cast<sec::ArrayType>(original.getType());
      std::optional<uint64_t> length = spread ? fixedArrayLength(spread) : std::nullopt;
      if (!length)
        return failure();
      for (uint64_t index = 0; index < *length; ++index) {
        Value item = rewriter.create<LLVM::ExtractValueOp>(
            location, segment, ArrayRef<int64_t>{static_cast<int64_t>(index)});
        value = rewriter.create<LLVM::InsertValueOp>(location, value, item,
                                                     ArrayRef<int64_t>{position++});
      }
    }
    if (static_cast<uint64_t>(position) != type.getNumElements())
      return failure();
    rewriter.replaceOp(op, value);
    return success();
  }
};

class ArrayFillLowering : public OpConversionPattern<sec::ArrayFillOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayFillOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMArrayType>(physicalType(op.getResult().getType()));
    if (!type)
      return failure();
    Location location = op.getLoc();
    Value item = bridge(rewriter, location, adaptor.getValue(), type.getElementType());
    Value value = rewriter.create<LLVM::UndefOp>(location, type);
    for (uint64_t index = 0; index < type.getNumElements(); ++index)
      value = rewriter.create<LLVM::InsertValueOp>(
          location, value, item, ArrayRef<int64_t>{static_cast<int64_t>(index)});
    rewriter.replaceOp(op, value);
    return success();
  }
};

// A semantic integer as its signless carrier.
Value signless(OpBuilder &builder, Location location, Value value) {
  auto integer = dyn_cast<IntegerType>(value.getType());
  if (!integer)
    return Value();
  return bridge(builder, location, value,
                IntegerType::get(builder.getContext(), integer.getWidth()));
}

class ArrayLenLowering : public OpConversionPattern<sec::ArrayLenOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayLenOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto array = dyn_cast<sec::ArrayType>(op.getArray().getType());
    auto result = dyn_cast<IntegerType>(op.getResult().getType());
    std::optional<uint64_t> length = array ? fixedArrayLength(array) : std::nullopt;
    if (!length || !result)
      return failure();
    auto carrier = IntegerType::get(rewriter.getContext(), result.getWidth());
    Value constant = rewriter.create<LLVM::ConstantOp>(
        op.getLoc(), carrier, rewriter.getIntegerAttr(carrier, *length));
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), constant, result));
    return success();
  }
};

class ArrayIndexInBoundsLowering : public OpConversionPattern<sec::ArrayIndexInBoundsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayIndexInBoundsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto array = dyn_cast<sec::ArrayType>(op.getArray().getType());
    std::optional<uint64_t> length = array ? fixedArrayLength(array) : std::nullopt;
    Location location = op.getLoc();
    Value index = signless(rewriter, location, adaptor.getIndex());
    if (!length || !index)
      return failure();
    auto carrier = cast<IntegerType>(index.getType());
    // A length the index type cannot reach admits every non-negative index.
    APInt bound(carrier.getWidth(), *length, /*isSigned=*/false, /*implicitTrunc=*/true);
    bool fits = carrier.getWidth() >= 64 ||
                *length < (uint64_t(1) << (carrier.getWidth() - (op.getIndexSigned() ? 1 : 0)));
    Value zero = rewriter.create<LLVM::ConstantOp>(location, carrier, rewriter.getIntegerAttr(carrier, 0));
    Value inBounds;
    if (fits) {
      Value limit = rewriter.create<LLVM::ConstantOp>(location, carrier, rewriter.getIntegerAttr(carrier, bound));
      inBounds = rewriter.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::ult, index, limit);
    } else {
      inBounds = rewriter.create<LLVM::ConstantOp>(location, rewriter.getI1Type(), rewriter.getBoolAttr(true));
    }
    if (op.getIndexSigned()) {
      // ult already rejects negative indices when the bound fits; otherwise
      // only the sign matters.
      Value nonNegative = rewriter.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::sge, index, zero);
      inBounds = rewriter.create<LLVM::AndOp>(location, inBounds, nonNegative);
    }
    rewriter.replaceOp(op, inBounds);
    return success();
  }
};

// One stack slot holding the array, allocated in the entry block, and the
// address of element `index` (zero-extended: bounds are already established).
Value elementAddress(ConversionPatternRewriter &rewriter, Operation *op,
                     LLVM::LLVMArrayType type, Value array, Value index) {
  Location location = op->getLoc();
  auto function = op->getParentOfType<func::FuncOp>();
  if (!function)
    return Value();
  auto pointer = LLVM::LLVMPointerType::get(rewriter.getContext());
  Value slot;
  {
    OpBuilder::InsertionGuard guard(rewriter);
    rewriter.setInsertionPointToStart(&function.getBody().front());
    Value count = rewriter.create<LLVM::ConstantOp>(location, rewriter.getI64Type(),
                                                    rewriter.getI64IntegerAttr(1));
    slot = rewriter.create<LLVM::AllocaOp>(location, pointer, type, count);
  }
  rewriter.create<LLVM::StoreOp>(location, array, slot);
  Value offset = signless(rewriter, location, index);
  if (!offset)
    return Value();
  unsigned width = cast<IntegerType>(offset.getType()).getWidth();
  if (width < 64)
    offset = rewriter.create<LLVM::ZExtOp>(location, rewriter.getI64Type(), offset);
  else if (width > 64)
    offset = rewriter.create<LLVM::TruncOp>(location, rewriter.getI64Type(), offset);
  return rewriter.create<LLVM::GEPOp>(location, pointer, type, slot,
                                      ArrayRef<LLVM::GEPArg>{0, offset});
}

class ArrayExtractLowering : public OpConversionPattern<sec::ArrayExtractOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayExtractOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMArrayType>(physicalType(op.getArray().getType()));
    Type converted = getTypeConverter()->convertType(op.getResult().getType());
    if (!type || !converted)
      return failure();
    Value address = elementAddress(rewriter, op, type, adaptor.getArray(), adaptor.getIndex());
    if (!address)
      return failure();
    Value element = rewriter.create<LLVM::LoadOp>(op.getLoc(), type.getElementType(), address);
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), element, converted));
    return success();
  }
};

class ArrayReplaceLowering : public OpConversionPattern<sec::ArrayReplaceOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayReplaceOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMArrayType>(physicalType(op.getArray().getType()));
    if (!type)
      return failure();
    Value address = elementAddress(rewriter, op, type, adaptor.getArray(), adaptor.getIndex());
    if (!address)
      return failure();
    Location location = op.getLoc();
    rewriter.create<LLVM::StoreOp>(
        location, bridge(rewriter, location, adaptor.getNewValue(), type.getElementType()), address);
    Value slot = address.getDefiningOp()->getOperand(0);
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, type, slot);
    return success();
  }
};

// A mutable Result/union binding lives in one stack slot of the selected
// struct, allocated in the entry block so that a declaration inside a loop
// does not grow the stack per iteration.
class TaggedStorageDeclareLowering
    : public OpConversionPattern<sec::StorageDeclareOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageDeclareOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto storage = cast<sec::StorageType>(op.getStorage().getType());
    Type element = getTypeConverter()->convertType(storage.getElementType());
    auto function = op->getParentOfType<func::FuncOp>();
    if (!element || !function)
      return failure();
    OpBuilder::InsertionGuard guard(rewriter);
    rewriter.setInsertionPointToStart(&function.getBody().front());
    Value count = rewriter.create<LLVM::ConstantOp>(
        op.getLoc(), rewriter.getI64Type(), rewriter.getI64IntegerAttr(1));
    rewriter.replaceOpWithNewOp<LLVM::AllocaOp>(
        op, LLVM::LLVMPointerType::get(rewriter.getContext()), element, count);
    return success();
  }
};

template <typename Op>
class TaggedStorageWriteLowering : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(),
                                               adaptor.getStorage());
    return success();
  }
};

class TaggedStorageLoadLowering : public OpConversionPattern<sec::StorageLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageLoadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type element = getTypeConverter()->convertType(op.getResult().getType());
    if (!element)
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, element, adaptor.getStorage());
    return success();
  }
};

// Convert the complete CFG, including Result/union merge arguments of a value
// match or try, together with the signature; the upstream function pattern
// converts only the entry block.
class TaggedFunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(
            op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(),
                                           &signature)))
      return failure();
    rewriter.modifyOpInPlace(op, [&] {
      op.setType(FunctionType::get(rewriter.getContext(),
                                   signature.getConvertedTypes(), results));
    });
    return success();
  }
};

// A named fixed array carries only nominal identity over its array.
bool isNamedArrayConvert(Operation *op) {
  auto convert = dyn_cast<sec::NamedConvertOp>(op);
  if (!convert)
    return false;
  Type carrier = convert.getValue().getType();
  while (auto named = dyn_cast<sec::NamedType>(carrier))
    carrier = named.getBase();
  return isa<sec::ArrayType>(carrier);
}

// contracts.md § 9, layout.md § 18: a constrained named fixed array is its
// array; the checks ran before named.convert, which erases to its operand.
class NamedArrayConvertLowering : public OpConversionPattern<sec::NamedConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::NamedConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isNamedArrayConvert(op))
      return failure();
    rewriter.replaceOp(op, adaptor.getValue());
    return success();
  }
};

bool isTaggedOperation(Operation *op) {
  if (isNamedArrayConvert(op))
    return true;
  return isa<sec::ResultOkOp, sec::ResultErrOp, sec::ResultIsErrOp,
             sec::ResultUnwrapOkOp, sec::ResultUnwrapErrOp,
             sec::StructConstructOp, sec::StructExtractOp,
             sec::StructReplaceFieldOp, sec::StructSpreadFieldsOp,
             sec::ArrayConstructOp, sec::ArrayFillOp, sec::ArrayLenOp,
             sec::ArrayIndexInBoundsOp, sec::ArrayExtractOp, sec::ArrayReplaceOp,
             sec::UnionConstructOp, sec::UnionIsVariantOp,
             sec::UnionUnwrapPayloadOp, sec::UnionUnwrapFieldOp>(op);
}

// After checked-integer lowering and before the LLVM finalization gate,
// replace semantic Result/union values with their selected struct
// representation across construction, tests, projections, calls, returns,
// branches and function signatures (layout.md §§ 15–16).
struct LowerTaggedValuesPass
    : sec::impl::SecLowerTaggedValuesBase<LowerTaggedValuesPass> {
  void runOnOperation() override {
    MLIRContext *context = &getContext();
    // The verified target data layout drives tagged placement (layout.md
    // §§ 15(9), 47.5); without it no tagged layout is selected.
    TargetFacts facts;
    if (auto dataLayout = getOperation()->getAttrOfType<StringAttr>("sec.target_data_layout")) {
      llvm::Expected<llvm::DataLayout> parsed = llvm::DataLayout::parse(dataLayout.getValue());
      if (!parsed) {
        getOperation().emitError() << "invalid sec.target_data_layout: "
                                   << llvm::toString(parsed.takeError());
        return signalPassFailure();
      }
      facts.dataLayout = *parsed;
    }
    currentFacts = &facts;
    auto reset = llvm::make_scope_exit([] { currentFacts = nullptr; });
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    converter.addConversion([](sec::ResultType type) -> std::optional<Type> {
      std::optional<TaggedLayout> layout = taggedLayout(type);
      if (!layout)
        return std::nullopt;
      return Type(layout->structType);
    });
    converter.addConversion([](sec::UnionType type) -> std::optional<Type> {
      std::optional<TaggedLayout> layout = taggedLayout(type);
      if (!layout)
        return std::nullopt;
      return Type(layout->structType);
    });
    converter.addConversion([](sec::StructType type) -> std::optional<Type> {
      Type physical = physicalType(type);
      if (!physical)
        return std::nullopt;
      return physical;
    });
    converter.addConversion([](sec::ArrayType type) -> std::optional<Type> {
      Type physical = physicalType(type);
      if (!physical)
        return std::nullopt;
      return physical;
    });
    // A named fixed array is physically its array (layout.md § 18).
    converter.addConversion([](sec::NamedType type) -> std::optional<Type> {
      Type carrier = type;
      while (auto named = dyn_cast<sec::NamedType>(carrier))
        carrier = named.getBase();
      if (!isa<sec::ArrayType>(carrier))
        return type;
      Type physical = physicalType(carrier);
      if (!physical)
        return std::nullopt;
      return physical;
    });
    converter.addConversion([](sec::StorageType type) -> std::optional<Type> {
      // Named array defaults use the same aggregate storage as their carrier
      // (P22 section 21; rules/memory/layout.md section 18).
      Type aggregate = type.getElementType();
      while (auto named = dyn_cast<sec::NamedType>(aggregate))
        aggregate = named.getBase();
      if (isa<sec::StructType, sec::ArrayType>(aggregate))
        return physicalType(aggregate)
                   ? std::optional<Type>(LLVM::LLVMPointerType::get(type.getContext()))
                   : std::nullopt;
      if (!isa<sec::ResultType, sec::UnionType>(type.getElementType()))
        return type;
      if (!taggedLayout(type.getElementType()))
        return std::nullopt;
      return Type(LLVM::LLVMPointerType::get(type.getContext()));
    });
    auto materialize = [](OpBuilder &builder, Type type, ValueRange inputs,
                          Location location) -> Value {
      if (inputs.size() != 1)
        return Value();
      return builder.create<UnrealizedConversionCastOp>(location, type, inputs)
          .getResult(0);
    };
    converter.addSourceMaterialization(materialize);
    converter.addTargetMaterialization(materialize);

    ConversionTarget target(*context);
    target.addLegalDialect<LLVM::LLVMDialect>();
    target.addLegalOp<UnrealizedConversionCastOp>();
    target.markUnknownOpDynamicallyLegal([&](Operation *op) {
      return !isTaggedOperation(op) && converter.isLegal(op);
    });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) &&
             converter.isLegal(&op.getBody());
    });

    RewritePatternSet patterns(context);
    patterns.add<ResultConstructLowering<sec::ResultOkOp, 0>,
                 ResultConstructLowering<sec::ResultErrOp, 1>, ResultIsErrLowering,
                 ResultUnwrapLowering<sec::ResultUnwrapOkOp, false>,
                 ResultUnwrapLowering<sec::ResultUnwrapErrOp, true>,
                 UnionConstructLowering, UnionIsVariantLowering,
                 UnionUnwrapPayloadLowering, UnionUnwrapFieldLowering,
                 TaggedStorageDeclareLowering,
                 TaggedStorageWriteLowering<sec::StorageInitOp>,
                 TaggedStorageWriteLowering<sec::StorageStoreOp>,
                 TaggedStorageLoadLowering, TaggedFunctionLowering,
                 StructConstructLowering, StructExtractLowering,
                 StructReplaceFieldLowering, StructSpreadFieldsLowering,
                 ArrayConstructLowering, ArrayFillLowering, ArrayLenLowering,
                 ArrayIndexInBoundsLowering, ArrayExtractLowering,
                 ArrayReplaceLowering, NamedArrayConvertLowering>(converter,
                                                                    context);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    populateBranchOpInterfaceTypeConversionPattern(patterns, converter);
    if (failed(applyPartialConversion(getOperation(), target, std::move(patterns)))) {
      if (!facts.dataLayout)
        getOperation().emitError(
            "Result/union payload placement requires sec.target_data_layout "
            "(layout.md § 15(9))");
      return signalPassFailure();
    }
    // Payload slots carry a named scalar as its carrier, while the integer
    // pass already bridged named values to their signless carrier. Fold the
    // resulting carrier -> !sec.named -> carrier casts so no named value
    // reaches the LLVM finalizer (layout.md § 18).
    SmallVector<UnrealizedConversionCastOp> casts;
    getOperation()->walk([&](UnrealizedConversionCastOp cast) {
      if (cast->getNumResults() == 1 && cast->getNumOperands() == 1 &&
          isa<sec::NamedType>(cast.getResult(0).getType()))
        casts.push_back(cast);
    });
    for (UnrealizedConversionCastOp cast : casts) {
      Value input = cast.getOperand(0);
      for (OpOperand &use : llvm::make_early_inc_range(cast.getResult(0).getUses())) {
        auto next = dyn_cast<UnrealizedConversionCastOp>(use.getOwner());
        if (!next || next->getNumResults() != 1 ||
            next.getResult(0).getType() != input.getType())
          continue;
        next.getResult(0).replaceAllUsesWith(input);
        next.erase();
      }
      if (cast.getResult(0).use_empty())
        cast.erase();
    }
  }
};
} // namespace
