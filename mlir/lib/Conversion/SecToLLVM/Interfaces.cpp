// Dispatch through borrowed interface views (SEC-MLIR-P29).
//
// A view is {object address, table address} once sec-lower-references has
// run. A table is one private constant array of addresses: the implementing
// function of every slot, then the table of every direct parent.
//
//   sec-lower-interface-dispatch   calls of slot declarations read the code
//                                  address from the table and pass the object
//   sec-lower-interface-tables     the tables as LLVM constants
//
// The declaration of a slot stays the callee until its call ABI plan has been
// applied; sec-bind-foreign-symbols then turns it into an indirect call, as
// for a C function pointer. Nothing is allocated or registered at run time.
//
// Rules:
//   - rules/declarations/interfaces.md — § 7.2
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v25.md — §§ 2-6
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
      if (!facts)
        continue;
      FunctionType type = function.getFunctionType();
      unsigned position = receiverIndex(function);
      auto view = type.getNumInputs() > position ? dyn_cast<LLVM::LLVMStructType>(type.getInput(position)) : LLVM::LLVMStructType();
      if (!view || view.getBody().size() != 2) {
        function.emitError("the receiver of an interface slot has no physical view");
        failed = true;
        continue;
      }
      slots[function] = facts.getAs<IntegerAttr>("slot").getInt();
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
      function->removeAttr("sec.parameter_names");
      function->setAttr("sec.interface_callee", BoolAttr::get(context, true));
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
      Value object = word(0), table = word(1);
      Value entry = LLVM::GEPOp::create(builder, loc, pointer, pointer, table, ArrayRef<LLVM::GEPArg>{int32_t(slot)});
      auto code = LLVM::LoadOp::create(builder, loc, pointer, entry);
      code.setInvariant(true);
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
