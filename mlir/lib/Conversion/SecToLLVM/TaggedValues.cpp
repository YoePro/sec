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
//   - rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35(4), 36-38 (sec.layouts realization)
//   - rules/declarations/struct.md — § 15A (MD-019 explicit placement)

#include "sec/Conversion/SecToLLVM/Passes.h"
#include <limits>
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
#include "DecimalStatics.h"
#include "PhysicalTypes.h"
#include "../SecToCore/ScalarContainers.h"
#include "mlir/Transforms/DialectConversion.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"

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

// The physical placement of one struct value or multi-field payload: the
// LLVM type, the element position of each declared field, and the
// alignment the resolved layout requires. Natural placement is an ordinary
// literal struct; an MD-019 placement the target's natural layout does not
// realize is a packed literal struct with explicit [n x i8] padding before
// fields and at the tail, aligned by the record (struct.md § 15A).
struct FieldPlacement {
  Type type;
  SmallVector<int64_t> positions;
  uint64_t align = 0;
  // The members of a C union share one padding-free storage element, so every
  // position is 0 and a member is read through memory (ffi.md § 18).
  bool overlapping = false;
};

// The verified target data layout of the module being lowered
// (sec.target_data_layout), set for the duration of one pass run. Tagged
// placement uses the same facts as the canonical layout resolver
// (layout.md § 47.5); without them no tagged layout is selected.
struct TargetFacts {
  llvm::LLVMContext context;
  std::optional<llvm::DataLayout> dataLayout;
  // Complete resolved struct records by IR type (schema 20) and the
  // placements selected from them during this run.
  DenseMap<Type, DictionaryAttr> structRecords;
  DenseMap<Type, std::optional<FieldPlacement>> structPlacements;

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

std::optional<FieldPlacement> structPlacement(sec::StructType type);

// The placed size and alignment of a semantic value: its physical size, with
// the resolved alignment of an explicit struct (or an array of one) instead
// of the packed type's alignment 1 (struct.md § 15A; layout.md §§ 9, 13).
std::optional<std::pair<uint64_t, uint64_t>> placedSizeAlign(Type semantic) {
  while (auto named = dyn_cast<sec::NamedType>(semantic))
    semantic = named.getBase();
  Type physical = physicalType(semantic);
  if (!physical || !currentFacts)
    return std::nullopt;
  std::optional<std::pair<uint64_t, uint64_t>> facts = currentFacts->sizeAlign(physical);
  if (!facts)
    return std::nullopt;
  if (auto structType = dyn_cast<sec::StructType>(semantic)) {
    std::optional<FieldPlacement> placement = structPlacement(structType);
    if (!placement || placement->align == 0)
      return std::nullopt;
    facts->second = placement->align;
  } else if (auto array = dyn_cast<sec::ArrayType>(semantic)) {
    std::optional<std::pair<uint64_t, uint64_t>> element = placedSizeAlign(array.getElementType());
    if (!element)
      return std::nullopt;
    facts->second = element->second;
  }
  return facts;
}

uint64_t alignUp(uint64_t value, uint64_t align) { return (value + align - 1) / align * align; }

// Places `fields` at `offsets` in a value of `size` bytes aligned to `align`
// (the resolved record), or at their natural offsets when no record is
// given: each field at AlignUp(end, placed alignment), the value at the
// largest one (layout.md § 13). The ordinary literal struct is kept when the
// target's natural layout realizes exactly that placement; otherwise the
// value is a packed literal struct with explicit padding, so no field is
// moved, reordered or overlapped (struct.md § 15A(3)-(6)). Without target
// facts only natural placement exists.
std::optional<FieldPlacement> placeFields(MLIRContext *context, ArrayRef<Type> fields,
                                          std::optional<SmallVector<uint64_t>> offsets,
                                          std::optional<std::pair<uint64_t, uint64_t>> sizeAlign,
                                          bool explicitPlacement = false) {
  SmallVector<Type> physical;
  for (Type field : fields) {
    Type slot = physicalType(field);
    if (!slot)
      return std::nullopt;
    physical.push_back(slot);
  }
  FieldPlacement natural;
  natural.type = LLVM::LLVMStructType::getLiteral(context, physical);
  for (size_t index = 0; index < fields.size(); ++index)
    natural.positions.push_back(static_cast<int64_t>(index));
  if (!currentFacts || !currentFacts->dataLayout)
    return offsets ? std::nullopt : std::optional<FieldPlacement>(natural);
  SmallVector<std::pair<uint64_t, uint64_t>> placed;
  for (Type field : fields) {
    std::optional<std::pair<uint64_t, uint64_t>> facts = placedSizeAlign(field);
    if (!facts)
      return std::nullopt;
    placed.push_back(*facts);
  }
  // The natural placement from the fields' placed alignments (layout.md
  // § 13). Around an explicit field it differs from the target's natural
  // layout of the physical types and is realized with explicit padding like
  // an explicit record; any other record offset stays a refusal.
  SmallVector<uint64_t> computed;
  uint64_t naturalEnd = 0, naturalAlign = 1;
  for (auto [size, fieldAlign] : placed) {
    uint64_t at = alignUp(naturalEnd, fieldAlign);
    computed.push_back(at);
    naturalEnd = at + size;
    naturalAlign = std::max(naturalAlign, fieldAlign);
  }
  std::pair<uint64_t, uint64_t> computedSizeAlign(alignUp(naturalEnd, naturalAlign), naturalAlign);
  bool computedPlacement = !offsets || (*offsets == computed && sizeAlign == computedSizeAlign);
  if (!offsets) {
    offsets = computed;
    sizeAlign = computedSizeAlign;
  }
  if (!sizeAlign || offsets->size() != fields.size() || sizeAlign->second == 0)
    return std::nullopt;
  const llvm::DataLayout &dataLayout = *currentFacts->dataLayout;
  LLVM::TypeToLLVMIRTranslator translator(currentFacts->context);
  auto *translated = dyn_cast_or_null<llvm::StructType>(translator.translateType(natural.type));
  if (!translated)
    return std::nullopt;
  bool realized = dataLayout.getTypeAllocSize(translated).getFixedValue() == sizeAlign->first &&
                  dataLayout.getABITypeAlign(translated).value() == sizeAlign->second;
  const llvm::StructLayout *layout = dataLayout.getStructLayout(translated);
  for (size_t index = 0; realized && index < fields.size(); ++index)
    realized = layout->getElementOffset(index) == (*offsets)[index];
  natural.align = sizeAlign->second;
  if (realized)
    return natural;
  // A natural record the target does not realize stays a refusal
  // (realizesResolvedLayouts reports the target's own facts), never a
  // silent repacking.
  if (!explicitPlacement && !computedPlacement) {
    natural.align = dataLayout.getABITypeAlign(translated).value();
    return natural;
  }
  FieldPlacement packed;
  packed.align = sizeAlign->second;
  SmallVector<Type> elements;
  auto byte = IntegerType::get(context, 8);
  uint64_t end = 0;
  for (size_t index = 0; index < fields.size(); ++index) {
    uint64_t at = (*offsets)[index];
    if (at < end)
      return std::nullopt;
    if (at > end)
      elements.push_back(LLVM::LLVMArrayType::get(byte, at - end));
    packed.positions.push_back(static_cast<int64_t>(elements.size()));
    elements.push_back(physical[index]);
    end = at + placed[index].first;
  }
  if (end > sizeAlign->first)
    return std::nullopt;
  if (end < sizeAlign->first)
    elements.push_back(LLVM::LLVMArrayType::get(byte, sizeAlign->first - end));
  packed.type = LLVM::LLVMStructType::getLiteral(context, elements, /*isPacked=*/true);
  return packed;
}

// The placement of a C union: one storage area of `size` bytes in which every
// member starts at byte 0. The area has no padding, so copying the value keeps
// the bytes of whichever member was stored: [k x iA] with iA the integer whose
// size and ABI alignment both equal the alignment, or bytes in a packed struct
// aligned by the record when the target has no such integer.
// Rules: rules/platform/ffi.md — § 18; dialect v25 § 11.
std::optional<FieldPlacement> placeOverlapping(MLIRContext *context, ArrayRef<Type> members, uint64_t size, uint64_t align) {
  FieldPlacement placement;
  placement.overlapping = true;
  placement.align = align;
  for (Type member : members) {
    std::optional<std::pair<uint64_t, uint64_t>> facts = placedSizeAlign(member);
    if (!facts || facts->first > size || align % facts->second != 0)
      return std::nullopt;
    placement.positions.push_back(0);
  }
  if (align == 0 || size % align != 0)
    return std::nullopt;
  auto unit = IntegerType::get(context, align * 8);
  if (align <= 16 && currentFacts->sizeAlign(unit) == std::make_pair(align, align)) {
    placement.type = LLVM::LLVMStructType::getLiteral(context, {LLVM::LLVMArrayType::get(unit, size / align)});
    return placement;
  }
  placement.type = LLVM::LLVMStructType::getLiteral(
      context, {LLVM::LLVMArrayType::get(IntegerType::get(context, 8), size)}, /*isPacked=*/true);
  return placement;
}

// The placement of a struct value: its complete resolved record when the
// module has one (schema 20), natural placement otherwise.
std::optional<FieldPlacement> structPlacement(sec::StructType type) {
  SmallVector<Type> fields;
  for (Attribute attribute : type.getFields())
    fields.push_back(cast<sec::StructFieldAttr>(attribute).getType());
  if (!currentFacts)
    return placeFields(type.getContext(), fields, std::nullopt, std::nullopt);
  auto cached = currentFacts->structPlacements.find(type);
  if (cached != currentFacts->structPlacements.end())
    return cached->second;
  std::optional<SmallVector<uint64_t>> offsets;
  std::optional<std::pair<uint64_t, uint64_t>> sizeAlign;
  bool explicitPlacement = false, overlapping = false;
  if (DictionaryAttr record = currentFacts->structRecords.lookup(type)) {
    auto placement = record.getAs<StringAttr>("placement");
    explicitPlacement = placement && placement.getValue() == "explicit";
    overlapping = placement && placement.getValue() == "overlap";
    auto recorded = record.getAs<ArrayAttr>("field_offsets");
    auto stride = record.getAs<IntegerAttr>("stride");
    auto align = record.getAs<IntegerAttr>("align");
    if (!recorded || !stride || !align)
      return std::nullopt;
    SmallVector<uint64_t> values;
    for (Attribute offset : recorded)
      values.push_back(cast<IntegerAttr>(offset).getValue().getZExtValue());
    offsets = values;
    sizeAlign = std::make_pair(stride.getValue().getZExtValue(), align.getValue().getZExtValue());
  }
  std::optional<FieldPlacement> placement =
      overlapping ? placeOverlapping(type.getContext(), fields, sizeAlign->first, sizeAlign->second)
                  : placeFields(type.getContext(), fields, offsets, sizeAlign, explicitPlacement);
  currentFacts->structPlacements[type] = placement;
  return placement;
}

// The element position of the struct field with this ordinal.
std::optional<int64_t> structElementPosition(Type type, uint32_t ordinal) {
  auto structType = dyn_cast<sec::StructType>(type);
  if (!structType)
    return std::nullopt;
  std::optional<FieldPlacement> placement = structPlacement(structType);
  if (!placement)
    return std::nullopt;
  for (auto [index, attribute] : llvm::enumerate(structType.getFields()))
    if (cast<sec::StructFieldAttr>(attribute).getOrdinal() == ordinal)
      return placement->positions[index];
  return std::nullopt;
}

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
  // Placed size and alignment per payload (an explicit struct payload keeps
  // its resolved alignment).
  DenseMap<uint32_t, std::pair<uint64_t, uint64_t>> payloadFacts;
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
    // Result[void, E] has no Ok payload: only the error shares the area.
    layout.tagType = tagTypeFor(context, 2);
    const Type sides[] = {result.getSuccessType(), result.getErrorType()};
    for (auto [index, side] : llvm::enumerate(sides)) {
      if (index == 0 && isa<NoneType>(side))
        continue;
      Type payload = physicalType(side);
      if (!payload)
        return std::nullopt;
      layout.payloadTypes[index] = payload;
      if (auto facts = placedSizeAlign(side))
        layout.payloadFacts[index] = *facts;
    }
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
        if (auto facts = placedSizeAlign(payload))
          layout.payloadFacts[index] = *facts;
      }
      if (!variant.getFields().empty()) {
        // A multi-field payload is placed like a struct of its fields.
        SmallVector<Type> fields;
        for (Attribute fieldAttribute : variant.getFields())
          fields.push_back(cast<sec::UnionFieldAttr>(fieldAttribute).getType());
        std::optional<FieldPlacement> placement = placeFields(context, fields, std::nullopt, std::nullopt);
        if (!placement)
          return std::nullopt;
        for (auto [position, fieldAttribute] : llvm::enumerate(variant.getFields()))
          layout.fieldIndices[{index, cast<sec::UnionFieldAttr>(fieldAttribute).getName().str()}] =
              static_cast<unsigned>(placement->positions[position]);
        layout.payloadTypes[index] = placement->type;
        if (currentFacts && placement->align != 0)
          if (auto facts = currentFacts->sizeAlign(placement->type))
            layout.payloadFacts[index] = {facts->first, placement->align};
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
      auto facts = layout.payloadFacts.find(key);
      if (facts == layout.payloadFacts.end())
        return std::nullopt;
      maxSize = std::max(maxSize, facts->second.first);
      maxAlign = std::max(maxAlign, facts->second.second);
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
  if (sec::isBinaryFloat(type))
    return type;
  // A decimal payload already carries its {coefficient, scale} struct
  // (sec-lower-decimals runs first; layout.md § 19), and a raw pointer is
  // already an opaque address (sec-lower-strings; raw_pointers.md § 33).
  if (isa<LLVM::LLVMStructType, LLVM::LLVMPointerType>(type))
    return type;
  if (isa<sec::ResultType, sec::UnionType>(type)) {
    std::optional<TaggedLayout> layout = taggedLayout(type);
    return layout ? Type(layout->structType) : Type();
  }
  // A struct value is a literal struct of its stored fields in declaration
  // order with native padding and no reordering (layout.md §§ 11, 13); an
  // MD-019 placement is the packed form of its resolved record (§ 15A).
  if (auto structType = dyn_cast<sec::StructType>(type)) {
    std::optional<FieldPlacement> placement = structPlacement(structType);
    return placement ? placement->type : Type();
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

// P24-44/45 (package24 §§ 35(4), 36-38; lowering v20 §§ 4-7): in a schema-20
// module the sec.layouts records are the authority for the physical
// representation. The earlier passes keep each record's type in step with
// the IR (convertLayoutTableTypes), so every complete record of a type this
// pass represents must be realized exactly by the physical type it selects
// under the target data layout: alignment and stride, every struct field at
// its recorded offset, fixed arrays at the recorded count and element
// stride, and each variant at its recorded tag (the variant index) with its
// payload in the shared area at the recorded offset. A difference is a
// refusal, never a silent second layout.
LogicalResult realizesResolvedLayouts(ModuleOp module) {
  auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
  if (!table)
    return success();
  if (!currentFacts || !currentFacts->dataLayout)
    return module.emitError("sec.layouts requires sec.target_data_layout to check the native representation");
  auto integer = [](DictionaryAttr record, StringRef name) -> int64_t {
    auto value = record.getAs<IntegerAttr>(name);
    return value ? value.getInt() : -1;
  };
  for (NamedAttribute entry : table) {
    auto record = cast<DictionaryAttr>(entry.getValue());
    if (cast<StringAttr>(record.get("completeness")).getValue() != "complete")
      continue;
    Type semantic = cast<TypeAttr>(record.get("type")).getValue();
    Type physical = physicalType(semantic);
    // An explicit placement (struct.md § 15A) is realized or refused, never
    // left to a later generic failure: overlapping or oversized offsets
    // have no padded representation.
    if (!physical && record.get("placement"))
      return module.emitError() << "explicit placement of layout " << entry.getName() << " (" << semantic
                                << ") cannot be realized: its fields overlap, exceed its size or are not represented";
    if (!physical)
      continue;
    LLVM::TypeToLLVMIRTranslator translator(currentFacts->context);
    llvm::Type *translated = translator.translateType(physical);
    if (!translated)
      continue;
    const llvm::DataLayout &dataLayout = *currentFacts->dataLayout;
    auto fail = [&]() -> InFlightDiagnostic {
      return module.emitError() << "native representation " << physical << " of layout " << entry.getName() << " ("
                                << semantic << ") ";
    };
    // An explicit (packed) struct is aligned by its placement, not by the
    // packed type's alignment 1 (struct.md § 15A).
    std::optional<std::pair<uint64_t, uint64_t>> placed = placedSizeAlign(semantic);
    int64_t align = placed ? static_cast<int64_t>(placed->second) : -1;
    int64_t stride = static_cast<int64_t>(dataLayout.getTypeAllocSize(translated).getFixedValue());
    if (align != integer(record, "align") || stride != integer(record, "stride"))
      return fail() << "has alignment " << align << " and stride " << stride << ", the resolved layout "
                    << integer(record, "align") << " and " << integer(record, "stride");
    if (auto offsets = record.getAs<ArrayAttr>("field_offsets")) {
      auto structType = dyn_cast<llvm::StructType>(translated);
      auto semanticStruct = dyn_cast<sec::StructType>(semantic);
      std::optional<FieldPlacement> placement =
          semanticStruct ? structPlacement(semanticStruct) : std::nullopt;
      if (!structType || !placement || placement->positions.size() != offsets.size())
        return fail() << "does not have the " << offsets.size() << " resolved fields";
      const llvm::StructLayout *fields = dataLayout.getStructLayout(structType);
      for (auto [index, offset] : llvm::enumerate(offsets)) {
        int64_t placed = static_cast<int64_t>(fields->getElementOffset(placement->positions[index]));
        if (placed != cast<IntegerAttr>(offset).getInt())
          return fail() << "places field " << index << " at " << placed << ", the resolved layout at "
                        << cast<IntegerAttr>(offset).getInt();
      }
    }
    if (record.get("element_count")) {
      auto arrayType = dyn_cast<llvm::ArrayType>(translated);
      int64_t elementStride =
          arrayType ? static_cast<int64_t>(dataLayout.getTypeAllocSize(arrayType->getElementType()).getFixedValue()) : -1;
      if (!arrayType || static_cast<int64_t>(arrayType->getNumElements()) != integer(record, "element_count") ||
          elementStride != integer(record, "element_stride"))
        return fail() << "does not hold " << integer(record, "element_count") << " elements at the resolved stride "
                      << integer(record, "element_stride");
    }
    if (auto variants = record.getAs<ArrayAttr>("variants")) {
      std::optional<TaggedLayout> tagged = taggedLayout(semantic);
      if (!tagged)
        return fail() << "has no tagged layout";
      auto structType = cast<llvm::StructType>(translated);
      int64_t area = tagged->hasPayloadArea()
                         ? static_cast<int64_t>(dataLayout.getStructLayout(structType)->getElementOffset(1))
                         : -1;
      for (Attribute item : variants) {
        auto variant = cast<DictionaryAttr>(item);
        if (integer(variant, "tag") != integer(variant, "index"))
          return fail() << "tags variant " << integer(variant, "index") << " with its index, the resolved layout with "
                        << integer(variant, "tag");
        if (area >= 0 && tagged->payloadTypes.count(static_cast<uint32_t>(integer(variant, "index"))) &&
            area != integer(variant, "offset"))
          return fail() << "places the payload of variant " << integer(variant, "index") << " at " << area
                        << ", the resolved layout at " << integer(variant, "offset");
      }
    }
  }
  return success();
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
    auto structType = dyn_cast<sec::StructType>(op.getResult().getType());
    std::optional<FieldPlacement> placement =
        structType ? structPlacement(structType) : std::nullopt;
    auto type = placement ? dyn_cast<LLVM::LLVMStructType>(placement->type) : LLVM::LLVMStructType();
    if (!type || placement->overlapping || placement->positions.size() != adaptor.getFields().size())
      return failure();
    Location location = op.getLoc();
    // Explicit padding stays undefined: it has no semantic content.
    Value value = rewriter.create<LLVM::UndefOp>(location, type);
    for (auto [index, field] : llvm::enumerate(adaptor.getFields())) {
      int64_t position = placement->positions[index];
      value = rewriter.create<LLVM::InsertValueOp>(
          location, value, bridge(rewriter, location, field, type.getBody()[position]),
          ArrayRef<int64_t>{position});
    }
    rewriter.replaceOp(op, value);
    return success();
  }
};

// Whether a struct type is a C union.
bool overlappingMembers(Type type) {
  auto structType = dyn_cast<sec::StructType>(type);
  std::optional<FieldPlacement> placement = structType ? structPlacement(structType) : std::nullopt;
  return placement && placement->overlapping;
}

// The address of a stack copy of a C union value. Every member starts at it.
Value overlappingSlot(ConversionPatternRewriter &rewriter, Operation *op, Type type, Value value) {
  std::optional<FieldPlacement> placement = structPlacement(cast<sec::StructType>(type));
  Value slot = entrySlot(rewriter, op, placement->type);
  if (!slot)
    return Value();
  slot.getDefiningOp<LLVM::AllocaOp>().setAlignment(placement->align);
  rewriter.create<LLVM::StoreOp>(op->getLoc(), value, slot);
  return slot;
}

// A C union starts as zero bytes with one member written over them.
class ForeignUnionConstructLowering : public OpConversionPattern<sec::ForeignUnionConstructOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ForeignUnionConstructOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type type = op.getResult().getType();
    Type member = physicalType(op.getMember().getType());
    if (!member)
      return failure();
    if (!overlappingMembers(type))
      return op.emitOpError("requires a layout record with overlapping members");
    Location location = op.getLoc();
    Type physical = physicalType(type);
    Value slot = overlappingSlot(rewriter, op, type, rewriter.create<LLVM::ZeroOp>(location, physical));
    if (!slot)
      return failure();
    rewriter.create<LLVM::StoreOp>(location, bridge(rewriter, location, adaptor.getMember(), member), slot);
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, physical, slot);
    return success();
  }
};

Value constantStaticAddress(ConversionPatternRewriter &rewriter, Value value);
Value loadStaticElement(ConversionPatternRewriter &rewriter, Value value, Type element);

class StructExtractLowering : public OpConversionPattern<sec::StructExtractOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StructExtractOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<int64_t> position = structElementPosition(op.getSource().getType(), op.getField());
    Type converted = getTypeConverter()->convertType(op.getResult().getType());
    if (!position || !converted)
      return failure();
    if (Value element = loadStaticElement(rewriter, op.getResult(), physicalType(op.getResult().getType()))) {
      rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), element, converted));
      return success();
    }
    if (overlappingMembers(op.getSource().getType())) {
      Type member = physicalType(op.getResult().getType());
      Value slot = member ? overlappingSlot(rewriter, op, op.getSource().getType(), adaptor.getSource()) : Value();
      if (!slot)
        return failure();
      Value read = rewriter.create<LLVM::LoadOp>(op.getLoc(), member, slot);
      rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), read, converted));
      return success();
    }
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
    std::optional<int64_t> position = structElementPosition(op.getSource().getType(), op.getField());
    auto type = dyn_cast_or_null<LLVM::LLVMStructType>(physicalType(op.getSource().getType()));
    if (!position || !type)
      return failure();
    if (overlappingMembers(op.getSource().getType())) {
      Type member = physicalType(op.getReplacement().getType());
      Value slot = member ? overlappingSlot(rewriter, op, op.getSource().getType(), adaptor.getSource()) : Value();
      if (!slot)
        return failure();
      rewriter.create<LLVM::StoreOp>(op.getLoc(), bridge(rewriter, op.getLoc(), adaptor.getReplacement(), member), slot);
      rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, type, slot);
      return success();
    }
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
    auto structType = dyn_cast<sec::StructType>(op.getSource().getType());
    std::optional<FieldPlacement> placement =
        structType ? structPlacement(structType) : std::nullopt;
    if (!placement || placement->overlapping || placement->positions.size() != op.getFields().size())
      return failure();
    SmallVector<Value> fields;
    for (auto [index, result] : llvm::enumerate(op.getFields())) {
      Type converted = getTypeConverter()->convertType(result.getType());
      if (!converted)
        return failure();
      Value element = rewriter.create<LLVM::ExtractValueOp>(
          op.getLoc(), adaptor.getSource(), ArrayRef<int64_t>{placement->positions[index]});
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

// Plain numeric data: integers and floats, and fixed arrays and structs of
// them. Their all-zero bit pattern is every scalar's representation default
// (default_values.md §§ 5.1-5.5: 0, false, 0.0, zero char and rune).
bool plainNumericData(Type type) {
  if (isa<IntegerType, FloatType>(type))
    return true;
  if (auto array = dyn_cast<LLVM::LLVMArrayType>(type))
    return plainNumericData(array.getElementType());
  if (auto structure = dyn_cast<LLVM::LLVMStructType>(type))
    return llvm::all_of(structure.getBody(), plainNumericData);
  return false;
}

// array.default (P14 § 25): without an operand every element takes its
// representation default, the zero bit pattern; the template form copies its
// one plain element default into every element in increasing index order.
class ArrayDefaultLowering : public OpConversionPattern<sec::ArrayDefaultOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayDefaultOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto type = dyn_cast_or_null<LLVM::LLVMArrayType>(physicalType(op.getResult().getType()));
    if (!type || !plainNumericData(type))
      return failure();
    Location location = op.getLoc();
    if (!adaptor.getElementDefault()) {
      rewriter.replaceOpWithNewOp<LLVM::ZeroOp>(op, type);
      return success();
    }
    Value item = bridge(rewriter, location, adaptor.getElementDefault(), type.getElementType());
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

// The bounds test of `index` against fixed array `arrayType`, for a value
// (sec.array.index_in_bounds) or a Place (sec.place.array_index_in_bounds).
LogicalResult lowerIndexInBounds(ConversionPatternRewriter &rewriter, Operation *op, Type arrayType,
                                 Value convertedIndex, bool indexSigned);

class ArrayIndexInBoundsLowering : public OpConversionPattern<sec::ArrayIndexInBoundsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ArrayIndexInBoundsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    return lowerIndexInBounds(rewriter, op, op.getArray().getType(), adaptor.getIndex(), op.getIndexSigned());
  }
};

class PlaceArrayIndexInBoundsLowering : public OpConversionPattern<sec::PlaceArrayIndexInBoundsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::PlaceArrayIndexInBoundsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type array = cast<sec::PlaceType>(op.getBase().getType()).getElementType();
    while (auto named = dyn_cast<sec::NamedType>(array))
      array = named.getBase();
    return lowerIndexInBounds(rewriter, op, array, adaptor.getIndex(), op.getIndexSigned());
  }
};

LogicalResult lowerIndexInBounds(ConversionPatternRewriter &rewriter, Operation *op, Type arrayType,
                                 Value convertedIndex, bool indexSigned) {
  {
    auto array = dyn_cast<sec::ArrayType>(arrayType);
    std::optional<uint64_t> length = array ? fixedArrayLength(array) : std::nullopt;
    Location location = op->getLoc();
    Value index = signless(rewriter, location, convertedIndex);
    if (!length || !index)
      return failure();
    auto carrier = cast<IntegerType>(index.getType());
    // A length the index type cannot reach admits every non-negative index.
    APInt bound(carrier.getWidth(), *length, /*isSigned=*/false, /*implicitTrunc=*/true);
    bool fits = carrier.getWidth() >= 64 ||
                *length < (uint64_t(1) << (carrier.getWidth() - (indexSigned ? 1 : 0)));
    Value zero = rewriter.create<LLVM::ConstantOp>(location, carrier, rewriter.getIntegerAttr(carrier, 0));
    Value inBounds;
    if (fits) {
      Value limit = rewriter.create<LLVM::ConstantOp>(location, carrier, rewriter.getIntegerAttr(carrier, bound));
      inBounds = rewriter.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::ult, index, limit);
    } else {
      inBounds = rewriter.create<LLVM::ConstantOp>(location, rewriter.getI1Type(), rewriter.getBoolAttr(true));
    }
    if (indexSigned) {
      // ult already rejects negative indices when the bound fits; otherwise
      // only the sign matters.
      Value nonNegative = rewriter.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::sge, index, zero);
      inBounds = rewriter.create<LLVM::AndOp>(location, inBounds, nonNegative);
    }
    rewriter.replaceOp(op, inBounds);
    return success();
  }
}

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

// The element index extended to i64; bounds are already established.
Value elementOffset(ConversionPatternRewriter &rewriter, Location location, Value index) {
  Value offset = signless(rewriter, location, index);
  if (!offset)
    return Value();
  unsigned width = cast<IntegerType>(offset.getType()).getWidth();
  if (width < 64)
    return rewriter.create<LLVM::ZExtOp>(location, rewriter.getI64Type(), offset);
  if (width > 64)
    return rewriter.create<LLVM::TruncOp>(location, rewriter.getI64Type(), offset);
  return offset;
}

// The address of a value projected from an immutable static aggregate, or
// null: static.load, then array.extract and struct.extract steps. The static
// never changes, so reading the element at its use equals reading it from the
// copied aggregate (static.md §§ 15-16).
Value constantStaticAddress(ConversionPatternRewriter &rewriter, Value value) {
  Operation *op = value.getDefiningOp();
  if (!op)
    return Value();
  Location location = op->getLoc();
  auto pointer = LLVM::LLVMPointerType::get(rewriter.getContext());
  if (auto load = dyn_cast<sec::StaticLoadOp>(op))
    return load->hasAttr("sec.static_constant")
               ? Value(rewriter.create<LLVM::AddressOfOp>(location, pointer, load.getGlobal()))
               : Value();
  if (auto extract = dyn_cast<sec::ArrayExtractOp>(op)) {
    Type type = physicalType(extract.getArray().getType());
    Value base = type ? constantStaticAddress(rewriter, extract.getArray()) : Value();
    Value index = base ? rewriter.getRemappedValue(extract.getIndex()) : Value();
    Value offset = index ? elementOffset(rewriter, location, index) : Value();
    return offset ? Value(rewriter.create<LLVM::GEPOp>(location, pointer, type, base, ArrayRef<LLVM::GEPArg>{0, offset}))
                  : Value();
  }
  if (auto extract = dyn_cast<sec::StructExtractOp>(op)) {
    auto structType = dyn_cast<sec::StructType>(extract.getSource().getType());
    std::optional<FieldPlacement> placement = structType ? structPlacement(structType) : std::nullopt;
    if (!placement || extract.getField() >= placement->positions.size())
      return Value();
    Value base = constantStaticAddress(rewriter, extract.getSource());
    return base ? Value(rewriter.create<LLVM::GEPOp>(
                      location, pointer, placement->type, base,
                      ArrayRef<LLVM::GEPArg>{0, static_cast<int32_t>(placement->positions[extract.getField()])}))
                : Value();
  }
  return Value();
}

// Whether an aggregate value is only projected or measured, so none of its
// users needs the whole copy when its address is known.
bool onlyProjected(Value value) {
  return llvm::all_of(value.getUsers(), [](Operation *user) {
    return isa<sec::ArrayExtractOp, sec::StructExtractOp, sec::ArrayLenOp, sec::ArrayIndexInBoundsOp>(user);
  });
}

// Whether a projection crosses a packed record, whose fields carry no
// natural alignment (struct.md § 15A).
bool crossesPacked(Value value) {
  for (Operation *op = value.getDefiningOp(); op; op = op->getOperand(0).getDefiningOp()) {
    if (isa<sec::StaticLoadOp>(op))
      return false;
    auto body = dyn_cast_or_null<LLVM::LLVMStructType>(physicalType(op->getOperand(0).getType()));
    if (body && body.isPacked())
      return true;
  }
  return false;
}

// Reads a projection of an immutable static at its address, or null when the
// value is no such projection. An aggregate step whose users only project it
// further reads nothing: they address the static themselves.
Value loadStaticElement(ConversionPatternRewriter &rewriter, Value value, Type element) {
  if (!element)
    return Value();
  Value root = value;
  while (Operation *step = root.getDefiningOp()) {
    if (!isa<sec::ArrayExtractOp, sec::StructExtractOp>(step))
      break;
    root = step->getOperand(0);
  }
  auto load = root.getDefiningOp<sec::StaticLoadOp>();
  if (!load || !load->hasAttr("sec.static_constant"))
    return Value();
  if (isa<LLVM::LLVMArrayType, LLVM::LLVMStructType>(element) && onlyProjected(value))
    return rewriter.create<LLVM::UndefOp>(value.getLoc(), element);
  Value address = constantStaticAddress(rewriter, value);
  if (!address)
    return Value();
  return rewriter.create<LLVM::LoadOp>(value.getLoc(), element, address, crossesPacked(value) ? 1 : 0);
}

class StaticLoadLowering : public OpConversionPattern<sec::StaticLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StaticLoadOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type type = getTypeConverter()->convertType(op.getResult().getType());
    if (!type)
      return failure();
    if (op->hasAttr("sec.static_constant") && onlyProjected(op.getResult())) {
      rewriter.replaceOpWithNewOp<LLVM::UndefOp>(op, type);
      return success();
    }
    Value address = rewriter.create<LLVM::AddressOfOp>(
        op.getLoc(), LLVM::LLVMPointerType::get(rewriter.getContext()), op.getGlobal());
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, type, address);
    return success();
  }
};

class StaticStoreLowering : public OpConversionPattern<sec::StaticStoreOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StaticStoreOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Value address = rewriter.create<LLVM::AddressOfOp>(
        op.getLoc(), LLVM::LLVMPointerType::get(rewriter.getContext()), op.getGlobal());
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), address);
    return success();
  }
};

// Appends the leaves of a scalar-array initializer in index order.
bool flattenLeaves(Attribute tree, Type scalar, SmallVectorImpl<Attribute> &leaves) {
  if (auto items = dyn_cast<ArrayAttr>(tree))
    return llvm::all_of(items, [&](Attribute item) { return flattenLeaves(item, scalar, leaves); });
  auto leaf = dyn_cast<StringAttr>(tree);
  if (!leaf)
    return false;
  StringRef text = leaf.getValue();
  if (auto floatType = dyn_cast<FloatType>(scalar)) {
    APInt bits;
    if (!text.consume_front("bits:") || text.getAsInteger(10, bits) || bits.getActiveBits() > floatType.getWidth())
      return false;
    leaves.push_back(FloatAttr::get(scalar, APFloat(floatType.getFloatSemantics(), bits.zextOrTrunc(floatType.getWidth()))));
    return true;
  }
  auto integer = dyn_cast<IntegerType>(scalar);
  if (!integer)
    return false;
  APInt value = text == "true"    ? APInt(integer.getWidth(), 1)
                : text == "false" ? APInt(integer.getWidth(), 0)
                                  : APInt(integer.getWidth(), text, 10);
  leaves.push_back(IntegerAttr::get(scalar, value));
  return true;
}

// The constant attribute of a scalar or of nested fixed arrays of one scalar.
Attribute scalarInitializer(Type physical, Attribute tree) {
  SmallVector<int64_t> shape;
  Type scalar = physical;
  while (auto array = dyn_cast<LLVM::LLVMArrayType>(scalar)) {
    shape.push_back(array.getNumElements());
    scalar = array.getElementType();
  }
  if (!isa<IntegerType, FloatType>(scalar))
    return Attribute();
  SmallVector<Attribute> leaves;
  if (!flattenLeaves(tree, scalar, leaves))
    return Attribute();
  if (shape.empty())
    return leaves.size() == 1 ? leaves.front() : Attribute();
  auto tensor = RankedTensorType::get(shape, scalar);
  if (static_cast<int64_t>(leaves.size()) != tensor.getNumElements())
    return Attribute();
  return DenseElementsAttr::get(tensor, leaves);
}

// Builds a static initializer value inside a global's constant region; the
// semantic type gives each struct field its physical position, and padding
// stays zero.
Value buildStaticInitializer(OpBuilder &builder, Location location, Type semantic, Attribute tree) {
  while (auto named = dyn_cast<sec::NamedType>(semantic))
    semantic = named.getBase();
  Type physical = physicalType(semantic);
  if (!physical)
    return Value();
  if (Attribute constant = scalarInitializer(physical, tree))
    return builder.create<LLVM::ConstantOp>(location, physical, constant);
  if (Value decimal = sec::buildDecimalConstant(builder, location, physical, tree))
    return decimal;
  if (auto leaf = dyn_cast<DictionaryAttr>(tree)) {
    // A string is its {data, bytes} descriptor over a literal global
    // (layout.md § 20(6)); an empty one keeps the null address.
    auto bytes = leaf.getAs<IntegerAttr>("bytes");
    auto descriptor = dyn_cast<LLVM::LLVMStructType>(physical);
    auto axes = leaf.getAs<IntegerAttr>("axis_count");
    if (!bytes || !descriptor || descriptor.getBody().size() != (axes ? 3u : 2u) || !isa<IntegerType>(descriptor.getBody()[1]))
      return Value();
    Value text = builder.create<LLVM::ZeroOp>(location, physical);
    if (auto literal = leaf.getAs<FlatSymbolRefAttr>("literal"))
      text = builder.create<LLVM::InsertValueOp>(
          location, text, builder.create<LLVM::AddressOfOp>(location, descriptor.getBody()[0], literal),
          ArrayRef<int64_t>{0});
    Value count = builder.create<LLVM::ConstantOp>(
        location, descriptor.getBody()[1], IntegerAttr::get(descriptor.getBody()[1], bytes.getInt()));
    text = builder.create<LLVM::InsertValueOp>(location, text, count, ArrayRef<int64_t>{1});
    if (!axes)
      return text;
    // A dimension adds its axis count (layout.md § 20(10)).
    count = builder.create<LLVM::ConstantOp>(
        location, descriptor.getBody()[2], IntegerAttr::get(descriptor.getBody()[2], axes.getInt()));
    return builder.create<LLVM::InsertValueOp>(location, text, count, ArrayRef<int64_t>{2});
  }
  auto items = dyn_cast<ArrayAttr>(tree);
  if (!items)
    return Value();
  Value value = builder.create<LLVM::ZeroOp>(location, physical);
  auto insert = [&](Type component, Attribute item, int64_t position) {
    Value part = buildStaticInitializer(builder, location, component, item);
    if (part)
      value = builder.create<LLVM::InsertValueOp>(location, value, part, ArrayRef<int64_t>{position});
    return static_cast<bool>(part);
  };
  if (auto array = dyn_cast<sec::ArrayType>(semantic)) {
    for (auto [index, item] : llvm::enumerate(items))
      if (!insert(array.getElementType(), item, index))
        return Value();
    return value;
  }
  auto structType = dyn_cast<sec::StructType>(semantic);
  std::optional<FieldPlacement> placement = structType ? structPlacement(structType) : std::nullopt;
  if (!placement || placement->positions.size() != items.size())
    return Value();
  for (auto [index, item] : llvm::enumerate(items))
    if (!insert(cast<sec::StructFieldAttr>(structType.getFields()[index]).getType(), item, placement->positions[index]))
      return Value();
  return value;
}

// Whether a value of this type holds a Result or union anywhere, so that the
// bytes of its initializer depend on the active variant.
bool holdsTagged(Type semantic) {
  while (auto named = dyn_cast<sec::NamedType>(semantic))
    semantic = named.getBase();
  if (isa<sec::ResultType, sec::UnionType>(semantic))
    return true;
  if (auto array = dyn_cast<sec::ArrayType>(semantic))
    return holdsTagged(array.getElementType());
  if (auto structType = dyn_cast<sec::StructType>(semantic))
    return llvm::any_of(structType.getFields(), [](Attribute field) {
      return holdsTagged(cast<sec::StructFieldAttr>(field).getType());
    });
  return false;
}

// The byte offset of one element of a physical struct on the target.
std::optional<uint64_t> elementOffset(LLVM::LLVMStructType type, unsigned position) {
  if (!currentFacts || !currentFacts->dataLayout)
    return std::nullopt;
  LLVM::TypeToLLVMIRTranslator translator(currentFacts->context);
  auto *translated = dyn_cast_or_null<llvm::StructType>(translator.translateType(type));
  if (!translated || position >= translated->getNumElements())
    return std::nullopt;
  return currentFacts->dataLayout->getStructLayout(translated)->getElementOffset(position).getFixedValue();
}

// Places constant parts at their byte offsets in a packed struct of `size`
// bytes whose padding is zero.
Value assembleStatic(OpBuilder &builder, Location location, ArrayRef<std::pair<uint64_t, Value>> parts, uint64_t size) {
  MLIRContext *context = builder.getContext();
  auto byte = IntegerType::get(context, 8);
  SmallVector<Type> elements;
  SmallVector<int64_t> positions;
  uint64_t end = 0;
  for (auto [offset, part] : parts) {
    std::optional<std::pair<uint64_t, uint64_t>> facts = currentFacts->sizeAlign(part.getType());
    if (!facts || offset < end)
      return Value();
    if (offset > end)
      elements.push_back(LLVM::LLVMArrayType::get(byte, offset - end));
    positions.push_back(static_cast<int64_t>(elements.size()));
    elements.push_back(part.getType());
    end = offset + facts->first;
  }
  if (end > size)
    return Value();
  if (end < size)
    elements.push_back(LLVM::LLVMArrayType::get(byte, size - end));
  Value value = builder.create<LLVM::ZeroOp>(location, LLVM::LLVMStructType::getLiteral(context, elements, /*isPacked=*/true));
  for (auto [part, position] : llvm::zip(parts, positions))
    value = builder.create<LLVM::InsertValueOp>(location, value, part.second, ArrayRef<int64_t>{position});
  return value;
}

// Builds a static initializer that holds a Result or union. The shared
// payload area has one physical type for every variant, so the constant
// spells the active variant's own bytes at the same offsets instead: its tag,
// its payload and zero padding (layout.md §§ 15(9), 16(5)).
Value buildTaggedStatic(OpBuilder &builder, Location location, Type semantic, Attribute tree) {
  while (auto named = dyn_cast<sec::NamedType>(semantic))
    semantic = named.getBase();
  std::optional<std::pair<uint64_t, uint64_t>> facts = placedSizeAlign(semantic);
  if (!facts)
    return Value();
  if (!holdsTagged(semantic))
    return buildStaticInitializer(builder, location, semantic, tree);
  SmallVector<std::pair<uint64_t, Value>> parts;
  auto add = [&](std::optional<uint64_t> offset, Type component, Attribute item) {
    Value part = offset ? buildTaggedStatic(builder, location, component, item) : Value();
    if (part)
      parts.emplace_back(*offset, part);
    return static_cast<bool>(part);
  };
  // Named fields placed like a struct of them.
  auto addFields = [&](uint64_t base, ArrayRef<Type> fields, const FieldPlacement &placement, Attribute item) {
    auto items = dyn_cast<ArrayAttr>(item);
    auto physical = dyn_cast<LLVM::LLVMStructType>(placement.type);
    if (!items || !physical || items.size() != fields.size())
      return false;
    for (auto [index, field] : llvm::enumerate(fields)) {
      std::optional<uint64_t> offset = elementOffset(physical, placement.positions[index]);
      if (!offset || !add(base + *offset, field, items[index]))
        return false;
    }
    return true;
  };
  if (auto array = dyn_cast<sec::ArrayType>(semantic)) {
    auto items = dyn_cast<ArrayAttr>(tree);
    std::optional<std::pair<uint64_t, uint64_t>> element = placedSizeAlign(array.getElementType());
    if (!items || !element)
      return Value();
    for (auto [index, item] : llvm::enumerate(items))
      if (!add(index * element->first, array.getElementType(), item))
        return Value();
    return assembleStatic(builder, location, parts, facts->first);
  }
  if (auto structType = dyn_cast<sec::StructType>(semantic)) {
    SmallVector<Type> fields;
    for (Attribute field : structType.getFields())
      fields.push_back(cast<sec::StructFieldAttr>(field).getType());
    std::optional<FieldPlacement> placement = structPlacement(structType);
    if (!placement || !addFields(0, fields, *placement, tree))
      return Value();
    return assembleStatic(builder, location, parts, facts->first);
  }
  auto leaf = dyn_cast<DictionaryAttr>(tree);
  auto name = leaf ? leaf.getAs<StringAttr>("variant") : StringAttr();
  std::optional<TaggedLayout> layout = taggedLayout(semantic);
  if (!name || !layout)
    return Value();
  std::optional<uint32_t> key;
  Type payload;
  SmallVector<Type> fields;
  if (auto result = dyn_cast<sec::ResultType>(semantic)) {
    key = name == "Ok" ? 0 : 1;
    payload = *key == 0 ? result.getSuccessType() : result.getErrorType();
  } else {
    for (Attribute attribute : cast<sec::UnionType>(semantic).getVariants()) {
      auto variant = cast<sec::UnionVariantAttr>(attribute);
      if (variant.getName() != name)
        continue;
      key = variant.getIndex();
      payload = variant.getPayload();
      for (Attribute field : variant.getFields())
        fields.push_back(cast<sec::UnionFieldAttr>(field).getType());
    }
  }
  if (!key)
    return Value();
  parts.emplace_back(0, builder.create<LLVM::ConstantOp>(location, layout->tagType, IntegerAttr::get(layout->tagType, *key)));
  if (Attribute item = leaf.get("payload")) {
    std::optional<uint64_t> area = elementOffset(layout->structType, 1);
    if (!area)
      return Value();
    if (!fields.empty()) {
      std::optional<FieldPlacement> placement = placeFields(builder.getContext(), fields, std::nullopt, std::nullopt);
      if (!placement || !addFields(*area, fields, *placement, item))
        return Value();
    } else if (!payload || !add(area, payload, item)) {
      return Value();
    }
  }
  return assembleStatic(builder, location, parts, facts->first);
}

// Every aggregate static sec-lower-static-storage kept becomes one internal
// global of its physical type with a constant initializer.
LogicalResult lowerAggregateStatics(ModuleOp module) {
  SmallVector<sec::StaticGlobalOp> globals;
  module.walk([&](sec::StaticGlobalOp op) { globals.push_back(op); });
  for (sec::StaticGlobalOp global : globals) {
    Type semantic = global.getType();
    while (auto named = dyn_cast<sec::NamedType>(semantic))
      semantic = named.getBase();
    Type physical = physicalType(semantic);
    Attribute tree = global->getAttr("sec.static_initializer");
    auto unsupported = [&] {
      return global.emitError() << "the Sec MLIR -> LLVM track does not lower static storage of " << global.getType() << " yet";
    };
    if (!physical || !tree)
      return unsupported();
    OpBuilder builder(global);
    if (holdsTagged(semantic)) {
      std::optional<std::pair<uint64_t, uint64_t>> facts = placedSizeAlign(semantic);
      if (!facts)
        return unsupported();
      // The value's type follows the active variant, so it is built before the
      // global that owns it.
      auto lowered = builder.create<LLVM::GlobalOp>(global.getLoc(), physical, !global.getIsMutable(),
                                                    sec::staticLinkage(global), global.getSymName(), Attribute());
      Block *block = builder.createBlock(&lowered.getInitializerRegion());
      builder.setInsertionPointToStart(block);
      Value value = buildTaggedStatic(builder, global.getLoc(), semantic, tree);
      if (!value)
        return unsupported();
      builder.create<LLVM::ReturnOp>(global.getLoc(), value);
      lowered.setGlobalType(value.getType());
      lowered.setAlignment(facts->second);
      global.erase();
      continue;
    }
    Attribute constant = scalarInitializer(physical, tree);
    auto lowered = builder.create<LLVM::GlobalOp>(global.getLoc(), physical, !global.getIsMutable(),
                                                  sec::staticLinkage(global), global.getSymName(), constant);
    if (auto structType = dyn_cast<sec::StructType>(semantic))
      if (std::optional<FieldPlacement> placement = structPlacement(structType); placement && placement->align)
        lowered.setAlignment(placement->align);
    if (!constant) {
      Block *block = builder.createBlock(&lowered.getInitializerRegion());
      builder.setInsertionPointToStart(block);
      Value value = buildStaticInitializer(builder, global.getLoc(), semantic, tree);
      if (!value)
        return unsupported();
      builder.create<LLVM::ReturnOp>(global.getLoc(), value);
    }
    global.erase();
  }
  return success();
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
    if (Value element = loadStaticElement(rewriter, op.getResult(), type.getElementType())) {
      rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), element, converted));
      return success();
    }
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
// P24-46 (package24 §§ 35(5), 36-37; lowering v20 §§ 9-10): a Place rooted
// in local aggregate storage is the address of its storage slot; each
// sec.repr projection adds the recorded byte offset (field, variant payload)
// or index x recorded stride (element, on its verified bounds edge), never a
// backend-derived offset. The alignment a load or store claims is what the
// chain proves: the slot's ABI alignment reduced by every offset and stride,
// and at most the accessed type's own alignment, so a field below its natural
// alignment is accessed unaligned instead of being claimed aligned.
uint64_t lowestSetBit(uint64_t value) {
  return value == 0 ? std::numeric_limits<uint64_t>::max() : value & (~value + 1);
}

std::optional<uint64_t> provenAlignment(Value place) {
  Operation *definition = place.getDefiningOp();
  if (auto root = dyn_cast_or_null<sec::PlaceStorageOp>(definition)) {
    Type element = cast<sec::StorageType>(root.getStorage().getType()).getElementType();
    auto facts = placedSizeAlign(element);
    return facts ? std::optional<uint64_t>(facts->second) : std::nullopt;
  }
  uint64_t step = 0;
  Value base;
  if (auto field = dyn_cast_or_null<sec::ReprProjectFieldOp>(definition))
    step = lowestSetBit(field.getOffset()), base = field.getBase();
  else if (auto element = dyn_cast_or_null<sec::ReprProjectElementOp>(definition))
    step = lowestSetBit(element.getStride()), base = element.getBase();
  else if (auto variant = dyn_cast_or_null<sec::ReprProjectVariantOp>(definition))
    step = lowestSetBit(variant.getOffset()), base = variant.getBase();
  else
    return std::nullopt;
  std::optional<uint64_t> alignment = provenAlignment(base);
  return alignment ? std::optional<uint64_t>(std::min(*alignment, step)) : std::nullopt;
}

// The physical type and claimed alignment of an access to `place`.
std::optional<std::pair<Type, uint64_t>> accessFacts(Value place) {
  Type element = cast<sec::PlaceType>(place.getType()).getElementType();
  Type physical = physicalType(element);
  auto facts = placedSizeAlign(element);
  std::optional<uint64_t> proven = provenAlignment(place);
  if (!facts || !proven)
    return std::nullopt;
  return std::make_pair(physical, std::min(facts->second, *proven));
}

Value byteAddress(ConversionPatternRewriter &rewriter, Location location, Value base, Value offset) {
  return rewriter.create<LLVM::GEPOp>(location, LLVM::LLVMPointerType::get(rewriter.getContext()),
                                      rewriter.getI8Type(), base, ValueRange{offset});
}

Value i64Constant(ConversionPatternRewriter &rewriter, Location location, int64_t value) {
  return rewriter.create<LLVM::ConstantOp>(location, rewriter.getI64Type(), rewriter.getI64IntegerAttr(value));
}

class PlaceStorageLowering : public OpConversionPattern<sec::PlaceStorageOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::PlaceStorageOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (op.getAddressSpace() != "ordinary" || !isa<LLVM::LLVMPointerType>(adaptor.getStorage().getType()))
      return failure();
    rewriter.replaceOp(op, adaptor.getStorage());
    return success();
  }
};

class ReprProjectFieldLowering : public OpConversionPattern<sec::ReprProjectFieldOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprProjectFieldOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location location = op.getLoc();
    rewriter.replaceOp(op, byteAddress(rewriter, location, adaptor.getBase(),
                                       i64Constant(rewriter, location, op.getOffset())));
    return success();
  }
};

class ReprProjectVariantLowering : public OpConversionPattern<sec::ReprProjectVariantOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprProjectVariantOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location location = op.getLoc();
    rewriter.replaceOp(op, byteAddress(rewriter, location, adaptor.getBase(),
                                       i64Constant(rewriter, location, op.getOffset())));
    return success();
  }
};

// index x stride on the verified bounds edge: index < N and N x stride is
// the array size, so neither the extension nor the product can wrap.
class ReprProjectElementLowering : public OpConversionPattern<sec::ReprProjectElementOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprProjectElementOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location location = op.getLoc();
    Value index = signless(rewriter, location, adaptor.getIndex());
    if (!index)
      return failure();
    auto carrier = cast<IntegerType>(index.getType());
    if (carrier.getWidth() > 64)
      return failure();
    if (carrier.getWidth() < 64)
      index = rewriter.create<LLVM::ZExtOp>(location, rewriter.getI64Type(), index);
    Value offset = rewriter.create<LLVM::MulOp>(location, index, i64Constant(rewriter, location, op.getStride()));
    rewriter.replaceOp(op, byteAddress(rewriter, location, adaptor.getBase(), offset));
    return success();
  }
};

class ReprLoadValidatedLowering : public OpConversionPattern<sec::ReprLoadValidatedOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprLoadValidatedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto facts = accessFacts(op.getPlace());
    Type converted = getTypeConverter()->convertType(op.getValue().getType());
    if (!facts || !converted || op.getAdmission() != "trivial")
      return failure();
    Value loaded = rewriter.create<LLVM::LoadOp>(op.getLoc(), facts->first, adaptor.getPlace(), facts->second);
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), loaded, converted));
    return success();
  }
};

class ReprStoreValidatedLowering : public OpConversionPattern<sec::ReprStoreValidatedOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprStoreValidatedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto facts = accessFacts(op.getPlace());
    if (!facts)
      return failure();
    Value value = bridge(rewriter, op.getLoc(), adaptor.getValue(), facts->first);
    rewriter.create<LLVM::StoreOp>(op.getLoc(), value, adaptor.getPlace(), facts->second);
    rewriter.eraseOp(op);
    return success();
  }
};

// The ledger records were checked by the layout verifiers; no bits remain.
class ReprDischargeLowering : public OpConversionPattern<sec::ReprDischargeOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprDischargeOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.eraseOp(op);
    return success();
  }
};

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
    // The slot carries the placed alignment: a packed explicit struct is
    // still aligned as its resolved layout requires (struct.md § 15A).
    auto placed = placedSizeAlign(storage.getElementType());
    rewriter.replaceOpWithNewOp<LLVM::AllocaOp>(
        op, LLVM::LLVMPointerType::get(rewriter.getContext()), element, count,
        placed ? static_cast<unsigned>(placed->second) : 0u);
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

class StorageInitEmptyLowering : public OpConversionPattern<sec::StorageInitEmptyOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageInitEmptyOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto empty = sec::emptyUnionState(cast<sec::StorageType>(op.getStorage().getType()).getElementType());
    if (!empty)
      return op.emitError("the tag of this union has no value left for its empty state");
    Value tag = rewriter.create<LLVM::ConstantOp>(
        op.getLoc(), empty->first, rewriter.getIntegerAttr(empty->first, empty->second));
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, tag, adaptor.getStorage());
    return success();
  }
};

class StorageIsEmptyLowering : public OpConversionPattern<sec::StorageIsEmptyOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageIsEmptyOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto empty = sec::emptyUnionState(cast<sec::StorageType>(op.getStorage().getType()).getElementType());
    if (!empty)
      return op.emitError("the tag of this union has no value left for its empty state");
    Value tag = rewriter.create<LLVM::LoadOp>(op.getLoc(), empty->first, adaptor.getStorage());
    Value state = rewriter.create<LLVM::ConstantOp>(
        op.getLoc(), empty->first, rewriter.getIntegerAttr(empty->first, empty->second));
    rewriter.replaceOpWithNewOp<LLVM::ICmpOp>(op, LLVM::ICmpPredicate::eq, tag, state);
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

// A named fixed array, struct or union carries only nominal identity over the
// aggregate it names.
bool isNamedAggregateConvert(Operation *op) {
  auto convert = dyn_cast<sec::NamedConvertOp>(op);
  if (!convert)
    return false;
  Type carrier = convert.getValue().getType();
  while (auto named = dyn_cast<sec::NamedType>(carrier))
    carrier = named.getBase();
  return isa<sec::ArrayType, sec::StructType, sec::UnionType>(carrier);
}

// contracts.md § 9, layout.md § 18: a named fixed array, struct or union is
// the aggregate it names; the checks ran before named.convert, which erases to its operand.
class NamedAggregateConvertLowering : public OpConversionPattern<sec::NamedConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::NamedConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isNamedAggregateConvert(op) ||
        getTypeConverter()->convertType(op.getResult().getType()) != adaptor.getValue().getType())
      return failure();
    rewriter.replaceOp(op, adaptor.getValue());
    return success();
  }
};

bool isTaggedOperation(Operation *op) {
  if (isNamedAggregateConvert(op))
    return true;
  return isa<sec::ResultOkOp, sec::ResultErrOp, sec::ResultIsErrOp,
             sec::ResultUnwrapOkOp, sec::ResultUnwrapErrOp,
             sec::StructConstructOp, sec::ForeignUnionConstructOp, sec::StructExtractOp,
             sec::StructReplaceFieldOp, sec::StructSpreadFieldsOp,
             sec::ArrayConstructOp, sec::ArrayDefaultOp, sec::ArrayFillOp, sec::ArrayLenOp,
             sec::ArrayIndexInBoundsOp, sec::ArrayExtractOp, sec::ArrayReplaceOp,
             sec::UnionConstructOp, sec::UnionIsVariantOp,
             sec::UnionUnwrapPayloadOp, sec::UnionUnwrapFieldOp, sec::PlaceStorageOp,
             sec::PlaceArrayIndexInBoundsOp, sec::ReprProjectFieldOp, sec::ReprProjectElementOp,
             sec::ReprProjectVariantOp, sec::ReprLoadValidatedOp, sec::ReprStoreValidatedOp,
             sec::ReprDischargeOp, sec::StaticLoadOp, sec::StaticStoreOp>(op);
}

// The verified target data layout (sec.target_data_layout) and the complete
// struct records (sec.layouts) of a module; struct records select each
// struct's placement (struct.md § 15A), identical duplicates name the same
// placement.
LogicalResult loadTargetFacts(ModuleOp module, TargetFacts &facts) {
  if (auto dataLayout = module->getAttrOfType<StringAttr>("sec.target_data_layout")) {
    llvm::Expected<llvm::DataLayout> parsed = llvm::DataLayout::parse(dataLayout.getValue());
    if (!parsed)
      return module.emitError() << "invalid sec.target_data_layout: "
                                << llvm::toString(parsed.takeError());
    facts.dataLayout = *parsed;
  }
  if (auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts"))
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      auto completeness = record.getAs<StringAttr>("completeness");
      auto type = record.getAs<TypeAttr>("type");
      if (completeness && completeness.getValue() == "complete" && type &&
          isa<sec::StructType>(type.getValue()) && record.get("field_offsets"))
        facts.structRecords[type.getValue()] = record;
    }
  return success();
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
    if (failed(loadTargetFacts(getOperation(), facts)))
      return signalPassFailure();
    currentFacts = &facts;
    auto reset = llvm::make_scope_exit([] { currentFacts = nullptr; });
    if (failed(realizesResolvedLayouts(getOperation())))
      return signalPassFailure();
    // A Place operation sec-lower-value-representations kept high-level has
    // no address lowering; its recorded reason is the capability gate.
    WalkResult deferred = getOperation().walk([](Operation *op) {
      auto reason = op->getAttrOfType<StringAttr>("sec.repr_deferred");
      if (!reason)
        return WalkResult::advance();
      op->emitError() << "[unsupported-lowering] the Sec MLIR -> LLVM track does not lower '" << op->getName()
                      << "' kept high-level by representation lowering (" << reason.getValue() << ")";
      return WalkResult::interrupt();
    });
    if (deferred.wasInterrupted())
      return signalPassFailure();
    if (failed(lowerAggregateStatics(getOperation())))
      return signalPassFailure();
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
    // P24-46: a Place of a represented type is the address of its storage.
    converter.addConversion([](sec::PlaceType type) -> std::optional<Type> {
      if (!physicalType(type.getElementType()))
        return std::nullopt;
      return Type(LLVM::LLVMPointerType::get(type.getContext()));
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
                 TaggedStorageLoadLowering, StorageInitEmptyLowering, StorageIsEmptyLowering, TaggedFunctionLowering,
                 StructConstructLowering, ForeignUnionConstructLowering, StructExtractLowering,
                 StructReplaceFieldLowering, StructSpreadFieldsLowering,
                 ArrayConstructLowering, ArrayDefaultLowering, ArrayFillLowering, ArrayLenLowering,
                 ArrayIndexInBoundsLowering, ArrayExtractLowering,
                 ArrayReplaceLowering, NamedAggregateConvertLowering, PlaceStorageLowering,
                 PlaceArrayIndexInBoundsLowering, ReprProjectFieldLowering,
                 ReprProjectElementLowering, ReprProjectVariantLowering,
                 ReprLoadValidatedLowering, ReprStoreValidatedLowering,
                 ReprDischargeLowering, StaticLoadLowering, StaticStoreLowering>(converter, context);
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
    // reaches the LLVM finalizer (layout.md § 18). sec-lower-strings bridges
    // raw access to struct/array storage and values the same way
    // (raw_pointers.md §§ 11-12, 17(7)): physical -> semantic -> physical.
    SmallVector<UnrealizedConversionCastOp> casts;
    getOperation()->walk([&](UnrealizedConversionCastOp cast) {
      if (cast->getNumResults() == 1 && cast->getNumOperands() == 1 &&
          isa<sec::NamedType, sec::StorageType, sec::StructType, sec::ArrayType, sec::ResultType,
                  sec::UnionType>(cast.getResult(0).getType()))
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

// The pointee inside !sec.raw_ptr keeps its source scalar types; resolve
// int/uint at the plan's index width and float as f64 (as scalar resolution
// does for the stored value) before placing it.
static Type resolveRawPointee(Type type, unsigned width) {
  MLIRContext *context = type.getContext();
  TypeConverter converter;
  converter.addConversion([](Type type) { return type; });
  sec::addScalarContainerConversions(converter, context);
  converter.addConversion([context, width](sec::IntType) -> Type {
    return IntegerType::get(context, width, IntegerType::Signed);
  });
  converter.addConversion([context, width](sec::UIntType) -> Type {
    return IntegerType::get(context, width, IntegerType::Unsigned);
  });
  converter.addConversion([context](sec::FloatType) -> Type { return Float64Type::get(context); });
  converter.addConversion([context](sec::CharType) -> Type {
    return IntegerType::get(context, 8, IntegerType::Unsigned);
  });
  converter.addConversion([context](sec::RuneType) -> Type {
    return IntegerType::get(context, 32, IntegerType::Unsigned);
  });
  // A string field is its descriptor, a decimal its carrier struct, as the
  // earlier passes have already made them in the stored value.
  converter.addConversion([context, width](sec::StringType) -> Type {
    return LLVM::LLVMStructType::getLiteral(
        context, {LLVM::LLVMPointerType::get(context), IntegerType::get(context, width)});
  });
  // A stored raw pointer is its address (raw_pointers.md § 33).
  converter.addConversion([context](sec::RawPtrType) -> Type { return LLVM::LLVMPointerType::get(context); });
  // An Arena value is {base, cursor, capacity, allocator} (layout.md § 21(8)).
  converter.addConversion([context, width](sec::ArenaType) -> Type {
    auto pointer = LLVM::LLVMPointerType::get(context);
    auto count = IntegerType::get(context, width);
    return LLVM::LLVMStructType::getLiteral(context, {pointer, count, count, pointer});
  });
  converter.addConversion([context](sec::DecimalType) -> Type {
    return LLVM::LLVMStructType::getLiteral(context, {IntegerType::get(context, 64), IntegerType::get(context, 32)});
  });
  converter.addConversion([context](sec::Decimal128Type) -> Type {
    return LLVM::LLVMStructType::getLiteral(context, {IntegerType::get(context, 128), IntegerType::get(context, 32)});
  });
  // An integer enum is its resolved carrier (layout.md § 14(6)).
  converter.addConversion([&converter](sec::EnumType type) -> Type {
    if (type.getRepresentation() != "integer" && type.getRepresentation() != "open-integer")
      return type;
    return converter.convertType(type.getUnderlying());
  });
  Type resolved = converter.convertType(type);
  return resolved ? resolved : type;
}

// The tag type and the value one past the last variant, which marks union
// storage that holds nothing yet (default_values.md § 37); none when the tag
// has no value left.
std::optional<std::pair<IntegerType, uint64_t>> sec::emptyUnionState(Type type) {
  auto union_ = dyn_cast<sec::UnionType>(type);
  if (!union_)
    return std::nullopt;
  uint64_t state = union_.getVariants().size();
  IntegerType tag = tagTypeFor(type.getContext(), state);
  if (state >> tag.getWidth())
    return std::nullopt;
  return std::make_pair(tag, state);
}

// The physical LLVM type of a struct or fixed-array raw-pointer pointee in
// the module's selected placement (layout.md §§ 11-13, struct.md § 15A), or
// null when the value has no represented layout. sec-lower-strings uses it
// so raw Read/Write/Offset move exactly the bytes tagged-value lowering
// places (raw_pointers.md §§ 11-14, 33(3)).
Type sec::rawPointeePhysicalType(ModuleOp module, Type pointee) {
  unsigned width = DataLayout(module).getTypeSizeInBits(IndexType::get(module.getContext())).getFixedValue();
  pointee = resolveRawPointee(pointee, width);
  TargetFacts facts;
  if (failed(loadTargetFacts(module, facts)))
    return Type();
  TargetFacts *previous = currentFacts;
  currentFacts = &facts;
  Type physical = physicalType(pointee);
  currentFacts = previous;
  return physical;
}

// The LLVM element position of a struct pointee's field (declaration
// ordinal) in the same placement, or -1 when unplaced; an explicit
// placement's padding elements make it differ from the ordinal.
int64_t sec::rawPointeeFieldPosition(ModuleOp module, Type pointee, unsigned ordinal) {
  unsigned width = DataLayout(module).getTypeSizeInBits(IndexType::get(module.getContext())).getFixedValue();
  auto structType = dyn_cast<sec::StructType>(resolveRawPointee(pointee, width));
  if (!structType || ordinal >= structType.getFields().size())
    return -1;
  TargetFacts facts;
  if (failed(loadTargetFacts(module, facts)))
    return -1;
  TargetFacts *previous = currentFacts;
  currentFacts = &facts;
  std::optional<FieldPlacement> placement = structPlacement(structType);
  currentFacts = previous;
  if (!placement || ordinal >= placement->positions.size())
    return -1;
  return placement->positions[ordinal];
}
