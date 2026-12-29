// Constants of f80 and f128 as bit patterns. MLIR's textual form writes a
// float in decimal and reads it back through a double, so a wide constant
// would lose precision between sec-mlir-opt and mlir-translate. An integer of
// the same width keeps every bit, and LLVM folds its bitcast to the constant.
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 17
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 74, 76

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "llvm/ADT/APFloat.h"

namespace sec {
#define GEN_PASS_DEF_SECKEEPWIDEFLOATCONSTANTS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// Whether a decimal spelling read as a double changes the value.
bool needsBits(APFloat value) {
  if (!value.isFinite())
    return false;
  bool changed = false;
  value.convert(APFloat::IEEEdouble(), APFloat::rmNearestTiesToEven, &changed);
  return changed;
}

// The values of a wide float constant in element order, if any needs its bits.
SmallVector<APFloat> wideValues(Attribute value) {
  SmallVector<APFloat> values;
  if (auto single = dyn_cast_or_null<FloatAttr>(value); single && sec::isWideFloat(single.getType()))
    values.push_back(single.getValue());
  if (auto many = dyn_cast_or_null<DenseElementsAttr>(value); many && sec::isWideFloat(many.getElementType()))
    llvm::append_range(values, many.getValues<APFloat>());
  if (llvm::none_of(values, needsBits))
    values.clear();
  return values;
}

// Builds the constant of `type` from the next values.
Value build(OpBuilder &builder, Location loc, Type type, ArrayRef<APFloat> &values) {
  if (auto array = dyn_cast<LLVM::LLVMArrayType>(type)) {
    Value whole = LLVM::UndefOp::create(builder, loc, type);
    for (int64_t index = 0, count = array.getNumElements(); index < count; ++index) {
      Value element = build(builder, loc, array.getElementType(), values);
      whole = LLVM::InsertValueOp::create(builder, loc, whole, element, ArrayRef<int64_t>{index});
    }
    return whole;
  }
  APInt bits = values.front().bitcastToAPInt();
  values = values.drop_front();
  auto integer = builder.getIntegerType(bits.getBitWidth());
  Value pattern = LLVM::ConstantOp::create(builder, loc, integer, builder.getIntegerAttr(integer, bits));
  return LLVM::BitcastOp::create(builder, loc, type, pattern);
}

struct KeepWideFloatConstantsPass final
    : sec::impl::SecKeepWideFloatConstantsBase<KeepWideFloatConstantsPass> {
  void runOnOperation() override {
    SmallVector<Operation *> constants;
    getOperation().walk([&](Operation *operation) {
      if (isa<LLVM::ConstantOp, LLVM::GlobalOp>(operation))
        constants.push_back(operation);
    });
    for (Operation *operation : constants) {
      if (auto constant = dyn_cast<LLVM::ConstantOp>(operation)) {
        SmallVector<APFloat> values = wideValues(constant.getValue());
        if (values.empty())
          continue;
        OpBuilder builder(constant);
        ArrayRef<APFloat> rest = values;
        constant.getResult().replaceAllUsesWith(build(builder, constant.getLoc(), constant.getType(), rest));
        constant.erase();
        continue;
      }
      auto global = cast<LLVM::GlobalOp>(operation);
      SmallVector<APFloat> values = wideValues(global.getValueOrNull());
      if (values.empty())
        continue;
      OpBuilder builder(global.getContext());
      builder.createBlock(&global.getInitializerRegion());
      ArrayRef<APFloat> rest = values;
      LLVM::ReturnOp::create(builder, global.getLoc(), build(builder, global.getLoc(), global.getGlobalType(), rest));
      global.removeValueAttr();
    }
  }
};

} // namespace
