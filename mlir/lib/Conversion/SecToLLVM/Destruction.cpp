// Native lowering of structural destruction plans (P17 §§ 19-27;
// destruction.md §§ 7, 10, 13, 16-17). A plan that reaches an owned resource
// through a struct, a fixed array, the active variant of a union or Result,
// or an owning dynamic array becomes one module-private function per plan,
// `__sec_destroy_<n>(value)`. Struct fields run in reverse declaration order,
// array elements in reverse index order and only the active payload of a
// variant type; the leaves are sec.own.destroy_value under the Arena resource
// plan, which sec-lower-strings turns into the terminal Release. One function
// per plan keeps a large array one loop and a recursive type finite.
//
// A custom `free` runs first, over a mutable reference to the whole value; the
// owned parts are then destroyed as `free` left them (§§ 15.5, 15.7).
//
// The pass runs on semantic types before sec-lower-references and
// sec-lower-dynamic-arrays, which lower the slots, borrows and element Places
// it writes. A plan with an unknown resource is not expanded:
// isExpandedDestruction refuses it at the gate. A `free` that allocates takes the
// ambient allocation context of the function that ends the value, and so does
// every written function on the way to it.
//
// Rules:
//   - rules/memory/destruction.md — §§ 7.2-7.4, 10.1, 13.2, 15.3-15.7, 16, 17
//   - rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 19-27, 64
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 28-31, 95
//   - rules/memory/arena.md — §§ 43-46
//   - rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56-58

#include "Destruction.h"
#include "DynamicArrays.h"
#include "OwnedArenas.h"
#include "References.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringMap.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/Support/SaveAndRestore.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERDESTRUCTION
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The module's destruction plan of an identity, or null.
DictionaryAttr planOf(ModuleOp module, StringRef id) {
  auto plans = module ? module->getAttrOfType<ArrayAttr>("sec.destruction_plans") : ArrayAttr();
  for (Attribute attribute : plans ? plans.getValue() : ArrayRef<Attribute>()) {
    auto plan = cast<DictionaryAttr>(attribute);
    if (plan.getAs<StringAttr>("id").getValue() == id)
      return plan;
  }
  return {};
}

StringRef textOf(DictionaryAttr entry, StringRef name) {
  auto text = entry.getAs<StringAttr>(name);
  return text ? text.getValue() : StringRef();
}

Type planType(DictionaryAttr plan) { return plan.getAs<TypeAttr>("type").getValue(); }

Type stripNamed(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return type;
}

bool hasCustomFree(DictionaryAttr plan) {
  auto custom = plan.getAs<BoolAttr>("custom_free");
  return custom && custom.getValue();
}

bool takesContext(func::FuncOp function) {
  return function.getNumArguments() != 0 && isa<sec::AllocContextType>(function.getArgumentTypes().front());
}

// The function of a plan's custom `free`, or null when it needs more than the
// value itself and the ambient allocation context.
func::FuncOp freeOf(ModuleOp module, DictionaryAttr plan) {
  auto symbol = plan.getAs<FlatSymbolRefAttr>("free_function");
  auto function = symbol ? module.lookupSymbol<func::FuncOp>(symbol.getValue()) : func::FuncOp();
  return function && function.getNumArguments() == (takesContext(function) ? 2u : 1u) && function.getNumResults() == 0 ? function : func::FuncOp();
}

// Whether every step of a plan is one this pass writes.
// Rules: rules/memory/destruction.md — §§ 15.5, 16-17.
bool expandable(ModuleOp module, StringRef id, llvm::StringSet<> &visited) {
  DictionaryAttr plan = planOf(module, id);
  if (!plan)
    return false;
  if (!visited.insert(id).second)
    return true;
  StringRef kind = textOf(plan, "kind");
  if (kind == "trivial")
    return true;
  if (kind == "compiler-known-resource")
    return textOf(plan, "resource") == "Arena" && isa<sec::ArenaType>(planType(plan));
  if (hasCustomFree(plan) && (!freeOf(module, plan) || !sec::isSlottedType(module, planType(plan))))
    return false;
  if (!sec::isRepresentedPayloadType(planType(plan)))
    return false;
  if (kind == "fixed-array" || kind == "dynamic-array")
    return expandable(module, textOf(plan, "element"), visited);
  StringRef group = kind == "struct" ? "fields" : kind == "active-variant" ? "variants" : "";
  auto steps = group.empty() ? ArrayAttr() : plan.getAs<ArrayAttr>(group);
  if (!steps)
    return hasCustomFree(plan);
  return llvm::all_of(steps, [&](Attribute step) {
    return expandable(module, textOf(cast<DictionaryAttr>(step), "plan"), visited);
  });
}

// Whether a plan reaches a custom `free` that takes the allocation context.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56-58.
bool needsContext(ModuleOp module, StringRef id, llvm::StringSet<> &visited) {
  DictionaryAttr plan = planOf(module, id);
  if (!plan || !visited.insert(id).second)
    return false;
  if (hasCustomFree(plan))
    if (func::FuncOp free = freeOf(module, plan); free && takesContext(free))
      return true;
  if (StringRef element = textOf(plan, "element"); !element.empty() && needsContext(module, element, visited))
    return true;
  for (StringRef group : {"fields", "variants"})
    if (auto steps = plan.getAs<ArrayAttr>(group))
      for (Attribute step : steps)
        if (needsContext(module, textOf(cast<DictionaryAttr>(step), "plan"), visited))
          return true;
  return false;
}

// The ambient allocation context of the function around an operation: its hidden
// argument, or the target context that an entry root creates first. Null when the
// function has none.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56-60.
Value ambientContext(Operation *op) {
  auto function = op->getParentOfType<func::FuncOp>();
  if (!function || function.isExternal())
    return {};
  if (takesContext(function))
    return function.getArgument(0);
  for (Operation &step : function.getBody().front())
    if (auto target = dyn_cast<sec::AllocContextTargetOp>(step))
      return target->getResult(0);
  return {};
}

// Whether a plan runs code that this pass writes.
bool expands(Operation *op, StringRef id) {
  llvm::StringSet<> visited;
  auto module = op->getParentOfType<ModuleOp>();
  if (sec::destructionNeedsNoCode(op, id) || !expandable(module, id, visited))
    return false;
  visited.clear();
  return !needsContext(module, id, visited) || ambientContext(op);
}

// Whether the plan of an owned value of this type is written here: by the code
// it runs, or, when it runs none (an open error whose concrete errors own
// nothing), by removing the operation.
// Rules: rules/memory/destruction.md — §§ 7, 14; rules/errors/errorhandling.md — § 15.
bool settles(Operation *op, Value value, StringRef id) {
  return expands(op, id) || (sec::destructionNeedsNoCode(op, id) && sec::isRepresentedPayloadType(value.getType()));
}

// A partially moved value is destroyed along struct fields only; a skipped
// active payload would need its variant test (destruction.md § 10.1).
bool skipsFieldsOnly(sec::OwnDestroyPlaceOp op) {
  auto skipped = op.getSkipped();
  return !skipped || llvm::all_of(*skipped, [](Attribute path) {
    return !cast<StringAttr>(path).getValue().contains("payload#");
  });
}

Type placeElement(Value place) { return cast<sec::PlaceType>(place.getType()).getElementType(); }

class Expander {
public:
  explicit Expander(ModuleOp module) : module(module), builder(module.getContext()) {
    MLIRContext *context = module.getContext();
    count = IntegerType::get(context, DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue());
    index = sec::UIntType::get(context);
  }

  void expand(Operation *op) {
    builder.setInsertionPoint(op);
    loc = op->getLoc();
    context = ambientContext(op);
    if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op)) {
      run(destroy.getValue(), destroy.getDestructionPlan());
    } else if (auto discard = dyn_cast<sec::OwnDiscardOp>(op)) {
      run(discard.getValue(), *discard.getDestructionPlan());
    } else if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op)) {
      SmallVector<StringRef> skipped;
      if (auto paths = destroy.getSkipped())
        for (Attribute path : *paths)
          skipped.push_back(cast<StringAttr>(path).getValue());
      runPlace(destroy.getPlace(), destroy.getDestructionPlan(), skipped);
    } else if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op)) {
      // The prepared value is installed once the old one is destroyed
      // (destruction.md § 13.2).
      run(take(replace.getPlace()), replace.getDestructionPlan());
      builder.create<sec::OwnInitializePlaceOp>(loc, replace.getPlace(), replace.getValue());
    } else if (auto clear = dyn_cast<sec::DynamicArrayClearOp>(op)) {
      elements(clear.getOwner(), *clear.getDestructionPlan(), op);
      builder.create<sec::DynamicArrayClearOp>(loc, clear.getOwner(), StringAttr());
    }
    op->erase();
  }

private:
  Value take(Value place) {
    return builder.create<sec::OwnMoveFromPlaceOp>(loc, placeElement(place), place);
  }

  // Destroy an owned value under its plan at the insertion point.
  void run(Value value, StringRef id) {
    if (sec::destructionNeedsNoCode(module.getBody()->empty() ? module.getOperation() : &module.getBody()->front(), id))
      return;
    DictionaryAttr plan = planOf(module, id);
    if (textOf(plan, "kind") == "compiler-known-resource") {
      builder.create<sec::OwnDestroyValueOp>(loc, value, id, "compiler-generated");
      return;
    }
    call(glue(plan), value);
  }

  // Call a function that ends a value, with the context when it takes one.
  void call(func::FuncOp function, Value value) {
    SmallVector<Value> arguments;
    if (takesContext(function))
      arguments.push_back(context);
    arguments.push_back(value);
    builder.create<func::CallOp>(loc, function, arguments);
  }

  // Destroy what a Place still owns: the skipped field paths were moved out
  // (destruction.md § 10.1).
  void runPlace(Value place, StringRef id, ArrayRef<StringRef> skipped) {
    if (skipped.empty())
      return run(take(place), id);
    auto shape = cast<sec::StructType>(stripNamed(placeElement(place)));
    for (Attribute attribute : planOf(module, id).getAs<ArrayAttr>("fields")) {
      auto step = cast<DictionaryAttr>(attribute);
      auto field = static_cast<uint32_t>(step.getAs<IntegerAttr>("field").getInt());
      std::string name = ("field#" + Twine(field)).str();
      SmallVector<StringRef> inner;
      bool moved = false;
      for (StringRef path : skipped) {
        auto [head, rest] = path.split('.');
        if (head != name)
          continue;
        moved = moved || rest.empty();
        inner.push_back(rest);
      }
      if (moved)
        continue;
      Type type = cast<sec::StructFieldAttr>(shape.getFields()[field]).getType();
      Value projected = builder.create<sec::PlaceFieldOp>(
          loc, sec::PlaceType::get(builder.getContext(), type, cast<sec::PlaceType>(place.getType()).getAuthority()),
          builder.getI32IntegerAttr(field), place);
      runPlace(projected, textOf(step, "plan"), inner);
    }
  }

  // The private function that destroys one value under a plan, written once.
  func::FuncOp glue(DictionaryAttr plan) {
    StringRef id = textOf(plan, "id");
    if (auto known = functions.find(id); known != functions.end())
      return known->second;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    Type type = planType(plan);
    llvm::StringSet<> visited;
    SmallVector<Type> inputs;
    if (needsContext(module, id, visited))
      inputs.push_back(sec::AllocContextType::get(builder.getContext()));
    inputs.push_back(type);
    auto function = builder.create<func::FuncOp>(loc, ("__sec_destroy_" + Twine(functions.size())).str(),
                                                 builder.getFunctionType(inputs, {}));
    function.setPrivate();
    if (inputs.size() == 2) {
      function.setArgAttr(0, "sec.hidden_allocation_context", builder.getBoolAttr(true));
      function->setAttr("sec.requires_allocation_context", builder.getBoolAttr(true));
    }
    functions[id] = function;
    Block *entry = function.addEntryBlock();
    llvm::SaveAndRestore<Value> outer(context, inputs.size() == 2 ? entry->getArgument(0) : Value());
    builder.setInsertionPointToEnd(entry);
    auto exit = builder.create<func::ReturnOp>(loc);
    builder.setInsertionPoint(exit);
    Value value = entry->getArguments().back();
    StringRef kind = textOf(plan, "kind");
    Type shape = stripNamed(type);
    if (hasCustomFree(plan)) {
      // The value stays complete while `free` runs, and `free` may change it.
      Value whole = slot(value);
      call(freeOf(module, plan), lend(whole));
      value = take(whole);
    }
    auto stepsOf = [&](StringRef group) {
      auto steps = plan.getAs<ArrayAttr>(group);
      return steps ? steps.getValue() : ArrayRef<Attribute>();
    };
    if (kind == "struct") {
      for (Attribute attribute : stepsOf("fields")) {
        auto step = cast<DictionaryAttr>(attribute);
        auto field = static_cast<uint32_t>(step.getAs<IntegerAttr>("field").getInt());
        Type fieldType = cast<sec::StructFieldAttr>(cast<sec::StructType>(shape).getFields()[field]).getType();
        run(builder.create<sec::StructExtractOp>(loc, fieldType, builder.getI32IntegerAttr(field), builder.getStringAttr("copy-trivial"), value),
            textOf(step, "plan"));
      }
    } else if (kind == "active-variant") {
      for (Attribute attribute : stepsOf("variants"))
        variant(value, shape, cast<DictionaryAttr>(attribute), exit);
    } else {
      elements(slot(value), textOf(plan, "element"), exit);
    }
    return function;
  }

  // Destroy the payload of one variant when it is the active one.
  void variant(Value value, Type shape, DictionaryAttr step, Operation *exit) {
    auto number = step.getAs<IntegerAttr>("variant");
    auto selected = builder.getI32IntegerAttr(number.getInt());
    StringRef id = textOf(step, "plan");
    Block *current = exit->getBlock();
    Block *rest = current->splitBlock(exit);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    auto result = dyn_cast<sec::ResultType>(shape);
    if (result) {
      Value failed = builder.create<sec::ResultIsErrOp>(loc, builder.getI1Type(), value);
      bool success = number.getInt() == 0;
      builder.create<cf::CondBranchOp>(loc, failed, success ? rest : body, ValueRange{}, success ? body : rest, ValueRange{});
      builder.setInsertionPointToEnd(body);
      run(success ? builder.create<sec::ResultUnwrapOkOp>(loc, result.getSuccessType(), value).getResult()
                  : builder.create<sec::ResultUnwrapErrOp>(loc, result.getErrorType(), value).getResult(),
          id);
    } else {
      auto entry = cast<sec::UnionVariantAttr>(cast<sec::UnionType>(shape).getVariants()[number.getInt()]);
      Value active = builder.create<sec::UnionIsVariantOp>(loc, builder.getI1Type(), selected, value);
      builder.create<cf::CondBranchOp>(loc, active, body, ValueRange{}, rest, ValueRange{});
      builder.setInsertionPointToEnd(body);
      if (Type payload = entry.getPayload()) {
        run(builder.create<sec::UnionUnwrapPayloadOp>(loc, payload, selected, builder.getStringAttr("move"), value), id);
      } else {
        // A named-field payload is destroyed as its synthetic struct.
        for (Attribute attribute : planOf(module, id).getAs<ArrayAttr>("fields")) {
          auto inner = cast<DictionaryAttr>(attribute);
          auto field = cast<sec::UnionFieldAttr>(entry.getFields()[inner.getAs<IntegerAttr>("field").getInt()]);
          run(builder.create<sec::UnionUnwrapFieldOp>(loc, field.getType(), selected, field.getName(),
                                                      builder.getStringAttr("copy-trivial"), value),
              textOf(inner, "plan"));
        }
      }
    }
    builder.create<cf::BranchOp>(loc, rest);
    builder.setInsertionPoint(exit);
  }

  // A mutable local slot over an owned value, as a writable Place.
  Value slot(Value value) {
    MLIRContext *context = builder.getContext();
    int32_t id = ++storages;
    auto declare = builder.create<sec::StorageDeclareOp>(loc, sec::StorageType::get(context, value.getType()));
    declare->setAttr("sec.storage_id", builder.getI32IntegerAttr(id));
    declare->setAttr("sec.source_name", builder.getStringAttr(""));
    declare->setAttr("sec.synthesized", builder.getBoolAttr(true));
    declare->setAttr("sec.storage_class", builder.getStringAttr("local-automatic"));
    declare->setAttr("sec.mutable", builder.getBoolAttr(true));
    declare->setAttr("sec.address_taken", builder.getBoolAttr(true));
    builder.create<sec::StorageInitOp>(loc, declare.getStorage(), value);
    return builder.create<sec::PlaceStorageOp>(
        loc, sec::PlaceType::get(context, value.getType(), builder.getStringAttr("rw")),
        builder.getI32IntegerAttr(id), builder.getI32IntegerAttr(id), builder.getStringAttr("ordinary"), declare.getStorage());
  }

  // The exclusive reference to a slot that `free` receives as `self`.
  Value lend(Value place) {
    MLIRContext *context = builder.getContext();
    OperationState state(loc, sec::RefBorrowMutOp::getOperationName());
    state.addOperands(place);
    state.addTypes(sec::RefMutType::get(context, placeElement(place)));
    state.addAttribute("borrow_id", builder.getI32IntegerAttr(storages));
    state.addAttribute("lifetime_id", builder.getI32IntegerAttr(storages));
    state.addAttribute("validity_policy", builder.getStringAttr("proven"));
    state.addAttribute("validity_proof", builder.getStringAttr("lexical-borrow"));
    state.addAttribute("address_stability", builder.getStringAttr("Stable"));
    state.addAttribute("provenance", builder.getStringAttr("local"));
    state.addAttribute("sec.origin_storages", builder.getArrayAttr({builder.getI32IntegerAttr(storages)}));
    return builder.create(state)->getResult(0);
  }

  // Destroy every element of the array a Place owns, last index first, and
  // continue before `next` (destruction.md §§ 7.3-7.4, 17.2-17.3).
  void elements(Value owner, StringRef id, Operation *next) {
    MLIRContext *context = builder.getContext();
    auto place = cast<sec::PlaceType>(owner.getType());
    auto fixed = dyn_cast<sec::ArrayType>(stripNamed(place.getElementType()));
    Type element = fixed ? fixed.getElementType() : cast<sec::DynamicArrayType>(place.getElementType()).getElementType();
    auto constant = [&](uint64_t value) -> Value {
      return builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, value));
    };
    Value length;
    if (fixed) {
      uint64_t extent = 0;
      (void)fixed.getLength().getValue().getAsInteger(10, extent);
      length = constant(extent);
    } else {
      length = builder.create<sec::LoweredIntCarrierOp>(loc, count, builder.create<sec::DynamicArrayLenOp>(loc, index, owner), false);
    }
    Value zero = constant(0), one = constant(1);
    Block *current = next->getBlock();
    Block *rest = current->splitBlock(next);
    Block *head = builder.createBlock(rest, count, loc);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::BranchOp>(loc, head, length);
    builder.setInsertionPointToEnd(head);
    Value left = head->getArgument(0);
    builder.create<cf::CondBranchOp>(loc, builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, left, zero), body,
                                     ValueRange{}, rest, ValueRange{});
    builder.setInsertionPointToEnd(body);
    Value position = builder.create<LLVM::SubOp>(loc, left, one);
    Value at = builder.create<sec::LoweredIntCarrierOp>(loc, index, position, false);
    auto elementPlace = sec::PlaceType::get(context, element, place.getAuthority());
    Value target;
    if (fixed)
      target = builder.create<sec::PlaceArrayElementOp>(loc, elementPlace, builder.getStringAttr("proven-safe"),
                                                        builder.getStringAttr("range"), owner, at);
    else
      target = builder.create<sec::DynamicArrayElementPlaceOp>(loc, elementPlace, owner, at, builder.getBoolAttr(false),
                                                               builder.getStringAttr("proven-safe"),
                                                               builder.getStringAttr("analysis"), builder.getI32IntegerAttr(1));
    run(take(target), id);
    builder.create<cf::BranchOp>(loc, head, position);
    builder.setInsertionPoint(next);
  }

  ModuleOp module;
  OpBuilder builder;
  Location loc = UnknownLoc::get(module.getContext());
  IntegerType count;
  Type index;
  // The allocation context where code is being written, or null.
  Value context;
  // Local storage identities of the written functions, above any a source
  // function of the module uses.
  int32_t storages = 1 << 30;
  llvm::StringMap<func::FuncOp> functions;
};

struct LowerDestructionPass : sec::impl::SecLowerDestructionBase<LowerDestructionPass> {
  void runOnOperation() override {
    SmallVector<Operation *> selected;
    getOperation().walk([&](Operation *op) {
      if (sec::isExpandedDestruction(op))
        selected.push_back(op);
    });
    Expander expander(getOperation());
    for (Operation *op : selected)
      expander.expand(op);
    // Every end of an owned value is explicit now: a moved aggregate is passed
    // like any other value, and its callee owns it. A whole Arena, and a
    // reference, are settled by the passes that lower them.
    auto move = StringAttr::get(&getContext(), "move"), copy = StringAttr::get(&getContext(), "copy-trivial");
    // An aggregate that holds a mutable reference or slice still only moves.
    auto exclusive = [](Type type) {
      return type.walk([](Type inner) {
        return isa<sec::RefMutType, sec::SliceMutType>(inner) ? WalkResult::interrupt() : WalkResult::advance();
      }).wasInterrupted();
    };
    getOperation().walk([&](sec::CallDirectOp call) {
      auto actions = call->getAttrOfType<ArrayAttr>("sec.argument_actions");
      if (!actions)
        return;
      SmallVector<Attribute> settled(actions.begin(), actions.end());
      for (auto [index, type] : llvm::enumerate(call->getOperandTypes()))
        if (index < settled.size() && settled[index] == move && !exclusive(type) &&
            isa<sec::StructType, sec::UnionType, sec::ResultType, sec::ArrayType>(stripNamed(type)))
          settled[index] = copy;
      call->setAttr("sec.argument_actions", ArrayAttr::get(&getContext(), settled));
    });
  }
};
} // namespace

bool sec::isExpandedDestruction(Operation *op) {
  if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
    return !isa<sec::ArenaType>(destroy.getValue().getType()) && settles(op, destroy.getValue(), destroy.getDestructionPlan());
  if (auto discard = dyn_cast<sec::OwnDiscardOp>(op))
    return discard.getDestructionPlan() && !discard.getIfOwned() && settles(op, discard.getValue(), *discard.getDestructionPlan());
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
    return !isa<sec::ArenaType>(placeElement(destroy.getPlace())) && !destroy.getIfOwned() && skipsFieldsOnly(destroy) &&
           (sec::isTakeablePlace(destroy.getPlace()) || sec::isReferencePlace(destroy.getPlace())) && expands(op, destroy.getDestructionPlan());
  if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op))
    return !replace.getIfOwned() && (sec::isOwnedPlace(replace.getPlace()) || sec::isReferencePlace(replace.getPlace()) || sec::isArenaReferentPlace(replace.getPlace())) &&
           expands(op, replace.getDestructionPlan());
  if (auto clear = dyn_cast<sec::DynamicArrayClearOp>(op))
    return clear.getDestructionPlan() && sec::isOwnedArrayPlace(clear.getOwner()) && expands(op, *clear.getDestructionPlan());
  return false;
}
