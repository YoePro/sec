// P19 sections 59,104,160; P18 sections 30-37,54: owning arrays retain the
// selected Arena backing dependency until their element/destruction plan ends.
// Arena v19 sections 11-18: explicit contexts cannot outlive terminal authority;
// Reset preserves authority. This is logical verification, not physical allocation or a destructor registry.
#ifndef SEC_ANALYSIS_ARRAY_ARENA_DEPENDENCIES_H
#define SEC_ANALYSIS_ARRAY_ARENA_DEPENDENCIES_H
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/DenseSet.h"

namespace sec {
// Equivalent owner Places use the canonical storage/value, not the projection's
// SSA identity. Other projections retain distinct identities conservatively.
inline mlir::Value arrayOwnerKey(mlir::Value value) {
  if (auto storage = value.getDefiningOp<PlaceStorageOp>()) return storage.getStorage();
  if (auto root = value.getDefiningOp<PlaceValueOp>()) return root.getValue();
  return value;
}

inline mlir::LogicalResult verifyArrayArenaDependencies(mlir::func::FuncOp function) {
  using namespace mlir;
  llvm::DenseMap<uint32_t, uint32_t> parents;
 llvm::DenseSet<uint32_t> arenaDomains;
  bool invalid = false;
  function.walk([&](Operation *op) {
    if (auto selected = dyn_cast<AllocContextFromArenaOp>(op)) arenaDomains.insert(selected.getArenaDomain());
 Value context;
    if (auto allocate = dyn_cast<DynamicArrayAllocateOp>(op)) context = allocate.getContext();
    if (auto grow = dyn_cast<DynamicArrayGrowBackingOp>(op)) context = grow.getContext();
    auto selected = context ? context.getDefiningOp<AllocContextFromArenaOp>() : AllocContextFromArenaOp();
    if (!selected) return;
    auto domain = op->getAttrOfType<IntegerAttr>("domain");
    auto origin = op->getAttrOfType<StringAttr>("origin");
    auto authority = op->getAttrOfType<StringAttr>("authority");
    uint32_t parent = selected.getArenaDomain();
    if (!domain || !origin || origin.getValue() != "Arena" || !authority ||
        authority.getValue() != "Arena" || domain.getInt() == parent) {
      op->emitOpError("requires a distinct array domain backed by its selected Arena authority");
      invalid = true; return;
    }
    auto [entry, inserted] = parents.try_emplace(domain.getInt(), parent);
    if (!inserted && entry->second != parent) {
      op->emitOpError("changes its selected Arena dependency"); invalid = true;
    }
  });
  if (invalid) return failure();
  if (arenaDomains.empty() || function.isExternal()) return success();
  struct Registration { uint32_t action, scope, ordinal; Value owner; };
  SmallVector<Registration> registrations;
  function.walk([&](Operation *op) {
    if (auto track = dyn_cast<CleanupTrackOwnedOp>(op))
      registrations.push_back({track.getCleanupActionId(), track.getCleanupScopeId(), track.getCleanupRegistrationOrdinal(), arrayOwnerKey(track.getTracked())});
  });
  llvm::sort(registrations, [](const Registration &a, const Registration &b) { return a.ordinal > b.ordinal; });
  struct State { llvm::DenseMap<Value, llvm::DenseSet<uint32_t>> owners, arenas; llvm::DenseSet<uint32_t> actions, ended; };
  llvm::DenseMap<Block *, State> incoming;
  llvm::DenseSet<Block *> processed;
  SmallVector<Block *> pending{&function.front()};
  while (!pending.empty()) {
    Block *block = pending.pop_back_val();
    State live = incoming[block];
    processed.insert(block);
    auto checkInvalidation = [&](uint32_t domain, Operation *op) -> LogicalResult {
      if (domain) for (auto &owner : live.owners) for (uint32_t array : owner.second)
        if (parents.lookup(array) == domain)
          return op->emitOpError("invalidates Arena domain #") << domain
                 << " while owning array domain #" << array << " remains live; destroy the array first";
      return success();
    };
    auto checkOwnerInvalidation = [&](Value owner, Operation *op) -> LogicalResult {
      for (uint32_t domain : live.arenas.lookup(owner)) {
        if (failed(checkInvalidation(domain, op))) return failure();
 live.ended.insert(domain);
 }
      return success();
    };
    Value successOwner;
    uint32_t successDomain = 0, createdDomain = 0;
    for (Operation &step : *block) {
      Operation *op = &step;
 auto checkContext = [&](uint32_t domain) -> LogicalResult {
 if (live.ended.count(domain)) return op->emitOpError("uses an allocation context from ended Arena domain #") << domain;
 return success();
 };
 if (auto selected = dyn_cast<AllocContextFromArenaOp>(op))
 if (failed(checkContext(selected.getArenaDomain()))) return failure();
 for (Value operand : op->getOperands())
 if (auto selected = operand.getDefiningOp<AllocContextFromArenaOp>())
 if (failed(checkContext(selected.getArenaDomain()))) return failure();
      if (isa<ArenaResetOp, ArenaReleaseOp, ArenaDestroyOp,
              StorageEndDomainOp, StorageAdvanceEpochOp, StorageReclaimOp>(op)) {
        auto domain = op->getAttrOfType<IntegerAttr>("domain");
        if (domain && failed(checkInvalidation(domain.getInt(), op))) return failure();
 if (domain && arenaDomains.count(domain.getInt()) && isa<ArenaReleaseOp, ArenaDestroyOp, StorageEndDomainOp, StorageReclaimOp>(op)) live.ended.insert(domain.getInt());
      }
      auto move = [&](Value destination, Value source) {
        live.owners[destination] = live.owners.lookup(source); live.owners.erase(source);
        live.arenas[destination] = live.arenas.lookup(source); live.arenas.erase(source);
      };
      if (isa<ArenaCreateBorrowedOp, ArenaCreateDefaultOp, ArenaCreateOwnedFixedOp, ArenaCreateGrowableOp>(op)) {
 auto domain = op->getAttrOfType<IntegerAttr>("domain");
 if (domain && arenaDomains.count(domain.getInt())) {
 live.arenas[op->getResult(0)] = {uint32_t(domain.getInt())};
 if (isa<ArenaCreateOwnedFixedOp,ArenaCreateGrowableOp>(op)) createdDomain=domain.getInt();
 else live.ended.erase(domain.getInt());
 }
 } else if (auto selected = dyn_cast<AllocContextFromArenaOp>(op)) {
        live.arenas[arrayOwnerKey(selected.getArena())] = {selected.getArenaDomain()};
      } else if (isa<DynamicArrayAllocateOp, DynamicArrayGrowBackingOp>(op)) {
        auto domain = op->getAttrOfType<IntegerAttr>("domain");
        if (domain && parents.count(domain.getInt())) {
          successDomain = domain.getInt();
          successOwner = isa<DynamicArrayAllocateOp>(op) ? op->getResult(0) : arrayOwnerKey(op->getOperand(0));
        }
      } else if (isa<OwnMoveOp>(op)) move(op->getResult(0), op->getOperand(0));
      else if (isa<OwnMoveFromPlaceOp>(op)) move(op->getResult(0), arrayOwnerKey(op->getOperand(0)));
      else if (isa<OwnInitializePlaceOp, OwnReplacePlaceOp>(op)) {
        Value key = arrayOwnerKey(op->getOperand(0));
        if (isa<OwnReplacePlaceOp>(op) && failed(checkOwnerInvalidation(key, op))) return failure();
        move(key, op->getOperand(1));
      }
      else if (isa<OwnDestroyPlaceOp>(op)) {
        Value key = arrayOwnerKey(op->getOperand(0));
        if (failed(checkOwnerInvalidation(key, op))) return failure();
        live.owners.erase(key); live.arenas.erase(key);
      }
      else if (isa<OwnDestroyValueOp, OwnDiscardOp>(op)) {
        Value key = op->getOperand(0);
        if (failed(checkOwnerInvalidation(key, op))) return failure();
        live.owners.erase(key); live.arenas.erase(key);
      }
      else if (auto track = dyn_cast<CleanupTrackOwnedOp>(op)) live.actions.insert(track.getCleanupActionId());
      else if (auto cancel = dyn_cast<CleanupCancelOp>(op)) live.actions.erase(cancel.getCleanupActionId());
      else if (isa<CleanupRunScopeOp, CleanupRunFunctionOp>(op)) {
        for (const Registration &registration : registrations) {
          bool eligible = isa<CleanupRunFunctionOp>(op);
          if (auto run = dyn_cast<CleanupRunScopeOp>(op))
            eligible |= llvm::is_contained(run.getScopeIds(), int32_t(registration.scope));
          if (!eligible || !live.actions.count(registration.action)) continue;
          if (failed(checkOwnerInvalidation(registration.owner, op))) return failure();
          live.owners.erase(registration.owner); live.arenas.erase(registration.owner);
          live.actions.erase(registration.action);
        }
      }
      for (unsigned edge = 0; edge < op->getNumSuccessors(); ++edge) {
        Block *target = op->getSuccessor(edge);
        State out = live;
 if (createdDomain && isa<cf::CondBranchOp>(op) && edge == 1) out.ended.erase(createdDomain);
        if (successDomain && isa<cf::CondBranchOp>(op) && edge == 1)
          out.owners[successOwner].insert(successDomain);
        // Branch arguments transfer ownership simultaneously, including swaps.
        ValueRange arguments;
        if (auto branch = dyn_cast<cf::BranchOp>(op)) arguments = branch.getDestOperands();
        if (auto branch = dyn_cast<cf::CondBranchOp>(op))
          arguments = edge == 0 ? branch.getTrueDestOperands() : branch.getFalseDestOperands();
        State beforeArguments = out;
        for (Value argument : arguments) { out.owners.erase(argument); out.arenas.erase(argument); }
        for (auto [argument, parameter] : llvm::zip(arguments, target->getArguments()))
        {
          if (beforeArguments.owners.count(argument)) out.owners[parameter] = beforeArguments.owners.lookup(argument);
          if (beforeArguments.arenas.count(argument)) out.arenas[parameter] = beforeArguments.arenas.lookup(argument);
        }
        bool changed = false;
        State &next = incoming[target];
        for (auto &owner : out.owners) for (uint32_t domain : owner.second)
          changed |= next.owners[owner.first].insert(domain).second;
        for (auto &owner : out.arenas) for (uint32_t domain : owner.second)
          changed |= next.arenas[owner.first].insert(domain).second;
        for (uint32_t domain : out.ended) changed |= next.ended.insert(domain).second;
 for (uint32_t action : out.actions) changed |= next.actions.insert(action).second;
        if (changed || !processed.count(target)) pending.push_back(target);
      }
    }
  }
  return success();
}
} // namespace sec
#endif
