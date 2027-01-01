// Verifiers of the schema-20 raw-pointer and inline-assembly boundary
// operations.
//
// Rules:
//   - rules/memory/raw_pointers.md — §§ 9, 17(7), 32-33
//   - rules/memory/layout.md — § 20(6)
//   - rules/platform/inline_assembly.md — §§ 9, 18, 22-27, 29, 37-40, 73

#include "sec/Dialect/Sec/AsmRegisters.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "llvm/ADT/StringSet.h"

using namespace mlir;
using namespace sec;

namespace {
LogicalResult requireRawPointerSchema(Operation *op, StringRef what = "raw-pointer operations") {
  // An access through a lowering pass's typed address is no source operation.
  if (isa<RawPtrReadOp, RawPtrWriteOp>(op) && op->getOperand(0).getDefiningOp<LoweredTypedAddressOp>())
    return success();
  auto module = op->getParentOfType<ModuleOp>();
  auto version = module
      ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 20)
    return op->emitOpError() << what << " require schema 20";
  return success();
}

// The target-sized uint, or the unsigned carrier scalar resolution gives it
// at the plan's index width.
bool isTargetUInt(Operation *op, Type type) {
  if (isa<UIntType>(type))
    return true;
  auto integer = dyn_cast<IntegerType>(type);
  auto module = op->getParentOfType<ModuleOp>();
  if (!integer || !integer.isUnsigned() || !module)
    return false;
  auto width = DataLayout(module).getTypeSizeInBits(IndexType::get(op->getContext()));
  return !width.isScalable() && integer.getWidth() == width.getFixedValue();
}

// The logical width of a direct register operand: a fixed-width integer or
// a raw pointer at the plan's pointer width. Target-sized int/uint are not
// fixed-width operands (§ 25); 0 marks any other type (§§ 22, 26).
unsigned operandWidth(Operation *op, Type type) {
  if (auto integer = dyn_cast<IntegerType>(type))
    return integer.getWidth();
  if (isa<RawPtrType>(type)) {
    auto module = op->getParentOfType<ModuleOp>();
    if (!module)
      return 0;
    auto width = DataLayout(module).getTypeSizeInBits(IndexType::get(op->getContext()));
    return width.isScalable() ? 0 : width.getFixedValue();
  }
  return 0;
}

// An operand in a place that the compiler chooses. The address classes are
// inputs of the pointer's width; reg takes each width that a register of the
// target has a name for (inline_assembly.md §§ 24, 26, 158.7).
LogicalResult verifyOperandClass(AsmOp op, StringRef target, StringRef arch, StringRef name, Type type, StringRef role) {
  if (name != "reg") {
    if (role != "input" || !isa<RawPtrType>(type))
      return op.emitOpError() << role << " " << name << " requires a raw pointer input, not " << type;
    return success();
  }
  bool floating = type.isF32() || type.isF64();
  unsigned width = floating ? type.getIntOrFloatBitWidth() : operandWidth(op, type);
  if (!llvm::is_contained(asmRegisterWidths(arch, floating), width))
    return op.emitOpError() << role << " reg cannot carry " << type << " on " << target;
  return success();
}

// Every name of the template stands for one thing, and every declared memory
// range, symbol and bound is well formed (inline_assembly.md § 158).
LogicalResult verifySections(AsmOp op) {
  llvm::StringSet<> names;
  auto declare = [&](StringRef name) -> LogicalResult {
    if (!name.empty() && !names.insert(name).second)
      return op.emitOpError() << "alias '" << name << "' is declared twice";
    return success();
  };
  for (auto [aliases, registers] : {std::pair(op.getInputAliasesAttr(), op.getInputs()), std::pair(op.getOutputAliasesAttr(), op.getOutputs())}) {
    if (!aliases)
      continue;
    if (aliases.size() != registers.size())
      return op.emitOpError("requires one alias, possibly empty, for each input and output");
    for (StringRef name : aliases.getAsValueRange<StringAttr>())
      if (failed(declare(name)))
        return failure();
  }
  if (auto immediates = op.getImmediatesAttr())
    for (NamedAttribute immediate : immediates) {
      if (!isa<IntegerAttr>(immediate.getValue()))
        return op.emitOpError() << "immediate '" << immediate.getName().getValue() << "' is not an integer";
      if (failed(declare(immediate.getName())))
        return failure();
    }
  if (auto symbols = op.getSymbolsAttr())
    for (NamedAttribute symbol : symbols) {
      if (!isa<FlatSymbolRefAttr>(symbol.getValue()))
        return op.emitOpError() << "symbol '" << symbol.getName().getValue() << "' is not a reference";
      if (failed(declare(symbol.getName())))
        return failure();
    }
  if (auto memory = op.getMemoryAttr())
    for (auto [index, access] : llvm::enumerate(memory.getAsValueRange<StringAttr>())) {
      if (access != "read" && access != "write" && access != "readwrite")
        return op.emitOpError() << "memory access '" << access << "' is not read, write or readwrite";
      size_t at = op.getInputs().size() + 2 * index;
      if (!isa<RawPtrType>(op.getOperand(at).getType()) ||
          !isa<IntType, UIntType, IntegerType>(op.getOperand(at + 1).getType()))
        return op.emitOpError() << "memory " << access << " requires a raw pointer and a size in bytes";
    }
  if (op.getStack() && int64_t(*op.getStack()) < 0)
    return op.emitOpError("requires a stack bound that is not negative");
  if (op.getNoreturn()) {
    if (op.getNumResults() != 0)
      return op.emitOpError("with noreturn cannot have an output");
    Operation *last = &op->getBlock()->back();
    if (last == op || last->getNumSuccessors() != 0 || isa<func::ReturnOp>(last))
      return op.emitOpError("with noreturn cannot continue to other Sec code");
  }
  return success();
}

LogicalResult verifyRegisters(AsmOp op, StringRef target, StringRef arch, ArrayAttr registers, TypeRange types, StringRef role) {
  SmallVector<AsmRegister> seen;
  for (auto [attribute, type] : llvm::zip_equal(registers, types)) {
    StringRef name = cast<StringAttr>(attribute).getValue();
    if (isAsmOperandClass(name)) {
      if (failed(verifyOperandClass(op, target, arch, name, type, role)))
        return failure();
      continue;
    }
    AsmRegister found = resolveAsmRegister(arch, name);
    if (found.kind != AsmRegister::General && found.kind != AsmRegister::ScalarFloat)
      return op.emitOpError() << role << " register '" << name << "' is not an operand register of " << target;
    if (llvm::any_of(seen, [&](const AsmRegister &other) { return asmRegistersOverlap(found, other); }))
      return op.emitOpError() << role << " register '" << name << "' is listed twice";
    seen.push_back(found);
    if (isa<IntType, UIntType, sec::FloatType>(type))
      return op.emitOpError() << role << " " << name << " uses target-sized " << type
                              << "; asm operands have a fixed width (inline_assembly.md § 25)";
    if (found.kind == AsmRegister::ScalarFloat) {
      if (!type.isF32() && !type.isF64())
        return op.emitOpError() << role << " " << name << " requires float32 or float64, not " << type;
      if (found.bits != 128 && type.getIntOrFloatBitWidth() != found.bits)
        return op.emitOpError() << role << " " << name << " is " << found.bits << " bits but its operand is " << type;
      continue;
    }
    unsigned logical = operandWidth(op, type);
    if (logical == 0)
      return op.emitOpError() << role << " " << name << " cannot carry " << type << " as a direct register operand";
    if (logical != found.bits)
      return op.emitOpError() << role << " " << name << " is " << found.bits << " bits but its operand " << type
                              << " is " << logical << " bits; asm performs no implicit width conversion";
  }
  return success();
}

// A scalar pointee the native track moves as one machine value; after scalar
// resolution the value may carry its resolved builtin integer or float.
// A named type has no bits of its own (layout.md § 18), so a named pointee
// is its base.
Type pointeeCarrier(Type type) {
  while (auto named = dyn_cast<NamedType>(type))
    type = named.getBase();
  return type;
}

bool isScalarPointee(Type type) {
  type = pointeeCarrier(type);
  // Plain-data structs and fixed arrays move as their placed bytes; the
  // Semantic IR admits only those whose every part is plain data.
  if (isa<StructType, ArrayType, ResultType, UnionType, CharType, RuneType, StringType,
          DecimalType, Decimal128Type, ArenaType>(type))
    return true;
  if (isa<EnumType, RegisterType>(type))
    return true;
  return isa<IntType, UIntType, sec::FloatType, IntegerType, RawPtrType>(type) || isBinaryFloat(type);
}

// The value of a raw access is the pointee type, or its resolved carrier.
bool carriesPointee(Type pointee, Type value) {
  if (pointee == value)
    return true;
  pointee = pointeeCarrier(pointee);
  value = pointeeCarrier(value);
  if (pointee == value)
    return true;
  if (isa<IntType, UIntType>(pointee))
    return isa<IntegerType>(value);
  // A fixed-width pointee and its signless storage carrier share the width.
  // bool (i1) is stored in a byte slot.
  if (auto fixed = dyn_cast<IntegerType>(pointee))
    if (auto carrier = dyn_cast<IntegerType>(value))
      return fixed.getWidth() == carrier.getWidth() ||
             (fixed.getWidth() == 1 && carrier.getWidth() == 8);
  if (isa<sec::FloatType>(pointee))
    return isa<Float64Type>(value);
  if (auto integer = dyn_cast<IntegerType>(value)) {
    if (isa<CharType>(pointee))
      return integer.getWidth() == 8;
    if (isa<RuneType>(pointee))
      return integer.getWidth() == 32;
  }
  // A decimal is carried as its {coefficient, scale} LLVM struct once
  // sec-lower-decimals has run.
  if (isa<DecimalType, Decimal128Type>(pointee))
    return value.getDialect().getNamespace() == "llvm";
  // Scalar resolution rewrites the field and element types of a stored
  // aggregate but not the pointee inside !sec.raw_ptr: match structurally.
  if (auto structType = dyn_cast<StructType>(pointee)) {
    auto other = dyn_cast<StructType>(value);
    if (!other || other.getIdentity() != structType.getIdentity() ||
        other.getFields().size() != structType.getFields().size())
      return false;
    for (auto [field, resolved] : llvm::zip(structType.getFields(), other.getFields()))
      if (!carriesPointee(cast<StructFieldAttr>(field).getType(), cast<StructFieldAttr>(resolved).getType()))
        return false;
    return true;
  }
  if (auto array = dyn_cast<ArrayType>(pointee)) {
    auto other = dyn_cast<ArrayType>(value);
    return other && other.getLength() == array.getLength() &&
           carriesPointee(array.getElementType(), other.getElementType());
  }
  // An integer enum is carried as its resolved integer carrier.
  if (auto enumType = dyn_cast<EnumType>(pointee))
    return carriesPointee(enumType.getUnderlying(), value) ||
           (isa<EnumType>(value) && cast<EnumType>(value).getIdentity() == enumType.getIdentity());
  if (auto result = dyn_cast<ResultType>(pointee)) {
    auto other = dyn_cast<ResultType>(value);
    return other && carriesPointee(result.getSuccessType(), other.getSuccessType()) &&
           carriesPointee(result.getErrorType(), other.getErrorType());
  }
  if (auto union_ = dyn_cast<UnionType>(pointee)) {
    auto other = dyn_cast<UnionType>(value);
    return other && other.getIdentity() == union_.getIdentity();
  }
  return false;
}

// A target-sized signed count: !sec.int or its resolved index-width carrier.
bool isTargetInt(Operation *op, Type type) {
  if (isa<IntType>(type))
    return true;
  auto integer = dyn_cast<IntegerType>(type);
  auto module = op->getParentOfType<ModuleOp>();
  if (!integer || integer.isUnsigned() || !module)
    return false;
  auto width = DataLayout(module).getTypeSizeInBits(IndexType::get(op->getContext()));
  return !width.isScalable() && integer.getWidth() == width.getFixedValue();
}

LogicalResult requireScalarRawPointer(Operation *op, Type type) {
  auto pointer = dyn_cast<RawPtrType>(type);
  if (!pointer || !isScalarPointee(pointer.getElementType()))
    return op->emitOpError("requires a !sec.raw_ptr to a scalar or plain-data pointee");
  return success();
}

// A volatile access moves the whole pointee in one machine access of its exact
// width (volatile.md §§ 14-15, 37). The lowering checks target-sized pointees.
LogicalResult verifyVolatile(Operation *op, Type pointer, Type value, uint32_t bytes) {
  if (failed(requireRawPointerSchema(op, "volatile operations")) || failed(requireScalarRawPointer(op, pointer)))
    return failure();
  Type pointee = cast<RawPtrType>(pointer).getElementType();
  if (!carriesPointee(pointee, value))
    return op->emitOpError("must move the pointee type");
  if (bytes != 1 && bytes != 2 && bytes != 4 && bytes != 8)
    return op->emitOpError("requires one access of 1, 2, 4 or 8 bytes");
  while (auto named = dyn_cast<NamedType>(pointee))
    pointee = named.getBase();
  if (isa<StringType, DecimalType, Decimal128Type, StructType, ArrayType, ResultType, UnionType>(pointee))
    return op->emitOpError("requires a pointee with one physical access");
  if (pointee.isIntOrFloat() && std::max(8u, pointee.getIntOrFloatBitWidth()) != bytes * 8)
    return op->emitOpError("requires the exact width of its pointee");
  return success();
}
} // namespace

// The contract is resolved against the module's target: integers and pointers
// have exactly their register's width, scalar f32/f64 use the target's scalar
// floating-point registers, and a clobber is any register or "memory".
LogicalResult AsmOp::verify() {
  if (failed(requireRawPointerSchema(*this, "inline asm operations")))
    return failure();
  if (getText().empty())
    return emitOpError("requires assembly text");
  size_t ranges = getMemory() ? getMemory()->size() : 0;
  if (getInputs().size() + 2 * ranges != getOperands().size() || getOutputs().size() != getResults().size())
    return emitOpError("requires one input per operand, two operands per memory range and one output per result");
  auto module = (*this)->getParentOfType<ModuleOp>();
  auto attribute = [&](StringRef name) {
    auto value = module ? module->getAttrOfType<StringAttr>(name) : StringAttr();
    return value ? value.getValue() : StringRef("<none>");
  };
  StringRef arch = attribute("sec.target_arch");
  std::string target = (attribute("sec.target_os") + "/" + arch).str();
  if (!hasAsmRegisters(arch))
    return emitOpError() << "target " << target << " has no inline assembly";
  if (failed(verifyRegisters(*this, target, arch, getInputs(), TypeRange(getOperands().take_front(getInputs().size())), "input")) ||
      failed(verifyRegisters(*this, target, arch, getOutputs(), getResults().getTypes(), "output")) ||
      failed(verifySections(*this)))
    return failure();
  llvm::StringSet<> seen;
  for (Attribute clobber : getClobbers()) {
    StringRef name = cast<StringAttr>(clobber).getValue();
    if (resolveAsmRegister(arch, name).kind == AsmRegister::Unknown)
      return emitOpError() << "clobber '" << name << "' is not a register of " << target << ", memory or flags";
    if (!seen.insert(name).second)
      return emitOpError() << "clobber '" << name << "' is listed twice";
  }
  return success();
}

// string.Ptr is RawPtr[byte] over a builtin string value.
LogicalResult StringDataPtrOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  auto byte = pointer ? dyn_cast<IntegerType>(pointer.getElementType()) : IntegerType{};
  if (!isa<StringType>(getSource().getType()) || !byte || byte.getWidth() != 8 || !byte.isUnsigned())
    return emitOpError("requires a !sec.string value and a !sec.raw_ptr<ui8> result");
  return success();
}

// uint(ptr) keeps the whole address: the result is the target-sized uint,
// which has the pointer width on every admitted target (§ 9(2), (4)).
LogicalResult RawPtrToUIntOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  if (!isa<RawPtrType>(getPointer().getType()) || !isTargetUInt(*this, getAddress().getType()))
    return emitOpError("requires a !sec.raw_ptr operand and a !sec.uint result");
  return success();
}

// Two raw pointers of the same type compare for equality only (§ 16).
LogicalResult RawPtrCmpOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  if (!isa<RawPtrType>(getLhs().getType()) || getLhs().getType() != getRhs().getType())
    return emitOpError("requires two !sec.raw_ptr operands of the same type");
  if (getPredicate() != "eq" && getPredicate() != "ne")
    return emitOpError("admits only the eq and ne predicates");
  return success();
}

LogicalResult RawPtrReadOp::verify() {
  if (failed(requireRawPointerSchema(*this)) || failed(requireScalarRawPointer(*this, getPointer().getType())))
    return failure();
  if (!carriesPointee(cast<RawPtrType>(getPointer().getType()).getElementType(), getValue().getType()))
    return emitOpError("must yield the pointee type");
  return success();
}

LogicalResult RawPtrWriteOp::verify() {
  if (failed(requireRawPointerSchema(*this)) || failed(requireScalarRawPointer(*this, getPointer().getType())))
    return failure();
  if (!carriesPointee(cast<RawPtrType>(getPointer().getType()).getElementType(), getValue().getType()))
    return emitOpError("must store the pointee type");
  return success();
}

LogicalResult VolatileReadOp::verify() {
  return verifyVolatile(*this, getPointer().getType(), getValue().getType(), getAccessBytes());
}

LogicalResult VolatileWriteOp::verify() {
  return verifyVolatile(*this, getPointer().getType(), getValue().getType(), getAccessBytes());
}

LogicalResult RawPtrOffsetOp::verify() {
  if (failed(requireRawPointerSchema(*this)) || failed(requireScalarRawPointer(*this, getPointer().getType())))
    return failure();
  if (!isTargetInt(*this, getCount().getType()) || getResult().getType() != getPointer().getType())
    return emitOpError("moves a raw pointer by a target-sized int and keeps its type");
  return success();
}

LogicalResult RawPtrAddBytesOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  auto byte = pointer ? dyn_cast<IntegerType>(pointer.getElementType()) : IntegerType{};
  if (!byte || byte.getWidth() != 8 || !byte.isUnsigned())
    return emitOpError("requires a !sec.raw_ptr<ui8>");
  if (!isTargetInt(*this, getCount().getType()) || getResult().getType() != getPointer().getType())
    return emitOpError("moves a raw pointer by a target-sized int and keeps its type");
  return success();
}

LogicalResult RawPtrDifferenceOp::verify() {
  if (failed(requireRawPointerSchema(*this)) || failed(requireScalarRawPointer(*this, getLhs().getType())))
    return failure();
  if (getLhs().getType() != getRhs().getType() || !isTargetInt(*this, getResult().getType()))
    return emitOpError("compares two raw pointers of one type and returns a target-sized int");
  return success();
}

LogicalResult RawPtrFromUIntOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  if (!isTargetUInt(*this, getAddress().getType()) || !isa<RawPtrType>(getPointer().getType()))
    return emitOpError("converts a target-sized uint to a !sec.raw_ptr");
  return success();
}

LogicalResult StorageAddressOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  Type element;
  if (auto storage = dyn_cast<StorageType>(getStorage().getType()))
    element = storage.getElementType();
  else if (auto memref = dyn_cast<MemRefType>(getStorage().getType()); memref && memref.getRank() == 0)
    element = memref.getElementType();
  // A decimal slot is already its LLVM stack slot (sec-lower-decimals).
  else if (getStorage().getType().getDialect().getNamespace() == "llvm" && pointer &&
           isa<DecimalType, Decimal128Type>(pointeeCarrier(pointer.getElementType())))
    return success();
  // `.Ptr` of a fixed array addresses its first element.
  if (auto array = dyn_cast_or_null<ArrayType>(element); array && pointer &&
      !carriesPointee(pointer.getElementType(), element))
    element = array.getElementType();
  if (!pointer || !element || !isScalarPointee(pointer.getElementType()) ||
      !carriesPointee(pointer.getElementType(), element))
    return emitOpError("takes a plain-data local's storage and returns !sec.raw_ptr of its element");
  return success();
}

LogicalResult LoweredTypedAddressOp::verify() {
  // The address a source raw pointer holds, for a reference formed from it.
  if (isa<RawPtrType>(getAddress().getType()) && getPointer().getType().getDialect().getNamespace() == "llvm")
    return success();
  // The bare address of a dynamic-epoch reference, or of a Place below its
  // referent, validated for one call.
  if (isa<RefType, RefMutType, PlaceType>(getAddress().getType()) && getPointer().getType().getDialect().getNamespace() == "llvm")
    return success();
  // An Arena or a value that carries an owning array keeps its Place form for
  // the operations of its owner; so does a Place a defer captured, read back
  // from its record.
  if (getAddress().getType().getDialect().getNamespace() != "llvm" || !isa<RawPtrType, PlaceType>(getPointer().getType()))
    return emitOpError("views a lowered address as a !sec.raw_ptr or a !sec.place");
  return success();
}

LogicalResult LoweredRebaseReferenceOp::verify() {
  auto reference = [](Value value) { return isa<RefType, RefMutType>(value.getType()); };
  if (getAddress().getType().getDialect().getNamespace() != "llvm" || !reference(getReference()))
    return emitOpError("rebuilds a reference around a lowered address");
  return success();
}

LogicalResult RawPtrNullOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  if (!isa<RawPtrType>(getPointer().getType()))
    return emitOpError("yields a !sec.raw_ptr");
  return success();
}

LogicalResult RawPtrViewOp::verify() {
  auto module = getOperation()->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 25)
    return emitOpError("requires schema 25");
  auto source = dyn_cast<RawPtrType>(getPointer().getType());
  auto result = dyn_cast<RawPtrType>(getResult().getType());
  if (!source || !result || isa<NoneType>(source.getElementType()) == isa<NoneType>(result.getElementType()))
    return emitOpError("changes between !sec.raw_ptr<none> and a !sec.raw_ptr with a pointee");
  return success();
}

LogicalResult RawPtrFromPlaceOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto place = dyn_cast<PlaceType>(getPlace().getType());
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  if (!place || !pointer)
    return emitOpError("takes a !sec.place and yields a !sec.raw_ptr");
  auto array = dyn_cast<ArrayType>(place.getElementType());
  if (pointer.getElementType() != place.getElementType() && (!array || pointer.getElementType() != array.getElementType()))
    return emitOpError("points at the Place element type, or at the first element of a fixed array");
  if (!isa_and_nonnull<PlaceDerefOp, DynamicArrayElementPlaceOp, SliceElementPlaceOp>(getPlace().getDefiningOp()))
    return emitOpError("addresses the referent of a safe reference or a sequence element; local storage uses sec.storage.address");
  return success();
}

LogicalResult RawPtrFieldOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  auto result = dyn_cast<RawPtrType>(getResult().getType());
  auto structType = pointer ? dyn_cast<StructType>(pointeeCarrier(pointer.getElementType())) : StructType();
  if (!structType || !result)
    return emitOpError("projects a !sec.raw_ptr to a struct onto one of its fields");
  for (Attribute attribute : structType.getFields()) {
    auto field = cast<StructFieldAttr>(attribute);
    if (field.getOrdinal() == getField())
      return field.getType() == result.getElementType()
                 ? success()
                 : emitOpError("must return !sec.raw_ptr of the field's type");
  }
  return emitOpError("names no stored field of the struct");
}

LogicalResult RawPtrElementOp::verify() {
  if (failed(requireRawPointerSchema(*this)))
    return failure();
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  auto result = dyn_cast<RawPtrType>(getResult().getType());
  auto array = pointer ? dyn_cast<ArrayType>(pointeeCarrier(pointer.getElementType())) : ArrayType();
  if (!array || !result || array.getElementType() != result.getElementType())
    return emitOpError("projects a !sec.raw_ptr to a fixed array onto one of its elements");
  if (!isTargetInt(*this, getIndex().getType()) && !isTargetUInt(*this, getIndex().getType()))
    return emitOpError("requires a target-sized int or uint index");
  return success();
}
