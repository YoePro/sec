#include "sec/Conversion/SecToCore/Passes.h"
#include "ScalarContainers.h"

#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlow.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/MemRef/IR/MemRef.h"
#include "mlir/IR/BuiltinDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Pass/PassManager.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/APInt.h"

#include <cctype>

namespace sec {
#define GEN_PASS_DEF_SECLOWERTRIVIALCORE
#define GEN_PASS_DEF_SECRESOLVESCALARLAYOUT
#include "sec/Conversion/SecToCore/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

bool isLowerableElementType(Type type) {
  if (auto integer = dyn_cast<IntegerType>(type)) {
    switch (integer.getWidth()) {
    case 8:
    case 16:
    case 32:
    case 64:
    case 128:
    case 256:
      return true;
    default:
      return false;
    }
  }
  return sec::isBinaryFloat(type);
}

bool isLowerableStorageType(Type type) {
  auto storage = dyn_cast<sec::StorageType>(type);
  return storage && isLowerableElementType(storage.getElementType());
}

// P5 trivial-core lowering never converts reference-dependent storage to
// MemRef (sec_mlir_lowering_v11.md sections 3 and 18,
// sec-mlir-dialect_package15.md section 67).
bool isTriviallyLowerableStorage(Value storage) {
  return isLowerableStorageType(storage.getType()) &&
         !sec::isReferenceDependentStorage(storage);
}


struct ParsedInteger {
  APInt magnitude;
  bool negative;
};

FailureOr<ParsedInteger> parseExactInteger(StringRef spelling) {
  bool negative = spelling.consume_front("-");
  spelling.consume_front("+");
  if (spelling.empty() ||
      !llvm::all_of(spelling, [](char value) {
        return std::isdigit(static_cast<unsigned char>(value));
      }))
    return failure();
  unsigned bits = std::max(1u, APInt::getBitsNeeded(spelling, 10));
  return ParsedInteger{APInt(bits, spelling, 10), negative};
}

bool exactIntegerFits(const ParsedInteger &value, IntegerType type) {
  unsigned width = type.getWidth();
  if (type.isUnsigned())
    return !value.negative && value.magnitude.getActiveBits() <= width;
  if (type.isSignless()) {
    if (!value.negative)
      return value.magnitude.getActiveBits() <= width;
  } else if (!type.isSigned()) {
    return false;
  }
  unsigned activeBits = value.magnitude.getActiveBits();
  if (!value.negative)
    return activeBits <= width - 1;
  return activeBits < width ||
         (activeBits == width && value.magnitude.isPowerOf2());
}

FailureOr<IntegerAttr> exactIntegerAttribute(MLIRContext *context,
                                             IntegerType type,
                                             StringRef spelling) {
  auto parsed = parseExactInteger(spelling);
  if (failed(parsed) || !exactIntegerFits(*parsed, type))
    return failure();
  APInt value = parsed->magnitude.zextOrTrunc(type.getWidth());
  if (parsed->negative)
    value.negate();
  return IntegerAttr::get(type, value);
}

class ConstBoolLowering final
    : public OpConversionPattern<sec::ConstBoolOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::ConstBoolOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    auto value = rewriter.getIntegerAttr(rewriter.getI1Type(),
                                         op.getValue() ? 1 : 0);
    rewriter.replaceOpWithNewOp<arith::ConstantOp>(op, value);
    return success();
  }
};

class StorageDeclareLowering final
    : public OpConversionPattern<sec::StorageDeclareOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageDeclareOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    auto converted = dyn_cast_or_null<MemRefType>(
        getTypeConverter()->convertType(op.getStorage().getType()));
    if (!converted || converted.getRank() != 0)
      return failure();

    auto alloca = memref::AllocaOp::create(rewriter, op.getLoc(), converted);
    for (StringRef name : {"sec.storage_id", "sec.source_name",
                           "sec.storage_class", "sec.mutable",
                           "sec.scalar_kind"}) {
      if (Attribute attribute = op->getAttr(name))
        alloca->setAttr(name, attribute);
    }
    rewriter.replaceOp(op, alloca.getResult());
    return success();
  }
};

class StorageInitLowering final
    : public OpConversionPattern<sec::StorageInitOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageInitOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (!isa<MemRefType>(adaptor.getStorage().getType()))
      return failure();
    memref::StoreOp::create(rewriter, op.getLoc(), adaptor.getValue(),
                            adaptor.getStorage(), ValueRange{});
    rewriter.eraseOp(op);
    return success();
  }
};

class StorageLoadLowering final
    : public OpConversionPattern<sec::StorageLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageLoadOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (!isa<MemRefType>(adaptor.getStorage().getType()))
      return failure();
    rewriter.replaceOpWithNewOp<memref::LoadOp>(op, adaptor.getStorage(),
                                                ValueRange{});
    return success();
  }
};

// `.Ptr` of a scalar local follows its storage onto the rank-0 memref slot;
// sec-lower-strings then takes the slot's address (raw_pointers.md § 33).
class StorageAddressLowering final
    : public OpConversionPattern<sec::StorageAddressOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageAddressOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (!isa<MemRefType>(adaptor.getStorage().getType()))
      return failure();
    rewriter.modifyOpInPlace(op, [&] { op->setOperand(0, adaptor.getStorage()); });
    return success();
  }
};

class StorageStoreLowering final
    : public OpConversionPattern<sec::StorageStoreOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageStoreOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (!isa<MemRefType>(adaptor.getStorage().getType()))
      return failure();
    memref::StoreOp::create(rewriter, op.getLoc(), adaptor.getValue(),
                            adaptor.getStorage(), ValueRange{});
    rewriter.eraseOp(op);
    return success();
  }
};

// A native or foreign call becomes one func.call; the callee's call plan, not
// this pass, decides its physical form (package25 §§ 39, 45).
template <typename Op>
class DirectCallLowering final
    : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;

  LogicalResult
  matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    auto actions = op->template getAttrOfType<ArrayAttr>("sec.argument_actions");
    if (!actions || actions.size() != adaptor.getArguments().size())
      return rewriter.notifyMatchFailure(op, "invalid argument action count");
    // The hidden allocation context is passed like a trivial value: it
    // names the caller's selected Arena state (P19 §§ 56, 108, 119). A moved
    // owned Arena passes its value; the callee's parameter registration
    // destroys it (arena.md § 7(3); P17 owned-parameter registration).
    if (llvm::any_of(llvm::enumerate(actions), [&](auto entry) {
          auto text = dyn_cast<StringAttr>(entry.value());
          if (text && text.getValue() == "move")
            return !isa<sec::ArenaType>(op.getArguments()[entry.index()].getType());
          // P26-07 slice: an address-only Arena reference passes the
          // referent slot's address (arena.md §§ 51, 68).
          if (text && (text.getValue() == "mutable-reference" || text.getValue() == "shared-reference")) {
            Type type = op.getArguments()[entry.index()].getType();
            auto exclusive = dyn_cast<sec::RefMutType>(type);
            auto shared = dyn_cast<sec::RefType>(type);
            return !(exclusive && isa<sec::ArenaType>(exclusive.getElementType())) &&
                   !(shared && isa<sec::ArenaType>(shared.getElementType()));
          }
          return !text || (text.getValue() != "copy-trivial" &&
                           text.getValue() != "allocation-context");
        }))
      return rewriter.notifyMatchFailure(op,
                                         "unsupported argument action");

    rewriter.replaceOpWithNewOp<func::CallOp>(
        op, op.getCallee(), op.getResultTypes(), adaptor.getArguments());
    return success();
  }
};

class ScalarConstIntLowering final
    : public OpConversionPattern<sec::ConstIntOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::ConstIntOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    Type converted = getTypeConverter()->convertType(op.getResult().getType());
    if (!converted)
      return failure();
    if (auto integer = dyn_cast<IntegerType>(converted);
        integer && integer.isSignless()) {
      auto value = exactIntegerAttribute(rewriter.getContext(), integer,
                                         op.getValue());
      if (failed(value))
        return rewriter.notifyMatchFailure(
            op, "integer is not representable after scalar resolution");
      rewriter.replaceOpWithNewOp<arith::ConstantOp>(op, *value);
      return success();
    }
    rewriter.replaceOpWithNewOp<sec::ConstIntOp>(op, converted,
                                                 op.getValueAttr());
    return success();
  }
};

class ScalarConstFloatLowering final
    : public OpConversionPattern<sec::ConstFloatOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::ConstFloatOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    Type converted = getTypeConverter()->convertType(op.getResult().getType());
    if (!converted)
      return failure();
    // Keep the canonical bit pattern (P20 § 74) with the resolved type.
    rewriter.replaceOpWithNewOp<sec::ConstFloatOp>(op, TypeRange{converted},
                                                   ValueRange{}, op->getAttrs());
    return success();
  }
};

class ScalarStorageDeclareLowering final
    : public OpConversionPattern<sec::StorageDeclareOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageDeclareOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    Type converted = getTypeConverter()->convertType(op.getStorage().getType());
    if (!converted)
      return failure();
    if (auto memref = dyn_cast<MemRefType>(converted)) {
      auto alloca = memref::AllocaOp::create(rewriter, op.getLoc(), memref);
      for (NamedAttribute attribute : op->getAttrs())
        alloca->setAttr(attribute.getName(), attribute.getValue());
      rewriter.replaceOp(op, alloca.getResult());
      return success();
    }
    auto replacement = sec::StorageDeclareOp::create(
        rewriter, op.getLoc(), TypeRange{converted}, ValueRange{},
        op->getAttrs());
    rewriter.replaceOp(op, replacement.getResult());
    return success();
  }
};

template <typename StorageOp>
LogicalResult lowerBoolStorageWrite(StorageOp op, Value storage, Value value,
                                    ConversionPatternRewriter &rewriter) {
  if (!isa<MemRefType>(storage.getType()))
    return failure();
  auto byte = arith::ExtUIOp::create(rewriter, op.getLoc(),
                                     rewriter.getI8Type(), value);
  memref::StoreOp::create(rewriter, op.getLoc(), byte, storage, ValueRange{});
  rewriter.eraseOp(op);
  return success();
}

class ScalarStorageInitLowering final
    : public OpConversionPattern<sec::StorageInitOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageInitOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (isa<MemRefType>(adaptor.getStorage().getType()))
      return lowerBoolStorageWrite(op, adaptor.getStorage(), adaptor.getValue(),
                                   rewriter);
    rewriter.replaceOpWithNewOp<sec::StorageInitOp>(
        op, adaptor.getStorage(), adaptor.getValue());
    return success();
  }
};

class ScalarStorageStoreLowering final
    : public OpConversionPattern<sec::StorageStoreOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageStoreOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    if (isa<MemRefType>(adaptor.getStorage().getType()))
      return lowerBoolStorageWrite(op, adaptor.getStorage(), adaptor.getValue(),
                                   rewriter);
    rewriter.replaceOpWithNewOp<sec::StorageStoreOp>(
        op, adaptor.getStorage(), adaptor.getValue());
    return success();
  }
};

class ScalarStorageLoadLowering final
    : public OpConversionPattern<sec::StorageLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(sec::StorageLoadOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    Type convertedResult =
        getTypeConverter()->convertType(op.getResult().getType());
    if (!convertedResult)
      return failure();
    if (auto memref = dyn_cast<MemRefType>(adaptor.getStorage().getType())) {
      auto byte = memref::LoadOp::create(rewriter, op.getLoc(),
                                         adaptor.getStorage(), ValueRange{});
      rewriter.replaceOpWithNewOp<arith::TruncIOp>(op, convertedResult, byte);
      return success();
    }
    rewriter.replaceOpWithNewOp<sec::StorageLoadOp>(
        op, convertedResult, adaptor.getStorage());
    return success();
  }
};

template <typename CallOp>
class ScalarSecCallLowering final : public OpConversionPattern<CallOp> {
public:
  using OpConversionPattern<CallOp>::OpConversionPattern;
  using OpAdaptor = typename OpConversionPattern<CallOp>::OpAdaptor;

  LogicalResult
  matchAndRewrite(CallOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    SmallVector<Type> resultTypes;
    if (failed(this->getTypeConverter()->convertTypes(op.getResultTypes(),
                                                       resultTypes)))
      return failure();
    auto replacement = CallOp::create(rewriter, op.getLoc(), resultTypes,
                                      op.getCalleeAttr(),
                                      adaptor.getArguments());
    // Argument actions and reference facts (sec.reference) survive.
    for (NamedAttribute attribute : op->getDiscardableAttrs())
      replacement->setAttr(attribute.getName(), attribute.getValue());
    rewriter.replaceOp(op, replacement.getResults());
    return success();
  }
};

class ScalarBranchLowering final : public OpConversionPattern<cf::BranchOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(cf::BranchOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<cf::BranchOp>(op, op.getDest(),
                                               adaptor.getDestOperands());
    return success();
  }
};

class ScalarCondBranchLowering final
    : public OpConversionPattern<cf::CondBranchOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(cf::CondBranchOp op, OpAdaptor adaptor,
                  ConversionPatternRewriter &rewriter) const override {
    ArrayRef<int32_t> weights =
        op.getBranchWeights().value_or(ArrayRef<int32_t>{});
    rewriter.replaceOpWithNewOp<cf::CondBranchOp>(
        op, adaptor.getCondition(), op.getTrueDest(),
        adaptor.getTrueDestOperands(), op.getFalseDest(),
        adaptor.getFalseDestOperands(), weights);
    return success();
  }
};

class ScalarFunctionLowering final
    : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;

  LogicalResult
  matchAndRewrite(func::FuncOp op, OpAdaptor,
                  ConversionPatternRewriter &rewriter) const override {
    FunctionType type = op.getFunctionType();
    TypeConverter::SignatureConversion signature(type.getNumInputs());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(type.getInputs(),
                                                         signature)) ||
        failed(getTypeConverter()->convertTypes(type.getResults(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(),
                                           &signature)))
      return failure();
    auto converted = FunctionType::get(rewriter.getContext(),
                                       signature.getConvertedTypes(), results);
    rewriter.modifyOpInPlace(op, [&] { op.setType(converted); });
    return success();
  }
};

class ScalarSemanticIntegerLowering final : public ConversionPattern {
public:
  ScalarSemanticIntegerLowering(TypeConverter &converter, MLIRContext *context,
                                StringRef operationName)
      : ConversionPattern(converter, operationName, 1, context) {}

  LogicalResult
  matchAndRewrite(Operation *operation, ArrayRef<Value> operands,
                  ConversionPatternRewriter &rewriter) const override {
    SmallVector<Type> resultTypes;
    if (failed(getTypeConverter()->convertTypes(operation->getResultTypes(),
                                                 resultTypes)))
      return failure();
    OperationState state(operation->getLoc(), operation->getName());
    state.addOperands(operands);
    state.addTypes(resultTypes);
    state.addAttributes(operation->getAttrs());
    Operation *replacement = rewriter.create(state);
    rewriter.replaceOp(operation, replacement->getResults());
    return success();
  }
};

class LowerTrivialCorePass final
    : public sec::impl::SecLowerTrivialCoreBase<LowerTrivialCorePass> {
public:
  void runOnOperation() override {
    MLIRContext *context = &getContext();
    TypeConverter typeConverter;
    typeConverter.addConversion([](Type type) { return type; });
    typeConverter.addConversion([](sec::StorageType storage)
                                    -> std::optional<Type> {
      if (!isLowerableElementType(storage.getElementType()))
        return std::nullopt;
      return MemRefType::get({}, storage.getElementType());
    });

    ConversionTarget target(*context);
    target.addLegalDialect<BuiltinDialect, arith::ArithDialect,
                           func::FuncDialect, cf::ControlFlowDialect,
                           memref::MemRefDialect>();
    target.addLegalDialect<sec::SecDialect>();
    target.addIllegalOp<sec::ConstBoolOp>();
    // A call passing or returning a direct reference keeps its argument
    // actions and reference facts until reference ABI lowering
    // (sec-mlir-dialect_package15.md section 87; MD-087).
    // P26-07 slice: a call whose only references are address-only Arena
    // references (arena.md §§ 51, 68) needs no reference ABI and lowers now.
    target.addDynamicallyLegalOp<sec::CallDirectOp, sec::CallForeignOp>(
        [](Operation *op) {
          auto arenaReference = [](Type type) {
            auto exclusive = dyn_cast<sec::RefMutType>(type);
            auto shared = dyn_cast<sec::RefType>(type);
            return (exclusive && isa<sec::ArenaType>(exclusive.getElementType())) ||
                   (shared && isa<sec::ArenaType>(shared.getElementType()));
          };
          bool arenaOnly = llvm::none_of(op->getResultTypes(), [](Type type) { return isa<sec::PlaceType, sec::RefType, sec::RefMutType>(type); }) &&
                           llvm::all_of(op->getOperandTypes(), [&](Type type) {
                             return !isa<sec::PlaceType, sec::RefType, sec::RefMutType>(type) || arenaReference(type);
                           });
          return sec::hasPlaceOrReferenceType(op) && !arenaOnly;
        });
    target.addDynamicallyLegalOp<sec::StorageDeclareOp>(
        [](sec::StorageDeclareOp op) {
          return !isTriviallyLowerableStorage(op.getStorage());
        });
    target.addDynamicallyLegalOp<sec::StorageInitOp>(
        [](sec::StorageInitOp op) {
          return !isTriviallyLowerableStorage(op.getStorage());
        });
    target.addDynamicallyLegalOp<sec::StorageLoadOp>(
        [](sec::StorageLoadOp op) {
          return !isTriviallyLowerableStorage(op.getStorage());
        });
    target.addDynamicallyLegalOp<sec::StorageStoreOp>(
        [](sec::StorageStoreOp op) {
          return !isTriviallyLowerableStorage(op.getStorage());
        });
    target.addDynamicallyLegalOp<sec::StorageAddressOp>(
        [](sec::StorageAddressOp op) {
          return !isTriviallyLowerableStorage(op.getStorage());
        });

    RewritePatternSet patterns(context);
    patterns.add<ConstBoolLowering, StorageDeclareLowering,
                 StorageInitLowering, StorageLoadLowering,
                 StorageStoreLowering, StorageAddressLowering,
                 DirectCallLowering<sec::CallDirectOp>, DirectCallLowering<sec::CallForeignOp>>(typeConverter,
                                                            context);
    if (failed(applyPartialConversion(getOperation(), target,
                                      std::move(patterns))))
      signalPassFailure();
  }
};

class ResolveScalarLayoutPass final
    : public sec::impl::SecResolveScalarLayoutBase<ResolveScalarLayoutPass> {
public:
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (!module->hasAttr("dlti.dl_spec")) {
      module.emitError("scalar layout resolution requires explicit dlti.dl_spec");
      return signalPassFailure();
    }
    WalkResult legacyBoolStorage = module.walk([&](memref::AllocaOp op) {
      auto type = op.getType();
      auto integer = dyn_cast<IntegerType>(type.getElementType());
      if (type.getRank() == 0 && integer && integer.isSignless() &&
          integer.getWidth() == 1 && op->hasAttr("sec.storage_id")) {
        op.emitError(
            "legacy Sec bool storage memref<i1> is invalid; addressable bool storage requires memref<i8>");
        return WalkResult::interrupt();
      }
      return WalkResult::advance();
    });
    if (legacyBoolStorage.wasInterrupted())
      return signalPassFailure();

    MLIRContext *context = &getContext();
    DataLayout dataLayout(module);
    llvm::TypeSize indexSize =
        dataLayout.getTypeSizeInBits(IndexType::get(context));
    if (indexSize.isScalable()) {
      module.emitError("scalar layout index width must be fixed");
      return signalPassFailure();
    }
    uint64_t pointerWidth = indexSize.getFixedValue();
    if (pointerWidth != 32 && pointerWidth != 64) {
      module.emitError("scalar layout index width must be 32 or 64");
      return signalPassFailure();
    }

    TypeConverter typeConverter;
    typeConverter.addConversion([](Type type) { return type; });
    typeConverter.addConversion([&](sec::IntType) -> Type {
      return IntegerType::get(context, pointerWidth,
                              IntegerType::SignednessSemantics::Signed);
    });
    typeConverter.addConversion([&](sec::UIntType) -> Type {
      return IntegerType::get(context, pointerWidth,
                              IntegerType::SignednessSemantics::Unsigned);
    });
    // Plain float follows the platform width like int and uint (MD-014).
    typeConverter.addConversion([&](sec::FloatType) -> Type {
      if (pointerWidth == 32)
        return Float32Type::get(context);
      return Float64Type::get(context);
    });
    typeConverter.addConversion([&](sec::CharType) -> Type {
      return IntegerType::get(context, 8,
                              IntegerType::SignednessSemantics::Unsigned);
    });
    typeConverter.addConversion([&](sec::RuneType) -> Type {
      return IntegerType::get(context, 32,
                              IntegerType::SignednessSemantics::Unsigned);
    });
    sec::addScalarContainerConversions(typeConverter, context);
    typeConverter.addConversion(
        [&](sec::StorageType type) -> std::optional<Type> {
          Type element = type.getElementType();
          if (auto integer = dyn_cast<IntegerType>(element);
              integer && integer.isSignless() && integer.getWidth() == 1)
            return MemRefType::get({}, rewriterI8Type(context));
          Type converted = typeConverter.convertType(element);
          if (!converted)
            return std::nullopt;
          if (converted == element)
            return type;
          return sec::StorageType::get(context, converted);
        });

    ConversionTarget target(*context);
    target.addLegalDialect<BuiltinDialect, arith::ArithDialect,
                           func::FuncDialect, cf::ControlFlowDialect,
                           memref::MemRefDialect>();
    target.addLegalDialect<sec::SecDialect>();
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      if (!typeConverter.isSignatureLegal(op.getFunctionType()))
        return false;
      return llvm::all_of(op.getBody(), [&](Block &block) {
        return llvm::all_of(block.getArgumentTypes(),
                            [&](Type type) { return typeConverter.isLegal(type); });
      });
    });
    target.addDynamicallyLegalOp<func::CallOp, func::ReturnOp,
                                 cf::BranchOp, cf::CondBranchOp>(
        [&](Operation *op) { return typeConverter.isLegal(op); });
    target.addDynamicallyLegalOp<sec::ConstIntOp>([&](sec::ConstIntOp op) {
      auto integer = dyn_cast<IntegerType>(op.getResult().getType());
      return typeConverter.isLegal(op.getOperation()) &&
             (!integer || !integer.isSignless());
    });
    target.addDynamicallyLegalOp<sec::ConstFloatOp>(
        [&](sec::ConstFloatOp op) {
          return typeConverter.isLegal(op.getOperation());
        });
    // Bool storage normally becomes memref<i8>; reference-dependent bool
    // storage keeps its high-level !sec.storage<i1> (P15-59), so its value is
    // exempt from the storage type conversion.
    auto keepsHighLevelStorage = [](Value value) {
      auto storage = dyn_cast<sec::StorageType>(value.getType());
      auto integer =
          storage ? dyn_cast<IntegerType>(storage.getElementType()) : nullptr;
      return integer && integer.isSignless() && integer.getWidth() == 1 &&
             sec::isReferenceDependentStorage(value);
    };
    auto legalExceptReferenceStorage = [&](Operation *op) {
      for (Value operand : op->getOperands())
        if (!keepsHighLevelStorage(operand) &&
            !typeConverter.isLegal(operand.getType()))
          return false;
      for (Value result : op->getResults())
        if (!keepsHighLevelStorage(result) &&
            !typeConverter.isLegal(result.getType()))
          return false;
      return true;
    };
    target.addDynamicallyLegalOp<sec::StorageDeclareOp, sec::StorageInitOp,
                                 sec::StorageLoadOp, sec::StorageStoreOp,
                                 sec::PlaceStorageOp>(legalExceptReferenceStorage);
    target.addDynamicallyLegalOp<sec::CallDirectOp, sec::CallForeignOp>(
        [&](Operation *op) { return typeConverter.isLegal(op); });
    target.addDynamicallyLegalOp<
        sec::PlaceValueOp, sec::PlaceStaticOp, sec::PlaceFieldOp, sec::PlaceArrayIndexInBoundsOp,
        sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp, sec::PlaceDerefOp,
        sec::PlaceReadOp, sec::PlaceWriteOp, sec::RefBorrowSharedOp,
        sec::RefBorrowMutOp, sec::RefCopySharedOp, sec::RefMoveOp,
        sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::RefFromRawOp, sec::RefIsValidOp, sec::LoweredTypedAddressOp, sec::LoweredRebaseReferenceOp,
        sec::RefCompareOp, sec::RefEndBorrowOp,
        sec::SliceRangeNormalizeOp, sec::SliceRangeCheckOp,
        sec::SliceBorrowSharedOp, sec::SliceBorrowMutOp,
        sec::SliceReborrowSharedOp, sec::SliceReborrowMutOp,
        sec::SliceCopySharedOp, sec::SliceMoveMutOp, sec::SliceLenOp, sec::SliceDataPtrOp, sec::SliceFillOp,
        sec::SliceIndexInBoundsOp, sec::SliceElementPlaceOp,
        // P24-46: schema-20 representation operations carry their types.
        sec::ReprProjectFieldOp, sec::ReprProjectElementOp, sec::ReprProjectVariantOp,
        sec::ReprLoadValidatedOp, sec::ReprStoreValidatedOp>(
        [&](Operation *op) { return typeConverter.isLegal(op); });
    target.addDynamicallyLegalOp<
        sec::RegisterExtractOp, sec::RegisterUpdateOp,
        sec::RegisterFromBitsOp, sec::RegisterToBitsOp,
        sec::RegisterFitsBitsOp, sec::EnumIsDeclaredOp, sec::IntBitExtractOp,
        sec::IntUnaryPlusOp, sec::IntNegCheckedOp,
        sec::IntBinaryCheckedOp, sec::IntBitNotOp, sec::IntBitwiseOp,
        sec::IntShiftCheckedOp, sec::IntCmpOp, sec::NumericConvertExactOp,
        sec::NumericConvertCheckedOp, sec::DecimalToIntegerOp, sec::DecimalToFloatOp, sec::DecimalConvertOp, sec::UnitConvertOp, sec::UnitToIntegerOp, sec::UnitRoundOp, sec::NamedConvertOp,
        sec::FloatNegOp, sec::FloatBinaryOp, sec::FloatCmpOp,
        sec::FloatAbsOp, sec::FloatMinimumOp, sec::FloatMaximumOp,
        sec::FloatClassifyOp, sec::FloatRoundOp, sec::FloatPropertyOp,
        sec::FloatClampCheckedOp,
        sec::StaticLoadOp, sec::StaticStoreOp, sec::EnumConstantOp,
        sec::EnumFromIntegerOp, sec::EnumToIntegerOp, sec::EnumCmpOp,
        sec::EnumFromStringOp, sec::EnumToStringOp,
        sec::UnionConstructOp, sec::UnionIsVariantOp,
        sec::UnionUnwrapPayloadOp, sec::UnionUnwrapFieldOp,
        sec::StructConstructOp, sec::ForeignUnionConstructOp, sec::StructSpreadFieldsOp,
        sec::StructExtractOp, sec::StructReplaceFieldOp,
        sec::ArrayConstructOp, sec::ArrayDefaultOp, sec::ArrayFillOp, sec::ArrayLenOp,
        sec::ArrayIndexInBoundsOp, sec::ArrayExtractOp, sec::ArrayReplaceOp,
        sec::ArithmeticErrorFromReasonOp, sec::ResultOkOp, sec::ResultErrOp,
        sec::ResultIsErrOp, sec::ResultUnwrapOkOp, sec::ResultUnwrapErrOp,
        sec::UnitDimensionAxisCountOp, sec::StringSubrangeUncheckedOp, sec::StringByteLenOp, sec::StringRuneLenOp,
        sec::StringCompareOp, sec::StringIndexOfOp, sec::StringLastIndexOfOp,
        sec::StringByteAtOp, sec::StringDecodeNextOp, sec::StringMaterializeOp, sec::RawPtrToUIntOp, sec::AsmOp, sec::RawPtrReadOp, sec::RawPtrWriteOp, sec::VolatileReadOp, sec::VolatileWriteOp, sec::LoweredAtomicOp,
        sec::RawPtrOffsetOp, sec::RawPtrAddBytesOp, sec::RawPtrDifferenceOp,
        sec::RawPtrFromUIntOp, sec::StorageAddressOp, sec::StorageInitEmptyOp, sec::StorageIsEmptyOp, sec::RawPtrFromPlaceOp, sec::RawPtrViewOp, sec::RawPtrFieldOp,
        sec::RawPtrElementOp, sec::LoweredIntCarrierOp, sec::ArenaCreateOwnedFixedOp, sec::ArenaCreateGrowableOp, sec::ArenaNewOp>(
        [&](Operation *op) { return typeConverter.isLegal(op); });

    RewritePatternSet patterns(context);
    patterns.add<ScalarConstIntLowering, ScalarConstFloatLowering,
                 ScalarStorageDeclareLowering, ScalarStorageInitLowering,
                 ScalarStorageLoadLowering, ScalarStorageStoreLowering,
                 ScalarSecCallLowering<sec::CallDirectOp>,
                 ScalarSecCallLowering<sec::CallForeignOp>,
                 ScalarBranchLowering,
                 ScalarCondBranchLowering,
                 ScalarFunctionLowering>(typeConverter, context);
    for (StringRef operationName : {
             // MD-114: keep detached operations/proofs and resolve only scalar types.
             sec::RegisterExtractOp::getOperationName(),
             sec::RegisterUpdateOp::getOperationName(),
             sec::RegisterFromBitsOp::getOperationName(),
             sec::RegisterToBitsOp::getOperationName(),
             sec::RegisterFitsBitsOp::getOperationName(),
             sec::IntBitExtractOp::getOperationName(),
             sec::IntUnaryPlusOp::getOperationName(),
             sec::IntNegCheckedOp::getOperationName(),
             sec::IntBinaryCheckedOp::getOperationName(),
             sec::IntBitNotOp::getOperationName(),
             sec::IntBitwiseOp::getOperationName(),
             sec::IntShiftCheckedOp::getOperationName(),
             sec::IntCmpOp::getOperationName(),
             sec::NumericConvertExactOp::getOperationName(),
             sec::NumericConvertCheckedOp::getOperationName(),
             // units.md § 30: the integer candidate follows the plan's width.
             sec::DecimalToIntegerOp::getOperationName(),
             // core-library.md § 10.6: the float candidate follows the plan.
             sec::DecimalToFloatOp::getOperationName(),
             // types.md § 25: an integer source follows the plan's width.
             sec::DecimalConvertOp::getOperationName(),
             sec::UnitConvertOp::getOperationName(),
             sec::UnitToIntegerOp::getOperationName(),
             sec::UnitRoundOp::getOperationName(),
             sec::NamedConvertOp::getOperationName(),
             sec::FloatNegOp::getOperationName(),
             sec::FloatBinaryOp::getOperationName(),
             sec::FloatCmpOp::getOperationName(),
             sec::FloatAbsOp::getOperationName(),
             sec::FloatMinimumOp::getOperationName(),
             sec::FloatMaximumOp::getOperationName(),
             sec::FloatClassifyOp::getOperationName(),
             sec::FloatRoundOp::getOperationName(),
             sec::FloatPropertyOp::getOperationName(),
             sec::FloatClampCheckedOp::getOperationName(),
             sec::StaticLoadOp::getOperationName(),
             sec::StaticStoreOp::getOperationName(),
             sec::EnumConstantOp::getOperationName(),
             sec::EnumFromIntegerOp::getOperationName(),
             sec::EnumIsDeclaredOp::getOperationName(),
             sec::EnumFromStringOp::getOperationName(),
             sec::EnumToStringOp::getOperationName(),
             sec::EnumToIntegerOp::getOperationName(),
             sec::EnumCmpOp::getOperationName(),
             sec::UnionConstructOp::getOperationName(),
             sec::UnionIsVariantOp::getOperationName(),
             sec::UnionUnwrapPayloadOp::getOperationName(),
             sec::UnionUnwrapFieldOp::getOperationName(),
             sec::StructConstructOp::getOperationName(),
             sec::ForeignUnionConstructOp::getOperationName(),
             sec::StructSpreadFieldsOp::getOperationName(),
             sec::StructExtractOp::getOperationName(),
             sec::StructReplaceFieldOp::getOperationName(),
             // SEC-MLIR Package 14 sections 102 and 107 require the complete
             // high-level array operation family to participate in Package 6
             // scalar type conversion without selecting physical layout.
             sec::ArrayConstructOp::getOperationName(),
             sec::ArrayDefaultOp::getOperationName(),
             sec::ArrayFillOp::getOperationName(),
             sec::ArrayLenOp::getOperationName(),
             sec::ArrayIndexInBoundsOp::getOperationName(),
             sec::ArrayExtractOp::getOperationName(),
             sec::ArrayReplaceOp::getOperationName(),
             sec::ArithmeticErrorFromReasonOp::getOperationName(),
             sec::ResultOkOp::getOperationName(),
             sec::ResultErrOp::getOperationName(),
             sec::ResultIsErrOp::getOperationName(),
             sec::ResultUnwrapOkOp::getOperationName(),
             sec::ResultUnwrapErrOp::getOperationName(),
             // MD-062 § 7(2): AxisCount yields the plan's uint.
             sec::UnitDimensionAxisCountOp::getOperationName(),
             // P23 phase A: string counts yield the plan's uint.
             sec::StringByteLenOp::getOperationName(),
             sec::StringSubrangeUncheckedOp::getOperationName(),
             sec::StringRuneLenOp::getOperationName(),
             sec::StringCompareOp::getOperationName(),
             sec::StringIndexOfOp::getOperationName(),
             sec::StringLastIndexOfOp::getOperationName(),
             // The payload reads' byte offsets are the plan's uint.
             sec::StringByteAtOp::getOperationName(),
             sec::StringDecodeNextOp::getOperationName(),
             // A try materialization's StringError carries uint payloads.
             sec::StringMaterializeOp::getOperationName(),
             // Owned Arena creation takes a uint capacity and yields the
             // AllocationError over the plan's uint (arena.md §§ 12-13).
             sec::ArenaCreateOwnedFixedOp::getOperationName(),
             sec::ArenaCreateGrowableOp::getOperationName(),
             // Arena.New yields a reference to a scalar and the same
             // AllocationError (arena.md § 20).
             sec::ArenaNewOp::getOperationName(),
             // uint(ptr) yields the plan's uint (raw_pointers.md § 9).
             sec::RawPtrToUIntOp::getOperationName(),
             // Asm operands and outputs resolve to their carriers.
             sec::AsmOp::getOperationName(),
             // Raw access values and counts resolve to their carriers.
             sec::RawPtrReadOp::getOperationName(),
             sec::RawPtrWriteOp::getOperationName(),
             sec::VolatileReadOp::getOperationName(),
             sec::VolatileWriteOp::getOperationName(),
             sec::LoweredAtomicOp::getOperationName(),
             sec::RawPtrOffsetOp::getOperationName(),
             sec::RawPtrAddBytesOp::getOperationName(),
             sec::RawPtrDifferenceOp::getOperationName(),
             sec::RawPtrFromUIntOp::getOperationName(),
             sec::StorageAddressOp::getOperationName(),
             // The empty state of a union follows its storage type.
             sec::StorageInitEmptyOp::getOperationName(),
             sec::StorageIsEmptyOp::getOperationName(),
             sec::RawPtrFromPlaceOp::getOperationName(),
             sec::RawPtrViewOp::getOperationName(),
             sec::RawPtrFieldOp::getOperationName(),
             sec::RawPtrElementOp::getOperationName(),
             // An array index or length crosses to its carrier (P24-48).
             sec::LoweredIntCarrierOp::getOperationName(),
             // SEC-MLIR Package 15 section 32: Place and reference operations
             // take part in scalar resolution unchanged apart from types.
             sec::PlaceValueOp::getOperationName(),
             sec::PlaceStaticOp::getOperationName(),
             sec::PlaceStorageOp::getOperationName(),
             sec::PlaceFieldOp::getOperationName(),
             sec::PlaceArrayIndexInBoundsOp::getOperationName(),
             sec::PlaceArrayElementOp::getOperationName(),
             sec::PlaceUnionPayloadOp::getOperationName(),
             sec::PlaceDerefOp::getOperationName(),
             sec::PlaceReadOp::getOperationName(),
             sec::PlaceWriteOp::getOperationName(),
             // P24-46: schema-20 representation operations resolve with them.
             sec::ReprProjectFieldOp::getOperationName(),
             sec::ReprProjectElementOp::getOperationName(),
             sec::ReprProjectVariantOp::getOperationName(),
             sec::ReprLoadValidatedOp::getOperationName(),
             sec::ReprStoreValidatedOp::getOperationName(),
             sec::RefBorrowSharedOp::getOperationName(),
             sec::RefBorrowMutOp::getOperationName(),
             sec::RefCopySharedOp::getOperationName(),
             sec::RefMoveOp::getOperationName(),
             sec::RefReborrowSharedOp::getOperationName(),
             sec::RefReborrowMutOp::getOperationName(),
             sec::RefFromRawOp::getOperationName(),
             sec::LoweredTypedAddressOp::getOperationName(), sec::LoweredRebaseReferenceOp::getOperationName(),
             sec::RefIsValidOp::getOperationName(),
             sec::RefCompareOp::getOperationName(),
             sec::RefEndBorrowOp::getOperationName(),
             sec::SliceRangeNormalizeOp::getOperationName(),
             sec::SliceRangeCheckOp::getOperationName(),
             sec::SliceBorrowSharedOp::getOperationName(),
             sec::SliceBorrowMutOp::getOperationName(),
             sec::SliceReborrowSharedOp::getOperationName(),
             sec::SliceReborrowMutOp::getOperationName(),
             sec::SliceCopySharedOp::getOperationName(),
             sec::SliceMoveMutOp::getOperationName(),
             sec::SliceLenOp::getOperationName(),
             sec::SliceDataPtrOp::getOperationName(),
             sec::SliceFillOp::getOperationName(),
             sec::SliceIndexInBoundsOp::getOperationName(),
             sec::SliceElementPlaceOp::getOperationName()})
      patterns.add<ScalarSemanticIntegerLowering>(typeConverter, context,
                                                  operationName);
    populateCallOpTypeConversionPattern(patterns, typeConverter);
    populateReturnOpTypeConversionPattern(patterns, typeConverter);

    if (failed(applyPartialConversion(module, target, std::move(patterns))))
      return signalPassFailure();
    // A static declaration resolves together with its loads, stores and
    // Place roots, so the root's element type stays the declaration's
    // (MD-116 § 3(3)).
    module.walk([&](sec::StaticGlobalOp global) {
      Type resolved = typeConverter.convertType(global.getType());
      if (resolved && resolved != global.getType())
        global.setType(resolved);
    });
    sec::convertLayoutTableTypes(module, typeConverter);
  }

private:
  static IntegerType rewriterI8Type(MLIRContext *context) {
    return IntegerType::get(context, 8);
  }
};

} // namespace

std::unique_ptr<mlir::Pass> sec::createSecLowerTrivialCorePass() {
  return std::make_unique<LowerTrivialCorePass>();
}

std::unique_ptr<mlir::Pass> sec::createSecResolveScalarLayoutPass() {
  return std::make_unique<ResolveScalarLayoutPass>();
}

void sec::registerSecToCorePipelines() {
  static PassPipelineRegistration<> pipeline(
      "sec-lower-scalar-core",
      "Lower trivial and target-resolved Sec scalar semantics to core MLIR",
      [](OpPassManager &manager) {
        manager.addPass(sec::createSecLowerTrivialCorePass());
        manager.addPass(sec::createSecResolveScalarLayoutPass());
        manager.addPass(sec::createSecLowerTrivialCorePass());
      });
  (void)pipeline;
}
