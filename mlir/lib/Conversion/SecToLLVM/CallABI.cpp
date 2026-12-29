// The physical call contract of schema 21 (SEC-MLIR-P25). Values have their
// LLVM types here; the CallABIPlan of each function decides whether a value
// travels as itself, as parts, by address or not at all.
//
//   sec-lower-call-abi         signatures, entries, returns and calls
//   sec-verify-abi-lowering    the lowered form against the plans
//   sec-lower-abi-transport    sec.abi operations to stack loads and stores
//   sec-bind-foreign-symbols   foreign declarations to their C symbols
//   sec-attach-call-transport  callee attributes on the final LLVM calls
//   sec-hide-module-symbols    Sec definitions out of the exported symbols
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 33-41, 44
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v21.md — §§ 3-6, 11
//   - rules/platform/abi.md — §§ 9-18, 21
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/CallABI.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/SymbolTable.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Target/LLVMIR/TypeToLLVM.h"
#include "llvm/IR/DataLayout.h"
#include "llvm/IR/LLVMContext.h"
#include "llvm/Support/MathExtras.h"

namespace sec {
#define GEN_PASS_DEF_SECEXPANDCVARIADICS
#define GEN_PASS_DEF_SECLOWERCALLABI
#define GEN_PASS_DEF_SECVERIFYABILOWERING
#define GEN_PASS_DEF_SECLOWERABITRANSPORT
#define GEN_PASS_DEF_SECBINDFOREIGNSYMBOLS
#define GEN_PASS_DEF_SECATTACHCALLTRANSPORT
#define GEN_PASS_DEF_SECHIDEMODULESYMBOLS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;
using sec::abi::CallPlan;
using sec::abi::PlannedValue;

namespace {

constexpr StringLiteral referenceName = "sec.abi.call_plan";
// loweredName marks a function whose signature is already physical, and keeps
// the source value of each physical input for diagnostics and debug maps.
constexpr StringLiteral loweredName = "sec.abi.lowered_inputs";

// A declaration whose calls take the code address from a dispatch table or a
// function value (Interfaces.cpp).
bool isDispatchedCallee(func::FuncOp function) { return function->hasAttr("sec.dispatched_callee"); }

// The callee of a call through a C function pointer, a dispatch table or a
// function value: the
// code address is its first input and no parameter of the signature.
bool isPointerCallee(func::FuncOp function) {
  if (isDispatchedCallee(function))
    return true;
  auto marked = function->getAttrOfType<BoolAttr>("sec.c_pointer_callee");
  return marked && marked.getValue();
}

// One input of the function before lowering: a planned parameter, or a
// compiler input that keeps its form.
struct Input {
  Type type;
  std::optional<unsigned> parameter;
  // vararg is the index of an extra argument of a C variadic call.
  std::optional<unsigned> vararg;
  bool whole = true;
  SmallVector<Type, 2> physical;
};

// How one function crosses the call boundary.
struct Transport {
  CallPlan plan;
  sec::CallPlanRefAttr reference;
  SmallVector<Input, 4> inputs;
  Type resultType;
  bool resultWhole = true, returnStorage = false;
  SmallVector<Type, 2> resultParts;
  FunctionType physical;
};

Type physicalResult(MLIRContext *context, ArrayRef<Type> parts) {
  return parts.size() == 1 ? parts.front() : Type(LLVM::LLVMStructType::getLiteral(context, parts));
}

DictionaryAttr extensionOf(Builder &builder, const PlannedValue &value) {
  if (value.parts.size() == 1 && value.parts[0].extension == "sign")
    return builder.getDictionaryAttr(builder.getNamedAttr("llvm.signext", builder.getUnitAttr()));
  if (value.parts.size() == 1 && value.parts[0].extension == "zero")
    return builder.getDictionaryAttr(builder.getNamedAttr("llvm.zeroext", builder.getUnitAttr()));
  return builder.getDictionaryAttr({});
}

// The attributes one parameter's physical input needs besides its type.
DictionaryAttr inputAttributes(Builder &builder, const PlannedValue &value, Type semantic, bool whole) {
  if (whole)
    return isa<IntegerType>(semantic) ? extensionOf(builder, value) : builder.getDictionaryAttr({});
  auto align = builder.getNamedAttr("llvm.align", builder.getI64IntegerAttr(value.align));
  if (value.inMemory())
    return builder.getDictionaryAttr({align, builder.getNamedAttr("llvm.byval", TypeAttr::get(semantic))});
  if (value.indirect())
    return builder.getDictionaryAttr({align});
  return builder.getDictionaryAttr({});
}

DictionaryAttr returnStorageAttributes(Builder &builder, const PlannedValue &value, Type semantic) {
  return builder.getDictionaryAttr({builder.getNamedAttr("llvm.align", builder.getI64IntegerAttr(value.align)),
                                    builder.getNamedAttr("llvm.noalias", builder.getUnitAttr()),
                                    builder.getNamedAttr("llvm.sret", TypeAttr::get(semantic))});
}

// Sizes come from the target's own LLVM data layout, the one the object is
// compiled with.
class TargetSizes {
public:
  explicit TargetSizes(ModuleOp module) : module(module), translator(context) {
    if (auto text = module->getAttrOfType<StringAttr>("sec.target_data_layout"))
      if (auto parsed = llvm::DataLayout::parse(text.getValue()))
        layout = *parsed;
      else
        llvm::consumeError(parsed.takeError());
  }
  LogicalResult check(func::FuncOp function, const Twine &what, const PlannedValue &value, Type type) {
    uint64_t size = 0;
    if (isa<IndexType>(type))
      size = sec::abi::wordBytes(module);
    else if (!LLVM::isCompatibleType(type))
      return function.emitError() << "the Sec MLIR -> LLVM track does not lower " << what << " of type " << type << " yet";
    else if (!layout)
      return function.emitError("needs sec.target_data_layout to lower its call ABI plan");
    else
      size = layout->getTypeAllocSize(translator.translateType(type));
    if (size != value.size)
      return function.emitError() << what << " takes " << size << " bytes as " << type << " but its call ABI plan classified "
                                  << value.size << " bytes";
    return success();
  }

private:
  ModuleOp module;
  llvm::LLVMContext context;
  LLVM::TypeToLLVMIRTranslator translator;
  std::optional<llvm::DataLayout> layout;
};

FailureOr<Transport> transportOf(func::FuncOp function, const CallPlan &plan, TargetSizes &sizes) {
  auto module = function->getParentOfType<ModuleOp>();
  MLIRContext *context = function.getContext();
  Transport out;
  out.plan = plan;
  out.reference = function->getAttrOfType<sec::CallPlanRefAttr>(referenceName);
  FunctionType type = function.getFunctionType();
  if (type.getNumResults() != (plan.result ? 1u : 0u))
    return function.emitError() << "and its call ABI plan disagree about a result";
  SmallVector<Type> inputs, results;
  if (plan.result) {
    out.resultType = type.getResult(0);
    if (failed(sizes.check(function, "the result", *plan.result, out.resultType)))
      return failure();
    out.returnStorage = plan.result->indirect();
    out.resultWhole = sec::abi::travelsWhole(module, *plan.result, out.resultType);
    if (out.returnStorage) {
      inputs.push_back(LLVM::LLVMPointerType::get(context));
    } else {
      out.resultParts = sec::abi::transportTypes(module, *plan.result, out.resultType);
      if (!out.resultParts.empty())
        results.push_back(physicalResult(context, out.resultParts));
    }
  }
  for (Type input : type.getInputs())
    out.inputs.push_back({input, std::nullopt, std::nullopt, true, {input}});
  for (auto [index, value] : llvm::enumerate(plan.parameters)) {
    // The plan of a slot counts from the object, not from the code address.
    size_t position = value.operand + isDispatchedCallee(function);
    if (position >= out.inputs.size())
      return function.emitError() << "call ABI plan maps parameter " << index << " to a missing input";
    Input &input = out.inputs[position];
    if (failed(sizes.check(function, "parameter " + Twine(index), value, input.type)))
      return failure();
    input.parameter = index;
    input.whole = sec::abi::travelsWhole(module, value, input.type);
    input.physical = sec::abi::transportTypes(module, value, input.type);
  }
  for (auto [index, value] : llvm::enumerate(plan.varargs)) {
    // The extra arguments follow the declared ones; each is one scalar.
    size_t position = plan.parameters.size() + isPointerCallee(function) + index;
    if (position >= out.inputs.size() || !sec::abi::travelsWhole(module, value, out.inputs[position].type))
      return function.emitError() << "the Sec MLIR -> LLVM track does not lower variadic argument " << index << " yet";
    if (failed(sizes.check(function, "variadic argument " + Twine(index), value, out.inputs[position].type)))
      return failure();
    out.inputs[position].vararg = index;
  }
  for (const Input &input : out.inputs)
    llvm::append_range(inputs, input.physical);
  out.physical = FunctionType::get(context, inputs, results);
  return out;
}

struct ExpandCVariadicsPass final : sec::impl::SecExpandCVariadicsBase<ExpandCVariadicsPass> {
  void runOnOperation() override {
    SymbolTable symbols(getOperation());
    llvm::DenseMap<std::pair<Operation *, Attribute>, func::FuncOp> copies;
    getOperation().walk([&](sec::CallForeignOp call) {
      auto function = symbols.lookup<func::FuncOp>(call.getCallee());
      auto variadic = function ? function->getAttrOfType<BoolAttr>("sec.c_variadic") : BoolAttr();
      if (!variadic || !variadic.getValue() || call->getNumOperands() == function.getNumArguments())
        return;
      Attribute reference = call->getAttr(referenceName);
      if (!reference) {
        call.emitError("needs the call ABI plan of its variadic arguments");
        return signalPassFailure();
      }
      func::FuncOp &copy = copies[{function, reference}];
      if (!copy) {
        Builder builder(call.getContext());
        copy = function.clone();
        copy.setFunctionType(builder.getFunctionType(call->getOperandTypes(), function.getResultTypes()));
        SmallVector<DictionaryAttr> attributes;
        function.getAllArgAttrs(attributes);
        auto plan = sec::abi::callPlanOf(call);
        if (failed(plan) || !*plan || attributes.size() + (*plan)->varargs.size() != call->getNumOperands()) {
          call.emitError("needs a resolved call ABI plan of its variadic arguments");
          return signalPassFailure();
        }
        for (const PlannedValue &extra : (*plan)->varargs) {
          // A foreign scalar names its C type, as the declared ones do. The
          // plan spells a builtin scalar as ":kind:name".
          bool scalar = isa<IntegerType, FloatType>(call->getOperand(attributes.size()).getType());
          attributes.push_back(scalar ? builder.getDictionaryAttr(builder.getNamedAttr("sec.scalar_kind", builder.getStringAttr(extra.sourceType.drop_front().split(':').second)))
                                      : builder.getDictionaryAttr({}));
        }
        copy.setAllArgAttrs(attributes);
        copy->setAttr(referenceName, reference);
        if (auto link = copy->getAttrOfType<StringAttr>("sec.link_name"); !isPointerCallee(function) && (!link || link.getValue().empty()))
          copy->setAttr("sec.link_name", copy->getAttr("sec.source_name"));
        symbols.insert(copy);
      }
      call.setCallee(copy.getSymName());
    });
  }
};

struct LowerCallABIPass final : sec::impl::SecLowerCallABIBase<LowerCallABIPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (!module->hasAttr("sec.abi.call_plans"))
      return;
    TargetSizes sizes(module);
    llvm::MapVector<StringAttr, Transport> transports;
    for (func::FuncOp function : module.getOps<func::FuncOp>()) {
      auto plan = sec::abi::callPlanOf(function);
      if (failed(plan))
        return signalPassFailure();
      if (!*plan || !(*plan)->resolved() || function->hasAttr(loweredName))
        continue;
      auto transport = transportOf(function, **plan, sizes);
      if (failed(transport))
        return signalPassFailure();
      transports.insert({function.getSymNameAttr(), std::move(*transport)});
    }
    // Only a direct call can follow its callee to the physical signature.
    SmallVector<func::CallOp> calls;
    bool rejected = false;
    module.walk([&](Operation *operation) {
      if (auto call = dyn_cast<func::CallOp>(operation)) {
        if (transports.contains(call.getCalleeAttr().getAttr()))
          calls.push_back(call);
      } else if (auto constant = dyn_cast<func::ConstantOp>(operation);
                 constant && transports.contains(constant.getValueAttr().getAttr())) {
        constant.emitError() << "the Sec MLIR -> LLVM track does not lower the address of @" << constant.getValue() << " yet";
        rejected = true;
      }
    });
    if (rejected)
      return signalPassFailure();
    for (func::CallOp call : calls)
      lowerCall(call, transports.find(call.getCalleeAttr().getAttr())->second);
    for (func::FuncOp function : module.getOps<func::FuncOp>())
      if (auto found = transports.find(function.getSymNameAttr()); found != transports.end())
        lowerFunction(function, found->second);
  }

  static void lowerCall(func::CallOp call, const Transport &transport) {
    OpBuilder builder(call);
    Location loc = call.getLoc();
    Type pointer = LLVM::LLVMPointerType::get(builder.getContext());
    SmallVector<Value> operands;
    if (transport.returnStorage)
      operands.push_back(sec::ABIPrepareReturnOp::create(builder, loc, pointer, transport.reference, TypeAttr::get(transport.resultType)));
    for (auto [input, value] : llvm::zip_equal(transport.inputs, call.getOperands())) {
      if (input.whole) {
        operands.push_back(value);
        continue;
      }
      const PlannedValue &planned = transport.plan.parameters[*input.parameter];
      if (planned.indirect() || planned.inMemory())
        operands.push_back(sec::ABIPrepareIndirectOp::create(builder, loc, pointer, transport.reference, *input.parameter, value));
      else if (!planned.ignored())
        llvm::append_range(operands, sec::ABIPackArgOp::create(builder, loc, input.physical, transport.reference, *input.parameter, value).getParts());
    }
    auto lowered = func::CallOp::create(builder, loc, call.getCallee(), transport.physical.getResults(), operands);
    lowered->setDiscardableAttrs(call->getDiscardableAttrDictionary());
    lowered->setAttr(referenceName, transport.reference);
    if (transport.resultType) {
      Value result;
      if (transport.resultWhole && !transport.returnStorage) {
        result = lowered.getResult(0);
      } else {
        SmallVector<Value> parts;
        if (transport.returnStorage)
          parts.push_back(operands.front());
        else if (transport.resultParts.size() == 1)
          parts.push_back(lowered.getResult(0));
        else
          for (int64_t index = 0, count = transport.resultParts.size(); index < count; ++index)
            parts.push_back(LLVM::ExtractValueOp::create(builder, loc, lowered.getResult(0), ArrayRef<int64_t>{index}));
        result = sec::ABIUnpackReturnOp::create(builder, loc, transport.resultType, transport.reference, parts);
      }
      call.getResult(0).replaceAllUsesWith(result);
    }
    call.erase();
  }

  static void lowerFunction(func::FuncOp function, const Transport &transport) {
    OpBuilder builder(function.getContext());
    SmallVector<DictionaryAttr> attributes;
    SmallVector<Attribute> sources;
    if (transport.returnStorage) {
      attributes.push_back(returnStorageAttributes(builder, *transport.plan.result, transport.resultType));
      sources.push_back(builder.getStringAttr("return-storage"));
    }
    for (auto [index, input] : llvm::enumerate(transport.inputs)) {
      DictionaryAttr own = input.vararg     ? inputAttributes(builder, transport.plan.varargs[*input.vararg], input.type, true)
                           : input.parameter ? inputAttributes(builder, transport.plan.parameters[*input.parameter], input.type, input.whole)
                                           : builder.getDictionaryAttr({});
      for (size_t part = 0; part < input.physical.size(); ++part) {
        attributes.push_back(own);
        sources.push_back(builder.getStringAttr(input.parameter ? "parameter " + Twine(*input.parameter) + "." + Twine(part)
                                                : input.vararg  ? "variadic argument " + Twine(*input.vararg)
                                                                : "compiler input " + Twine(index)));
      }
    }
    DictionaryAttr resultAttributes = builder.getDictionaryAttr({});
    if (transport.resultType && transport.resultWhole && !transport.returnStorage && isa<IntegerType>(transport.resultType))
      resultAttributes = extensionOf(builder, *transport.plan.result);
    // sec.parameter_names describes the source parameters; the sources above
    // map each physical input back to them.
    function.setFunctionType(transport.physical);
    function.setAllArgAttrs(attributes);
    function.setAllResultAttrs(SmallVector<DictionaryAttr>(transport.physical.getNumResults(), resultAttributes));
    function->setAttr(loweredName, builder.getArrayAttr(sources));
    if (function.isExternal())
      return;

    Block &entry = function.front();
    SmallVector<BlockArgument> old(entry.getArguments());
    builder.setInsertionPointToStart(&entry);
    Value storage;
    if (transport.returnStorage)
      storage = entry.addArgument(transport.physical.getInput(0), function.getLoc());
    for (auto [input, argument] : llvm::zip_equal(transport.inputs, old)) {
      SmallVector<Value> parts;
      for (Type type : input.physical)
        parts.push_back(entry.addArgument(type, argument.getLoc()));
      Value value = input.whole ? parts.front()
                                : sec::ABIUnpackArgOp::create(builder, argument.getLoc(), input.type, transport.reference, *input.parameter, parts).getValue();
      argument.replaceAllUsesWith(value);
    }
    entry.eraseArguments(0, old.size());
    if (!transport.resultType || (transport.resultWhole && !transport.returnStorage))
      return;
    function.walk([&](func::ReturnOp exit) {
      builder.setInsertionPoint(exit);
      Location loc = exit.getLoc();
      SmallVector<Value> parts =
          sec::ABIPackReturnOp::create(builder, loc, transport.returnStorage ? TypeRange() : TypeRange(transport.resultParts),
                                       transport.reference, exit.getOperand(0), storage)
              .getParts();
      if (parts.size() > 1) {
        Value whole = LLVM::UndefOp::create(builder, loc, transport.physical.getResult(0));
        for (auto [index, part] : llvm::enumerate(parts))
          whole = LLVM::InsertValueOp::create(builder, loc, whole, part, ArrayRef<int64_t>{int64_t(index)});
        parts = {whole};
      }
      exit->setOperands(parts);
    });
  }
};

struct VerifyABILoweringPass final : sec::impl::SecVerifyABILoweringBase<VerifyABILoweringPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (!module->hasAttr("sec.abi.call_plans"))
      return;
    bool failed = false;
    for (func::FuncOp function : module.getOps<func::FuncOp>()) {
      auto plan = sec::abi::callPlanOf(function);
      if (mlir::failed(plan)) {
        failed = true;
        continue;
      }
      if (*plan && (*plan)->resolved() && mlir::failed(verifyFunction(module, function, **plan)))
        failed = true;
    }
    SymbolTable symbols(module);
    module.walk([&](func::CallOp call) {
      auto function = symbols.lookup<func::FuncOp>(call.getCallee());
      Attribute reference = function ? function->getAttr(referenceName) : Attribute();
      if (reference && function->hasAttr(loweredName) && call->getAttr(referenceName) != reference) {
        call.emitError() << "does not use the call ABI plan of @" << call.getCallee();
        failed = true;
      }
    });
    if (failed)
      signalPassFailure();
  }

  static LogicalResult verifyFunction(ModuleOp module, func::FuncOp function, const CallPlan &plan) {
    auto fail = [&]() { return function.emitError() << "lowered with call ABI plan A" << plan.id << " "; };
    auto sources = function->getAttrOfType<ArrayAttr>(loweredName);
    FunctionType type = function.getFunctionType();
    if (!sources || sources.size() != type.getNumInputs())
      return fail() << "keeps its value signature";
    bool storage = plan.hasHidden("return-storage");
    unsigned next = 0;
    if (storage) {
      if (type.getNumInputs() == 0 || !function.getArgAttr(0, "llvm.sret") || type.getNumResults() != 0)
        return fail() << "needs its return storage as the first input and no direct result";
      ++next;
    }
    next += plan.hidden.size() - storage + isPointerCallee(function);
    for (auto [index, value] : llvm::enumerate(plan.parameters)) {
      if (value.ignored())
        continue;
      if (next >= type.getNumInputs())
        return fail() << "lacks a transport for parameter " << index;
      Type first = type.getInput(next);
      SmallVector<Type, 2> expected = {first};
      if (!sec::abi::travelsWhole(module, value, first) || value.parts.size() > 1)
        expected = sec::abi::transportTypes(module, value, LLVM::LLVMStructType::getLiteral(module.getContext(), {}));
      // A two-word scalar may keep its own type.
      if (value.kind == "direct" && !isa<LLVM::LLVMPointerType, LLVM::LLVMArrayType>(first) &&
          DataLayout(module).getTypeSize(first) == value.size)
        expected = {first};
      if (type.getNumInputs() - next < expected.size() || !llvm::equal(type.getInputs().slice(next, expected.size()), expected))
        return fail() << "does not pass parameter " << index << " as " << TypeRange(expected);
      if (value.inMemory() && isa<LLVM::LLVMPointerType>(first) && !function.getArgAttr(next, "llvm.byval"))
        return fail() << "passes parameter " << index << " in stack memory without its byval type";
      next += expected.size();
    }
    for (auto [index, value] : llvm::enumerate(plan.varargs)) {
      if (next >= type.getNumInputs() || !sec::abi::travelsWhole(module, value, type.getInput(next)))
        return fail() << "lacks a transport for variadic argument " << index;
      ++next;
    }
    if (next != type.getNumInputs())
      return fail() << "has " << type.getNumInputs() << " physical inputs instead of " << next;
    if (!storage && type.getNumResults() != unsigned(plan.result && !plan.result->ignored()))
      return fail() << "and its results disagree";
    return success();
  }
};

struct LowerABITransportPass final : sec::impl::SecLowerABITransportBase<LowerABITransportPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    bool failed = false;
    SmallVector<Operation *> operations;
    module.walk([&](Operation *operation) {
      if (isa<sec::ABIPackArgOp, sec::ABIUnpackArgOp, sec::ABIPrepareIndirectOp, sec::ABIPrepareReturnOp, sec::ABIPackReturnOp,
              sec::ABIUnpackReturnOp>(operation))
        operations.push_back(operation);
    });
    llvm::DenseMap<uint32_t, CallPlan> plans;
    for (Operation *operation : operations) {
      auto reference = operation->getAttrOfType<sec::CallPlanRefAttr>("plan");
      auto found = plans.find(reference.getId());
      if (found == plans.end()) {
        auto table = module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans");
        auto record = table ? table.getAs<DictionaryAttr>(("A" + Twine(reference.getId())).str()) : DictionaryAttr();
        auto plan = record ? sec::abi::parseCallPlan(operation, reference.getId(), record) : FailureOr<CallPlan>(failure());
        if (mlir::failed(plan)) {
          operation->emitError("names no call ABI plan");
          failed = true;
          continue;
        }
        found = plans.try_emplace(reference.getId(), *plan).first;
      }
      expand(module, operation, found->second);
      operation->erase();
    }
    if (failed)
      signalPassFailure();
  }

  // Storage for one value and its parts: the last part may reach past the
  // value, up to the next word.
  static Value allocate(ModuleOp module, Operation *operation, const PlannedValue &value) {
    auto function = operation->getParentOfType<func::FuncOp>();
    OpBuilder builder = OpBuilder::atBlockBegin(&function.front());
    uint64_t word = sec::abi::wordBytes(module), bytes = llvm::alignTo(std::max<uint64_t>(value.size, 1), word);
    for (const sec::abi::Part &part : value.parts)
      bytes = std::max(bytes, llvm::alignTo((part.offsetBits + part.widthBits) / 8, word));
    MLIRContext *context = module.getContext();
    Value one = LLVM::ConstantOp::create(builder, operation->getLoc(), builder.getI32Type(), builder.getI32IntegerAttr(1));
    return LLVM::AllocaOp::create(builder, operation->getLoc(), LLVM::LLVMPointerType::get(context),
                                  LLVM::LLVMArrayType::get(builder.getI8Type(), bytes), one, alignment(module, value));
  }
  static unsigned alignment(ModuleOp module, const PlannedValue &value) {
    return std::max({value.align, value.layoutAlign, sec::abi::wordBytes(module)});
  }
  // The address and alignment of transport `index` of `count`.
  static std::pair<Value, unsigned> place(OpBuilder &builder, Location loc, Value storage, const PlannedValue &value, unsigned align,
                                          size_t index, size_t count) {
    uint64_t offset = count == value.parts.size() ? value.parts[index].offsetBits / 8 : 0;
    if (offset == 0)
      return {storage, align};
    Value address = LLVM::GEPOp::create(builder, loc, storage.getType(), builder.getI8Type(), storage,
                                        ArrayRef<LLVM::GEPArg>{int32_t(offset)}, LLVM::GEPNoWrapFlags::inbounds);
    return {address, unsigned(llvm::MinAlign(align, offset))};
  }
  static void split(ModuleOp module, OpBuilder &builder, Operation *operation, const PlannedValue &value, Value whole) {
    Location loc = operation->getLoc();
    if (operation->getNumResults() == 0)
      return;
    Value storage = allocate(module, operation, value);
    unsigned align = alignment(module, value);
    LLVM::StoreOp::create(builder, loc, whole, storage, align);
    for (OpResult part : operation->getResults()) {
      auto [address, partAlign] = place(builder, loc, storage, value, align, part.getResultNumber(), operation->getNumResults());
      part.replaceAllUsesWith(LLVM::LoadOp::create(builder, loc, part.getType(), address, partAlign));
    }
  }
  static void join(ModuleOp module, OpBuilder &builder, Operation *operation, const PlannedValue &value, OperandRange parts) {
    Location loc = operation->getLoc();
    OpResult result = operation->getResult(0);
    unsigned align = alignment(module, value);
    Value storage;
    if (value.ignored()) {
      result.replaceAllUsesWith(LLVM::ZeroOp::create(builder, loc, result.getType()));
      return;
    }
    if (value.indirect() || value.inMemory()) {
      storage = parts.front();
      align = std::max<uint64_t>(value.align, 1);
    } else {
      storage = allocate(module, operation, value);
      for (auto [index, part] : llvm::enumerate(parts)) {
        auto [address, partAlign] = place(builder, loc, storage, value, align, index, parts.size());
        LLVM::StoreOp::create(builder, loc, part, address, partAlign);
      }
    }
    result.replaceAllUsesWith(LLVM::LoadOp::create(builder, loc, result.getType(), storage, align));
  }
  static void expand(ModuleOp module, Operation *operation, const CallPlan &plan) {
    OpBuilder builder(operation);
    Location loc = operation->getLoc();
    if (auto pack = dyn_cast<sec::ABIPackArgOp>(operation)) {
      split(module, builder, operation, plan.parameters[pack.getOrdinal()], pack.getValue());
    } else if (auto unpack = dyn_cast<sec::ABIUnpackArgOp>(operation)) {
      join(module, builder, operation, plan.parameters[unpack.getOrdinal()], unpack.getParts());
    } else if (auto prepare = dyn_cast<sec::ABIPrepareIndirectOp>(operation)) {
      const PlannedValue &value = plan.parameters[prepare.getOrdinal()];
      Value storage = allocate(module, operation, value);
      LLVM::StoreOp::create(builder, loc, prepare.getValue(), storage, alignment(module, value));
      prepare.getStorage().replaceAllUsesWith(storage);
    } else if (auto prepare = dyn_cast<sec::ABIPrepareReturnOp>(operation)) {
      prepare.getStorage().replaceAllUsesWith(allocate(module, operation, *plan.result));
    } else if (auto pack = dyn_cast<sec::ABIPackReturnOp>(operation)) {
      if (Value storage = pack.getStorage())
        LLVM::StoreOp::create(builder, loc, pack.getValue(), storage, std::max<uint64_t>(plan.result->align, 1));
      else
        split(module, builder, operation, *plan.result, pack.getValue());
    } else if (auto unpack = dyn_cast<sec::ABIUnpackReturnOp>(operation)) {
      join(module, builder, operation, *plan.result, unpack.getParts());
    }
  }
};

struct BindForeignSymbolsPass final : sec::impl::SecBindForeignSymbolsBase<BindForeignSymbolsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    SymbolTable symbols(module);
    bool failed = false;
    for (func::FuncOp function : llvm::make_early_inc_range(module.getOps<func::FuncOp>())) {
      auto external = function->getAttrOfType<BoolAttr>("sec.extern");
      if (!isDispatchedCallee(function) && (!external || !external.getValue() || !function.isExternal()))
        continue;
      if (isPointerCallee(function)) {
        failed |= mlir::failed(callThroughPointer(module, symbols, function));
        continue;
      }
      auto link = function->getAttrOfType<StringAttr>("sec.link_name");
      if (!link || link.getValue().empty())
        link = function->getAttrOfType<StringAttr>("sec.source_name");
      if (!link || link.getValue().empty() || (link.getValue() == function.getSymName() && !function->hasAttr("sec.c_variadic")))
        continue;
      Operation *present = symbols.lookup(link.getValue());
      if (auto variadic = function->getAttrOfType<BoolAttr>("sec.c_variadic"); variadic && variadic.getValue()) {
        if (mlir::failed(bindVariadic(module, symbols, function, present, link.getValue()))) {
          function.emitError() << "the C variadic symbol \"" << link.getValue() << "\" has another definition or type in this module";
          failed = true;
        }
        continue;
      }
      if (!present) {
        if (mlir::failed(symbols.rename(function, link))) {
          function.emitError() << "cannot bind the foreign symbol \"" << link.getValue() << "\"";
          failed = true;
        }
        continue;
      }
      if (mlir::failed(share(module, function, present))) {
        auto diagnostic = function.emitError() << "the foreign symbol \"" << link.getValue() << "\" has another definition or type in this module";
        diagnostic.attachNote(present->getLoc()) << "it is declared here";
        failed = true;
        continue;
      }
      symbols.erase(function);
    }
    SmallVector<Operation *> bridges;
    module.walk([&](Operation *operation) {
      if (auto address = dyn_cast<sec::ABICallbackAddressOp>(operation)) {
        // The bridge has its physical C signature now.
        auto bridge = symbols.lookup<func::FuncOp>(address.getBridge());
        if (!bridge || !bridge->hasAttr(loweredName)) {
          address.emitError("needs a resolved call ABI plan of its callback bridge");
          failed = true;
          return;
        }
        OpBuilder builder(address);
        Value constant = func::ConstantOp::create(builder, address.getLoc(), bridge.getFunctionType(), address.getBridge());
        address.getPointer().replaceAllUsesWith(
            UnrealizedConversionCastOp::create(builder, address.getLoc(), address.getPointer().getType(), constant).getResult(0));
        bridges.push_back(address);
      } else if (isa<sec::ABICallbackBridgeOp>(operation)) {
        bridges.push_back(operation);
      }
    });
    for (Operation *operation : bridges)
      operation->erase();
    if (failed)
      signalPassFailure();
  }

  // The calls of the pointer callee become indirect calls of its first input
  // with the physical signature of the others. Return storage stays the first
  // argument, before the pointer.
  // Rules: rules/platform/abi.md — §§ 22, 30.
  static LogicalResult callThroughPointer(ModuleOp module, SymbolTable &symbols, func::FuncOp function) {
    Builder types(module.getContext());
    auto sources = function->getAttrOfType<ArrayAttr>(loweredName);
    if (!sources)
      return function.emitError("needs a resolved call ABI plan to call through a function pointer");
    size_t pointer = function.getNumArguments() > 1 && function.getArgAttr(0, "llvm.sret") ? 1 : 0;
    size_t fixed = llvm::count_if(sources.getAsRange<StringAttr>(), [](StringAttr source) { return !source.getValue().starts_with("variadic"); });
    auto variadic = function->getAttrOfType<BoolAttr>("sec.c_variadic");
    Type word = types.getIntegerType(sec::abi::wordBytes(module) * 8);
    auto physical = [&](Type type) { return isa<IndexType>(type) ? word : type; };
    FunctionType type = function.getFunctionType();
    SmallVector<Type> parameters;
    SmallVector<Attribute> arguments;
    ArrayAttr own = function.getAllArgAttrs();
    for (size_t index = 0; index < type.getNumInputs(); ++index) {
      if (index == pointer)
        continue;
      if (index < fixed)
        parameters.push_back(physical(type.getInput(index)));
      arguments.push_back(own ? own[index] : types.getDictionaryAttr({}));
    }
    auto signature = LLVM::LLVMFunctionType::get(type.getNumResults() == 0 ? Type(LLVM::LLVMVoidType::get(module.getContext())) : physical(type.getResult(0)),
                                                 parameters, variadic && variadic.getValue());
    SmallVector<func::CallOp> calls;
    module.walk([&](func::CallOp call) {
      if (call.getCallee() == function.getSymName())
        calls.push_back(call);
    });
    for (func::CallOp call : calls) {
      OpBuilder builder(call);
      SmallVector<Value> operands = {call.getOperand(pointer)};
      for (auto [index, operand] : llvm::enumerate(call.getOperands()))
        if (index != pointer)
          operands.push_back(isa<IndexType>(operand.getType()) ? arith::IndexCastOp::create(builder, call.getLoc(), word, operand).getResult() : operand);
      auto lowered = LLVM::CallOp::create(builder, call.getLoc(), signature, operands);
      if (!arguments.empty())
        lowered.setArgAttrsAttr(types.getArrayAttr(arguments));
      if (ArrayAttr results = function.getAllResultAttrs())
        lowered.setResAttrsAttr(results);
      if (call.getNumResults() == 1) {
        Value value = lowered.getResult();
        if (isa<IndexType>(call.getResult(0).getType()))
          value = arith::IndexCastOp::create(builder, call.getLoc(), call.getResult(0).getType(), value);
        call.getResult(0).replaceAllUsesWith(value);
      }
      call.erase();
    }
    symbols.erase(function);
    return success();
  }

  // The calls of one C variadic declaration, or of its per-call copies, become
  // LLVM variadic calls of the one symbol; LLVM then applies the target's
  // rules for the extra arguments (register counts, save areas, stack).
  static LogicalResult bindVariadic(ModuleOp module, SymbolTable &symbols, func::FuncOp function, Operation *present, StringRef link) {
    Builder types(module.getContext());
    auto sources = function->getAttrOfType<ArrayAttr>(loweredName);
    if (!sources)
      return function.emitError("needs a resolved call ABI plan to lower a C variadic call");
    size_t fixed = llvm::count_if(sources.getAsRange<StringAttr>(), [](StringAttr source) { return !source.getValue().starts_with("variadic"); });
    // `uint` is still an index here and has the target's word type in LLVM.
    Type word = types.getIntegerType(sec::abi::wordBytes(module) * 8);
    auto physical = [&](Type type) { return isa<IndexType>(type) ? word : type; };
    FunctionType type = function.getFunctionType();
    SmallVector<Type> parameters;
    for (Type input : type.getInputs().take_front(fixed))
      parameters.push_back(physical(input));
    Type result = type.getNumResults() == 0 ? Type(LLVM::LLVMVoidType::get(module.getContext())) : physical(type.getResult(0));
    auto signature = LLVM::LLVMFunctionType::get(result, parameters, /*isVarArg=*/true);
    if (present == function)
      present = nullptr;
    auto shared = dyn_cast_or_null<LLVM::LLVMFuncOp>(present);
    if (present && (!shared || !shared.isExternal() || shared.getFunctionType() != signature))
      return failure();

    ArrayAttr arguments = function.getAllArgAttrs(), results = function.getAllResultAttrs();
    auto name = FlatSymbolRefAttr::get(module.getContext(), link);
    SmallVector<func::CallOp> calls;
    module.walk([&](func::CallOp call) {
      if (call.getCallee() == function.getSymName())
        calls.push_back(call);
    });
    for (func::CallOp call : calls) {
      OpBuilder builder(call);
      SmallVector<Value> operands;
      for (Value operand : call.getOperands())
        operands.push_back(isa<IndexType>(operand.getType()) ? arith::IndexCastOp::create(builder, call.getLoc(), word, operand).getResult() : operand);
      auto lowered = LLVM::CallOp::create(builder, call.getLoc(), signature, name, operands);
      if (arguments)
        lowered.setArgAttrsAttr(arguments);
      if (results)
        lowered.setResAttrsAttr(results);
      if (call.getNumResults() == 1) {
        Value value = lowered.getResult();
        if (isa<IndexType>(call.getResult(0).getType()))
          value = arith::IndexCastOp::create(builder, call.getLoc(), call.getResult(0).getType(), value);
        call.getResult(0).replaceAllUsesWith(value);
      }
      call.erase();
    }
    Location loc = function.getLoc();
    symbols.erase(function);
    if (!shared) {
      OpBuilder builder = OpBuilder::atBlockBegin(module.getBody());
      auto declaration = LLVM::LLVMFuncOp::create(builder, loc, link, signature);
      if (arguments)
        declaration.setArgAttrsAttr(types.getArrayAttr(arguments.getValue().take_front(fixed)));
      if (results)
        declaration.setResAttrsAttr(results);
      symbols.insert(declaration);
    }
    return success();
  }

  // Redirect the calls of `function` to an equal declaration of its symbol.
  static LogicalResult share(ModuleOp module, func::FuncOp function, Operation *present) {
    FunctionType type = function.getFunctionType();
    SmallVector<func::CallOp> calls;
    module.walk([&](func::CallOp call) {
      if (call.getCallee() == function.getSymName())
        calls.push_back(call);
    });
    if (auto other = dyn_cast<func::FuncOp>(present)) {
      if (!other.isExternal() || other.getFunctionType() != type)
        return failure();
      for (func::CallOp call : calls)
        call.setCallee(other.getSymName());
      return success();
    }
    auto other = dyn_cast<LLVM::LLVMFuncOp>(present);
    if (!other || !other.isExternal() || other.isVarArg() || type.getNumResults() > 1 ||
        !llvm::equal(other.getFunctionType().getParams(), type.getInputs()) ||
        other.getFunctionType().getReturnType() !=
            (type.getNumResults() == 0 ? Type(LLVM::LLVMVoidType::get(module.getContext())) : type.getResult(0)))
      return failure();
    for (func::CallOp call : calls) {
      OpBuilder builder(call);
      auto lowered = LLVM::CallOp::create(builder, call.getLoc(), other, call.getOperands());
      call.replaceAllUsesWith(lowered.getOperation()->getResults());
      call.erase();
    }
    return success();
  }
};

struct AttachCallTransportPass final : sec::impl::SecAttachCallTransportBase<AttachCallTransportPass> {
  // LLVM reads the transport from the call as well as from the callee.
  void runOnOperation() override {
    ModuleOp module = getOperation();
    SymbolTable symbols(module);
    auto transport = [](ArrayAttr all) -> ArrayAttr {
      if (!all)
        return {};
      Builder builder(all.getContext());
      bool any = false;
      SmallVector<Attribute> out;
      for (Attribute one : all) {
        SmallVector<NamedAttribute> kept;
        for (NamedAttribute attribute : cast<DictionaryAttr>(one))
          if (llvm::is_contained({"llvm.byval", "llvm.sret", "llvm.align", "llvm.signext", "llvm.zeroext"}, attribute.getName().getValue()))
            kept.push_back(attribute);
        any |= !kept.empty();
        out.push_back(builder.getDictionaryAttr(kept));
      }
      return any ? builder.getArrayAttr(out) : ArrayAttr();
    };
    module.walk([&](LLVM::CallOp call) {
      auto callee = call.getCalleeAttr();
      auto function = callee ? symbols.lookup<LLVM::LLVMFuncOp>(callee.getValue()) : LLVM::LLVMFuncOp();
      if (!function || function.isVarArg() || function.getNumArguments() != call.getArgOperands().size())
        return;
      if (!call.getArgAttrsAttr())
        if (ArrayAttr attributes = transport(function.getArgAttrsAttr()))
          call.setArgAttrsAttr(attributes);
      if (!call.getResAttrsAttr() && call->getNumResults() == 1)
        if (ArrayAttr attributes = transport(function.getResAttrsAttr()))
          call.setResAttrsAttr(attributes);
    });
  }
};

// linking.md §§ 12-14: public in the module model is not exported from the
// binary. Hidden symbols still resolve between the objects of one link.
struct HideModuleSymbolsPass final : sec::impl::SecHideModuleSymbolsBase<HideModuleSymbolsPass> {
  void runOnOperation() override {
    // A shared static is linkonce_odr: equal copies merge within the link.
    auto linked = [](LLVM::Linkage linkage) { return linkage == LLVM::Linkage::External || linkage == LLVM::Linkage::LinkonceODR; };
    for (Operation &operation : *getOperation().getBody()) {
      if (auto function = dyn_cast<LLVM::LLVMFuncOp>(operation)) {
        if (!function.isExternal() && linked(function.getLinkage()) && function.getName() != "main")
          function.setVisibility_(LLVM::Visibility::Hidden);
      } else if (auto global = dyn_cast<LLVM::GlobalOp>(operation)) {
        bool defined = global.getValueOrNull() || global.getInitializerBlock();
        if (defined && linked(global.getLinkage()))
          global.setVisibility_(LLVM::Visibility::Hidden);
      }
    }
  }
};

} // namespace
