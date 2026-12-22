#include "DecimalStatics.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringSet.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/SymbolTable.h"

using namespace mlir;

namespace {
// Scalar decimal globals keep the primitive carrier through named identities.
// Rules: layout.md §19; semantic_ir.md §§7,28; sec_mlir_dialect.md §44(3).
unsigned decimalBits(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::DecimalType>(type) ? 64 : isa<sec::Decimal128Type>(type) ? 128 : 0;
}

// A frozen exact pair initializes one static-duration LLVM carrier; no runtime
// allocation, expression evaluation or scale normalization is introduced.
// Rules: static.md §§15-16; layout.md §19; sec_mlir_dialect.md §44(3).
struct DecimalStaticGlobal : OpConversionPattern<sec::StaticGlobalOp> {
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StaticGlobalOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = decimalBits(op.getType());
    if (!bits)
      return failure();
    Type carrier = getTypeConverter()->convertType(op.getType());
    auto pair = op->getAttrOfType<DictionaryAttr>("sec.static_initializer")
                    .getAs<DictionaryAttr>("decimal");
    auto coefficient = pair.getAs<StringAttr>("coefficient");
    auto scale = pair.getAs<IntegerAttr>("scale");
    // The operation verifier already proved the signed width without truncation.
    APInt integer(bits, coefficient.getValue(), 10);
    auto global = rewriter.create<LLVM::GlobalOp>(op.getLoc(), carrier,
        !op.getIsMutable(), LLVM::Linkage::Internal, op.getSymName(), Attribute{});
    {
      OpBuilder::InsertionGuard guard(rewriter);
      rewriter.createBlock(&global.getInitializerRegion());
      Value value = rewriter.create<LLVM::UndefOp>(op.getLoc(), carrier);
      Value c = rewriter.create<LLVM::ConstantOp>(op.getLoc(), rewriter.getIntegerType(bits),
          rewriter.getIntegerAttr(rewriter.getIntegerType(bits), integer));
      Value s = rewriter.create<LLVM::ConstantOp>(op.getLoc(), rewriter.getI32Type(), scale);
      value = rewriter.create<LLVM::InsertValueOp>(op.getLoc(), value, c, ArrayRef<int64_t>{0});
      value = rewriter.create<LLVM::InsertValueOp>(op.getLoc(), value, s, ArrayRef<int64_t>{1});
      rewriter.create<LLVM::ReturnOp>(op.getLoc(), value);
    }
    rewriter.eraseOp(op);
    return success();
  }
};

// Loads read the existing global's whole coefficient/scale pair.
// Rules: static.md §§15-16; layout.md §19; semantic_ir.md §28.
struct DecimalStaticLoad : OpConversionPattern<sec::StaticLoadOp> {
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StaticLoadOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!decimalBits(op.getResult().getType()))
      return failure();
    Value address = rewriter.create<LLVM::AddressOfOp>(op.getLoc(),
        LLVM::LLVMPointerType::get(rewriter.getContext()), op.getGlobal());
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op,
        getTypeConverter()->convertType(op.getResult().getType()), address);
    return success();
  }
};

// Stores replace both fields together at the one mutable static location.
// Rules: static.md §§15-16; layout.md §19; semantic_ir.md §28.
struct DecimalStaticStore : OpConversionPattern<sec::StaticStoreOp> {
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StaticStoreOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!decimalBits(op.getValue().getType()))
      return failure();
    Value address = rewriter.create<LLVM::AddressOfOp>(op.getLoc(),
        LLVM::LLVMPointerType::get(rewriter.getContext()), op.getGlobal());
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), address);
    return success();
  }
};
}

// Validate symbol/type/mutability before conversion can erase globals, then
// register scalar-only transport. Reference-dependent and aggregate statics
// keep their existing explicit boundaries; they never become raw pointers here.
// Rules: static.md §§15-16; MD-116 §7(6); sec_mlir_dialect.md §44(3).
LogicalResult sec::prepareDecimalStaticLowering(ModuleOp module,
    TypeConverter &converter, ConversionTarget &target, RewritePatternSet &patterns) {
  // A Place that sec-lower-references did not turn into an address.
  llvm::StringSet<> placed;
  module.walk([&](sec::PlaceStaticOp op) { placed.insert(op.getGlobal()); });
  WalkResult checked = module.walk([&](Operation *operation) -> WalkResult {
    if (auto global = dyn_cast<sec::StaticGlobalOp>(operation)) {
      if (decimalBits(global.getType())) {
        if (placed.contains(global.getSymName())) {
          global.emitOpError("the Sec MLIR -> LLVM track does not lower reference-dependent decimal static storage yet");
          return WalkResult::interrupt();
        }
      }
      return WalkResult::advance();
    }
    auto load = dyn_cast<sec::StaticLoadOp>(operation);
    auto store = dyn_cast<sec::StaticStoreOp>(operation);
    if (!load && !store)
      return WalkResult::advance();
    Type valueType = load ? load.getResult().getType() : store.getValue().getType();
    auto symbol = load ? load.getGlobalAttr() : store.getGlobalAttr();
    auto global = dyn_cast_or_null<sec::StaticGlobalOp>(SymbolTable::lookupSymbolIn(module, symbol));
    if (!decimalBits(valueType) && (!global || !decimalBits(global.getType())))
      return WalkResult::advance();
    if (!global || global.getType() != valueType || (store && !global.getIsMutable())) {
      operation->emitOpError("decimal static access requires an existing same-type global and stores require mutable storage");
      return WalkResult::interrupt();
    }
    return WalkResult::advance();
  });
  if (checked.wasInterrupted())
    return failure();
  target.addDynamicallyLegalOp<sec::StaticGlobalOp>(
      [](sec::StaticGlobalOp op) { return !decimalBits(op.getType()); });
  target.addDynamicallyLegalOp<sec::StaticLoadOp>(
      [](sec::StaticLoadOp op) { return !decimalBits(op.getResult().getType()); });
  target.addDynamicallyLegalOp<sec::StaticStoreOp>(
      [](sec::StaticStoreOp op) { return !decimalBits(op.getValue().getType()); });
  patterns.add<DecimalStaticGlobal, DecimalStaticLoad, DecimalStaticStore>(converter, module.getContext());
  return success();
}
