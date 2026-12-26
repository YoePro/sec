// Native representation of the compiler-known UnitDimension value (MD-062).
//
// A !sec.unit_dimension value becomes the literal struct
//   { ptr descriptor, i64 descriptor-bytes, i64 axis-count }
// (layout.md § 20(10)) whose descriptor is an internal constant byte string holding the canonical
// sorted axis mapping in a collision-free encoding: for every axis
// "<identity-bytes>:<identity><exponent>;". The empty mapping has no
// descriptor (null pointer, zero bytes). Equality compares the lengths and
// then the descriptor bytes, so it is exact structural equality of the two
// canonical mappings whatever object or module materialized them; it is
// never a hash or a pointer-identity comparison (MD-062 § 7(12)-(13)).
// AxisCount reads the count slot; IsDimensionless tests it for zero. No
// allocation, registry or libc routine is used.
//
// Rules:
//   - rules/corrections/applied/md062-unit-metadata-value-types-correction-20261027-20261121.md — §§ 7(5)-(7), 7(12)-(13), 12(8)
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback

#include "sec/Conversion/SecToLLVM/Passes.h"

#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/AttrTypeSubElements.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringMap.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERUNITDIMENSIONS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

constexpr StringLiteral kEqualHelper = "__sec_unit_dimension_equal";

LLVM::LLVMStructType dimensionStruct(MLIRContext *context) {
  Type i64 = IntegerType::get(context, 64);
  return LLVM::LLVMStructType::getLiteral(
      context, {LLVM::LLVMPointerType::get(context), i64, i64});
}

// The canonical collision-free descriptor bytes of a verified constant.
std::string descriptorBytes(ArrayAttr axes) {
  std::string bytes;
  for (Attribute attribute : axes) {
    auto entry = cast<DictionaryAttr>(attribute);
    StringRef axis = cast<StringAttr>(entry.get("axis")).getValue();
    int64_t exponent = cast<IntegerAttr>(entry.get("exponent")).getInt();
    bytes += std::to_string(axis.size()) + ":" + axis.str() +
             std::to_string(exponent) + ";";
  }
  return bytes;
}

// Module-level state: one descriptor global per distinct canonical mapping
// and one equality helper.
struct DimensionModule {
  ModuleOp module;
  llvm::StringMap<LLVM::GlobalOp> descriptors;
  unsigned next = 0;

  LLVM::GlobalOp descriptor(OpBuilder &builder, Location location,
                            StringRef bytes) {
    auto found = descriptors.find(bytes);
    if (found != descriptors.end())
      return found->second;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(module.getBody());
    MLIRContext *context = module.getContext();
    auto type = LLVM::LLVMArrayType::get(IntegerType::get(context, 8),
                                         bytes.size());
    std::string name = "__sec_unit_dimension." + std::to_string(next++);
    auto global = builder.create<LLVM::GlobalOp>(
        location, type, /*isConstant=*/true, LLVM::Linkage::Internal, name,
        builder.getStringAttr(bytes));
    descriptors[bytes] = global;
    return global;
  }

  // Byte-wise equality of two descriptors of equal length.
  LLVM::LLVMFuncOp equalHelper(OpBuilder &builder, Location location) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(kEqualHelper))
      return existing;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    Type i64 = IntegerType::get(context, 64);
    Type i8 = IntegerType::get(context, 8);
    Type i1 = IntegerType::get(context, 1);
    auto function = builder.create<LLVM::LLVMFuncOp>(
        location, kEqualHelper,
        LLVM::LLVMFunctionType::get(i1, {pointer, i64, pointer, i64}),
        LLVM::Linkage::Internal);
    Block *entry = function.addEntryBlock(builder);
    Region &body = function.getBody();
    Block *loop = builder.createBlock(&body, body.end(), {i64}, {location});
    Block *step = builder.createBlock(&body, body.end());
    Block *exit = builder.createBlock(&body, body.end(), {i1}, {location});

    builder.setInsertionPointToStart(entry);
    Value left = entry->getArgument(0), leftBytes = entry->getArgument(1);
    Value right = entry->getArgument(2), rightBytes = entry->getArgument(3);
    Value zero = builder.create<LLVM::ConstantOp>(location, i64, 0);
    Value one = builder.create<LLVM::ConstantOp>(location, i64, 1);
    Value no = builder.create<LLVM::ConstantOp>(location, i1, 0);
    Value yes = builder.create<LLVM::ConstantOp>(location, i1, 1);
    Value sameLength = builder.create<LLVM::ICmpOp>(
        location, LLVM::ICmpPredicate::eq, leftBytes, rightBytes);
    builder.create<LLVM::CondBrOp>(location, sameLength, loop, ValueRange{zero},
                                   exit, ValueRange{no});

    builder.setInsertionPointToStart(loop);
    Value index = loop->getArgument(0);
    Value done = builder.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::eq,
                                              index, leftBytes);
    builder.create<LLVM::CondBrOp>(location, done, exit, ValueRange{yes}, step,
                                   ValueRange{});

    builder.setInsertionPointToStart(step);
    Value leftAddress = builder.create<LLVM::GEPOp>(
        location, pointer, i8, left, ValueRange{index});
    Value rightAddress = builder.create<LLVM::GEPOp>(
        location, pointer, i8, right, ValueRange{index});
    Value leftByte = builder.create<LLVM::LoadOp>(location, i8, leftAddress);
    Value rightByte = builder.create<LLVM::LoadOp>(location, i8, rightAddress);
    Value sameByte = builder.create<LLVM::ICmpOp>(
        location, LLVM::ICmpPredicate::eq, leftByte, rightByte);
    Value nextIndex = builder.create<LLVM::AddOp>(location, index, one);
    builder.create<LLVM::CondBrOp>(location, sameByte, loop,
                                   ValueRange{nextIndex}, exit, ValueRange{no});

    builder.setInsertionPointToStart(exit);
    builder.create<LLVM::ReturnOp>(location, exit->getArgument(0));
    return function;
  }
};

// Every !sec.unit_dimension becomes the value struct at once, in values, block
// arguments, signatures, aggregate and storage types alike: the value has one
// representation and owns nothing, so no consumer needs a case of its own. The
// four dimension operations are then built over that struct.
struct DimensionLowering {
  DimensionModule &state;

  Value constant(OpBuilder &builder, sec::UnitDimensionConstantOp op) {
    MLIRContext *context = op.getContext();
    Location location = op.getLoc();
    Type pointer = LLVM::LLVMPointerType::get(context);
    Type i64 = IntegerType::get(context, 64);
    std::string bytes = descriptorBytes(op.getAxes());
    Value address =
        bytes.empty()
            ? builder.create<LLVM::ZeroOp>(location, pointer).getResult()
            : builder
                  .create<LLVM::AddressOfOp>(
                      location, state.descriptor(builder, location, bytes))
                  .getResult();
    Value value =
        builder.create<LLVM::UndefOp>(location, dimensionStruct(context));
    Value length = builder.create<LLVM::ConstantOp>(location, i64, bytes.size());
    Value count =
        builder.create<LLVM::ConstantOp>(location, i64, op.getAxes().size());
    value = builder.create<LLVM::InsertValueOp>(location, value, address, 0);
    value = builder.create<LLVM::InsertValueOp>(location, value, length, 1);
    return builder.create<LLVM::InsertValueOp>(location, value, count, 2);
  }

  Value compare(OpBuilder &builder, sec::UnitDimensionCompareOp op) {
    Location location = op.getLoc();
    LLVM::LLVMFuncOp helper = state.equalHelper(builder, location);
    auto field = [&](Value value, int64_t index) -> Value {
      return builder.create<LLVM::ExtractValueOp>(location, value, index);
    };
    Value left = op.getLeft(), right = op.getRight();
    Value equal = builder
                      .create<LLVM::CallOp>(
                          location, helper,
                          ValueRange{field(left, 0), field(left, 1),
                                     field(right, 0), field(right, 1)})
                      .getResult();
    if (op.getPredicate() == "ne") {
      Value yes = builder.create<LLVM::ConstantOp>(
          location, IntegerType::get(op.getContext(), 1), 1);
      equal = builder.create<LLVM::XOrOp>(location, equal, yes);
    }
    return equal;
  }

  // The count slot fits the plan's uint; a narrower uint is the truncation of
  // an already bounded small count.
  Value axisCount(OpBuilder &builder, sec::UnitDimensionAxisCountOp op) {
    Location location = op.getLoc();
    auto result = dyn_cast<IntegerType>(op.getResult().getType());
    if (!result)
      return Value();
    Value count =
        builder.create<LLVM::ExtractValueOp>(location, op.getValue(), 2);
    if (result.getWidth() < 64)
      count = builder.create<LLVM::TruncOp>(
          location, IntegerType::get(op.getContext(), result.getWidth()), count);
    if (!result.isSignless())
      count = builder.create<UnrealizedConversionCastOp>(location, result, count)
                  .getResult(0);
    return count;
  }

  Value isDimensionless(OpBuilder &builder,
                        sec::UnitDimensionIsDimensionlessOp op) {
    Value count =
        builder.create<LLVM::ExtractValueOp>(op.getLoc(), op.getValue(), 2);
    Value zero = builder.create<LLVM::ConstantOp>(
        op.getLoc(), IntegerType::get(op.getContext(), 64), 0);
    return builder.create<LLVM::ICmpOp>(op.getLoc(), LLVM::ICmpPredicate::eq,
                                        count, zero);
  }
};

bool isDimensionStorage(Type type) {
  auto storage = dyn_cast<sec::StorageType>(type);
  return storage &&
         storage.getElementType() == dimensionStruct(type.getContext());
}

// The dimension leaves of a static initializer as {axis_count, bytes, literal}
// over their descriptor globals; every other leaf is kept.
Attribute resolveDimensionLeaves(DimensionModule &state, OpBuilder &builder,
                                 Location location, Attribute tree) {
  if (auto items = dyn_cast<ArrayAttr>(tree)) {
    SmallVector<Attribute> resolved;
    for (Attribute item : items)
      resolved.push_back(resolveDimensionLeaves(state, builder, location, item));
    return builder.getArrayAttr(resolved);
  }
  auto leaf = dyn_cast<DictionaryAttr>(tree);
  if (!leaf)
    return tree;
  NamedAttrList fields(leaf);
  if (Attribute payload = leaf.get("payload")) {
    fields.set("payload",
               resolveDimensionLeaves(state, builder, location, payload));
    return fields.getDictionary(tree.getContext());
  }
  auto axes = leaf.getAs<ArrayAttr>("dimension");
  if (!axes)
    return tree;
  std::string bytes = descriptorBytes(axes);
  NamedAttrList value;
  value.set("axis_count", builder.getI64IntegerAttr(axes.size()));
  value.set("bytes", builder.getI64IntegerAttr(bytes.size()));
  if (!bytes.empty())
    value.set("literal", FlatSymbolRefAttr::get(
                             state.descriptor(builder, location, bytes)));
  return value.getDictionary(tree.getContext());
}

// A local whose whole value is one dimension is its stack slot; storage of an
// aggregate keeps its identity until sec-lower-tagged-values.
void lowerDimensionStorage(ModuleOp module) {
  auto pointer = LLVM::LLVMPointerType::get(module.getContext());
  Type element = dimensionStruct(module.getContext());
  llvm::DenseMap<Value, Value> slots;
  SmallVector<Operation *> accesses;
  module.walk([&](Operation *op) {
    if (auto declare = dyn_cast<sec::StorageDeclareOp>(op)) {
      if (!isDimensionStorage(declare.getStorage().getType()))
        return;
      auto function = declare->getParentOfType<func::FuncOp>();
      OpBuilder builder = OpBuilder::atBlockBegin(&function.getBody().front());
      Value one = builder.create<LLVM::ConstantOp>(
          op->getLoc(), builder.getI64Type(), builder.getI64IntegerAttr(1));
      slots[declare.getStorage()] =
          builder.create<LLVM::AllocaOp>(op->getLoc(), pointer, element, one);
      accesses.push_back(op);
    } else if (isa<sec::StorageInitOp, sec::StorageStoreOp, sec::StorageLoadOp>(op) &&
               isDimensionStorage(op->getOperand(0).getType())) {
      accesses.push_back(op);
    }
  });
  for (Operation *op : llvm::reverse(accesses)) {
    OpBuilder builder(op);
    if (auto load = dyn_cast<sec::StorageLoadOp>(op)) {
      load.getResult().replaceAllUsesWith(builder.create<LLVM::LoadOp>(
          op->getLoc(), element, slots.lookup(op->getOperand(0))));
    } else if (!isa<sec::StorageDeclareOp>(op)) {
      builder.create<LLVM::StoreOp>(op->getLoc(), op->getOperand(1),
                                    slots.lookup(op->getOperand(0)));
    } else if (!op->use_empty()) {
      continue;
    }
    op->erase();
  }
}

struct LowerUnitDimensionsPass
    : sec::impl::SecLowerUnitDimensionsBase<LowerUnitDimensionsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    AttrTypeReplacer replacer;
    replacer.addReplacement([](sec::UnitDimensionType type) -> Type {
      return dimensionStruct(type.getContext());
    });
    replacer.recursivelyReplaceElementsIn(module, /*replaceAttrs=*/true,
                                          /*replaceLocs=*/false,
                                          /*replaceTypes=*/true);
    SmallVector<Operation *> operations;
    module.walk([&](Operation *op) {
      if (isa<sec::UnitDimensionConstantOp, sec::UnitDimensionCompareOp,
              sec::UnitDimensionAxisCountOp,
              sec::UnitDimensionIsDimensionlessOp>(op))
        operations.push_back(op);
    });
    DimensionModule state{module};
    DimensionLowering lowering{state};
    for (Operation *op : operations) {
      OpBuilder builder(op);
      Value value;
      if (auto constant = dyn_cast<sec::UnitDimensionConstantOp>(op))
        value = lowering.constant(builder, constant);
      else if (auto compare = dyn_cast<sec::UnitDimensionCompareOp>(op))
        value = lowering.compare(builder, compare);
      else if (auto count = dyn_cast<sec::UnitDimensionAxisCountOp>(op))
        value = lowering.axisCount(builder, count);
      else
        value = lowering.isDimensionless(
            builder, cast<sec::UnitDimensionIsDimensionlessOp>(op));
      if (!value) {
        op->emitOpError("needs a resolved uint result");
        return signalPassFailure();
      }
      op->getResult(0).replaceAllUsesWith(value);
      op->erase();
    }
    SmallVector<sec::StaticGlobalOp> globals;
    module.walk([&](sec::StaticGlobalOp op) { globals.push_back(op); });
    for (sec::StaticGlobalOp global : globals)
      if (Attribute tree = global->getAttr("sec.static_initializer")) {
        OpBuilder builder(global);
        global->setAttr(
            "sec.static_initializer",
            resolveDimensionLeaves(state, builder, global.getLoc(), tree));
      }
    lowerDimensionStorage(module);
  }
};

} // namespace
