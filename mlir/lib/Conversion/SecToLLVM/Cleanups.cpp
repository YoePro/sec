// Native lowering of the unified P17 cleanup plan (destruction.md §§ 6-13,
// 35; defer.md §§ 5-15; P17 §§ 38-44, 99-102): every automatic cleanup
// registration -- a defer (cleanup.defer_register) or an owned value or Place
// (cleanup.track_owned) -- becomes an i1 registration flag, set where the
// registration executes and cleared by cleanup.cancel. cleanup.run_scope runs
// the owned registrations of the exited scopes, cleanup.run_function every
// registration, latest first, each behind its flag and clearing it: a defer
// body is cloned there, an owned value becomes an explicit
// sec.own.destroy_value/destroy_place through its destruction plan, which the
// type passes lower. An owner whose field or payload moves out also gets one
// i1 flag per moved path, so its cleanup destroys exactly the parts it still
// owns; the same flags decide a conditional destruction, discard or
// replacement (if_owned) and a registration that only some paths need
// (unless_active). A flag whose value every path agrees on is resolved here
// and leaves no runtime state. A function is left untouched for the support gate when a
// possibly live registration does not dominate a run point or a registration
// may execute again while still live (loop instances, per_execution).
// Rules: rules/memory/destruction.md -- §§ 6-13, 10.1, 11.2, 13.3, 35;
// rules/control-flow/defer.md -- §§ 5-15, 25;
// rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 74, 77, 99-102.
#include "DynamicArrays.h"
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/Dominance.h"
#include "mlir/IR/IRMapping.h"
#include "mlir/IR/PatternMatch.h"
#include "mlir/Transforms/RegionUtils.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/BitVector.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/StringExtras.h"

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

// One path that moves out of an owner (`field#0`, `payload#1.field#2`) and
// the stack slot of its i1 flag: set while the part is gone.
struct Part {
  Value storage;
  std::string path;
  Value flag;
};

// Store a constant i1 into a registration flag before the builder's point.
void storeFlag(OpBuilder &builder, Location loc, Value flag, bool value) {
  Value bit = builder.create<arith::ConstantIntOp>(loc, value ? 1 : 0, 1);
  builder.create<LLVM::StoreOp>(loc, bit, flag);
}

Value loadFlag(OpBuilder &builder, Location loc, Value flag) {
  return builder.create<LLVM::LoadOp>(loc, builder.getI1Type(), flag);
}

// The storage a Place projects from and its path below it in the spelling of
// own.destroy_place's `skipped`; false for a Place through an element, a
// reference or a value.
bool storedPath(Value place, Value &storage, std::string &path) {
  SmallVector<std::string> steps;
  while (Operation *definition = place.getDefiningOp()) {
    if (auto root = dyn_cast<sec::PlaceStorageOp>(definition)) {
      storage = root.getStorage();
      path = llvm::join(llvm::reverse(steps), ".");
      return true;
    }
    if (auto field = dyn_cast<sec::PlaceFieldOp>(definition)) {
      steps.push_back(("field#" + Twine(field.getField())).str());
      place = field.getBase();
    } else if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(definition)) {
      steps.push_back(("payload#" + Twine(payload.getVariant())).str());
      place = payload.getBase();
    } else {
      return false;
    }
  }
  return false;
}

// Whether `path` lies strictly below `base`.
bool below(StringRef path, StringRef base) {
  return base.empty() ? !path.empty() : path.starts_with(base) && path.size() > base.size() && path[base.size()] == '.';
}

// Whether `path` is `base` or lies below it.
bool within(StringRef path, StringRef base) { return path == base || below(path, base); }

// The storage of a tracked Place that names it or a stored field of it; null
// for any other tracked value. Such a Place is formed again where it is used.
// Rules: rules/declarations/impl.md -- § 18; rules/memory/destruction.md -- § 14.3.
Value storageOfFields(Value place) {
  while (auto field = place.getDefiningOp<sec::PlaceFieldOp>())
    place = field.getBase();
  auto root = place.getDefiningOp<sec::PlaceStorageOp>();
  return root ? root.getStorage() : Value();
}

// Form the Place of storageOfFields again at the builder's point.
// Rules: rules/declarations/impl.md -- § 18; rules/memory/destruction.md -- § 14.3.
Value formAgain(OpBuilder &builder, Value place) {
  IRMapping mapping;
  if (auto field = place.getDefiningOp<sec::PlaceFieldOp>())
    mapping.map(field.getBase(), formAgain(builder, field.getBase()));
  return builder.clone(*place.getDefiningOp(), mapping)->getResult(0);
}

// Writes the destruction of what a Place still owns.
class PartialDestroyer {
public:
  PartialDestroyer(OpBuilder &builder, Location loc, ArrayRef<Part> parts, StringRef cause)
      : builder(builder), loc(loc), parts(parts), cause(cause) {}

  // Destroy the Place at `path` of its storage at the end of `at`, before
  // `next` in block order; returns the block that continues.
  // Rules: rules/memory/destruction.md -- §§ 10.1, 11.2.
  Block *destroy(Block *at, Block *next, Value storage, Value place, StringRef id, const std::string &path) {
    SmallVector<const Part *> inner;
    for (const Part &part : parts)
      if (part.storage == storage && below(part.path, path))
        inner.push_back(&part);
    builder.setInsertionPointToEnd(at);
    if (inner.empty()) {
      builder.create<sec::OwnDestroyPlaceOp>(loc, place, id, cause, ArrayAttr(), false);
      return at;
    }
    DictionaryAttr plan = planOf(at->getParentOp(), id);
    if (plan.get("variants"))
      return destroyActive(at, next, storage, place, id, path, inner);
    auto type = cast<sec::PlaceType>(place.getType());
    Type shape = type.getElementType();
    while (auto named = dyn_cast<sec::NamedType>(shape))
      shape = named.getBase();
    for (Attribute attribute : plan.getAs<ArrayAttr>("fields")) {
      auto step = cast<DictionaryAttr>(attribute);
      auto field = static_cast<uint32_t>(step.getAs<IntegerAttr>("field").getInt());
      std::string name = (Twine(path) + (path.empty() ? "" : ".") + "field#" + Twine(field)).str();
      auto write = [&](Block *body, Block *rest) {
        builder.setInsertionPointToEnd(body);
        Type element = cast<sec::StructFieldAttr>(cast<sec::StructType>(shape).getFields()[field]).getType();
        Value projected = builder.create<sec::PlaceFieldOp>(
            loc, sec::PlaceType::get(builder.getContext(), element, type.getAuthority()), builder.getI32IntegerAttr(field), place);
        return destroy(body, rest, storage, projected, step.getAs<StringAttr>("plan").getValue(), name);
      };
      auto moved = llvm::find_if(inner, [&](const Part *part) { return part->path == name; });
      if (moved == inner.end()) {
        at = write(at, next);
        continue;
      }
      builder.setInsertionPointToEnd(at);
      at = guarded(at, next, loadFlag(builder, loc, (*moved)->flag), false, write);
    }
    return at;
  }

  // Run `write` only where `condition` equals `wanted`.
  Block *guarded(Block *at, Block *next, Value condition, bool wanted, llvm::function_ref<Block *(Block *, Block *)> write) {
    Block *rest = builder.createBlock(next);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(at);
    builder.create<cf::CondBranchOp>(loc, condition, wanted ? body : rest, ValueRange{}, wanted ? rest : body, ValueRange{});
    Block *end = write(body, rest);
    builder.setInsertionPointToEnd(end);
    builder.create<cf::BranchOp>(loc, rest);
    return rest;
  }

private:
  // A moved payload was the active one, so nothing else is owned; a part
  // moved out of a payload proves that variant active and leaves its other
  // parts owned; without either the whole tagged value is still owned.
  // Rules: rules/memory/destruction.md -- §§ 10.1, 11.2.
  Block *destroyActive(Block *at, Block *next, Value storage, Value place, StringRef id, const std::string &path,
                       ArrayRef<const Part *> inner) {
    std::string prefix = path.empty() ? "payload#" : path + ".payload#";
    struct Opened {
      Type held;
      uint32_t variant;
      SmallVector<const Part *> parts;
    };
    SmallVector<const Part *> gone;
    SmallVector<Opened> opened;
    for (const Part *part : inner) {
      StringRef rest = StringRef(part->path).drop_front(prefix.size());
      uint32_t variant = 0;
      (void)rest.consumeInteger(10, variant);
      if (rest.empty()) {
        gone.push_back(part);
        continue;
      }
      auto known = llvm::find_if(opened, [&](const Opened &entry) { return entry.variant == variant; });
      if (known == opened.end()) {
        opened.push_back({payloadType(storage, prefix + std::to_string(variant)), variant, {}});
        known = std::prev(opened.end());
      }
      known->parts.push_back(part);
    }
    auto any = [&](ArrayRef<const Part *> flags) {
      Value set;
      for (const Part *part : flags) {
        Value flag = loadFlag(builder, loc, part->flag);
        set = set ? builder.create<arith::OrIOp>(loc, set, flag).getResult() : flag;
      }
      return set ? set : builder.create<arith::ConstantIntOp>(loc, 0, 1).getResult();
    };
    return guarded(at, next, any(gone), false, [&](Block *body, Block *rest) {
      SmallVector<const Part *> all;
      for (Opened &entry : opened) {
        all.append(entry.parts);
        builder.setInsertionPointToEnd(body);
        body = guarded(body, rest, any(entry.parts), true, [&](Block *active, Block *after) {
          builder.setInsertionPointToEnd(active);
          Value payload = builder.create<sec::PlaceUnionPayloadOp>(
              loc, sec::PlaceType::get(builder.getContext(), entry.held, cast<sec::PlaceType>(place.getType()).getAuthority()),
              builder.getI32IntegerAttr(entry.variant), place);
          for (Attribute attribute : planOf(active->getParentOp(), id).getAs<ArrayAttr>("variants")) {
            auto step = cast<DictionaryAttr>(attribute);
            if (step.getAs<IntegerAttr>("variant").getInt() == entry.variant)
              return destroy(active, after, storage, payload, step.getAs<StringAttr>("plan").getValue(),
                             prefix + std::to_string(entry.variant));
          }
          return active;
        });
      }
      builder.setInsertionPointToEnd(body);
      return guarded(body, rest, any(all), false, [&](Block *whole, Block *) {
        builder.setInsertionPointToEnd(whole);
        builder.create<sec::OwnDestroyPlaceOp>(loc, place, id, cause, ArrayAttr(), false);
        return whole;
      });
    });
  }

  // The type a payload Place of `path` denotes where the function projects
  // it, which for named fields is their synthetic struct.
  static Type payloadType(Value storage, StringRef path) {
    Type held;
    storage.getParentRegion()->walk([&](sec::PlaceUnionPayloadOp projection) {
      Value root;
      std::string known;
      if (storedPath(projection.getResult(), root, known) && root == storage && known == path)
        held = cast<sec::PlaceType>(projection.getResult().getType()).getElementType();
    });
    return held;
  }

  static DictionaryAttr planOf(Operation *scope, StringRef id) {
    for (Attribute attribute : scope->getParentOfType<ModuleOp>()->getAttrOfType<ArrayAttr>("sec.destruction_plans")) {
      auto plan = cast<DictionaryAttr>(attribute);
      if (plan.getAs<StringAttr>("id").getValue() == id)
        return plan;
    }
    return {};
  }

  OpBuilder &builder;
  Location loc;
  ArrayRef<Part> parts;
  StringRef cause;
};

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
               ArrayRef<Part> parts, bool scopeExit, Location loc) {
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
    Value tracked = entry.tracked;
    if (storageOfFields(tracked))
      tracked = formAgain(builder, tracked);
    Block *end = body;
    Value storage;
    std::string path;
    if (isa<sec::PlaceType>(tracked.getType()) && storedPath(tracked, storage, path))
      end = PartialDestroyer(builder, loc, parts, cause).destroy(body, next, storage, tracked, entry.plan, path);
    else if (isa<sec::PlaceType>(tracked.getType()))
      builder.create<sec::OwnDestroyPlaceOp>(loc, tracked, entry.plan, cause,
                                             ArrayAttr(), false);
    else
      builder.create<sec::OwnDestroyValueOp>(loc, tracked, entry.plan, cause);
    builder.setInsertionPointToEnd(end);
    storeFlag(builder, loc, entry.flag, false);
    builder.create<cf::BranchOp>(loc, next);
  }
  builder.setInsertionPointToEnd(current);
  Value active = builder.create<LLVM::LoadOp>(loc, builder.getI1Type(), entry.flag);
  builder.create<cf::CondBranchOp>(loc, active, body, ValueRange{}, next, ValueRange{});
}

// Replace one run point by its selected entries, latest registration first.
void runAt(Operation *point, ArrayRef<Entry *> selected, ArrayRef<Part> parts) {
  Block *current = point->getBlock();
  Block *rest = current->splitBlock(point);
  Location loc = point->getLoc();
  bool scopeExit = isa<sec::CleanupRunScopeOp>(point);
  OpBuilder builder(point->getContext());
  for (Entry *entry : selected) {
    Block *next = builder.createBlock(rest);
    emitEntry(builder, current, next, *entry, parts, scopeExit, loc);
    current = next;
  }
  builder.setInsertionPointToEnd(current);
  builder.create<cf::BranchOp>(loc, rest);
  point->erase();
}

// The values an entry needs at a run point: the tracked value, Place or its storage, or
// the captured Places of a defer body.
SmallVector<Value> neededAt(Entry &entry) {
  if (entry.defer)
    return SmallVector<Value>(entry.defer.getCaptures().begin(), entry.defer.getCaptures().end());
  // The Place of a whole local or of a field an init sets is formed again
  // from its storage.
  if (Value storage = storageOfFields(entry.tracked))
    return {storage};
  return {entry.tracked};
}

// Drop every registration, cancellation and conditional destruction whose
// plan emits no code, such as an owning array backed by an Arena: no path has
// anything to run, so none needs a runtime flag.
// Rules: rules/memory/destruction.md -- §§ 11.2, 13; P18 §§ 28-31.
void dropIdleCleanup(func::FuncOp function) {
  llvm::DenseSet<int32_t> idle;
  SmallVector<Operation *> dropped;
  function.walk([&](Operation *op) {
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      if (sec::destructionNeedsNoCode(op, track.getDestructionPlan())) {
        idle.insert(static_cast<int32_t>(track.getCleanupActionId()));
        dropped.push_back(op);
      }
    } else if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op)) {
      if (destroy.getIfOwned() && sec::destructionNeedsNoCode(op, destroy.getDestructionPlan()))
        dropped.push_back(op);
    } else if (auto discard = dyn_cast<sec::OwnDiscardOp>(op)) {
      if (discard.getIfOwned() && discard.getDestructionPlan() && sec::destructionNeedsNoCode(op, *discard.getDestructionPlan()))
        dropped.push_back(op);
    } else if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op)) {
      if (sec::destructionNeedsNoCode(op, replace.getDestructionPlan())) {
        replace.setIfOwned(false);
        idle.insert(static_cast<int32_t>(replace.getNewCleanupActionId()));
        replace.setNewCleanupActionId(replace.getOldCleanupActionId());
      }
    }
  });
  function.walk([&](sec::CleanupCancelOp cancel) {
    if (idle.contains(static_cast<int32_t>(cancel.getCleanupActionId())))
      dropped.push_back(cancel);
  });
  for (Operation *op : dropped)
    op->erase();
}

// The operations that change or test which parts of a tracked owner exist:
// moves, destructions, initializations and replacements of a Place in its
// storage. A conditional form elsewhere is not lowered here.
// Rules: rules/memory/destruction.md -- §§ 10.1, 11.2, 12, 13.3.
bool collectParts(func::FuncOp function, ArrayRef<Entry> entries, SmallVector<Part> &parts,
                  SmallVector<Operation *> &transitions) {
  SmallVector<std::pair<Value, std::string>> owners;
  for (const Entry &entry : entries) {
    Value storage;
    std::string path;
    if (entry.tracked && isa<sec::PlaceType>(entry.tracked.getType()) && storageOfFields(entry.tracked) && storedPath(entry.tracked, storage, path))
      owners.emplace_back(storage, path);
  }
  bool supported = true;
  function.walk([&](Operation *op) {
    bool conditional = false, removes = false;
    if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
      conditional = destroy.getIfOwned(), removes = true;
    else if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op))
      conditional = replace.getIfOwned();
    else if (isa<sec::OwnMoveFromPlaceOp>(op))
      removes = true;
    else if (auto discard = dyn_cast<sec::OwnDiscardOp>(op)) {
      if (!discard.getIfOwned())
        return;
      supported = supported && discard.getDestructionPlan() &&
                  llvm::any_of(entries, [&](const Entry &entry) { return entry.tracked == discard.getValue(); });
      transitions.push_back(op);
      return;
    } else if (!isa<sec::OwnInitializePlaceOp>(op))
      return;
    Value storage;
    std::string path;
    bool nested = op->getParentOp() != function.getOperation();
    if (nested || !storedPath(op->getOperand(0), storage, path) ||
        llvm::none_of(owners, [&](const auto &owner) { return owner.first == storage && within(path, owner.second); })) {
      // A defer body reaches its owner through a capture; a part moved there
      // has no flag yet.
      if (conditional || (nested && removes && op->getOperand(0).getDefiningOp()))
        supported = false;
      return;
    }
    transitions.push_back(op);
    // A tracked owner that goes as a whole ends its own registration.
    bool whole = llvm::any_of(owners, [&](const auto &owner) { return owner.first == storage && owner.second == path; });
    if (removes && !whole && llvm::none_of(parts, [&](const Part &part) { return part.storage == storage && part.path == path; }))
      parts.push_back({storage, path, Value()});
  });
  return supported;
}

// Whether a registration names itself among the incarnations it keeps.
bool keepsLive(Operation *op) {
  auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op);
  return track && track.getUnlessActive() &&
         llvm::is_contained(*track.getUnlessActive(), static_cast<int32_t>(track.getCleanupActionId()));
}

// Keep the part flags in step with one ownership transition, and make a
// conditional one act only where the value is still owned.
// Rules: rules/memory/destruction.md -- §§ 10.1, 11.2, 12.3, 13.3.
void lowerTransition(Operation *op, ArrayRef<Entry> entries, ArrayRef<Part> parts) {
  Location loc = op->getLoc();
  OpBuilder builder(op);
  // Whether any registration of the owner is live, for a whole owner.
  auto live = [&](llvm::function_ref<bool(const Entry &)> belongs) {
    Value any;
    for (const Entry &entry : entries)
      if (entry.tracked && belongs(entry)) {
        Value flag = loadFlag(builder, loc, entry.flag);
        any = any ? builder.create<arith::OrIOp>(loc, any, flag).getResult() : flag;
      }
    return any;
  };
  // Split at the operation and guard what `write` emits.
  auto conditionally = [&](Value condition, llvm::function_ref<Block *(Block *, Block *)> write) {
    Block *current = op->getBlock();
    Block *rest = current->splitBlock(op);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::CondBranchOp>(loc, condition, body, ValueRange{}, rest, ValueRange{});
    Block *end = write(body, rest);
    builder.setInsertionPointToEnd(end);
    builder.create<cf::BranchOp>(loc, rest);
    builder.setInsertionPoint(op);
  };
  if (auto discard = dyn_cast<sec::OwnDiscardOp>(op)) {
    Value owned = live([&](const Entry &entry) { return entry.tracked == discard.getValue(); });
    conditionally(owned, [&](Block *body, Block *) {
      builder.setInsertionPointToEnd(body);
      builder.create<sec::OwnDestroyValueOp>(loc, discard.getValue(), *discard.getDestructionPlan(), "cleanup");
      return body;
    });
    op->erase();
    return;
  }
  Value storage, place = op->getOperand(0);
  std::string path;
  (void)storedPath(place, storage, path);
  auto mark = [&](bool gone) {
    builder.setInsertionPointAfter(op);
    for (const Part &part : parts)
      if (part.storage == storage && (part.path == path || (!gone && below(part.path, path))))
        storeFlag(builder, loc, part.flag, gone);
    builder.setInsertionPoint(op);
  };
  if (isa<sec::OwnMoveFromPlaceOp>(op))
    return mark(true);
  if (isa<sec::OwnInitializePlaceOp>(op))
    return mark(false);
  auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op);
  auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op);
  mark(destroy != nullptr);
  bool conditional = destroy ? destroy.getIfOwned() : replace.getIfOwned();
  if (!conditional)
    return;
  Value owned = live([&](const Entry &entry) {
    Value root;
    std::string rest;
    return isa<sec::PlaceType>(entry.tracked.getType()) && storedPath(entry.tracked, root, rest) && root == storage && within(path, rest);
  });
  // A part is owned where neither it nor what holds it has moved out.
  for (const Part &part : parts)
    if (part.storage == storage && (part.path == path || below(path, part.path)))
      owned = builder.create<arith::AndIOp>(
          loc, owned, builder.create<arith::XOrIOp>(loc, loadFlag(builder, loc, part.flag), builder.create<arith::ConstantIntOp>(loc, 1, 1)));
  StringRef plan = destroy ? destroy.getDestructionPlan() : replace.getDestructionPlan();
  conditionally(owned, [&](Block *body, Block *rest) {
    return PartialDestroyer(builder, loc, parts, "cleanup").destroy(body, rest, storage, place, plan, path);
  });
  if (replace)
    builder.create<sec::OwnInitializePlaceOp>(loc, place, replace.getValue());
  op->erase();
}

// Resolve every flag that control flow already decides: a load that sees one
// value on all paths becomes that constant and its branch a direct one, and a
// flag nobody reads any more is no runtime state at all. Only an ownership
// state that differs between the paths reaching a use keeps its flag.
// Rules: rules/memory/destruction.md -- §§ 11.1-11.2.
void settleFlags(func::FuncOp function, ArrayRef<Value> flags) {
  enum : uint8_t { cleared = 1, set = 2 };
  unsigned count = flags.size();
  llvm::DenseMap<Value, unsigned> indexOf;
  for (auto [index, flag] : llvm::enumerate(flags))
    indexOf[flag] = index;
  auto constant = [](Value value) -> std::optional<bool> {
    IntegerAttr known;
    if (auto fixed = value.getDefiningOp<arith::ConstantOp>())
      known = dyn_cast<IntegerAttr>(fixed.getValue());
    return known ? std::optional<bool>(!known.getValue().isZero()) : std::nullopt;
  };
  // The values each flag may hold where a block starts.
  llvm::DenseMap<Block *, SmallVector<uint8_t>> in;
  auto run = [&](Block *block, llvm::function_ref<void(LLVM::LoadOp, uint8_t)> read) {
    SmallVector<uint8_t> state = in[block];
    for (Operation &op : llvm::make_early_inc_range(*block)) {
      if (auto store = dyn_cast<LLVM::StoreOp>(op)) {
        if (auto found = indexOf.find(store.getAddr()); found != indexOf.end()) {
          auto known = constant(store.getValue());
          state[found->second] = !known ? cleared | set : *known ? set : cleared;
        }
      } else if (auto load = dyn_cast<LLVM::LoadOp>(op); load && read) {
        if (auto found = indexOf.find(load.getAddr()); found != indexOf.end())
          read(load, state[found->second]);
      }
    }
    return state;
  };
  auto reach = [&]() {
    in.clear();
    Block *entry = &function.getBody().front();
    in[entry] = SmallVector<uint8_t>(count, 0);
    SmallVector<Block *> work{entry};
    while (!work.empty()) {
      Block *block = work.pop_back_val();
      SmallVector<uint8_t> out = run(block, nullptr);
      for (Block *successor : block->getSuccessors()) {
        auto [known, fresh] = in.try_emplace(successor, out);
        bool grew = fresh;
        for (unsigned index = 0; index < count; ++index) {
          uint8_t merged = known->second[index] | out[index];
          grew = grew || merged != known->second[index];
          known->second[index] = merged;
        }
        if (grew)
          work.push_back(successor);
      }
    }
  };
  IRRewriter rewriter(function.getContext());
  // A resolved branch may make another flag certain, so repeat until stable.
  for (bool changed = true; changed;) {
    changed = false;
    reach();
    for (Block &block : function.getBody())
      if (in.count(&block))
        run(&block, [&](LLVM::LoadOp load, uint8_t state) {
          if (state != cleared && state != set)
            return;
          rewriter.setInsertionPoint(load);
          rewriter.replaceOp(load, rewriter.create<arith::ConstantIntOp>(load.getLoc(), state == set, 1).getResult());
          changed = true;
        });
    if (!changed)
      break;
    function.walk([&](Operation *op) {
      if (!isa<arith::AndIOp, arith::OrIOp, arith::XOrIOp>(op) || !op->getResult(0).getType().isInteger(1))
        return;
      SmallVector<Attribute> operands;
      for (Value operand : op->getOperands()) {
        auto fixed = operand.getDefiningOp<arith::ConstantOp>();
        operands.push_back(fixed ? fixed.getValue() : Attribute());
      }
      SmallVector<OpFoldResult> folded;
      if (failed(op->fold(operands, folded)) || folded.size() != 1)
        return;
      rewriter.setInsertionPoint(op);
      Value value = dyn_cast<Value>(folded.front());
      if (!value)
        value = rewriter.create<arith::ConstantOp>(op->getLoc(), cast<IntegerAttr>(cast<Attribute>(folded.front())));
      rewriter.replaceOp(op, value);
    });
    for (Block &block : function.getBody()) {
      auto branch = dyn_cast<cf::CondBranchOp>(block.getTerminator());
      auto taken = branch ? constant(branch.getCondition()) : std::nullopt;
      if (!taken)
        continue;
      rewriter.setInsertionPoint(branch);
      if (*taken)
        rewriter.replaceOpWithNewOp<cf::BranchOp>(branch, branch.getTrueDest(), branch.getTrueDestOperands());
      else
        rewriter.replaceOpWithNewOp<cf::BranchOp>(branch, branch.getFalseDest(), branch.getFalseDestOperands());
    }
    (void)eraseUnreachableBlocks(rewriter, function->getRegions());
  }
  for (Value flag : flags) {
    if (!llvm::all_of(flag.getUsers(), [&](Operation *user) { return isa<LLVM::StoreOp>(user); }))
      continue;
    for (Operation *user : llvm::make_early_inc_range(flag.getUsers()))
      rewriter.eraseOp(user);
    rewriter.eraseOp(flag.getDefiningOp());
  }
}

// Lower the cleanup plan of one function; false leaves it untouched.
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 99-102.
bool lowerFunction(func::FuncOp function) {
  SmallVector<Entry> entries;
  llvm::DenseMap<int32_t, unsigned> byAction;
  bool supported = true;
  function.walk([&](Operation *op) {
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      if (track.getPerExecution())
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
    }
  });
  if (!supported)
    return false;
  for (auto [index, entry] : llvm::enumerate(entries)) {
    if (entry.op->getParentOp() != function.getOperation() ||
        !byAction.try_emplace(entry.action, index).second)
      return false;
  }
  SmallVector<Part> parts;
  SmallVector<Operation *> transitions;
  if (!collectParts(function, entries, parts, transitions))
    return false;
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
      // A second live instance (defer.md § 13), unless this registration
      // only takes effect where none of its incarnations is live (MD-125).
      if (live.test(index) && !keepsLive(op))
        return false;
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
  for (Part &part : parts) {
    part.flag = builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI1Type(), one);
    storeFlag(builder, loc, part.flag, false);
  }
  for (Operation *op : transitions)
    lowerTransition(op, entries, parts);
  for (auto [point, selected] : llvm::zip(points, plans)) {
    if (selected.empty())
      point->erase();
    else
      runAt(point, selected, parts);
  }
  for (Operation *cancel : cancels) {
    OpBuilder at(cancel);
    auto op = cast<sec::CleanupCancelOp>(cancel);
    storeFlag(at, cancel->getLoc(), entries[byAction.lookup(static_cast<int32_t>(op.getCleanupActionId()))].flag, false);
    cancel->erase();
  }
  for (Entry &entry : entries) {
    OpBuilder at(entry.op);
    Location where = entry.op->getLoc();
    auto track = dyn_cast<sec::CleanupTrackOwnedOp>(entry.op);
    if (track && track.getUnlessActive()) {
      // Register only where no named incarnation is live; a live one of its
      // own stays (destruction.md § 13.3(5)).
      Value held = loadFlag(at, where, entry.flag), other;
      for (int32_t action : *track.getUnlessActive())
        if (auto known = byAction.find(action); known != byAction.end() && entries[known->second].op != entry.op) {
          Value flag = loadFlag(at, where, entries[known->second].flag);
          other = other ? at.create<arith::OrIOp>(where, other, flag).getResult() : flag;
        }
      Value truth = at.create<arith::ConstantIntOp>(where, 1, 1);
      Value fresh = other ? at.create<arith::XOrIOp>(where, other, truth).getResult() : truth;
      at.create<LLVM::StoreOp>(where, at.create<arith::OrIOp>(where, held, fresh), entry.flag);
    } else {
      storeFlag(at, where, entry.flag, true);
    }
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
  SmallVector<Value> flags;
  for (const Entry &entry : entries)
    flags.push_back(entry.flag);
  for (const Part &part : parts)
    flags.push_back(part.flag);
  settleFlags(function, flags);
  return true;
}

struct LowerCleanupsPass : sec::impl::SecLowerCleanupsBase<LowerCleanupsPass> {
  void runOnOperation() override {
    getOperation().walk([](func::FuncOp function) {
      if (function.isExternal())
        return;
      dropIdleCleanup(function);
      (void)lowerFunction(function);
    });
  }
};
} // namespace
