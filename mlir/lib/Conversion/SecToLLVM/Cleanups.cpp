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
// and leaves no runtime state. A registration that may execute again while still
// live, or whose values do not dominate a run point, instead pushes a record
// with its captured addresses on a list in the function's frame; a run point
// drains the list in between the flagged entries, in reverse registration order.
// An owned value such a defer reads is a record as well. A function is left
// untouched for the support gate when a record cannot hold what it captures.
// Rules: rules/memory/destruction.md -- §§ 6-13, 10.1, 11.2, 13.3, 35;
// rules/control-flow/defer.md -- §§ 5-15, 25;
// rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 74, 77, 99-102.
#include "DynamicArrays.h"
#include "OwnedArenas.h"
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
#include "llvm/ADT/DenseSet.h"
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
  // A registration kept as a record, and for any other entry the slot of the
  // newest record at its own registration.
  bool listed = false;
  Value mark;
  bool repeated = false;
  // Which captures every record of a listed defer shares (isShared).
  SmallVector<bool> shared;
  // The record of a listed owner's latest registration, which a cancellation
  // marks as ended, and the cancellations in a listed defer's body with the
  // index of the owner each one ends.
  Value record;
  bool ends = false;
  SmallVector<std::pair<Operation *, unsigned>> ended;
  // The parts that move out of a listed owner; its record holds their flags.
  SmallVector<unsigned> parts;

  // The Places a record holds: a defer's captures or the owned value.
  SmallVector<Value> captures() {
    if (defer)
      return SmallVector<Value>(defer.getCaptures().begin(), defer.getCaptures().end());
    return {tracked};
  }
};

// The entry index of a record whose owner is gone.
constexpr int32_t kEndedRecord = -1;

// The newest record of a function's listed registrations. A record is
// {previous record, entry index, captured addresses}, allocated where the
// registration executes, so it lives until the function returns.
// Rules: rules/control-flow/defer.md -- §§ 6, 13.
struct Records {
  Value head;
  LLVM::LLVMStructType shape;
};

// One path that moves out of an owner (`field#0`, `payload#1.field#2`) and
// the stack slot of its i1 flag: set while the part is gone.
struct Part {
  Value storage;
  std::string path;
  Value flag;
};

// Marks a store that clears a flag because the active variant owns nothing.
constexpr llvm::StringLiteral emptyVariant = "sec.empty_variant";

// Store a constant i1 into a registration flag before the builder's point.
LLVM::StoreOp storeFlag(OpBuilder &builder, Location loc, Value flag, bool value) {
  Value bit = builder.create<arith::ConstantIntOp>(loc, value ? 1 : 0, 1);
  return builder.create<LLVM::StoreOp>(loc, bit, flag);
}

Value loadFlag(OpBuilder &builder, Location loc, Value flag) {
  return builder.create<LLVM::LoadOp>(loc, builder.getI1Type(), flag);
}

// The storage a Place projects from and its path below it in the spelling of
// own.destroy_place's `skipped`; false for a Place through an element, a
// reference or a value. A defer body names what it captured.
bool storedPath(Value place, Value &storage, std::string &path) {
  SmallVector<std::string> steps;
  while (true) {
    if (auto argument = dyn_cast<BlockArgument>(place)) {
      auto defer = dyn_cast_or_null<sec::CleanupDeferRegisterOp>(argument.getOwner()->getParentOp());
      if (!defer || !argument.getOwner()->isEntryBlock())
        return false;
      place = defer.getCaptures()[argument.getArgNumber()];
      continue;
    }
    Operation *definition = place.getDefiningOp();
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

// answerAvailability replaces an availability test, whose proof the verifiers
// have used, by the conjunction of the states it names.
// Rules: rules/memory/ownership.md section 21.3.
void answerAvailability(sec::OwnIsAvailableOp test) {
  OpBuilder builder(test);
  Value answer;
  SmallVector<Value> operands(test.getOperands());
  for (Value operand : operands)
    if (operand.getType().isInteger(1))
      answer = answer ? builder.create<arith::AndIOp>(test.getLoc(), answer, operand).getResult() : operand;
  test.getResult().replaceAllUsesWith(answer);
  test.erase();
  for (Value place = operands.back(); isa<sec::PlaceType>(place.getType());) {
    Operation *definer = place.getDefiningOp();
    if (!definer || !definer->use_empty())
      return;
    Value base = definer->getNumOperands() == 1 ? definer->getOperand(0) : Value();
    definer->erase();
    if (!base)
      return;
    place = base;
  }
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

// Whether a block may execute again within one invocation.
bool repeats(Block *block) {
  llvm::SmallPtrSet<Block *, 16> seen;
  SmallVector<Block *> work(block->succ_begin(), block->succ_end());
  while (!work.empty()) {
    Block *next = work.pop_back_val();
    if (next == block)
      return true;
    if (seen.insert(next).second)
      work.append(next->succ_begin(), next->succ_end());
  }
  return false;
}

// Whether a defer body validates the epoch of a reference it reads.
bool readsEpoch(sec::CleanupDeferRegisterOp defer) {
  return defer.getBody().walk([](sec::RefIsValidOp) { return WalkResult::interrupt(); }).wasInterrupted();
}

// The operation a captured Place starts from.
Operation *capturedRoot(Value place) {
  while (Operation *definition = place.getDefiningOp()) {
    if (!isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(definition))
      return definition;
    place = definition->getOperand(0);
  }
  return nullptr;
}

// A capture every record shares: a value of the invocation, such as its
// allocation context, that reaches every run point, or a Place of such a value
// or storage, which is formed again there.
bool isShared(Value capture, ArrayRef<Operation *> points, DominanceInfo &dominance) {
  if (isa<sec::PlaceType>(capture.getType())) {
    Value place = capture;
    while (auto field = place.getDefiningOp<sec::PlaceFieldOp>())
      place = field.getBase();
    if (!isa_and_nonnull<sec::PlaceStorageOp, sec::PlaceValueOp>(place.getDefiningOp()))
      return false;
    capture = place.getDefiningOp()->getOperand(0);
  }
  return !repeats(capture.getParentBlock()) &&
         llvm::all_of(points, [&](Operation *point) { return dominance.dominates(capture, point); });
}

// Whether the Place starts at a root a record can address.
bool isRecordable(Value place) {
  return isa<sec::PlaceType>(place.getType()) && capturedRoot(place);
}

// Classify what a listed registration captures; false when it cannot be read
// back from a record, or when an owner may end before the function does.
// Rules: rules/control-flow/defer.md -- §§ 8, 10, 13.
bool canList(func::FuncOp function, Entry &entry, ArrayRef<Operation *> points, ArrayRef<Operation *> transitions, DominanceInfo &dominance) {
  if (entry.defer)
    return llvm::all_of(entry.defer.getCaptures(), [&](Value capture) {
      entry.shared.push_back(isShared(capture, points, dominance));
      return entry.shared.back() || isRecordable(capture);
    });
  entry.shared.push_back(false);
  auto track = cast<sec::CleanupTrackOwnedOp>(entry.op);
  if (track.getUnlessActive() || llvm::any_of(points, [&](Operation *point) { return isa<sec::CleanupRunScopeOp>(point) && runs(point, entry); }))
    return false;
  // A cancellation ends the instance registered last, so it must follow it.
  bool follows = true;
  function.walk([&](sec::CleanupCancelOp cancel) {
    if (static_cast<int32_t>(cancel.getCleanupActionId()) != entry.action)
      return;
    entry.ends = true;
    Operation *at = isa<sec::CleanupDeferRegisterOp>(cancel->getParentOp()) ? cancel->getParentOp() : cancel.getOperation();
    follows = follows && dominance.dominates(entry.op, at);
  });
  if (!follows)
    return false;
  if (!isa<sec::PlaceType>(entry.tracked.getType()))
    return true;
  Value storage;
  std::string path;
  if (!isRecordable(entry.tracked) || !storedPath(entry.tracked, storage, path))
    return false;
  // A replacement keeps the registration (destruction.md § 13.2(5)); a part
  // that moves out has a flag of its own in the record (§ 10.1).
  return llvm::all_of(transitions, [&](Operation *op) {
    Value root;
    std::string part;
    if (isa<sec::OwnDiscardOp>(op) || !storedPath(op->getOperand(0), root, part) || root != storage)
      return true;
    if (below(part, path) && !dominance.dominates(entry.op, op))
      return false;
    if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
      return below(part, path) && !(destroy.getIfOwned() && entry.ends);
    if (isa<sec::OwnMoveFromPlaceOp>(op))
      return true;
    auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op);
    return isa<sec::OwnInitializePlaceOp>(op) ||
           (replace && !(replace.getIfOwned() && entry.ends) && replace.getOldCleanupActionId() == replace.getNewCleanupActionId());
  });
}

// A reference into an Arena is {address, domain, epoch}: give the holder this
// execution read a frame slot of its own, so that a record can address it.
// Rules: rules/control-flow/defer.md -- §§ 9, 13; rules/memory/layout.md -- § 22(6).
Value holderSlot(OpBuilder &builder, sec::PlaceValueOp root) {
  Location loc = root.getLoc();
  Type held = root.getValue().getType();
  OperationState state(loc, sec::StorageDeclareOp::getOperationName());
  state.addTypes(sec::StorageType::get(builder.getContext(), held));
  state.addAttribute("sec.storage_id", builder.getI32IntegerAttr(static_cast<int32_t>(root.getStorageIdentity())));
  state.addAttribute("sec.source_name", builder.getStringAttr(""));
  state.addAttribute("sec.synthesized", builder.getBoolAttr(true));
  state.addAttribute("sec.storage_class", builder.getStringAttr("local-automatic"));
  state.addAttribute("sec.mutable", builder.getBoolAttr(false));
  state.addAttribute(sec::kFrameInstanceAttr, builder.getUnitAttr());
  Value storage = builder.create(state)->getResult(0);
  builder.create<sec::StorageInitOp>(loc, storage, root.getValue());
  return builder.create<sec::PlaceStorageOp>(loc, root.getResult().getType(), root.getPlaceRootId(), root.getStorageIdentity(), "ordinary", storage);
}

// Push the record of one listed registration. What the body reads must be the
// instance of this execution, so a repeated root gets a slot of its own.
// Rules: rules/control-flow/defer.md -- §§ 8, 9, 13.
void pushRecord(Entry &entry, unsigned index, ArrayRef<Entry> entries, ArrayRef<Part> parts, const Records &records) {
  OpBuilder builder(entry.op);
  Location loc = entry.op->getLoc();
  auto pointer = LLVM::LLVMPointerType::get(builder.getContext());
  Value one = builder.create<LLVM::ConstantOp>(loc, builder.getI64Type(), 1);
  Value record = builder.create<LLVM::AllocaOp>(loc, pointer, records.shape, one);
  entry.record = record;
  auto store = [&](Value value, ArrayRef<LLVM::GEPArg> path) {
    builder.create<LLVM::StoreOp>(loc, value, builder.create<LLVM::GEPOp>(loc, pointer, records.shape, record, path));
  };
  store(builder.create<LLVM::LoadOp>(loc, pointer, records.head), {0, 0});
  store(builder.create<LLVM::ConstantOp>(loc, builder.getI32Type(), static_cast<int32_t>(index)), {0, 1});
  // An owned value lives in its record's slot from here on.
  if (!entry.defer && !isa<sec::PlaceType>(entry.tracked.getType()))
    entry.tracked = builder.create<sec::PlaceValueOp>(
        loc, sec::PlaceType::get(builder.getContext(), entry.tracked.getType(), builder.getStringAttr("ro")), static_cast<uint32_t>(entry.action),
        static_cast<uint32_t>(entry.action), "ordinary", entry.tracked);
  int32_t slot = 0;
  for (auto [capture, shared] : llvm::zip(entry.captures(), entry.shared)) {
    if (shared)
      continue;
    Operation *root = capturedRoot(capture);
    if (auto storage = dyn_cast<sec::PlaceStorageOp>(root)) {
      Operation *declaration = storage.getStorage().getDefiningOp();
      if (declaration && repeats(declaration->getBlock()))
        declaration->setAttr(sec::kFrameInstanceAttr, builder.getUnitAttr());
    } else if (isa<sec::PlaceValueOp>(root) && repeats(root->getOperand(0).getParentBlock())) {
      root->setAttr(sec::kFrameInstanceAttr, builder.getUnitAttr());
    }
    if (auto held = dyn_cast<sec::PlaceValueOp>(root); held && root == capture.getDefiningOp() && sec::isEpochReferenceType(held.getValue().getType()) &&
                                                       entry.defer && readsEpoch(entry.defer))
      capture = holderSlot(builder, held);
    store(builder.create<sec::LoweredTypedAddressOp>(loc, pointer, capture), {0, 2, slot++});
  }
  for (auto &[cancel, owner] : entry.ended)
    store(entries[owner].record, {0, 2, slot++});
  for (unsigned part : entry.parts)
    store(parts[part].flag, {0, 2, slot++});
  builder.create<LLVM::StoreOp>(loc, record, records.head);
}

// The registration a cancellation or restoration names.
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38, 40.
int32_t actionOf(Operation *op) {
  if (auto restore = dyn_cast<sec::CleanupRestoreOp>(op))
    return static_cast<int32_t>(restore.getCleanupActionId());
  return static_cast<int32_t>(cast<sec::CleanupCancelOp>(op).getCleanupActionId());
}

// Mark a record so that nothing runs for it, or so that `kind` runs again.
// Rules: rules/memory/destruction.md -- §§ 7, 12.
void endRecord(OpBuilder &builder, Location loc, Value record, const Records &records, int32_t kind = kEndedRecord) {
  Value index = builder.create<LLVM::GEPOp>(loc, LLVM::LLVMPointerType::get(builder.getContext()), records.shape, record, ArrayRef<LLVM::GEPArg>{0, 1});
  builder.create<LLVM::StoreOp>(loc, builder.create<LLVM::ConstantOp>(loc, builder.getI32Type(), kind), index);
}

// Clone a defer body before `next`, reading its captures through `captured`;
// returns its first block. The body continues in `after`. `ended` are the
// records of the owners the body ends.
Block *cloneBody(OpBuilder &builder, Entry &entry, Block *next, Block *after, ArrayRef<Value> captured, ArrayRef<Value> ended, const Records &records) {
  Region &source = entry.defer.getBody();
  IRMapping mapping;
  for (auto [argument, capture] : llvm::zip(source.front().getArguments(), captured))
    mapping.map(argument, capture);
  source.cloneInto(next->getParent(), Region::iterator(next), mapping);
  // The body's own flags need one slot per function, not one per run.
  Block &frame = next->getParent()->front();
  for (Operation &op : llvm::make_early_inc_range(*mapping.lookup(&source.front())))
    if (auto slot = dyn_cast<LLVM::AllocaOp>(op))
      if (Operation *size = slot.getArraySize().getDefiningOp(); size && size->hasTrait<OpTrait::ConstantLike>()) {
        OpBuilder top(&frame, frame.begin());
        Value single = top.clone(*size)->getResult(0);
        slot.getArraySizeMutable().assign(single);
        slot->moveAfter(single.getDefiningOp());
      }
  for (Block &block : source)
    if (auto yield = dyn_cast<sec::CleanupDeferYieldOp>(block.getTerminator())) {
      Operation *cloned = mapping.lookup(yield.getOperation());
      builder.setInsertionPoint(cloned);
      if (entry.flag)
        storeFlag(builder, cloned->getLoc(), entry.flag, false);
      builder.create<cf::BranchOp>(cloned->getLoc(), after);
      cloned->erase();
    }
  for (auto [cancel, record] : llvm::zip(entry.ended, ended)) {
    Operation *cloned = mapping.lookup(cancel.first);
    builder.setInsertionPoint(cloned);
    endRecord(builder, cloned->getLoc(), record, records, isa<sec::CleanupRestoreOp>(cloned) ? static_cast<int32_t>(cancel.second) : kEndedRecord);
    cloned->erase();
  }
  return mapping.lookup(&source.front());
}

// Run the records newer than `until` (all of them when it is null), newest
// first, from the end of current; continues in next. A record leaves the list
// before its body runs.
// Rules: rules/control-flow/defer.md -- §§ 6-7, 13.
void drain(OpBuilder &builder, Block *current, Block *next, MutableArrayRef<Entry *> listed, ArrayRef<unsigned> indices,
           ArrayRef<Part> parts, const Records &records, Value until, Location loc) {
  auto pointer = LLVM::LLVMPointerType::get(builder.getContext());
  Block *head = builder.createBlock(next), *open = builder.createBlock(next);
  builder.setInsertionPointToEnd(current);
  Value bound = until ? builder.create<LLVM::LoadOp>(loc, pointer, until).getResult() : builder.create<LLVM::ZeroOp>(loc, pointer).getResult();
  builder.create<cf::BranchOp>(loc, head);
  builder.setInsertionPointToEnd(head);
  Value record = builder.create<LLVM::LoadOp>(loc, pointer, records.head);
  Value done = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, record, bound);
  builder.create<cf::CondBranchOp>(loc, done, next, ValueRange{}, open, ValueRange{});
  builder.setInsertionPointToEnd(open);
  auto load = [&](Type type, ArrayRef<LLVM::GEPArg> path) -> Value {
    return builder.create<LLVM::LoadOp>(loc, type, builder.create<LLVM::GEPOp>(loc, pointer, records.shape, record, path));
  };
  builder.create<LLVM::StoreOp>(loc, load(pointer, {0, 0}), records.head);
  Value kind = load(builder.getI32Type(), {0, 1});
  for (auto [position, entry] : llvm::enumerate(listed)) {
    Block *read = builder.createBlock(next);
    SmallVector<Value> captured;
    int32_t slot = 0;
    for (auto [capture, shared] : llvm::zip(entry->captures(), entry->shared)) {
      if (shared) {
        captured.push_back(isa<sec::PlaceType>(capture.getType()) ? formAgain(builder, capture) : capture);
        continue;
      }
      auto place = cast<sec::PlaceType>(capture.getType());
      if (!entry->defer)
        place = sec::PlaceType::get(builder.getContext(), place.getElementType(), builder.getStringAttr("rw"));
      captured.push_back(builder.create<sec::LoweredTypedAddressOp>(loc, place, load(pointer, {0, 2, slot++})));
    }
    if (entry->defer) {
      SmallVector<Value> ended;
      for (size_t owner = 0; owner < entry->ended.size(); ++owner)
        ended.push_back(load(pointer, {0, 2, slot++}));
      Block *body = cloneBody(builder, *entry, next, head, captured, ended, records);
      builder.setInsertionPointToEnd(read);
      builder.create<cf::BranchOp>(loc, body);
    } else {
      SmallVector<Part> held;
      for (unsigned part : entry->parts)
        held.push_back({parts[part].storage, parts[part].path, load(pointer, {0, 2, slot++})});
      Value storage;
      std::string path;
      Block *end = read;
      if (held.empty())
        builder.create<sec::OwnDestroyPlaceOp>(loc, captured.front(), entry->plan, "function-exit", ArrayAttr(), false);
      else if (storedPath(entry->tracked, storage, path))
        end = PartialDestroyer(builder, loc, held, "function-exit").destroy(read, next, storage, captured.front(), entry->plan, path);
      builder.setInsertionPointToEnd(end);
      builder.create<cf::BranchOp>(loc, head);
    }
    builder.setInsertionPointToEnd(open);
    bool last = position + 1 == listed.size();
    if (last && llvm::none_of(listed, [](Entry *owner) { return owner->ends; })) {
      builder.create<cf::BranchOp>(loc, read);
      break;
    }
    // A record whose owner is gone matches no entry.
    Block *other = last ? head : builder.createBlock(next);
    builder.setInsertionPointToEnd(open);
    Value matches = builder.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::eq, kind, builder.create<LLVM::ConstantOp>(loc, builder.getI32Type(), static_cast<int32_t>(indices[position])));
    builder.create<cf::CondBranchOp>(loc, matches, read, ValueRange{}, other, ValueRange{});
    if (last)
      break;
    open = other;
    builder.setInsertionPointToEnd(open);
  }
}

// Emit one entry at the end of current, continuing in next: test the flag,
// run the defer body or destroy the owned value, clear the flag.
// Rules: rules/memory/destruction.md -- §§ 6, 9; rules/control-flow/defer.md -- §§ 6-7.
void emitEntry(OpBuilder &builder, Block *current, Block *next, Entry &entry,
               ArrayRef<Part> parts, bool scopeExit, Location loc, const Records &records) {
  Block *body;
  if (entry.defer) {
    SmallVector<Value> captured(entry.defer.getCaptures().begin(), entry.defer.getCaptures().end());
    body = cloneBody(builder, entry, next, next, captured, {}, records);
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
// Records registered after a flagged entry run before it.
void runAt(Operation *point, ArrayRef<Entry *> selected, ArrayRef<Part> parts, ArrayRef<Entry> entries, const Records &records) {
  Block *current = point->getBlock();
  Block *rest = current->splitBlock(point);
  Location loc = point->getLoc();
  bool scopeExit = isa<sec::CleanupRunScopeOp>(point);
  OpBuilder builder(point->getContext());
  SmallVector<Entry *> listed;
  SmallVector<unsigned> indices;
  for (Entry *entry : selected)
    if (entry->listed) {
      listed.push_back(entry);
      indices.push_back(entry - entries.data());
    }
  auto drainTo = [&](Block *from, Value until) {
    Block *next = builder.createBlock(rest);
    drain(builder, from, next, listed, indices, parts, records, until, loc);
    return next;
  };
  for (Entry *entry : selected) {
    if (entry->listed)
      continue;
    if (llvm::any_of(listed, [&](Entry *other) { return entry->mark && (entry->repeated || other->ordinal > entry->ordinal); })) {
      // Only an active registration has a mark to stop at.
      Block *newer = builder.createBlock(rest), *own = builder.createBlock(rest);
      builder.setInsertionPointToEnd(current);
      builder.create<cf::CondBranchOp>(loc, loadFlag(builder, loc, entry->flag), newer, ValueRange{}, own, ValueRange{});
      Block *drained = builder.createBlock(own);
      drain(builder, newer, drained, listed, indices, parts, records, entry->mark, loc);
      builder.setInsertionPointToEnd(drained);
      builder.create<cf::BranchOp>(loc, own);
      current = own;
    }
    Block *next = builder.createBlock(rest);
    emitEntry(builder, current, next, *entry, parts, scopeExit, loc, records);
    current = next;
  }
  if (!listed.empty())
    current = drainTo(current, Value());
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
                  SmallVector<Operation *> &transitions, bool deferBody) {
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
    if (!storedPath(op->getOperand(0), storage, path) ||
        llvm::none_of(owners, [&](const auto &owner) { return owner.first == storage && within(path, owner.second); })) {
      // The function around a defer body settles what the body captured.
      Value root = op->getOperand(0);
      while (auto field = root.getDefiningOp<sec::PlaceFieldOp>())
        root = field.getBase();
      if (conditional && !(deferBody && isa<BlockArgument>(root)))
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
        // Nothing ends a listed owner before its record (canList).
        Value flag = entry.listed ? builder.create<arith::ConstantIntOp>(loc, 1, 1).getResult() : loadFlag(builder, loc, entry.flag);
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
// state that differs between the paths reaching a use keeps its flag; those
// flags are the result. The stores of clearEmptyVariants count only when
// byVariant is set, which ends their marking.
// Rules: rules/memory/destruction.md -- §§ 11.1-11.2.
llvm::DenseSet<Value> settleFlags(func::FuncOp function, ArrayRef<Value> flags, bool byVariant = false) {
  enum : uint8_t { cleared = 1, set = 2 };
  unsigned count = flags.size();
  llvm::DenseMap<Value, unsigned> indexOf;
  for (auto [index, flag] : llvm::enumerate(flags)) {
    indexOf[flag] = index;
    if (byVariant)
      for (Operation *user : flag.getUsers())
        user->removeAttr(emptyVariant);
  }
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
        if (store->hasAttr(emptyVariant))
          continue;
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
  llvm::DenseSet<Value> kept;
  for (Value flag : flags) {
    if (!llvm::all_of(flag.getUsers(), [&](Operation *user) { return isa<LLVM::StoreOp>(user); })) {
      kept.insert(flag);
      continue;
    }
    for (Operation *user : llvm::make_early_inc_range(flag.getUsers()))
      rewriter.eraseOp(user);
    rewriter.eraseOp(flag.getDefiningOp());
  }
  return kept;
}

// Clear the flag of an owned union or Result value where only variants with
// nothing to destroy can be active. The value never changes, so its own tag
// decides there, and the paths of a match that moves every other payload agree.
// The stores are marked, for settleFlags to use only on flags that stay without
// them: clearing a flag that is set everywhere would make its paths disagree.
// Rules: rules/memory/destruction.md -- §§ 10.1, 11.1(3), 11.2(4).
void clearEmptyVariants(func::FuncOp function, ArrayRef<Entry> entries) {
  DominanceInfo dominance(function);
  auto table = function->getParentOfType<ModuleOp>()->getAttrOfType<ArrayAttr>("sec.destruction_plans");
  for (const Entry &entry : entries) {
    if (entry.defer || entry.listed || !table)
      continue;
    Value value = entry.tracked;
    Type shape = value.getType();
    while (auto named = dyn_cast<sec::NamedType>(shape))
      shape = named.getBase();
    auto sum = dyn_cast<sec::UnionType>(shape);
    unsigned count = sum ? sum.getVariants().size() : isa<sec::ResultType>(shape) ? 2 : 0;
    if (count == 0 || count > 64)
      continue;
    uint64_t every = count == 64 ? ~uint64_t(0) : (uint64_t(1) << count) - 1, destroyed = 0;
    for (Attribute attribute : table) {
      auto plan = cast<DictionaryAttr>(attribute);
      if (plan.getAs<StringAttr>("id").getValue() != entry.plan)
        continue;
      auto custom = plan.getAs<BoolAttr>("custom_free");
      auto variants = plan.getAs<ArrayAttr>("variants");
      if ((custom && custom.getValue()) || !variants)
        destroyed = every;
      else
        for (Attribute variant : variants)
          destroyed |= uint64_t(1) << cast<DictionaryAttr>(variant).getAs<IntegerAttr>("variant").getInt();
    }
    if (destroyed == 0 || destroyed == every)
      continue;
    // The variants that may be active where a block starts.
    llvm::DenseMap<Block *, uint64_t> in;
    Block *start = entry.op->getBlock();
    in[start] = every;
    SmallVector<Block *> work{start};
    while (!work.empty()) {
      Block *block = work.pop_back_val();
      uint64_t possible = block == start ? every : in[block];
      auto branch = dyn_cast<cf::CondBranchOp>(block->getTerminator());
      uint64_t taken = every;
      if (branch)
        if (auto test = branch.getCondition().getDefiningOp<sec::UnionIsVariantOp>(); test && test.getValue() == value)
          taken = uint64_t(1) << test.getVariant();
        else if (auto test = branch.getCondition().getDefiningOp<sec::ResultIsErrOp>(); test && test.getValue() == value)
          taken = uint64_t(1) << 1;
      for (auto [index, successor] : llvm::enumerate(block->getSuccessors())) {
        uint64_t next = taken == every ? possible : possible & (index == 0 ? taken : ~taken);
        auto [known, fresh] = in.try_emplace(successor, next);
        if (!fresh && (known->second | next) == known->second)
          continue;
        known->second |= next;
        work.push_back(successor);
      }
    }
    // One store where the tag has just decided covers every block after it.
    for (auto [block, possible] : in)
      if (block != start && (possible & destroyed) == 0 && dominance.dominates(start, block) &&
          llvm::any_of(block->getPredecessors(), [&](Block *before) {
            return before == start || !in.contains(before) || (in.lookup(before) & destroyed) != 0;
          })) {
        OpBuilder at(block, block->begin());
        storeFlag(at, entry.op->getLoc(), entry.flag, false)->setAttr(emptyVariant, at.getUnitAttr());
      }
  }
}

// Lower the cleanup plan of one function; false leaves it untouched. A defer
// body stands in as a function of its own (lowerDeferBodies); it may end
// owners of the function around it, which stay for that function's own plan.
// Under a forbidding policy, ownership state that stays is an error, reported
// through forbidden.
// Rules: rules/mlir/packages/sec-mlir-dialect_package17.md -- §§ 38-44, 99-102.
bool lowerFunction(func::FuncOp function, bool *forbidden, bool deferBody = false) {
  SmallVector<Entry, 0> entries;
  llvm::DenseMap<int32_t, unsigned> byAction;
  bool supported = true;
  function.walk([&](Operation *op) {
    if (auto track = dyn_cast<sec::CleanupTrackOwnedOp>(op)) {
      entries.push_back({op, {}, track.getTracked(), track.getDestructionPlan(),
                         static_cast<int32_t>(track.getCleanupActionId()),
                         static_cast<int32_t>(track.getCleanupScopeId()),
                         static_cast<int32_t>(track.getCleanupRegistrationOrdinal()), Value()});
      entries.back().listed = track.getPerExecution();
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
  if (!collectParts(function, entries, parts, transitions, deferBody))
    return false;
  // `deferredCancels` are the cancellations and restorations in defer bodies.
  SmallVector<Operation *> cancels, deferredCancels, points;
  bool foreign = false;
  function.walk([&](Operation *op) {
    if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      bool deferred = isa<sec::CleanupDeferRegisterOp>(op->getParentOp());
      if (deferBody && !byAction.count(static_cast<int32_t>(cancel.getCleanupActionId())))
        return;
      if ((!deferred && op->getParentOp() != function.getOperation()) || !byAction.count(static_cast<int32_t>(cancel.getCleanupActionId())))
        foreign = true;
      (deferred ? deferredCancels : cancels).push_back(op);
    } else if (auto restore = dyn_cast<sec::CleanupRestoreOp>(op)) {
      if (deferBody)
        return;
      if (!byAction.count(static_cast<int32_t>(restore.getCleanupActionId())))
        foreign = true;
      deferredCancels.push_back(op);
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
        entries[index].listed = true;
      live.set(index);
      // The run point reaches an owner this defer gives a value again.
      if (auto defer = dyn_cast<sec::CleanupDeferRegisterOp>(op); defer && !deferBody)
        defer.getBody().walk([&](sec::CleanupRestoreOp restore) {
          if (auto owner = byAction.find(static_cast<int32_t>(restore.getCleanupActionId())); owner != byAction.end())
            live.set(owner->second);
        });
    } else if (auto cancel = dyn_cast<sec::CleanupCancelOp>(op)) {
      if (auto ended = byAction.find(static_cast<int32_t>(cancel.getCleanupActionId())); ended != byAction.end())
        live.reset(ended->second);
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
          entries[index].listed = true;
      selected.push_back(&entries[index]);
    }
    llvm::sort(selected, [](Entry *left, Entry *right) { return left->ordinal > right->ordinal; });
    plans.push_back(std::move(selected));
  }

  // A defer that ends a listed owner has to find that owner's record.
  for (Operation *cancel : deferredCancels) {
    unsigned owner = byAction.lookup(actionOf(cancel));
    if (!entries[owner].listed)
      continue;
    Entry *defer = llvm::find_if(entries, [&](const Entry &entry) { return entry.op == cancel->getParentOp(); });
    if (defer == entries.end() || entries[owner].defer)
      return false;
    defer->listed = true;
    defer->ended.emplace_back(cancel, owner);
  }
  // A defer body ends parts of an owner through flags of the function's frame;
  // a listed owner has flags for each instance instead, which it cannot name.
  SmallVector<Operation *> outer;
  for (Operation *op : transitions) {
    if (op->getParentOp() == function.getOperation()) {
      outer.push_back(op);
      continue;
    }
    Value storage;
    std::string path;
    if (!storedPath(op->getOperand(0), storage, path))
      return false;
    auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op);
    auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op);
    bool conditional = (destroy && destroy.getIfOwned()) || (replace && replace.getIfOwned());
    bool flagged = llvm::any_of(parts, [&](const Part &part) { return part.storage == storage; });
    for (const Entry &entry : entries) {
      Value root;
      std::string base;
      if (entry.listed && entry.tracked && isa<sec::PlaceType>(entry.tracked.getType()) && storedPath(entry.tracked, root, base) &&
          root == storage && (conditional || flagged))
        return false;
    }
  }
  size_t captures = 0;
  bool recorded = false;
  for (Entry &entry : entries) {
    if (!entry.listed)
      continue;
    // Only the exits that run this entry read what it captured.
    SmallVector<Operation *> reached;
    for (auto [point, selected] : llvm::zip(points, plans))
      if (llvm::is_contained(selected, &entry))
        reached.push_back(point);
    if (!canList(function, entry, reached, outer, dominance))
      return false;
    recorded = true;
    Value storage;
    std::string path;
    if (!entry.defer && isa<sec::PlaceType>(entry.tracked.getType()) && storedPath(entry.tracked, storage, path))
      for (auto [index, part] : llvm::enumerate(parts))
        if (part.storage == storage && below(part.path, path))
          entry.parts.push_back(index);
    captures = std::max(captures, entry.captures().size() + entry.ended.size() + entry.parts.size());
  }

  Block &first = function.getBody().front();
  OpBuilder builder(&first, first.begin());
  Location loc = function.getLoc();
  auto pointer = LLVM::LLVMPointerType::get(function.getContext());
  Value one = builder.create<LLVM::ConstantOp>(loc, builder.getI64Type(), 1);
  Records records;
  if (recorded) {
    records.shape = LLVM::LLVMStructType::getLiteral(
        function.getContext(), {pointer, builder.getI32Type(), LLVM::LLVMArrayType::get(pointer, captures)});
    records.head = builder.create<LLVM::AllocaOp>(loc, pointer, pointer, one);
    builder.create<LLVM::StoreOp>(loc, builder.create<LLVM::ZeroOp>(loc, pointer), records.head);
    for (Entry &entry : entries)
      if (!entry.listed) {
        entry.repeated = repeats(entry.op->getBlock());
        entry.mark = builder.create<LLVM::AllocaOp>(loc, pointer, pointer, one);
      }
  }
  // Under the policy an owner whose state the paths disagree on is an error;
  // the flag of a defer says only that its statement ran, and a record only
  // which registrations a loop made (destruction.md § 11.2(3)-(5)).
  SmallVector<std::pair<Value, Location>> owned;
  for (Entry &entry : entries) {
    if (entry.listed)
      continue;
    entry.flag = builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI1Type(), one);
    storeFlag(builder, loc, entry.flag, false);
    if (!entry.defer)
      owned.emplace_back(entry.flag, entry.op->getLoc());
  }
  // The parts of a listed owner get flags with each instance of its storage.
  for (Entry &entry : entries)
    for (unsigned part : entry.parts) {
      OpBuilder at(entry.op);
      at.setInsertionPointAfterValue(parts[part].storage);
      Value single = at.create<LLVM::ConstantOp>(entry.op->getLoc(), at.getI64Type(), 1);
      parts[part].flag = at.create<LLVM::AllocaOp>(entry.op->getLoc(), pointer, at.getI1Type(), single);
      storeFlag(at, entry.op->getLoc(), parts[part].flag, false);
    }
  SmallVector<Value> partFlags;
  for (Part &part : parts) {
    if (part.flag)
      continue;
    part.flag = builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI1Type(), one);
    storeFlag(builder, loc, part.flag, false);
    partFlags.push_back(part.flag);
    owned.emplace_back(part.flag, part.storage.getLoc());
  }
  clearEmptyVariants(function, entries);
  for (Operation *op : transitions)
    lowerTransition(op, entries, parts);
  for (auto [index, entry] : llvm::enumerate(entries))
    if (entry.listed)
      pushRecord(entry, index, entries, parts, records);
  auto lowerCancels = [&](ArrayRef<Operation *> ended) {
    for (Operation *cancel : ended) {
      OpBuilder at(cancel);
      Entry &entry = entries[byAction.lookup(actionOf(cancel))];
      bool deferred = isa<sec::CleanupDeferRegisterOp>(cancel->getParentOp());
      if (entry.listed && deferred)
        continue; // cloneBody ends the record of the instance it captured.
      if (entry.listed)
        endRecord(at, cancel->getLoc(), entry.record, records);
      else
        storeFlag(at, cancel->getLoc(), entry.flag, isa<sec::CleanupRestoreOp>(cancel));
      cancel->erase();
    }
  };
  // An owner a defer body ends is gone before the run point reaches it.
  lowerCancels(deferredCancels);
  for (auto [point, selected] : llvm::zip(points, plans)) {
    if (selected.empty())
      point->erase();
    else
      runAt(point, selected, parts, entries, records);
  }
  lowerCancels(cancels);
  for (Entry &entry : entries) {
    OpBuilder at(entry.op);
    Location where = entry.op->getLoc();
    if (entry.listed) {
      SmallVector<Value> captured = entry.defer ? entry.captures() : SmallVector<Value>();
      entry.op->erase();
      // A holder the record keeps in a slot of its own leaves no other use.
      for (Value capture : captured)
        if (auto root = capture.getDefiningOp<sec::PlaceValueOp>(); root && root->use_empty())
          root->erase();
      continue;
    }
    auto track = dyn_cast<sec::CleanupTrackOwnedOp>(entry.op);
    if (entry.mark) {
      // An incarnation that stays keeps its place among the records.
      Value newest = at.create<LLVM::LoadOp>(where, pointer, records.head);
      if (track && track.getUnlessActive())
        newest = at.create<arith::SelectOp>(where, loadFlag(at, where, entry.flag), at.create<LLVM::LoadOp>(where, pointer, entry.mark), newest);
      at.create<LLVM::StoreOp>(where, newest, entry.mark);
    }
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
    if (entry.flag)
      flags.push_back(entry.flag);
  flags.append(partFlags);
  llvm::DenseSet<Value> kept = settleFlags(function, flags);
  if (!kept.empty()) {
    llvm::erase_if(flags, [&](Value flag) { return !kept.contains(flag); });
    kept = settleFlags(function, flags, true);
  }
  if (forbidden)
    for (const auto &[flag, where] : owned)
      if (kept.contains(flag)) {
        emitError(where) << "whether this value is still owned is decided only at run time, which the ownership bookkeeping policy forbids";
        *forbidden = true;
      }
  return true;
}

// Lower the registrations inside each defer body first: its owned locals live
// and end with one run of the body.
// Rules: rules/control-flow/defer.md -- §§ 5-7; rules/memory/destruction.md -- §§ 6, 11.2.
void lowerDeferBodies(func::FuncOp function, bool *forbidden) {
  SmallVector<sec::CleanupDeferRegisterOp> defers;
  function.walk([&](sec::CleanupDeferRegisterOp defer) {
    bool registers = false;
    defer.getBody().walk([&](Operation *op) { registers = registers || isa<sec::CleanupTrackOwnedOp>(op); });
    if (registers)
      defers.push_back(defer);
  });
  for (sec::CleanupDeferRegisterOp defer : defers) {
    OpBuilder builder(function);
    auto type = builder.getFunctionType(defer.getBody().front().getArgumentTypes(), {});
    auto body = builder.create<func::FuncOp>(defer.getLoc(), "sec_defer_body", type);
    body.getBody().takeBody(defer.getBody());
    (void)lowerFunction(body, forbidden, true);
    defer.getBody().takeBody(body.getBody());
    body.erase();
  }
}

struct LowerCleanupsPass : sec::impl::SecLowerCleanupsBase<LowerCleanupsPass> {
  void runOnOperation() override {
    getOperation().walk([](sec::OwnIsAvailableOp test) { answerAvailability(test); });
    bool violated = false;
    auto policy = getOperation()->getAttrOfType<StringAttr>("sec.ownership_bookkeeping");
    bool *forbidden = policy && policy.getValue() == "forbidden" ? &violated : nullptr;
    getOperation().walk([&](func::FuncOp function) {
      if (function.isExternal())
        return;
      dropIdleCleanup(function);
      lowerDeferBodies(function, forbidden);
      (void)lowerFunction(function, forbidden);
    });
    if (violated)
      signalPassFailure();
  }
};
} // namespace
