// Atomic objects become their element in the same storage. The pass runs as
// the first one that changes types, after every Sec verifier has seen
// !sec.atomic: a slot, field or static of Atomic[T] is then a slot, field or
// static of T, and each access is one sec.lowered.atomic at its address. An
// access never becomes an ordinary load or store.
//
// Rules:
//   - rules/concurrency/atomics.md — §§ 7(5), 17, 32, 47
//   - rules/memory/layout.md — § 47.6
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 16

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/AttrTypeSubElements.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERATOMICS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

bool holdsAtomic(Type type) {
  bool found = false;
  type.walk([&](Type nested) { found = found || isa<sec::AtomicType>(nested); });
  return found;
}

// A reference is its address already; a Place gets one.
Value addressOf(OpBuilder &builder, Location loc, Value object) {
  if (!isa<sec::PlaceType>(object.getType()))
    return object;
  return builder.create<sec::LoweredTypedAddressOp>(loc, LLVM::LLVMPointerType::get(builder.getContext()), object);
}

// The result union is built from the value and the flag of the one exchange,
// never from a second load (atomics.md § 47(6)).
void lowerCompareExchange(sec::AtomicCompareExchangeOp op) {
  OpBuilder builder(op);
  Location loc = op.getLoc();
  auto exchange = builder.create<sec::LoweredAtomicOp>(
      loc, TypeRange{op.getExpected().getType(), builder.getI1Type()}, addressOf(builder, loc, op.getObject()),
      ValueRange{op.getExpected(), op.getDesired()}, "CompareExchange", op.getSuccessOrder(), op.getFailureOrderAttr());
  Type type = op.getResult().getType();
  Block *head = op->getBlock();
  Block *rest = head->splitBlock(op);
  Value result = rest->addArgument(type, loc);
  auto outcome = [&](uint32_t variant, ValueRange payload) {
    Block *block = builder.createBlock(rest);
    SmallVector<Attribute> actions(payload.size(), builder.getStringAttr("copy-trivial"));
    Value value = builder.create<sec::UnionConstructOp>(loc, type, variant, builder.getArrayAttr(actions),
                                                        builder.getArrayAttr({}), payload);
    builder.create<cf::BranchOp>(loc, rest, value);
    return block;
  };
  Block *exchanged = outcome(0, {});
  Block *observed = outcome(1, exchange.getResult(0));
  builder.setInsertionPointToEnd(head);
  builder.create<cf::CondBranchOp>(loc, exchange.getResult(1), exchanged, observed);
  op.getResult().replaceAllUsesWith(result);
  op.erase();
}

struct LowerAtomicsPass : sec::impl::SecLowerAtomicsBase<LowerAtomicsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    SmallVector<Operation *> accesses;
    bool objects = false;
    module.walk([&](Operation *op) {
      if (isa<sec::AtomicNewOp, sec::AtomicLoadOp, sec::AtomicStoreOp, sec::AtomicRMWOp, sec::AtomicCompareExchangeOp>(op))
        accesses.push_back(op);
      // The object is modified through its methods, so a static that holds
      // one is never constant storage.
      if (auto global = dyn_cast<sec::StaticGlobalOp>(op); global && holdsAtomic(global.getType())) {
        global.setIsMutable(true);
        objects = true;
      }
    });
    if (accesses.empty() && !objects && !usesAtomicType(module))
      return;
    for (Operation *op : accesses) {
      OpBuilder builder(op);
      Location loc = op->getLoc();
      if (auto create = dyn_cast<sec::AtomicNewOp>(op)) {
        // The type change below makes the object and its value one type.
        create.getObject().replaceAllUsesWith(create.getValue());
      } else if (auto load = dyn_cast<sec::AtomicLoadOp>(op)) {
        auto lowered = builder.create<sec::LoweredAtomicOp>(loc, load.getValue().getType(), addressOf(builder, loc, load.getObject()),
                                                            ValueRange{}, "Load", load.getOrder(), StringAttr());
        load.getValue().replaceAllUsesWith(lowered.getResult(0));
      } else if (auto store = dyn_cast<sec::AtomicStoreOp>(op)) {
        builder.create<sec::LoweredAtomicOp>(loc, TypeRange{}, addressOf(builder, loc, store.getObject()), ValueRange{store.getValue()},
                                             "Store", store.getOrder(), StringAttr());
      } else if (auto modify = dyn_cast<sec::AtomicRMWOp>(op)) {
        auto lowered = builder.create<sec::LoweredAtomicOp>(loc, modify.getPrevious().getType(), addressOf(builder, loc, modify.getObject()),
                                                            ValueRange{modify.getValue()}, modify.getAccess(), modify.getOrder(), StringAttr());
        modify.getPrevious().replaceAllUsesWith(lowered.getResult(0));
      } else {
        lowerCompareExchange(cast<sec::AtomicCompareExchangeOp>(op));
        continue;
      }
      op->erase();
    }
    AttrTypeReplacer replacer;
    replacer.addReplacement([](Type type) -> std::optional<Type> {
      if (auto atomic = dyn_cast<sec::AtomicType>(type))
        return atomic.getElementType();
      return std::nullopt;
    });
    if (failed(mergeRecords(module, replacer)))
      return signalPassFailure();
    replacer.recursivelyReplaceElementsIn(module, /*replaceAttrs=*/true, /*replaceLocs=*/false, /*replaceTypes=*/true);
  }

private:
  static bool usesAtomicType(ModuleOp module) {
    WalkResult walk = module.walk([&](Operation *op) {
      auto holds = [](Type type) { return holdsAtomic(type); };
      bool found = llvm::any_of(op->getOperandTypes(), holds) || llvm::any_of(op->getResultTypes(), holds);
      for (Region &region : op->getRegions())
        for (Block &block : region)
          found = found || llvm::any_of(block.getArgumentTypes(), holds);
      op->getAttrDictionary().walk([&](Type type) { found = found || isa<sec::AtomicType>(type); });
      return found ? WalkResult::interrupt() : WalkResult::advance();
    });
    return walk.wasInterrupted();
  }

  // Every record is rewritten to the type it describes after the replacement.
  // Where that type already has a complete record, as uint64 beside
  // Atomic[uint64], both ids name the same facts: operations keep their ids
  // and one type keeps one meaning. The storage must then agree, since an
  // atomic object needs its own size and alignment (layout.md § 47.6).
  static LogicalResult mergeRecords(ModuleOp module, AttrTypeReplacer &replacer) {
    auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
    if (!table)
      return success();
    Builder builder(module.getContext());
    auto isComplete = [](DictionaryAttr record) {
      auto completeness = record.getAs<StringAttr>("completeness");
      return completeness && completeness.getValue() == "complete";
    };
    llvm::DenseMap<Type, DictionaryAttr> plain;
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      auto type = record.getAs<TypeAttr>("type");
      if (type && !holdsAtomic(type.getValue()) && isComplete(record))
        plain.try_emplace(type.getValue(), record);
    }
    NamedAttrList records;
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      auto type = record.getAs<TypeAttr>("type");
      if (type && holdsAtomic(type.getValue()) && isComplete(record)) {
        Type stored = replacer.replace(type.getValue());
        if (auto found = plain.find(stored); found != plain.end()) {
          if (found->second.get("size") != record.get("size") || found->second.get("align") != record.get("align"))
            return module.emitError() << "atomic storage " << entry.getName() << " does not have the size and alignment of " << stored;
          record = found->second;
        } else {
          NamedAttrList fields(record);
          fields.set("type", TypeAttr::get(stored));
          if (isa<sec::AtomicType>(type.getValue()))
            fields.set("kind", builder.getStringAttr("scalar"));
          record = fields.getDictionary(module.getContext());
          plain.try_emplace(stored, record);
        }
      }
      records.append(entry.getName(), record);
    }
    module->setAttr("sec.layouts", records.getDictionary(module.getContext()));
    return success();
  }
};

} // namespace
