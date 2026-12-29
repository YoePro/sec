// Hidden allocation-context arguments and their propagation (schema 15).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — sections 107-109, 125, 128.
#include "ArrayArenaDependencies.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/SymbolTable.h"
#include "mlir/IR/Dominance.h"
#include "mlir/Pass/Pass.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/ADT/StringMap.h"
#include "llvm/ADT/StringSet.h"
#include <functional>
#include "sec/Analysis/Passes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYALLOCATIONCONTEXTS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
constexpr StringLiteral kHidden = "sec.hidden_allocation_context";

bool hiddenContext(func::FuncOp function) {
  return function.getNumArguments() != 0 && isa<sec::AllocContextType>(function.getArgumentTypes()[0]);
}

bool isForeign(func::FuncOp function) {
  auto external = function->getAttrOfType<BoolAttr>("sec.extern");
  return (external && external.getValue()) || function->hasAttr("sec.abi");
}

LogicalResult verifyModule(ModuleOp module) {
  bool failed = false;
  auto fail = [&](Operation *op, const Twine &message) {
    op->emitOpError(message);
    failed = true;
  };
  SymbolTable symbols(module);
  llvm::DenseSet<Operation *> contextFunctions;
  module.walk([&](func::FuncOp function) {
    for (unsigned index = 0; index < function.getNumArguments(); ++index) {
      bool context = isa<sec::AllocContextType>(function.getArgumentTypes()[index]);
      auto marked = function.getArgAttrOfType<BoolAttr>(index, kHidden);
      if (context != (marked && marked.getValue()))
        fail(function, "marks exactly its !sec.alloc_context argument as sec.hidden_allocation_context");
      if (context && index != 0)
        fail(function, "carries its hidden allocation context as the first argument, once");
    }
    bool hasContext = hiddenContext(function);
    function.walk([&](Operation *step) {
      hasContext |= llvm::any_of(step->getResultTypes(), [](Type type) { return isa<sec::AllocContextType>(type); });
    });
    if (hasContext) contextFunctions.insert(function.getOperation());
    // Section 130: the callable summary agrees with the signature.
    auto requires = function->getAttrOfType<BoolAttr>("sec.requires_allocation_context");
    if (bool(requires && requires.getValue()) != hiddenContext(function))
      fail(function, "sec.requires_allocation_context must agree with its hidden allocation context");
    if (auto may = function->getAttrOfType<StringAttr>("sec.may_allocate")) {
      StringRef knowledge = may.getValue();
      if (knowledge != "allocation-free" && knowledge != "may-allocate" && knowledge != "unknown")
        fail(function, "sec.may_allocate must be allocation-free, may-allocate or unknown");
      else if (knowledge == "allocation-free" && hiddenContext(function))
        fail(function, "an allocation-free function cannot require an allocation context");
    }
    if (hiddenContext(function) && isForeign(function))
      fail(function, "is a foreign/extern ABI function and cannot gain a hidden allocation context");
    for (Type result : function.getFunctionType().getResults())
      if (isa<sec::AllocContextType>(result))
        fail(function, "cannot return an allocation context");
  });
  // P19 sections 51-62,130 and allocation.md sections 6,24: preserve the
  // effective guarantee and check its synchronous transitive closure. The
  // allocation summary alone does not distinguish an explicit guarantee.
  llvm::DenseSet<Operation *> checked;
  llvm::StringMap<DictionaryAttr> destruction;
  if (auto table = module->getAttrOfType<ArrayAttr>("sec.destruction_plans"))
    for (Attribute attribute : table)
      if (auto plan = dyn_cast<DictionaryAttr>(attribute))
        if (auto id = plan.getAs<StringAttr>("id"))
          destruction[id.getValue()] = plan;
  llvm::StringSet<> checkedDestruction;
  std::function<void(StringRef, Operation *)> verifyDestruction;
  std::function<void(func::FuncOp)> verifyNoAlloc = [&](func::FuncOp function) {
    if (!checked.insert(function).second)
      return;
    auto effect = function->getAttrOfType<StringAttr>("sec.may_allocate");
    if (!effect || effect.getValue() != "allocation-free" || hiddenContext(function)) {
      fail(function, "@noAlloc requires an allocation-free contract without a hidden allocation context");
      return;
    }
    DominanceInfo dominance(function);
    function.walk([&](Operation *step) {
      for (Operation *parent = step; parent && parent != function.getOperation(); parent = parent->getParentOp())
        if (!dominance.isReachableFromEntry(parent->getBlock()))
          return;
      if (auto plan = step->getAttrOfType<StringAttr>("destruction_plan"))
        verifyDestruction(plan.getValue(), step);
      if (isa<sec::ArenaNewOp, sec::ArenaAllocOp,
              sec::ArenaCreateOwnedFixedOp, sec::ArenaCreateGrowableOp,
              sec::DynamicArrayAllocateOp, sec::DynamicArrayGrowBackingOp,
              sec::StringMaterializeOp>(step))
        fail(step, "@noAlloc function contains an allocation effect");
      if (isa<sec::CallDirectOp, sec::CallForeignOp,
              sec::ArrayDefaultEachOp, func::CallOp>(step)) {
        auto name = step->getAttrOfType<FlatSymbolRefAttr>("callee");
        auto callee = name ? symbols.lookup<func::FuncOp>(name.getValue()) : nullptr;
        if (!callee)
          fail(step, "@noAlloc call has no allocation-free contract");
        else
          verifyNoAlloc(callee);
      }
    });
  };
  // attributes.md section 58 also includes implicit destruction. Follow the
  // existing closed plan graph rather than treating own/cleanup as effect-free.
  verifyDestruction = [&](StringRef id, Operation *use) {
    if (!checkedDestruction.insert(id).second)
      return;
    auto found = destruction.find(id);
    if (found == destruction.end()) {
      fail(use, "@noAlloc destruction has no represented plan");
      return;
    }
    DictionaryAttr plan = found->second;
    if (auto custom = plan.getAs<BoolAttr>("custom_free"); custom && custom.getValue()) {
      auto symbol = plan.getAs<FlatSymbolRefAttr>("free_function");
      auto callee = symbol ? symbols.lookup<func::FuncOp>(symbol.getValue()) : nullptr;
      if (!callee)
        fail(use, "@noAlloc destruction has no free contract");
      else
        verifyNoAlloc(callee);
    }
    auto count = plan.getAs<StringAttr>("element_count");
    if (!count || count.getValue() != "0")
      if (auto element = plan.getAs<StringAttr>("element"))
        verifyDestruction(element.getValue(), use);
    for (StringRef key : {"fields", "variants"})
      if (auto children = plan.getAs<ArrayAttr>(key))
        for (Attribute child : children)
          if (auto entry = dyn_cast<DictionaryAttr>(child))
            if (auto next = entry.getAs<StringAttr>("plan"))
              verifyDestruction(next.getValue(), use);
  };
  // Sections 56-58: ending a value whose free allocates is a synchronous call
  // that passes the ambient context of the function around it. A tracked owner may
  // always move away, so its registration alone needs none.
  std::function<bool(StringRef, llvm::StringSet<> &)> takesContext = [&](StringRef id, llvm::StringSet<> &visited) {
    auto found = destruction.find(id);
    if (found == destruction.end() || !visited.insert(id).second)
      return false;
    DictionaryAttr plan = found->second;
    if (auto symbol = plan.getAs<FlatSymbolRefAttr>("free_function"))
      if (auto free = symbols.lookup<func::FuncOp>(symbol.getValue()); free && hiddenContext(free))
        return true;
    if (auto element = plan.getAs<StringAttr>("element"); element && takesContext(element.getValue(), visited))
      return true;
    for (StringRef key : {"fields", "variants"})
      if (auto children = plan.getAs<ArrayAttr>(key))
        for (Attribute child : children)
          if (auto entry = dyn_cast<DictionaryAttr>(child))
            if (auto next = entry.getAs<StringAttr>("plan"); next && takesContext(next.getValue(), visited))
              return true;
    return false;
  };
  module.walk([&](Operation *op) {
    auto plan = op->getAttrOfType<StringAttr>("destruction_plan");
    auto function = op->getParentOfType<func::FuncOp>();
    llvm::StringSet<> visited;
    if (plan && function && !isa<sec::CleanupTrackOwnedOp>(op) && !contextFunctions.count(function.getOperation()) && takesContext(plan.getValue(), visited))
      fail(op, "ends a value whose free allocates, in a function without an allocation context");
  });
  module.walk([&](func::FuncOp function) {
    if (Attribute attribute = function->getAttr("sec.no_alloc")) {
      auto guarantee = dyn_cast<BoolAttr>(attribute);
      if (!guarantee)
        fail(function, "sec.no_alloc must be a boolean effective guarantee");
      else if (guarantee.getValue())
        verifyNoAlloc(function);
    }
  });
  module.walk([&](Operation *op) {
    for (Region &region : op->getRegions())
      for (Block &block : region)
        if (!block.isEntryBlock())
          for (BlockArgument argument : block.getArguments())
            if (isa<sec::AllocContextType>(argument.getType()))
              fail(op, "passes an allocation context through a block argument");
    if (auto call = dyn_cast<sec::CallDirectOp>(op)) {
      auto callee = symbols.lookup<func::FuncOp>(call.getCallee());
      bool required = callee && hiddenContext(callee);
      bool forwarded = !call.getArguments().empty() && isa<sec::AllocContextType>(call.getArguments().front().getType());
      if (required != forwarded)
        fail(op, required ? "must forward the callee's hidden allocation context as its first operand"
                          : "forwards an allocation context the callee does not require");
    }
    if (isa<sec::DynamicArrayAllocateOp, sec::DynamicArrayGrowBackingOp>(op)) {
      auto function = op->getParentOfType<func::FuncOp>();
      bool requiresContext = function && contextFunctions.count(function.getOperation());
      bool selected = llvm::any_of(op->getOperandTypes(), [](Type type) { return isa<sec::AllocContextType>(type); });
      if (requiresContext && !selected) fail(op, "requires a selected allocation context");
    }
    for (OpOperand &use : op->getOpOperands()) {
      if (!isa<sec::AllocContextType>(use.get().getType()))
        continue;
      bool allowed = (isa<sec::CallDirectOp>(op) && use.getOperandNumber() == 0) ||
                     (isa<sec::StringMaterializeOp, sec::DynamicArrayAllocateOp>(op) && use.getOperandNumber() == 0) ||
                     (isa<sec::DynamicArrayGrowBackingOp>(op) && use.getOperandNumber() == 1) ||
                     (isa<sec::ArenaCreateOwnedFixedOp, sec::ArenaCreateGrowableOp>(op) && use.getOperandNumber() == 1);
      if (!allowed)
        fail(op, "uses an allocation context outside allocation or hidden-context forwarding");
    }
  });
  module.walk([&](func::FuncOp function) {
    if (mlir::failed(sec::verifyArrayArenaDependencies(function))) failed = true;
  });
  return failure(failed);
}

class VerifyAllocationContextsPass final
    : public sec::impl::SecVerifyAllocationContextsBase<VerifyAllocationContextsPass> {
public:
  void runOnOperation() override {
    if (failed(verifyModule(getOperation())))
      signalPassFailure();
  }
};
} // namespace

std::unique_ptr<mlir::Pass> sec::createSecVerifyAllocationContextsPass() {
  return std::make_unique<VerifyAllocationContextsPass>();
}
