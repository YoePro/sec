// Path-sensitive ownership verification (dialect v13 section 33).
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md — sections 9-18, 111-114, 117.
// Borrow validity stays with P15 (section 117); the shared ordering check
// consumes its explicit loan/end facts before destruction. This pass follows
// who owns a value, including which subobjects remain.
#include "AvailabilityTest.h"
#include "DestructionFacts.h"
#include "ReferenceFlow.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Interfaces/ControlFlowInterfaces.h"
#include "mlir/Pass/Pass.h"
#include "sec/Analysis/Passes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseSet.h"
#include <map>
#include <string>

namespace sec {
#define GEN_PASS_DEF_SECVERIFYOWNERSHIP
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {
// One subobject's state on a path. A join keeps every state some path reaches.
enum : uint8_t {
  Available = 1 << 0,
  Gone = 1 << 1,       // Moved, destroyed or not yet initialized.
  Pending = 1 << 2,    // Needs destruction and nothing is responsible for it yet.
  Registered = 1 << 3, // A cleanup registration is responsible for it.
  Empty = 1 << 4,      // Compiler-known union initialization state, never moved-from.
  Fresh = 1 << 5,      // Storage that held no value on any path here.
  Building = 1 << 6,   // An instance an `init` body fills field by field.
};

// A subobject is its root plus a path in the destruction `skipped` spelling; the
// empty path is the whole value.
using Key = std::pair<void *, std::string>;
using State = std::map<Key, uint8_t>;

struct Subobject {
  Value root;
  std::string path;
  bool borrowed = false; // Reached through a reference or a slice.
  bool element = false;  // Reached through an array element.
};

bool isWithin(const std::string &path, const std::string &ancestor) {
  return ancestor.empty() || path == ancestor ||
         (path.size() > ancestor.size() && path.compare(0, ancestor.size(), ancestor) == 0 && path[ancestor.size()] == '.');
}

std::string joinPath(const std::string &path, std::string step) {
  return path.empty() ? step : step + "." + path;
}

Subobject resolve(Value place) {
  Subobject result;
  while (true) {
    Operation *op = place.getDefiningOp();
    if (auto field = dyn_cast_or_null<sec::PlaceFieldOp>(op)) {
      result.path = joinPath(result.path, "field#" + std::to_string(field.getField()));
      place = field.getBase();
    } else if (auto payload = dyn_cast_or_null<sec::PlaceUnionPayloadOp>(op)) {
      result.path = joinPath(result.path, "payload#" + std::to_string(payload.getVariant()));
      place = payload.getBase();
    } else if (auto element = dyn_cast_or_null<sec::PlaceArrayElementOp>(op)) {
      result.element = true;
      result.path.clear();
      place = element.getBase();
    } else if (auto deref = dyn_cast_or_null<sec::PlaceDerefOp>(op)) {
      result.borrowed = true;
      place = deref.getReference();
    } else if (auto storage = dyn_cast_or_null<sec::PlaceStorageOp>(op)) {
      place = storage.getStorage();
    } else if (auto value = dyn_cast_or_null<sec::PlaceValueOp>(op)) {
      place = value.getValue();
    } else {
      result.borrowed |= isa_and_nonnull<sec::SliceElementPlaceOp>(op);
      result.root = place;
      return result;
    }
  }
}

bool isProjection(Operation &op) {
  return isa<sec::PlaceStorageOp, sec::PlaceValueOp, sec::PlaceStaticOp, sec::PlaceFieldOp,
             sec::PlaceUnionPayloadOp, sec::PlaceArrayElementOp, sec::PlaceDerefOp>(op);
}

Value ownedPlaceOperand(Operation &op) {
  if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op))
    return move.getPlace();
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
    return destroy.getPlace();
  if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op))
    return initialize.getPlace();
  if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op))
    return replace.getPlace();
  if (auto copy = dyn_cast<sec::OwnCopyFromPlaceOp>(op))
    return copy.getPlace();
  if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op))
    return isa<sec::PlaceType>(track.getTracked().getType()) ? track.getTracked() : Value();
  return Value();
}

// Tracked is the owner an automatic cleanup registration answers for.
struct Tracked {
  Value root;
  std::string path;
  uint32_t scope = 0;
};

class Verifier {
public:
  Verifier(Region &region, sec::DestructionFacts &facts) : region(region), facts(facts) {}
  // A defer body starts with what its captures hold where it registers, and
  // may cancel or restore the registrations `outer` of those captures.
  Verifier(Region &region, sec::DestructionFacts &facts, State initial, llvm::DenseMap<int32_t, Tracked> outer)
      : region(region), facts(facts), initial(std::move(initial)), registrations(std::move(outer)) {}

  LogicalResult run() {
    if (region.empty())
      return success();
    // Check every block, including unreachable malformed facts, before the
    // ownership fixed point. Source legality is not a reachability optimization.
    for (Block &block : region)
      for (Operation &op : block) {
        // MD-130 § 6(4), semantic_ir.md § 28(7): ordinary extraction and
        // discard cannot end static storage or its owned projections. Neither a
        // conditional cleanup flag nor a generic destruction cause is lifecycle
        // authority. Replacement has its own operation and remains valid.
        if (isa<sec::OwnMoveFromPlaceOp, sec::OwnDestroyPlaceOp>(op)) {
          Subobject target = resolve(ownedPlaceOperand(op));
          // The generated shutdown function is that authority (static.md § 20).
          auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op);
          bool teardown = region.getParentOp()->hasAttr("sec.static_teardown") && destroy && destroy.getCause() == "static-teardown";
          if (target.root.getDefiningOp<sec::PlaceStaticOp>() && !teardown)
            return op.emitOpError("cannot extract or discard an owned value from static storage");
        }
      }
    collect();
    entry[&region.front()] = initial;
    bool changed = true;
    while (changed) {
      changed = false;
      for (Block &block : region) {
        auto found = entry.find(&block);
        if (found == entry.end())
          continue;
        State state = found->second;
        enter(block, state);
        for (Operation &op : block)
          apply(op, state);
        changed |= flow(block, state);
      }
    }
    for (Block &block : region) {
      auto found = entry.find(&block);
      if (found == entry.end())
        continue;
      State state = found->second;
      enter(block, state);
      for (Operation &op : block) {
        if (failed(check(op, state)))
          return failure();
        apply(op, state);
      }
    }
    return nested();
  }

private:
  // A local storage starts uninitialized once ownership operations manage it; any
  // other root is available from its definition.
  void collect() {
    for (Block &block : region)
      for (Operation &op : block) {
        if (auto empty = dyn_cast<sec::StorageInitEmptyOp>(op))
          managedStorage.insert(empty.getStorage());
        if (Value place = ownedPlaceOperand(op)) {
          Subobject target = resolve(place);
          if (isa<sec::StorageType>(target.root.getType()))
            managedStorage.insert(target.root);
        }
        if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
          Subobject target = resolve(track.getTracked());
          registrations[track.getCleanupActionId()] = {target.root, target.path, track.getCleanupScopeId()};
        }
      }
  }

  // A defer body is its own isolated region: each capture enters it with the
  // state of the Place it names, so the body answers for every use itself.
  // Rules: rules/control-flow/defer.md sections 9-11, 25.
  LogicalResult nested() {
    for (Block &block : region) {
      auto found = entry.find(&block);
      if (found == entry.end())
        continue;
      State state = found->second;
      enter(block, state);
      for (Operation &op : block) {
        if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op)) {
          State start;
          llvm::DenseMap<int32_t, Tracked> outer;
          for (auto [argument, capture] : llvm::zip(defer.getBody().getArguments(), defer.getCaptures())) {
            Subobject target = resolve(capture);
            if (target.element || target.borrowed)
              continue;
            void *key = argument.getAsOpaquePointer();
            start[{key, ""}] = flagsAt(state, target.root, target.path);
            forDescendants(state, target.root, target.path, [&](const std::string &path, uint8_t flags) {
              start[{key, target.path.empty() ? path : path.substr(target.path.size() + 1)}] = flags;
            });
            for (auto &[action, tracked] : registrations)
              if (tracked.root == target.root && tracked.path == target.path)
                outer[action] = {argument, "", 0};
          }
          if (failed(Verifier(defer.getBody(), facts, std::move(start), std::move(outer)).run()))
            return failure();
        }
        apply(op, state);
      }
    }
    return success();
  }

  uint8_t defaultFlags(Value root) const { return managedStorage.contains(root) ? uint8_t(Gone | Fresh) : uint8_t(Available); }

  // flagsAt is the explicit state of the subobject or its nearest explicit ancestor.
  uint8_t flagsAt(const State &state, Value root, const std::string &path) const {
    std::string current = path;
    while (true) {
      auto found = state.find({root.getAsOpaquePointer(), current});
      if (found != state.end())
        return found->second;
      if (current.empty())
        return defaultFlags(root);
      size_t dot = current.rfind('.');
      current = dot == std::string::npos ? std::string() : current.substr(0, dot);
    }
  }

  // Descendants holds every explicit state strictly below the subobject.
  template <typename Fn>
  void forDescendants(const State &state, Value root, const std::string &path, Fn fn) const {
    void *key = root.getAsOpaquePointer();
    for (auto it = state.lower_bound({key, std::string()}); it != state.end() && it->first.first == key; ++it)
      if (it->first.second != path && isWithin(it->first.second, path))
        fn(it->first.second, it->second);
  }

  bool anyGone(const State &state, Value root, const std::string &path) const {
    bool gone = flagsAt(state, root, path) & (Gone | Empty);
    forDescendants(state, root, path, [&](const std::string &, uint8_t flags) { gone |= (flags & (Gone | Empty)) != 0; });
    return gone;
  }

  // opensInstance reports the first field stored into storage that never held a
  // value, as an `init` body builds its instance field by field.
  // Rules: rules/declarations/impl.md section 18; rules/memory/destruction.md section 14.3.
  bool opensInstance(const State &state, const Subobject &target) const {
    StringRef path = target.path;
    if (!path.starts_with("field#") || path.contains('.') || target.element || target.borrowed ||
        !(flagsAt(state, target.root, "") & Fresh))
      return false;
    return isa<sec::StructType>(sec::stripNominal(cast<sec::StorageType>(target.root.getType()).getElementType()));
  }

  // openInstance makes that storage an instance none of whose fields has a
  // value yet, so a whole use still needs every field.
  void openInstance(State &state, const Subobject &target) const {
    if (!opensInstance(state, target))
      return;
    void *root = target.root.getAsOpaquePointer();
    auto shape = cast<sec::StructType>(sec::stripNominal(cast<sec::StorageType>(target.root.getType()).getElementType()));
    state[{root, ""}] = Available | Building;
    for (size_t field = 0; field != shape.getFields().size(); ++field)
      state[{root, "field#" + std::to_string(field)}] = Gone;
  }

  bool allGone(const State &state, Value root, const std::string &path) const {
    bool available = flagsAt(state, root, path) & Available;
    forDescendants(state, root, path, [&](const std::string &, uint8_t flags) { available |= (flags & Available) != 0; });
    return !available;
  }

  void set(State &state, Value root, const std::string &path, uint8_t flags) const {
    SmallVector<std::string> below;
    forDescendants(state, root, path, [&](const std::string &item, uint8_t) { below.push_back(item); });
    for (const std::string &item : below)
      state.erase({root.getAsOpaquePointer(), item});
    state[{root.getAsOpaquePointer(), path}] = flags;
  }

  uint8_t freshFlags(Type type) { return Available | (facts.needsDestruction(type) ? uint8_t(Pending) : uint8_t(0)); }

  void define(Value value, State &state) {
    if (managedStorage.contains(value))
      set(state, value, "", Gone | Fresh);
    else
      set(state, value, "", freshFlags(value.getType()));
  }

  void enter(Block &block, State &state) {
    for (BlockArgument argument : block.getArguments())
      if (!initial.count({argument.getAsOpaquePointer(), ""}))
        define(argument, state);
  }

  // transferAction is how an operation takes its operand: "" for a read, otherwise
  // the action. A value that needs destruction always transfers unless it is copied.
  StringRef transferAction(Operation &op, unsigned index) {
    ArrayAttr actions;
    if (isa<sec::CallDirectOp, sec::CallForeignOp>(op))
      actions = op.getAttrOfType<ArrayAttr>("sec.argument_actions");
    else if (auto structure = dyn_cast<sec::StructConstructOp>(op))
      actions = structure.getFieldActions();
    else if (auto array = dyn_cast<sec::ArrayConstructOp>(op))
      actions = array.getSegmentActions();
    else if (auto sum = dyn_cast<sec::UnionConstructOp>(op))
      actions = sum.getPayloadActions();
    StringRef action;
    if (actions && index < actions.size())
      if (auto text = dyn_cast<StringAttr>(actions[index]))
        action = text.getValue();
    if (actions) {
      if (action.starts_with("copy"))
        return action;
      if (action == "move" || facts.needsDestruction(op.getOperand(index).getType()))
        return action.empty() ? StringRef("move") : action;
      return "";
    }
    if (isa<sec::OwnInitializePlaceOp, sec::OwnReplacePlaceOp>(op))
      return index == 1 ? StringRef("move") : StringRef();
    // MD-135 (P18 Amendment MD-135): the accepted element of a prepared
    // append moves into the owning array, which then owns its destruction.
    if (isa<sec::DynamicArrayAppendPreparedOp>(op))
      return index == 1 && facts.needsDestruction(op.getOperand(1).getType()) ? StringRef("move") : StringRef();
    // P14 § 25 / P17 § 65: the template form of array.default consumes the
    // element default every element is constructed from.
    if (isa<sec::ArrayDefaultOp>(op))
      return index == 0 ? StringRef("move") : StringRef();
    // P19 § 116: Release (and destroy) consume the whole Arena owner.
    if (isa<sec::ArenaReleaseOp, sec::ArenaDestroyOp>(op))
      return index == 0 ? StringRef("move") : StringRef();
    if (isa<func::ReturnOp, sec::ResultOkOp, sec::ResultErrOp>(op))
      return facts.needsDestruction(op.getOperand(index).getType()) ? StringRef("move") : StringRef();
    // Projecting a payload that needs destruction takes the whole container.
    if (isPayloadProjection(op) && isObserved(op.getOperand(index)))
      return "";
    if (isPayloadProjection(op))
      return facts.needsDestruction(op.getResult(0).getType()) ? StringRef("move") : StringRef();
    return "";
  }

  // isObserved reports an element or field that is only looked at, or a part of one.
  // Rules: rules/foundations/operators.md section 51(5); rules/memory/copy_move.md section 4.5.
  static bool isObserved(Value value) {
    while (Operation *definer = value.getDefiningOp()) {
      if (auto extract = dyn_cast<sec::ArrayExtractOp>(definer); extract && extract.getAction() == "observe")
        return true;
      if (auto extract = dyn_cast<sec::StructExtractOp>(definer); extract && extract.getAction() == "observe")
        return true;
      if (!isPayloadProjection(*definer) && !isa<sec::StructExtractOp>(definer))
        return false;
      value = definer->getOperand(0);
    }
    return false;
  }

  static bool isPayloadProjection(Operation &op) {
    return isa<sec::ResultUnwrapOkOp, sec::ResultUnwrapErrOp, sec::UnionUnwrapPayloadOp, sec::UnionUnwrapFieldOp>(op);
  }

  void apply(Operation &op, State &state) {
    for (auto [index, operand] : llvm::enumerate(op.getOperands())) {
      StringRef action = transferAction(op, index);
      if (!action.empty() && !action.starts_with("copy"))
        set(state, operand, "", Gone);
    }
    // On its proven path a whole-payload projection saw all the container holds,
    // so after one that needs no destruction nothing has to end the container; a
    // conservative owner such as an open error may still be destroyed.
    // A field projection sees one field of several and ends nothing.
    if (isPayloadProjection(op) && !isa<sec::UnionUnwrapFieldOp>(op) && facts.needsDestruction(op.getOperand(0).getType()) &&
        !(flagsAt(state, op.getOperand(0), "") & Registered))
      state[{op.getOperand(0).getAsOpaquePointer(), ""}] = flagsAt(state, op.getOperand(0), "") & ~uint8_t(Pending);
    if (auto move = dyn_cast<sec::OwnMoveOp>(op))
      set(state, move.getSource(), "", Gone);
    else if (auto discard = dyn_cast<sec::OwnDiscardOp>(op))
      set(state, discard.getValue(), "", Gone);
    else if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
      set(state, destroy.getValue(), "", Gone);
    else if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op)) {
      Subobject target = resolve(move.getPlace());
      // An active payload is all its container holds, so the container ends with
      // it, and so on outward through nested active payloads.
      std::string path = target.path;
      while (true) {
        size_t dot = path.rfind('.');
        StringRef last = StringRef(path).substr(dot == std::string::npos ? 0 : dot + 1);
        if (path.empty() || !last.starts_with("payload#"))
          break;
        path = dot == std::string::npos ? std::string() : path.substr(0, dot);
      }
      set(state, target.root, path, Gone);
    } else if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op)) {
      Subobject target = resolve(destroy.getPlace());
      // The owner's registration stays with the Place (MD-125): a following
      // reinitialization is covered by it again.
      uint8_t kept = flagsAt(state, target.root, target.path) & Registered;
      set(state, target.root, target.path, Gone | kept);
    } else if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op)) {
      Subobject target = resolve(initialize.getPlace());
      openInstance(state, target);
      // A reinitialized subobject joins its owner, whose terminal action covers it;
      // a whole owner whose registration was kept is covered by it again (MD-125).
      uint8_t kept = flagsAt(state, target.root, target.path) & Registered;
      set(state, target.root, target.path, target.path.empty() ? uint8_t(kept ? (freshFlags(initialize.getValue().getType()) & ~uint8_t(Pending)) | kept : freshFlags(initialize.getValue().getType())) : uint8_t(Available));
    } else if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op)) {
      // The old value ends and the new one takes its place, whole again; the old
      // registration's cancel and the new registration follow.
      Subobject target = resolve(replace.getPlace());
      if (replace.getIfOwned())
        set(state, target.root, target.path, Available | Registered);
      else
        set(state, target.root, target.path, flagsAt(state, target.root, target.path));
    } else if (auto empty = dyn_cast<sec::StorageInitEmptyOp>(op)) {
      set(state, empty.getStorage(), "", Empty);
    } else if (auto store = dyn_cast<sec::StorageInitOp>(op)) {
      if (managedStorage.contains(store.getStorage()))
        set(state, store.getStorage(), "", Available);
    } else if (auto store = dyn_cast<sec::StorageStoreOp>(op)) {
      if (managedStorage.contains(store.getStorage()))
        set(state, store.getStorage(), "", Available);
    } else if (auto write = dyn_cast<sec::PlaceWriteOp>(op)) {
      Subobject target = resolve(write.getPlace());
      if (!target.element) {
        openInstance(state, target);
        set(state, target.root, target.path, (flagsAt(state, target.root, target.path) & ~uint8_t(Gone | Fresh | Empty)) | Available);
      }
    } else if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      Subobject target = resolve(track.getTracked());
      uint8_t flags = flagsAt(state, target.root, target.path);
      state[{target.root.getAsOpaquePointer(), target.path}] = (flags & ~uint8_t(Pending)) | Registered;
    } else if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      // A value still available after its cancel has lost its only responsibility.
      auto found = registrations.find(cancel.getCleanupActionId());
      if (found != registrations.end()) {
        Value root = found->second.root;
        uint8_t flags = flagsAt(state, root, found->second.path) & ~uint8_t(Registered);
        if (flags & Available)
          flags |= Pending;
        state[{root.getAsOpaquePointer(), found->second.path}] = flags;
      }
    } else if (auto restore = dyn_cast<sec::CleanupRestoreOp>(op)) {
      auto found = registrations.find(restore.getCleanupActionId());
      if (found != registrations.end()) {
        Value root = found->second.root;
        uint8_t flags = flagsAt(state, root, found->second.path);
        state[{root.getAsOpaquePointer(), found->second.path}] = (flags & ~uint8_t(Pending)) | Registered;
      }
    } else if (auto scope = dyn_cast<sec::CleanupRunScopeOp>(op)) {
      for (auto &[action, registration] : registrations)
        if (llvm::is_contained(scope.getScopeIds(), registration.scope) &&
            (flagsAt(state, registration.root, registration.path) & Registered))
          set(state, registration.root, registration.path, Gone);
    }
    for (Value result : op.getResults())
      define(result, state);
    // So does an observed array element and every part of it.
    if (op.getNumResults() == 1 && isObserved(op.getResult(0)))
      set(state, op.getResult(0), "", Available);
    // An observing read owns nothing.
    if (auto read = dyn_cast<sec::PlaceReadOp>(op); read && read.getAction() != "copy-trivial")
      set(state, read.getResult(), "", Available);
  }

  // refineAvailability narrows a state to what a run-time availability test
  // proved. A present value is whole, and no owner around it ended as a unit; an
  // absent one ended at its only possible cause. It reports
  // false on an edge no path takes.
  // Rules: rules/memory/ownership.md sections 21.1, 21.3.
  bool refineAvailability(const sec::detail::AvailabilityEdge &proof, State &state) const {
    if (!proof.place)
      return true;
    Subobject target = resolve(proof.place);
    if (target.borrowed || target.element)
      return true;
    void *root = target.root.getAsOpaquePointer();
    uint8_t whole = flagsAt(state, target.root, target.path);
    SmallVector<std::string> parts;
    forDescendants(state, target.root, target.path, [&](const std::string &path, uint8_t) { parts.push_back(path); });
    if (!proof.available) {
      // Of several possible causes none is proven; a single one is gone.
      SmallVector<std::string> causes;
      for (const std::string &part : parts)
        if (state[{root, part}] & Gone)
          causes.push_back(part);
      for (std::string path = target.path;;) {
        if (auto found = state.find({root, path}); found != state.end() && (found->second & Gone))
          causes.push_back(path);
        if (path.empty())
          break;
        size_t dot = path.rfind('.');
        path = dot == std::string::npos ? std::string() : path.substr(0, dot);
      }
      if (causes.size() == 1)
        state[{root, causes.front()}] = Gone;
      return !causes.empty();
    }
    if (!(whole & Available))
      return false;
    state[{root, target.path}] = whole & ~uint8_t(Gone);
    for (const std::string &part : parts)
      state[{root, part}] &= ~uint8_t(Gone);
    for (std::string path = target.path; !path.empty();) {
      size_t dot = path.rfind('.');
      path = dot == std::string::npos ? std::string() : path.substr(0, dot);
      if (auto found = state.find({root, path}); found != state.end() && (found->second & Available))
        found->second &= ~uint8_t(Gone);
    }
    return true;
  }

  // P19 §§ 111-112: a checked owned-Arena creation yields its candidate only
  // on success. On the edge its `failed` result selects, no Arena was
  // created, so the candidate needs no terminal ownership action.
  // Rules: rules/memory/arena.md — §§ 12(6), 29, 31; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 111-112.
  void refineCheckedCreationEdge(Block &block, unsigned successor, State &edge) {
    auto test = dyn_cast<cf::CondBranchOp>(block.getTerminator());
    Operation *creation = test ? test.getCondition().getDefiningOp() : nullptr;
    if (successor != 0 || !isa_and_nonnull<sec::ArenaCreateOwnedFixedOp, sec::ArenaCreateGrowableOp>(creation) ||
        test.getCondition() != creation->getResult(1))
      return;
    set(edge, creation->getResult(0), "", Gone);
  }

  // flow moves a terminator's state along each edge. Exclusive successors may
  // transfer the same owner; each edge consumes only its own operands.
  bool flow(Block &block, const State &state) {
    bool changed = false;
    Operation *terminator = block.getTerminator();
    auto branch = dyn_cast<BranchOpInterface>(terminator);
    for (unsigned index = 0; index < terminator->getNumSuccessors(); ++index) {
      State edge = state;
      if (auto refined = resultTestEdge(block, index))
        edge = *refined;
      bool impossibleBooleanEdge = false;
      if (auto refined = booleanTestEdge(block, index, impossibleBooleanEdge))
        edge = *refined;
      if (impossibleBooleanEdge)
        continue;
      if (!refineEmptyStorageEdge(block, index, edge))
        continue;
      if (!refineAvailability(sec::detail::availabilityEdge(block, index), edge))
        continue;
      refineCheckedCreationEdge(block, index, edge);
      if (branch)
        for (Value operand : branch.getSuccessorOperands(index).getForwardedOperands())
          if (facts.needsDestruction(operand.getType()))
            set(edge, operand, "", Gone);
      edges[{&block, index}] = edge;
      changed |= merge(terminator->getSuccessor(index), edge);
    }
    return changed;
  }

  // Logical negation is a CFG diamond forwarding true/false into an i1 block
  // parameter. Retain the ownership states of only the predecessors that can
  // forward this successor's truth value, rather than losing initialization
  // proof at the bool merge. Unknown forwarded values remain on both edges.
  // Rules: rules/foundations/operators.md logical negation;
  // rules/control-flow/flowcontrol_match.md section 11; semantic_ir.md section 23.
  std::optional<State> booleanTestEdge(Block &block, unsigned successor, bool &impossible) {
    auto branch = dyn_cast<cf::CondBranchOp>(block.getTerminator());
    auto argument = branch ? dyn_cast<BlockArgument>(branch.getCondition()) : BlockArgument();
    if (!argument || argument.getOwner() != &block)
      return std::nullopt;
    llvm::SmallPtrSet<Block *, 4> visited;
    bool sawIncoming = false;
    std::optional<State> joined = stateWhere(block, argument, successor == 0, sawIncoming, visited);
    impossible = !joined && sawIncoming;
    return joined;
  }

  // stateWhere is the state at the end of block on the paths where its bool
  // argument has the wanted value. A bool merged again in a predecessor that
  // only forwards it is followed there.
  std::optional<State> stateWhere(Block &block, BlockArgument argument, bool wanted, bool &sawIncoming, llvm::SmallPtrSet<Block *, 4> &visited) {
    std::optional<State> joined;
    visited.insert(&block);
    for (Block *predecessor : block.getPredecessors()) {
      Operation *terminator = predecessor->getTerminator();
      auto incoming = dyn_cast<BranchOpInterface>(terminator);
      if (!incoming)
        continue;
      for (unsigned index = 0; index != terminator->getNumSuccessors(); ++index) {
        if (terminator->getSuccessor(index) != &block)
          continue;
        auto found = edges.find({predecessor, index});
        if (found == edges.end())
          continue;
        auto forwarded = incoming.getSuccessorOperands(index).getForwardedOperands();
        if (argument.getArgNumber() >= forwarded.size())
          continue;
        sawIncoming = true;
        Value value = forwarded[argument.getArgNumber()];
        if (std::optional<bool> known = sec::detail::forwardedTruth(terminator, index, value); known && *known != wanted)
          continue;
        State arriving = found->second;
        if (auto inner = dyn_cast<BlockArgument>(value); inner && inner.getOwner() == predecessor && isa<cf::BranchOp>(terminator) && !visited.contains(predecessor)) {
          bool seen = false;
          std::optional<State> nested = stateWhere(*predecessor, inner, wanted, seen, visited);
          if (!nested && seen)
            continue;
          if (nested)
            arriving = *nested;
        } else if (!refineAvailability(sec::detail::availabilityWhen(*predecessor, value, wanted), arriving)) {
          continue;
        }
        joinIncomingState(joined, arriving);
      }
    }
    visited.erase(&block);
    if (!joined)
      return std::nullopt;
    enter(block, *joined);
    for (Operation &op : block)
      apply(op, *joined);
    return joined;
  }

  // Refine a fresh union initialization predicate, including logical negation.
  // Empty is distinct from Gone: a false is-empty edge never revives a moved
  // payload/owner. Infeasible initialized/empty edges carry no ownership state.
  // Rules: rules/control-flow/flowcontrol_match.md sections 3, 11;
  // rules/compiler/semantic_ir.md sections 23, 69; unions.md section 10.
  bool refineEmptyStorageEdge(Block &block, unsigned successor, State &state) {
    auto branch = dyn_cast<cf::CondBranchOp>(block.getTerminator());
    if (!branch)
      return true;
    Value condition = branch.getCondition();
    bool positive = true;
    llvm::DenseSet<Value> seen;
    while (seen.insert(condition).second) {
      if (auto test = condition.getDefiningOp<sec::StorageIsEmptyOp>()) {
        if (test->getBlock() != &block)
          return true;
        for (Operation *op = test->getNextNode(); op != branch.getOperation(); op = op->getNextNode())
          if (!op || !isa<arith::ConstantOp, arith::XOrIOp, sec::ConstBoolOp>(op))
            return true;
        Value storage = test.getStorage();
        uint8_t flags = flagsAt(state, storage, "");
        bool wantEmpty = (successor == 0) == positive;
        if (wantEmpty) {
          if (!(flags & Empty))
            return false;
          // Invalid Gone states stay invalid; check() diagnoses their test.
          set(state, storage, "", Empty | (flags & Gone));
        } else {
          if (!(flags & ~uint8_t(Empty)))
            return false;
          state[{storage.getAsOpaquePointer(), ""}] = flags & ~uint8_t(Empty);
        }
        return true;
      }
      auto invert = condition.getDefiningOp<arith::XOrIOp>();
      if (!invert)
        return true;
      Value value;
      for (unsigned side = 0; side != 2; ++side) {
        auto constant = invert->getOperand(side).getDefiningOp<arith::ConstantOp>();
        auto integer = constant ? dyn_cast<IntegerAttr>(constant.getValue()) : IntegerAttr();
        if (integer && integer.getType().isInteger(1) && integer.getValue().isOne())
          value = invert->getOperand(1 - side);
      }
      if (!value)
        return true;
      condition = value;
      positive = !positive;
    }
    return true;
  }

  // resultTestEdge keeps a Result's provenance across its join (MD-135): a
  // block that only tests sec.result.is_err of one of its arguments sends to
  // its Err successor the states of the predecessors that forward a
  // sec.result.err (or an unknown Result) and to its Ok successor those that
  // forward a sec.result.ok (or an unknown Result). An ownership transfer
  // committed only on one outcome is thereby seen only on that outcome.
  std::optional<State> resultTestEdge(Block &block, unsigned successor) {
    Operation *terminator = block.getTerminator();
    auto test = dyn_cast<cf::CondBranchOp>(terminator);
    if (!test || &block.front() == terminator || block.front().getNextNode() != terminator)
      return std::nullopt;
    auto isErr = dyn_cast<sec::ResultIsErrOp>(&block.front());
    if (!isErr || test.getCondition() != isErr.getResult())
      return std::nullopt;
    auto argument = dyn_cast<BlockArgument>(isErr->getOperand(0));
    if (!argument || argument.getOwner() != &block)
      return std::nullopt;
    bool wantErr = successor == 0;
    std::optional<State> joined;
    for (Block *predecessor : block.getPredecessors()) {
      auto incoming = dyn_cast<BranchOpInterface>(predecessor->getTerminator());
      if (!incoming)
        return std::nullopt;
      for (unsigned index = 0; index < predecessor->getTerminator()->getNumSuccessors(); ++index) {
        if (predecessor->getTerminator()->getSuccessor(index) != &block)
          continue;
        auto found = edges.find({predecessor, index});
        if (found == edges.end())
          continue;
        auto operands = incoming.getSuccessorOperands(index).getForwardedOperands();
        Value forwarded = argument.getArgNumber() < operands.size() ? operands[argument.getArgNumber()] : Value();
        Operation *definer = forwarded ? forwarded.getDefiningOp() : nullptr;
        if (wantErr ? isa_and_nonnull<sec::ResultOkOp>(definer) : isa_and_nonnull<sec::ResultErrOp>(definer))
          continue;
        joinIncomingState(joined, found->second);
      }
    }
    if (!joined)
      return std::nullopt;
    State state = *joined;
    enter(block, state);
    for (Operation &op : block)
      apply(op, state);
    return state;
  }

  // Join correlated incoming ownership states without merging edge identities.
  // Rules: rules/memory/ownership.md sections 20-23; semantic_ir.md section 69.
  void joinIncomingState(std::optional<State> &joined, const State &incoming) const {
    if (!joined) {
      joined = incoming;
      return;
    }
    joined = combine(*joined, incoming);
  }

  // combine is the state after two paths meet. Storage is fresh only where it
  // is on both; an instance one path began to build is one without any field
  // on a path that built nothing yet.
  State combine(const State &left, const State &right) const {
    State combined;
    const State *sides[] = {&left, &right};
    auto of = [&](const State &side, const State &other, Value root, const std::string &path) {
      uint8_t flags = flagsAt(side, root, path);
      auto begun = other.find({root.getAsOpaquePointer(), "field#0"});
      if ((flags & Fresh) && begun != other.end() && !(flagsAt(other, root, "") & (Gone | Fresh)))
        return path.empty() ? uint8_t(Available | Building) : uint8_t(Gone);
      return flags;
    };
    for (const State *side : sides)
      for (auto &[key, unused] : *side) {
        Value root = Value::getFromOpaquePointer(key.first);
        uint8_t one = of(left, right, root, key.second), two = of(right, left, root, key.second);
        combined[key] = (one | two) & ~uint8_t((one ^ two) & Fresh);
      }
    return combined;
  }

  bool merge(Block *block, const State &incoming) {
    auto [slot, inserted] = entry.try_emplace(block, incoming);
    if (inserted)
      return true;
    State joined = combine(slot->second, incoming);
    bool changed = joined != slot->second;
    slot->second = std::move(joined);
    return changed;
  }

  // A value that needs destruction crosses a call result, a return or a branch
  // edge only as a move, and that move is written down (dialect v13 §§ 25-27).
  LogicalResult checkAction(Operation &op, Attribute action, Type type, StringRef what) {
    auto text = dyn_cast_or_null<StringAttr>(action);
    if (facts.needsDestruction(type) && (!text || text.getValue() != "move"))
      return op.emitOpError() << what << " needs destruction, so its ownership action must be \"move\"";
    if (text && text.getValue() == "non-owning" && !isa<sec::RefType, sec::RefMutType, sec::SliceType, sec::SliceMutType, sec::StringViewType>(type))
      return op.emitOpError() << what << " is not a reference or slice holder, so it cannot be \"non-owning\"";
    return success();
  }

  LogicalResult checkActionMetadata(Operation &op) {
    if (isa<sec::CallDirectOp, sec::CallForeignOp>(op) && op.getNumResults() == 1)
      return checkAction(op, op.getAttr("sec.result_action"), op.getResult(0).getType(), "the call result");
    if (isa<func::ReturnOp>(op) && op.getNumOperands() == 1)
      return checkAction(op, op.getAttr("sec.return_action"), op.getOperand(0).getType(), "the returned value");
    auto branch = dyn_cast<BranchOpInterface>(op);
    if (!branch)
      return success();
    auto lists = op.getAttrOfType<ArrayAttr>("sec.successor_actions");
    for (unsigned index = 0; index < op.getNumSuccessors(); ++index) {
      ArrayAttr actions = lists && index < lists.size() ? dyn_cast<ArrayAttr>(lists[index]) : ArrayAttr();
      for (auto [position, operand] : llvm::enumerate(branch.getSuccessorOperands(index).getForwardedOperands())) {
        Attribute action = actions && position < actions.size() ? actions[position] : Attribute();
        if (failed(checkAction(op, action, operand.getType(), "a forwarded branch operand")))
          return failure();
      }
    }
    return success();
  }

  LogicalResult requireAvailable(Operation &op, const State &state, Value root, const std::string &path) {
    if (!anyGone(state, root, path))
      return success();
    return op.emitOpError("uses a value that is moved, destroyed or uninitialized on some path");
  }

  LogicalResult checkCopy(Operation &op, Type type) {
    // P19 sections 6, 84, 158: an Arena owner is move-only for every backing.
    if (facts.containsArenaOwner(type))
      return op.emitOpError("copies an Arena owner, which is move-only");
    if (facts.needsDestruction(type))
      return op.emitOpError("copies a value that needs destruction");
    if (isa<sec::RefMutType, sec::SliceMutType>(type))
      return op.emitOpError("copies a mutable reference");
    return success();
  }

  // A registered value leaves through own.move, so its cancel is explicit.
  LogicalResult checkTransfer(Operation &op, const State &state, Value operand) {
    if (flagsAt(state, operand, "") & Registered)
      return op.emitOpError("transfers a value still registered for cleanup without sec.own.move");
    return success();
  }

  LogicalResult checkMoveFromPlace(Operation &op, const State &state, const Subobject &target) {
    // An exclusive borrow may empty a field it fills again before the function
    // returns (check of func.return).
    if (target.borrowed && (target.path.empty() || !isa<sec::RefMutType>(target.root.getType())))
      return op.emitOpError("moves out of a borrowed referent");
    if (target.element)
      return op.emitOpError("moves out of an array element, which has no partial state in this package");
    // A custom free relies on complete fields (destruction.md section 10.3).
    // An instance under construction has no owner yet whose free could run.
    bool building = flagsAt(state, target.root, "") & Building;
    if (!target.path.empty() && !building)
      for (Value place = cast<sec::OwnMoveFromPlaceOp>(op).getPlace();;) {
        Operation *def = place.getDefiningOp();
        Value base;
        if (auto field = dyn_cast_or_null<sec::PlaceFieldOp>(def))
          base = field.getBase();
        else if (auto payload = dyn_cast_or_null<sec::PlaceUnionPayloadOp>(def))
          base = payload.getBase();
        if (!base)
          break;
        if (facts.hasCustomFree(cast<sec::PlaceType>(base.getType()).getElementType()))
          return op.emitOpError("moves a field out of a value with custom free");
        place = base;
      }
    return success();
  }

  LogicalResult checkDestroyPlace(sec::OwnDestroyPlaceOp op, const State &state, const Subobject &target) {
    if (flagsAt(state, target.root, target.path) & (Gone | Empty))
      return op.emitOpError("destroys a value that is moved or uninitialized on some path");
    SmallVector<StringRef> skipped;
    if (auto list = op.getSkipped())
      for (Attribute attribute : *list)
        skipped.push_back(cast<StringAttr>(attribute).getValue());
    std::string missing;
    forDescendants(state, target.root, target.path, [&](const std::string &path, uint8_t flags) {
      if ((flags & (Gone | Empty)) && !llvm::is_contained(skipped, relative(path, target.path)))
        missing = path;
    });
    if (!missing.empty())
      return op.emitOpError("destroys moved subobject '") << missing << "' without skipping it";
    for (StringRef path : skipped) {
      std::string full = target.path.empty() ? path.str() : target.path + "." + path.str();
      if (flagsAt(state, target.root, full) & Available)
        return op.emitOpError("skips subobject '") << path << "', which is available on some path";
    }
    return success();
  }

  static std::string relative(const std::string &path, const std::string &ancestor) {
    return ancestor.empty() ? path : path.substr(ancestor.size() + 1);
  }

  LogicalResult check(Operation &op, const State &state) {
    for (Value result : op.getResults())
      if (flagsAt(state, result, "") & Pending)
        return op.emitOpError("redefines a value that was never destroyed or transferred on the previous pass");
    if (isProjection(op))
      return success();
    // A candidate views its Place, so it ends when the payload leaves it.
    for (Value operand : op.getOperands())
      if (auto read = operand.getDefiningOp<sec::PlaceReadOp>(); read && read.getAction() == "candidate") {
        Subobject target = resolve(read.getPlace());
        if (failed(requireAvailable(op, state, target.root, target.path)))
          return failure();
      }
    if (auto copy = dyn_cast<sec::OwnCopyOp>(op))
      if (failed(checkCopy(op, copy.getSource().getType())))
        return failure();
    if (auto copy = dyn_cast<sec::OwnCopyFromPlaceOp>(op))
      if (copy.getCopyMode() == "trivial" && failed(checkCopy(op, copy.getResult().getType())))
        return failure();
    if (auto read = dyn_cast<sec::PlaceReadOp>(op)) {
      if (read.getAction() != "copy-trivial") {
        Subobject target = resolve(read.getPlace());
        return requireAvailable(op, state, target.root, target.path);
      }
      if (facts.containsArenaOwner(read.getResult().getType()))
        return op.emitOpError("copies an Arena owner, which is move-only");
      if (facts.needsDestruction(read.getResult().getType()))
        return op.emitOpError("copies a value that needs destruction");
    }
    if (auto extract = dyn_cast<sec::ArrayExtractOp>(op); extract && extract.getAction() != "observe")
      if (failed(checkCopy(op, extract.getResult().getType())))
        return failure();
    if (auto extract = dyn_cast<sec::StructExtractOp>(op); extract && !isObserved(extract.getResult()))
      if (failed(checkCopy(op, extract.getResult().getType())))
        return failure();
    if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op)) {
      Subobject target = resolve(initialize.getPlace());
      if (!target.path.empty() && !opensInstance(state, target)) {
        size_t dot = target.path.rfind('.');
        if (flagsAt(state, target.root, dot == std::string::npos ? std::string() : target.path.substr(0, dot)) & (Gone | Empty))
          return op.emitOpError("initializes a subobject of an unavailable value");
      }
      if (!allGone(state, target.root, target.path))
        return op.emitOpError("initializes a Place that may still own a value; a live old value needs sec.own.replace_place");
    }
    if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op); replace && !replace.getIfOwned()) {
      Subobject target = resolve(replace.getPlace());
      if (failed(requireAvailable(op, state, target.root, target.path)))
        return failure();
    }
    if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op)) {
      Subobject target = resolve(move.getPlace());
      if (failed(checkMoveFromPlace(op, state, target)) || failed(requireAvailable(op, state, target.root, target.path)))
        return failure();
    }
    if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op); destroy && !destroy.getIfOwned()) {
      Subobject target = resolve(destroy.getPlace());
      if (failed(checkDestroyPlace(destroy, state, target)))
        return failure();
    }
    for (auto [index, operand] : llvm::enumerate(op.getOperands())) {
      if (isa<sec::OwnInitializePlaceOp, sec::OwnReplacePlaceOp, sec::OwnMoveFromPlaceOp, sec::OwnDestroyPlaceOp,
              sec::PlaceWriteOp, sec::StorageInitOp, sec::StorageStoreOp>(op) && index == 0)
        continue;
      // An availability test asks about the value; it does not read it.
      if (isa<sec::OwnIsAvailableOp>(op))
        continue;
      // Registering a defer reads nothing; its body is checked with the state
      // its captures have here (nested).
      if (isa<sec::CleanupDeferRegisterOp>(op) && isa<sec::PlaceType>(operand.getType()))
        continue;
      // The empty union state is an initialization state, not a value: setting
      // or testing it reads nothing (default_values.md section 33(5)).
      if (isa<sec::StorageInitEmptyOp>(op))
        continue;
      if (auto test = dyn_cast<sec::StorageIsEmptyOp>(op)) {
        bool consumed = flagsAt(state, test.getStorage(), "") & Gone;
        forDescendants(state, test.getStorage(), "", [&](const std::string &, uint8_t flags) { consumed |= (flags & Gone) != 0; });
        if (consumed)
          return op.emitOpError("tests empty initialization state of moved or destroyed storage");
        continue;
      }
      if (auto discard = dyn_cast<sec::OwnDiscardOp>(op); discard && discard.getIfOwned())
        continue;
      Subobject target = isa<sec::PlaceType>(operand.getType()) ? resolve(operand) : Subobject{operand, "", false, false};
      if (failed(requireAvailable(op, state, target.root, target.path)))
        return failure();
      StringRef action = transferAction(op, index);
      if (action == "copy-trivial" && failed(checkCopy(op, operand.getType())))
        return failure();
      if (!action.empty() && !action.starts_with("copy") && failed(checkTransfer(op, state, operand)))
        return failure();
    }
    if (failed(checkActionMetadata(op)))
      return failure();
    if (auto branch = dyn_cast<BranchOpInterface>(op))
      for (unsigned index = 0; index < op.getNumSuccessors(); ++index) {
        llvm::SmallDenseSet<Value> seen;
        for (Value operand : branch.getSuccessorOperands(index).getForwardedOperands()) {
          if (!facts.needsDestruction(operand.getType()))
            continue;
          if (!seen.insert(operand).second)
            return op.emitOpError("transfers one owner twice along one edge");
          if (failed(checkTransfer(op, state, operand)))
            return failure();
        }
      }
    if (isa<func::ReturnOp>(op))
      for (auto &[key, flags] : state)
        if ((flags & Gone) && !key.second.empty() && isa<sec::RefMutType>(Value::getFromOpaquePointer(key.first).getType()))
          return op.emitOpError("returns while a borrowed referent is missing a value moved out of it");
    if (isa<func::ReturnOp, sec::CleanupDeferYieldOp>(op)) {
      State after = state;
      for (auto [index, operand] : llvm::enumerate(op.getOperands()))
        if (!transferAction(op, index).empty())
          set(after, operand, "", Gone);
      for (auto &[key, flags] : after)
        if (flags & Pending)
          return op.emitOpError("leaves an owned value with no terminal ownership action");
    }
    return success();
  }

  Region &region;
  sec::DestructionFacts &facts;
  llvm::DenseSet<Value> managedStorage;
  State initial;
  llvm::DenseMap<int32_t, Tracked> registrations;
  llvm::DenseMap<Block *, State> entry;
  // edges keys successor index as well as predecessor: true/false may both
  // target one merge block with different forwarded booleans and owner states.
  std::map<std::pair<Block *, unsigned>, State> edges;
};

class VerifyOwnershipPass final : public sec::impl::SecVerifyOwnershipBase<VerifyOwnershipPass> {
public:
  void runOnOperation() override {
    ModuleOp module = getOperation();
    auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version");
    if (!version || version.getInt() < 13)
      return;
    sec::DestructionFacts facts(module);
    for (auto function : module.getOps<func::FuncOp>())
      if (failed(sec::detail::verifyBorrowDestruction(function)) ||
          failed(Verifier(function.getBody(), facts).run()))
        return signalPassFailure();
  }
};
} // namespace

std::unique_ptr<mlir::Pass> sec::createSecVerifyOwnershipPass() {
  return std::make_unique<VerifyOwnershipPass>();
}
