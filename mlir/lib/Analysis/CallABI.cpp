// Call ABI analyses of a schema-21 module (SEC-MLIR-P25): attaching the one
// contract of each callee to its calls and the three verifiers that need whole
// modules. --sec-verify-abi-lowering, which checks the lowered form, lives
// with that lowering.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 43, 45-47
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 2, 15
//   - rules/platform/abi.md — §§ 4, 12, 16-18, 21, 30-37
#include "sec/Analysis/Passes.h"
#include "sec/Dialect/Sec/CallABI.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/IR/SymbolTable.h"
#include "llvm/ADT/StringMap.h"

namespace sec {
#define GEN_PASS_DEF_SECRESOLVECALLABI
#define GEN_PASS_DEF_SECVERIFYCALLABIPLANS
#define GEN_PASS_DEF_SECVERIFYFFIBOUNDARIES
#define GEN_PASS_DEF_SECVERIFYABICOMPATIBILITY
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

constexpr StringLiteral referenceName = "sec.abi.call_plan";
// The one ABI schema and compiler generation this build understands; they are
// internal/abi's ABISchema and NativeCompilerABIVersion.
constexpr StringLiteral knownSchema = "sec-abi-1", knownCompiler = "1";

FlatSymbolRefAttr calleeOf(Operation *operation) {
  if (!isa<func::CallOp>(operation) &&
      !llvm::is_contained({"sec.call.direct", "sec.call.foreign"}, operation->getName().getStringRef()))
    return {};
  return dyn_cast_or_null<FlatSymbolRefAttr>(operation->getAttr("callee"));
}

// Whether `reference` names the contract of one kind of call to the C
// variadic `callee`: the callee's own contract with the promoted extra
// arguments of that call (package25 § 22).
bool variadicCallOf(ModuleOp module, Operation *call, func::FuncOp callee, Attribute reference) {
  auto variadic = callee->getAttrOfType<BoolAttr>("sec.c_variadic");
  auto named = dyn_cast_or_null<sec::CallPlanRefAttr>(reference);
  auto table = module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans");
  if (!variadic || !variadic.getValue() || !named || !table)
    return false;
  auto record = table.getAs<DictionaryAttr>(("A" + Twine(named.getId())).str());
  auto extras = record ? record.getAs<ArrayAttr>("varargs") : ArrayAttr();
  auto callable = record ? record.getAs<StringAttr>("callable") : StringAttr();
  return extras && callable && callable == callee->getAttr("sec.function_id") &&
         record.get("fingerprint") == named.getFingerprint() &&
         call->getNumOperands() == callee.getFunctionType().getNumInputs() + extras.size();
}

struct ResolveCallABIPass final : sec::impl::SecResolveCallABIBase<ResolveCallABIPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (!module->hasAttr("sec.abi.call_plans"))
      return;
    SymbolTable symbols(module);
    module.walk([&](Operation *operation) {
      auto callee = calleeOf(operation);
      auto function = callee ? symbols.lookup<func::FuncOp>(callee.getValue()) : func::FuncOp();
      Attribute reference = function ? function->getAttr(referenceName) : Attribute();
      if (!reference)
        return;
      Attribute present = operation->getAttr(referenceName);
      if (function.getFunctionType().getNumInputs() < operation->getNumOperands()) {
        if (!variadicCallOf(module, operation, function, present)) {
          operation->emitError() << "calls the C variadic @" << callee.getValue() << " without the call ABI plan of its arguments";
          signalPassFailure();
        }
        return;
      }
      if (present && present != reference) {
        operation->emitError() << "calls @" << callee.getValue() << " through another call ABI plan than its own";
        signalPassFailure();
        return;
      }
      operation->setAttr(referenceName, reference);
    });
  }
};

struct VerifyCallABIPlansPass final : sec::impl::SecVerifyCallABIPlansBase<VerifyCallABIPlansPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    auto table = module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans");
    if (!table)
      return;
    // Size and alignment of every type with one complete layout record.
    DenseMap<Type, SmallVector<std::pair<uint64_t, uint64_t>, 1>> layouts;
    if (auto records = module->getAttrOfType<DictionaryAttr>("sec.layouts"))
      for (NamedAttribute entry : records) {
        auto record = cast<DictionaryAttr>(entry.getValue());
        if (record.get("size"))
          layouts[record.getAs<TypeAttr>("type").getValue()].emplace_back(record.getAs<IntegerAttr>("size").getInt(),
                                                                         record.getAs<IntegerAttr>("align").getInt());
      }
    llvm::StringMap<uint32_t> callables;
    bool failed = false;
    DenseMap<uint32_t, sec::abi::CallPlan> plans;
    for (NamedAttribute entry : table) {
      uint32_t id = 0;
      (void)entry.getName().getValue().drop_front().getAsInteger(10, id);
      auto plan = sec::abi::parseCallPlan(module, id, cast<DictionaryAttr>(entry.getValue()));
      if (mlir::failed(plan) || mlir::failed(sec::abi::verifyCallPlan(module, module, *plan))) {
        failed = true;
        continue;
      }
      if (plan->varargs.empty() && !callables.try_emplace(plan->callable, id).second) {
        module.emitError() << "callable \"" << plan->callable << "\" has more than one call ABI plan";
        failed = true;
      }
      plans.try_emplace(id, *plan);
    }
    module.walk([&](func::FuncOp function) {
      auto reference = function->getAttrOfType<sec::CallPlanRefAttr>(referenceName);
      if (!reference || !plans.contains(reference.getId()))
        return;
      const sec::abi::CallPlan &plan = plans.find(reference.getId())->second;
      auto fail = [&]() {
        failed = true;
        return function.emitError() << "call ABI plan A" << plan.id << " ";
      };
      if (auto identity = function->getAttrOfType<StringAttr>("sec.function_id"); identity && identity.getValue() != plan.callable) {
        fail() << "belongs to \"" << plan.callable << "\"";
        return;
      }
      if (!plan.resolved())
        return;
      auto variadic = function->getAttrOfType<BoolAttr>("sec.c_variadic");
      if (plan.variadic != bool(variadic && variadic.getValue()) || !plan.varargs.empty()) {
        fail() << "and the declaration disagree about variadic arguments";
        return;
      }
      FunctionType type = function.getFunctionType();
      auto agrees = [&](const Twine &what, Type semantic, const sec::abi::PlannedValue &value) {
        auto found = layouts.find(semantic);
        if (found == layouts.end() || value.representation.ends_with("/foreign-address"))
          return;
        if (!llvm::is_contained(found->second, std::make_pair(value.size, value.layoutAlign)))
          fail() << "classifies " << what << " as " << value.size << " bytes aligned to " << value.layoutAlign
                 << ", which is not the layout of " << semantic;
      };
      if ((type.getNumResults() == 1) != bool(plan.result)) {
        fail() << "and the function disagree about a result";
        return;
      }
      if (plan.result)
        agrees("the result", type.getResult(0), *plan.result);
      // The function pointer of an indirect C call is an input, not an argument.
      auto pointerCallee = function->getAttrOfType<BoolAttr>("sec.c_pointer_callee");
      unsigned hidden = plan.hidden.size() - plan.hasHidden("return-storage") + (pointerCallee && pointerCallee.getValue());
      if (type.getNumInputs() != plan.parameters.size() + hidden) {
        fail() << "has " << plan.parameters.size() << " parameters and " << hidden << " compiler inputs, the function has "
               << type.getNumInputs() << " inputs";
        return;
      }
      uint64_t previous = 0;
      for (auto [index, parameter] : llvm::enumerate(plan.parameters)) {
        if (parameter.operand >= type.getNumInputs() || (index != 0 && parameter.operand <= previous)) {
          fail() << "maps parameter " << index << " to input " << parameter.operand << " out of source order";
          return;
        }
        previous = parameter.operand;
        // The receiver of an interface slot travels as the object's address,
        // a called function value as its environment's.
        if (index == 0 && (function->hasAttr("sec.interface_slot") || function->hasAttr("sec.callable_slot")))
          continue;
        agrees("parameter " + Twine(index), type.getInput(parameter.operand), parameter);
      }
    });
    if (failed)
      signalPassFailure();
  }
};

struct VerifyFFIBoundariesPass final : sec::impl::SecVerifyFFIBoundariesBase<VerifyFFIBoundariesPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    bool failed = false;
    module.walk([&](Operation *operation) {
      auto fail = [&]() {
        failed = true;
        return operation->emitError();
      };
      if (auto bridge = dyn_cast<sec::ABICallbackBridgeOp>(operation)) {
        if (SymbolTable::getSymbolVisibility(bridge) != SymbolTable::Visibility::Private)
          fail() << "a callback bridge is private and never a C export";
        return;
      }
      if (operation->getName().getStringRef() == "sec.call.foreign" || operation->getName().getStringRef() == "sec.call.direct") {
        auto callee = calleeOf(operation);
        auto function = callee ? SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(operation, callee) : func::FuncOp();
        auto external = function ? function->getAttrOfType<BoolAttr>("sec.extern") : BoolAttr();
        if (external && external.getValue() != (operation->getName().getStringRef() == "sec.call.foreign"))
          fail() << "a foreign callable is called by sec.call.foreign and a Sec callable by sec.call.direct";
        return;
      }
      auto function = dyn_cast<func::FuncOp>(operation);
      if (!function)
        return;
      auto plan = sec::abi::callPlanOf(function);
      if (mlir::failed(plan)) {
        failed = true;
        return;
      }
      auto abi = function->getAttrOfType<StringAttr>("sec.abi");
      if (*plan) {
        StringRef convention = abi ? abi.getValue() : StringRef("Sec");
        if ((*plan)->convention != convention)
          fail() << "declares convention \"" << convention << "\" but its plan has \"" << (*plan)->convention << "\"";
      }
      if (!abi || abi.getValue() == "Sec")
        return;
      if (!function->getAttrOfType<BoolAttr>("sec.unsafe"))
        fail() << "a foreign declaration keeps whether it is unsafe";
      if (auto variadic = function->getAttrOfType<BoolAttr>("sec.c_variadic"); variadic && variadic.getValue()) {
        auto unsafe = function->getAttrOfType<BoolAttr>("sec.unsafe");
        if (abi.getValue() != "C" || !unsafe || !unsafe.getValue())
          fail() << "a C variadic declaration is unsafe extern \"C\"";
      }
      if (function->hasAttr("sec.c_pointer_callee")) {
        auto inputs = function.getFunctionType().getInputs();
        auto pointer = inputs.empty() ? sec::RawPtrType() : dyn_cast<sec::RawPtrType>(inputs.front());
        if (abi.getValue() != "C" || !function.isExternal() || function->hasAttr("sec.link_name") || !pointer || !isa<sec::CSignatureType>(pointer.getElementType()))
          fail() << "the callee of a C function pointer is a C declaration without a symbol, whose first input is the pointer";
      }
      if (function->hasAttr("sec.requires_allocation_context"))
        fail() << "a foreign interface has no hidden allocation context";
      for (Type result : function.getFunctionType().getResults())
        if (isa<sec::RefType, sec::RefMutType, sec::SliceType, sec::SliceMutType>(result))
          fail() << "a foreign result is never a safe reference";
      auto native = [](Type type) {
        return isa<sec::SliceType, sec::SliceMutType, sec::DynamicArrayType, sec::StringType, sec::StringViewType, sec::ResultType,
                   sec::UnionType, sec::DecimalType, sec::ArenaType, sec::AllocContextType>(type);
      };
      for (Type type : llvm::concat<const Type>(function.getFunctionType().getInputs(), function.getFunctionType().getResults()))
        if (native(type))
          fail() << "the native type " << type << " has no foreign representation";
    });
    if (failed)
      signalPassFailure();
  }
};

struct VerifyABICompatibilityPass final : sec::impl::SecVerifyABICompatibilityBase<VerifyABICompatibilityPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    if (!module->hasAttr("sec.abi.call_plans"))
      return;
    if (auto model = module->getAttrOfType<DictionaryAttr>("sec.abi.model")) {
      auto schema = model.getAs<StringAttr>("schema"), compiler = model.getAs<StringAttr>("compiler");
      if (schema.getValue() != knownSchema || compiler.getValue() != knownCompiler) {
        module.emitError() << "the module has ABI schema \"" << schema.getValue() << "\" and compiler ABI version \""
                           << compiler.getValue() << "\"; this compiler has \"" << knownSchema << "\" and \"" << knownCompiler
                           << "\", rebuild it";
        return signalPassFailure();
      }
    }
    bool failed = false;
    llvm::StringMap<std::pair<func::FuncOp, std::string>> signatures;
    SymbolTable symbols(module);
    module.walk([&](Operation *operation) {
      if (auto function = dyn_cast<func::FuncOp>(operation)) {
        auto plan = sec::abi::callPlanOf(function);
        if (mlir::failed(plan)) {
          failed = true;
          return;
        }
        if (!*plan || !(*plan)->resolved())
          return;
        std::string signature = sec::abi::canonicalSignature(module, **plan);
        auto [entry, inserted] = signatures.try_emplace((*plan)->callable, function, signature);
        if (!inserted && entry->second.second != signature) {
          failed = true;
          auto diagnostic = function.emitError() << "\"" << (*plan)->callable << "\" has two ABI signatures";
          diagnostic.attachNote(entry->second.first.getLoc()) << "the other declaration is here";
        }
        return;
      }
      auto callee = calleeOf(operation);
      auto function = callee ? symbols.lookup<func::FuncOp>(callee.getValue()) : func::FuncOp();
      if (!function || !function->hasAttr(referenceName))
        return;
      Attribute reference = operation->getAttr(referenceName);
      if (operation->getNumOperands() > function.getNumArguments() ? !variadicCallOf(module, operation, function, reference)
                                                                   : reference != function->getAttr(referenceName)) {
        failed = true;
        operation->emitError() << "does not call @" << callee.getValue() << " through the call ABI plan of its declaration";
      }
    });
    if (failed)
      signalPassFailure();
  }
};

} // namespace

std::unique_ptr<Pass> sec::createSecResolveCallABIPass() { return std::make_unique<ResolveCallABIPass>(); }
std::unique_ptr<Pass> sec::createSecVerifyCallABIPlansPass() { return std::make_unique<VerifyCallABIPlansPass>(); }
std::unique_ptr<Pass> sec::createSecVerifyFFIBoundariesPass() { return std::make_unique<VerifyFFIBoundariesPass>(); }
std::unique_ptr<Pass> sec::createSecVerifyABICompatibilityPass() { return std::make_unique<VerifyABICompatibilityPass>(); }
