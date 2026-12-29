#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "OperationContracts.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/SymbolTable.h"
#include "llvm/ADT/SmallPtrSet.h"
#include "mlir/Interfaces/SideEffectInterfaces.h"

using namespace mlir;
using namespace sec;

// Local verifiers of the schema-15 Arena and allocation-context operations.
// They mirror the Semantic IR contracts: fresh domain and initial epoch on
// creation, epoch-preserving allocation, epoch-advancing Reset, domain-ending
// Release/destroy, resolved backing/growth/provider/capacity/layout/default/
// dependency plans, and Arena-domain references. Cross-operation flow (use
// after Release, double Release, state order) is --sec-verify-arenas.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package19.md — sections 105-123, 126

namespace {
LogicalResult requireArenaSchema(Operation *op) {
  auto module = op->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 15)
    return op->emitOpError("Arena and allocation-context operations require schema 15");
  return success();
}

bool nonZero(std::optional<uint32_t> value) { return value && *value != 0; }
bool present(std::optional<StringRef> value) { return value && !value->empty(); }

// core::AllocationError, or after sec-lower-integer-enums its unsigned (or
// signless) integer carrier.
bool isAllocationErrorType(Type type) {
  if (isa<IntegerType>(type))
    return !type.isSignedInteger();
  auto error = dyn_cast<EnumType>(type);
  return error && error.getIdentity().getValue() == "core::AllocationError";
}

bool isArenaPlace(Type type) {
  auto place = dyn_cast<PlaceType>(type);
  return place && isa<ArenaType>(place.getElementType()) && place.getAuthority().getValue() == "rw";
}

bool isByte(Type type) {
  auto integer = dyn_cast<IntegerType>(type);
  return integer && integer.getWidth() == 8 && integer.isUnsigned();
}

enum class Shape { Create, Allocate, Reset, Terminal, Observe };

// verifyArenaFacts checks the plan facts and the state/epoch transition of
// one operation (sections 110-117, 121-122).
template <typename Op>
LogicalResult verifyArenaFacts(Op op, Shape shape) {
  if (failed(requireArenaSchema(op)))
    return failure();
  StringRef backing = op.getBackingKind(), growth = op.getGrowthKind();
  auto relation = op.getRelation();
  // P19-20: an Arena reached through a ref mut Arena parameter keeps its
  // caller's policy; the callee borrows the domain, never creates or ends it,
  // retains no backing loan and names no provider.
  bool callerSupplied = backing == "caller-supplied";
  if (callerSupplied && (shape == Shape::Create || shape == Shape::Terminal || growth != "caller-supplied" || !relation ||
                         *relation != "Borrowed" || nonZero(op.getRetainedBorrow()) || present(op.getProviderPlan())))
    return op.emitOpError("caller-supplied backing only allocates, observes or resets a borrowed domain, without a retained loan or provider");
  // A by-value Arena received from another function owns its domain and the
  // backing its creator gave it, read from the value at run time: it is
  // never created here, allocates only under that run-time policy (capacity
  // plan "received"), retains no loan and names the provider its backing
  // may return through.
  bool received = backing == "received";
  bool runtimePolicy = shape == Shape::Allocate && op->template getAttrOfType<StringAttr>("capacity_plan") &&
                       op->template getAttrOfType<StringAttr>("capacity_plan").getValue() == "received";
  if (received && (shape == Shape::Create || (shape == Shape::Allocate && !runtimePolicy) || growth != "received" || !relation ||
                   *relation != "Owned" || nonZero(op.getRetainedBorrow()) || !present(op.getProviderPlan())))
    return op.emitOpError("received backing only allocates under its run-time policy, observes, resets or ends an owned domain, without a retained loan and with its provider");
  if (!callerSupplied && !received && ((backing != "borrowed" && backing != "owned" && backing != "none") || (growth != "fixed" && growth != "growable-nonrelocating")))
    return op.emitOpError("requires resolved backing (borrowed|owned|none|caller-supplied|received) and growth (fixed|growable-nonrelocating) policies");
  if (backing == "borrowed" && (growth != "fixed" || !relation || *relation != "Borrowed" || !nonZero(op.getRetainedBorrow())))
    return op.emitOpError("borrowed backing is fixed, Borrowed and retains its incoming borrow");
  if (backing == "owned" && (!relation || *relation != "Owned" || !present(op.getProviderPlan())))
    return op.emitOpError("owned backing is Owned and names its resolved provider plan");
  // MD-136: the empty default owns its domain, borrows nothing and names its
  // frozen provider plan (absent, or the interim hosted mapping).
  if (backing == "none" && (!relation || *relation != "Owned" || nonZero(op.getRetainedBorrow()) || !present(op.getProviderPlan())))
    return op.emitOpError("an empty default Arena is Owned, retains no borrow and names its provider plan");
  if (!nonZero(op.getDomain()) || !present(op.getOrigin()) || !present(op.getAuthority()) ||
      !present(op.getStability()) || !present(op.getSpace()))
    return op.emitOpError("requires its Arena domain and canonical storage classification");
  if (failed(sec::detail::verifyAddressStability(op, *op.getStability())))
    return failure();
  // P19 sections 9-10,18 and storage.md sections 9,13-16: populated
  // attributes must still describe the canonical, nonrelocating Arena contract.
  StringRef origin = *op.getOrigin(), authority = *op.getAuthority();
  StringRef stability = *op.getStability(), space = *op.getSpace();
  if (origin != "Arena" || (stability != "Stable" && stability != "Fixed") ||
      (space != "ordinary" && space != "mmio" && !space.starts_with("target:")))
    return op.emitOpError("requires canonical storage classification: Arena origin, nonrelocating backing and a resolved memory space");
  if (authority != "EnclosingObject" && authority != "StaticDomain" &&
      authority != "ThreadDomain" && authority != "Arena" &&
      authority != "OwningValue" && authority != "ExternalOwner" &&
      authority != "Platform" && authority != "None")
    return op.emitOpError("requires canonical storage classification: resolved reclamation authority");
  if (backing == "none" && authority != "None")
    return op.emitOpError("with no backing has no backing reclamation authority");
  auto stateBefore = op.getStateBefore();
  uint32_t stateAfter = op.getStateAfter();
  auto epochBefore = op.getEpochBefore(), epochAfter = op.getEpochAfter();
  StringRef transition = op.getTransition() ? *op.getTransition() : StringRef();
  switch (shape) {
  case Shape::Create:
    if (stateBefore || stateAfter == 0 || epochBefore || !nonZero(epochAfter) || transition != "establish-domain")
      return op.emitOpError("creation establishes a fresh domain, its first state version and initial epoch");
    break;
  case Shape::Allocate:
    if (!nonZero(stateBefore) || stateAfter == 0 || *stateBefore == stateAfter || !nonZero(epochBefore) ||
        epochBefore != epochAfter || transition != "none")
      return op.emitOpError("allocation advances the state version and preserves the validity epoch");
    break;
  case Shape::Reset:
    if (!nonZero(stateBefore) || stateAfter == 0 || *stateBefore == stateAfter || !nonZero(epochBefore) ||
        !nonZero(epochAfter) || epochBefore == epochAfter || transition != "advance-epoch")
      return op.emitOpError("Reset advances the state version and the validity epoch");
    break;
  case Shape::Terminal:
    if (!nonZero(stateBefore) || stateAfter == 0 || *stateBefore == stateAfter || !nonZero(epochBefore) ||
        epochAfter || transition != "end-domain")
      return op.emitOpError("Release ends the domain without publishing another epoch");
    break;
  case Shape::Observe:
    if (!nonZero(stateBefore) || *stateBefore != stateAfter || !nonZero(epochBefore) || epochBefore != epochAfter ||
        transition != "none" || present(op.getDependencyProof()))
      return op.emitOpError("a headroom observation changes no state version, epoch or storage and claims no dependency legality");
    break;
  }
  if ((shape == Shape::Reset || shape == Shape::Terminal) && !present(op.getDependencyProof()))
    return op.emitOpError("requires resolved dependency legality (no live strong dependency)");
  return success();
}

// verifyChecked requires the candidate/failed/AllocationError convention
// with atomic failure (sections 111-114).
template <typename Op>
LogicalResult verifyChecked(Op op) {
  if (!op.getFailureAtomic() || !isAllocationErrorType(op.getError().getType()))
    return op.emitOpError("produces candidate, failed and core::AllocationError with atomic failure");
  return success();
}

// verifyCandidateReference requires a dynamic-epoch reference fact of the
// Arena domain and its current epoch (sections 113-114, 122).
template <typename Op>
LogicalResult verifyCandidateReference(Op op) {
  auto facts = op->template getAttrOfType<DictionaryAttr>("sec.reference");
  auto integer = [&](StringRef key) -> int64_t {
    auto value = facts ? facts.template getAs<IntegerAttr>(key) : IntegerAttr{};
    return value ? value.getInt() : 0;
  };
  auto text = [&](StringRef key) -> StringRef {
    auto value = facts ? facts.template getAs<StringAttr>(key) : StringAttr{};
    return value ? value.getValue() : StringRef();
  };
  if (!facts || text("validity_policy") != "dynamic-epoch" || text("provenance") != "arena" ||
      integer("invalidation_domain") != int64_t(*op.getDomain()) ||
      !op.getEpochAfter() || integer("epoch_dependency") != int64_t(*op.getEpochAfter()))
    return op.emitOpError("candidate reference must retain its Arena domain and current epoch (sec.reference)");
  if (!present(op.getLayoutPlan()) || !present(op.getDefaultPlan()) || !present(op.getCapacityPlan()))
    return op.emitOpError("requires resolved layout, default and capacity plans for T");
  return success();
}
} // namespace

LogicalResult ArenaCreateDefaultOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Create)))
    return failure();
  if (getBackingKind() != "none" || !getCapacityPlan() || *getCapacityPlan() != "empty-default")
    return emitOpError("creates an Arena with no backing and the empty-default capacity plan");
  if (!isa<ArenaType>(getArena().getType()))
    return emitOpError("produces one owned !sec.arena");
  return success();
}

LogicalResult ArenaCreateBorrowedOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Create)))
    return failure();
  // sec-lower-references gives the borrow its {data, len} descriptor.
  auto slice = dyn_cast<SliceMutType>(getBacking().getType());
  auto view = dyn_cast<LLVM::LLVMStructType>(getBacking().getType());
  bool lowered = view && !view.isIdentified() && view.getBody().size() == 2 && isa<LLVM::LLVMPointerType>(view.getBody()[0]) &&
                 isa<IntegerType>(view.getBody()[1]);
  if ((!lowered && (!slice || !isByte(slice.getElementType()))) || getBackingKind() != "borrowed")
    return emitOpError("transfers one mutable byte-slice borrow into borrowed backing");
  if (!isa<ArenaType>(getArena().getType()))
    return emitOpError("produces one owned !sec.arena");
  if (nonZero(getParentStorage()) != nonZero(getParentDomain()) || nonZero(getParentDomain()) != nonZero(getParentEpoch()))
    return emitOpError("a nested child names parent storage, domain and epoch together");
  if (nonZero(getParentDomain()) && *getParentDomain() == *getDomain())
    return emitOpError("a nested child has a domain distinct from its parent");
  return success();
}

// The byte capacity is uint, or after scalar-layout resolution the plan's
// unsigned (or checked-integer signless) carrier of it.
static bool isCapacityType(Type type) {
  return isa<UIntType>(type) || (isa<IntegerType>(type) && !type.isSignedInteger());
}

template <typename Op>
static LogicalResult verifyOwnedCreation(Op op, bool growable) {
  if (failed(verifyArenaFacts(op, Shape::Create)) || failed(verifyChecked(op)))
    return failure();
  if (!isCapacityType(op.getCapacity().getType()) || !isa<AllocContextType>(op.getContext().getType()) ||
      op.getBackingKind() != "owned" || !present(op.getCapacityPlan()))
    return op.emitOpError("takes a uint byte capacity, the selected !sec.alloc_context and a capacity plan");
  if (growable != (op.getGrowthKind() == "growable-nonrelocating"))
    return op.emitOpError("has an inconsistent growth policy");
  if (!isa<ArenaType>(op.getArena().getType()))
    return op.emitOpError("produces a candidate !sec.arena");
  return success();
}

LogicalResult ArenaCreateOwnedFixedOp::verify() { return verifyOwnedCreation(*this, false); }
LogicalResult ArenaCreateGrowableOp::verify() { return verifyOwnedCreation(*this, true); }

LogicalResult ArenaNewOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Allocate)) || failed(verifyChecked(*this)))
    return failure();
  if (!isArenaPlace(getArena().getType()) || !isa<RefMutType>(getReference().getType()))
    return emitOpError("allocates through a writable Arena Place into one !sec.ref_mut<T>");
  return verifyCandidateReference(*this);
}

LogicalResult ArenaAllocOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Allocate)) || failed(verifyChecked(*this)))
    return failure();
  if (!isArenaPlace(getArena().getType()) || !isa<UIntType>(getCount().getType()) || !isa<SliceMutType>(getSlice().getType()))
    return emitOpError("allocates uint count elements through a writable Arena Place into !sec.slice_mut<T>");
  return verifyCandidateReference(*this);
}

LogicalResult ArenaResetOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Reset)))
    return failure();
  if (!isArenaPlace(getArena().getType()))
    return emitOpError("resets through a writable Arena Place");
  // MD-140 (v15 section 11): one panic outcome, a known advance form whose
  // eliminations carry proof provenance, and a resolved logical width.
  StringRef form = getEpochAdvance();
  bool proof = getEpochProof() && !getEpochProof()->empty();
  if (form == "checked") {
    if (proof)
      return emitOpError("checked epoch advance carries no elimination proof");
  } else if (form == "proven-bounded" || form == "metadata-eliminated") {
    if (!proof)
      return emitOpError("epoch advance ") << form << " requires proof provenance (epoch_proof)";
  } else {
    return emitOpError("epoch_advance must be checked, proven-bounded or metadata-eliminated");
  }
  uint32_t width = getEpochWidth();
  if (width != 8 && width != 16 && width != 32 && width != 64)
    return emitOpError("epoch_width must be a resolved logical width of 8, 16, 32 or 64 bits");
  if (getExhaustionReason() != "panic.arena-epoch-exhaustion")
    return emitOpError("exhaustion_reason must be the registered panic.arena-epoch-exhaustion");
  return success();
}

// MD-153: the read-only headroom observation reads a readable Arena Place
// and produces one i1 from the runtime predicate at a resolved logical width.
LogicalResult ArenaHasResetHeadroomOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Observe)))
    return failure();
  auto place = dyn_cast<PlaceType>(getArena().getType());
  if (!place || !isa<ArenaType>(place.getElementType()) ||
      (place.getAuthority().getValue() != "ro" && place.getAuthority().getValue() != "rw"))
    return emitOpError("observes through a readable Arena Place");
  if (getHeadroomQuery() != "runtime-predicate")
    return emitOpError("headroom_query must be runtime-predicate");
  uint32_t width = getEpochWidth();
  if (width != 8 && width != 16 && width != 32 && width != 64)
    return emitOpError("epoch_width must be a resolved logical width of 8, 16, 32 or 64 bits");
  if (!getHeadroomProof().starts_with("has-reset-headroom@"))
    return emitOpError("headroom_proof must name its has-reset-headroom@ provenance");
  return success();
}

LogicalResult ArenaReleaseOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Terminal)))
    return failure();
  if (!isa<ArenaType>(getArena().getType()))
    return emitOpError("consumes one owned !sec.arena");
  return success();
}

LogicalResult ArenaDestroyOp::verify() {
  if (failed(verifyArenaFacts(*this, Shape::Terminal)))
    return failure();
  if (!isa<ArenaType>(getArena().getType()) || getDestructionPlan().empty() || getCause().empty())
    return emitOpError("consumes one owned !sec.arena with its destruction plan and cause");
  return success();
}

template <typename Op>
static LogicalResult verifyContextProducer(Op op) {
  if (failed(requireArenaSchema(op)))
    return failure();
  if (!isa<AllocContextType>(op.getContext().getType()) || op.getOriginPlan().empty())
    return op.emitOpError("produces one !sec.alloc_context with its resolved origin plan");
  return success();
}

LogicalResult AllocContextFromArenaOp::verify() {
  if (failed(verifyContextProducer(*this)))
    return failure();
  if (!isArenaPlace(getArena().getType()) || getArenaDomain() == 0)
    return emitOpError("selects explicitly named writable Arena authority and its domain");
  return success();
}
LogicalResult AllocContextTargetOp::verify() { return verifyContextProducer(*this); }
LogicalResult AllocContextAbsentOp::verify() {
  if (failed(verifyContextProducer(*this)))
    return failure();
  for (Operation *user : getContext().getUsers()) {
    auto name = user->getAttrOfType<FlatSymbolRefAttr>("callee");
    auto callee = name ? SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(user, name) : func::FuncOp();
    if (!callee || !(callee->hasAttr("sec.callable_slot") || callee->hasAttr("sec.dispatched_callee")))
      return emitOpError("is only passed to a call through a function value");
  }
  return success();
}
LogicalResult AllocContextCompilerLocalOp::verify() { return verifyContextProducer(*this); }

// Section 123: the ordered Sec Arena resource. Standard Allocate/Free alone
// do not describe Reset, so Reset is a read and write of the resource.
namespace sec::detail {
// TypeID requires a named namespace for the resource singleton.
struct ArenaResource : public SideEffects::Resource::Base<ArenaResource> {
  StringRef getName() const final { return "<SecArena>"; }
};
} // namespace sec::detail

namespace {
using sec::detail::ArenaResource;

using EffectList = SmallVectorImpl<SideEffects::EffectInstance<MemoryEffects::Effect>>;

void arenaEffects(EffectList &effects, std::initializer_list<MemoryEffects::Effect *> kinds) {
  for (MemoryEffects::Effect *kind : kinds)
    effects.emplace_back(kind, ArenaResource::get());
}
} // namespace

void ArenaCreateDefaultOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Allocate::get(), MemoryEffects::Write::get()});
}
void ArenaCreateBorrowedOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Allocate::get(), MemoryEffects::Write::get()});
}
void ArenaCreateOwnedFixedOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Allocate::get(), MemoryEffects::Write::get()});
}
void ArenaCreateGrowableOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Allocate::get(), MemoryEffects::Write::get()});
}
void ArenaNewOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get(), MemoryEffects::Write::get(), MemoryEffects::Allocate::get()});
}
void ArenaAllocOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get(), MemoryEffects::Write::get(), MemoryEffects::Allocate::get()});
}
void ArenaResetOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get(), MemoryEffects::Write::get()});
}
void ArenaHasResetHeadroomOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get()});
}
void ArenaReleaseOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get(), MemoryEffects::Free::get()});
}
void ArenaDestroyOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get(), MemoryEffects::Free::get()});
}
void AllocContextFromArenaOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get()});
}
void AllocContextTargetOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get()});
}
void AllocContextCompilerLocalOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Read::get()});
}

// MD-136 / arena.md section 131(3)-(4),(15): a per-element constructor must
// not become a template copy, arbitrary user call, context lookup or recursion.
namespace {
LogicalResult verifyDefaultFactory(func::FuncOp factory, llvm::SmallPtrSetImpl<Operation *> &active) {
  auto marked = factory->getAttrOfType<BoolAttr>("sec.default_factory");
  auto allocation = factory->getAttrOfType<StringAttr>("sec.may_allocate");
  auto context = factory->getAttrOfType<BoolAttr>("sec.requires_allocation_context");
  auto external = factory->getAttrOfType<BoolAttr>("sec.extern");
  auto unsafe = factory->getAttrOfType<BoolAttr>("sec.unsafe");
  if (!factory.isPrivate() || !marked || !marked.getValue() || !allocation || allocation.getValue() != "allocation-free" ||
      (context && context.getValue()) || (external && external.getValue()) ||
      (unsafe && unsafe.getValue()) || factory->hasAttr("sec.abi") ||
      factory.getNumArguments() != 0 || factory.getNumResults() != 1 ||
      factory.getBody().getBlocks().size() != 1 || !active.insert(factory.getOperation()).second)
    return factory.emitOpError("requires an acyclic, internal allocation-free default factory with no parameters or context");
  for (Operation &step : factory.getBody().front()) {
    StringRef name = step.getName().getStringRef();
    if (auto repeat = dyn_cast<ArrayDefaultEachOp>(step)) {
      auto child = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(repeat, repeat.getCalleeAttr());
      if (!child || failed(verifyDefaultFactory(child, active)))
        return factory.emitOpError("has an invalid nested default factory");
    } else if (name != "func.return" && name != "sec.const.int" && name != "sec.const.bool" &&
               name != "sec.const.float" && name != "sec.const.decimal" && name != "sec.const.string" &&
               name != "sec.enum.constant" && name != "sec.struct.construct" && name != "sec.union.construct" && name != "sec.array.default" &&
               name != "sec.array.fill" && name != "sec.dynamic_array.empty" && name != "sec.arena.create_default")
      return step.emitOpError("is not a canonical default construction operation");
  }
  active.erase(factory.getOperation());
  return success();
}
} // namespace

// Own stored fields, never borrowed referents, determine whether this repeat
// needs fresh Arena construction (arena.md section 131(3)-(4)).
static bool containsDefaultArena(Type type) {
  if (isa<ArenaType>(type)) return true;
  if (auto t = dyn_cast<NamedType>(type)) return containsDefaultArena(t.getBase());
  if (auto t = dyn_cast<DistinctType>(type)) return containsDefaultArena(t.getBase());
  if (auto t = dyn_cast<ArrayType>(type)) return t.getLength().getValue() != "0" && containsDefaultArena(t.getElementType());
  if (auto t = dyn_cast<UnionType>(type)) {
    for (Attribute a : t.getVariants()) {
      auto v = cast<UnionVariantAttr>(a);
      if (v.getPayload() && containsDefaultArena(v.getPayload())) return true;
      for (Attribute f : v.getFields()) if (containsDefaultArena(cast<UnionFieldAttr>(f).getType())) return true;
    }
  }
  if (auto t = dyn_cast<StructType>(type)) {
    for (Attribute f : t.getFields()) if (containsDefaultArena(cast<StructFieldAttr>(f).getType())) return true;
  }
  return false;
}

LogicalResult ArrayDefaultEachOp::verify() {
  if (failed(requireArenaSchema(*this))) return failure();
  Type resultType = getResult().getType();
  while (true) {
    if (auto t = dyn_cast<NamedType>(resultType)) resultType = t.getBase();
    else if (auto t = dyn_cast<DistinctType>(resultType)) resultType = t.getBase();
    else break;
  }
  auto array = dyn_cast<ArrayType>(resultType);
  if (!array || array.getLength().getValue() == "0" || !containsDefaultArena(array.getElementType()))
    return emitOpError("requires a nonempty Arena-bearing fixed array");
  auto factory = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(*this, getCalleeAttr());
  if (!factory || factory.getNumResults() != 1 || factory.getResultTypes()[0] != array.getElementType())
    return emitOpError("requires its element-typed canonical default factory");
  llvm::SmallPtrSet<Operation *, 8> active;
  return verifyDefaultFactory(factory, active);
}
void ArrayDefaultEachOp::getEffects(EffectList &effects) {
  arenaEffects(effects, {MemoryEffects::Allocate::get(), MemoryEffects::Write::get()});
}
