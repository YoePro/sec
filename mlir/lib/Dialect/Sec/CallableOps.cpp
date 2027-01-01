// Schema-25 function values. A value names one function whose inputs are those
// of its callable type's declaration, so lowering may call the address without
// a second look at the source.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§ 7-12, 38
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 2-8
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/SymbolTable.h"

using namespace mlir;
using namespace sec;

namespace {

func::FuncOp declarationOf(Operation *from, CallableType callable) {
  for (auto function : from->getParentOfType<ModuleOp>().getOps<func::FuncOp>())
    if (function->getAttrOfType<StringAttr>("sec.callable_slot") == callable.getIdentity())
      return function;
  return {};
}

// How much a call asks of the caller: nothing, exclusive access or the value.
unsigned authority(StringRef &identity) {
  if (identity.consume_front("mut "))
    return 1;
  return identity.consume_front("-> ") ? 2 : 0;
}

// The function a value names has the inputs of its callable type's declaration.
LogicalResult verifyTarget(Operation *op, Type result, FlatSymbolRefAttr name, func::FuncOp &target) {
  auto callable = dyn_cast<CallableType>(result);
  if (!callable)
    return op->emitOpError("makes a !sec.callable");
  target = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(op, name);
  auto declaration = declarationOf(op, callable);
  if (!target || target->hasAttr("sec.callable_slot") || target->hasAttr("sec.interface_slot") || target.isExternal())
    return op->emitOpError() << "names no function with a body: " << name;
  if (!declaration)
    return op->emitOpError() << "has no declaration of " << callable;
  // The second input is the environment, which only the target knows.
  FunctionType own = target.getFunctionType(), required = declaration.getFunctionType();
  if (own.getNumInputs() != required.getNumInputs() || own.getInput(0) != required.getInput(0) || !isa<RawPtrType>(own.getInput(1)) ||
      own.getInputs().drop_front(2) != required.getInputs().drop_front(2) || own.getResults() != required.getResults())
    return op->emitOpError() << "names a function of type " << own << ", which does not match " << required;
  return success();
}

SmallVector<CallableCaptureOp> captureReads(func::FuncOp function) {
  SmallVector<CallableCaptureOp> reads;
  function.walk([&](CallableCaptureOp read) { reads.push_back(read); });
  return reads;
}

} // namespace

LogicalResult CallableFunctionOp::verify() {
  func::FuncOp target;
  if (failed(verifyTarget(*this, getCallable().getType(), getTargetAttr(), target)))
    return failure();
  if (!captureReads(target).empty())
    return emitOpError() << "names a function that reads captures: " << getTargetAttr();
  return success();
}

LogicalResult CallableClosureOp::verify() {
  func::FuncOp target;
  if (failed(verifyTarget(*this, getCallable().getType(), getTargetAttr(), target)))
    return failure();
  size_t count = getCaptures().size();
  if (count == 0 || getModes().size() != count || getOffsets().size() != count)
    return emitOpError("needs one mode and one offset for each of at least one capture");
  for (auto [index, value] : llvm::enumerate(getCaptures())) {
    auto mode = dyn_cast<StringAttr>(getModes()[index]);
    Type type = value.getType();
    StringRef name = mode ? mode.getValue() : StringRef();
    // A reference, slice or view may itself be the captured value; one with
    // exclusive access is only moved.
    bool matches = name == "shared-borrow"    ? isa<RefType>(type)
                   : name == "mutable-borrow" ? isa<RefMutType>(type)
                   : name == "copy-capture"   ? !isa<RefMutType, SliceMutType>(type)
                                              : name == "move-capture";
    if (!matches)
      return emitOpError() << "capture " << index << " of type " << type << " has the mode " << getModes()[index];
  }
  SmallVector<CallableCaptureOp> reads = captureReads(target);
  if (reads.size() != count)
    return emitOpError() << "holds " << count << " captures and " << getTargetAttr() << " reads " << reads.size();
  if (std::optional<ArrayRef<int64_t>> frame = getFrame(); frame && (frame->size() != 2 || (*frame)[0] < 0 || (*frame)[1] < 1 || !llvm::isPowerOf2_64((*frame)[1])))
    return emitOpError("needs the size and alignment of an environment in the frame");
  for (CallableCaptureOp read : reads) {
    uint64_t index = read.getIndex();
    if (read.getFrameAttr() != getFrameAttr())
      return emitOpError() << "and " << getTargetAttr() << " disagree about where the environment lies";
    if (index >= count || static_cast<int64_t>(read.getOffset()) != getOffsets()[index] || read.held() != getCaptures()[index].getType())
      return emitOpError() << "does not hold capture " << index << " as " << getTargetAttr() << " reads it";
  }
  return success();
}

// The type the environment holds.
Type CallableCaptureOp::held() {
  Type type = getValue().getType();
  if (auto reference = dyn_cast<RefMutType>(type); reference && getInPlace())
    return reference.getElementType();
  return type;
}

LogicalResult CallableCaptureOp::verify() {
  auto function = (*this)->getParentOfType<func::FuncOp>();
  if (!function || function.isExternal() || function.getNumArguments() < 2 || getEnvironment() != function.getArgument(1) ||
      !isa<RawPtrType>(getEnvironment().getType()))
    return emitOpError("reads the environment its function is called with");
  if (static_cast<int64_t>(getOffset()) < 0)
    return emitOpError("has a negative offset");
  if (getInPlace() && (!getFrameAttr() || !isa<RefMutType>(getValue().getType())))
    return emitOpError("changes a capture only through a mutable reference to an environment in a frame");
  return success();
}

LogicalResult CallableStrengthenOp::verify() {
  auto source = dyn_cast<CallableType>(getSource().getType()), result = dyn_cast<CallableType>(getCallable().getType());
  if (!source || !result)
    return emitOpError("takes and gives a !sec.callable");
  StringRef from = source.getIdentity().getValue(), to = result.getIdentity().getValue();
  unsigned needs = authority(from), allows = authority(to);
  if (from != to || needs >= allows)
    return emitOpError() << "gives " << source << " the type " << result << ", which does not only ask more of its caller";
  return success();
}
