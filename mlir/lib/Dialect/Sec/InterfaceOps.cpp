// Schema-24 borrowed interface views (SEC-MLIR-P29). The shape of every
// interface, the table of every conformance and the authority of every view
// are checked against each other here, so lowering reads slot numbers and
// table entries without a second look at the source.
//
// Rules:
//   - rules/declarations/interfaces.md — § 7.2
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — §§ 2-7
#include "OperationContracts.h"
#include "sec/Dialect/Sec/InterfaceTables.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/SymbolTable.h"

using namespace mlir;
using namespace sec;

namespace {

struct Borrow {
  Type referent;
  bool isMutable = false;
};

std::optional<Borrow> borrowOf(Type type) {
  if (auto shared = dyn_cast<RefType>(type))
    return Borrow{shared.getElementType(), false};
  if (auto exclusive = dyn_cast<RefMutType>(type))
    return Borrow{exclusive.getElementType(), true};
  return std::nullopt;
}

template <typename OpT>
OpT symbolIn(Operation *from, Attribute name) {
  auto reference = dyn_cast<FlatSymbolRefAttr>(name);
  return reference ? SymbolTable::lookupNearestSymbolFrom<OpT>(from, reference) : OpT();
}

// The receiver follows the hidden allocation context, if there is one.
unsigned receiverIndex(FunctionType type) { return type.getNumInputs() != 0 && isa<AllocContextType>(type.getInput(0)) ? 1 : 0; }

bool isInterface(Attribute attribute) {
  auto type = dyn_cast<TypeAttr>(attribute);
  return type && isa<InterfaceType>(type.getValue());
}

// The borrow a view operation takes and gives: one new proven borrow of the
// same object with no more authority than its source.
template <typename OpT>
LogicalResult verifyViewBorrow(OpT op, std::optional<Borrow> &source, std::optional<Borrow> &result) {
  source = borrowOf(op.getSource().getType());
  result = borrowOf(op.getReference().getType());
  if (!source || !result || !isa<InterfaceType>(result->referent))
    return op.emitOpError("takes a direct reference and gives a !sec.ref or !sec.ref_mut of a !sec.interface");
  if (result->isMutable && !source->isMutable)
    return op.emitOpError("no shared-to-mutable reborrow");
  if (!op.getSourceBorrow() || *op.getSourceBorrow() == 0 || *op.getSourceBorrow() == op.getBorrowId())
    return op.emitOpError("a view derives a new borrow_id from a distinct non-zero source_borrow");
  if (op.getValidityPolicy() != "proven")
    return op.emitOpError("a view is made from a reference that is valid for the whole call, so its validity_policy is proven");
  return sec::detail::verifyReferenceMetadata(op);
}

} // namespace

InterfaceDefinitionOp sec::interfaceDefinitionOf(Operation *from, Type interface) {
  auto module = isa<ModuleOp>(from) ? cast<ModuleOp>(from) : from->getParentOfType<ModuleOp>();
  if (module)
    for (auto definition : module.getOps<InterfaceDefinitionOp>())
      if (definition.getInterface() == interface)
        return definition;
  return {};
}

LogicalResult InterfaceDefinitionOp::verify() {
  if (!isa<InterfaceType>(getInterface()))
    return emitOpError("defines a !sec.interface type");
  if (interfaceDefinitionOf(*this, getInterface()) != *this)
    return emitOpError() << "defines " << getInterface() << " twice";
  if (getSlotNames().size() != getSlots().size() || !llvm::all_of(getSlotNames(), [](Attribute name) { return isa<StringAttr>(name); }))
    return emitOpError("names every slot once");
  for (Attribute parent : getParents()) {
    if (!isInterface(parent))
      return emitOpError("lists its direct parents as !sec.interface types");
    Type type = cast<TypeAttr>(parent).getValue();
    if (type == getInterface())
      return emitOpError("is not its own parent");
    if (!interfaceDefinitionOf(*this, type))
      return emitOpError() << "inherits " << type << ", which the module does not define";
  }
  for (auto [index, name] : llvm::enumerate(getSlots())) {
    auto declaration = symbolIn<func::FuncOp>(*this, name);
    auto facts = declaration ? declaration->getAttrOfType<DictionaryAttr>("sec.interface_slot") : DictionaryAttr();
    auto owner = facts ? facts.getAs<TypeAttr>("interface") : TypeAttr();
    auto slot = facts ? facts.getAs<IntegerAttr>("slot") : IntegerAttr();
    if (!owner || owner.getValue() != getInterface() || !slot || slot.getInt() != int64_t(index))
      return emitOpError() << "slot " << index << " names no declaration of that slot";
    FunctionType type = declaration.getFunctionType();
    // The view is a pair of addresses once sec-lower-references has run.
    unsigned position = receiverIndex(type);
    auto receiver = type.getNumInputs() > position ? borrowOf(type.getInput(position)) : std::nullopt;
    if (type.getNumInputs() <= position || (receiver && receiver->referent != getInterface()))
      return emitOpError() << "slot " << index << " does not take a view of " << getInterface() << " as its receiver";
  }
  return success();
}

LogicalResult InterfaceTableOp::verify() {
  if (!isa<InterfaceType>(getInterface()) || isa<InterfaceType>(getConcrete()))
    return emitOpError("states how one concrete type fills one !sec.interface");
  auto definition = interfaceDefinitionOf(*this, getInterface());
  if (!definition)
    return emitOpError() << "fills " << getInterface() << ", which the module does not define";
  for (auto other : (*this)->getParentOfType<ModuleOp>().getOps<InterfaceTableOp>()) {
    if (other == *this)
      break;
    if (other.getConcrete() == getConcrete() && other.getInterface() == getInterface())
      return emitOpError() << "repeats the table of " << getConcrete() << " for " << getInterface();
  }
  if (getSlots().size() != definition.getSlots().size())
    return emitOpError() << "has " << getSlots().size() << " slots, its interface " << definition.getSlots().size();
  if (getParents().size() != definition.getParents().size())
    return emitOpError() << "has " << getParents().size() << " parent tables, its interface " << definition.getParents().size() << " parents";
  for (auto [index, names] : llvm::enumerate(llvm::zip_equal(getSlots(), definition.getSlots()))) {
    auto target = symbolIn<func::FuncOp>(*this, std::get<0>(names));
    auto declaration = symbolIn<func::FuncOp>(*this, std::get<1>(names));
    if (!target || target->hasAttr("sec.interface_slot"))
      return emitOpError() << "slot " << index << " names no implementing function";
    if (!declaration)
      return emitOpError() << "slot " << index << " has no declaration";
    auto foreign = target->getAttrOfType<BoolAttr>("sec.extern");
    if (foreign && foreign.getValue())
      return emitOpError() << "slot " << index << " names a foreign function";
    FunctionType own = target.getFunctionType(), required = declaration.getFunctionType();
    unsigned position = receiverIndex(required);
    if (receiverIndex(own) != position || own.getNumInputs() <= position || own.getInputs().drop_front(position + 1) != required.getInputs().drop_front(position + 1) || own.getResults() != required.getResults())
      return emitOpError() << "slot " << index << " names a function of type " << own << ", which does not match its requirement " << required;
    auto view = borrowOf(required.getInput(position)), receiver = borrowOf(own.getInput(position));
    if (!view)
      continue;
    if (!receiver || receiver->referent != getConcrete())
      return emitOpError() << "slot " << index << " names a function that takes " << own.getInput(position) << " instead of a reference to " << getConcrete();
    if (receiver->isMutable && !view->isMutable)
      return emitOpError() << "slot " << index << " needs a mutable receiver, its requirement gives a shared one";
  }
  for (auto [index, entry] : llvm::enumerate(llvm::zip_equal(getParents(), definition.getParents()))) {
    auto parent = symbolIn<InterfaceTableOp>(*this, std::get<0>(entry));
    if (!parent || parent.getConcrete() != getConcrete() || parent.getInterface() != cast<TypeAttr>(std::get<1>(entry)).getValue())
      return emitOpError() << "parent " << index << " is not the table of " << getConcrete() << " for " << std::get<1>(entry);
  }
  return success();
}

LogicalResult InterfaceViewOp::verify() {
  std::optional<Borrow> source, result;
  if (failed(verifyViewBorrow(*this, source, result)))
    return failure();
  auto table = symbolIn<InterfaceTableOp>(*this, getTableAttr());
  if (!table)
    return emitOpError() << "names no dispatch table " << getTableAttr();
  if (table.getConcrete() != source->referent || table.getInterface() != result->referent)
    return emitOpError() << "views " << source->referent << " as " << result->referent << " through the table of " << table.getConcrete()
                         << " for " << table.getInterface();
  return success();
}

LogicalResult InterfaceUpcastOp::verify() {
  std::optional<Borrow> source, result;
  if (failed(verifyViewBorrow(*this, source, result)))
    return failure();
  if (!isa<InterfaceType>(source->referent))
    return emitOpError("turns one view into another");
  if (getPath().empty())
    return emitOpError("follows at least one parent");
  Type reached = source->referent;
  for (int32_t step : getPath()) {
    auto definition = interfaceDefinitionOf(*this, reached);
    if (!definition || step < 0 || size_t(step) >= definition.getParents().size())
      return emitOpError() << "follows parent " << step << " of " << reached << ", which does not exist";
    reached = cast<TypeAttr>(definition.getParents()[step]).getValue();
  }
  if (reached != result->referent)
    return emitOpError() << "reaches " << reached << ", not " << result->referent;
  return success();
}
