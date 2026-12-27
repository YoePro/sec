// Path-sensitive cleanup verification (dialect v13 sections 15-22, 32, 35).
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md — sections 38-47, 82, 115, 131.
#include "AvailabilityTest.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/Dominance.h"
#include "mlir/Pass/Pass.h"
#include "sec/Analysis/Passes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseMap.h"
#include <map>

namespace sec {
#define GEN_PASS_DEF_SECVERIFYCLEANUPS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
// One registration's state on a path. A join keeps every state some path reaches,
// so a transfer on one branch and live cleanup on another stay distinct facts
// rather than one approximate flag.
enum : uint8_t {
  Unregistered = 1 << 0, // No active responsibility: never registered, ended or scope-exited.
  Live = 1 << 1,         // Cleanup will destroy the tracked value, or run the defer.
  Consumed = 1 << 2,     // The value was moved or destroyed; cancel has not run yet.
};

struct Registration {
  Value root;
  bool isDefer = false;
  int32_t scope = 0;
  Operation *site = nullptr;
  SmallVector<Value> captures; // The roots an active defer still reads (section 113).
  // perExecution registrations add an instance per execution (P17-41).
  bool perExecution = false;
};

using State = std::map<int32_t, uint8_t>;

uint8_t stateOf(const State &state, int32_t action) {
  auto found = state.find(action);
  return found == state.end() ? uint8_t(Unregistered) : found->second;
}

// rootOf identifies an owner across the fresh Place root each use builds; a
// subobject counts as its whole owner.
Value rootOf(Value value) {
  while (true) {
    if (auto place = value.getDefiningOp<sec::PlaceStorageOp>())
      return place.getStorage();
    if (auto field = value.getDefiningOp<sec::PlaceFieldOp>())
      value = field.getBase();
    else if (auto payload = value.getDefiningOp<sec::PlaceUnionPayloadOp>())
      value = payload.getBase();
    else
      return value;
  }
}

// endsWhole reports a Place that is its whole owner or an active payload, which is
// all a union holds. A moved or destroyed stored field leaves the owner
// registered, and its cleanup destroys only the remaining fields (package17
// sections 12, 58-59).
bool endsWhole(Value place) {
  while (true) {
    if (place.getDefiningOp<sec::PlaceFieldOp>())
      return false;
    if (auto payload = place.getDefiningOp<sec::PlaceUnionPayloadOp>())
      place = payload.getBase();
    else
      return true;
  }
}

// consumedValue is the owner an ownership operation ends, if any.
Value consumedValue(Operation *op) {
  if (auto move = dyn_cast<sec::OwnMoveOp>(op))
    return rootOf(move.getSource());
  if (auto discard = dyn_cast<sec::OwnDiscardOp>(op))
    return rootOf(discard.getValue());
  if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
    return rootOf(destroy.getValue());
  if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op))
    return endsWhole(move.getPlace()) ? rootOf(move.getPlace()) : Value();
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
    return destroy.getSkipped() || !endsWhole(destroy.getPlace()) ? Value() : rootOf(destroy.getPlace());
  return Value();
}

// Verifier checks one invocation: a function body, or a defer body, which is
// its own invocation (defer.md section 10). A defer body may register and
// clean owned locals of its own scopes; it holds no nested defer (defer.md
// section 18) and no function exit, and nothing it registered is still
// active when it yields (P17-41). A defer body that consumes a captured
// owner cancels that owner's outer registration, whose cleanup runs after
// the defer (defer.md section 25): the cancel names an outer owned action
// and a whole consume of the matching capture dominates it.
class Verifier {
public:
  explicit Verifier(Region &body, bool deferBody = false) : body(body), deferBody(deferBody) {}
  Verifier(Region &body, sec::CleanupDeferRegisterOp defer, llvm::DenseMap<int32_t, Value> outer)
      : body(body), deferBody(true), deferOp(defer), outerOwned(std::move(outer)) {}

  LogicalResult run() {
    if (failed(collect()))
      return failure();
    if (registrations.empty() && !hasExitOps)
      return success();
    solve();
    return check();
  }

private:
  LogicalResult collect() {
    llvm::DenseSet<int32_t> ordinals;
    for (Block &block : body) {
      for (Operation &op : block) {
        if (deferBody && isa<sec::CleanupDeferRegisterOp, sec::CleanupRunFunctionOp>(op))
          return op.emitOpError("is not valid inside a defer body");
        if (isa<sec::CleanupRunFunctionOp, sec::CleanupRunScopeOp, sec::CleanupCancelOp, sec::CleanupRestoreOp>(op))
          hasExitOps = true;
        if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
          if (failed(add(&op, track.getCleanupActionId(), rootOf(track.getTracked()),
                         false, track.getCleanupScopeId(), track.getCleanupRegistrationOrdinal(), ordinals)))
            return failure();
          registrations[track.getCleanupActionId()].perExecution = track.getPerExecution();
        } else if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op)) {
          if (failed(add(&op, defer.getCleanupActionId(), Value(), true,
                         defer.getCleanupScopeId(), defer.getCleanupRegistrationOrdinal(), ordinals)))
            return failure();
          for (Value capture : defer.getCaptures())
            registrations[defer.getCleanupActionId()].captures.push_back(rootOf(capture));
          // The body is verified as its own invocation (section 45); it may
          // cancel the outer owned registrations made before it.
          llvm::DenseMap<int32_t, Value> outer;
          for (auto &[action, registration] : registrations)
            if (!registration.isDefer)
              outer[action] = registration.root;
          if (failed(Verifier(defer.getBody(), defer, std::move(outer)).run()))
            return failure();
        }
      }
    }
    return success();
  }

  LogicalResult add(Operation *op, int32_t action, Value root, bool isDefer, int32_t scope,
                    int32_t ordinal, llvm::DenseSet<int32_t> &ordinals) {
    if (!registrations.try_emplace(action, Registration{root, isDefer, scope, op}).second)
      return op->emitOpError("reuses a cleanup action identity");
    if (!ordinals.insert(ordinal).second)
      return op->emitOpError("reuses a registration ordinal");
    return success();
  }

  // apply is the transfer of one operation; reporting happens only in check, once
  // the fixed point holds, so a loop's first pass never reports a false state.
  void apply(Operation &op, State &state) {
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      // MD-125: a conditional registration is live only on paths where none
      // of the inherited registrations is.
      if (auto unless = track.getUnlessActive()) {
        int32_t self = track.getCleanupActionId();
        bool otherLive = false, someNot = false, selfLive = false;
        for (int32_t inherited : *unless) {
          uint8_t s = stateOf(state, inherited);
          if (inherited == self)
            selfLive = s & Live;
          else
            otherLive |= bool(s & Live);
          someNot |= bool(s & ~uint8_t(Live));
        }
        uint8_t next = 0;
        if (selfLive)
          next |= Live; // an earlier iteration's instance keeps its position
        if (otherLive)
          next |= Unregistered; // the inherited registration stays responsible
        if (someNot || (!selfLive && !otherLive))
          next |= Live;
        state[self] = next;
        return;
      }
      state[track.getCleanupActionId()] = Live;
      return;
    }
    if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op)) {
      state[defer.getCleanupActionId()] = Live;
      return;
    }
    if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      state[cancel.getCleanupActionId()] = Unregistered;
      return;
    }
    if (auto scope = dyn_cast<sec::CleanupRunScopeOp>(op)) {
      for (auto &[action, registration] : registrations)
        if (!registration.isDefer && llvm::is_contained(scope.getScopeIds(), registration.scope))
          state[action] = Unregistered;
      return;
    }
    if (isa<sec::CleanupRunFunctionOp>(op)) {
      for (auto &entry : state)
        entry.second = Unregistered;
      return;
    }
    // MD-125: reinitializing a whole owner whose registration was kept (a
    // replacement after its remaining fields were destroyed) makes that same
    // registration responsible for the new value again.
    if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op)) {
      if (endsWhole(initialize.getPlace())) {
        Value owner = rootOf(initialize.getPlace());
        for (auto &[action, registration] : registrations)
          if (!registration.isDefer && registration.root == owner) {
            uint8_t current = stateOf(state, action);
            if (current & Consumed)
              state[action] = (current & ~uint8_t(Consumed)) | Live;
          }
      }
      return;
    }
    if (Value owner = consumedValue(&op)) {
      for (auto &[action, registration] : registrations)
        if (registration.root == owner) {
          uint8_t current = stateOf(state, action);
          if (current & Live)
            state[action] = (current & ~uint8_t(Live)) | Consumed;
        }
    }
  }

  void solve() {
    entry[&body.front()] = State{};
    bool changed = true;
    while (changed) {
      changed = false;
      for (Block &block : body) {
        auto found = entry.find(&block);
        if (found == entry.end())
          continue;
        State state = found->second;
        for (Operation &op : block)
          apply(op, state);
        for (unsigned index = 0; index < block.getNumSuccessors(); ++index) {
          State edge = state;
          if (auto refined = booleanTestEdge(block, index))
            edge = *refined;
          refineAvailability(sec::detail::availabilityEdge(block, index), edge);
          edges[{&block, index}] = edge;
          changed |= merge(block.getSuccessor(index), edge);
        }
      }
    }
  }

  // booleanTestEdge joins the states of the predecessors that can forward this
  // successor's truth value into a tested bool block argument, so `a && b`
  // and `!a` keep what their operands proved.
  // Rules: rules/memory/ownership.md sections 21.1, 21.3; semantic_ir.md section 23.
  std::optional<State> booleanTestEdge(Block &block, unsigned successor) {
    auto branch = dyn_cast<cf::CondBranchOp>(block.getTerminator());
    auto argument = branch ? dyn_cast<BlockArgument>(branch.getCondition()) : BlockArgument();
    if (!argument || argument.getOwner() != &block)
      return std::nullopt;
    llvm::SmallPtrSet<Block *, 4> visited;
    return stateWhere(block, argument, successor == 0, visited);
  }

  // stateWhere is the state at the end of block on the paths where its bool
  // argument has the wanted value.
  std::optional<State> stateWhere(Block &block, BlockArgument argument, bool wanted, llvm::SmallPtrSet<Block *, 4> &visited) {
    std::optional<State> joined;
    visited.insert(&block);
    for (Block *predecessor : block.getPredecessors()) {
      Operation *terminator = predecessor->getTerminator();
      auto incoming = dyn_cast<BranchOpInterface>(terminator);
      for (unsigned index = 0; incoming && index != terminator->getNumSuccessors(); ++index) {
        auto found = edges.find({predecessor, index});
        auto forwarded = incoming.getSuccessorOperands(index).getForwardedOperands();
        if (terminator->getSuccessor(index) != &block || found == edges.end() || argument.getArgNumber() >= forwarded.size())
          continue;
        Value value = forwarded[argument.getArgNumber()];
        if (std::optional<bool> known = sec::detail::forwardedTruth(terminator, index, value); known && *known != wanted)
          continue;
        State arriving = found->second;
        if (auto inner = dyn_cast<BlockArgument>(value); inner && inner.getOwner() == predecessor && isa<cf::BranchOp>(terminator) && !visited.contains(predecessor)) {
          if (std::optional<State> nested = stateWhere(*predecessor, inner, wanted, visited))
            arriving = *nested;
        } else {
          refineAvailability(sec::detail::availabilityWhen(*predecessor, value, wanted), arriving);
        }
        if (!joined) {
          joined = std::move(arriving);
          continue;
        }
        for (auto &[action, unused] : registrations)
          (*joined)[action] = stateOf(*joined, action) | stateOf(arriving, action);
      }
    }
    visited.erase(&block);
    if (joined)
      for (Operation &op : block)
        apply(op, *joined);
    return joined;
  }

  // refineAvailability narrows an owner's registration to what a run-time
  // availability test proved: a present value or part keeps its owner's only
  // registration live, and an absent whole owner has none.
  // Rules: rules/memory/ownership.md sections 21.1, 21.3.
  void refineAvailability(const sec::detail::AvailabilityEdge &proof, State &state) const {
    if (!proof.place)
      return;
    Value owner = rootOf(proof.place);
    SmallVector<int32_t> actions;
    for (auto &[action, registration] : registrations)
      if (!registration.isDefer && registration.root == owner && (stateOf(state, action) & Live))
        actions.push_back(action);
    for (int32_t action : actions) {
      uint8_t current = stateOf(state, action);
      if (proof.available ? actions.size() == 1 && (current & Live) : endsWhole(proof.place) && (current & ~uint8_t(Live)))
        state[action] = proof.available ? uint8_t(Live) : uint8_t(current & ~uint8_t(Live));
    }
  }

  // merge unions states; an action missing on one side is Unregistered there.
  bool merge(Block *block, const State &incoming) {
    auto [slot, inserted] = entry.try_emplace(block, incoming);
    if (inserted)
      return true;
    bool changed = false;
    State &target = slot->second;
    for (auto &[action, unused] : registrations) {
      uint8_t joined = stateOf(target, action) | stateOf(incoming, action);
      if (joined != stateOf(target, action)) {
        target[action] = joined;
        changed = true;
      }
    }
    return changed;
  }

  LogicalResult check() {
    for (Block &block : body) {
      auto found = entry.find(&block);
      if (found == entry.end())
        continue;
      State state = found->second;
      int32_t lastOrdinal = 0;
      for (Operation &op : block) {
        if (failed(checkOperation(op, state, lastOrdinal)))
          return failure();
        apply(op, state);
      }
    }
    return success();
  }

  LogicalResult checkOperation(Operation &op, const State &state, int32_t &lastOrdinal) {
    int32_t ordinal = 0;
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op))
      ordinal = track.getCleanupRegistrationOrdinal();
    else if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op))
      ordinal = defer.getCleanupRegistrationOrdinal();
    if (ordinal != 0) {
      if (ordinal <= lastOrdinal)
        return op.emitOpError("registers out of source registration order");
      lastOrdinal = ordinal;
    }
    // An active defer still reads what it captured (section 113).
    if (Value owner = consumedValue(&op))
      for (auto &[action, registration] : registrations)
        if (registration.isDefer && (stateOf(state, action) & Live) && llvm::is_contained(registration.captures, owner))
          return op.emitOpError("consumes a value an active defer captures");
    if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      auto registration = registrations.find(cancel.getCleanupActionId());
      if (registration == registrations.end() && deferBody)
        return checkOuterCancel(cancel);
      if (registration == registrations.end())
        return op.emitOpError("cancels an action that is never registered");
      if (registration->second.isDefer)
        return op.emitOpError("cancels a defer registration, which always runs");
      if (!cancel.getIfActive() && (stateOf(state, cancel.getCleanupActionId()) & Unregistered))
        return op.emitOpError("cancels an action that is not active on every path");
    }
    if (auto restore = dyn_cast<sec::CleanupRestoreOp>(op))
      if (!deferBody || !outerOwned.count(restore.getCleanupActionId()))
        return op.emitOpError("restores an action the enclosing invocation has not registered");
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      // A conditional registration that names itself keeps an earlier
      // iteration's live instance instead of registering again (MD-125).
      auto unless = track.getUnlessActive();
      bool selfInherited = unless && llvm::is_contained(*unless, track.getCleanupActionId());
      // A per-execution registration adds a new instance; earlier instances
      // stay registered in their own positions (defer.md section 13).
      if (track.getPerExecution())
        return success();
      if (!selfInherited && (stateOf(state, track.getCleanupActionId()) & (Live | Consumed)))
        return op.emitOpError("registers an action that is still active on a path");
      // Its cleanup would run before an earlier defer that reads the same owner
      // (destruction.md sections 6.3(3), 35.6(2)).
      Value owner = rootOf(track.getTracked());
      for (auto &[action, registration] : registrations)
        if (registration.isDefer && (stateOf(state, action) & Live) && llvm::is_contained(registration.captures, owner))
          return op.emitOpError("registers an owner an active defer reads, whose cleanup would run before the defer");
    }
    if (auto scope = dyn_cast<sec::CleanupRunScopeOp>(op))
      for (auto &[action, registration] : registrations) {
        if (registration.isDefer || !llvm::is_contained(scope.getScopeIds(), registration.scope))
          continue;
        if (stateOf(state, action) & Consumed)
          return op.emitOpError("would destroy a moved value");
        // A defer still pending at function exit reads this owner
        // (defer.md section 8).
        if (stateOf(state, action) & Live)
          for (auto &[deferAction, deferred] : registrations)
            if (deferred.isDefer && (stateOf(state, deferAction) & Live) &&
                llvm::is_contained(deferred.captures, registration.root))
              return op.emitOpError("would destroy an owner an active defer reads before the defer runs");
      }
    if (isa<sec::CleanupRunFunctionOp>(op)) {
      if (!isa<func::ReturnOp>(op.getNextNode()))
        return op.emitOpError("must immediately precede the function's return");
      for (auto &[action, registration] : registrations)
        if (stateOf(state, action) & Consumed)
          return op.emitOpError("would destroy a moved value");
    }
    // A defer that cancels an outer owner's cleanup when it runs needs that
    // cleanup active where it registers, or an if-active cancel.
    if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op)) {
      WalkResult walked = defer.getBody().walk([&](sec::CleanupCancelOp cancel) {
        int32_t action = cancel.getCleanupActionId();
        auto outer = registrations.find(action);
        if (outer == registrations.end() || cancel.getIfActive())
          return WalkResult::advance();
        if (stateOf(state, action) & (Unregistered | Consumed)) {
          op.emitOpError("holds a cancel of owner cleanup ") << action << " that is not active on every path where the defer registers";
          return WalkResult::interrupt();
        }
        return WalkResult::advance();
      });
      if (walked.wasInterrupted())
        return failure();
    }
    if (isa<sec::CleanupDeferYieldOp>(op))
      for (auto &[action, registration] : registrations)
        if (stateOf(state, action) & (Live | Consumed))
          return op.emitOpError("yields a defer body with a live cleanup registration of its own");
    if (auto ret = dyn_cast<func::ReturnOp>(op)) {
      Operation *previous = op.getPrevNode();
      bool ran = previous && isa<sec::CleanupRunFunctionOp>(previous);
      if (!ran)
        for (auto &[action, registration] : registrations)
          if (stateOf(state, action) & (Live | Consumed))
            return op.emitOpError("returns with a live cleanup registration and no sec.cleanup.run_function");
    }
    // The cleanup at a function exit never destroys the returned value.
    if (auto run = dyn_cast<sec::CleanupRunFunctionOp>(op))
      if (auto ret = dyn_cast<func::ReturnOp>(op.getNextNode()))
        for (Value operand : ret.getOperands())
          for (auto &[action, registration] : registrations)
            if (registration.root == rootOf(operand) && (stateOf(state, action) & Live))
              return op.emitOpError("would destroy the returned value");
    return success();
  }

  // checkOuterCancel accepts a defer body's cancel of an outer owned
  // registration only after a dominating whole consume of the capture that
  // reaches that owner.
  LogicalResult checkOuterCancel(sec::CleanupCancelOp cancel) {
    auto outer = outerOwned.find(cancel.getCleanupActionId());
    if (!deferOp || outer == outerOwned.end())
      return cancel.emitOpError("cancels an action that is never registered");
    Block &entryBlock = body.front();
    DominanceInfo dominance(deferOp);
    for (auto [index, capture] : llvm::enumerate(deferOp.getCaptures())) {
      if (rootOf(capture) != outer->second || index >= entryBlock.getNumArguments())
        continue;
      Value argument = entryBlock.getArgument(index);
      bool consumed = false;
      body.walk([&](Operation *candidate) {
        if (consumedValue(candidate) == argument && dominance.dominates(candidate, cancel.getOperation()))
          consumed = true;
      });
      if (consumed)
        return success();
    }
    return cancel.emitOpError("cancels an outer owner's cleanup without a dominating consume of its capture");
  }

  Region &body;
  bool deferBody = false;
  sec::CleanupDeferRegisterOp deferOp;
  llvm::DenseMap<int32_t, Value> outerOwned;
  bool hasExitOps = false;
  llvm::DenseMap<int32_t, Registration> registrations;
  llvm::DenseMap<Block *, State> entry;
  std::map<std::pair<Block *, unsigned>, State> edges;
};

class VerifyCleanupsPass final : public sec::impl::SecVerifyCleanupsBase<VerifyCleanupsPass> {
public:
  void runOnOperation() override {
    if (failed(Verifier(getOperation().getBody()).run()))
      signalPassFailure();
  }
};
} // namespace

std::unique_ptr<mlir::Pass> sec::createSecVerifyCleanupsPass() {
  return std::make_unique<VerifyCleanupsPass>();
}
