// Schema-21 ABI transport operations (dialect v21 §§ 4-13): each operand and
// result count and type must come from the one plan the operation names.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 4-13
//   - rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 39-41, 44, 48
#include "sec/Dialect/Sec/CallABI.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"

using namespace mlir;
using namespace sec;

uint64_t sec::abi::wordBytes(ModuleOp module) {
  return DataLayout(module).getTypeSizeInBits(IndexType::get(module.getContext())) / 8;
}

bool sec::abi::travelsWhole(ModuleOp module, const PlannedValue &value, Type type) {
  if (value.kind != "direct" || isa<LLVM::LLVMStructType, LLVM::LLVMArrayType>(type))
    return false;
  // LLVM's own convention places x87's 80 bits as the System V ABI does.
  if (isa<Float80Type>(type))
    return true;
  // A scalar of one part, or a two-word integer, which the target's own
  // calling convention keeps in two registers or in memory.
  return (value.parts.size() == 1 && value.parts[0].machineClass != "memory") || value.size <= 2 * wordBytes(module);
}

SmallVector<Type, 2> sec::abi::transportTypes(ModuleOp module, const PlannedValue &value, Type type) {
  MLIRContext *context = module.getContext();
  if (value.ignored())
    return {};
  if (travelsWhole(module, value, type))
    return {type};
  if (value.indirect() || value.inMemory())
    return {LLVM::LLVMPointerType::get(context)};
  uint64_t word = wordBytes(module) * 8;
  SmallVector<Type, 2> types;
  for (const Part &part : value.parts) {
    if (part.machineClass == "floating") {
      switch (part.widthBits) {
      case 16: types.push_back(Float16Type::get(context)); break;
      case 32: types.push_back(Float32Type::get(context)); break;
      case 64: types.push_back(Float64Type::get(context)); break;
      case 80: types.push_back(Float80Type::get(context)); break;
      default: types.push_back(Float128Type::get(context)); break;
      }
      continue;
    }
    // A composite's last word may be partly padding: the register holds
    // unspecified bits there, so the whole word travels.
    uint64_t width = part.widthBits;
    if (part.offsetBits % word == 0 && width < word)
      width = word;
    types.push_back(IntegerType::get(context, width));
  }
  if (!value.consecutive() || !llvm::all_equal(types))
    return types;
  // A block aligned to two words starts in an even register or stack slot,
  // which only a two-word integer tells the target.
  if (types.front().isInteger(word) && value.align >= 2 * word / 8 && types.size() % 2 == 0) {
    auto pair = IntegerType::get(context, 2 * word);
    if (types.size() == 2)
      return {pair};
    return {LLVM::LLVMArrayType::get(pair, types.size() / 2)};
  }
  return {LLVM::LLVMArrayType::get(types.front(), types.size())};
}

namespace {

// The plan an operation names and its value at `ordinal`; reports a foreign
// or missing plan on the operation.
FailureOr<sec::abi::CallPlan> namedPlan(Operation *operation, CallPlanRefAttr reference) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto table = module ? module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans") : DictionaryAttr{};
  auto record = table ? table.getAs<DictionaryAttr>(("A" + Twine(reference.getId())).str()) : DictionaryAttr{};
  if (!record)
    return operation->emitOpError() << "names A" << reference.getId() << ", which is not in sec.abi.call_plans";
  FailureOr<sec::abi::CallPlan> plan = sec::abi::parseCallPlan(operation, reference.getId(), record);
  if (failed(plan))
    return failure();
  if (!plan->resolved() || plan->fingerprint != reference.getFingerprint().getValue())
    return operation->emitOpError() << "names an unresolved plan or a stale fingerprint of A" << reference.getId();
  return plan;
}

LogicalResult sameTypes(Operation *operation, TypeRange actual, ArrayRef<Type> expected) {
  if (!llvm::equal(actual, expected))
    return operation->emitOpError() << "moves " << actual.size() << " parts (" << actual << ") but its plan has " << expected.size()
                                    << " (" << TypeRange(expected) << ")";
  return success();
}

FailureOr<sec::abi::PlannedValue> plannedParameter(Operation *operation, CallPlanRefAttr reference, uint32_t ordinal) {
  FailureOr<sec::abi::CallPlan> plan = namedPlan(operation, reference);
  if (failed(plan))
    return failure();
  if (ordinal >= plan->parameters.size())
    return operation->emitOpError() << "names parameter " << ordinal << " of a plan with " << plan->parameters.size();
  return plan->parameters[ordinal];
}

FailureOr<sec::abi::PlannedValue> plannedResult(Operation *operation, CallPlanRefAttr reference) {
  FailureOr<sec::abi::CallPlan> plan = namedPlan(operation, reference);
  if (failed(plan))
    return failure();
  if (!plan->result)
    return operation->emitOpError("names a plan without a result");
  return *plan->result;
}

} // namespace

LogicalResult ABIPackArgOp::verify() {
  auto planned = plannedParameter(*this, getPlan(), getOrdinal());
  if (failed(planned))
    return failure();
  if (planned->indirect() || planned->inMemory())
    return emitOpError("packs a value its plan passes in storage");
  return sameTypes(*this, getParts().getTypes(), sec::abi::transportTypes((*this)->getParentOfType<ModuleOp>(), *planned, getValue().getType()));
}

LogicalResult ABIUnpackArgOp::verify() {
  auto planned = plannedParameter(*this, getPlan(), getOrdinal());
  if (failed(planned))
    return failure();
  return sameTypes(*this, getParts().getTypes(), sec::abi::transportTypes((*this)->getParentOfType<ModuleOp>(), *planned, getValue().getType()));
}

LogicalResult ABIPrepareIndirectOp::verify() {
  auto planned = plannedParameter(*this, getPlan(), getOrdinal());
  if (failed(planned))
    return failure();
  if (!planned->indirect() && !planned->inMemory())
    return emitOpError("stores a value its plan passes directly");
  if (!isa<LLVM::LLVMPointerType>(getStorage().getType()))
    return emitOpError("must return the address of its storage");
  return success();
}

LogicalResult ABIPrepareReturnOp::verify() {
  auto planned = plannedResult(*this, getPlan());
  if (failed(planned))
    return failure();
  if (!planned->indirect() || !isa<LLVM::LLVMPointerType>(getStorage().getType()))
    return emitOpError("provides storage for a result its plan returns directly");
  return success();
}

LogicalResult ABIPackReturnOp::verify() {
  auto planned = plannedResult(*this, getPlan());
  if (failed(planned))
    return failure();
  if (planned->indirect() != bool(getStorage()))
    return emitOpError("needs hidden return storage exactly for an indirect result");
  if (planned->indirect())
    return getParts().empty() ? success() : emitOpError("returns an indirect result only through its storage");
  return sameTypes(*this, getParts().getTypes(), sec::abi::transportTypes((*this)->getParentOfType<ModuleOp>(), *planned, getValue().getType()));
}

LogicalResult ABIUnpackReturnOp::verify() {
  auto planned = plannedResult(*this, getPlan());
  if (failed(planned))
    return failure();
  return sameTypes(*this, getParts().getTypes(), sec::abi::transportTypes((*this)->getParentOfType<ModuleOp>(), *planned, getValue().getType()));
}

LogicalResult ABICallbackBridgeOp::verify() {
  FailureOr<sec::abi::CallPlan> foreign = namedPlan(*this, getForeignPlan()), native = namedPlan(*this, getNativePlan());
  if (failed(foreign) || failed(native))
    return failure();
  if (foreign->convention != "C" || native->convention != "Sec")
    return emitOpError("needs a C contract outside and a native contract inside");
  if (foreign->variadic || foreign->parameters.size() != native->parameters.size() || bool(foreign->result) != bool(native->result))
    return emitOpError("has contracts of different semantic signatures");
  if (native->hasHidden("environment"))
    return emitOpError("adapts a capturing callable");
  if (getAdapterRevision() == 0)
    return emitOpError("needs a nonzero adapter revision");
  if (!llvm::is_contained({"none", "attach-if-needed"}, getAttachment()))
    return emitOpError("attachment must be none or attach-if-needed");
  auto callee = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(*this, getCalleeAttr());
  auto identity = callee ? callee->getAttrOfType<StringAttr>("sec.function_id") : StringAttr{};
  if (!identity || identity.getValue() != native->callable)
    return emitOpError("names another callable than its native contract");
  return success();
}

LogicalResult ABICallbackAddressOp::verify() {
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  if (!(pointer && isa<CSignatureType>(pointer.getElementType())) && !isa<LLVM::LLVMPointerType>(getPointer().getType()))
    return emitOpError("yields a pointer to a C signature");
  auto bridge = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(*this, getBridgeAttr());
  auto convention = bridge ? bridge->getAttrOfType<StringAttr>("sec.abi") : StringAttr{};
  if (!convention || convention.getValue() != "C" || bridge.isExternal() || !bridge.isPrivate())
    return emitOpError("names no private function with the C convention");
  return success();
}

LogicalResult ABIVarargPromoteOp::verify() {
  Type from = getValue().getType(), to = getResult().getType();
  if (getPromotion() == "none")
    return from == to ? success() : emitOpError("without a promotion must keep its type");
  if (getPromotion() == "float-to-double")
    return from.isF32() && to.isF64() ? success() : emitOpError("promotes only a 32-bit floating value to 64 bits");
  if (getPromotion() == "bool-to-int")
    return from.isInteger(1) && isa<IntegerType>(to) && to.getIntOrFloatBitWidth() == 32
               ? success()
               : emitOpError("promotes only a C bool to C int");
  if (getPromotion() == "signed-to-int" || getPromotion() == "unsigned-to-int") {
    auto narrow = dyn_cast<IntegerType>(from), wide = dyn_cast<IntegerType>(to);
    if (!narrow || !wide || narrow.getWidth() >= wide.getWidth() || wide.getWidth() != 32)
      return emitOpError("promotes only an integer narrower than C int to C int");
    if (narrow.isSigned() != (getPromotion() == "signed-to-int") && !narrow.isSignless())
      return emitOpError("names the promotion of another signedness");
    return success();
  }
  return emitOpError() << "has unknown promotion \"" << getPromotion() << "\"";
}
