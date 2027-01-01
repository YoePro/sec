// Verifiers of the schema-20 atomic operations.
//
// Rules:
//   - rules/concurrency/atomics.md — §§ 7-9, 11, 13, 16-17, 20, 24, 40
//   - rules/compiler/semantic_ir.md — §§ 123-123A
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 16

#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/IR/BuiltinOps.h"

using namespace mlir;
using namespace sec;

namespace {

LogicalResult requireSchema(Operation *op) {
  auto module = op->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
  if (!version || version.getInt() < 20)
    return op->emitOpError("atomic operations require schema 20");
  return success();
}

Type carrierOf(Type type) {
  while (true) {
    if (auto named = dyn_cast<NamedType>(type))
      type = named.getBase();
    else if (auto distinct = dyn_cast<DistinctType>(type))
      type = distinct.getBase();
    else
      return type;
  }
}

// The element of the atomic object a Place or a reference names.
Type elementOf(Type object) {
  Type referent;
  if (auto place = dyn_cast<PlaceType>(object))
    referent = place.getElementType();
  else if (auto shared = dyn_cast<RefType>(object))
    referent = shared.getElementType();
  else if (auto exclusive = dyn_cast<RefMutType>(object))
    referent = exclusive.getElementType();
  auto atomic = dyn_cast_or_null<AtomicType>(referent);
  return atomic ? atomic.getElementType() : Type();
}

enum class Access { Read, Write, ReadModifyWrite, Fence };

// The operation/order matrix of atomics.md § 24(1).
bool allows(Access access, StringRef order) {
  if (order == "SeqCst")
    return true;
  if (order == "Relaxed")
    return access != Access::Fence;
  if (order == "Acquire")
    return access != Access::Write;
  if (order == "Release")
    return access != Access::Read;
  return order == "AcqRel" && (access == Access::ReadModifyWrite || access == Access::Fence);
}

LogicalResult verifyAccess(Operation *op, Type object, TypeRange values, Access access, StringRef order) {
  if (failed(requireSchema(op)))
    return failure();
  Type element = elementOf(object);
  if (!element)
    return op->emitOpError("requires a Place or a reference of !sec.atomic");
  for (Type value : values)
    if (value != element)
      return op->emitOpError("requires values of the atomic element type");
  if (!allows(access, order))
    return op->emitOpError() << "does not allow the order \"" << order << "\"";
  return success();
}

} // namespace

LogicalResult AtomicType::verify(function_ref<InFlightDiagnostic()> emitError, Type elementType) {
  Type carrier = elementType ? carrierOf(elementType) : Type();
  if (auto enumType = dyn_cast_or_null<EnumType>(carrier))
    carrier = carrierOf(enumType.getUnderlying());
  if (!carrier || !isa<IntegerType, IntType, UIntType, RawPtrType>(carrier))
    return emitError() << "sec.atomic requires a bool, integer, integer-backed enum or raw-pointer element";
  return success();
}

LogicalResult AtomicNewOp::verify() {
  if (failed(requireSchema(*this)))
    return failure();
  auto atomic = dyn_cast<AtomicType>(getObject().getType());
  if (!atomic || atomic.getElementType() != getValue().getType())
    return emitOpError("yields the !sec.atomic of its value type");
  return success();
}

LogicalResult AtomicLoadOp::verify() {
  return verifyAccess(*this, getObject().getType(), getValue().getType(), Access::Read, getOrder());
}

LogicalResult AtomicStoreOp::verify() {
  return verifyAccess(*this, getObject().getType(), getValue().getType(), Access::Write, getOrder());
}

LogicalResult AtomicRMWOp::verify() {
  if (failed(verifyAccess(*this, getObject().getType(), {getValue().getType(), getPrevious().getType()}, Access::ReadModifyWrite, getOrder())))
    return failure();
  StringRef name = getAccess();
  if (name == "Swap")
    return success();
  if (name != "FetchAdd" && name != "FetchSub" && name != "FetchAnd" && name != "FetchOr" && name != "FetchXor")
    return emitOpError() << "has unknown operation \"" << name << "\"";
  // atomics.md § 13(2)-(5): neither bool, enums nor pointers have fetch operations.
  Type carrier = carrierOf(getValue().getType());
  if (carrier.isInteger(1) || !isa<IntegerType, IntType, UIntType>(carrier))
    return emitOpError("fetch operations require an integer element");
  return success();
}

LogicalResult AtomicCompareExchangeOp::verify() {
  if (failed(verifyAccess(*this, getObject().getType(), {getExpected().getType(), getDesired().getType()}, Access::ReadModifyWrite, getSuccessOrder())))
    return failure();
  // The failure outcome only reads (§ 20).
  if (!allows(Access::Read, getFailureOrder()))
    return emitOpError() << "does not allow the failure order \"" << getFailureOrder() << "\"";
  auto result = dyn_cast<UnionType>(getResult().getType());
  if (!result || result.getVariants().size() != 2)
    return emitOpError("yields a union with the variants Exchanged and NotExchanged");
  auto exchanged = cast<UnionVariantAttr>(result.getVariants()[0]);
  auto observed = cast<UnionVariantAttr>(result.getVariants()[1]);
  if (exchanged.getPayload() || !exchanged.getFields().empty() || observed.getPayload() != getExpected().getType())
    return emitOpError("yields Exchanged without payload and NotExchanged with the element type");
  return success();
}

LogicalResult AtomicFenceOp::verify() {
  if (failed(requireSchema(*this)))
    return failure();
  if (!allows(Access::Fence, getOrder()))
    return emitOpError() << "does not allow the order \"" << getOrder() << "\"";
  return success();
}
