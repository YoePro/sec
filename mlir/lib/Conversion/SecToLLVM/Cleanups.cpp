// Native lowering of the unified P17 cleanup plan (destruction.md §§ 6-13,
// 35; defer.md §§ 5-15; P17 §§ 38-44, 99-102): every automatic cleanup
// registration -- a defer (cleanup.defer_register) or an owned value or Place
// (cleanup.track_owned) -- becomes an i1 registration flag, set where the
// registration executes and cleared by cleanup.cancel. cleanup.run_scope runs
// the owned registrations of the exited scopes, cleanup.run_function every
// registration, latest first, each behind its flag and clearing it: a defer
// body is cloned there, an owned value becomes an explicit
// sec.own.destroy_value/destroy_place through its destruction plan, which the
// type passes lower. A function is left untouched for the support gate when a
// possibly live registration does not dominate a run point, a registration
// may execute again while still live (loop instances), or a form whose
// runtime state is not a single flag occurs (if_owned, unless_active,
// per_execution, replacement under another action).
// Rules: rules/memory/destruction.md -- §§ 6-13, 35;
// rules/control-flow/defer.md -- §§ 5-15, 25;
// rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 74, 77, 99-102.
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/Dominance.h"
#include "mlir/IR/IRMapping.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/BitVector.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/STLExtras.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERCLEANUPS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
// One cleanup registration: a defer body or an owned value/Place with its
// destruction plan, and the stack slot of its i1 registration flag.
struct Entry {
  Operation *op;
  sec::CleanupDeferRegisterOp defer;
  Value tracked;
  StringRef plan;
  int32_t action, scope, ordinal;
  Value flag;
};

// Store a constant i1 into a registration flag before the builder's point.
void storeFlag(OpBuilder &builder, Location loc, Value flag, bool value) {
  Value bit = builder.create<arith::ConstantIntOp>(loc, value ? 1 : 0, 1);
  builder.create<LLVM::StoreOp>(loc, bit, flag);
}

// Whether a run point executes an entry: scope cleanup runs the owned
// registrations of its exited scopes and never a function-scoped defer
// (P17 §§ 39, 101); function cleanup runs every remaining entry (§ 102).
bool runs(Operation *point, const Entry &entry) {
  if (auto scope = dyn_cast<sec::CleanupRunScopeOp>(point))
    return !entry.defer && llvm::is_contained(scope.getScopeIds(), entry.scope);
  return true;
}

// Emit one entry at the end of current, continuing in next: test the flag,
// run the defer body or destroy the owned value, clear the flag.
// Rules: rules/memory/destruction.md -- §§ 6, 9; rules/control-flow/defer.md -- §§ 6-7.
void emitEntry(OpBuilder &builder, Block *current, Block *next, Entry &entry,
               bool scopeExit, Location loc) {
  Region *region = current->getParent();
  Block *body;
  if (entry.defer) {
    Region &source = entry.defer.getBody();
    IRMapping mapping;
    Block &first = source.front();
    for (auto [argument, capture] :
         llvm::zip(first.getArguments(), entry.defer.getCaptures()))
      mapping.map(argument, capture);
    source.cloneInto(region, Region::iterator(next), mapping);
    body = mapping.lookup(&first);
    SmallVector<Operation *> yields;
    for (Block &block : source)
      if (auto yield = dyn_cast<sec::CleanupDeferYieldOp>(block.getTerminator()))
        yields.push_back(mapping.lookup(yield.getOperation()));
    for (Operation *yield : yields) {
      builder.setInsertionPoint(yield);
      storeFlag(builder, yield->getLoc(), entry.flag, false);
      builder.create<cf::BranchOp>(yield->getLoc(), next);
      yield->erase();
    }
  } else {
    body = builder.createBlock(next);
    builder.setInsertionPointToEnd(body);
    StringRef cause = scopeExit ? "scope-exit" : "function-exit";
    if (isa<sec::PlaceType>(entry.tracked.getType()))
      builder.create<sec::OwnDestroyPlaceOp>(loc, entry.tracked, entry.plan, cause,
                                             ArrayAttr(), false);
    else
      builder.create<sec::OwnDestroyValueOp>(loc, entry.tracked, entry.plan, cause);
    storeFlag(builder, loc, entry.flag, false);
    builder.create<cf::BranchOp>(loc, next);
  }
  builder.setInsertionPointToEnd(current);
  Value active = builder.create<LLVM::LoadOp>(loc, builder.getI1Type(), entry.flag);
  builder.create<cf::CondBranchOp>(loc, active, body, ValueRange{}, next, ValueRange{});
}

// Replace one run point by its selected entries, latest registration first.
void runAt(Operation *point, ArrayRef<Entry *> selected) {
  Block *current = point->getBlock();
  Block *rest = current->splitBlock(point);
  Location loc = point->getLoc();
  bool scopeExit = isa<sec::CleanupRunScopeOp>(point);
  OpBuilder builder(point->getContext());
  for (Entry *entry : selected) {
    Block *next = builder.createBlock(rest);
    emitEntry(builder, current, next, *entry, scopeExit, loc);
    current = next;
  }
  builder.setInsertionPointToEnd(current);
  builder.create<cf::BranchOp>(loc, rest);
  point->erase();
}

// The values an entry needs at a run point: the tracked value or Place, or
// the captured Places of a defer body.
SmallVector<Value> neededAt(Entry &entry) {
  if (entry.defer)
    return SmallVector<Value>(entry.defer.getCaptures().begin(), entry.defer.getCaptures().end());
  return {entry.tracked};
}

// Lower the cleanup plan of one function; false leaves it untouched.
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 99-102.
bool lowerFunction(func::FuncOp function) {
  SmallVector<Entry> entries;
  llvm::DenseMap<int32_t, unsigned> byAction;
  bool supported = true;
  function.walk([&](Operation *op) {
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      if (track.getUnlessActive() || track.getPerExecution())
        supported = false;
      entries.push_back({op, {}, track.getTracked(), track.getDestructionPlan(),
                         static_cast<int32_t>(track.getCleanupActionId()),
                         static_cast<int32_t>(track.getCleanupScopeId()),
                         static_cast<int32_t>(track.getCleanupRegistrationOrdinal()), Value()});
    } else if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op)) {
      if (defer.getBody().empty())
        supported = false;
      entries.push_back({op, defer, Value(), StringRef(),
                         static_cast<int32_t>(defer.getCleanupActionId()),
                         static_cast<int32_t>(defer.getCleanupScopeId()),
                         static_cast<int32_t>(defer.getCleanupRegistrationOrdinal()), Value()});
    } else if (auto discard = dyn_cast<sec::OwnDiscardOp>(op)) {
      if (discard.getIfOwned())
        supported = false;
    } else if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op)) {
      if (destroy.getIfOwned())
        supported = false;
    } else if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op)) {
      if (replace.getIfOwned() || replace.getOldCleanupActionId() != replace.getNewCleanupActionId())
        supported = false;
    }
  });
  if (!supported)
    return false;
  for (auto [index, entry] : llvm::enumerate(entries)) {
    if (entry.op->getParentOp() != function.getOperation() ||
        !byAction.try_emplace(entry.action, index).second)
      return false;
  }
  SmallVector<Operation *> cancels, points;
  bool foreign = false;
  function.walk([&](Operation *op) {
    if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      if (op->getParentOp() != function.getOperation() ||
          !byAction.count(static_cast<int32_t>(cancel.getCleanupActionId())))
        foreign = true;
      cancels.push_back(op);
    } else if (isa<sec::CleanupRunScopeOp, sec::CleanupRunFunctionOp>(op) &&
               op->getParentOp() == function.getOperation()) {
      points.push_back(op);
    }
  });
  if (foreign)
    return false;
  if (entries.empty()) {
    for (Operation *point : points)
      point->erase();
    return true;
  }

  // Forward may-be-live analysis of the registration flags: a registration
  // sets its entry, cancel and the run points that execute it clear it.
  unsigned count = entries.size();
  auto transfer = [&](Operation *op, llvm::BitVector &live) -> bool {
    if (auto found = llvm::find_if(entries, [&](const Entry &entry) { return entry.op == op; });
        found != entries.end()) {
      unsigned index = found - entries.begin();
      if (live.test(index))
        return false; // a second live instance (defer.md § 13)
      live.set(index);
    } else if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      live.reset(byAction.lookup(static_cast<int32_t>(cancel.getCleanupActionId())));
    } else if (isa<sec::CleanupRunScopeOp, sec::CleanupRunFunctionOp>(op)) {
      for (unsigned index = 0; index < count; ++index)
        if (runs(op, entries[index]))
          live.reset(index);
    }
    return true;
  };
  llvm::DenseMap<Block *, llvm::BitVector> in;
  SmallVector<Block *> work;
  for (Block &block : function.getBody()) {
    in[&block] = llvm::BitVector(count);
    work.push_back(&block);
  }
  while (!work.empty()) {
    Block *block = work.pop_back_val();
    llvm::BitVector live = in[block];
    for (Operation &op : *block)
      if (!transfer(&op, live))
        return false;
    for (Block *successor : block->getSuccessors()) {
      llvm::BitVector merged = in[successor];
      merged |= live;
      if (merged != in[successor]) {
        in[successor] = merged;
        work.push_back(successor);
      }
    }
  }
  DominanceInfo dominance(function);
  SmallVector<SmallVector<Entry *>> plans;
  for (Operation *point : points) {
    llvm::BitVector live = in[point->getBlock()];
    for (Operation &op : *point->getBlock()) {
      if (&op == point)
        break;
      (void)transfer(&op, live);
    }
    SmallVector<Entry *> selected;
    for (unsigned index = 0; index < count; ++index) {
      if (!live.test(index) || !runs(point, entries[index]))
        continue;
      for (Value needed : neededAt(entries[index]))
        if (!dominance.dominates(needed, point))
          return false;
      selected.push_back(&entries[index]);
    }
    llvm::sort(selected, [](Entry *left, Entry *right) { return left->ordinal > right->ordinal; });
    plans.push_back(std::move(selected));
  }

  Block &first = function.getBody().front();
  OpBuilder builder(&first, first.begin());
  Location loc = function.getLoc();
  auto pointer = LLVM::LLVMPointerType::get(function.getContext());
  Value one = builder.create<LLVM::ConstantOp>(loc, builder.getI64Type(), 1);
  for (Entry &entry : entries) {
    entry.flag = builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI1Type(), one);
    storeFlag(builder, loc, entry.flag, false);
  }
  for (auto [point, selected] : llvm::zip(points, plans)) {
    if (selected.empty())
      point->erase();
    else
      runAt(point, selected);
  }
  for (Operation *cancel : cancels) {
    OpBuilder at(cancel);
    auto op = cast<sec::CleanupCancelOp>(cancel);
    storeFlag(at, cancel->getLoc(), entries[byAction.lookup(static_cast<int32_t>(op.getCleanupActionId()))].flag, false);
    cancel->erase();
  }
  for (Entry &entry : entries) {
    OpBuilder at(entry.op);
    storeFlag(at, entry.op->getLoc(), entry.flag, true);
    entry.op->erase();
  }
  // Run points inside cloned defer bodies had nothing registered.
  SmallVector<Operation *> leftovers;
  function.walk([&](Operation *op) {
    if (isa<sec::CleanupRunScopeOp, sec::CleanupRunFunctionOp>(op))
      leftovers.push_back(op);
  });
  for (Operation *op : leftovers)
    op->erase();
  return true;
}

struct LowerCleanupsPass : sec::impl::SecLowerCleanupsBase<LowerCleanupsPass> {
  void runOnOperation() override {
    getOperation().walk([](func::FuncOp function) {
      if (!function.isExternal())
        (void)lowerFunction(function);
    });
  }
};
} // namespace
