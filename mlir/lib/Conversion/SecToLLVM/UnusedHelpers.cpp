// Drop the module-private helpers no emitted code reaches.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md -- § 23;
// rules/memory/allocation.md -- §§ 22(1), 27; rules/memory/arena.md -- § 10(4).
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/SymbolTable.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/DenseSet.h"

namespace sec {
#define GEN_PASS_DEF_SECDROPUNUSEDHELPERS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
// Whether the compiler added this definition: it is private to the module and
// carries the reserved helper prefix.
bool isHelperDefinition(Operation &operation) {
  if (auto function = dyn_cast<LLVM::LLVMFuncOp>(operation))
    return !function.isExternal() && function.getLinkage() == LLVM::Linkage::Private &&
           function.getName().starts_with("__sec_");
  if (auto global = dyn_cast<LLVM::GlobalOp>(operation))
    return global.getLinkage() == LLVM::Linkage::Private && global.getSymName().starts_with("__sec_");
  return false;
}

// The helpers of one family are added together, so that a module whose code
// needs one of them would otherwise also link the C library calls of the
// others. A declaration goes with the last helper that named it; one that no
// helper named is the program's own and stays.
struct DropUnusedHelpersPass final : sec::impl::SecDropUnusedHelpersBase<DropUnusedHelpersPass> {
  void runOnOperation() override {
    llvm::DenseMap<StringAttr, Operation *> symbols;
    llvm::DenseMap<Operation *, SmallVector<StringAttr>> named;
    SmallVector<Operation *> live;
    for (Operation &operation : *getOperation().getBody()) {
      if (auto symbol = dyn_cast<SymbolOpInterface>(operation))
        symbols[symbol.getNameAttr()] = &operation;
      SmallVector<StringAttr> &names = named[&operation];
      operation.walk([&](Operation *nested) {
        nested->getAttrDictionary().walk([&](SymbolRefAttr reference) { names.push_back(reference.getRootReference()); });
      });
      if (!isHelperDefinition(operation) && !isDeclaration(operation))
        live.push_back(&operation);
    }
    llvm::DenseSet<Operation *> reached(live.begin(), live.end());
    while (!live.empty())
      for (StringAttr name : named[live.pop_back_val()])
        if (Operation *target = symbols.lookup(name); target && reached.insert(target).second)
          live.push_back(target);
    llvm::DenseSet<Operation *> unused;
    for (auto &[operation, names] : named) {
      if (reached.contains(operation) || !isHelperDefinition(*operation))
        continue;
      unused.insert(operation);
      for (StringAttr name : names)
        if (Operation *target = symbols.lookup(name); target && !reached.contains(target))
          unused.insert(target);
    }
    for (Operation &operation : llvm::make_early_inc_range(*getOperation().getBody()))
      if (unused.contains(&operation))
        operation.erase();
  }

  static bool isDeclaration(Operation &operation) {
    auto function = dyn_cast<LLVM::LLVMFuncOp>(operation);
    return function && function.isExternal();
  }
};
} // namespace
