// Select the hosted string descriptor and lower the P23 phase-A string value
// operations in the final binary track. A !sec.string value becomes the
// literal struct {ptr data, iN byte_count} with N the plan's index width
// (layout.md § 20(6)): no capacity, rune count or ownership field, no NUL
// terminator. Static literals become private constant byte globals with no
// runtime allocation (§ 20(8)); the empty string carries a null data pointer
// that is never read. Rune counting and content equality are module-private
// helper functions over explicit byte bounds (P23 § 35): they read only
// [data, data + byte_count), never scan for NUL and never allocate.
//
// Rules:
//   - rules/memory/layout.md — § 20(6)-(8)
//   - rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 9-12, 35
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "../SecToCore/ScalarContainers.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERSTRINGS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

constexpr StringLiteral runeCountHelper = "__sec_string_rune_count";
constexpr StringLiteral equalsHelper = "__sec_string_equals";

// The plan facts this pass reads once per module.
struct StringPlan {
  IntegerType count;              // index-width byte/rune count
  LLVM::LLVMPointerType pointer;  // data pointer
  LLVM::LLVMStructType descriptor;
};

StringPlan stringPlan(ModuleOp module) {
  MLIRContext *context = module.getContext();
  uint64_t width = DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue();
  StringPlan plan;
  plan.count = IntegerType::get(context, width);
  plan.pointer = LLVM::LLVMPointerType::get(context);
  plan.descriptor = LLVM::LLVMStructType::getLiteral(context, {plan.pointer, plan.count});
  return plan;
}

bool isStringOperation(Operation *op) {
  if (isa<sec::ConstStringOp, sec::StringByteLenOp, sec::StringEqualsOp>(op))
    return true;
  if (auto runes = dyn_cast<sec::StringRuneLenOp>(op))
    return isa<sec::StringType>(runes.getSource().getType());
  return false;
}

// Bridge a signless count to the op's semantic uint result; the checked
// integer pass already bridged that uint to the same signless carrier, and
// the pair is folded after conversion.
Value bridge(OpBuilder &builder, Location location, Value value, Type type) {
  if (value.getType() == type)
    return value;
  return builder.create<UnrealizedConversionCastOp>(location, type, value).getResult(0);
}

Value constantCount(OpBuilder &builder, Location location, IntegerType type, uint64_t value) {
  return builder.create<LLVM::ConstantOp>(location, type, builder.getIntegerAttr(type, value));
}

// One private constant global per distinct literal payload.
class LiteralTable {
public:
  explicit LiteralTable(ModuleOp module) : module(module) {}

  LLVM::GlobalOp global(StringRef bytes) {
    auto found = globals.find(bytes);
    if (found != globals.end())
      return found->second;
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToStart(module.getBody());
    auto arrayType = LLVM::LLVMArrayType::get(IntegerType::get(module.getContext(), 8), bytes.size());
    std::string name = "__sec_str." + std::to_string(globals.size());
    auto global = builder.create<LLVM::GlobalOp>(
        module.getLoc(), arrayType, /*isConstant=*/true, LLVM::Linkage::Private, name,
        builder.getStringAttr(bytes), /*alignment=*/1);
    global.setUnnamedAddr(LLVM::UnnamedAddr::Global);
    globals[bytes.str()] = global;
    return global;
  }

private:
  ModuleOp module;
  std::map<std::string, LLVM::GlobalOp, std::less<>> globals;
};

// Builds the module-private helpers on first use.
class Helpers {
public:
  Helpers(ModuleOp module, const StringPlan &plan) : module(module), plan(plan) {}

  // fn(ptr data, iN bytes) -> iN: number of non-continuation bytes, which is
  // the scalar count of valid UTF-8 (P23 § 11; every string is valid UTF-8).
  LLVM::LLVMFuncOp runeCount() {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(runeCountHelper))
      return existing;
    MLIRContext *context = module.getContext();
    Location loc = module.getLoc();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    auto type = LLVM::LLVMFunctionType::get(plan.count, {plan.pointer, plan.count});
    auto func = builder.create<LLVM::LLVMFuncOp>(loc, runeCountHelper, type, LLVM::Linkage::Private);
    Type i8 = IntegerType::get(context, 8);
    Block *entry = func.addEntryBlock(builder);
    Block *loop = builder.createBlock(&func.getBody(), {}, {plan.count, plan.count}, {loc, loc});
    Block *body = builder.createBlock(&func.getBody());
    Block *exit = builder.createBlock(&func.getBody(), {}, {plan.count}, {loc});
    Value data = entry->getArgument(0), bytes = entry->getArgument(1);

    builder.setInsertionPointToEnd(entry);
    Value zero = constantCount(builder, loc, plan.count, 0);
    builder.create<LLVM::BrOp>(loc, ValueRange{zero, zero}, loop);

    builder.setInsertionPointToEnd(loop);
    Value index = loop->getArgument(0), count = loop->getArgument(1);
    Value more = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, index, bytes);
    builder.create<LLVM::CondBrOp>(loc, more, body, ValueRange{}, exit, ValueRange{count});

    builder.setInsertionPointToEnd(body);
    Value address = builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, data, ValueRange{index});
    Value byte = builder.create<LLVM::LoadOp>(loc, i8, address);
    Value mask = builder.create<LLVM::ConstantOp>(loc, i8, builder.getIntegerAttr(i8, 0xC0));
    Value continuationTag = builder.create<LLVM::ConstantOp>(loc, i8, builder.getIntegerAttr(i8, 0x80));
    Value high = builder.create<LLVM::AndOp>(loc, byte, mask);
    Value starts = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, high, continuationTag);
    Value increment = builder.create<LLVM::ZExtOp>(loc, plan.count, starts);
    Value nextCount = builder.create<LLVM::AddOp>(loc, count, increment);
    Value one = constantCount(builder, loc, plan.count, 1);
    Value nextIndex = builder.create<LLVM::AddOp>(loc, index, one);
    builder.create<LLVM::BrOp>(loc, ValueRange{nextIndex, nextCount}, loop);

    builder.setInsertionPointToEnd(exit);
    builder.create<LLVM::ReturnOp>(loc, exit->getArgument(0));
    return func;
  }

  // fn(ptr a, iN an, ptr b, iN bn) -> i1: equal byte counts and equal bytes.
  // Valid UTF-8 content equality is byte equality (P23 § 12).
  LLVM::LLVMFuncOp equals() {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(equalsHelper))
      return existing;
    MLIRContext *context = module.getContext();
    Location loc = module.getLoc();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    Type i1 = IntegerType::get(context, 1);
    Type i8 = IntegerType::get(context, 8);
    auto type = LLVM::LLVMFunctionType::get(i1, {plan.pointer, plan.count, plan.pointer, plan.count});
    auto func = builder.create<LLVM::LLVMFuncOp>(loc, equalsHelper, type, LLVM::Linkage::Private);
    Block *entry = func.addEntryBlock(builder);
    Block *loop = builder.createBlock(&func.getBody(), {}, {plan.count}, {loc});
    Block *body = builder.createBlock(&func.getBody());
    Block *same = builder.createBlock(&func.getBody());
    Block *differ = builder.createBlock(&func.getBody());
    Value left = entry->getArgument(0), leftBytes = entry->getArgument(1);
    Value right = entry->getArgument(2), rightBytes = entry->getArgument(3);

    builder.setInsertionPointToEnd(entry);
    Value sizes = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, leftBytes, rightBytes);
    Value zero = constantCount(builder, loc, plan.count, 0);
    builder.create<LLVM::CondBrOp>(loc, sizes, loop, ValueRange{zero}, differ, ValueRange{});

    builder.setInsertionPointToEnd(loop);
    Value index = loop->getArgument(0);
    Value more = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, index, leftBytes);
    builder.create<LLVM::CondBrOp>(loc, more, body, ValueRange{}, same, ValueRange{});

    builder.setInsertionPointToEnd(body);
    Value leftByte = builder.create<LLVM::LoadOp>(
        loc, i8, builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, left, ValueRange{index}));
    Value rightByte = builder.create<LLVM::LoadOp>(
        loc, i8, builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, right, ValueRange{index}));
    Value equal = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, leftByte, rightByte);
    Value next = builder.create<LLVM::AddOp>(loc, index, constantCount(builder, loc, plan.count, 1));
    builder.create<LLVM::CondBrOp>(loc, equal, loop, ValueRange{next}, differ, ValueRange{});

    builder.setInsertionPointToEnd(same);
    builder.create<LLVM::ReturnOp>(loc, builder.create<LLVM::ConstantOp>(loc, i1, builder.getBoolAttr(true)).getResult());
    builder.setInsertionPointToEnd(differ);
    builder.create<LLVM::ReturnOp>(loc, builder.create<LLVM::ConstantOp>(loc, i1, builder.getBoolAttr(false)).getResult());
    return func;
  }

private:
  ModuleOp module;
  const StringPlan &plan;
};

struct Shared {
  StringPlan plan;
  LiteralTable &literals;
  Helpers &helpers;
};

template <typename Op>
class StringPattern : public OpConversionPattern<Op> {
public:
  StringPattern(const TypeConverter &converter, MLIRContext *context, Shared &shared)
      : OpConversionPattern<Op>(converter, context), shared(shared) {}

protected:
  Shared &shared;
};

class ConstStringLowering : public StringPattern<sec::ConstStringOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ConstStringOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    StringRef bytes = op.getValue();
    Value data;
    if (bytes.empty()) {
      data = rewriter.create<LLVM::ZeroOp>(loc, shared.plan.pointer);
    } else {
      LLVM::GlobalOp global = shared.literals.global(bytes);
      data = rewriter.create<LLVM::AddressOfOp>(loc, global);
    }
    Value value = rewriter.create<LLVM::UndefOp>(loc, shared.plan.descriptor);
    value = rewriter.create<LLVM::InsertValueOp>(loc, value, data, ArrayRef<int64_t>{0});
    value = rewriter.create<LLVM::InsertValueOp>(
        loc, value, constantCount(rewriter, loc, shared.plan.count, bytes.size()), ArrayRef<int64_t>{1});
    rewriter.replaceOp(op, value);
    return success();
  }
};

class ByteLenLowering : public StringPattern<sec::StringByteLenOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringByteLenOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{1});
    rewriter.replaceOp(op, bridge(rewriter, loc, bytes, op.getLength().getType()));
    return success();
  }
};

class RuneLenLowering : public StringPattern<sec::StringRuneLenOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringRuneLenOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isa<sec::StringType>(op.getSource().getType()))
      return failure();
    Location loc = op.getLoc();
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{0});
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{1});
    auto call = rewriter.create<LLVM::CallOp>(loc, shared.helpers.runeCount(), ValueRange{data, bytes});
    rewriter.replaceOp(op, bridge(rewriter, loc, call.getResult(), op.getLength().getType()));
    return success();
  }
};

class EqualsLowering : public StringPattern<sec::StringEqualsOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringEqualsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    auto field = [&](Value value, int64_t index) -> Value {
      return rewriter.create<LLVM::ExtractValueOp>(loc, value, ArrayRef<int64_t>{index});
    };
    auto call = rewriter.create<LLVM::CallOp>(
        loc, shared.helpers.equals(),
        ValueRange{field(adaptor.getLeft(), 0), field(adaptor.getLeft(), 1),
                   field(adaptor.getRight(), 0), field(adaptor.getRight(), 1)});
    rewriter.replaceOp(op, call.getResult());
    return success();
  }
};

class StringFunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(), &signature)))
      return failure();
    rewriter.modifyOpInPlace(op, [&] {
      op.setType(FunctionType::get(rewriter.getContext(), signature.getConvertedTypes(), results));
    });
    return success();
  }
};

// Fold count -> !sec.uint -> count cast pairs left by bridge() against the
// checked-integer pass's own bridges, so no semantic uint reaches finalize.
void foldBridgePairs(ModuleOp module) {
  SmallVector<UnrealizedConversionCastOp> casts;
  module.walk([&](UnrealizedConversionCastOp cast) {
    if (cast->getNumResults() == 1 && cast->getNumOperands() == 1 &&
        isa<sec::SecDialect>(cast.getResult(0).getType().getDialect()))
      casts.push_back(cast);
  });
  for (UnrealizedConversionCastOp cast : casts) {
    Value input = cast.getOperand(0);
    for (OpOperand &use : llvm::make_early_inc_range(cast.getResult(0).getUses())) {
      auto next = dyn_cast<UnrealizedConversionCastOp>(use.getOwner());
      if (!next || next->getNumResults() != 1 || next->getNumOperands() != 1 ||
          next.getResult(0).getType() != input.getType())
        continue;
      next.getResult(0).replaceAllUsesWith(input);
      next.erase();
    }
    if (cast->use_empty())
      cast.erase();
  }
}

// Result and union operations that only carry a string payload keep their
// semantics with the converted descriptor type; sec-lower-tagged-values then
// places the descriptor in its payload slot (layout.md §§ 15, 20(6)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 7, 26.
class StringTransportLowering : public ConversionPattern {
public:
  StringTransportLowering(TypeConverter &converter, MLIRContext *context,
                          StringRef name)
      : ConversionPattern(converter, name, 1, context) {}
  LogicalResult matchAndRewrite(Operation *op, ArrayRef<Value> operands,
                                ConversionPatternRewriter &rewriter) const override {
    SmallVector<Type> types;
    if (failed(getTypeConverter()->convertTypes(op->getResultTypes(), types)))
      return failure();
    OperationState state(op->getLoc(), op->getName());
    state.addOperands(operands);
    state.addTypes(types);
    state.addAttributes(op->getAttrs());
    state.addSuccessors(op->getSuccessors());
    Operation *replacement = rewriter.create(state);
    rewriter.replaceOp(op, replacement->getResults());
    return success();
  }
};

struct LowerStringsPass : sec::impl::SecLowerStringsBase<LowerStringsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = &getContext();
    bool any = false;
    module.walk([&](Operation *op) {
      if (isStringOperation(op))
        any = true;
    });
    StringPlan plan = stringPlan(module);
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    converter.addConversion([plan](sec::StringType) -> Type { return plan.descriptor; });
    // A Result or union carrying a string payload converts that payload.
    sec::addScalarContainerConversions(converter, context);
    auto materialize = [](OpBuilder &builder, Type type, ValueRange inputs, Location location) -> Value {
      if (inputs.size() != 1)
        return Value();
      return builder.create<UnrealizedConversionCastOp>(location, type, inputs).getResult(0);
    };
    converter.addSourceMaterialization(materialize);
    converter.addTargetMaterialization(materialize);

    // Nothing to do for a module without string values or signatures.
    bool signatures = false;
    module.walk([&](func::FuncOp func) {
      if (!converter.isSignatureLegal(func.getFunctionType()))
        signatures = true;
    });
    if (!any && !signatures)
      return;

    LiteralTable literals(module);
    Helpers helpers(module, plan);
    Shared shared{plan, literals, helpers};

    ConversionTarget target(*context);
    target.addLegalDialect<LLVM::LLVMDialect>();
    target.addLegalOp<UnrealizedConversionCastOp>();
    target.markUnknownOpDynamicallyLegal([&](Operation *op) {
      return !isStringOperation(op) && converter.isLegal(op);
    });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) && converter.isLegal(&op.getBody());
    });

    RewritePatternSet patterns(context);
    patterns.add<ConstStringLowering, ByteLenLowering, RuneLenLowering, EqualsLowering>(converter, context, shared);
    patterns.add<StringFunctionLowering>(converter, context);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    populateBranchOpInterfaceTypeConversionPattern(patterns, converter);
    for (StringRef name : {sec::ResultOkOp::getOperationName(),
                           sec::ResultErrOp::getOperationName(),
                           sec::ResultIsErrOp::getOperationName(),
                           sec::ResultUnwrapOkOp::getOperationName(),
                           sec::ResultUnwrapErrOp::getOperationName(),
                           sec::UnionConstructOp::getOperationName(),
                           sec::UnionIsVariantOp::getOperationName(),
                           sec::UnionUnwrapPayloadOp::getOperationName(),
                           sec::UnionUnwrapFieldOp::getOperationName()})
      patterns.add<StringTransportLowering>(converter, context, name);
    if (failed(applyPartialConversion(module, target, std::move(patterns))))
      return signalPassFailure();
    foldBridgePairs(module);
  }
};

} // namespace
