// Calls that find their target in a value: through a borrowed interface view
// (SEC-MLIR-P29) and through a function value (dialect v25).
//
// A view is {object address, table address} once sec-lower-references has
// run. A table is one private constant array of addresses: the implementing
// function of every slot, then the table of every direct parent. A function
// value is {code address, environment address}.
//
//   sec-lower-interface-dispatch   calls of slot declarations read the code
//                                  address from the table and pass the object;
//                                  calls of a callable type's declaration
//                                  read both from the value
//   sec-lower-interface-tables     the tables and code addresses as LLVM constants
//
// The declaration of a slot stays the callee until its call ABI plan has been
// applied; sec-bind-foreign-symbols then turns it into an indirect call, as
// for a C function pointer. Nothing is allocated or registered at run time.
//
// Rules:
//   - rules/declarations/interfaces.md — § 7.2
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v25.md — §§ 2-6
//   - rules/declarations/lambda-functions.md — § 38
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v26.md — §§ 2-5
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/InterfaceTables.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/SymbolTable.h"
#include "llvm/ADT/DenseMap.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERINTERFACEDISPATCH
#define GEN_PASS_DEF_SECLOWERINTERFACETABLES
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The view follows the hidden allocation context, if there is one.
unsigned receiverIndex(func::FuncOp function) {
  return function.getNumArguments() != 0 && isa<sec::AllocContextType>(function.getArgumentTypes()[0]) ? 1 : 0;
}

// A function value names its code itself; a view names a slot of its table.
constexpr int64_t ownCode = -1;

struct LowerInterfaceDispatchPass final : sec::impl::SecLowerInterfaceDispatchBase<LowerInterfaceDispatchPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    SymbolTable symbols(module);
    bool failed = false;
    llvm::DenseMap<Operation *, int64_t> slots;
    for (func::FuncOp function : module.getOps<func::FuncOp>()) {
      auto facts = function->getAttrOfType<DictionaryAttr>("sec.interface_slot");
      if (!facts && !function->hasAttr("sec.callable_slot"))
        continue;
      FunctionType type = function.getFunctionType();
      unsigned position = receiverIndex(function);
      auto view = type.getNumInputs() > position ? dyn_cast<LLVM::LLVMStructType>(type.getInput(position)) : LLVM::LLVMStructType();
      if (!view || view.getBody().size() != 2) {
        function.emitError("the first operand of a dispatched call has no physical {address, address} form");
        failed = true;
        continue;
      }
      slots[function] = facts ? facts.getAs<IntegerAttr>("slot").getInt() : ownCode;
    }
    if (failed)
      return signalPassFailure();
    SmallVector<sec::CallDirectOp> calls;
    module.walk([&](sec::CallDirectOp call) {
      if (slots.contains(symbols.lookup(call.getCallee())))
        calls.push_back(call);
    });
    // The definitions check the declarations against the interface types, so
    // they end before the declarations take their physical receiver.
    for (auto definition : llvm::make_early_inc_range(module.getOps<sec::InterfaceDefinitionOp>()))
      definition.erase();
    for (auto &[operation, slot] : slots) {
      auto function = cast<func::FuncOp>(operation);
      // The code address comes first and is no argument of the requirement.
      SmallVector<Type> inputs{pointer};
      llvm::append_range(inputs, function.getArgumentTypes());
      inputs[1 + receiverIndex(function)] = pointer;
      SmallVector<DictionaryAttr> attributes{DictionaryAttr::get(context)};
      function.getAllArgAttrs(attributes);
      if (attributes.size() == 1)
        attributes.resize(inputs.size(), DictionaryAttr::get(context));
      function.setFunctionType(FunctionType::get(context, inputs, function.getResultTypes()));
      function.setAllArgAttrs(attributes);
      function->removeAttr("sec.interface_slot");
      function->removeAttr("sec.callable_slot");
      function->removeAttr("sec.parameter_names");
      function->setAttr("sec.dispatched_callee", BoolAttr::get(context, true));
    }
    for (sec::CallDirectOp call : calls) {
      OpBuilder builder(call);
      Location loc = call.getLoc();
      int64_t slot = slots.lookup(symbols.lookup(call.getCallee()));
      unsigned position = isa<sec::AllocContextType>(call->getOperand(0).getType()) ? 1 : 0;
      Value view = call->getOperand(position);
      auto word = [&](int64_t index) -> Value {
        return LLVM::ExtractValueOp::create(builder, loc, pointer, view, builder.getDenseI64ArrayAttr(index));
      };
      Value object, code;
      if (slot == ownCode) {
        code = word(0);
        object = word(1);
      } else {
        object = word(0);
        Value table = word(1);
        Value entry = LLVM::GEPOp::create(builder, loc, pointer, pointer, table, ArrayRef<LLVM::GEPArg>{int32_t(slot)});
        auto load = LLVM::LoadOp::create(builder, loc, pointer, entry);
        load.setInvariant(true);
        code = load;
      }
      SmallVector<Value> operands{code};
      llvm::append_range(operands, call->getOperands());
      operands[1 + position] = object;
      if (auto actions = call->getAttrOfType<ArrayAttr>("sec.argument_actions")) {
        SmallVector<Attribute> shifted{builder.getStringAttr("copy-trivial")};
        llvm::append_range(shifted, actions.getValue());
        shifted[1 + position] = shifted.front();
        call->setAttr("sec.argument_actions", builder.getArrayAttr(shifted));
      }
      call->setOperands(operands);
    }
    for (auto table : llvm::make_early_inc_range(module.getOps<sec::InterfaceTableOp>())) {
      OpBuilder builder(table);
      SmallVector<Attribute> entries(table.getSlots().begin(), table.getSlots().end());
      llvm::append_range(entries, table.getParents());
      auto lowered = sec::LoweredInterfaceTableOp::create(builder, table.getLoc(), table.getSymNameAttr(), builder.getArrayAttr(entries));
      SymbolTable::setSymbolVisibility(lowered, SymbolTable::Visibility::Private);
      table.erase();
    }
  }
};

struct LowerInterfaceTablesPass final : sec::impl::SecLowerInterfaceTablesBase<LowerInterfaceTablesPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    bool failed = false;
    SymbolTable symbols(module);
    // Every function has its physical signature now.
    module.walk([&](sec::LoweredCodeAddressOp address) {
      OpBuilder builder(address);
      auto function = symbols.lookup<func::FuncOp>(address.getTarget());
      if (!function) {
        address.emitError() << "names no function " << address.getTargetAttr();
        failed = true;
        return;
      }
      Value code = func::ConstantOp::create(builder, address.getLoc(), function.getFunctionType(), address.getTargetAttr());
      address.replaceAllUsesWith(UnrealizedConversionCastOp::create(builder, address.getLoc(), pointer, code).getResult(0));
      address.erase();
    });
    for (auto table : llvm::make_early_inc_range(module.getOps<sec::LoweredInterfaceTableOp>())) {
      OpBuilder builder(table);
      Location loc = table.getLoc();
      auto type = LLVM::LLVMArrayType::get(pointer, table.getEntries().size());
      auto global = LLVM::GlobalOp::create(builder, loc, type, /*isConstant=*/true, LLVM::Linkage::Internal, table.getSymName(), Attribute());
      // Two equal tables may share one address; nothing compares them.
      global.setUnnamedAddr(LLVM::UnnamedAddr::Global);
      builder.setInsertionPointToStart(&global.getInitializerRegion().emplaceBlock());
      Value contents = LLVM::UndefOp::create(builder, loc, type);
      for (auto [index, entry] : llvm::enumerate(table.getEntries())) {
        auto name = cast<FlatSymbolRefAttr>(entry);
        Value address;
        if (auto function = dyn_cast_or_null<func::FuncOp>(symbols.lookup(name.getValue()))) {
          Value code = func::ConstantOp::create(builder, loc, function.getFunctionType(), name);
          address = UnrealizedConversionCastOp::create(builder, loc, pointer, code).getResult(0);
        } else if (symbols.lookup(name.getValue())) {
          address = LLVM::AddressOfOp::create(builder, loc, pointer, name.getValue());
        } else {
          table.emitError() << "entry " << index << " names no function or table " << name;
          failed = true;
          break;
        }
        contents = LLVM::InsertValueOp::create(builder, loc, contents, address, ArrayRef<int64_t>{int64_t(index)});
      }
      LLVM::ReturnOp::create(builder, loc, contents);
      table.erase();
    }
    if (failed)
      signalPassFailure();
  }
};

} // namespace
