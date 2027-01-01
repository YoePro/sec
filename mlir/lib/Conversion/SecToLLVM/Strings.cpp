// Select the string descriptor of the hosted, freestanding and rtos plans and
// lower the P23 phase-A string value operations in the final binary track. A !sec.string value becomes the
// literal struct {ptr data, iN byte_count} with N the plan's index width
// (layout.md § 20(6)): no capacity, rune count or ownership field, no NUL
// terminator. Static literals become private constant byte globals with no
// runtime allocation (§ 20(8)); the empty string carries a null data pointer
// that is never read. Rune counting and content equality are module-private
// helper functions over explicit byte bounds (P23 § 35): they read only
// [data, data + byte_count), never scan for NUL and never allocate.
//
// Rules:
//   - rules/memory/layout.md — § 20(6)-(8)
//   - rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 9-12, 35
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "../SecToCore/ScalarContainers.h"
#include "PhysicalTypes.h"
#include "DynamicArrays.h"
#include "OwnedArenas.h"
#include "../../Analysis/ReferenceFacts.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/MemRef/IR/MemRef.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Parser/Parser.h"
#include "mlir/Transforms/DialectConversion.h"
#include "llvm/ADT/SetVector.h"
#include "llvm/ADT/StringExtras.h"
#include "llvm/ADT/StringSwitch.h"
#include "sec/Dialect/Sec/AsmRegisters.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERSTRINGS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

constexpr StringLiteral runeCountHelper = "__sec_string_rune_count";
constexpr StringLiteral equalsHelper = "__sec_string_equals";

// The plan facts this pass reads once per module.
struct StringPlan {
  IntegerType count;              // index-width byte/rune count
  LLVM::LLVMPointerType pointer;  // data pointer
  LLVM::LLVMStructType descriptor;
};

StringPlan stringPlan(ModuleOp module) {
  MLIRContext *context = module.getContext();
  uint64_t width = DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue();
  StringPlan plan;
  plan.count = IntegerType::get(context, width);
  plan.pointer = LLVM::LLVMPointerType::get(context);
  plan.descriptor = LLVM::LLVMStructType::getLiteral(context, {plan.pointer, plan.count});
  return plan;
}

// The MD-168 Arena value {base, cursor, capacity, allocator} of the plan's
// address and index widths (layout.md § 21(8)).
LLVM::LLVMStructType arenaValue(const StringPlan &plan) {
  return LLVM::LLVMStructType::getLiteral(plan.pointer.getContext(), {plan.pointer, plan.count, plan.count, plan.pointer});
}

// Whether a type is builtin string or a named chain over it: nominal
// identity has no bits, so it is the same descriptor (layout.md § 18).
bool isStringCarrier(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::StringType>(type);
}

// Whether a storage element is a value this pass gives a stack slot: a
// string descriptor, a raw pointer (raw_pointers.md § 33) or an owned Arena
// value (layout.md § 21(8)).
bool isPointerCarrier(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::RawPtrType>(type);
}

bool isSlotCarrier(Type type) {
  return isStringCarrier(type) || isPointerCarrier(type) || isa<sec::ArenaType>(type) || sec::isEpochReferenceType(type);
}

// Whether a Place operation names the slot of a string local, or of a local
// holding a dynamic-epoch reference, itself, with no field, element or payload
// projection (operators.md § 29.9; MD-039; references.md § 3.4(5)).
bool isStringSlotPlace(Operation *op) {
  Value place = isa<sec::PlaceStorageOp>(op) ? op->getResult(0) : op->getOperand(0);
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  // The slot of an Arena reference that a cleanup record names (Cleanups.cpp).
  if (auto recorded = place.getDefiningOp<sec::LoweredTypedAddressOp>())
    return type && sec::isEpochReferenceType(type.getElementType()) && isa<LLVM::LLVMPointerType>(recorded.getAddress().getType());
  auto root = place.getDefiningOp<sec::PlaceStorageOp>();
  return type && root && (isStringCarrier(type.getElementType()) || sec::isEpochReferenceType(type.getElementType())) && root.getAddressSpace() == "ordinary";
}

// The provider contract of owned Arena backing (target_profiles.md § 41A(1)).
constexpr llvm::StringLiteral kSystemHeapProvider = "sec.system-heap.v1";

// Whether any operation of the module names the system heap:
// only an enabled compiler-managed allocation capability puts it there, the
// same program-wide plan that lets a default Arena grow (arena.md
// § 131(8)-(11); target_profiles.md § 41A(10)).
// Rules: rules/memory/arena.md — § 131(8)-(11); rules/platform/target_profiles.md — § 41A(10).
bool moduleNamesSystemHeap(ModuleOp module) {
  WalkResult found = module.walk([](Operation *nested) {
    auto plan = nested->getAttrOfType<StringAttr>("provider_plan");
    return plan && plan.getValue() == kSystemHeapProvider ? WalkResult::interrupt() : WalkResult::advance();
  });
  return found.wasInterrupted();
}

// Whether a known default ("none") Arena operation sees a growable default:
// its frozen growth policy acquires a first backing on demand (arena.md
// § 131(9)), so Reset, the headroom and Release consult the value.
// Rules: rules/memory/arena.md — § 131(7)-(9).
bool arenaDefaultGrows(Operation *op) {
  auto growth = op->getAttrOfType<StringAttr>("growth_kind");
  auto provider = op->getAttrOfType<StringAttr>("provider_plan");
  return growth && growth.getValue() == "growable-nonrelocating" && provider &&
         provider.getValue() == kSystemHeapProvider;
}

// Whether a terminal Release or implicit destruction may have system-heap
// backing to return. A known default ("none") has only when it grows; a received Arena
// with an absent provider holds none it owns; an implicit destruction
// carries no backing facts, so it reclaims where the program uses the system
// heap of its plan, the only way owned backing arises
// (arena.md §§ 12(9), 46, 131(7)). Elsewhere no heap symbol is referenced.
bool arenaReleaseReclaims(Operation *op, bool systemHeap) {
  auto backing = op->getAttrOfType<StringAttr>("backing_kind");
  auto provider = op->getAttrOfType<StringAttr>("provider_plan");
  if (backing && backing.getValue() == "none")
    return arenaDefaultGrows(op);
  if (backing && backing.getValue() == "borrowed")
    return false;
  if (backing)
    return !(backing.getValue() == "received" && provider && provider.getValue() == "absent");
  return systemHeap;
}

// Whether the module's destruction plan `id` is the compiler-known Arena
// resource plan, whose implicit destruction is the terminal Release
// (arena.md § 46; P17 destruction-plan table).
bool isArenaDestructionPlan(Operation *op, StringRef id) {
  auto module = op->getParentOfType<ModuleOp>();
  auto plans = module ? module->getAttrOfType<ArrayAttr>("sec.destruction_plans") : ArrayAttr();
  if (!plans)
    return false;
  for (Attribute attribute : plans) {
    auto plan = dyn_cast<DictionaryAttr>(attribute);
    auto identity = plan ? plan.getAs<StringAttr>("id") : StringAttr();
    if (!identity || identity.getValue() != id)
      continue;
    auto kind = plan.getAs<StringAttr>("kind");
    auto resource = plan.getAs<StringAttr>("resource");
    return kind && resource && kind.getValue() == "compiler-known-resource" && resource.getValue() == "Arena";
  }
  return false;
}

bool isStringOperation(Operation *op) {
  if (sec::isLoweredOwnedArenaOperation(op))
    return true;
  if (auto convert = dyn_cast<sec::NamedConvertOp>(op))
    return isStringCarrier(convert.getValue().getType()) || isPointerCarrier(convert.getValue().getType());
  if (isa<sec::ConstStringOp, sec::StringByteLenOp, sec::StringSubrangeUncheckedOp, sec::StringEqualsOp,
          sec::StringCompareOp, sec::StringStartsWithOp, sec::StringEndsWithOp,
          sec::StringContainsOp, sec::StringIndexOfOp, sec::StringLastIndexOfOp,
          sec::StringByteAtOp, sec::StringDecodeNextOp>(op))
    return true;
  if (auto runes = dyn_cast<sec::StringRuneLenOp>(op))
    return isa<sec::StringType>(runes.getSource().getType());
  // Runtime concatenation through the hosted implicit Arena.
  if (isa<sec::AllocContextTargetOp, sec::AllocContextAbsentOp, sec::StringMaterializeOp>(op))
    return true;
  // A Place directly on a string local (string += reads and writes it).
  if (isa<sec::PlaceStorageOp, sec::PlaceReadOp, sec::PlaceWriteOp, sec::ReprLoadValidatedOp,
          sec::ReprStoreValidatedOp>(op))
    return isStringSlotPlace(op) || sec::isArenaSlotPlace(isa<sec::PlaceStorageOp>(op) ? op->getResult(0) : op->getOperand(0));
  // The schema-20 raw-pointer boundary (raw_pointers.md §§ 9, 32-33).
  return isa<sec::LoweredAtomicOp, sec::AtomicFenceOp, sec::StringDataPtrOp, sec::RawPtrToUIntOp, sec::RawPtrCmpOp, sec::AsmOp,
             sec::RawPtrReadOp, sec::RawPtrWriteOp, sec::VolatileReadOp, sec::VolatileWriteOp, sec::RawPtrOffsetOp, sec::RawPtrAddBytesOp,
             sec::RawPtrDifferenceOp, sec::RawPtrFromUIntOp, sec::StorageAddressOp,
             sec::RawPtrNullOp, sec::RawPtrViewOp, sec::RawPtrFieldOp, sec::RawPtrElementOp,
             sec::LoweredTypedAddressOp, sec::LoweredRebaseReferenceOp, sec::LoweredIntCarrierOp, sec::LoweredGrowDynamicArrayOp>(op);
}

// Bridge a signless count to the op's semantic uint result; the checked
// integer pass already bridged that uint to the same signless carrier, and
// the pair is folded after conversion.
Value bridge(OpBuilder &builder, Location location, Value value, Type type) {
  if (value.getType() == type)
    return value;
  return builder.create<UnrealizedConversionCastOp>(location, type, value).getResult(0);
}

Value constantCount(OpBuilder &builder, Location location, IntegerType type, uint64_t value) {
  return builder.create<LLVM::ConstantOp>(location, type, builder.getIntegerAttr(type, value));
}

// One private constant global per distinct literal payload.
class LiteralTable {
public:
  explicit LiteralTable(ModuleOp module) : module(module) {}

  LLVM::GlobalOp global(StringRef bytes) {
    auto found = globals.find(bytes);
    if (found != globals.end())
      return found->second;
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToStart(module.getBody());
    auto arrayType = LLVM::LLVMArrayType::get(IntegerType::get(module.getContext(), 8), bytes.size());
    std::string name = "__sec_str." + std::to_string(globals.size());
    auto global = builder.create<LLVM::GlobalOp>(
        module.getLoc(), arrayType, /*isConstant=*/true, LLVM::Linkage::Private, name,
        builder.getStringAttr(bytes), /*alignment=*/1);
    global.setUnnamedAddr(LLVM::UnnamedAddr::Global);
    globals[bytes.str()] = global;
    return global;
  }

private:
  ModuleOp module;
  std::map<std::string, LLVM::GlobalOp, std::less<>> globals;
};

// Replaces each {string = "text"} leaf of a static initializer with the
// symbol and byte count of its literal global; an empty string has none.
Attribute resolveStringLeaves(LiteralTable &literals, Attribute tree) {
  MLIRContext *context = tree.getContext();
  if (auto items = dyn_cast<ArrayAttr>(tree)) {
    SmallVector<Attribute> resolved;
    for (Attribute item : items)
      resolved.push_back(resolveStringLeaves(literals, item));
    return ArrayAttr::get(context, resolved);
  }
  auto leaf = dyn_cast<DictionaryAttr>(tree);
  // The payload of an active variant.
  if (Attribute payload = leaf ? leaf.get("payload") : Attribute()) {
    NamedAttrList fields(leaf);
    fields.set("payload", resolveStringLeaves(literals, payload));
    return fields.getDictionary(context);
  }
  auto text = leaf ? leaf.getAs<StringAttr>("string") : StringAttr();
  if (!text)
    return tree;
  Builder builder(context);
  SmallVector<NamedAttribute> fields{builder.getNamedAttr("bytes", builder.getI64IntegerAttr(text.getValue().size()))};
  if (!text.getValue().empty())
    fields.push_back(builder.getNamedAttr("literal", FlatSymbolRefAttr::get(literals.global(text.getValue()))));
  return builder.getDictionaryAttr(fields);
}

// Builds the module-private helpers on first use.
class Helpers {
public:
  Helpers(ModuleOp module, const StringPlan &plan) : module(module), plan(plan) {}

  // fn(ptr data, iN bytes) -> iN: number of non-continuation bytes, which is
  // the scalar count of valid UTF-8 (P23 § 11; every string is valid UTF-8).
  LLVM::LLVMFuncOp runeCount() {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(runeCountHelper))
      return existing;
    MLIRContext *context = module.getContext();
    Location loc = module.getLoc();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    auto type = LLVM::LLVMFunctionType::get(plan.count, {plan.pointer, plan.count});
    auto func = builder.create<LLVM::LLVMFuncOp>(loc, runeCountHelper, type, LLVM::Linkage::Private);
    Type i8 = IntegerType::get(context, 8);
    Block *entry = func.addEntryBlock(builder);
    Block *loop = builder.createBlock(&func.getBody(), {}, {plan.count, plan.count}, {loc, loc});
    Block *body = builder.createBlock(&func.getBody());
    Block *exit = builder.createBlock(&func.getBody(), {}, {plan.count}, {loc});
    Value data = entry->getArgument(0), bytes = entry->getArgument(1);

    builder.setInsertionPointToEnd(entry);
    Value zero = constantCount(builder, loc, plan.count, 0);
    builder.create<LLVM::BrOp>(loc, ValueRange{zero, zero}, loop);

    builder.setInsertionPointToEnd(loop);
    Value index = loop->getArgument(0), count = loop->getArgument(1);
    Value more = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, index, bytes);
    builder.create<LLVM::CondBrOp>(loc, more, body, ValueRange{}, exit, ValueRange{count});

    builder.setInsertionPointToEnd(body);
    Value address = builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, data, ValueRange{index});
    Value byte = builder.create<LLVM::LoadOp>(loc, i8, address);
    Value mask = builder.create<LLVM::ConstantOp>(loc, i8, builder.getIntegerAttr(i8, 0xC0));
    Value continuationTag = builder.create<LLVM::ConstantOp>(loc, i8, builder.getIntegerAttr(i8, 0x80));
    Value high = builder.create<LLVM::AndOp>(loc, byte, mask);
    Value starts = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, high, continuationTag);
    Value increment = builder.create<LLVM::ZExtOp>(loc, plan.count, starts);
    Value nextCount = builder.create<LLVM::AddOp>(loc, count, increment);
    Value one = constantCount(builder, loc, plan.count, 1);
    Value nextIndex = builder.create<LLVM::AddOp>(loc, index, one);
    builder.create<LLVM::BrOp>(loc, ValueRange{nextIndex, nextCount}, loop);

    builder.setInsertionPointToEnd(exit);
    builder.create<LLVM::ReturnOp>(loc, exit->getArgument(0));
    return func;
  }

  // fn(ptr a, iN an, ptr b, iN bn) -> i1: equal byte counts and equal bytes.
  // Valid UTF-8 content equality is byte equality (P23 § 12).
  LLVM::LLVMFuncOp equals() {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(equalsHelper))
      return existing;
    MLIRContext *context = module.getContext();
    Location loc = module.getLoc();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    Type i1 = IntegerType::get(context, 1);
    Type i8 = IntegerType::get(context, 8);
    auto type = LLVM::LLVMFunctionType::get(i1, {plan.pointer, plan.count, plan.pointer, plan.count});
    auto func = builder.create<LLVM::LLVMFuncOp>(loc, equalsHelper, type, LLVM::Linkage::Private);
    Block *entry = func.addEntryBlock(builder);
    Block *loop = builder.createBlock(&func.getBody(), {}, {plan.count}, {loc});
    Block *body = builder.createBlock(&func.getBody());
    Block *same = builder.createBlock(&func.getBody());
    Block *differ = builder.createBlock(&func.getBody());
    Value left = entry->getArgument(0), leftBytes = entry->getArgument(1);
    Value right = entry->getArgument(2), rightBytes = entry->getArgument(3);

    builder.setInsertionPointToEnd(entry);
    Value sizes = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, leftBytes, rightBytes);
    Value zero = constantCount(builder, loc, plan.count, 0);
    builder.create<LLVM::CondBrOp>(loc, sizes, loop, ValueRange{zero}, differ, ValueRange{});

    builder.setInsertionPointToEnd(loop);
    Value index = loop->getArgument(0);
    Value more = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, index, leftBytes);
    builder.create<LLVM::CondBrOp>(loc, more, body, ValueRange{}, same, ValueRange{});

    builder.setInsertionPointToEnd(body);
    Value leftByte = builder.create<LLVM::LoadOp>(
        loc, i8, builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, left, ValueRange{index}));
    Value rightByte = builder.create<LLVM::LoadOp>(
        loc, i8, builder.create<LLVM::GEPOp>(loc, plan.pointer, i8, right, ValueRange{index}));
    Value equal = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, leftByte, rightByte);
    Value next = builder.create<LLVM::AddOp>(loc, index, constantCount(builder, loc, plan.count, 1));
    builder.create<LLVM::CondBrOp>(loc, equal, loop, ValueRange{next}, differ, ValueRange{});

    builder.setInsertionPointToEnd(same);
    builder.create<LLVM::ReturnOp>(loc, builder.create<LLVM::ConstantOp>(loc, i1, builder.getBoolAttr(true)).getResult());
    builder.setInsertionPointToEnd(differ);
    builder.create<LLVM::ReturnOp>(loc, builder.create<LLVM::ConstantOp>(loc, i1, builder.getBoolAttr(false)).getResult());
    return func;
  }

  // Ordinal order and the core byte-content tests (P23 §§ 12-13), written
  // in LLVM dialect text over the plan's count type and parsed once.
  // __sec_string_compare returns -1/0/1 as i32: unsigned byte order of valid
  // UTF-8 is Unicode scalar order, and a proper prefix orders first
  // (operators.md § 61). StartsWith/EndsWith reject an empty needle and
  // Contains accepts it, exactly as sec/core string.sec defines them.
  // __sec_string_index_of and __sec_string_last_index_of return {rune index,
  // found}: public positions are rune indexes (types.md § 9.5(10)); a start
  // beyond the rune count is not found, an empty needle matches at start (at
  // the rune count for the last match), and a byte match is translated by
  // counting leading bytes before it (core _RuneIndexAtByte).
  // __sec_string_byte_at and __sec_string_decode_next return {has, value,
  // next offset} for the payload reads: one byte, or the Unicode scalar of
  // the 1-4 byte UTF-8 sequence that starts at the offset (every string is
  // valid UTF-8, so the lead byte gives the length); at the end has is false
  // and the offset is returned unchanged (P23 §§ 5, 10-11).
  LLVM::LLVMFuncOp search(StringRef name) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(name))
      return existing;
    std::string count = "i" + std::to_string(plan.count.getWidth());
    std::string text = R"mlir(module {
llvm.func private @__sec_bytes_equal(%a: !llvm.ptr, %b: !llvm.ptr, %n: IN) -> i1 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  llvm.br ^loop(%zero : IN)
^loop(%i: IN):
  %more = llvm.icmp "ult" %i, %n : IN
  llvm.cond_br %more, ^body, ^same
^body:
  %pa = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %pb = llvm.getelementptr %b[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %x = llvm.load %pa : !llvm.ptr -> i8
  %y = llvm.load %pb : !llvm.ptr -> i8
  %eq = llvm.icmp "eq" %x, %y : i8
  %next = llvm.add %i, %one : IN
  llvm.cond_br %eq, ^loop(%next : IN), ^differ
^same:
  %t = llvm.mlir.constant(true) : i1
  llvm.return %t : i1
^differ:
  %f = llvm.mlir.constant(false) : i1
  llvm.return %f : i1
}
llvm.func private @__sec_string_compare(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN) -> i32 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %shorter = llvm.icmp "ult" %an, %bn : IN
  %limit = llvm.select %shorter, %an, %bn : i1, IN
  llvm.br ^loop(%zero : IN)
^loop(%i: IN):
  %more = llvm.icmp "ult" %i, %limit : IN
  llvm.cond_br %more, ^body, ^tail
^body:
  %pa = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %pb = llvm.getelementptr %b[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %x = llvm.load %pa : !llvm.ptr -> i8
  %y = llvm.load %pb : !llvm.ptr -> i8
  %lt = llvm.icmp "ult" %x, %y : i8
  llvm.cond_br %lt, ^less, ^check
^check:
  %gt = llvm.icmp "ugt" %x, %y : i8
  %next = llvm.add %i, %one : IN
  llvm.cond_br %gt, ^greater, ^loop(%next : IN)
^tail:
  %l = llvm.icmp "ult" %an, %bn : IN
  llvm.cond_br %l, ^less, ^tail2
^tail2:
  %g = llvm.icmp "ugt" %an, %bn : IN
  llvm.cond_br %g, ^greater, ^equal
^less:
  %m1 = llvm.mlir.constant(-1 : i32) : i32
  llvm.return %m1 : i32
^greater:
  %p1 = llvm.mlir.constant(1 : i32) : i32
  llvm.return %p1 : i32
^equal:
  %z = llvm.mlir.constant(0 : i32) : i32
  llvm.return %z : i32
}
llvm.func private @__sec_string_starts_with(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN) -> i1 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %empty = llvm.icmp "eq" %bn, %zero : IN
  %long = llvm.icmp "ugt" %bn, %an : IN
  %no = llvm.or %empty, %long : i1
  llvm.cond_br %no, ^false, ^check
^check:
  %r = llvm.call @__sec_bytes_equal(%a, %b, %bn) : (!llvm.ptr, !llvm.ptr, IN) -> i1
  llvm.return %r : i1
^false:
  %f = llvm.mlir.constant(false) : i1
  llvm.return %f : i1
}
llvm.func private @__sec_string_ends_with(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN) -> i1 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %empty = llvm.icmp "eq" %bn, %zero : IN
  %long = llvm.icmp "ugt" %bn, %an : IN
  %no = llvm.or %empty, %long : i1
  llvm.cond_br %no, ^false, ^check
^check:
  %offset = llvm.sub %an, %bn : IN
  %tail = llvm.getelementptr %a[%offset] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %r = llvm.call @__sec_bytes_equal(%tail, %b, %bn) : (!llvm.ptr, !llvm.ptr, IN) -> i1
  llvm.return %r : i1
^false:
  %f = llvm.mlir.constant(false) : i1
  llvm.return %f : i1
}
llvm.func private @__sec_string_contains(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN) -> i1 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %empty = llvm.icmp "eq" %bn, %zero : IN
  llvm.cond_br %empty, ^true, ^nonempty
^nonempty:
  %long = llvm.icmp "ugt" %bn, %an : IN
  llvm.cond_br %long, ^false, ^start
^start:
  %last = llvm.sub %an, %bn : IN
  llvm.br ^loop(%zero : IN)
^loop(%i: IN):
  %at = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %m = llvm.call @__sec_bytes_equal(%at, %b, %bn) : (!llvm.ptr, !llvm.ptr, IN) -> i1
  llvm.cond_br %m, ^true, ^step
^step:
  %done = llvm.icmp "eq" %i, %last : IN
  %next = llvm.add %i, %one : IN
  llvm.cond_br %done, ^false, ^loop(%next : IN)
^true:
  %t = llvm.mlir.constant(true) : i1
  llvm.return %t : i1
^false:
  %f = llvm.mlir.constant(false) : i1
  llvm.return %f : i1
}
llvm.func private @__sec_runes_before(%a: !llvm.ptr, %n: IN) -> IN {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %mask = llvm.mlir.constant(-64 : i8) : i8
  %tag = llvm.mlir.constant(-128 : i8) : i8
  llvm.br ^loop(%zero, %zero : IN, IN)
^loop(%i: IN, %k: IN):
  %more = llvm.icmp "ult" %i, %n : IN
  llvm.cond_br %more, ^body, ^done
^body:
  %p = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %x = llvm.load %p : !llvm.ptr -> i8
  %h = llvm.and %x, %mask : i8
  %lead = llvm.icmp "ne" %h, %tag : i8
  %inc = llvm.zext %lead : i1 to IN
  %k2 = llvm.add %k, %inc : IN
  %i2 = llvm.add %i, %one : IN
  llvm.br ^loop(%i2, %k2 : IN, IN)
^done:
  llvm.return %k : IN
}
llvm.func private @__sec_rune_byte_offset(%a: !llvm.ptr, %n: IN, %r: IN) -> IN {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %mask = llvm.mlir.constant(-64 : i8) : i8
  %tag = llvm.mlir.constant(-128 : i8) : i8
  llvm.br ^loop(%zero, %zero : IN, IN)
^loop(%i: IN, %k: IN):
  %end = llvm.icmp "eq" %i, %n : IN
  llvm.cond_br %end, ^found(%i : IN), ^body
^body:
  %p = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %x = llvm.load %p : !llvm.ptr -> i8
  %h = llvm.and %x, %mask : i8
  %lead = llvm.icmp "ne" %h, %tag : i8
  %hit = llvm.icmp "eq" %k, %r : IN
  %stop = llvm.and %lead, %hit : i1
  llvm.cond_br %stop, ^found(%i : IN), ^step
^step:
  %inc = llvm.zext %lead : i1 to IN
  %k2 = llvm.add %k, %inc : IN
  %i2 = llvm.add %i, %one : IN
  llvm.br ^loop(%i2, %k2 : IN, IN)
^found(%o: IN):
  llvm.return %o : IN
}
llvm.func private @__sec_string_index_of(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN, %start: IN) -> !llvm.struct<(IN, i1)> {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %len = llvm.call @__sec_runes_before(%a, %an) : (!llvm.ptr, IN) -> IN
  %out = llvm.icmp "ugt" %start, %len : IN
  llvm.cond_br %out, ^none, ^inrange
^inrange:
  %empty = llvm.icmp "eq" %bn, %zero : IN
  llvm.cond_br %empty, ^some(%start : IN), ^search
^search:
  %from = llvm.call @__sec_rune_byte_offset(%a, %an, %start) : (!llvm.ptr, IN, IN) -> IN
  %room = llvm.sub %an, %from : IN
  %long = llvm.icmp "ugt" %bn, %room : IN
  llvm.cond_br %long, ^none, ^scan
^scan:
  %last = llvm.sub %an, %bn : IN
  llvm.br ^loop(%from : IN)
^loop(%i: IN):
  %at = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %m = llvm.call @__sec_bytes_equal(%at, %b, %bn) : (!llvm.ptr, !llvm.ptr, IN) -> i1
  llvm.cond_br %m, ^hit, ^step
^step:
  %done = llvm.icmp "eq" %i, %last : IN
  %next = llvm.add %i, %one : IN
  llvm.cond_br %done, ^none, ^loop(%next : IN)
^hit:
  %runes = llvm.call @__sec_runes_before(%a, %i) : (!llvm.ptr, IN) -> IN
  llvm.br ^some(%runes : IN)
^some(%x: IN):
  %u = llvm.mlir.undef : !llvm.struct<(IN, i1)>
  %t = llvm.mlir.constant(true) : i1
  %s0 = llvm.insertvalue %x, %u[0] : !llvm.struct<(IN, i1)>
  %s1 = llvm.insertvalue %t, %s0[1] : !llvm.struct<(IN, i1)>
  llvm.return %s1 : !llvm.struct<(IN, i1)>
^none:
  %v = llvm.mlir.undef : !llvm.struct<(IN, i1)>
  %f = llvm.mlir.constant(false) : i1
  %n0 = llvm.insertvalue %zero, %v[0] : !llvm.struct<(IN, i1)>
  %n1 = llvm.insertvalue %f, %n0[1] : !llvm.struct<(IN, i1)>
  llvm.return %n1 : !llvm.struct<(IN, i1)>
}
llvm.func private @__sec_string_last_index_of(%a: !llvm.ptr, %an: IN, %b: !llvm.ptr, %bn: IN) -> !llvm.struct<(IN, i1)> {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %empty = llvm.icmp "eq" %bn, %zero : IN
  llvm.cond_br %empty, ^all, ^nonempty
^all:
  %len = llvm.call @__sec_runes_before(%a, %an) : (!llvm.ptr, IN) -> IN
  llvm.br ^some(%len : IN)
^nonempty:
  %long = llvm.icmp "ugt" %bn, %an : IN
  llvm.cond_br %long, ^none, ^scan
^scan:
  %first = llvm.sub %an, %bn : IN
  llvm.br ^loop(%first : IN)
^loop(%i: IN):
  %at = llvm.getelementptr %a[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %m = llvm.call @__sec_bytes_equal(%at, %b, %bn) : (!llvm.ptr, !llvm.ptr, IN) -> i1
  llvm.cond_br %m, ^hit, ^step
^step:
  %done = llvm.icmp "eq" %i, %zero : IN
  %prev = llvm.sub %i, %one : IN
  llvm.cond_br %done, ^none, ^loop(%prev : IN)
^hit:
  %runes = llvm.call @__sec_runes_before(%a, %i) : (!llvm.ptr, IN) -> IN
  llvm.br ^some(%runes : IN)
^some(%x: IN):
  %u = llvm.mlir.undef : !llvm.struct<(IN, i1)>
  %t = llvm.mlir.constant(true) : i1
  %s0 = llvm.insertvalue %x, %u[0] : !llvm.struct<(IN, i1)>
  %s1 = llvm.insertvalue %t, %s0[1] : !llvm.struct<(IN, i1)>
  llvm.return %s1 : !llvm.struct<(IN, i1)>
^none:
  %v = llvm.mlir.undef : !llvm.struct<(IN, i1)>
  %f = llvm.mlir.constant(false) : i1
  %n0 = llvm.insertvalue %zero, %v[0] : !llvm.struct<(IN, i1)>
  %n1 = llvm.insertvalue %f, %n0[1] : !llvm.struct<(IN, i1)>
  llvm.return %n1 : !llvm.struct<(IN, i1)>
}
llvm.func private @__sec_string_byte_at(%a: !llvm.ptr, %n: IN, %o: IN) -> !llvm.struct<(i1, i8, IN)> {
  %more = llvm.icmp "ult" %o, %n : IN
  llvm.cond_br %more, ^read, ^end
^read:
  %one = llvm.mlir.constant(1 : IN) : IN
  %p = llvm.getelementptr %a[%o] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b = llvm.load %p : !llvm.ptr -> i8
  %next = llvm.add %o, %one : IN
  %u = llvm.mlir.undef : !llvm.struct<(i1, i8, IN)>
  %t = llvm.mlir.constant(true) : i1
  %s0 = llvm.insertvalue %t, %u[0] : !llvm.struct<(i1, i8, IN)>
  %s1 = llvm.insertvalue %b, %s0[1] : !llvm.struct<(i1, i8, IN)>
  %s2 = llvm.insertvalue %next, %s1[2] : !llvm.struct<(i1, i8, IN)>
  llvm.return %s2 : !llvm.struct<(i1, i8, IN)>
^end:
  %v = llvm.mlir.undef : !llvm.struct<(i1, i8, IN)>
  %f = llvm.mlir.constant(false) : i1
  %z = llvm.mlir.constant(0 : i8) : i8
  %e0 = llvm.insertvalue %f, %v[0] : !llvm.struct<(i1, i8, IN)>
  %e1 = llvm.insertvalue %z, %e0[1] : !llvm.struct<(i1, i8, IN)>
  %e2 = llvm.insertvalue %o, %e1[2] : !llvm.struct<(i1, i8, IN)>
  llvm.return %e2 : !llvm.struct<(i1, i8, IN)>
}
llvm.func private @__sec_string_decode_next(%a: !llvm.ptr, %n: IN, %o: IN) -> !llvm.struct<(i1, i32, IN)> {
  %more = llvm.icmp "ult" %o, %n : IN
  llvm.cond_br %more, ^read, ^end
^read:
  %one = llvm.mlir.constant(1 : IN) : IN
  %low6 = llvm.mlir.constant(63 : i32) : i32
  %six = llvm.mlir.constant(6 : i32) : i32
  %twelve = llvm.mlir.constant(12 : i32) : i32
  %eighteen = llvm.mlir.constant(18 : i32) : i32
  %p0 = llvm.getelementptr %a[%o] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b0 = llvm.load %p0 : !llvm.ptr -> i8
  %w0 = llvm.zext %b0 : i8 to i32
  %o1 = llvm.add %o, %one : IN
  %c80 = llvm.mlir.constant(128 : i32) : i32
  %ascii = llvm.icmp "ult" %w0, %c80 : i32
  llvm.cond_br %ascii, ^done(%w0, %o1 : i32, IN), ^lead2
^lead2:
  %p1 = llvm.getelementptr %a[%o1] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b1 = llvm.load %p1 : !llvm.ptr -> i8
  %w1 = llvm.zext %b1 : i8 to i32
  %t1 = llvm.and %w1, %low6 : i32
  %o2 = llvm.add %o1, %one : IN
  %cE0 = llvm.mlir.constant(224 : i32) : i32
  %two = llvm.icmp "ult" %w0, %cE0 : i32
  llvm.cond_br %two, ^bytes2, ^lead3
^bytes2:
  %m2 = llvm.mlir.constant(31 : i32) : i32
  %h2 = llvm.and %w0, %m2 : i32
  %s2 = llvm.shl %h2, %six : i32
  %r2 = llvm.or %s2, %t1 : i32
  llvm.br ^done(%r2, %o2 : i32, IN)
^lead3:
  %p2 = llvm.getelementptr %a[%o2] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b2 = llvm.load %p2 : !llvm.ptr -> i8
  %w2 = llvm.zext %b2 : i8 to i32
  %t2 = llvm.and %w2, %low6 : i32
  %o3 = llvm.add %o2, %one : IN
  %cF0 = llvm.mlir.constant(240 : i32) : i32
  %three = llvm.icmp "ult" %w0, %cF0 : i32
  llvm.cond_br %three, ^bytes3, ^bytes4
^bytes3:
  %m3 = llvm.mlir.constant(15 : i32) : i32
  %h3 = llvm.and %w0, %m3 : i32
  %s3 = llvm.shl %h3, %twelve : i32
  %k3 = llvm.shl %t1, %six : i32
  %q3 = llvm.or %s3, %k3 : i32
  %r3 = llvm.or %q3, %t2 : i32
  llvm.br ^done(%r3, %o3 : i32, IN)
^bytes4:
  %p3 = llvm.getelementptr %a[%o3] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b3 = llvm.load %p3 : !llvm.ptr -> i8
  %w3 = llvm.zext %b3 : i8 to i32
  %t3 = llvm.and %w3, %low6 : i32
  %o4 = llvm.add %o3, %one : IN
  %m4 = llvm.mlir.constant(7 : i32) : i32
  %h4 = llvm.and %w0, %m4 : i32
  %s4 = llvm.shl %h4, %eighteen : i32
  %k4 = llvm.shl %t1, %twelve : i32
  %j4 = llvm.shl %t2, %six : i32
  %q4 = llvm.or %s4, %k4 : i32
  %x4 = llvm.or %q4, %j4 : i32
  %r4 = llvm.or %x4, %t3 : i32
  llvm.br ^done(%r4, %o4 : i32, IN)
^done(%rune: i32, %next: IN):
  %u = llvm.mlir.undef : !llvm.struct<(i1, i32, IN)>
  %t = llvm.mlir.constant(true) : i1
  %d0 = llvm.insertvalue %t, %u[0] : !llvm.struct<(i1, i32, IN)>
  %d1 = llvm.insertvalue %rune, %d0[1] : !llvm.struct<(i1, i32, IN)>
  %d2 = llvm.insertvalue %next, %d1[2] : !llvm.struct<(i1, i32, IN)>
  llvm.return %d2 : !llvm.struct<(i1, i32, IN)>
^end:
  %v = llvm.mlir.undef : !llvm.struct<(i1, i32, IN)>
  %f = llvm.mlir.constant(false) : i1
  %z = llvm.mlir.constant(0 : i32) : i32
  %e0 = llvm.insertvalue %f, %v[0] : !llvm.struct<(i1, i32, IN)>
  %e1 = llvm.insertvalue %z, %e0[1] : !llvm.struct<(i1, i32, IN)>
  %e2 = llvm.insertvalue %o, %e1[2] : !llvm.struct<(i1, i32, IN)>
  llvm.return %e2 : !llvm.struct<(i1, i32, IN)>
}
})mlir";
    for (size_t at = text.find("IN"); at != std::string::npos; at = text.find("IN", at + count.size()))
      text.replace(at, 2, count);
    OwningOpRef<ModuleOp> parsed = parseSourceString<ModuleOp>(text, ParserConfig(module.getContext()));
    if (!parsed)
      return LLVM::LLVMFuncOp();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    for (Operation &op : llvm::make_early_inc_range(parsed->getBody()->getOperations()))
      if (auto func = dyn_cast<LLVM::LLVMFuncOp>(op); func && !module.lookupSymbol(func.getSymName()))
        builder.clone(op);
    return module.lookupSymbol<LLVM::LLVMFuncOp>(name);
  }

  // The hosted implicit Arena (allocation.md § 28A(4); target_profiles.md
  // § 41A): a context is a pointer to the state {head, cursor, end}.
  // Storage comes from fresh nonrelocating sec.system-heap.v1 chunks of at
  // least 64 KiB obtained with malloc; each chunk starts with a 16-byte
  // header whose first word links the previous chunk, so destroy passes
  // every original base to free exactly once (§ 41A(6)), and whose second
  // word is the chunk's end. The adapter never calls realloc and never
  // moves published storage.
  // An owned Arena (Arena.WithCapacity/Growable, arena.md §§ 12-13) is the
  // MD-168 value {base, cursor, capacity, allocator} (layout.md § 21(8)); a
  // move copies the value. Its backing is a list of system-heap chunks. The
  // first chunk starts with the ArenaDomain record {epoch:u64}, starting at
  // 0; every chunk keeps a 32-byte header directly below its base: next
  // (the base of the following retained chunk, or null), the chunk's usable
  // capacity, first (the first chunk's base) and record (the record's
  // address), so the value alone reaches the record, the reset target and
  // every chunk. The header is backing metadata outside `capacity`
  // (§ 114A); a flags word below `next` records the growth policy the
  // creator froze (1 growable, 0 fixed; § 14(2)), so a received or
  // caller-supplied value carries it. __sec_arena_owned_create(capacity,
  // growable) acquires the first chunk of 48 + capacity bytes and returns {base, status}; status 1 is an
  // unrepresentable capacity (InvalidSize), 2 a failed malloc (OutOfMemory),
  // with nothing acquired (target_profiles.md § 41A(7)).
  // __sec_arena_owned_reset(slot, checked) advances the record's epoch and
  // rewinds the value to the first chunk with cursor 0, so retained chunks
  // are reused (arena.md § 35(5)); a checked advance at the maximal epoch is
  // the panic.arena-epoch-exhaustion endpoint (trap) before anything changes
  // (arena.md §§ 35(6), 39, 40(1), 42(5)). __sec_arena_owned_release(base,
  // allocator) returns every chunk, record included, to the system heap
  // exactly once (§§ 12(9), 35(5), 43, 46); a null base or a null allocator
  // (no backing, or backing the value does not own) frees nothing.
  // __sec_arena_has_reset_headroom(slot) is epoch < max (§ 132(4)). The
  // MD-136 default Arena is {null, 0, 0, null}: without backing it has no
  // domain record (layout.md § 21(8)), so its epoch mechanism is
  // eliminated, Reset changes nothing, the headroom is true (§ 132(5)) and
  // Release frees nothing (§ 131(7)); an Arena over borrowed backing (§ 10)
  // is {base, 0, capacity, null}: __sec_arena_lent_create(data, len) aligns
  // the start of the buffer to 8 and puts the 8-byte domain record directly
  // below the base, so nothing else of the buffer is metadata (§ 114A;
  // layout.md § 21(8)). A null allocator with a base therefore means lent
  // backing: one chunk without a header, never grown and never freed. A
  // buffer without room for the record is {null, 0, 0, lent marker}: a valid
  // Arena without capacity (§ 11) that is no growable default.
  // __sec_arena_lent_new is the bump allocation alone, without a heap symbol,
  // for backing known to be lent. A statically known default lowers
  // inline without these helpers unless the program's frozen default plan
  // grows (§ 131(9)). A received Arena (backing "received") is either kind,
  // so the helpers decide from the value.
  // __sec_arena_owned_new(slot, size, align power of two, mode,
  // defaultgrows) bump-allocates one T. Mode 0 is fixed, 1 growable, 2 the
  // policy read from the value's flags word. An empty value (null base)
  // acquires a first backing of max(64, size + align) usable bytes with
  // its record only when it grows (mode 1, or mode 2 with defaultgrows: the
  // program's growable default, § 131(9)) and then names the system heap
  // (@__sec_arena_system_heap) as its allocator so Release returns it. It
  // aligns base + cursor and checks the end against
  // capacity without wrapping; a growable Arena that is full moves on to
  // its next retained chunk, or acquires a fresh nonrelocating chunk of
  // max(2 * capacity, size + align) usable bytes linked after the last one
  // (§§ 13(2)-(7)). Only a fitting allocation commits {base, cursor,
  // capacity}; it zeroes the bytes (the all-zero canonical default of a
  // scalar T) and returns the dynamic-epoch reference {address, domain
  // record, current epoch, 0} (layout.md § 22(6)). A fixed Arena that is
  // full, or a refused chunk, returns status 2 (OutOfMemory) and an
  // unrepresentable chunk size status 1 (InvalidSize), both with a null
  // address and nothing changed (§§ 20, 29, 32).
  // __sec_arena_alloc(state, n > 0, align power of two) returns aligned
  // storage, or null for an unrepresentable extent or a null malloc result
  // (§ 41A(7) InvalidSize / OutOfMemory).
  // No request to malloc exceeds half the address range, the largest object
  // extent of a target. Every helper counts its header and padding first, so an
  // extent that cannot exist is InvalidSize and never a refused malloc
  // (target_profiles.md § 41A(5), (7)).
  // __sec_string_concat_try(state, parts, count) materializes one maximal
  // concatenation (P23 §§ 19, 21; MD-004): it sums the segment byte counts
  // with an overflow check, allocates once and copies the segments in
  // order, returning {data, bytes, status}; status 1 is an unrepresentable
  // total (InvalidSize), 2 a failed allocation (OutOfMemory). An empty
  // result needs no storage (null data, zero bytes).
  // __sec_string_repeat_try(state, part, count) materializes count copies of
  // one segment the same way (string fill). __sec_string_concat is
  // the panic policy over it: any failure is the native panic endpoint
  // (trap). __sec_utf8_encode writes the 1-4 byte UTF-8 form of a Unicode
  // scalar (P23 § 27) and returns its length. __sec_format_u64(buf, v, neg)
  // writes an optional '-' and the decimal digits of v; __sec_format_i64
  // splits a signed value into sign and magnitude (int.Min included) and
  // __sec_format_bool writes "true" or "false": the canonical no-argument
  // ToString text (compiler_known_members.md §§ 55-56), at most 20 bytes.
  // __sec_format_float writes the shortest round-trip float text (§ 56(7))
  // through libc snprintf/strtod; __sec_format_decimal writes the R text of
  // core-library.md § 10.7 from an i128 coefficient, whose digits
  // __sec_digits_u128 extracts with 32-bit limbs and 64-bit division only.
  // __sec_encode_scalars writes the UTF-8 text of n chars (each the code
  // point U+0000 + c) or runes (§§ 57(7), 59-61).
  // __sec_scalars_length is the byte count of that text without writing it.
  // __sec_string_concat_mixed_try is __sec_string_concat_try over parts
  // {data, count, kind}: kind 0 is count UTF-8 bytes, 1 count chars and 2
  // count runes of runtime length, measured first and encoded in place, so
  // the materialization still allocates exactly once (P23 § 19; § 73);
  // __sec_string_concat_mixed is its panic policy.
  // __sec_utf8_valid_prefix is the length of the longest prefix of whole
  // well-formed UTF-8 sequences (RFC 3629 § 4: no overlong form, surrogate,
  // value above U+10FFFF or truncated end), so it is n for valid text and
  // otherwise the start of the first malformed sequence.
  // __sec_string_from_utf8_try copies the one part {data, count} when it is
  // valid; status 3 reports that start in the count field, before anything
  // is allocated (compiler_known_members.md §§ 71-72; core-library.md § 5.2).
  // __sec_dynamic_array_grow(slot, state, count, stride > 0, align) gives
  // the {data, len, capacity, allocator} descriptor at slot room for count
  // more elements (P18 §§ 63-67; layout.md § 21(7)): the new capacity is the
  // larger of twice the old one, 4 and len + count, or exactly len + count
  // when the larger extent is unrepresentable. Status 0 has published the
  // new backing with the elements copied and the context as allocator; 2 is
  // an unrepresentable extent (InvalidSize) and 1 a refused allocation
  // (OutOfMemory), both with the descriptor unchanged. The old backing stays
  // in the Arena until it is destroyed.
  LLVM::LLVMFuncOp arena(StringRef name) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(name))
      return existing;
    std::string count = "i" + std::to_string(plan.count.getWidth());
    std::string text = R"mlir(module {
llvm.func @malloc(IN) -> !llvm.ptr
llvm.func @free(!llvm.ptr)
llvm.func private @__sec_arena_alloc(%s: !llvm.ptr, %n: IN, %align: IN) -> !llvm.ptr {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %am1 = llvm.sub %align, %one : IN
  %mask = llvm.sub %zero, %align : IN
  llvm.br ^try
^try:
  %curp = llvm.getelementptr %s[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr, ptr)>
  %endp = llvm.getelementptr %s[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr, ptr)>
  %cur = llvm.load %curp : !llvm.ptr -> !llvm.ptr
  %end = llvm.load %endp : !llvm.ptr -> !llvm.ptr
  %ci = llvm.ptrtoint %cur : !llvm.ptr to IN
  %ei = llvm.ptrtoint %end : !llvm.ptr to IN
  %bumped = llvm.add %ci, %am1 : IN
  %ai = llvm.and %bumped, %mask : IN
  %nowrap = llvm.icmp "uge" %ai, %ci : IN
  %inside = llvm.icmp "ule" %ai, %ei : IN
  %room = llvm.sub %ei, %ai : IN
  %enough = llvm.icmp "uge" %room, %n : IN
  %live = llvm.icmp "ne" %ci, %zero : IN
  %ok1 = llvm.and %nowrap, %inside : i1
  %ok2 = llvm.and %ok1, %enough : i1
  %ok = llvm.and %ok2, %live : i1
  llvm.cond_br %ok, ^take, ^grow
^take:
  %pad = llvm.sub %ai, %ci : IN
  %aligned = llvm.getelementptr %cur[%pad] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %next = llvm.getelementptr %aligned[%n] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %next, %curp : !llvm.ptr, !llvm.ptr
  llvm.return %aligned : !llvm.ptr
^grow:
  %header = llvm.mlir.constant(16 : IN) : IN
  %extra = llvm.add %align, %header : IN
  %need = llvm.add %n, %extra : IN
  %wrapped = llvm.icmp "ult" %need, %n : IN
  %toolong = llvm.icmp "slt" %need, %zero : IN
  %unfit = llvm.or %wrapped, %toolong : i1
  llvm.cond_br %unfit, ^fail, ^size
^size:
  %min = llvm.mlir.constant(65536 : IN) : IN
  %small = llvm.icmp "ult" %need, %min : IN
  %bytes = llvm.select %small, %min, %need : i1, IN
  %chunk = llvm.call @malloc(%bytes) : (IN) -> !llvm.ptr
  %null = llvm.mlir.zero : !llvm.ptr
  %failed = llvm.icmp "eq" %chunk, %null : !llvm.ptr
  llvm.cond_br %failed, ^fail, ^link
^link:
  %headp = llvm.getelementptr %s[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr, ptr)>
  %head = llvm.load %headp : !llvm.ptr -> !llvm.ptr
  llvm.store %head, %chunk : !llvm.ptr, !llvm.ptr
  llvm.store %chunk, %headp : !llvm.ptr, !llvm.ptr
  %first = llvm.getelementptr %chunk[%header] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %last = llvm.getelementptr %chunk[%bytes] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %first, %curp : !llvm.ptr, !llvm.ptr
  llvm.store %last, %endp : !llvm.ptr, !llvm.ptr
  llvm.br ^try
^fail:
  %none = llvm.mlir.zero : !llvm.ptr
  llvm.return %none : !llvm.ptr
}
llvm.func private @__sec_arena_destroy(%s: !llvm.ptr) {
  %headp = llvm.getelementptr %s[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr, ptr)>
  %h = llvm.load %headp : !llvm.ptr -> !llvm.ptr
  llvm.br ^loop(%h : !llvm.ptr)
^loop(%c: !llvm.ptr):
  %null = llvm.mlir.zero : !llvm.ptr
  %done = llvm.icmp "eq" %c, %null : !llvm.ptr
  llvm.cond_br %done, ^end, ^body
^body:
  %next = llvm.load %c : !llvm.ptr -> !llvm.ptr
  llvm.call @free(%c) : (!llvm.ptr) -> ()
  llvm.br ^loop(%next : !llvm.ptr)
^end:
  %empty = llvm.mlir.zero : !llvm.struct<(ptr, ptr, ptr)>
  llvm.store %empty, %s : !llvm.struct<(ptr, ptr, ptr)>, !llvm.ptr
  llvm.return
}
llvm.func private @__sec_dynamic_array_grow(%slot: !llvm.ptr, %s: !llvm.ptr, %count: IN, %stride: IN, %align: IN) -> i8 {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %four = llvm.mlir.constant(4 : IN) : IN
  %grown = llvm.mlir.constant(0 : i8) : i8
  %refused = llvm.mlir.constant(1 : i8) : i8
  %invalid = llvm.mlir.constant(2 : i8) : i8
  %datap = llvm.getelementptr %slot[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %lenp = llvm.getelementptr %slot[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %capp = llvm.getelementptr %slot[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %allp = llvm.getelementptr %slot[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %data = llvm.load %datap : !llvm.ptr -> !llvm.ptr
  %len = llvm.load %lenp : !llvm.ptr -> IN
  %cap = llvm.load %capp : !llvm.ptr -> IN
  %ones = llvm.sub %zero, %one : IN
  %largest = llvm.lshr %ones, %one : IN
  %chunkheader = llvm.mlir.constant(16 : IN) : IN
  %overhead = llvm.add %align, %chunkheader : IN
  %payload = llvm.sub %largest, %overhead : IN
  %limit = llvm.udiv %payload, %stride : IN
  %need = llvm.add %len, %count : IN
  %nowrap = llvm.icmp "uge" %need, %len : IN
  %within = llvm.icmp "ule" %need, %limit : IN
  %sized = llvm.and %nowrap, %within : i1
  llvm.cond_br %sized, ^choose, ^oversized
^oversized:
  llvm.return %invalid : i8
^choose:
  %twice = llvm.shl %cap, %one : IN
  %small = llvm.icmp "ult" %twice, %four : IN
  %least = llvm.select %small, %four, %twice : i1, IN
  %more = llvm.icmp "ugt" %least, %need : IN
  %fits = llvm.icmp "ule" %least, %limit : IN
  %roomy = llvm.and %more, %fits : i1
  %capacity = llvm.select %roomy, %least, %need : i1, IN
  %bytes = llvm.mul %capacity, %stride : IN
  %fresh = llvm.call @__sec_arena_alloc(%s, %bytes, %align) : (!llvm.ptr, IN, IN) -> !llvm.ptr
  %null = llvm.mlir.zero : !llvm.ptr
  %failed = llvm.icmp "eq" %fresh, %null : !llvm.ptr
  llvm.cond_br %failed, ^full, ^publish
^full:
  llvm.return %refused : i8
^publish:
  %used = llvm.mul %len, %stride : IN
  "llvm.intr.memcpy"(%fresh, %data, %used) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  llvm.store %fresh, %datap : !llvm.ptr, !llvm.ptr
  llvm.store %capacity, %capp : IN, !llvm.ptr
  llvm.store %s, %allp : !llvm.ptr, !llvm.ptr
  llvm.return %grown : i8
}
llvm.func private @__sec_arena_owned_create(%cap: IN, %growable: i1) -> !llvm.struct<(ptr, i8)> {
  %null = llvm.mlir.zero : !llvm.ptr
  %overhead = llvm.mlir.constant(48 : IN) : IN
  %need = llvm.add %cap, %overhead : IN
  %nosize = llvm.mlir.constant(0 : IN) : IN
  %overflows = llvm.icmp "ult" %need, %cap : IN
  %toolong = llvm.icmp "slt" %need, %nosize : IN
  %wrapped = llvm.or %overflows, %toolong : i1
  %none = llvm.mlir.undef : !llvm.struct<(ptr, i8)>
  %noneptr = llvm.insertvalue %null, %none[0] : !llvm.struct<(ptr, i8)>
  llvm.cond_br %wrapped, ^invalid, ^acquire
^acquire:
  %start = llvm.call @malloc(%need) : (IN) -> !llvm.ptr
  %failed = llvm.icmp "eq" %start, %null : !llvm.ptr
  llvm.cond_br %failed, ^oom, ^ready
^ready:
  %zero64 = llvm.mlir.constant(0 : i64) : i64
  llvm.store %zero64, %start : i64, !llvm.ptr
  %base = llvm.getelementptr %start[48] : (!llvm.ptr) -> !llvm.ptr, i8
  %flagsp = llvm.getelementptr %base[-40] : (!llvm.ptr) -> !llvm.ptr, i8
  %flags = llvm.zext %growable : i1 to IN
  llvm.store %flags, %flagsp : IN, !llvm.ptr
  %nextp = llvm.getelementptr %base[-32] : (!llvm.ptr) -> !llvm.ptr, i8
  %capp = llvm.getelementptr %base[-24] : (!llvm.ptr) -> !llvm.ptr, i8
  %firstp = llvm.getelementptr %base[-16] : (!llvm.ptr) -> !llvm.ptr, i8
  %recordp = llvm.getelementptr %base[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %null, %nextp : !llvm.ptr, !llvm.ptr
  llvm.store %cap, %capp : IN, !llvm.ptr
  llvm.store %base, %firstp : !llvm.ptr, !llvm.ptr
  llvm.store %start, %recordp : !llvm.ptr, !llvm.ptr
  %okstatus = llvm.mlir.constant(0 : i8) : i8
  %r0 = llvm.insertvalue %base, %none[0] : !llvm.struct<(ptr, i8)>
  %r1 = llvm.insertvalue %okstatus, %r0[1] : !llvm.struct<(ptr, i8)>
  llvm.return %r1 : !llvm.struct<(ptr, i8)>
^invalid:
  %invalidstatus = llvm.mlir.constant(1 : i8) : i8
  %i1 = llvm.insertvalue %invalidstatus, %noneptr[1] : !llvm.struct<(ptr, i8)>
  llvm.return %i1 : !llvm.struct<(ptr, i8)>
^oom:
  %oomstatus = llvm.mlir.constant(2 : i8) : i8
  %o1 = llvm.insertvalue %oomstatus, %noneptr[1] : !llvm.struct<(ptr, i8)>
  llvm.return %o1 : !llvm.struct<(ptr, i8)>
}
llvm.mlir.global private constant @__sec_arena_lent_backing(0 : i8) : i8
llvm.func private @__sec_arena_lent_create(%data: !llvm.ptr, %len: IN) -> !llvm.struct<(ptr, IN, IN, ptr)> {
  %none = llvm.mlir.zero : !llvm.struct<(ptr, IN, IN, ptr)>
  %zero = llvm.mlir.constant(0 : IN) : IN
  %seven = llvm.mlir.constant(7 : IN) : IN
  %eight = llvm.mlir.constant(8 : IN) : IN
  %address = llvm.ptrtoint %data : !llvm.ptr to IN
  %negated = llvm.sub %zero, %address : IN
  %padding = llvm.and %negated, %seven : IN
  %overhead = llvm.add %padding, %eight : IN
  %room = llvm.icmp "ule" %overhead, %len : IN
  llvm.cond_br %room, ^record, ^empty
^record:
  %start = llvm.getelementptr %data[%padding] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %epoch = llvm.mlir.constant(0 : i64) : i64
  llvm.store %epoch, %start : i64, !llvm.ptr
  %base = llvm.getelementptr %start[8] : (!llvm.ptr) -> !llvm.ptr, i8
  %capacity = llvm.sub %len, %overhead : IN
  %r0 = llvm.insertvalue %base, %none[0] : !llvm.struct<(ptr, IN, IN, ptr)>
  %r1 = llvm.insertvalue %capacity, %r0[2] : !llvm.struct<(ptr, IN, IN, ptr)>
  llvm.return %r1 : !llvm.struct<(ptr, IN, IN, ptr)>
^empty:
  %marker = llvm.mlir.addressof @__sec_arena_lent_backing : !llvm.ptr
  %e0 = llvm.insertvalue %marker, %none[3] : !llvm.struct<(ptr, IN, IN, ptr)>
  llvm.return %e0 : !llvm.struct<(ptr, IN, IN, ptr)>
}
llvm.func private @__sec_arena_lent_new(%slot: !llvm.ptr, %size: IN, %align: IN) -> !llvm.struct<(ptr, ptr, i64, i8)> {
  %cursorp = llvm.getelementptr %slot[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %capp = llvm.getelementptr %slot[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %b = llvm.load %slot : !llvm.ptr -> !llvm.ptr
  %c = llvm.load %cursorp : !llvm.ptr -> IN
  %k = llvm.load %capp : !llvm.ptr -> IN
  %none = llvm.mlir.zero : !llvm.struct<(ptr, ptr, i64, i8)>
  %null = llvm.mlir.zero : !llvm.ptr
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %am1 = llvm.sub %align, %one : IN
  %mask = llvm.sub %zero, %align : IN
  %nobase = llvm.icmp "eq" %b, %null : !llvm.ptr
  llvm.cond_br %nobase, ^oom, ^fit
^fit:
  %bi = llvm.ptrtoint %b : !llvm.ptr to IN
  %at = llvm.add %bi, %c : IN
  %bumped = llvm.add %at, %am1 : IN
  %ai = llvm.and %bumped, %mask : IN
  %nowrap = llvm.icmp "uge" %ai, %at : IN
  %off = llvm.sub %ai, %bi : IN
  %end = llvm.add %off, %size : IN
  %nowrapend = llvm.icmp "uge" %end, %off : IN
  %inside = llvm.icmp "ule" %end, %k : IN
  %ok1 = llvm.and %nowrap, %nowrapend : i1
  %ok = llvm.and %ok1, %inside : i1
  llvm.cond_br %ok, ^take, ^oom
^take:
  llvm.store %end, %cursorp : IN, !llvm.ptr
  %p = llvm.getelementptr %b[%off] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %z8 = llvm.mlir.constant(0 : i8) : i8
  "llvm.intr.memset"(%p, %z8, %size) <{isVolatile = false}> : (!llvm.ptr, i8, IN) -> ()
  %domain = llvm.getelementptr %b[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %epoch = llvm.load %domain : !llvm.ptr -> i64
  %r0 = llvm.insertvalue %p, %none[0] : !llvm.struct<(ptr, ptr, i64, i8)>
  %r1 = llvm.insertvalue %domain, %r0[1] : !llvm.struct<(ptr, ptr, i64, i8)>
  %r2 = llvm.insertvalue %epoch, %r1[2] : !llvm.struct<(ptr, ptr, i64, i8)>
  llvm.return %r2 : !llvm.struct<(ptr, ptr, i64, i8)>
^oom:
  %oomstatus = llvm.mlir.constant(2 : i8) : i8
  %o1 = llvm.insertvalue %oomstatus, %none[3] : !llvm.struct<(ptr, ptr, i64, i8)>
  llvm.return %o1 : !llvm.struct<(ptr, ptr, i64, i8)>
}
llvm.func private @__sec_arena_owned_reset(%slot: !llvm.ptr, %checked: i1) {
  %basep = llvm.getelementptr %slot[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %cursorp = llvm.getelementptr %slot[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %capp = llvm.getelementptr %slot[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %base = llvm.load %basep : !llvm.ptr -> !llvm.ptr
  %nobacking = llvm.mlir.zero : !llvm.ptr
  %empty = llvm.icmp "eq" %base, %nobacking : !llvm.ptr
  llvm.cond_br %empty, ^done, ^record
^done:
  llvm.return
^record:
  %allocatorp = llvm.getelementptr %slot[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %allocator = llvm.load %allocatorp : !llvm.ptr -> !llvm.ptr
  %lent = llvm.icmp "eq" %allocator, %nobacking : !llvm.ptr
  %recordp = llvm.getelementptr %base[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %named = llvm.load %recordp : !llvm.ptr -> !llvm.ptr
  %record = llvm.select %lent, %recordp, %named : i1, !llvm.ptr
  %e = llvm.load %record : !llvm.ptr -> i64
  %max = llvm.mlir.constant(-1 : i64) : i64
  %full = llvm.icmp "eq" %e, %max : i64
  %stop = llvm.and %checked, %full : i1
  llvm.cond_br %stop, ^exhausted, ^reset
^exhausted:
  "llvm.intr.trap"() : () -> ()
  llvm.unreachable
^reset:
  %one64 = llvm.mlir.constant(1 : i64) : i64
  %next = llvm.add %e, %one64 : i64
  llvm.store %next, %record : i64, !llvm.ptr
  %zero = llvm.mlir.constant(0 : IN) : IN
  llvm.store %zero, %cursorp : IN, !llvm.ptr
  llvm.cond_br %lent, ^done, ^rewind
^rewind:
  %firstp = llvm.getelementptr %base[-16] : (!llvm.ptr) -> !llvm.ptr, i8
  %first = llvm.load %firstp : !llvm.ptr -> !llvm.ptr
  %firstcapp = llvm.getelementptr %first[-24] : (!llvm.ptr) -> !llvm.ptr, i8
  %firstcap = llvm.load %firstcapp : !llvm.ptr -> IN
  llvm.store %first, %basep : !llvm.ptr, !llvm.ptr
  llvm.store %firstcap, %capp : IN, !llvm.ptr
  llvm.return
}
llvm.func private @__sec_arena_owned_release(%base: !llvm.ptr, %allocator: !llvm.ptr) {
  %nobacking = llvm.mlir.zero : !llvm.ptr
  %nobase = llvm.icmp "eq" %base, %nobacking : !llvm.ptr
  %noprovider = llvm.icmp "eq" %allocator, %nobacking : !llvm.ptr
  %empty = llvm.or %nobase, %noprovider : i1
  llvm.cond_br %empty, ^done, ^chain
^chain:
  %firstp = llvm.getelementptr %base[-16] : (!llvm.ptr) -> !llvm.ptr, i8
  %first = llvm.load %firstp : !llvm.ptr -> !llvm.ptr
  %recordp = llvm.getelementptr %base[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %record = llvm.load %recordp : !llvm.ptr -> !llvm.ptr
  llvm.br ^loop(%first : !llvm.ptr)
^loop(%c: !llvm.ptr):
  %end = llvm.icmp "eq" %c, %nobacking : !llvm.ptr
  llvm.cond_br %end, ^done, ^free
^free:
  %nextp = llvm.getelementptr %c[-32] : (!llvm.ptr) -> !llvm.ptr, i8
  %after = llvm.load %nextp : !llvm.ptr -> !llvm.ptr
  %header = llvm.getelementptr %c[-40] : (!llvm.ptr) -> !llvm.ptr, i8
  %isfirst = llvm.icmp "eq" %c, %first : !llvm.ptr
  %start = llvm.select %isfirst, %record, %header : i1, !llvm.ptr
  llvm.call @free(%start) : (!llvm.ptr) -> ()
  llvm.br ^loop(%after : !llvm.ptr)
^done:
  llvm.return
}
llvm.mlir.global private constant @__sec_arena_system_heap(0 : i8) : i8
llvm.func private @__sec_arena_owned_new(%slot: !llvm.ptr, %size: IN, %align: IN, %mode: i8, %defaultgrows: i1) -> !llvm.struct<(ptr, ptr, i64, i8)> {
  %basep = llvm.getelementptr %slot[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %cursorp = llvm.getelementptr %slot[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %capp = llvm.getelementptr %slot[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %allocatorp = llvm.getelementptr %slot[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %base = llvm.load %basep : !llvm.ptr -> !llvm.ptr
  %cursor = llvm.load %cursorp : !llvm.ptr -> IN
  %cap = llvm.load %capp : !llvm.ptr -> IN
  %none = llvm.mlir.zero : !llvm.struct<(ptr, ptr, i64, i8)>
  %null = llvm.mlir.zero : !llvm.ptr
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %true = llvm.mlir.constant(true) : i1
  %grows = llvm.mlir.constant(1 : i8) : i8
  %fromvalue = llvm.mlir.constant(2 : i8) : i8
  %always = llvm.icmp "eq" %mode, %grows : i8
  %runtime = llvm.icmp "eq" %mode, %fromvalue : i8
  %am1 = llvm.sub %align, %one : IN
  %mask = llvm.sub %zero, %align : IN
  %nobase = llvm.icmp "eq" %base, %null : !llvm.ptr
  %allocator = llvm.load %allocatorp : !llvm.ptr -> !llvm.ptr
  llvm.cond_br %nobase, ^empty, ^fit(%base, %cursor, %cap : !llvm.ptr, IN, IN)
^empty:
  %unlent = llvm.icmp "eq" %allocator, %null : !llvm.ptr
  %runtimeempty = llvm.and %runtime, %unlent : i1
  %runtimedefault = llvm.and %runtimeempty, %defaultgrows : i1
  %firstgrows = llvm.or %always, %runtimedefault : i1
  llvm.cond_br %firstgrows, ^first, ^oom
^first:
  %fsa = llvm.add %size, %align : IN
  %fwrapsa = llvm.icmp "ult" %fsa, %size : IN
  %fmin = llvm.mlir.constant(64 : IN) : IN
  %fsmall = llvm.icmp "ult" %fsa, %fmin : IN
  %fusable = llvm.select %fsmall, %fmin, %fsa : i1, IN
  %foverhead = llvm.mlir.constant(48 : IN) : IN
  %fneed = llvm.add %fusable, %foverhead : IN
  %fwrapneed = llvm.icmp "ult" %fneed, %fusable : IN
  %ftoolong = llvm.icmp "slt" %fneed, %zero : IN
  %fwraps = llvm.or %fwrapsa, %fwrapneed : i1
  %finvalid = llvm.or %fwraps, %ftoolong : i1
  llvm.cond_br %finvalid, ^invalid, ^firstmalloc
^firstmalloc:
  %fstart = llvm.call @malloc(%fneed) : (IN) -> !llvm.ptr
  %frefused = llvm.icmp "eq" %fstart, %null : !llvm.ptr
  llvm.cond_br %frefused, ^oom, ^firstlink
^firstlink:
  %zero64 = llvm.mlir.constant(0 : i64) : i64
  llvm.store %zero64, %fstart : i64, !llvm.ptr
  %fb = llvm.getelementptr %fstart[48] : (!llvm.ptr) -> !llvm.ptr, i8
  %fflagsp = llvm.getelementptr %fb[-40] : (!llvm.ptr) -> !llvm.ptr, i8
  %fnextp = llvm.getelementptr %fb[-32] : (!llvm.ptr) -> !llvm.ptr, i8
  %fcapp = llvm.getelementptr %fb[-24] : (!llvm.ptr) -> !llvm.ptr, i8
  %ffirstp = llvm.getelementptr %fb[-16] : (!llvm.ptr) -> !llvm.ptr, i8
  %frecordp = llvm.getelementptr %fb[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %one, %fflagsp : IN, !llvm.ptr
  llvm.store %null, %fnextp : !llvm.ptr, !llvm.ptr
  llvm.store %fusable, %fcapp : IN, !llvm.ptr
  llvm.store %fb, %ffirstp : !llvm.ptr, !llvm.ptr
  llvm.store %fstart, %frecordp : !llvm.ptr, !llvm.ptr
  %heap = llvm.mlir.addressof @__sec_arena_system_heap : !llvm.ptr
  llvm.store %heap, %allocatorp : !llvm.ptr, !llvm.ptr
  llvm.br ^fit(%fb, %zero, %fusable : !llvm.ptr, IN, IN)
^fit(%b: !llvm.ptr, %c: IN, %k: IN):
  %bi = llvm.ptrtoint %b : !llvm.ptr to IN
  %at = llvm.add %bi, %c : IN
  %bumped = llvm.add %at, %am1 : IN
  %ai = llvm.and %bumped, %mask : IN
  %nowrap = llvm.icmp "uge" %ai, %at : IN
  %off = llvm.sub %ai, %bi : IN
  %end = llvm.add %off, %size : IN
  %nowrapend = llvm.icmp "uge" %end, %off : IN
  %inside = llvm.icmp "ule" %end, %k : IN
  %ok1 = llvm.and %nowrap, %nowrapend : i1
  %ok = llvm.and %ok1, %inside : i1
  llvm.cond_br %ok, ^take(%b, %off, %end, %k : !llvm.ptr, IN, IN, IN), ^full(%b, %k : !llvm.ptr, IN)
^full(%gb: !llvm.ptr, %gk: IN):
  %gallocator = llvm.load %allocatorp : !llvm.ptr -> !llvm.ptr
  %glent = llvm.icmp "eq" %gallocator, %null : !llvm.ptr
  llvm.cond_br %glent, ^oom, ^policy
^policy:
  %gflagsp = llvm.getelementptr %gb[-40] : (!llvm.ptr) -> !llvm.ptr, i8
  %gflags = llvm.load %gflagsp : !llvm.ptr -> IN
  %gflag = llvm.icmp "ne" %gflags, %zero : IN
  %grun = llvm.and %runtime, %gflag : i1
  %grow = llvm.or %always, %grun : i1
  llvm.cond_br %grow, ^walk(%gb, %gk : !llvm.ptr, IN), ^oom
^walk(%wb: !llvm.ptr, %wk: IN):
  %nextp = llvm.getelementptr %wb[-32] : (!llvm.ptr) -> !llvm.ptr, i8
  %n = llvm.load %nextp : !llvm.ptr -> !llvm.ptr
  %last = llvm.icmp "eq" %n, %null : !llvm.ptr
  llvm.cond_br %last, ^acquire(%wb, %wk : !llvm.ptr, IN), ^retained(%n : !llvm.ptr)
^retained(%rb: !llvm.ptr):
  %rcapp = llvm.getelementptr %rb[-24] : (!llvm.ptr) -> !llvm.ptr, i8
  %rk = llvm.load %rcapp : !llvm.ptr -> IN
  llvm.br ^fit(%rb, %zero, %rk : !llvm.ptr, IN, IN)
^acquire(%lb: !llvm.ptr, %lk: IN):
  %sa = llvm.add %size, %align : IN
  %wrapsa = llvm.icmp "ult" %sa, %size : IN
  %dk = llvm.add %lk, %lk : IN
  %headersize = llvm.mlir.constant(40 : IN) : IN
  %ones = llvm.sub %zero, %one : IN
  %largest = llvm.lshr %ones, %one : IN
  %most = llvm.sub %largest, %headersize : IN
  %wrapdk = llvm.icmp "ult" %dk, %lk : IN
  %bigger = llvm.icmp "ugt" %dk, %sa : IN
  %nodk = llvm.xor %wrapdk, %true : i1
  %dkfits = llvm.icmp "ule" %dk, %most : IN
  %dkvalid = llvm.and %nodk, %dkfits : i1
  %usedk = llvm.and %bigger, %dkvalid : i1
  %usable = llvm.select %usedk, %dk, %sa : i1, IN
  %need = llvm.add %usable, %headersize : IN
  %wrapneed = llvm.icmp "ult" %need, %usable : IN
  %toolong = llvm.icmp "slt" %need, %zero : IN
  %wraps = llvm.or %wrapsa, %wrapneed : i1
  %invalidsize = llvm.or %wraps, %toolong : i1
  llvm.cond_br %invalidsize, ^invalid, ^malloc
^malloc:
  %chunk = llvm.call @malloc(%need) : (IN) -> !llvm.ptr
  %refused = llvm.icmp "eq" %chunk, %null : !llvm.ptr
  llvm.cond_br %refused, ^oom, ^link
^link:
  %nb = llvm.getelementptr %chunk[40] : (!llvm.ptr) -> !llvm.ptr, i8
  %nnextp = llvm.getelementptr %chunk[8] : (!llvm.ptr) -> !llvm.ptr, i8
  %ncapp = llvm.getelementptr %chunk[16] : (!llvm.ptr) -> !llvm.ptr, i8
  %nfirstp = llvm.getelementptr %chunk[24] : (!llvm.ptr) -> !llvm.ptr, i8
  %nrecordp = llvm.getelementptr %chunk[32] : (!llvm.ptr) -> !llvm.ptr, i8
  %lfirstp = llvm.getelementptr %lb[-16] : (!llvm.ptr) -> !llvm.ptr, i8
  %lrecordp = llvm.getelementptr %lb[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %lnextp = llvm.getelementptr %lb[-32] : (!llvm.ptr) -> !llvm.ptr, i8
  %lfirst = llvm.load %lfirstp : !llvm.ptr -> !llvm.ptr
  %lrecord = llvm.load %lrecordp : !llvm.ptr -> !llvm.ptr
  llvm.store %one, %chunk : IN, !llvm.ptr
  llvm.store %null, %nnextp : !llvm.ptr, !llvm.ptr
  llvm.store %usable, %ncapp : IN, !llvm.ptr
  llvm.store %lfirst, %nfirstp : !llvm.ptr, !llvm.ptr
  llvm.store %lrecord, %nrecordp : !llvm.ptr, !llvm.ptr
  llvm.store %nb, %lnextp : !llvm.ptr, !llvm.ptr
  llvm.br ^fit(%nb, %zero, %usable : !llvm.ptr, IN, IN)
^take(%tb: !llvm.ptr, %toff: IN, %tend: IN, %tk: IN):
  llvm.store %tb, %basep : !llvm.ptr, !llvm.ptr
  llvm.store %tend, %cursorp : IN, !llvm.ptr
  llvm.store %tk, %capp : IN, !llvm.ptr
  %p = llvm.getelementptr %tb[%toff] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %z8 = llvm.mlir.constant(0 : i8) : i8
  "llvm.intr.memset"(%p, %z8, %size) <{isVolatile = false}> : (!llvm.ptr, i8, IN) -> ()
  %trecordp = llvm.getelementptr %tb[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %tnamed = llvm.load %trecordp : !llvm.ptr -> !llvm.ptr
  %tallocator = llvm.load %allocatorp : !llvm.ptr -> !llvm.ptr
  %tlent = llvm.icmp "eq" %tallocator, %null : !llvm.ptr
  %domain = llvm.select %tlent, %trecordp, %tnamed : i1, !llvm.ptr
  %epoch = llvm.load %domain : !llvm.ptr -> i64
  %r0 = llvm.insertvalue %p, %none[0] : !llvm.struct<(ptr, ptr, i64, i8)>
  %r1 = llvm.insertvalue %domain, %r0[1] : !llvm.struct<(ptr, ptr, i64, i8)>
  %r2 = llvm.insertvalue %epoch, %r1[2] : !llvm.struct<(ptr, ptr, i64, i8)>
  llvm.return %r2 : !llvm.struct<(ptr, ptr, i64, i8)>
^oom:
  %oomstatus = llvm.mlir.constant(2 : i8) : i8
  %o1 = llvm.insertvalue %oomstatus, %none[3] : !llvm.struct<(ptr, ptr, i64, i8)>
  llvm.return %o1 : !llvm.struct<(ptr, ptr, i64, i8)>
^invalid:
  %invalidstatus = llvm.mlir.constant(1 : i8) : i8
  %i1v = llvm.insertvalue %invalidstatus, %none[3] : !llvm.struct<(ptr, ptr, i64, i8)>
  llvm.return %i1v : !llvm.struct<(ptr, ptr, i64, i8)>
}
llvm.func private @__sec_arena_has_reset_headroom(%slot: !llvm.ptr) -> i1 {
  %basep = llvm.getelementptr %slot[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %base = llvm.load %basep : !llvm.ptr -> !llvm.ptr
  %nobacking = llvm.mlir.zero : !llvm.ptr
  %empty = llvm.icmp "eq" %base, %nobacking : !llvm.ptr
  %yes = llvm.mlir.constant(true) : i1
  llvm.cond_br %empty, ^done(%yes : i1), ^record
^record:
  %allocatorp = llvm.getelementptr %slot[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN, IN, ptr)>
  %allocator = llvm.load %allocatorp : !llvm.ptr -> !llvm.ptr
  %lent = llvm.icmp "eq" %allocator, %nobacking : !llvm.ptr
  %recordp = llvm.getelementptr %base[-8] : (!llvm.ptr) -> !llvm.ptr, i8
  %named = llvm.load %recordp : !llvm.ptr -> !llvm.ptr
  %record = llvm.select %lent, %recordp, %named : i1, !llvm.ptr
  %e = llvm.load %record : !llvm.ptr -> i64
  %max = llvm.mlir.constant(-1 : i64) : i64
  %room = llvm.icmp "ne" %e, %max : i64
  llvm.br ^done(%room : i1)
^done(%result: i1):
  llvm.return %result : i1
}
llvm.func private @__sec_string_concat_try(%s: !llvm.ptr, %parts: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN, i8)> {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %ok = llvm.mlir.constant(0 : i8) : i8
  %invalid = llvm.mlir.constant(1 : i8) : i8
  %oom = llvm.mlir.constant(2 : i8) : i8
  %nullp = llvm.mlir.zero : !llvm.ptr
  llvm.br ^sum(%zero, %zero : IN, IN)
^sum(%i: IN, %total: IN):
  %more = llvm.icmp "ult" %i, %count : IN
  llvm.cond_br %more, ^add, ^sized
^add:
  %lp = llvm.getelementptr %parts[%i, 1] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %len = llvm.load %lp : !llvm.ptr -> IN
  %grown = llvm.add %total, %len : IN
  %over = llvm.icmp "ult" %grown, %total : IN
  %ni = llvm.add %i, %one : IN
  llvm.cond_br %over, ^fail(%invalid : i8), ^sum(%ni, %grown : IN, IN)
^sized:
  %empty = llvm.icmp "eq" %total, %zero : IN
  llvm.cond_br %empty, ^done(%nullp, %zero : !llvm.ptr, IN), ^measured_total
^measured_total:
  %tones = llvm.sub %zero, %one : IN
  %tlargest = llvm.lshr %tones, %one : IN
  %toverhead = llvm.mlir.constant(17 : IN) : IN
  %tmost = llvm.sub %tlargest, %toverhead : IN
  %ttoolong = llvm.icmp "ugt" %total, %tmost : IN
  llvm.cond_br %ttoolong, ^fail(%invalid : i8), ^allocate
^allocate:
  %data = llvm.call @__sec_arena_alloc(%s, %total, %one) : (!llvm.ptr, IN, IN) -> !llvm.ptr
  %failed = llvm.icmp "eq" %data, %nullp : !llvm.ptr
  llvm.cond_br %failed, ^fail(%oom : i8), ^copy(%zero, %zero : IN, IN)
^copy(%j: IN, %at: IN):
  %left = llvm.icmp "ult" %j, %count : IN
  llvm.cond_br %left, ^piece, ^done(%data, %total : !llvm.ptr, IN)
^piece:
  %sp = llvm.getelementptr %parts[%j, 0] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %np = llvm.getelementptr %parts[%j, 1] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %src = llvm.load %sp : !llvm.ptr -> !llvm.ptr
  %n = llvm.load %np : !llvm.ptr -> IN
  %dst = llvm.getelementptr %data[%at] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  "llvm.intr.memcpy"(%dst, %src, %n) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %nat = llvm.add %at, %n : IN
  %nj = llvm.add %j, %one : IN
  llvm.br ^copy(%nj, %nat : IN, IN)
^done(%p: !llvm.ptr, %bytes: IN):
  %u = llvm.mlir.undef : !llvm.struct<(ptr, IN, i8)>
  %d0 = llvm.insertvalue %p, %u[0] : !llvm.struct<(ptr, IN, i8)>
  %d1 = llvm.insertvalue %bytes, %d0[1] : !llvm.struct<(ptr, IN, i8)>
  %d2 = llvm.insertvalue %ok, %d1[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %d2 : !llvm.struct<(ptr, IN, i8)>
^fail(%status: i8):
  %f = llvm.mlir.zero : !llvm.struct<(ptr, IN, i8)>
  %f2 = llvm.insertvalue %status, %f[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %f2 : !llvm.struct<(ptr, IN, i8)>
}
llvm.func private @__sec_string_repeat_try(%s: !llvm.ptr, %part: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN, i8)> {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %ok = llvm.mlir.constant(0 : i8) : i8
  %invalid = llvm.mlir.constant(1 : i8) : i8
  %oom = llvm.mlir.constant(2 : i8) : i8
  %nullp = llvm.mlir.zero : !llvm.ptr
  %src = llvm.load %part : !llvm.ptr -> !llvm.ptr
  %np = llvm.getelementptr %part[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %n = llvm.load %np : !llvm.ptr -> IN
  %total = llvm.mul %n, %count : IN
  %notext = llvm.icmp "eq" %n, %zero : IN
  %nocount = llvm.icmp "eq" %count, %zero : IN
  %empty = llvm.or %notext, %nocount : i1
  llvm.cond_br %empty, ^done(%nullp, %zero : !llvm.ptr, IN), ^sized
^sized:
  %ones = llvm.sub %zero, %one : IN
  %largest = llvm.lshr %ones, %one : IN
  %textoverhead = llvm.mlir.constant(17 : IN) : IN
  %most = llvm.sub %largest, %textoverhead : IN
  %limit = llvm.udiv %most, %n : IN
  %over = llvm.icmp "ugt" %count, %limit : IN
  llvm.cond_br %over, ^fail(%invalid : i8), ^allocate
^allocate:
  %data = llvm.call @__sec_arena_alloc(%s, %total, %one) : (!llvm.ptr, IN, IN) -> !llvm.ptr
  %failed = llvm.icmp "eq" %data, %nullp : !llvm.ptr
  llvm.cond_br %failed, ^fail(%oom : i8), ^copy(%zero : IN)
^copy(%at: IN):
  %left = llvm.icmp "ult" %at, %total : IN
  llvm.cond_br %left, ^piece, ^done(%data, %total : !llvm.ptr, IN)
^piece:
  %dst = llvm.getelementptr %data[%at] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  "llvm.intr.memcpy"(%dst, %src, %n) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %nat = llvm.add %at, %n : IN
  llvm.br ^copy(%nat : IN)
^done(%p: !llvm.ptr, %bytes: IN):
  %u = llvm.mlir.undef : !llvm.struct<(ptr, IN, i8)>
  %d0 = llvm.insertvalue %p, %u[0] : !llvm.struct<(ptr, IN, i8)>
  %d1 = llvm.insertvalue %bytes, %d0[1] : !llvm.struct<(ptr, IN, i8)>
  %d2 = llvm.insertvalue %ok, %d1[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %d2 : !llvm.struct<(ptr, IN, i8)>
^fail(%status: i8):
  %f = llvm.mlir.zero : !llvm.struct<(ptr, IN, i8)>
  %f2 = llvm.insertvalue %status, %f[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %f2 : !llvm.struct<(ptr, IN, i8)>
}
llvm.func private @__sec_string_concat(%s: !llvm.ptr, %parts: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN)> {
  %r = llvm.call @__sec_string_concat_try(%s, %parts, %count) : (!llvm.ptr, !llvm.ptr, IN) -> !llvm.struct<(ptr, IN, i8)>
  %status = llvm.extractvalue %r[2] : !llvm.struct<(ptr, IN, i8)>
  %zero = llvm.mlir.constant(0 : i8) : i8
  %good = llvm.icmp "eq" %status, %zero : i8
  llvm.cond_br %good, ^ok, ^trap
^ok:
  %p = llvm.extractvalue %r[0] : !llvm.struct<(ptr, IN, i8)>
  %n = llvm.extractvalue %r[1] : !llvm.struct<(ptr, IN, i8)>
  %u = llvm.mlir.undef : !llvm.struct<(ptr, IN)>
  %d0 = llvm.insertvalue %p, %u[0] : !llvm.struct<(ptr, IN)>
  %d1 = llvm.insertvalue %n, %d0[1] : !llvm.struct<(ptr, IN)>
  llvm.return %d1 : !llvm.struct<(ptr, IN)>
^trap:
  "llvm.intr.trap"() : () -> ()
  llvm.unreachable
}
llvm.func private @__sec_utf8_valid_prefix(%src: !llvm.ptr, %n: IN) -> IN {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %two = llvm.mlir.constant(2 : IN) : IN
  %three = llvm.mlir.constant(3 : IN) : IN
  %four = llvm.mlir.constant(4 : IN) : IN
  %b80 = llvm.mlir.constant(128 : i32) : i32
  %b8f = llvm.mlir.constant(143 : i32) : i32
  %b90 = llvm.mlir.constant(144 : i32) : i32
  %b9f = llvm.mlir.constant(159 : i32) : i32
  %ba0 = llvm.mlir.constant(160 : i32) : i32
  %bbf = llvm.mlir.constant(191 : i32) : i32
  %bc2 = llvm.mlir.constant(194 : i32) : i32
  %be0 = llvm.mlir.constant(224 : i32) : i32
  %bed = llvm.mlir.constant(237 : i32) : i32
  %bf0 = llvm.mlir.constant(240 : i32) : i32
  %bf4 = llvm.mlir.constant(244 : i32) : i32
  llvm.br ^loop(%zero : IN)
^loop(%i: IN):
  %more = llvm.icmp "ult" %i, %n : IN
  llvm.cond_br %more, ^lead, ^exit(%i : IN)
^lead:
  %p0 = llvm.getelementptr %src[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %r0 = llvm.load %p0 : !llvm.ptr -> i8
  %b0 = llvm.zext %r0 : i8 to i32
  %ascii = llvm.icmp "ult" %b0, %b80 : i32
  %in = llvm.add %i, %one : IN
  llvm.cond_br %ascii, ^loop(%in : IN), ^multi
^multi:
  %low = llvm.icmp "ult" %b0, %bc2 : i32
  %high = llvm.icmp "ugt" %b0, %bf4 : i32
  %never = llvm.or %low, %high : i1
  %ge3 = llvm.icmp "uge" %b0, %be0 : i32
  %ge4 = llvm.icmp "uge" %b0, %bf0 : i32
  %w23 = llvm.select %ge3, %three, %two : i1, IN
  %width = llvm.select %ge4, %four, %w23 : i1, IN
  %rest = llvm.sub %n, %i : IN
  %short = llvm.icmp "ult" %rest, %width : IN
  %stop = llvm.or %never, %short : i1
  llvm.cond_br %stop, ^exit(%i : IN), ^second
^second:
  %ise0 = llvm.icmp "eq" %b0, %be0 : i32
  %ised = llvm.icmp "eq" %b0, %bed : i32
  %isf0 = llvm.icmp "eq" %b0, %bf0 : i32
  %isf4 = llvm.icmp "eq" %b0, %bf4 : i32
  %lo1 = llvm.select %ise0, %ba0, %b80 : i1, i32
  %lo = llvm.select %isf0, %b90, %lo1 : i1, i32
  %hi1 = llvm.select %ised, %b9f, %bbf : i1, i32
  %hi = llvm.select %isf4, %b8f, %hi1 : i1, i32
  %p1 = llvm.getelementptr %src[%in] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %r1 = llvm.load %p1 : !llvm.ptr -> i8
  %b1 = llvm.zext %r1 : i8 to i32
  %ok1 = llvm.icmp "uge" %b1, %lo : i32
  %ok2 = llvm.icmp "ule" %b1, %hi : i32
  %ok = llvm.and %ok1, %ok2 : i1
  llvm.cond_br %ok, ^tail(%two : IN), ^exit(%i : IN)
^tail(%k: IN):
  %left = llvm.icmp "ult" %k, %width : IN
  llvm.cond_br %left, ^trail, ^next
^trail:
  %at = llvm.add %i, %k : IN
  %pk = llvm.getelementptr %src[%at] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %rk = llvm.load %pk : !llvm.ptr -> i8
  %bk = llvm.zext %rk : i8 to i32
  %t1 = llvm.icmp "uge" %bk, %b80 : i32
  %t2 = llvm.icmp "ule" %bk, %bbf : i32
  %t = llvm.and %t1, %t2 : i1
  %kn = llvm.add %k, %one : IN
  llvm.cond_br %t, ^tail(%kn : IN), ^exit(%i : IN)
^next:
  %ni = llvm.add %i, %width : IN
  llvm.br ^loop(%ni : IN)
^exit(%valid: IN):
  llvm.return %valid : IN
}
llvm.func private @__sec_string_from_utf8_try(%s: !llvm.ptr, %parts: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN, i8)> {
  %sp = llvm.getelementptr %parts[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %np = llvm.getelementptr %parts[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, IN)>
  %src = llvm.load %sp : !llvm.ptr -> !llvm.ptr
  %n = llvm.load %np : !llvm.ptr -> IN
  %valid = llvm.call @__sec_utf8_valid_prefix(%src, %n) : (!llvm.ptr, IN) -> IN
  %whole = llvm.icmp "eq" %valid, %n : IN
  llvm.cond_br %whole, ^copy, ^malformed
^copy:
  %r = llvm.call @__sec_string_concat_try(%s, %parts, %count) : (!llvm.ptr, !llvm.ptr, IN) -> !llvm.struct<(ptr, IN, i8)>
  llvm.return %r : !llvm.struct<(ptr, IN, i8)>
^malformed:
  %status = llvm.mlir.constant(3 : i8) : i8
  %f = llvm.mlir.zero : !llvm.struct<(ptr, IN, i8)>
  %f1 = llvm.insertvalue %valid, %f[1] : !llvm.struct<(ptr, IN, i8)>
  %f2 = llvm.insertvalue %status, %f1[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %f2 : !llvm.struct<(ptr, IN, i8)>
}
llvm.func private @__sec_string_concat_mixed_try(%s: !llvm.ptr, %parts: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN, i8)> {
  %zero = llvm.mlir.constant(0 : IN) : IN
  %one = llvm.mlir.constant(1 : IN) : IN
  %ok = llvm.mlir.constant(0 : i8) : i8
  %invalid = llvm.mlir.constant(1 : i8) : i8
  %oom = llvm.mlir.constant(2 : i8) : i8
  %nullp = llvm.mlir.zero : !llvm.ptr
  llvm.br ^sum(%zero, %zero : IN, IN)
^sum(%i: IN, %total: IN):
  %more = llvm.icmp "ult" %i, %count : IN
  llvm.cond_br %more, ^add, ^sized
^add:
  %lp = llvm.getelementptr %parts[%i, 1] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %units = llvm.load %lp : !llvm.ptr -> IN
  %mkp = llvm.getelementptr %parts[%i, 2] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %mk = llvm.load %mkp : !llvm.ptr -> i8
  %mtext = llvm.icmp "eq" %mk, %ok : i8
  llvm.cond_br %mtext, ^measured(%units : IN), ^measure
^measure:
  %mdp = llvm.getelementptr %parts[%i, 0] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %md = llvm.load %mdp : !llvm.ptr -> !llvm.ptr
  %mwide = llvm.icmp "eq" %mk, %oom : i8
  %encoded = llvm.call @__sec_scalars_length(%md, %units, %mwide) : (!llvm.ptr, IN, i1) -> IN
  llvm.br ^measured(%encoded : IN)
^measured(%len: IN):
  %grown = llvm.add %total, %len : IN
  %over = llvm.icmp "ult" %grown, %total : IN
  %ni = llvm.add %i, %one : IN
  llvm.cond_br %over, ^fail(%invalid : i8), ^sum(%ni, %grown : IN, IN)
^sized:
  %empty = llvm.icmp "eq" %total, %zero : IN
  llvm.cond_br %empty, ^done(%nullp, %zero : !llvm.ptr, IN), ^measured_total
^measured_total:
  %tones = llvm.sub %zero, %one : IN
  %tlargest = llvm.lshr %tones, %one : IN
  %toverhead = llvm.mlir.constant(17 : IN) : IN
  %tmost = llvm.sub %tlargest, %toverhead : IN
  %ttoolong = llvm.icmp "ugt" %total, %tmost : IN
  llvm.cond_br %ttoolong, ^fail(%invalid : i8), ^allocate
^allocate:
  %data = llvm.call @__sec_arena_alloc(%s, %total, %one) : (!llvm.ptr, IN, IN) -> !llvm.ptr
  %failed = llvm.icmp "eq" %data, %nullp : !llvm.ptr
  llvm.cond_br %failed, ^fail(%oom : i8), ^copy(%zero, %zero : IN, IN)
^copy(%j: IN, %at: IN):
  %left = llvm.icmp "ult" %j, %count : IN
  llvm.cond_br %left, ^piece, ^done(%data, %total : !llvm.ptr, IN)
^piece:
  %sp = llvm.getelementptr %parts[%j, 0] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %np = llvm.getelementptr %parts[%j, 1] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %src = llvm.load %sp : !llvm.ptr -> !llvm.ptr
  %n = llvm.load %np : !llvm.ptr -> IN
  %dst = llvm.getelementptr %data[%at] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %kp = llvm.getelementptr %parts[%j, 2] : (!llvm.ptr, IN) -> !llvm.ptr, !llvm.struct<(ptr, IN, i8)>
  %k = llvm.load %kp : !llvm.ptr -> i8
  %text = llvm.icmp "eq" %k, %ok : i8
  llvm.cond_br %text, ^bytes, ^encode
^bytes:
  "llvm.intr.memcpy"(%dst, %src, %n) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  llvm.br ^written(%n : IN)
^encode:
  %wide = llvm.icmp "eq" %k, %oom : i8
  %put = llvm.call @__sec_encode_scalars(%dst, %src, %n, %wide) : (!llvm.ptr, !llvm.ptr, IN, i1) -> IN
  llvm.br ^written(%put : IN)
^written(%size: IN):
  %nat = llvm.add %at, %size : IN
  %nj = llvm.add %j, %one : IN
  llvm.br ^copy(%nj, %nat : IN, IN)
^done(%p: !llvm.ptr, %bytes: IN):
  %u = llvm.mlir.undef : !llvm.struct<(ptr, IN, i8)>
  %d0 = llvm.insertvalue %p, %u[0] : !llvm.struct<(ptr, IN, i8)>
  %d1 = llvm.insertvalue %bytes, %d0[1] : !llvm.struct<(ptr, IN, i8)>
  %d2 = llvm.insertvalue %ok, %d1[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %d2 : !llvm.struct<(ptr, IN, i8)>
^fail(%status: i8):
  %f = llvm.mlir.zero : !llvm.struct<(ptr, IN, i8)>
  %f2 = llvm.insertvalue %status, %f[2] : !llvm.struct<(ptr, IN, i8)>
  llvm.return %f2 : !llvm.struct<(ptr, IN, i8)>
}
llvm.func private @__sec_string_concat_mixed(%s: !llvm.ptr, %parts: !llvm.ptr, %count: IN) -> !llvm.struct<(ptr, IN)> {
  %r = llvm.call @__sec_string_concat_mixed_try(%s, %parts, %count) : (!llvm.ptr, !llvm.ptr, IN) -> !llvm.struct<(ptr, IN, i8)>
  %status = llvm.extractvalue %r[2] : !llvm.struct<(ptr, IN, i8)>
  %zero = llvm.mlir.constant(0 : i8) : i8
  %good = llvm.icmp "eq" %status, %zero : i8
  llvm.cond_br %good, ^ok, ^trap
^ok:
  %p = llvm.extractvalue %r[0] : !llvm.struct<(ptr, IN, i8)>
  %n = llvm.extractvalue %r[1] : !llvm.struct<(ptr, IN, i8)>
  %u = llvm.mlir.undef : !llvm.struct<(ptr, IN)>
  %d0 = llvm.insertvalue %p, %u[0] : !llvm.struct<(ptr, IN)>
  %d1 = llvm.insertvalue %n, %d0[1] : !llvm.struct<(ptr, IN)>
  llvm.return %d1 : !llvm.struct<(ptr, IN)>
^trap:
  "llvm.intr.trap"() : () -> ()
  llvm.unreachable
}
llvm.func private @__sec_scalars_length(%src: !llvm.ptr, %n: IN, %wide: i1) -> IN {
  %one = llvm.mlir.constant(1 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  %c80 = llvm.mlir.constant(128 : i32) : i32
  %c800 = llvm.mlir.constant(2048 : i32) : i32
  %c10000 = llvm.mlir.constant(65536 : i32) : i32
  llvm.br ^loop(%none, %none : IN, IN)
^loop(%i: IN, %total: IN):
  %done = llvm.icmp "uge" %i, %n : IN
  llvm.cond_br %done, ^exit, ^step
^step:
  llvm.cond_br %wide, ^rune, ^char
^rune:
  %rp = llvm.getelementptr %src[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i32
  %r = llvm.load %rp : !llvm.ptr -> i32
  llvm.br ^size(%r : i32)
^char:
  %cp = llvm.getelementptr %src[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %c = llvm.load %cp : !llvm.ptr -> i8
  %cw = llvm.zext %c : i8 to i32
  llvm.br ^size(%cw : i32)
^size(%scalar: i32):
  %a2 = llvm.icmp "uge" %scalar, %c80 : i32
  %a3 = llvm.icmp "uge" %scalar, %c800 : i32
  %a4 = llvm.icmp "uge" %scalar, %c10000 : i32
  %z2 = llvm.zext %a2 : i1 to IN
  %z3 = llvm.zext %a3 : i1 to IN
  %z4 = llvm.zext %a4 : i1 to IN
  %t1 = llvm.add %total, %one : IN
  %t2 = llvm.add %t1, %z2 : IN
  %t3 = llvm.add %t2, %z3 : IN
  %t4 = llvm.add %t3, %z4 : IN
  %i1 = llvm.add %i, %one : IN
  llvm.br ^loop(%i1, %t4 : IN, IN)
^exit:
  llvm.return %total : IN
}
llvm.func private @__sec_utf8_encode(%buf: !llvm.ptr, %r: i32) -> IN {
  %c80 = llvm.mlir.constant(128 : i32) : i32
  %c800 = llvm.mlir.constant(2048 : i32) : i32
  %c10000 = llvm.mlir.constant(65536 : i32) : i32
  %low6 = llvm.mlir.constant(63 : i32) : i32
  %cont = llvm.mlir.constant(128 : i32) : i32
  %six = llvm.mlir.constant(6 : i32) : i32
  %twelve = llvm.mlir.constant(12 : i32) : i32
  %eighteen = llvm.mlir.constant(18 : i32) : i32
  %one = llvm.mlir.constant(1 : IN) : IN
  %two = llvm.mlir.constant(2 : IN) : IN
  %three = llvm.mlir.constant(3 : IN) : IN
  %four = llvm.mlir.constant(4 : IN) : IN
  %p1 = llvm.getelementptr %buf[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %p2 = llvm.getelementptr %buf[2] : (!llvm.ptr) -> !llvm.ptr, i8
  %p3 = llvm.getelementptr %buf[3] : (!llvm.ptr) -> !llvm.ptr, i8
  %t1 = llvm.and %r, %low6 : i32
  %o1 = llvm.or %t1, %cont : i32
  %b_last = llvm.trunc %o1 : i32 to i8
  %s6 = llvm.lshr %r, %six : i32
  %t2 = llvm.and %s6, %low6 : i32
  %o2 = llvm.or %t2, %cont : i32
  %b_mid = llvm.trunc %o2 : i32 to i8
  %s12 = llvm.lshr %r, %twelve : i32
  %t3 = llvm.and %s12, %low6 : i32
  %o3 = llvm.or %t3, %cont : i32
  %b_hi = llvm.trunc %o3 : i32 to i8
  %is1 = llvm.icmp "ult" %r, %c80 : i32
  llvm.cond_br %is1, ^one, ^not1
^one:
  %b = llvm.trunc %r : i32 to i8
  llvm.store %b, %buf : i8, !llvm.ptr
  llvm.return %one : IN
^not1:
  %is2 = llvm.icmp "ult" %r, %c800 : i32
  llvm.cond_br %is2, ^two, ^not2
^two:
  %lead2m = llvm.mlir.constant(192 : i32) : i32
  %l2 = llvm.or %s6, %lead2m : i32
  %l2b = llvm.trunc %l2 : i32 to i8
  llvm.store %l2b, %buf : i8, !llvm.ptr
  llvm.store %b_last, %p1 : i8, !llvm.ptr
  llvm.return %two : IN
^not2:
  %is3 = llvm.icmp "ult" %r, %c10000 : i32
  llvm.cond_br %is3, ^three, ^four
^three:
  %lead3m = llvm.mlir.constant(224 : i32) : i32
  %l3 = llvm.or %s12, %lead3m : i32
  %l3b = llvm.trunc %l3 : i32 to i8
  llvm.store %l3b, %buf : i8, !llvm.ptr
  llvm.store %b_mid, %p1 : i8, !llvm.ptr
  llvm.store %b_last, %p2 : i8, !llvm.ptr
  llvm.return %three : IN
^four:
  %lead4m = llvm.mlir.constant(240 : i32) : i32
  %s18 = llvm.lshr %r, %eighteen : i32
  %l4 = llvm.or %s18, %lead4m : i32
  %l4b = llvm.trunc %l4 : i32 to i8
  llvm.store %l4b, %buf : i8, !llvm.ptr
  llvm.store %b_hi, %p1 : i8, !llvm.ptr
  llvm.store %b_mid, %p2 : i8, !llvm.ptr
  llvm.store %b_last, %p3 : i8, !llvm.ptr
  llvm.return %four : IN
}
llvm.func private @__sec_format_u64(%buf: !llvm.ptr, %v: i64, %neg: i1) -> IN {
  %zero = llvm.mlir.constant(0 : i64) : i64
  %ten = llvm.mlir.constant(10 : i64) : i64
  %digit0 = llvm.mlir.constant(48 : i64) : i64
  %minus = llvm.mlir.constant(45 : i8) : i8
  %one = llvm.mlir.constant(1 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  %lead = llvm.select %neg, %one, %none : i1, IN
  llvm.cond_br %neg, ^sign, ^count(%v, %lead : i64, IN)
^sign:
  llvm.store %minus, %buf : i8, !llvm.ptr
  llvm.br ^count(%v, %lead : i64, IN)
^count(%q: i64, %n: IN):
  %n1 = llvm.add %n, %one : IN
  %q1 = llvm.udiv %q, %ten : i64
  %more = llvm.icmp "ne" %q1, %zero : i64
  llvm.cond_br %more, ^count(%q1, %n1 : i64, IN), ^write(%v, %n1 : i64, IN)
^write(%w: i64, %at: IN):
  %pos = llvm.sub %at, %one : IN
  %d = llvm.urem %w, %ten : i64
  %ch = llvm.add %d, %digit0 : i64
  %b = llvm.trunc %ch : i64 to i8
  %p = llvm.getelementptr %buf[%pos] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %b, %p : i8, !llvm.ptr
  %w1 = llvm.udiv %w, %ten : i64
  %again = llvm.icmp "ne" %w1, %zero : i64
  llvm.cond_br %again, ^write(%w1, %pos : i64, IN), ^done
^done:
  llvm.return %n1 : IN
}
llvm.func private @__sec_format_i64(%buf: !llvm.ptr, %v: i64) -> IN {
  %zero = llvm.mlir.constant(0 : i64) : i64
  %neg = llvm.icmp "slt" %v, %zero : i64
  %flipped = llvm.sub %zero, %v : i64
  %magnitude = llvm.select %neg, %flipped, %v : i1, i64
  %n = llvm.call @__sec_format_u64(%buf, %magnitude, %neg) : (!llvm.ptr, i64, i1) -> IN
  llvm.return %n : IN
}
llvm.func private @__sec_format_bool(%buf: !llvm.ptr, %v: i1) -> IN {
  %t = llvm.mlir.constant(116 : i8) : i8
  %r = llvm.mlir.constant(114 : i8) : i8
  %u = llvm.mlir.constant(117 : i8) : i8
  %e = llvm.mlir.constant(101 : i8) : i8
  %f = llvm.mlir.constant(102 : i8) : i8
  %a = llvm.mlir.constant(97 : i8) : i8
  %l = llvm.mlir.constant(108 : i8) : i8
  %s = llvm.mlir.constant(115 : i8) : i8
  %four = llvm.mlir.constant(4 : IN) : IN
  %five = llvm.mlir.constant(5 : IN) : IN
  %p1 = llvm.getelementptr %buf[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %p2 = llvm.getelementptr %buf[2] : (!llvm.ptr) -> !llvm.ptr, i8
  %p3 = llvm.getelementptr %buf[3] : (!llvm.ptr) -> !llvm.ptr, i8
  %p4 = llvm.getelementptr %buf[4] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.cond_br %v, ^yes, ^no
^yes:
  llvm.store %t, %buf : i8, !llvm.ptr
  llvm.store %r, %p1 : i8, !llvm.ptr
  llvm.store %u, %p2 : i8, !llvm.ptr
  llvm.store %e, %p3 : i8, !llvm.ptr
  llvm.return %four : IN
^no:
  llvm.store %f, %buf : i8, !llvm.ptr
  llvm.store %a, %p1 : i8, !llvm.ptr
  llvm.store %l, %p2 : i8, !llvm.ptr
  llvm.store %s, %p3 : i8, !llvm.ptr
  llvm.store %e, %p4 : i8, !llvm.ptr
  llvm.return %five : IN
}
llvm.func private @__sec_encode_scalars(%out: !llvm.ptr, %src: !llvm.ptr, %n: IN, %wide: i1) -> IN {
  %one = llvm.mlir.constant(1 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  llvm.br ^loop(%none, %none : IN, IN)
^loop(%i: IN, %pos: IN):
  %done = llvm.icmp "uge" %i, %n : IN
  llvm.cond_br %done, ^exit, ^step
^step:
  llvm.cond_br %wide, ^rune, ^char
^rune:
  %rp = llvm.getelementptr %src[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i32
  %r = llvm.load %rp : !llvm.ptr -> i32
  llvm.br ^encode(%r : i32)
^char:
  %cp = llvm.getelementptr %src[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %c = llvm.load %cp : !llvm.ptr -> i8
  %cw = llvm.zext %c : i8 to i32
  llvm.br ^encode(%cw : i32)
^encode(%scalar: i32):
  %dst = llvm.getelementptr %out[%pos] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %k = llvm.call @__sec_utf8_encode(%dst, %scalar) : (!llvm.ptr, i32) -> IN
  %pos1 = llvm.add %pos, %k : IN
  %i1 = llvm.add %i, %one : IN
  llvm.br ^loop(%i1, %pos1 : IN, IN)
^exit:
  llvm.return %pos : IN
}
llvm.func private @__sec_len_to_i64(%v: IN) -> i64 {
@@len_to_i64@@
}
llvm.func private @__sec_len_from_i64(%v: i64) -> IN {
@@len_from_i64@@
}
llvm.func private @__sec_len_from_i32(%v: i32) -> IN {
@@len_from_i32@@
}
llvm.func @snprintf(!llvm.ptr, IN, !llvm.ptr, ...) -> i32
llvm.func @strtod(!llvm.ptr, !llvm.ptr) -> f64
llvm.func @strtof(!llvm.ptr, !llvm.ptr) -> f32
llvm.func private @__sec_put3(%p: !llvm.ptr, %a: i8, %b: i8, %c: i8) {
  %p1 = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %p2 = llvm.getelementptr %p[2] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %a, %p : i8, !llvm.ptr
  llvm.store %b, %p1 : i8, !llvm.ptr
  llvm.store %c, %p2 : i8, !llvm.ptr
  llvm.return
}
llvm.func private @__sec_format_float(%buf: !llvm.ptr, %x: f64, %single: i1) -> IN {
  %one = llvm.mlir.constant(1 : IN) : IN
  %two = llvm.mlir.constant(2 : IN) : IN
  %three = llvm.mlir.constant(3 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  %zero64 = llvm.mlir.constant(0 : i64) : i64
  %fzero = llvm.mlir.constant(0.0 : f64) : f64
  %finf = llvm.mlir.constant(0x7FF0000000000000 : f64) : f64
  %cminus = llvm.mlir.constant(45 : i8) : i8
  %cdot = llvm.mlir.constant(46 : i8) : i8
  %c0 = llvm.mlir.constant(48 : i8) : i8
  %cplus = llvm.mlir.constant(43 : i8) : i8
  %cE = llvm.mlir.constant(69 : i8) : i8
  %cN = llvm.mlir.constant(78 : i8) : i8
  %ca = llvm.mlir.constant(97 : i8) : i8
  %isnan = llvm.fcmp "uno" %x, %x : f64
  llvm.cond_br %isnan, ^nan, ^number
^nan:
  llvm.call @__sec_put3(%buf, %cN, %ca, %cN) : (!llvm.ptr, i8, i8, i8) -> ()
  llvm.return %three : IN
^number:
  %bits = llvm.bitcast %x : f64 to i64
  %neg = llvm.icmp "slt" %bits, %zero64 : i64
  %a = llvm.intr.fabs(%x) : (f64) -> f64
  %lead = llvm.select %neg, %one, %none : i1, IN
  llvm.cond_br %neg, ^minus, ^body
^minus:
  llvm.store %cminus, %buf : i8, !llvm.ptr
  llvm.br ^body
^body:
  %out = llvm.getelementptr %buf[%lead] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %isinf = llvm.fcmp "oeq" %a, %finf : f64
  llvm.cond_br %isinf, ^infinite, ^finite
^infinite:
  %ci = llvm.mlir.constant(73 : i8) : i8
  %cn = llvm.mlir.constant(110 : i8) : i8
  %cf = llvm.mlir.constant(102 : i8) : i8
  %cty = llvm.mlir.constant(116 : i8) : i8
  %cy = llvm.mlir.constant(121 : i8) : i8
  %ci2 = llvm.mlir.constant(105 : i8) : i8
  %o3 = llvm.getelementptr %out[3] : (!llvm.ptr) -> !llvm.ptr, i8
  %o6 = llvm.getelementptr %out[6] : (!llvm.ptr) -> !llvm.ptr, i8
  %o7 = llvm.getelementptr %out[7] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.call @__sec_put3(%out, %ci, %cn, %cf) : (!llvm.ptr, i8, i8, i8) -> ()
  llvm.call @__sec_put3(%o3, %ci2, %cn, %ci2) : (!llvm.ptr, i8, i8, i8) -> ()
  llvm.store %cty, %o6 : i8, !llvm.ptr
  llvm.store %cy, %o7 : i8, !llvm.ptr
  %eight = llvm.mlir.constant(8 : IN) : IN
  %infn = llvm.add %lead, %eight : IN
  llvm.return %infn : IN
^finite:
  %iszero = llvm.fcmp "oeq" %a, %fzero : f64
  llvm.cond_br %iszero, ^zero, ^digits
^zero:
  llvm.call @__sec_put3(%out, %c0, %cdot, %c0) : (!llvm.ptr, i8, i8, i8) -> ()
  %zn = llvm.add %lead, %three : IN
  llvm.return %zn : IN
^digits:
  %i1c = llvm.mlir.constant(1 : i32) : i32
  %tmp = llvm.alloca %i1c x !llvm.array<40 x i8> : (i32) -> !llvm.ptr
  %dig = llvm.alloca %i1c x !llvm.array<24 x i8> : (i32) -> !llvm.ptr
  %fmt = llvm.alloca %i1c x !llvm.array<8 x i8> : (i32) -> !llvm.ptr
  %cpct = llvm.mlir.constant(37 : i8) : i8
  %cstar = llvm.mlir.constant(42 : i8) : i8
  %ce = llvm.mlir.constant(101 : i8) : i8
  %cnul = llvm.mlir.constant(0 : i8) : i8
  %f3 = llvm.getelementptr %fmt[3] : (!llvm.ptr) -> !llvm.ptr, i8
  %f4 = llvm.getelementptr %fmt[4] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.call @__sec_put3(%fmt, %cpct, %cdot, %cstar) : (!llvm.ptr, i8, i8, i8) -> ()
  llvm.store %ce, %f3 : i8, !llvm.ptr
  llvm.store %cnul, %f4 : i8, !llvm.ptr
  %size = llvm.mlir.constant(40 : IN) : IN
  %null = llvm.mlir.zero : !llvm.ptr
  %p0 = llvm.mlir.constant(0 : i32) : i32
  %pmax = llvm.mlir.constant(16 : i32) : i32
  llvm.br ^attempt(%p0 : i32)
^attempt(%p: i32):
  %w = llvm.call @snprintf(%tmp, %size, %fmt, %p, %a) vararg(!llvm.func<i32 (ptr, IN, ptr, ...)>) : (!llvm.ptr, IN, !llvm.ptr, i32, f64) -> i32
  %back64 = llvm.call @strtod(%tmp, %null) : (!llvm.ptr, !llvm.ptr) -> f64
  %back32 = llvm.call @strtof(%tmp, %null) : (!llvm.ptr, !llvm.ptr) -> f32
  %wide32 = llvm.fpext %back32 : f32 to f64
  %back = llvm.select %single, %wide32, %back64 : i1, f64
  %same = llvm.fcmp "oeq" %back, %a : f64
  %last = llvm.icmp "sge" %p, %pmax : i32
  %stop = llvm.or %same, %last : i1
  %pnext = llvm.add %p, %i1c : i32
  llvm.cond_br %stop, ^scan(%none, %none : IN, IN), ^attempt(%pnext : i32)
^scan(%i: IN, %n: IN):
  %at = llvm.getelementptr %tmp[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %ch = llvm.load %at : !llvm.ptr -> i8
  %inext = llvm.add %i, %one : IN
  %isexp = llvm.icmp "eq" %ch, %ce : i8
  llvm.cond_br %isexp, ^exponent, ^scandigit
^scandigit:
  %off = llvm.sub %ch, %c0 : i8
  %ten8 = llvm.mlir.constant(10 : i8) : i8
  %isdigit = llvm.icmp "ult" %off, %ten8 : i8
  llvm.cond_br %isdigit, ^keep, ^scan(%inext, %n : IN, IN)
^keep:
  %slot = llvm.getelementptr %dig[%n] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %ch, %slot : i8, !llvm.ptr
  %nnext = llvm.add %n, %one : IN
  llvm.br ^scan(%inext, %nnext : IN, IN)
^exponent:
  %signat = llvm.getelementptr %tmp[%inext] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %signch = llvm.load %signat : !llvm.ptr -> i8
  %eneg = llvm.icmp "eq" %signch, %cminus : i8
  %efirst = llvm.add %inext, %one : IN
  llvm.br ^edigit(%efirst, %p0 : IN, i32)
^edigit(%k: IN, %e: i32):
  %kat = llvm.getelementptr %tmp[%k] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %kch = llvm.load %kat : !llvm.ptr -> i8
  %kch32 = llvm.zext %kch : i8 to i32
  %c48 = llvm.mlir.constant(48 : i32) : i32
  %ten32 = llvm.mlir.constant(10 : i32) : i32
  %kd = llvm.sub %kch32, %c48 : i32
  %kis = llvm.icmp "ult" %kd, %ten32 : i32
  %knext = llvm.add %k, %one : IN
  %e10 = llvm.mul %e, %ten32 : i32
  %eacc = llvm.add %e10, %kd : i32
  llvm.cond_br %kis, ^edigit(%knext, %eacc : IN, i32), ^strip(%n : IN)
^strip(%m: IN):
  %mlast = llvm.sub %m, %one : IN
  %lastat = llvm.getelementptr %dig[%mlast] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %lastch = llvm.load %lastat : !llvm.ptr -> i8
  %iszerod = llvm.icmp "eq" %lastch, %c0 : i8
  %many = llvm.icmp "ugt" %m, %one : IN
  %drop = llvm.and %iszerod, %many : i1
  llvm.cond_br %drop, ^strip(%mlast : IN), ^layout
^layout:
  %eflip = llvm.sub %p0, %e : i32
  %E = llvm.select %eneg, %eflip, %e : i1, i32
  %lowlim = llvm.mlir.constant(-7 : i32) : i32
  %highlim = llvm.mlir.constant(21 : i32) : i32
  %small = llvm.icmp "sle" %E, %lowlim : i32
  %large = llvm.icmp "sge" %E, %highlim : i32
  %sci = llvm.or %small, %large : i1
  llvm.cond_br %sci, ^scientific, ^plain
^scientific:
  %d0 = llvm.load %dig : !llvm.ptr -> i8
  llvm.store %d0, %out : i8, !llvm.ptr
  %hasrest = llvm.icmp "ugt" %m, %one : IN
  llvm.cond_br %hasrest, ^rest, ^mark(%one : IN)
^rest:
  %o1 = llvm.getelementptr %out[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %o2 = llvm.getelementptr %out[2] : (!llvm.ptr) -> !llvm.ptr, i8
  %d1 = llvm.getelementptr %dig[1] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %cdot, %o1 : i8, !llvm.ptr
  "llvm.intr.memcpy"(%o2, %d1, %mlast) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %restn = llvm.add %m, %one : IN
  llvm.br ^mark(%restn : IN)
^mark(%pos: IN):
  %markat = llvm.getelementptr %out[%pos] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %below = llvm.icmp "slt" %E, %p0 : i32
  %signc = llvm.select %below, %cminus, %cplus : i1, i8
  %markat1 = llvm.getelementptr %markat[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %markat2 = llvm.getelementptr %markat[2] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %cE, %markat : i8, !llvm.ptr
  llvm.store %signc, %markat1 : i8, !llvm.ptr
  %Eflip = llvm.sub %p0, %E : i32
  %Emag = llvm.select %below, %Eflip, %E : i1, i32
  %Emag64 = llvm.zext %Emag : i32 to i64
  %false = llvm.mlir.constant(false) : i1
  %elen = llvm.call @__sec_format_u64(%markat2, %Emag64, %false) : (!llvm.ptr, i64, i1) -> IN
  %sn1 = llvm.add %lead, %pos : IN
  %sn2 = llvm.add %sn1, %two : IN
  %sn = llvm.add %sn2, %elen : IN
  llvm.return %sn : IN
^plain:
  %Enonneg = llvm.icmp "sge" %E, %p0 : i32
  llvm.cond_br %Enonneg, ^whole, ^fraction
^whole:
  %E1 = llvm.add %E, %i1c : i32
  %intlen = llvm.call @__sec_len_from_i32(%E1) : (i32) -> IN
  %covers = llvm.icmp "ule" %m, %intlen : IN
  llvm.cond_br %covers, ^padded, ^split
^padded:
  "llvm.intr.memcpy"(%out, %dig, %m) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %padat = llvm.getelementptr %out[%m] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %padn = llvm.sub %intlen, %m : IN
  "llvm.intr.memset"(%padat, %c0, %padn) <{isVolatile = false}> : (!llvm.ptr, i8, IN) -> ()
  %tailat = llvm.getelementptr %out[%intlen] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %tailat1 = llvm.getelementptr %tailat[1] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %cdot, %tailat : i8, !llvm.ptr
  llvm.store %c0, %tailat1 : i8, !llvm.ptr
  %pn1 = llvm.add %lead, %intlen : IN
  %pn = llvm.add %pn1, %two : IN
  llvm.return %pn : IN
^split:
  "llvm.intr.memcpy"(%out, %dig, %intlen) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %dotat = llvm.getelementptr %out[%intlen] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %cdot, %dotat : i8, !llvm.ptr
  %fracat = llvm.getelementptr %dotat[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %fracsrc = llvm.getelementptr %dig[%intlen] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %fracn = llvm.sub %m, %intlen : IN
  "llvm.intr.memcpy"(%fracat, %fracsrc, %fracn) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %sp1 = llvm.add %lead, %m : IN
  %sp = llvm.add %sp1, %one : IN
  llvm.return %sp : IN
^fraction:
  %zeros32 = llvm.sub %lowlim, %E : i32
  %minus1 = llvm.mlir.constant(-1 : i32) : i32
  %zc32 = llvm.sub %minus1, %E : i32
  %zc = llvm.call @__sec_len_from_i32(%zc32) : (i32) -> IN
  %fo1 = llvm.getelementptr %out[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %fo2 = llvm.getelementptr %out[2] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %c0, %out : i8, !llvm.ptr
  llvm.store %cdot, %fo1 : i8, !llvm.ptr
  "llvm.intr.memset"(%fo2, %c0, %zc) <{isVolatile = false}> : (!llvm.ptr, i8, IN) -> ()
  %digat = llvm.getelementptr %fo2[%zc] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  "llvm.intr.memcpy"(%digat, %dig, %m) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %fn1 = llvm.add %lead, %two : IN
  %fn2 = llvm.add %fn1, %zc : IN
  %fn = llvm.add %fn2, %m : IN
  llvm.return %fn : IN
}
llvm.func private @__sec_digits_u128(%buf: !llvm.ptr, %v: i128) -> IN {
  %i1c = llvm.mlir.constant(1 : i32) : i32
  %tmp = llvm.alloca %i1c x !llvm.array<48 x i8> : (i32) -> !llvm.ptr
  %one = llvm.mlir.constant(1 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  %zero128 = llvm.mlir.constant(0 : i128) : i128
  %s32 = llvm.mlir.constant(32 : i128) : i128
  %s64 = llvm.mlir.constant(64 : i128) : i128
  %s96 = llvm.mlir.constant(96 : i128) : i128
  %sh32 = llvm.mlir.constant(32 : i64) : i64
  %mask = llvm.mlir.constant(4294967295 : i64) : i64
  %ten = llvm.mlir.constant(10 : i64) : i64
  %digit0 = llvm.mlir.constant(48 : i64) : i64
  llvm.br ^loop(%v, %none : i128, IN)
^loop(%x: i128, %n: IN):
  %x3w = llvm.lshr %x, %s96 : i128
  %x3 = llvm.trunc %x3w : i128 to i64
  %x2w = llvm.lshr %x, %s64 : i128
  %x2t = llvm.trunc %x2w : i128 to i64
  %x2 = llvm.and %x2t, %mask : i64
  %x1w = llvm.lshr %x, %s32 : i128
  %x1t = llvm.trunc %x1w : i128 to i64
  %x1 = llvm.and %x1t, %mask : i64
  %x0t = llvm.trunc %x : i128 to i64
  %x0 = llvm.and %x0t, %mask : i64
  %q3 = llvm.udiv %x3, %ten : i64
  %r3 = llvm.urem %x3, %ten : i64
  %r3s = llvm.shl %r3, %sh32 : i64
  %c2 = llvm.or %r3s, %x2 : i64
  %q2 = llvm.udiv %c2, %ten : i64
  %r2 = llvm.urem %c2, %ten : i64
  %r2s = llvm.shl %r2, %sh32 : i64
  %c1 = llvm.or %r2s, %x1 : i64
  %q1 = llvm.udiv %c1, %ten : i64
  %r1 = llvm.urem %c1, %ten : i64
  %r1s = llvm.shl %r1, %sh32 : i64
  %c0 = llvm.or %r1s, %x0 : i64
  %q0 = llvm.udiv %c0, %ten : i64
  %r0 = llvm.urem %c0, %ten : i64
  %w3 = llvm.zext %q3 : i64 to i128
  %w2 = llvm.zext %q2 : i64 to i128
  %w1 = llvm.zext %q1 : i64 to i128
  %w0 = llvm.zext %q0 : i64 to i128
  %p3 = llvm.shl %w3, %s96 : i128
  %p2 = llvm.shl %w2, %s64 : i128
  %p1 = llvm.shl %w1, %s32 : i128
  %o32 = llvm.or %p3, %p2 : i128
  %o21 = llvm.or %o32, %p1 : i128
  %q = llvm.or %o21, %w0 : i128
  %ch64 = llvm.add %r0, %digit0 : i64
  %ch = llvm.trunc %ch64 : i64 to i8
  %at = llvm.getelementptr %tmp[%n] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %ch, %at : i8, !llvm.ptr
  %n1 = llvm.add %n, %one : IN
  %more = llvm.icmp "ne" %q, %zero128 : i128
  llvm.cond_br %more, ^loop(%q, %n1 : i128, IN), ^reverse(%none : IN)
^reverse(%i: IN):
  %done = llvm.icmp "uge" %i, %n1 : IN
  llvm.cond_br %done, ^exit, ^copy
^copy:
  %last = llvm.sub %n1, %one : IN
  %from = llvm.sub %last, %i : IN
  %src = llvm.getelementptr %tmp[%from] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %b = llvm.load %src : !llvm.ptr -> i8
  %dst = llvm.getelementptr %buf[%i] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %b, %dst : i8, !llvm.ptr
  %inext = llvm.add %i, %one : IN
  llvm.br ^reverse(%inext : IN)
^exit:
  llvm.return %n1 : IN
}
llvm.func private @__sec_format_decimal(%buf: !llvm.ptr, %c: i128, %scale: i32) -> IN {
  %one = llvm.mlir.constant(1 : IN) : IN
  %two = llvm.mlir.constant(2 : IN) : IN
  %none = llvm.mlir.constant(0 : IN) : IN
  %zero64 = llvm.mlir.constant(0 : i64) : i64
  %one64 = llvm.mlir.constant(1 : i64) : i64
  %cminus = llvm.mlir.constant(45 : i8) : i8
  %cplus = llvm.mlir.constant(43 : i8) : i8
  %cdot = llvm.mlir.constant(46 : i8) : i8
  %c0 = llvm.mlir.constant(48 : i8) : i8
  %cE = llvm.mlir.constant(69 : i8) : i8
  %false = llvm.mlir.constant(false) : i1
  %i1c = llvm.mlir.constant(1 : i32) : i32
  %dig = llvm.alloca %i1c x !llvm.array<48 x i8> : (i32) -> !llvm.ptr
  %zero128 = llvm.mlir.constant(0 : i128) : i128
  %neg = llvm.icmp "slt" %c, %zero128 : i128
  %flipped = llvm.sub %zero128, %c : i128
  %mag = llvm.select %neg, %flipped, %c : i1, i128
  %n = llvm.call @__sec_digits_u128(%dig, %mag) : (!llvm.ptr, i128) -> IN
  %lead = llvm.select %neg, %one, %none : i1, IN
  llvm.cond_br %neg, ^minus, ^body
^minus:
  llvm.store %cminus, %buf : i8, !llvm.ptr
  llvm.br ^body
^body:
  %out = llvm.getelementptr %buf[%lead] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %n64 = llvm.call @__sec_len_to_i64(%n) : (IN) -> i64
  %s64 = llvm.sext %scale : i32 to i64
  %nm1 = llvm.sub %n64, %one64 : i64
  %adj = llvm.sub %nm1, %s64 : i64
  %limit = llvm.mlir.constant(-6 : i64) : i64
  %scalepos = llvm.icmp "sge" %s64, %zero64 : i64
  %adjok = llvm.icmp "sge" %adj, %limit : i64
  %isplain = llvm.and %scalepos, %adjok : i1
  llvm.cond_br %isplain, ^plain, ^scientific
^plain:
  %noscale = llvm.icmp "eq" %s64, %zero64 : i64
  llvm.cond_br %noscale, ^whole, ^fraction
^whole:
  "llvm.intr.memcpy"(%out, %dig, %n) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %wn = llvm.add %lead, %n : IN
  llvm.return %wn : IN
^fraction:
  %bigger = llvm.icmp "sgt" %n64, %s64 : i64
  llvm.cond_br %bigger, ^split, ^small
^split:
  %ip64 = llvm.sub %n64, %s64 : i64
  %ip = llvm.call @__sec_len_from_i64(%ip64) : (i64) -> IN
  "llvm.intr.memcpy"(%out, %dig, %ip) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %dotat = llvm.getelementptr %out[%ip] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  llvm.store %cdot, %dotat : i8, !llvm.ptr
  %fracat = llvm.getelementptr %dotat[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %fracsrc = llvm.getelementptr %dig[%ip] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %fracn = llvm.sub %n, %ip : IN
  "llvm.intr.memcpy"(%fracat, %fracsrc, %fracn) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %sp1 = llvm.add %lead, %n : IN
  %sp = llvm.add %sp1, %one : IN
  llvm.return %sp : IN
^small:
  %z64 = llvm.sub %s64, %n64 : i64
  %z = llvm.call @__sec_len_from_i64(%z64) : (i64) -> IN
  %o1 = llvm.getelementptr %out[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %o2 = llvm.getelementptr %out[2] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %c0, %out : i8, !llvm.ptr
  llvm.store %cdot, %o1 : i8, !llvm.ptr
  "llvm.intr.memset"(%o2, %c0, %z) <{isVolatile = false}> : (!llvm.ptr, i8, IN) -> ()
  %digat = llvm.getelementptr %o2[%z] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  "llvm.intr.memcpy"(%digat, %dig, %n) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %smn1 = llvm.add %lead, %two : IN
  %smn2 = llvm.add %smn1, %z : IN
  %smn = llvm.add %smn2, %n : IN
  llvm.return %smn : IN
^scientific:
  %d0 = llvm.load %dig : !llvm.ptr -> i8
  llvm.store %d0, %out : i8, !llvm.ptr
  %hasrest = llvm.icmp "ugt" %n, %one : IN
  llvm.cond_br %hasrest, ^rest, ^mark(%one : IN)
^rest:
  %r1 = llvm.getelementptr %out[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %r2 = llvm.getelementptr %out[2] : (!llvm.ptr) -> !llvm.ptr, i8
  %d1 = llvm.getelementptr %dig[1] : (!llvm.ptr) -> !llvm.ptr, i8
  llvm.store %cdot, %r1 : i8, !llvm.ptr
  %restlen = llvm.sub %n, %one : IN
  "llvm.intr.memcpy"(%r2, %d1, %restlen) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, IN) -> ()
  %restn = llvm.add %n, %one : IN
  llvm.br ^mark(%restn : IN)
^mark(%pos: IN):
  %markat = llvm.getelementptr %out[%pos] : (!llvm.ptr, IN) -> !llvm.ptr, i8
  %markat1 = llvm.getelementptr %markat[1] : (!llvm.ptr) -> !llvm.ptr, i8
  %markat2 = llvm.getelementptr %markat[2] : (!llvm.ptr) -> !llvm.ptr, i8
  %below = llvm.icmp "slt" %adj, %zero64 : i64
  %signc = llvm.select %below, %cminus, %cplus : i1, i8
  llvm.store %cE, %markat : i8, !llvm.ptr
  llvm.store %signc, %markat1 : i8, !llvm.ptr
  %adjflip = llvm.sub %zero64, %adj : i64
  %adjmag = llvm.select %below, %adjflip, %adj : i1, i64
  %elen = llvm.call @__sec_format_u64(%markat2, %adjmag, %false) : (!llvm.ptr, i64, i1) -> IN
  %sn1 = llvm.add %lead, %pos : IN
  %sn2 = llvm.add %sn1, %two : IN
  %sn = llvm.add %sn2, %elen : IN
  llvm.return %sn : IN
}
})mlir";
    // The length conversions are the identity or a sign/zero extension or
    // truncation depending on the index width (32 or 64 bits).
    bool wide = plan.count.getWidth() == 64;
    auto fill = [&](StringRef marker, StringRef body) {
      size_t at = text.find(marker.str());
      if (at != std::string::npos)
        text.replace(at, marker.size(), body.str());
    };
    fill("@@len_to_i64@@", wide ? "  llvm.return %v : i64" : "  %w = llvm.zext %v : i32 to i64\n  llvm.return %w : i64");
    fill("@@len_from_i64@@", wide ? "  llvm.return %v : i64" : "  %w = llvm.trunc %v : i64 to i32\n  llvm.return %w : i32");
    fill("@@len_from_i32@@", wide ? "  %w = llvm.sext %v : i32 to i64\n  llvm.return %w : i64" : "  llvm.return %v : i32");
    for (size_t at = text.find("IN"); at != std::string::npos; at = text.find("IN", at + count.size()))
      text.replace(at, 2, count);
    OwningOpRef<ModuleOp> parsed = parseSourceString<ModuleOp>(text, ParserConfig(module.getContext()));
    if (!parsed)
      return LLVM::LLVMFuncOp();
    OpBuilder builder(module.getBodyRegion());
    builder.setInsertionPointToEnd(module.getBody());
    for (Operation &op : llvm::make_early_inc_range(parsed->getBody()->getOperations()))
      if (auto symbol = dyn_cast<SymbolOpInterface>(op); symbol && !module.lookupSymbol(symbol.getName()))
        builder.clone(op);
    return module.lookupSymbol<LLVM::LLVMFuncOp>(name);
  }

private:
  ModuleOp module;
  const StringPlan &plan;
};

struct Shared {
  StringPlan plan;
  LiteralTable &literals;
  Helpers &helpers;
  // Whether the program uses the system heap of its plan, settled before the
  // operations that name it are converted.
  bool systemHeap;
};

template <typename Op>
class StringPattern : public OpConversionPattern<Op> {
public:
  StringPattern(const TypeConverter &converter, MLIRContext *context, Shared &shared)
      : OpConversionPattern<Op>(converter, context), shared(shared) {}

protected:
  Shared &shared;
};

class ConstStringLowering : public StringPattern<sec::ConstStringOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ConstStringOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    StringRef bytes = op.getValue();
    Value data;
    if (bytes.empty()) {
      data = rewriter.create<LLVM::ZeroOp>(loc, shared.plan.pointer);
    } else {
      LLVM::GlobalOp global = shared.literals.global(bytes);
      data = rewriter.create<LLVM::AddressOfOp>(loc, global);
    }
    Value value = rewriter.create<LLVM::UndefOp>(loc, shared.plan.descriptor);
    value = rewriter.create<LLVM::InsertValueOp>(loc, value, data, ArrayRef<int64_t>{0});
    value = rewriter.create<LLVM::InsertValueOp>(
        loc, value, constantCount(rewriter, loc, shared.plan.count, bytes.size()), ArrayRef<int64_t>{1});
    rewriter.replaceOp(op, value);
    return success();
  }
};

class ByteLenLowering : public StringPattern<sec::StringByteLenOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringByteLenOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{1});
    rewriter.replaceOp(op, bridge(rewriter, loc, bytes, op.getLength().getType()));
    return success();
  }
};

// The subrange is {data + start, end - start} over the source's backing; core
// proved the range, so an empty result never reads its address.
class SubrangeLowering : public StringPattern<sec::StringSubrangeUncheckedOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringSubrangeUncheckedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value start = bridge(rewriter, loc, adaptor.getStart(), shared.plan.count);
    Value end = bridge(rewriter, loc, adaptor.getEnd(), shared.plan.count);
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{0});
    data = rewriter.create<LLVM::GEPOp>(loc, data.getType(), rewriter.getI8Type(), data, ValueRange{start});
    Value bytes = rewriter.create<LLVM::SubOp>(loc, end, start);
    Value value = rewriter.create<LLVM::UndefOp>(loc, shared.plan.descriptor);
    value = rewriter.create<LLVM::InsertValueOp>(loc, value, data, ArrayRef<int64_t>{0});
    rewriter.replaceOpWithNewOp<LLVM::InsertValueOp>(op, value, bytes, ArrayRef<int64_t>{1});
    return success();
  }
};

// string.Ptr is the descriptor's data field; the address of an empty string
// is the null pointer that is never read (layout.md § 20(6)).
class DataPtrLowering : public StringPattern<sec::StringDataPtrOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringDataPtrOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<LLVM::ExtractValueOp>(op, adaptor.getSource(), ArrayRef<int64_t>{0});
    return success();
  }
};

// uint(ptr) is ptrtoint at the index width, which is the target-sized uint
// and the pointer width of every admitted plan (raw_pointers.md § 9(2), (4)).
class RawPtrToUIntLowering : public StringPattern<sec::RawPtrToUIntOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrToUIntOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value address = rewriter.create<LLVM::PtrToIntOp>(loc, shared.plan.count, adaptor.getPointer());
    rewriter.replaceOp(op, bridge(rewriter, loc, address, op.getAddress().getType()));
    return success();
  }
};

// Raw-pointer equality is pointer icmp (raw_pointers.md § 16).
class RawPtrCmpLowering : public StringPattern<sec::RawPtrCmpOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrCmpOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto predicate = op.getPredicate() == "eq" ? LLVM::ICmpPredicate::eq : LLVM::ICmpPredicate::ne;
    rewriter.replaceOpWithNewOp<LLVM::ICmpOp>(op, predicate, adaptor.getLhs(), adaptor.getRhs());
    return success();
  }
};

// The signless machine type of a scalar raw-pointer pointee: target-sized
// int/uint at the index width, float as f64, a raw pointer as ptr.
Type rawPointee(Type pointee, const StringPlan &plan, Operation *op) {
  MLIRContext *context = pointee.getContext();
  while (auto named = dyn_cast<sec::NamedType>(pointee))
    pointee = named.getBase();
  // char and rune are their unsigned code units; a string is its
  // descriptor; a decimal its {coefficient, scale} carrier (layout.md § 19).
  if (isa<sec::CharType>(pointee))
    return IntegerType::get(context, 8);
  if (isa<sec::RuneType>(pointee))
    return IntegerType::get(context, 32);
  if (isa<sec::StringType>(pointee))
    return plan.descriptor;
  if (isa<sec::ArenaType>(pointee))
    return arenaValue(plan);
  if (isa<sec::DecimalType, sec::Decimal128Type>(pointee))
    return LLVM::LLVMStructType::getLiteral(
        context, {IntegerType::get(context, isa<sec::DecimalType>(pointee) ? 64 : 128), IntegerType::get(context, 32)});
  // An integer enum moves as its carrier (layout.md § 14(6)).
  if (auto enumType = dyn_cast<sec::EnumType>(pointee))
    return rawPointee(enumType.getUnderlying(), plan, op);
  // A struct, fixed array, Result or union moves as its placed physical value.
  if (isa<sec::StructType, sec::ArrayType, sec::ResultType, sec::UnionType>(pointee)) {
    Type physical = sec::rawPointeePhysicalType(op->getParentOfType<ModuleOp>(), pointee);
    if (!physical)
      op->emitError() << "[unsupported-lowering] raw pointee " << pointee
                      << " has no represented layout on this track";
    return physical;
  }
  if (isa<sec::IntType, sec::UIntType>(pointee))
    return plan.count;
  if (isa<sec::FloatType>(pointee))
    return Float64Type::get(context);
  if (isa<sec::RawPtrType>(pointee))
    return plan.pointer;
  // bool occupies one byte in memory (layout.md); i1 is only its value.
  if (auto integer = dyn_cast<IntegerType>(pointee))
    return IntegerType::get(context, integer.getWidth() == 1 ? 8 : integer.getWidth());
  return pointee;
}

bool isBoolPointee(Type pointee) {
  while (auto named = dyn_cast<sec::NamedType>(pointee))
    pointee = named.getBase();
  auto integer = dyn_cast<IntegerType>(pointee);
  return integer && integer.getWidth() == 1;
}

// A signed/unsigned builtin integer crosses as the signless integer of its
// width; bridges fold with the finalize pass's own.
Value signlessValue(OpBuilder &builder, Location loc, Value value) {
  if (auto integer = dyn_cast<IntegerType>(value.getType()); integer && !integer.isSignless())
    return bridge(builder, loc, value, builder.getIntegerType(integer.getWidth()));
  return value;
}

Type pointeeOf(Value pointer) {
  return cast<sec::RawPtrType>(pointer.getType()).getElementType();
}

// The alignment sec-lower-references proved for a packed or explicitly placed
// field; zero is the pointee's ABI alignment (layout.md § 47.5).
unsigned accessAlignment(Operation *op) {
  auto align = op->getAttrOfType<IntegerAttr>("sec.access_alignment");
  return align ? static_cast<unsigned>(align.getInt()) : 0;
}

// A volatile access is one LLVM volatile load or store of exactly the planned
// width; another machine type would split or widen it (volatile.md §§ 14-15).
template <typename Op>
bool isVolatileAccess(Op op, Type machine, const StringPlan &plan, bool &valid) {
  valid = true;
  if constexpr (std::is_same_v<Op, sec::VolatileReadOp> || std::is_same_v<Op, sec::VolatileWriteOp>) {
    unsigned bits = isa<LLVM::LLVMPointerType>(machine) ? cast<IntegerType>(plan.count).getWidth()
                    : machine.isIntOrFloat()            ? machine.getIntOrFloatBitWidth()
                                                        : 0;
    if (bits != op.getAccessBytes() * 8) {
      op.emitError() << "[unsupported-lowering] volatile access of " << op.getAccessBytes()
                     << " bytes does not match its machine type " << machine;
      valid = false;
    }
    return true;
  }
  return false;
}

// Read/Write load and store the pointee at its ABI alignment with no
// non-null, dereferenceable or alias facts (raw_pointers.md §§ 11-12, 33).
template <typename Op>
class RawPtrReadLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getPointer()), this->shared.plan, op);
    if (!machine)
      return failure();
    bool valid;
    bool isVolatile = isVolatileAccess(op, machine, this->shared.plan, valid);
    if (!valid)
      return failure();
    Value value = rewriter.create<LLVM::LoadOp>(loc, machine, adaptor.getPointer(), accessAlignment(op), isVolatile);
    if (isBoolPointee(pointeeOf(op.getPointer())))
      value = rewriter.create<LLVM::TruncOp>(loc, rewriter.getI1Type(), value);
    Type semantic = this->getTypeConverter()->convertType(op.getValue().getType());
    rewriter.replaceOp(op, bridge(rewriter, loc, value, semantic));
    return success();
  }
};

template <typename Op>
class RawPtrWriteLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getPointer()), this->shared.plan, op);
    if (!machine)
      return failure();
    bool valid;
    bool isVolatile = isVolatileAccess(op, machine, this->shared.plan, valid);
    if (!valid)
      return failure();
    Value value;
    if (isBoolPointee(pointeeOf(op.getPointer())))
      value = rewriter.create<LLVM::ZExtOp>(loc, machine, bridge(rewriter, loc, adaptor.getValue(), rewriter.getI1Type()));
    else
      value = bridge(rewriter, loc, adaptor.getValue(), machine);
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, value, adaptor.getPointer(), accessAlignment(op), isVolatile);
    return success();
  }
};

// Keep the canonical source order exactly. LLVM's default (empty) syncscope
// below is system scope, so SeqCst accesses to different objects and fences
// participate in one global order, not an object- or thread-local order.
// Unknown internal orders are rejected, never silently mapped to SeqCst.
// Rules: rules/concurrency/atomics.md §§24,47(2)-(3);
// rules/concurrency/concurrency_memory_model.md §§22,33,47(4).
LLVM::AtomicOrdering atomicOrder(StringRef order) {
  return llvm::StringSwitch<LLVM::AtomicOrdering>(order)
      .Case("Relaxed", LLVM::AtomicOrdering::monotonic)
      .Case("Acquire", LLVM::AtomicOrdering::acquire)
      .Case("Release", LLVM::AtomicOrdering::release)
      .Case("AcqRel", LLVM::AtomicOrdering::acq_rel)
      .Case("SeqCst", LLVM::AtomicOrdering::seq_cst)
      .Default(LLVM::AtomicOrdering::not_atomic);
}

// One LLVM atomic operation at the natural alignment of its width, which is
// the least alignment layout.md § 47.6 gives atomic storage. bool is one byte.
class LoweredAtomicLowering : public StringPattern<sec::LoweredAtomicOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::LoweredAtomicOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type element = op.getValues().empty() ? op.getResult(0).getType() : op.getValues().front().getType();
    Type machine = rawPointee(element, shared.plan, op);
    bool isBool = isBoolPointee(element), pointer = isa_and_nonnull<LLVM::LLVMPointerType>(machine);
    if (!pointer && !isa_and_nonnull<IntegerType>(machine))
      return op.emitError() << "[unsupported-lowering] atomic access of " << element;
    unsigned align = (pointer ? shared.plan.count.getWidth() : machine.getIntOrFloatBitWidth()) / 8;
    SmallVector<Value> values;
    for (Value value : adaptor.getValues())
      values.push_back(isBool ? rewriter.create<LLVM::ZExtOp>(loc, machine, bridge(rewriter, loc, value, rewriter.getI1Type())).getResult()
                              : bridge(rewriter, loc, value, machine));
    Value address = adaptor.getAddress();
    LLVM::AtomicOrdering order = atomicOrder(op.getOrder());
    if (order == LLVM::AtomicOrdering::not_atomic)
      return op.emitOpError("invalid canonical atomic memory order");
    StringRef name = op.getAccess();
    if (name == "Store") {
      rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, values[0], address, align, /*isVolatile=*/false, /*isNonTemporal=*/false,
                                                 /*isInvariantGroup=*/false, order);
      return success();
    }
    Value value, exchanged;
    if (name == "Load") {
      value = rewriter.create<LLVM::LoadOp>(loc, machine, address, align, /*isVolatile=*/false, /*isNonTemporal=*/false,
                                            /*isInvariant=*/false, /*isInvariantGroup=*/false, order);
    } else if (name == "CompareExchange") {
      if (!op.getFailureOrder() || atomicOrder(*op.getFailureOrder()) == LLVM::AtomicOrdering::not_atomic)
        return op.emitOpError("invalid canonical compare-exchange failure order");
      Value pair = rewriter.create<LLVM::AtomicCmpXchgOp>(loc, address, values[0], values[1], order, atomicOrder(*op.getFailureOrder()),
                                                          StringRef(), align);
      value = rewriter.create<LLVM::ExtractValueOp>(loc, pair, ArrayRef<int64_t>{0});
      exchanged = rewriter.create<LLVM::ExtractValueOp>(loc, pair, ArrayRef<int64_t>{1});
    } else {
      auto kind = llvm::StringSwitch<LLVM::AtomicBinOp>(name)
                      .Case("FetchAdd", LLVM::AtomicBinOp::add)
                      .Case("FetchSub", LLVM::AtomicBinOp::sub)
                      .Case("FetchAnd", LLVM::AtomicBinOp::_and)
                      .Case("FetchOr", LLVM::AtomicBinOp::_or)
                      .Case("FetchXor", LLVM::AtomicBinOp::_xor)
                      .Default(LLVM::AtomicBinOp::xchg);
      value = rewriter.create<LLVM::AtomicRMWOp>(loc, kind, address, values[0], order, StringRef(), align);
    }
    if (isBool)
      value = rewriter.create<LLVM::TruncOp>(loc, rewriter.getI1Type(), value);
    SmallVector<Value> results{bridge(rewriter, loc, value, getTypeConverter()->convertType(op.getResult(0).getType()))};
    if (exchanged)
      results.push_back(exchanged);
    rewriter.replaceOp(op, results);
    return success();
  }
};

class AtomicFenceLowering : public StringPattern<sec::AtomicFenceOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::AtomicFenceOp op, OpAdaptor, ConversionPatternRewriter &rewriter) const override {
    LLVM::AtomicOrdering order = atomicOrder(op.getOrder());
    if (order == LLVM::AtomicOrdering::not_atomic)
      return op.emitOpError("invalid canonical atomic fence order");
    rewriter.replaceOpWithNewOp<LLVM::FenceOp>(op, order, StringRef());
    return success();
  }
};

// Offset scales by the pointee's target size through a GEP over it; the GEP
// is not inbounds, so no in-allocation fact is assumed (§§ 14-15, 33(5)).
class RawPtrOffsetLowering : public StringPattern<sec::RawPtrOffsetOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrOffsetOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getPointer()), shared.plan, op);
    if (!machine)
      return failure();
    Value count = bridge(rewriter, loc, adaptor.getCount(), shared.plan.count);
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, shared.plan.pointer, machine, adaptor.getPointer(), ValueRange{count});
    return success();
  }
};

class RawPtrAddBytesLowering : public StringPattern<sec::RawPtrAddBytesOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrAddBytesOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value count = bridge(rewriter, loc, adaptor.getCount(), shared.plan.count);
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, shared.plan.pointer, rewriter.getI8Type(), adaptor.getPointer(), ValueRange{count});
    return success();
  }
};

// Difference is the address distance divided by the pointee's target size.
class RawPtrDifferenceLowering : public StringPattern<sec::RawPtrDifferenceOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrDifferenceOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getLhs()), shared.plan, op);
    if (!machine)
      return failure();
    Value lhs = rewriter.create<LLVM::PtrToIntOp>(loc, shared.plan.count, adaptor.getLhs());
    Value rhs = rewriter.create<LLVM::PtrToIntOp>(loc, shared.plan.count, adaptor.getRhs());
    Value distance = rewriter.create<LLVM::SubOp>(loc, lhs, rhs);
    if (isa<LLVM::LLVMStructType, LLVM::LLVMArrayType>(machine)) {
      // The aggregate's stride is exactly Offset's GEP stride: the address of
      // element 1 from null, folded by LLVM under the target data layout.
      Value null = rewriter.create<LLVM::ZeroOp>(loc, shared.plan.pointer);
      Value one = constantCount(rewriter, loc, shared.plan.count, 1);
      Value next = rewriter.create<LLVM::GEPOp>(loc, shared.plan.pointer, machine, null, ValueRange{one});
      Value stride = rewriter.create<LLVM::PtrToIntOp>(loc, shared.plan.count, next);
      distance = rewriter.create<LLVM::SDivOp>(loc, distance, stride);
    } else {
      uint64_t size = DataLayout::closest(op).getTypeSize(machine).getFixedValue();
      if (size != 1)
        distance = rewriter.create<LLVM::SDivOp>(loc, distance, constantCount(rewriter, loc, shared.plan.count, size));
    }
    rewriter.replaceOp(op, bridge(rewriter, loc, distance, getTypeConverter()->convertType(op.getResult().getType())));
    return success();
  }
};

// `.Ptr` of a scalar local is the aligned address of its memref slot. The
// address leaves through ptrtoint/inttoptr, so LLVM treats the slot as
// escaped and keeps every raw write visible to later reads (§§ 17, 33).
class StorageAddressLowering : public StringPattern<sec::StorageAddressOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StorageAddressOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    // Struct and array storage is allocated by sec-lower-tagged-values; its
    // slot pointer replaces this cast there (raw_pointers.md § 17(7)).
    if (auto storage = dyn_cast<sec::StorageType>(adaptor.getStorage().getType());
        storage && !isSlotCarrier(storage.getElementType())) {
      rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), adaptor.getStorage(), shared.plan.pointer));
      return success();
    }
    // A slot this pass allocates (RawPtr, string) is already the address.
    if (isa<LLVM::LLVMPointerType>(adaptor.getStorage().getType())) {
      rewriter.replaceOp(op, adaptor.getStorage());
      return success();
    }
    if (!isa<MemRefType>(adaptor.getStorage().getType()))
      return failure();
    Location loc = op.getLoc();
    Value index = rewriter.create<memref::ExtractAlignedPointerAsIndexOp>(loc, adaptor.getStorage());
    // The count of the plan is as wide as an index. arith.index_cast would
    // go through 64 bits on every target.
    Value address = rewriter.create<UnrealizedConversionCastOp>(loc, shared.plan.count, index).getResult(0);
    rewriter.replaceOpWithNewOp<LLVM::IntToPtrOp>(op, shared.plan.pointer, address);
    return success();
  }
};

// Field and element addresses are GEPs over the pointee's placed physical
// type (not inbounds; § 33(5)), so they agree with tagged-value placement.
class RawPtrFieldLowering : public StringPattern<sec::RawPtrFieldOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrFieldOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type pointee = pointeeOf(op.getPointer());
    Type machine = rawPointee(pointee, shared.plan, op);
    int64_t position = sec::rawPointeeFieldPosition(op->getParentOfType<ModuleOp>(), pointee, op.getField());
    if (!machine || position < 0)
      return op.emitError("[unsupported-lowering] raw field address without a placed struct");
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, shared.plan.pointer, machine, adaptor.getPointer(),
                                             ArrayRef<LLVM::GEPArg>{0, static_cast<int32_t>(position)});
    return success();
  }
};

class RawPtrElementLowering : public StringPattern<sec::RawPtrElementOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrElementOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type machine = rawPointee(pointeeOf(op.getPointer()), shared.plan, op);
    if (!machine)
      return failure();
    Value index = bridge(rewriter, op.getLoc(), adaptor.getIndex(), shared.plan.count);
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, shared.plan.pointer, machine, adaptor.getPointer(),
                                             ArrayRef<LLVM::GEPArg>{0, index});
    return success();
  }
};

class RawPtrNullLowering : public StringPattern<sec::RawPtrNullOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrNullOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<LLVM::ZeroOp>(op, shared.plan.pointer);
    return success();
  }
};

// Every raw pointer is the plan's pointer, whatever its pointee.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 9.
class RawPtrViewLowering : public StringPattern<sec::RawPtrViewOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrViewOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), adaptor.getPointer(), shared.plan.pointer));
    return success();
  }
};

// The address keeps naming its bridge until sec-bind-foreign-symbols, when the
// bridge has its physical signature; only its type is the plan's pointer.
// Rules: rules/platform/abi.md — § 23.
class CallbackAddressLowering : public StringPattern<sec::ABICallbackAddressOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ABICallbackAddressOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<sec::ABICallbackAddressOp>(op, shared.plan.pointer, op.getBridgeAttr());
    return success();
  }
};

// The bridges of sec-lower-dynamic-arrays: a computed address is already the
// pointer, an integer is extended by its signedness or truncated, and growth
// is one call of the module-private helper over the context's Arena.
// Rules: rules/memory/layout.md — § 21(7);
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 63-67, 91.
class TypedAddressLowering : public StringPattern<sec::LoweredTypedAddressOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::LoweredTypedAddressOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Value address = adaptor.getAddress();
    // The address field of a dynamic-epoch reference (layout.md § 22(6)).
    if (isa<LLVM::LLVMStructType>(address.getType()))
      address = rewriter.create<LLVM::ExtractValueOp>(op.getLoc(), address, ArrayRef<int64_t>{0});
    rewriter.replaceOp(op, address);
    return success();
  }
};

// A returned address keeps the domain and epoch of the reference it derives
// from (layout.md § 22(6); reference_model.md § 45(6)).
class RebaseReferenceLowering : public StringPattern<sec::LoweredRebaseReferenceOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::LoweredRebaseReferenceOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isa<LLVM::LLVMStructType>(adaptor.getSource().getType()))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::InsertValueOp>(op, adaptor.getSource(), adaptor.getAddress(), ArrayRef<int64_t>{0});
    return success();
  }
};

class IntCarrierLowering : public StringPattern<sec::LoweredIntCarrierOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::LoweredIntCarrierOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    // rawPointee gives i1 its stored byte; as a carrier it is one bit.
    auto from = dyn_cast<IntegerType>(rawPointee(adaptor.getValue().getType(), shared.plan, op));
    auto to = dyn_cast<IntegerType>(rawPointee(op.getResult().getType(), shared.plan, op));
    if (!from || !to)
      return failure();
    from = op.getValue().getType().isSignlessInteger(1) ? rewriter.getI1Type() : rewriter.getIntegerType(from.getWidth());
    to = op.getResult().getType().isSignlessInteger(1) ? rewriter.getI1Type() : rewriter.getIntegerType(to.getWidth());
    Value value = bridge(rewriter, loc, adaptor.getValue(), from);
    if (from.getWidth() > to.getWidth())
      value = rewriter.create<LLVM::TruncOp>(loc, to, value);
    else if (from.getWidth() < to.getWidth() && op.getIsSigned())
      value = rewriter.create<LLVM::SExtOp>(loc, to, value);
    else if (from.getWidth() < to.getWidth())
      value = rewriter.create<LLVM::ZExtOp>(loc, to, value);
    rewriter.replaceOp(op, bridge(rewriter, loc, value, getTypeConverter()->convertType(op.getResult().getType())));
    return success();
  }
};

class GrowDynamicArrayLowering : public StringPattern<sec::LoweredGrowDynamicArrayOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::LoweredGrowDynamicArrayOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    LLVM::LLVMFuncOp grow = shared.helpers.arena("__sec_dynamic_array_grow");
    if (!grow)
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::CallOp>(op, grow, adaptor.getOperands());
    return success();
  }
};

class RawPtrFromUIntLowering : public StringPattern<sec::RawPtrFromUIntOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrFromUIntOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value address = bridge(rewriter, loc, adaptor.getAddress(), shared.plan.count);
    rewriter.replaceOpWithNewOp<LLVM::IntToPtrOp>(op, shared.plan.pointer, address);
    return success();
  }
};

// What {alias} stands for in the text of LLVM.
struct AsmAlias {
  // The operand, or the digits of an immediate.
  std::string text;
  bool immediate = false;
};

// Whether an immediate needs the target's marker where the source has only
// {alias}: `$` on amd64 and `#` on arm64 and ARM. It does when it is an operand
// by itself. A displacement such as {alias}(%rax), a number in a directive and
// a part of a larger expression are plain numbers, and so is every number on
// RISC-V.
StringRef immediateMarker(StringRef arch, StringRef before, StringRef after) {
  if (arch.starts_with("riscv"))
    return "";
  StringRef statement = before.drop_front(before.find_last_of("\n;") + 1).ltrim();
  auto inName = [](char c) { return llvm::isAlnum(c) || c == '_' || c == '.' || c == '$'; };
  for (StringRef label = statement.take_while(inName); !label.empty() && statement.substr(label.size()).starts_with(":");
       label = statement.take_while(inName))
    statement = statement.drop_front(label.size() + 1).ltrim();
  char previous = statement.rtrim().empty() ? ' ' : statement.rtrim().back();
  if (statement.starts_with(".") || !(llvm::isAlnum(previous) || previous == ',' || previous == '['))
    return "";
  if (arch != "amd64")
    return "#";
  return after.take_until([](char c) { return c == ',' || c == '\n' || c == ';'; }).contains('(') ? "" : "$$";
}

// The text for LLVM. A literal `$` would name an LLVM operand, so it is
// doubled. A .L label gets the unique number of this copy of the asm, so a
// function that is inlined twice does not define the label twice. {alias}
// becomes its operand; other braces belong to the assembler.
// Rules: inline_assembly.md — §§ 66, 82, 115-116, 158.7.
std::string asmText(StringRef source, StringRef arch, const llvm::StringMap<AsmAlias> &aliases) {
  std::string text;
  auto inName = [](char c) { return llvm::isAlnum(c) || c == '_' || c == '.' || c == '$'; };
  for (size_t at = 0; at < source.size();) {
    if (source.substr(at).starts_with(".L") && (at == 0 || !inName(source[at - 1]))) {
      StringRef name = source.substr(at).take_while(inName);
      text += name.str() + "${:uid}";
      at += name.size();
      continue;
    }
    if (size_t end = source[at] == '{' ? source.find('}', at) : StringRef::npos; end != StringRef::npos)
      if (auto alias = aliases.find(source.slice(at + 1, end)); alias != aliases.end()) {
        if (alias->second.immediate)
          text += immediateMarker(arch, source.take_front(at), source.drop_front(end + 1));
        text += alias->second.text;
        at = end + 1;
        continue;
      }
    text.push_back(source[at]);
    if (source[at++] == '$')
      text.push_back('$');
  }
  return text;
}

// The constraint of a register that LLVM chooses. ARM has separate classes for
// the two widths of a float (inline_assembly.md § 158.7).
StringRef asmClassConstraint(StringRef arch, Type type) {
  if (!isa<FloatType>(type))
    return "r";
  if (arch == "amd64")
    return "x";
  return arch == "arm64" || type.isF64() ? "w" : "t";
}

// The name of operand `index` in the text. arm64 and ARM take the width of a
// register from its name, so the type of the value picks it.
std::string asmOperandText(StringRef arch, size_t index, Type type) {
  StringRef width;
  if (arch == "arm64")
    width = type.isF32() ? ":s" : type.isF64() ? ":d" : type.isInteger(32) ? ":w" : ":x";
  else if (type.isF64() && arch != "amd64")
    width = ":P";
  return ("${" + Twine(index) + width + "}").str();
}

// Whether an amd64 template has a call or lcall instruction; syscall is none.
// Rules: inline_assembly.md — §§ 71, 81.
bool asmCalls(StringRef text) {
  for (size_t at = text.find_insensitive("call"); at != StringRef::npos; at = text.find_insensitive("call", at + 1))
    if (at == 0 || !llvm::isAlpha(text[at - 1]) || llvm::toLower(text[at - 1]) == 'l')
      return true;
  return false;
}

// sec.asm becomes one side-effecting llvm.inline_asm in the target's
// canonical dialect (inline_assembly.md § 10; AT&T is also LLVM's name for the
// only dialect of the other targets). Constraints come from the Sec contract:
// "={reg}" per output, "{reg}" per input, "~{x}" per declared clobber and
// nothing else (§ 40). LLVM keeps an input register, so an input that is also
// a clobber (§ 38) becomes an output that nobody reads. A clobber that is an
// output says nothing new (§ 39). A call on amd64 needs an aligned stack and no
// red zone below it (§ 71), and so does a template with its own stack use
// (§ 158.3). LLVM knows no ranges of memory, so a declared one becomes the
// memory clobber: it may only say more than the source does (§ 158.6).
class AsmLowering : public StringPattern<sec::AsmOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::AsmOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    auto arch = op->getParentOfType<ModuleOp>()->getAttrOfType<StringAttr>("sec.target_arch").getValue();
    size_t inputs = op.getInputs().size();
    auto input = [&](size_t index) { return cast<StringAttr>(op.getInputs()[index]).getValue(); };
    auto overlaps = [&](StringRef name, ArrayAttr registers) -> std::optional<size_t> {
      if (sec::isAsmOperandClass(name))
        return std::nullopt;
      for (auto [index, other] : llvm::enumerate(registers.getAsValueRange<StringAttr>()))
        if (!sec::isAsmOperandClass(other) &&
            sec::asmRegistersOverlap(sec::resolveAsmRegister(arch, name), sec::resolveAsmRegister(arch, other)))
          return index;
      return std::nullopt;
    };
    // Signed/unsigned carriers cross as signless integers of the same width;
    // bridges are folded with the finalize pass's own.
    auto signless = [&](Type type) -> Type {
      if (auto integer = dyn_cast<IntegerType>(type); integer && !integer.isSignless())
        return rewriter.getIntegerType(integer.getWidth());
      return type;
    };
    SmallVector<Value> operands;
    for (Value operand : adaptor.getOperands().take_front(inputs))
      operands.push_back(bridge(rewriter, loc, operand, signless(operand.getType())));
    SmallVector<Type> semantic, results;
    if (failed(getTypeConverter()->convertTypes(op.getResultTypes(), semantic)))
      return failure();
    for (Type type : semantic)
      results.push_back(signless(type));

    SmallVector<std::string> registers, clobbers;
    for (StringRef output : op.getOutputs().getAsValueRange<StringAttr>())
      registers.push_back(sec::isAsmOperandClass(output) ? "" : ("{" + output + "}").str());
    llvm::SmallSetVector<size_t, 4> changed;
    for (StringRef clobber : op.getClobbers().getAsValueRange<StringAttr>()) {
      if (overlaps(clobber, op.getOutputs()))
        continue;
      if (auto index = overlaps(clobber, op.getInputs())) {
        changed.insert(*index);
        continue;
      }
      if (clobber == "flags" && arch != "amd64")
        clobber = "cc";
      clobbers.push_back(("~{" + clobber + "}").str());
    }
    if (op.getMemory() && !op.getMemory()->empty() && !llvm::is_contained(clobbers, "~{memory}"))
      clobbers.push_back("~{memory}");
    for (size_t index : changed) {
      registers.push_back("{" + input(index).str() + "}");
      results.push_back(operands[index].getType());
    }
    // A template may write an output before it reads its last input. A register
    // that LLVM chooses for an input must then differ from every output, also
    // from a fixed one that some input shares: those two are tied.
    bool chosen = llvm::any_of(op.getInputs().getAsValueRange<StringAttr>(), sec::isAsmOperandClass);
    SmallVector<std::string> constraints;
    for (auto [index, name] : llvm::enumerate(registers))
      constraints.push_back((chosen || name.empty() ? "=&" : "=") +
                            (name.empty() ? asmClassConstraint(arch, results[index]).str() : name));
    SmallVector<Type> written(results);
    for (size_t index = 0; index < inputs; ++index) {
      std::optional<size_t> shared = chosen ? overlaps(input(index), op.getOutputs()) : std::nullopt;
      if (!shared && chosen && changed.contains(index))
        shared = semantic.size() + std::distance(changed.begin(), llvm::find(changed, index));
      if (shared) {
        // One register has one width: that of the wider value.
        Type wide = bits(operands[index].getType()) > bits(written[*shared]) ? operands[index].getType() : written[*shared];
        if (bits(wide) != bits(written[*shared]))
          constraints[*shared] = "=&{" + input(index).str() + "}";
        written[*shared] = wide;
        operands[index] = resize(rewriter, loc, operands[index], wide);
        constraints.push_back(std::to_string(*shared));
      } else if (sec::isAsmOperandClass(input(index))) {
        constraints.push_back(asmClassConstraint(arch, operands[index].getType()).str());
      } else {
        constraints.push_back(("{" + input(index) + "}").str());
      }
    }

    llvm::StringMap<AsmAlias> aliases;
    if (auto names = op.getOutputAliasesAttr())
      for (auto [index, name] : llvm::enumerate(names.getAsValueRange<StringAttr>()))
        aliases[name] = {asmOperandText(arch, index, results[index])};
    if (auto names = op.getInputAliasesAttr())
      for (auto [index, name] : llvm::enumerate(names.getAsValueRange<StringAttr>())) {
        std::string text = asmOperandText(arch, registers.size() + index, signless(adaptor.getOperands()[index].getType()));
        if (input(index) == "mem")
          text = arch == "amd64" ? "(" + text + ")" : arch.starts_with("riscv") ? "0(" + text + ")" : "[" + text + "]";
        aliases[name] = {text};
      }
    if (auto immediates = op.getImmediatesAttr())
      for (NamedAttribute immediate : immediates)
        aliases[immediate.getName()] = {llvm::toString(cast<IntegerAttr>(immediate.getValue()).getValue(), 10, /*Signed=*/true), true};
    if (auto symbols = op.getSymbolsAttr())
      for (NamedAttribute symbol : symbols) {
        auto name = cast<FlatSymbolRefAttr>(symbol.getValue());
        // `P` leaves out the `$` of amd64, and keeps PC-relative forms.
        aliases[symbol.getName()] = {"${" + std::to_string(constraints.size()) + (arch == "amd64" ? ":P}" : "}")};
        constraints.push_back("s");
        Operation *target = SymbolTable::lookupNearestSymbolFrom(op, name);
        if (!target)
          return op.emitOpError() << "symbol '" << symbol.getName().getValue() << "' names nothing in the module";
        if (isa<FunctionOpInterface>(target))
          operands.push_back(rewriter.create<sec::LoweredCodeAddressOp>(loc, shared.plan.pointer, name));
        else
          operands.push_back(rewriter.create<sec::LoweredStaticAddressOp>(loc, shared.plan.pointer, name));
      }
    llvm::append_range(constraints, clobbers);
    Type result;
    if (written.size() == 1)
      result = written.front();
    else if (written.size() > 1)
      result = LLVM::LLVMStructType::getLiteral(rewriter.getContext(), written);
    auto dialect = LLVM::AsmDialectAttr::get(rewriter.getContext(), LLVM::AsmDialect::AD_ATT);
    bool stack = asmCalls(op.getText()) || (op.getStack() && *op.getStack() > 0);
    auto inline_ = rewriter.create<LLVM::InlineAsmOp>(
        loc, result, operands, asmText(op.getText(), arch, aliases), llvm::join(constraints, ","),
        /*has_side_effects=*/true, /*is_align_stack=*/arch == "amd64" && stack, LLVM::tailcallkind::TailCallKind::None,
        dialect, /*operand_attrs=*/ArrayAttr());
    SmallVector<Value> values;
    if (written.size() == 1 && !semantic.empty())
      values.push_back(inline_.getRes());
    for (int64_t index = 0; written.size() > 1 && index < int64_t(semantic.size()); ++index)
      values.push_back(rewriter.create<LLVM::ExtractValueOp>(loc, inline_.getRes(), ArrayRef<int64_t>{index}));
    for (auto [index, value] : llvm::enumerate(values))
      value = bridge(rewriter, loc, resize(rewriter, loc, value, results[index]), semantic[index]);
    rewriter.replaceOp(op, values);
    return success();
  }

private:
  static unsigned bits(Type type) { return type.isIntOrFloat() ? type.getIntOrFloatBitWidth() : 0; }

  // The value in the low bits of another width of the same register. A pointer
  // is as wide as its register, so it never meets a wider value.
  static Value resize(OpBuilder &builder, Location loc, Value value, Type type) {
    Type from = value.getType();
    if (from == type)
      return value;
    if (isa<LLVM::LLVMPointerType>(from))
      return builder.create<LLVM::PtrToIntOp>(loc, type, value);
    if (isa<LLVM::LLVMPointerType>(type))
      return builder.create<LLVM::IntToPtrOp>(loc, type, value);
    Type narrow = builder.getIntegerType(bits(from)), wide = builder.getIntegerType(bits(type));
    if (isa<FloatType>(from))
      value = builder.create<LLVM::BitcastOp>(loc, narrow, value);
    if (bits(from) < bits(type))
      value = builder.create<LLVM::ZExtOp>(loc, wide, value);
    else if (bits(from) > bits(type))
      value = builder.create<LLVM::TruncOp>(loc, wide, value);
    return isa<FloatType>(type) ? Value(builder.create<LLVM::BitcastOp>(loc, type, value)) : value;
  }
};

class RuneLenLowering : public StringPattern<sec::StringRuneLenOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringRuneLenOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isa<sec::StringType>(op.getSource().getType()))
      return failure();
    Location loc = op.getLoc();
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{0});
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{1});
    auto call = rewriter.create<LLVM::CallOp>(loc, shared.helpers.runeCount(), ValueRange{data, bytes});
    rewriter.replaceOp(op, bridge(rewriter, loc, call.getResult(), op.getLength().getType()));
    return success();
  }
};

class EqualsLowering : public StringPattern<sec::StringEqualsOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringEqualsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    auto field = [&](Value value, int64_t index) -> Value {
      return rewriter.create<LLVM::ExtractValueOp>(loc, value, ArrayRef<int64_t>{index});
    };
    auto call = rewriter.create<LLVM::CallOp>(
        loc, shared.helpers.equals(),
        ValueRange{field(adaptor.getLeft(), 0), field(adaptor.getLeft(), 1),
                   field(adaptor.getRight(), 0), field(adaptor.getRight(), 1)});
    rewriter.replaceOp(op, call.getResult());
    return success();
  }
};

// Two descriptors passed to a search helper as (ptr, count, ptr, count).
SmallVector<Value> descriptorPair(OpBuilder &builder, Location loc, Value left, Value right) {
  auto field = [&](Value value, int64_t index) -> Value {
    return builder.create<LLVM::ExtractValueOp>(loc, value, ArrayRef<int64_t>{index});
  };
  return {field(left, 0), field(left, 1), field(right, 0), field(right, 1)};
}

class CompareLowering : public StringPattern<sec::StringCompareOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringCompareOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto result = dyn_cast<IntegerType>(op.getResult().getType());
    LLVM::LLVMFuncOp helper = shared.helpers.search("__sec_string_compare");
    if (!result || !helper)
      return failure();
    Location loc = op.getLoc();
    auto call = rewriter.create<LLVM::CallOp>(
        loc, helper, descriptorPair(rewriter, loc, adaptor.getLeft(), adaptor.getRight()));
    auto carrier = IntegerType::get(rewriter.getContext(), result.getWidth());
    Value sign = call.getResult();
    if (result.getWidth() > 32)
      sign = rewriter.create<LLVM::SExtOp>(loc, carrier, sign);
    else if (result.getWidth() < 32)
      sign = rewriter.create<LLVM::TruncOp>(loc, carrier, sign);
    rewriter.replaceOp(op, bridge(rewriter, loc, sign, result));
    return success();
  }
};

template <typename Op>
class NeedleLowering : public StringPattern<Op> {
public:
  NeedleLowering(const TypeConverter &converter, MLIRContext *context, Shared &shared, StringRef helper)
      : StringPattern<Op>(converter, context, shared), helper(helper.str()) {}
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    LLVM::LLVMFuncOp function = this->shared.helpers.search(helper);
    if (!function)
      return failure();
    Location loc = op.getLoc();
    auto call = rewriter.create<LLVM::CallOp>(
        loc, function, descriptorPair(rewriter, loc, adaptor.getSource(), adaptor.getNeedle()));
    rewriter.replaceOp(op, call.getResult());
    return success();
  }

private:
  std::string helper;
};

// Rune-position search: the helper's {index, found} pair becomes the op's
// uint index and i1 found results (P23 §§ 13-14).
template <typename Op>
class PositionLowering : public StringPattern<Op> {
public:
  PositionLowering(const TypeConverter &converter, MLIRContext *context, Shared &shared, StringRef helper)
      : StringPattern<Op>(converter, context, shared), helper(helper.str()) {}
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    LLVM::LLVMFuncOp function = this->shared.helpers.search(helper);
    if (!function)
      return failure();
    Location loc = op.getLoc();
    SmallVector<Value> operands = descriptorPair(rewriter, loc, adaptor.getSource(), adaptor.getNeedle());
    if constexpr (std::is_same_v<Op, sec::StringIndexOfOp>)
      operands.push_back(bridge(rewriter, loc, adaptor.getStart(), this->shared.plan.count));
    auto call = rewriter.create<LLVM::CallOp>(loc, function, operands);
    Value index = rewriter.create<LLVM::ExtractValueOp>(loc, call.getResult(), ArrayRef<int64_t>{0});
    Value found = rewriter.create<LLVM::ExtractValueOp>(loc, call.getResult(), ArrayRef<int64_t>{1});
    rewriter.replaceOp(op, ValueRange{bridge(rewriter, loc, index, op.getIndex().getType()), found});
    return success();
  }

private:
  std::string helper;
};

// The payload reads byte_at and decode_next: the helper's {has, value,
// next} triple becomes the op's i1, byte/char or rune, and uint next offset
// (P23 §§ 5, 10-11; core-library.md § 5.3).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
template <typename Op>
class PayloadReadLowering : public StringPattern<Op> {
public:
  PayloadReadLowering(const TypeConverter &converter, MLIRContext *context, Shared &shared, StringRef helper)
      : StringPattern<Op>(converter, context, shared), helper(helper.str()) {}
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    LLVM::LLVMFuncOp function = this->shared.helpers.search(helper);
    if (!function)
      return failure();
    Location loc = op.getLoc();
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{0});
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getSource(), ArrayRef<int64_t>{1});
    Value offset = bridge(rewriter, loc, adaptor.getOffset(), this->shared.plan.count);
    auto call = rewriter.create<LLVM::CallOp>(loc, function, ValueRange{data, bytes, offset});
    Value has = rewriter.create<LLVM::ExtractValueOp>(loc, call.getResult(), ArrayRef<int64_t>{0});
    Value value = rewriter.create<LLVM::ExtractValueOp>(loc, call.getResult(), ArrayRef<int64_t>{1});
    Value next = rewriter.create<LLVM::ExtractValueOp>(loc, call.getResult(), ArrayRef<int64_t>{2});
    rewriter.replaceOp(op, ValueRange{has, bridge(rewriter, loc, value, op.getValue().getType()),
                                      bridge(rewriter, loc, next, op.getNext().getType())});
    return success();
  }

private:
  std::string helper;
};

// Reading or publishing a named string or raw pointer is the identity on the
// descriptor or address.
class StringNamedConvertLowering : public OpConversionPattern<sec::NamedConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::NamedConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringCarrier(op.getValue().getType()) && !isPointerCarrier(op.getValue().getType()))
      return failure();
    rewriter.replaceOp(op, adaptor.getValue());
    return success();
  }
};

// The state {head, cursor, end} of the implicit Arena an entry root's
// target-provided context names (P19 §§ 53, 60; allocation.md § 28A(4)).
LLVM::LLVMStructType arenaState(MLIRContext *context) {
  auto pointer = LLVM::LLVMPointerType::get(context);
  return LLVM::LLVMStructType::getLiteral(context, {pointer, pointer, pointer});
}

// One stack slot at the start of the function's entry block, so a slot of
// an operation inside a loop is allocated once.
Value entrySlot(ConversionPatternRewriter &rewriter, Operation *op, Type element, const StringPlan &plan) {
  auto function = op->getParentOfType<FunctionOpInterface>();
  Block &entry = function->getRegion(0).front();
  OpBuilder::InsertionGuard guard(rewriter);
  rewriter.setInsertionPointToStart(&entry);
  Location loc = op->getLoc();
  Value one = constantCount(rewriter, loc, plan.count, 1);
  return rewriter.create<LLVM::AllocaOp>(loc, plan.pointer, element, one);
}

// Whether a returned value may still point into the entry's implicit Arena.
bool mayCarryAddress(Type type) {
  bool found = false;
  type.walk([&](Type nested) {
    if (isa<sec::StringType, sec::RawPtrType, LLVM::LLVMPointerType>(nested))
      found = true;
  });
  return found;
}

// sec.alloc_context.absent: no target of the call reads the null address.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 7.
class AllocContextAbsentLowering : public StringPattern<sec::AllocContextAbsentOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::AllocContextAbsentOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOpWithNewOp<LLVM::ZeroOp>(op, shared.plan.pointer);
    return success();
  }
};

// sec.alloc_context.target (hosted): an empty implicit Arena in the entry
// root's frame. Every return of the root destroys it, releasing each chunk
// once (target_profiles.md § 41A(6)); a root whose result could still name
// Arena storage keeps it until process exit instead.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 53, 60, 119;
// rules/memory/allocation.md — § 28A(4); rules/platform/target_profiles.md — § 41A.
class AllocContextTargetLowering : public StringPattern<sec::AllocContextTargetOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::AllocContextTargetOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (op.getOriginPlan() != "target-provided:hosted")
      return failure();
    LLVM::LLVMFuncOp destroy = shared.helpers.arena("__sec_arena_destroy");
    if (!destroy)
      return failure();
    Location loc = op.getLoc();
    MLIRContext *context = op->getContext();
    LLVM::LLVMStructType state = arenaState(context);
    Value slot = entrySlot(rewriter, op, state, shared.plan);
    rewriter.create<LLVM::StoreOp>(loc, rewriter.create<LLVM::ZeroOp>(loc, state), slot);
    auto function = op->getParentOfType<func::FuncOp>();
    bool escapes = function && llvm::any_of(function.getResultTypes(), mayCarryAddress);
    if (function && !escapes) {
      SmallVector<func::ReturnOp> returns;
      function.walk([&](func::ReturnOp ret) { returns.push_back(ret); });
      for (func::ReturnOp ret : returns) {
        OpBuilder::InsertionGuard guard(rewriter);
        rewriter.setInsertionPoint(ret);
        rewriter.create<LLVM::CallOp>(ret.getLoc(), destroy, ValueRange{slot});
      }
    }
    rewriter.replaceOp(op, slot);
    return success();
  }
};

// sec.string.materialize: the already evaluated segments, in source order,
// become descriptors in one entry-frame slot (a rune is first encoded as
// UTF-8 into its own 4-byte slot) and one concatenation call allocates once
// in the selected context (P23 §§ 19, 21-22, 27; MD-004; MD-039 §§ 2-4). The
// panic policy traps on failure; the try policy yields Ok(text) or
// Err(StringError.Allocation(InvalidSize | OutOfMemory)) (allocation.md
// § 10(7); target_profiles.md § 41A(7)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22, 27, 34;
// rules/foundations/operators.md — §§ 29.3, 29.6, 29.8.
class StringMaterializeLowering : public StringPattern<sec::StringMaterializeOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::StringMaterializeOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    bool tryPolicy = op.getFailure() == "try";
    if (!tryPolicy && op.getFailure() != "panic")
      return failure();
    if (std::optional<ArrayAttr> formatters = op.getFormatters();
        formatters && cast<StringAttr>((*formatters)[0]).getValue() == "CKM-STRING-CONCAT")
      return joinSequence(op, adaptor, rewriter);
    for (auto [index, kind] : llvm::enumerate(op.getSegmentKinds())) {
      StringRef name = cast<StringAttr>(kind).getValue();
      if (name == "builtin-formatted") {
        if (!formatted(op, index))
          return failure();
        continue;
      }
      if (!llvm::is_contained({StringRef("constant-string"), StringRef("string"), StringRef("fallible-text"),
                               StringRef("materialized-string"), StringRef("char"), StringRef("rune"),
                               StringRef("repeat-count")},
                              name))
        return failure();
    }
    // A char or rune sequence of runtime length is encoded into the one
    // allocation itself; its parts also name their kind.
    bool mixed = llvm::any_of(llvm::seq<size_t>(0, op.getSegments().size()), [&](size_t index) {
      std::optional<Formatted> format = formatted(op, index);
      return format && format->kind == Formatted::Owner;
    });
    // Strict UTF-8 decoding copies one borrowed byte sequence unchanged.
    std::optional<Formatted> first = formatted(op, 0);
    bool decoded = first && first->bytes;
    if (decoded) {
      if (!tryPolicy || op.getSegments().size() != 1)
        return failure();
      mixed = false;
    }
    bool repeated = cast<StringAttr>(op.getSegmentKinds()[op.getSegments().size() - 1]).getValue() == "repeat-count";
    if (repeated) {
      auto counted = dyn_cast<IntegerType>(op.getSegments()[1].getType());
      if (!tryPolicy || !counted || counted.getWidth() > 64)
        return failure();
    }
    LLVM::LLVMFuncOp concat = shared.helpers.arena(
        decoded ? "__sec_string_from_utf8_try" :
        repeated ? "__sec_string_repeat_try" :
        mixed ? (tryPolicy ? "__sec_string_concat_mixed_try" : "__sec_string_concat_mixed")
              : (tryPolicy ? "__sec_string_concat_try" : "__sec_string_concat"));
    LLVM::LLVMFuncOp encode = shared.helpers.arena("__sec_utf8_encode");
    if (!concat || !encode)
      return failure();
    Location loc = op.getLoc();
    MLIRContext *context = op->getContext();
    const StringPlan &plan = shared.plan;
    ValueRange segments = adaptor.getSegments();
    if (repeated)
      segments = segments.drop_back();
    Type kindType = IntegerType::get(context, 8);
    Type part = mixed ? Type(LLVM::LLVMStructType::getLiteral(context, {plan.pointer, plan.count, kindType}))
                      : Type(plan.descriptor);
    auto parts = LLVM::LLVMArrayType::get(part, segments.size());
    Value slot = entrySlot(rewriter, op, parts, plan);
    for (auto [index, segment] : llvm::enumerate(segments)) {
      Value descriptor = segment;
      int64_t partKind = 0;
      StringRef kind = cast<StringAttr>(op.getSegmentKinds()[index]).getValue();
      if (kind == "rune" || kind == "char") {
        // A char is the code point U+0000 + c (owner 2026-12-20), so it
        // widens to the scalar and encodes like a rune (1-2 bytes).
        Type i8 = IntegerType::get(context, 8);
        Type i32 = IntegerType::get(context, 32);
        Value bytes = entrySlot(rewriter, op, LLVM::LLVMArrayType::get(i8, 4), plan);
        Value scalar = kind == "rune"
                           ? bridge(rewriter, loc, segment, i32)
                           : rewriter.create<LLVM::ZExtOp>(loc, i32, bridge(rewriter, loc, segment, i8)).getResult();
        Value length = rewriter.create<LLVM::CallOp>(loc, encode, ValueRange{bytes, scalar}).getResult();
        descriptor = rewriter.create<LLVM::UndefOp>(loc, plan.descriptor);
        descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, bytes, ArrayRef<int64_t>{0});
        descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, length, ArrayRef<int64_t>{1});
      } else if (kind == "builtin-formatted") {
        // The canonical text of the compiler-known ToString is written into
        // an entry slot: bool and decimal integers (§§ 55-56), shortest
        // round-trip float text (§ 56(7)) and decimal R text (core-library.md
        // § 10.7).
        Formatted format = *formatted(op, index);
        Type i8 = IntegerType::get(context, 8);
        Type i64 = IntegerType::get(context, 64);
        Value bytes = format.kind == Formatted::Sequence || format.kind == Formatted::Owner ? Value() : entrySlot(rewriter, op, LLVM::LLVMArrayType::get(i8, 64), plan);
        Value length;
        switch (format.kind) {
        case Formatted::Bool:
          length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_format_bool"),
                                                 ValueRange{bytes, bridge(rewriter, loc, segment, rewriter.getI1Type())}).getResult();
          break;
        case Formatted::Signed:
        case Formatted::Unsigned: {
          Value scalar = bridge(rewriter, loc, segment, IntegerType::get(context, format.width));
          bool isSigned = format.kind == Formatted::Signed;
          if (format.width < 64)
            scalar = isSigned ? rewriter.create<LLVM::SExtOp>(loc, i64, scalar).getResult()
                              : rewriter.create<LLVM::ZExtOp>(loc, i64, scalar).getResult();
          if (isSigned) {
            length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_format_i64"), ValueRange{bytes, scalar}).getResult();
          } else {
            Value positive = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(false));
            length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_format_u64"), ValueRange{bytes, scalar, positive}).getResult();
          }
          break;
        }
        case Formatted::Float: {
          Value value = segment;
          if (format.width == 32)
            value = rewriter.create<LLVM::FPExtOp>(loc, rewriter.getF64Type(), value);
          Value single = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(format.width == 32));
          length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_format_float"), ValueRange{bytes, value, single}).getResult();
          break;
        }
        case Formatted::Sequence: {
          auto elements = LLVM::LLVMArrayType::get(IntegerType::get(context, format.width), format.length);
          Value source = entrySlot(rewriter, op, elements, plan);
          rewriter.create<LLVM::StoreOp>(loc, bridge(rewriter, loc, segment, elements), source);
          if (format.bytes) {
            bytes = source;
            length = constantCount(rewriter, loc, plan.count, format.length);
            break;
          }
          uint64_t room = std::max<uint64_t>(1, format.length * (format.width == 8 ? 2 : 4));
          bytes = entrySlot(rewriter, op, LLVM::LLVMArrayType::get(i8, room), plan);
          Value count = constantCount(rewriter, loc, plan.count, format.length);
          Value wide = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(format.width == 32));
          length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_encode_scalars"), ValueRange{bytes, source, count, wide}).getResult();
          break;
        }
        case Formatted::Owner:
          bytes = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{0});
          length = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{1});
          partKind = format.width == 8 ? 1 : 2;
          break;
        case Formatted::Decimal: {
          Value coefficient = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{0});
          Value scale = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{1});
          if (format.width < 128)
            coefficient = rewriter.create<LLVM::SExtOp>(loc, IntegerType::get(context, 128), coefficient);
          length = rewriter.create<LLVM::CallOp>(loc, shared.helpers.arena("__sec_format_decimal"), ValueRange{bytes, coefficient, scale}).getResult();
          break;
        }
        }
        descriptor = rewriter.create<LLVM::UndefOp>(loc, plan.descriptor);
        descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, bytes, ArrayRef<int64_t>{0});
        descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, length, ArrayRef<int64_t>{1});
      }
      Value at = rewriter.create<LLVM::GEPOp>(loc, plan.pointer, parts, slot,
                                              ArrayRef<LLVM::GEPArg>{0, static_cast<int32_t>(index)});
      if (mixed) {
        Value whole = rewriter.create<LLVM::UndefOp>(loc, part);
        for (int64_t field : {0, 1})
          whole = rewriter.create<LLVM::InsertValueOp>(
              loc, whole, rewriter.create<LLVM::ExtractValueOp>(loc, descriptor, ArrayRef<int64_t>{field}),
              ArrayRef<int64_t>{field});
        Value kindValue = rewriter.create<LLVM::ConstantOp>(loc, kindType, rewriter.getIntegerAttr(kindType, partKind));
        descriptor = rewriter.create<LLVM::InsertValueOp>(loc, whole, kindValue, ArrayRef<int64_t>{2});
      }
      rewriter.create<LLVM::StoreOp>(loc, descriptor, at);
    }
    Value count = repeated ? repeatCount(op, adaptor, rewriter)
                           : constantCount(rewriter, loc, plan.count, segments.size());
    Value called = rewriter.create<LLVM::CallOp>(loc, concat, ValueRange{adaptor.getContext(), slot, count}).getResult();
    if (!tryPolicy) {
      rewriter.replaceOp(op, called);
      return success();
    }
    return replaceWithResult(op, called, rewriter);
  }

private:
  // string.Concat: the borrowed sequence already holds one {data, len}
  // descriptor per string, so it is itself the part list of the one
  // concatenation call. A fixed array is spilled to an entry slot.
  // Rules: rules/library/core-library.md — § 5.2A;
  // rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 21-22, 27.
  LogicalResult joinSequence(sec::StringMaterializeOp op, OpAdaptor adaptor, ConversionPatternRewriter &rewriter) const {
    LLVM::LLVMFuncOp concat = shared.helpers.arena("__sec_string_concat_try");
    if (!concat || op.getFailure() != "try" || op.getSegments().size() != 1)
      return failure();
    Location loc = op.getLoc();
    const StringPlan &plan = shared.plan;
    Value segment = adaptor.getSegments()[0];
    Value parts, count;
    if (auto fixed = dyn_cast<sec::ArrayType>(op.getSegments()[0].getType())) {
      uint64_t length = 0;
      if (fixed.getLength().getValue().getAsInteger(10, length))
        return failure();
      auto elements = LLVM::LLVMArrayType::get(plan.descriptor, length);
      parts = entrySlot(rewriter, op, elements, plan);
      rewriter.create<LLVM::StoreOp>(loc, bridge(rewriter, loc, segment, elements), parts);
      count = constantCount(rewriter, loc, plan.count, length);
    } else if (auto view = dyn_cast<LLVM::LLVMStructType>(segment.getType());
               view && view.getBody().size() >= 2 && isa<LLVM::LLVMPointerType>(view.getBody()[0])) {
      parts = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{0});
      count = rewriter.create<LLVM::ExtractValueOp>(loc, segment, ArrayRef<int64_t>{1});
    } else {
      return failure();
    }
    Value called = rewriter.create<LLVM::CallOp>(loc, concat, ValueRange{adaptor.getContext(), parts, count}).getResult();
    return replaceWithResult(op, called, rewriter);
  }

  // The repeat count at the descriptor count width. A wider value that does
  // not fit saturates: repeating any non-empty text that often is
  // unrepresentable, and the empty text stays empty.
  Value repeatCount(sec::StringMaterializeOp op, OpAdaptor adaptor, ConversionPatternRewriter &rewriter) const {
    Location loc = op.getLoc();
    auto count = cast<IntegerType>(shared.plan.count);
    auto source = cast<IntegerType>(op.getSegments()[1].getType());
    Type carrier = IntegerType::get(op->getContext(), source.getWidth());
    Value value = bridge(rewriter, loc, adaptor.getSegments()[1], carrier);
    if (source.getWidth() < count.getWidth())
      return rewriter.create<LLVM::ZExtOp>(loc, count, value);
    if (source.getWidth() == count.getWidth())
      return value;
    Value largest = rewriter.create<LLVM::ConstantOp>(
        loc, carrier, rewriter.getIntegerAttr(carrier, APInt::getLowBitsSet(source.getWidth(), count.getWidth())));
    Value fits = rewriter.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ule, value, largest);
    return rewriter.create<LLVM::TruncOp>(loc, count, rewriter.create<LLVM::SelectOp>(loc, fits, value, largest));
  }

  // Formatted describes a builtin-formatted segment this pattern writes: a
  // resolved integer carrier of at most 64 bits under the signed or unsigned
  // integer formatter, i1 under the bool formatter, f32/f64 under the float
  // formatter and the {i64|i128, i32} decimal carrier under the decimal
  // formatter, a fixed char or rune array (Sequence) and the descriptor of an
  // owning one (Owner). Every other formatter operand stays unlowered.
  struct Formatted {
    enum Kind { Bool, Signed, Unsigned, Float, Decimal, Sequence, Owner } kind;
    unsigned width;
    uint64_t length = 0;
    // The operand is UTF-8 text to decode, not chars to encode.
    bool bytes = false;
  };
  static std::optional<Formatted> formatted(sec::StringMaterializeOp op, size_t index) {
    std::optional<ArrayAttr> formatters = op.getFormatters();
    if (!formatters || index >= formatters->size())
      return std::nullopt;
    StringRef formatter = cast<StringAttr>((*formatters)[index]).getValue();
    Type type = op.getSegments()[index].getType();
    if (formatter == "CKM-TOSTRING-FLOAT") {
      if (auto real = dyn_cast<mlir::FloatType>(type); real && (real.getWidth() == 32 || real.getWidth() == 64))
        return Formatted{Formatted::Float, real.getWidth()};
      return std::nullopt;
    }
    if (formatter == "CKM-STRING-FROMBYTEARRAY") {
      if (auto view = dyn_cast<LLVM::LLVMStructType>(type);
          view && (view.getBody().size() == 4 || view.getBody().size() == 2) && isa<LLVM::LLVMPointerType>(view.getBody()[0]))
        return Formatted{Formatted::Owner, 8, 0, true};
      auto array = dyn_cast<sec::ArrayType>(type);
      uint64_t length = 0;
      if (!array || array.getLength().getValue().getAsInteger(10, length) || !array.getElementType().isUnsignedInteger(8))
        return std::nullopt;
      return Formatted{Formatted::Sequence, 8, length, true};
    }
    if (formatter == "CKM-TOSTRING-CHAR-SEQUENCE" || formatter == "CKM-TOSTRING-RUNE-SEQUENCE") {
      // A fixed char or rune array, an owning array's {data, len, capacity,
      // allocator} descriptor (sec-lower-dynamic-arrays) or a slice's
      // {data, len} (sec-lower-references); both start with data and len.
      if (auto owner = dyn_cast<LLVM::LLVMStructType>(type);
          owner && (owner.getBody().size() == 4 || owner.getBody().size() == 2) && isa<LLVM::LLVMPointerType>(owner.getBody()[0]))
        return Formatted{Formatted::Owner, formatter == "CKM-TOSTRING-CHAR-SEQUENCE" ? 8u : 32u};
      auto array = dyn_cast<sec::ArrayType>(type);
      uint64_t length = 0;
      if (!array || array.getLength().getValue().getAsInteger(10, length))
        return std::nullopt;
      Type element = array.getElementType();
      bool chars = formatter == "CKM-TOSTRING-CHAR-SEQUENCE";
      if (chars ? !(isa<sec::CharType>(element) || element.isUnsignedInteger(8))
                : !(isa<sec::RuneType>(element) || element.isUnsignedInteger(32)))
        return std::nullopt;
      return Formatted{Formatted::Sequence, chars ? 8u : 32u, length};
    }
    if (formatter == "CKM-TOSTRING-DECIMAL") {
      auto carrier = dyn_cast<LLVM::LLVMStructType>(type);
      if (!carrier || carrier.getBody().size() != 2 || !carrier.getBody()[1].isInteger(32))
        return std::nullopt;
      Type coefficient = carrier.getBody()[0];
      if (coefficient.isInteger(64) || coefficient.isInteger(128))
        return Formatted{Formatted::Decimal, cast<IntegerType>(coefficient).getWidth()};
      return std::nullopt;
    }
    auto integer = dyn_cast<IntegerType>(type);
    if (!integer || integer.getWidth() > 64)
      return std::nullopt;
    bool isBool = integer.getWidth() == 1 && integer.isSignless();
    if (formatter == "CKM-TOSTRING-BOOL" && isBool)
      return Formatted{Formatted::Bool, 1};
    if (formatter == "CKM-TOSTRING-SIGNED-INTEGER" && !isBool)
      return Formatted{Formatted::Signed, integer.getWidth()};
    if (formatter == "CKM-TOSTRING-UNSIGNED-INTEGER" && !isBool)
      return Formatted{Formatted::Unsigned, integer.getWidth()};
    return std::nullopt;
  }

  // Ok(text) when the status is 0, otherwise Err(StringError.Allocation(e))
  // with e the AllocationError carrier: InvalidSize (2) for status 1 and
  // OutOfMemory (0) for status 2 (the builtin AllocationError ordinals).
  LogicalResult replaceWithResult(sec::StringMaterializeOp op, Value called,
                                  ConversionPatternRewriter &rewriter) const {
    Location loc = op.getLoc();
    const StringPlan &plan = shared.plan;
    auto resultType = dyn_cast_or_null<sec::ResultType>(getTypeConverter()->convertType(op.getResult().getType()));
    auto errorType = resultType ? dyn_cast<sec::UnionType>(resultType.getErrorType()) : sec::UnionType();
    if (!errorType)
      return failure();
    int32_t variant = -1;
    int32_t malformed = -1;
    Type payload;
    Type offsetPayload;
    for (auto [index, attribute] : llvm::enumerate(errorType.getVariants())) {
      auto candidate = cast<sec::UnionVariantAttr>(attribute);
      if (candidate.getName() == "InvalidUtf8") {
        malformed = static_cast<int32_t>(index);
        offsetPayload = candidate.getPayload();
      }
      if (candidate.getName() == "Allocation") {
        variant = static_cast<int32_t>(index);
        payload = candidate.getPayload();
      }
    }
    auto payloadInteger = dyn_cast_or_null<IntegerType>(payload);
    if (variant < 0 || !payloadInteger)
      return failure();
    Type i8 = rewriter.getI8Type();
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{0});
    Value bytes = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{1});
    Value status = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{2});
    Value descriptor = rewriter.create<LLVM::UndefOp>(loc, plan.descriptor);
    descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, data, ArrayRef<int64_t>{0});
    descriptor = rewriter.create<LLVM::InsertValueOp>(loc, descriptor, bytes, ArrayRef<int64_t>{1});
    Value ok = rewriter.create<sec::ResultOkOp>(loc, resultType, ValueRange{descriptor});
    Type carrier = IntegerType::get(op->getContext(), payloadInteger.getWidth());
    Value invalid = rewriter.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::eq, status, rewriter.create<LLVM::ConstantOp>(loc, i8, rewriter.getI8IntegerAttr(1)));
    Value code = rewriter.create<LLVM::SelectOp>(
        loc, invalid, rewriter.create<LLVM::ConstantOp>(loc, carrier, rewriter.getIntegerAttr(carrier, 2)),
        rewriter.create<LLVM::ConstantOp>(loc, carrier, rewriter.getIntegerAttr(carrier, 0)));
    Value reason = bridge(rewriter, loc, code, payload);
    Value error = rewriter.create<sec::UnionConstructOp>(
        loc, errorType, rewriter.getI32IntegerAttr(variant), rewriter.getStrArrayAttr({"copy-trivial"}),
        rewriter.getStrArrayAttr({}), ValueRange{reason});
    std::optional<Formatted> decoded = formatted(op, 0);
    Value isMalformed;
    Value position;
    if (decoded && decoded->bytes) {
      // Err(StringError.InvalidUtf8(offset)): status 3 carries the start of
      // the first malformed sequence in the count field.
      auto offsetInteger = dyn_cast_or_null<IntegerType>(offsetPayload);
      auto countInteger = cast<IntegerType>(plan.count);
      if (malformed < 0 || !offsetInteger)
        return failure();
      Type offsetCarrier = IntegerType::get(op->getContext(), offsetInteger.getWidth());
      Value offset = bytes;
      if (offsetInteger.getWidth() > countInteger.getWidth())
        offset = rewriter.create<LLVM::ZExtOp>(loc, offsetCarrier, bytes);
      else if (offsetInteger.getWidth() < countInteger.getWidth())
        offset = rewriter.create<LLVM::TruncOp>(loc, offsetCarrier, bytes);
      position = rewriter.create<sec::UnionConstructOp>(
          loc, errorType, rewriter.getI32IntegerAttr(malformed), rewriter.getStrArrayAttr({"copy-trivial"}),
          rewriter.getStrArrayAttr({}), ValueRange{bridge(rewriter, loc, offset, offsetPayload)});
      isMalformed = rewriter.create<LLVM::ICmpOp>(
          loc, LLVM::ICmpPredicate::eq, status, rewriter.create<LLVM::ConstantOp>(loc, i8, rewriter.getI8IntegerAttr(3)));
      position = rewriter.create<sec::ResultErrOp>(loc, resultType, ValueRange{position});
    }
    Value err = rewriter.create<sec::ResultErrOp>(loc, resultType, ValueRange{error});
    Value good = rewriter.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::eq, status, rewriter.create<LLVM::ConstantOp>(loc, i8, rewriter.getI8IntegerAttr(0)));
    Block *before = op->getBlock();
    Block *rest = rewriter.splitBlock(before, std::next(op->getIterator()));
    Block *join = rewriter.createBlock(rest, TypeRange{resultType}, {loc});
    rewriter.create<cf::BranchOp>(loc, rest);
    rewriter.setInsertionPointToEnd(before);
    if (isMalformed) {
      Block *failed = rewriter.createBlock(join);
      rewriter.create<cf::CondBranchOp>(loc, isMalformed, join, ValueRange{position}, join, ValueRange{err});
      rewriter.setInsertionPointToEnd(before);
      rewriter.create<cf::CondBranchOp>(loc, good, join, ValueRange{ok}, failed, ValueRange{});
    } else {
      rewriter.create<cf::CondBranchOp>(loc, good, join, ValueRange{ok}, join, ValueRange{err});
    }
    rewriter.replaceOp(op, join->getArgument(0));
    return success();
  }
};

// sec.arena.create_owned_fixed / create_growable over the hosted provider:
// the Arena value, the failure flag and the AllocationError carrier,
// InvalidSize (2) for status 1 and OutOfMemory (0) for status 2 (arena.md
// §§ 12, 13, 29; target_profiles.md § 41A(7)).
// Rules: rules/memory/arena.md — §§ 12(1)-(10), 13(1)-(7), 29;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 111-112.
template <typename Op>
class ArenaCreateLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    LLVM::LLVMFuncOp create = this->shared.helpers.arena("__sec_arena_owned_create");
    Type errorType = this->getTypeConverter()->convertType(op->getResult(2).getType());
    auto carrier = dyn_cast_or_null<IntegerType>(errorType);
    if (!create || !carrier)
      return failure();
    Location loc = op.getLoc();
    const StringPlan &plan = this->shared.plan;
    Value capacity = bridge(rewriter, loc, adaptor.getOperands()[0], plan.count);
    // The value's first chunk records its frozen growth policy (§ 14(2)).
    Value growable = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(),
                                                       rewriter.getBoolAttr(isa<sec::ArenaCreateGrowableOp>(op)));
    Value called = rewriter.create<LLVM::CallOp>(loc, create, ValueRange{capacity, growable}).getResult();
    Value base = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{0});
    Value status = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{1});
    // {base, cursor 0, capacity, allocator = the selected context}.
    Value state = rewriter.create<LLVM::UndefOp>(loc, arenaValue(plan));
    state = rewriter.create<LLVM::InsertValueOp>(loc, state, base, ArrayRef<int64_t>{0});
    state = rewriter.create<LLVM::InsertValueOp>(loc, state, constantCount(rewriter, loc, plan.count, 0), ArrayRef<int64_t>{1});
    state = rewriter.create<LLVM::InsertValueOp>(loc, state, capacity, ArrayRef<int64_t>{2});
    state = rewriter.create<LLVM::InsertValueOp>(loc, state, adaptor.getOperands()[1], ArrayRef<int64_t>{3});
    Type i8 = rewriter.getI8Type();
    Value failed = rewriter.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::ne, status, rewriter.create<LLVM::ConstantOp>(loc, i8, rewriter.getI8IntegerAttr(0)));
    Value invalid = rewriter.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::eq, status, rewriter.create<LLVM::ConstantOp>(loc, i8, rewriter.getI8IntegerAttr(1)));
    Type signless = IntegerType::get(op->getContext(), carrier.getWidth());
    Value code = rewriter.create<LLVM::SelectOp>(
        loc, invalid, rewriter.create<LLVM::ConstantOp>(loc, signless, rewriter.getIntegerAttr(signless, 2)),
        rewriter.create<LLVM::ConstantOp>(loc, signless, rewriter.getIntegerAttr(signless, 0)));
    rewriter.replaceOp(op, {state, failed, bridge(rewriter, loc, code, errorType)});
    return success();
  }
};

// sec.arena.create_borrowed: an Arena over the caller's mutable byte buffer.
// It acquires nothing and cannot fail; a buffer without room for the domain
// record gives an Arena without capacity (arena.md §§ 10-11).
// Rules: rules/memory/arena.md — §§ 10(3)-(7), 11, 114A; rules/memory/layout.md — § 21(8).
class ArenaCreateBorrowedLowering : public StringPattern<sec::ArenaCreateBorrowedOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ArenaCreateBorrowedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op) || !isa<LLVM::LLVMStructType>(adaptor.getBacking().getType()))
      return failure();
    LLVM::LLVMFuncOp create = shared.helpers.arena("__sec_arena_lent_create");
    if (!create)
      return failure();
    Location loc = op.getLoc();
    Value data = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getBacking(), ArrayRef<int64_t>{0});
    Value length = rewriter.create<LLVM::ExtractValueOp>(loc, adaptor.getBacking(), ArrayRef<int64_t>{1});
    rewriter.replaceOpWithNewOp<LLVM::CallOp>(op, create, ValueRange{data, bridge(rewriter, loc, length, shared.plan.count)});
    return success();
  }
};

// sec.arena.create_default: the MD-136 empty default Arena {null, 0, 0,
// null}, infallible and allocation-free (arena.md § 131(1)-(4)).
// Rules: rules/memory/arena.md — § 131(1)-(4), (12); rules/memory/layout.md — § 21(8).
class ArenaCreateDefaultLowering : public StringPattern<sec::ArenaCreateDefaultOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ArenaCreateDefaultOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::ZeroOp>(op, arenaValue(shared.plan));
    return success();
  }
};

// sec.arena.reset of an owned Arena local: the checked (or proven-bounded)
// epoch advance and cursor restart of the value in the local's slot
// (arena.md §§ 35, 38-42; MD-140).
// Rules: rules/memory/arena.md — §§ 35(1)-(6), 39(1)-(5), 40(1), 40(4), 42(5).
class ArenaResetLowering : public StringPattern<sec::ArenaResetOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ArenaResetOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    Location loc = op.getLoc();
    if (op.getBackingKind() == "none" && !arenaDefaultGrows(op)) {
      // A known default has no record: Reset only restarts the cursor.
      Value cursor = rewriter.create<LLVM::GEPOp>(loc, shared.plan.pointer, arenaValue(shared.plan), adaptor.getOperands()[0],
                                                  ArrayRef<LLVM::GEPArg>{0, 1});
      rewriter.create<LLVM::StoreOp>(loc, rewriter.create<LLVM::ConstantOp>(loc, shared.plan.count, 0), cursor);
      rewriter.eraseOp(op);
      return success();
    }
    LLVM::LLVMFuncOp reset = shared.helpers.arena("__sec_arena_owned_reset");
    if (!reset)
      return failure();
    bool checked = op->getAttrOfType<StringAttr>("epoch_advance").getValue() == "checked";
    Value flag = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(checked));
    rewriter.create<LLVM::CallOp>(loc, reset, ValueRange{adaptor.getOperands()[0], flag});
    rewriter.eraseOp(op);
    return success();
  }
};

// sec.arena.has_reset_headroom: whether the 64-bit epoch can still advance
// (arena.md § 132; MD-153).
// Rules: rules/memory/arena.md — § 132(3)-(5), (11).
class ArenaHeadroomLowering : public StringPattern<sec::ArenaHasResetHeadroomOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ArenaHasResetHeadroomOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    Location loc = op.getLoc();
    Value room;
    if (op.getBackingKind() == "none" && !arenaDefaultGrows(op)) {
      // A known default's epoch mechanism is eliminated (§ 132(5)).
      room = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(true));
    } else {
      LLVM::LLVMFuncOp headroom = shared.helpers.arena("__sec_arena_has_reset_headroom");
      if (!headroom)
        return failure();
      room = rewriter.create<LLVM::CallOp>(loc, headroom, ValueRange{adaptor.getOperands()[0]}).getResult();
    }
    Type result = getTypeConverter()->convertType(op->getResult(0).getType());
    rewriter.replaceOp(op, bridge(rewriter, loc, room, result));
    return success();
  }
};

// The terminal Release of an owned Arena: sec.arena.release and
// sec.arena.destroy of a value, and own.destroy_value/own.destroy_place
// under the Arena resource plan, the implicit destruction the cleanup
// expansion placed (arena.md §§ 43-46; destruction.md § 7).
// Rules: rules/memory/arena.md — §§ 12(9), 35(5), 43(5), 45(1), 46(1)-(5).
template <typename Op>
class ArenaReleaseLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    if (!arenaReleaseReclaims(op, this->shared.systemHeap)) {
      // No backing this value may own exists here: nothing to return.
      rewriter.eraseOp(op);
      return success();
    }
    LLVM::LLVMFuncOp release = this->shared.helpers.arena("__sec_arena_owned_release");
    if (!release)
      return failure();
    Location loc = op.getLoc();
    // Base and allocator are the value's first and last fields, read from
    // the slot for a Place.
    Value value = isa<sec::OwnDestroyPlaceOp>(op)
                      ? rewriter.create<LLVM::LoadOp>(loc, arenaValue(this->shared.plan), adaptor.getOperands()[0]).getResult()
                      : adaptor.getOperands()[0];
    Value base = rewriter.create<LLVM::ExtractValueOp>(loc, value, ArrayRef<int64_t>{0});
    Value allocator = rewriter.create<LLVM::ExtractValueOp>(loc, value, ArrayRef<int64_t>{3});
    rewriter.create<LLVM::CallOp>(loc, release, ValueRange{base, allocator});
    rewriter.eraseOp(op);
    return success();
  }
};

// The slot of an owned Arena local: initialization stores the value and a
// move reads it out (P17 own.initialize_place / own.move_from_place).
// Rules: rules/memory/arena.md — §§ 7(3), 43(6); rules/memory/destruction.md — § 13.
class ArenaInitializePlaceLowering : public StringPattern<sec::OwnInitializePlaceOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::OwnInitializePlaceOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), adaptor.getPlace());
    return success();
  }
};

class ArenaMoveFromPlaceLowering : public StringPattern<sec::OwnMoveFromPlaceOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::OwnMoveFromPlaceOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, arenaValue(shared.plan), adaptor.getPlace());
    return success();
  }
};

// own.move of an Arena value: ownership transfers, the bits do not change
// (arena.md § 7(3)-(7)).
// P26-07 slice: an address-only Arena reference is the referent slot's
// address, so a proven borrow and a dereference both pass that address on
// unchanged (reference_model.md § 13; arena.md §§ 4.2, 51, 68). The
// dereference of a dynamic-epoch reference is its address field (layout.md
// § 22(6)); its validity was checked by the dominating ref.is_valid.
// Rules: rules/memory/reference_model.md — § 13; rules/memory/arena.md — §§ 51, 68;
// rules/memory/layout.md — § 22(6).
template <typename Op>
class ArenaAddressLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    Value reference = adaptor.getOperands()[0];
    if (isa<LLVM::LLVMStructType>(reference.getType()))
      reference = rewriter.create<LLVM::ExtractValueOp>(op.getLoc(), reference, ArrayRef<int64_t>{0});
    rewriter.replaceOp(op, reference);
    return success();
  }
};

// The end of an Arena borrow leaves no runtime work.
// Rules: rules/memory/borrowing.md — § 12; rules/memory/arena.md — § 4.2(3).
class ArenaBorrowEndLowering : public StringPattern<sec::RefEndBorrowOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RefEndBorrowOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    rewriter.eraseOp(op);
    return success();
  }
};

// sec.arena.new of a scalar T on a fixed or growable owned Arena local: the
// bump allocation (and growth) of __sec_arena_owned_new, its dynamic-epoch
// reference, the failure flag (a null address) and AllocationError
// OutOfMemory (0) or InvalidSize (2) (arena.md §§ 13, 20, 29, 32;
// layout.md § 22(6)).
// Rules: rules/memory/arena.md — §§ 13, 16-17, 20, 24-25, 29, 32;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 113-114.
class ArenaNewLowering : public StringPattern<sec::ArenaNewOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::ArenaNewOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    // layout_plan "resolved:<type>:size=<bytes>:align=<bytes>:plan=<key>".
    uint64_t size = 0, align = 0;
    bool sized = false, aligned = false;
    SmallVector<StringRef> parts;
    StringRef(*op.getLayoutPlan()).split(parts, ':');
    for (StringRef part : parts) {
      if (part.consume_front("size="))
        sized = !part.getAsInteger(10, size);
      else if (part.consume_front("align="))
        aligned = !part.getAsInteger(10, align);
    }
    // Backing known to be lent is never grown and names no heap symbol, and
    // neither is a caller's Arena in a program that never uses a heap.
    bool lent = op.getBackingKind() == "borrowed" ||
                (op.getBackingKind() == "caller-supplied" && !shared.systemHeap);
    LLVM::LLVMFuncOp allocate = shared.helpers.arena(lent ? "__sec_arena_lent_new" : "__sec_arena_owned_new");
    Type errorType = getTypeConverter()->convertType(op.getError().getType());
    auto carrier = dyn_cast_or_null<IntegerType>(errorType);
    if (!sized || !aligned || align == 0 || (align & (align - 1)) != 0 || !allocate || !carrier)
      return failure();
    Location loc = op.getLoc();
    const StringPlan &plan = shared.plan;
    // Mode 0 fixed, 1 growable (an owned Growable, or a growable default
    // whose first backing this may acquire), 2 the policy the value's
    // creator froze, read from its first chunk at run time (§ 14(2)); an
    // empty received value grows only under the program's growable default.
    StringRef backing = op.getBackingKind();
    bool growable = op.getGrowthKind() == "growable-nonrelocating";
    int mode = backing == "owned" || backing == "none" ? (growable ? 1 : 0) : 2;
    bool defaultGrows = shared.systemHeap;
    Value sizeValue = constantCount(rewriter, loc, plan.count, size);
    Value alignValue = constantCount(rewriter, loc, plan.count, align);
    Value modeValue = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI8Type(), rewriter.getI8IntegerAttr(mode));
    Value grows = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(defaultGrows));
    SmallVector<Value> arguments{adaptor.getArena(), sizeValue, alignValue};
    if (!lent)
      arguments.append({modeValue, grows});
    Value called = rewriter.create<LLVM::CallOp>(loc, allocate, arguments).getResult();
    // {address, domain, epoch} of the dynamic-epoch reference (§ 22(6)).
    Type referenceType = getTypeConverter()->convertType(op.getReference().getType());
    Value reference = rewriter.create<LLVM::UndefOp>(loc, referenceType);
    for (int64_t field = 0; field < 3; ++field)
      reference = rewriter.create<LLVM::InsertValueOp>(
          loc, reference, rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{field}),
          ArrayRef<int64_t>{field});
    Value address = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{0});
    Value status = rewriter.create<LLVM::ExtractValueOp>(loc, called, ArrayRef<int64_t>{3});
    Value failed = rewriter.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, address,
                                                 rewriter.create<LLVM::ZeroOp>(loc, plan.pointer));
    // Status 1 is InvalidSize (2), anything else OutOfMemory (0).
    Type signless = IntegerType::get(op->getContext(), carrier.getWidth());
    Value invalid = rewriter.create<LLVM::ICmpOp>(
        loc, LLVM::ICmpPredicate::eq, status,
        rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI8Type(), rewriter.getI8IntegerAttr(1)));
    Value code = rewriter.create<LLVM::SelectOp>(
        loc, invalid, rewriter.create<LLVM::ConstantOp>(loc, signless, rewriter.getIntegerAttr(signless, 2)),
        rewriter.create<LLVM::ConstantOp>(loc, signless, rewriter.getIntegerAttr(signless, 0)));
    rewriter.replaceOp(op, {reference, failed, bridge(rewriter, loc, code, errorType)});
    return success();
  }
};

// sec.ref.is_valid of a dynamic-epoch reference: its domain record still
// holds the expected epoch (reference_model.md §§ 33-34, 45).
// Rules: rules/memory/reference_model.md — §§ 33-34, 45; rules/memory/layout.md — § 22(6).
class EpochValidLowering : public StringPattern<sec::RefIsValidOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RefIsValidOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    Location loc = op.getLoc();
    Value reference = adaptor.getOperands()[0];
    Value domain = rewriter.create<LLVM::ExtractValueOp>(loc, reference, ArrayRef<int64_t>{1});
    Value expected = rewriter.create<LLVM::ExtractValueOp>(loc, reference, ArrayRef<int64_t>{2});
    Value current = rewriter.create<LLVM::LoadOp>(loc, rewriter.getI64Type(), domain);
    Value valid = rewriter.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, current, expected);
    rewriter.replaceOp(op, bridge(rewriter, loc, valid, getTypeConverter()->convertType(op.getResult().getType())));
    return success();
  }
};

// The referent read and write through a validated dynamic-epoch reference
// are an ordinary load and store at its address (P15 §§ 44-46), also in
// their schema-20 trivial-admission representation form (P24 § 36).
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44-46;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35-37.
template <typename Op>
class EpochPlaceReadLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isEpochReferentPlace(op->getOperand(0)))
      return failure();
    Type result = this->getTypeConverter()->convertType(op->getResult(0).getType());
    // The referent holds the placed physical value raw Read moves (a bool
    // is one byte, a struct its placed layout; layout.md §§ 13, 22(6)).
    auto placeType = dyn_cast<sec::PlaceType>(op->getOperand(0).getType());
    if (!placeType || !result)
      return failure();
    Type element = placeType.getElementType();
    Type machine = rawPointee(element, this->shared.plan, op);
    if (!machine)
      return failure();
    Value loaded = rewriter.create<LLVM::LoadOp>(op.getLoc(), machine, adaptor.getOperands()[0]);
    if (isBoolPointee(element))
      loaded = rewriter.create<LLVM::TruncOp>(op.getLoc(), rewriter.getI1Type(), loaded);
    rewriter.replaceOp(op, bridge(rewriter, op.getLoc(), loaded, result));
    return success();
  }
};

template <typename Op>
class EpochPlaceWriteLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isEpochReferentPlace(op->getOperand(0)))
      return failure();
    auto placeType = dyn_cast<sec::PlaceType>(op->getOperand(0).getType());
    if (!placeType)
      return failure();
    Type element = placeType.getElementType();
    Type machine = rawPointee(element, this->shared.plan, op);
    if (!machine)
      return failure();
    Value value = adaptor.getOperands()[1];
    if (isBoolPointee(element))
      value = rewriter.create<LLVM::ZExtOp>(op.getLoc(), machine, bridge(rewriter, op.getLoc(), value, rewriter.getI1Type()));
    else
      value = bridge(rewriter, op.getLoc(), value, machine);
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, value, adaptor.getOperands()[0]);
    return success();
  }
};

// sec.place.field (or its schema-20 sec.repr.project_field) below the
// referent of a dynamic-epoch reference: the field's address in the
// struct's placed physical layout, the same GEP raw field addresses use, so
// it agrees with whole-referent loads and stores (layout.md §§ 13, 22(6);
// raw_pointers.md § 33(5)).
// Rules: rules/memory/layout.md — §§ 11-13, 22(6); rules/memory/reference_model.md — § 45.
template <typename Op>
class EpochPlaceFieldLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isEpochReferentPlace(op.getBase()))
      return failure();
    auto placeType = dyn_cast<sec::PlaceType>(op.getBase().getType());
    if (!placeType)
      return failure();
    Type aggregate = placeType.getElementType();
    Type machine = rawPointee(aggregate, this->shared.plan, op);
    int64_t position = sec::rawPointeeFieldPosition(op->template getParentOfType<ModuleOp>(), aggregate, op.getField());
    if (!machine || position < 0)
      return op.emitError("[unsupported-lowering] Arena referent field without a placed struct");
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, this->shared.plan.pointer, machine, adaptor.getBase(),
                                             ArrayRef<LLVM::GEPArg>{0, static_cast<int32_t>(position)});
    return success();
  }
};

// sec.place.array_element (or its schema-20 sec.repr.project_element)
// below the referent of a dynamic-epoch reference: element `index` of the
// fixed array's placed physical type. Its bounds were proven or tested by
// the dominating guard, so the index is used zero-extended (layout.md
// §§ 12, 22(6); raw_pointers.md § 33(5)).
// Rules: rules/memory/layout.md — §§ 12, 22(6); rules/collections/arrays.md — bounds checks.
template <typename Op>
class EpochPlaceElementLowering : public StringPattern<Op> {
public:
  using StringPattern<Op>::StringPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isEpochReferentPlace(op.getBase()))
      return failure();
    auto placeType = dyn_cast<sec::PlaceType>(op.getBase().getType());
    if (!placeType)
      return failure();
    Type machine = rawPointee(placeType.getElementType(), this->shared.plan, op);
    auto index = dyn_cast<IntegerType>(adaptor.getIndex().getType());
    if (!machine || !index)
      return op.emitError("[unsupported-lowering] Arena referent element without a placed array");
    Location loc = op.getLoc();
    Value position = signlessValue(rewriter, loc, adaptor.getIndex());
    IntegerType count = this->shared.plan.count;
    if (index.getWidth() < count.getWidth())
      position = rewriter.create<LLVM::ZExtOp>(loc, count, position);
    else if (index.getWidth() > count.getWidth())
      position = rewriter.create<LLVM::TruncOp>(loc, count, position);
    rewriter.replaceOpWithNewOp<LLVM::GEPOp>(op, this->shared.plan.pointer, machine, adaptor.getBase(),
                                             ArrayRef<LLVM::GEPArg>{0, position});
    return success();
  }
};

// sec.place.array_index_in_bounds on a fixed array below the referent of a
// dynamic-epoch reference: 0 <= index < length, compared in the index's own
// width (a length it cannot reach admits every non-negative index); the
// failing edge is the guard's fail.bounds (arrays.md bounds checks).
// Rules: rules/collections/arrays.md — bounds checks; rules/memory/layout.md — § 12.
class EpochIndexInBoundsLowering : public StringPattern<sec::PlaceArrayIndexInBoundsOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::PlaceArrayIndexInBoundsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isEpochReferentPlace(op.getBase()))
      return failure();
    Type element = cast<sec::PlaceType>(op.getBase().getType()).getElementType();
    while (auto named = dyn_cast<sec::NamedType>(element))
      element = named.getBase();
    auto array = dyn_cast<sec::ArrayType>(element);
    uint64_t length = 0;
    Location loc = op.getLoc();
    Value index = signlessValue(rewriter, loc, adaptor.getIndex());
    auto carrier = dyn_cast<IntegerType>(index.getType());
    if (!array || array.getLength().getValue().getAsInteger(10, length) || !carrier)
      return failure();
    bool fits = carrier.getWidth() >= 64 ||
                length < (uint64_t(1) << (carrier.getWidth() - (op.getIndexSigned() ? 1 : 0)));
    Value inBounds;
    if (fits)
      inBounds = rewriter.create<LLVM::ICmpOp>(
          loc, LLVM::ICmpPredicate::ult, index,
          rewriter.create<LLVM::ConstantOp>(loc, carrier, rewriter.getIntegerAttr(carrier, length)));
    else
      inBounds = rewriter.create<LLVM::ConstantOp>(loc, rewriter.getI1Type(), rewriter.getBoolAttr(true));
    if (op.getIndexSigned())
      inBounds = rewriter.create<LLVM::AndOp>(
          loc, inBounds,
          rewriter.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::sge, index,
                                        rewriter.create<LLVM::ConstantOp>(loc, carrier, rewriter.getIntegerAttr(carrier, 0))));
    rewriter.replaceOp(op, inBounds);
    return success();
  }
};

class ArenaMoveLowering : public StringPattern<sec::OwnMoveOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::OwnMoveOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!sec::isLoweredOwnedArenaOperation(op))
      return failure();
    rewriter.replaceOp(op, adaptor.getOperands()[0]);
    return success();
  }
};

class StringFunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(), &signature)))
      return failure();
    rewriter.modifyOpInPlace(op, [&] {
      op.setType(FunctionType::get(rewriter.getContext(), signature.getConvertedTypes(), results));
    });
    return success();
  }
};

// Fold count -> !sec.uint -> count cast pairs left by bridge() against the
// checked-integer pass's own bridges, so no semantic uint reaches finalize.
void foldBridgePairs(ModuleOp module) {
  SmallVector<UnrealizedConversionCastOp> casts;
  module.walk([&](UnrealizedConversionCastOp cast) {
    if (cast->getNumResults() == 1 && cast->getNumOperands() == 1 &&
        isa<sec::SecDialect>(cast.getResult(0).getType().getDialect()))
      casts.push_back(cast);
  });
  // A named string chains bridges (descriptor -> !sec.string -> !sec.named),
  // so a listed cast may already be erased as an earlier cast's partner.
  llvm::DenseSet<Operation *> erased;
  for (UnrealizedConversionCastOp cast : casts) {
    if (erased.contains(cast.getOperation()))
      continue;
    Value input = cast.getOperand(0);
    for (OpOperand &use : llvm::make_early_inc_range(cast.getResult(0).getUses())) {
      auto next = dyn_cast<UnrealizedConversionCastOp>(use.getOwner());
      if (!next || next->getNumResults() != 1 || next->getNumOperands() != 1 ||
          next.getResult(0).getType() != input.getType())
        continue;
      next.getResult(0).replaceAllUsesWith(input);
      erased.insert(next.getOperation());
      next.erase();
    }
    if (cast->use_empty()) {
      erased.insert(cast.getOperation());
      cast.erase();
    }
  }
}

// A mutable string binding is one entry-block stack slot holding the
// descriptor; init/store write it and load reads it (P23 § 7: a string copy
// is the descriptor copy).
class StringStorageDeclareLowering : public OpConversionPattern<sec::StorageDeclareOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageDeclareOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto storage = cast<sec::StorageType>(op.getStorage().getType());
    auto function = op->getParentOfType<func::FuncOp>();
    if (!isSlotCarrier(storage.getElementType()) || !function)
      return failure();
    Type descriptor = getTypeConverter()->convertType(storage.getElementType());
    OpBuilder::InsertionGuard guard(rewriter);
    // A binding a loop defer reads has one instance per execution.
    if (!op->hasAttr(sec::kFrameInstanceAttr))
      rewriter.setInsertionPointToStart(&function.getBody().front());
    Value count = rewriter.create<LLVM::ConstantOp>(op.getLoc(), rewriter.getI64Type(),
                                                    rewriter.getI64IntegerAttr(1));
    rewriter.replaceOpWithNewOp<LLVM::AllocaOp>(
        op, LLVM::LLVMPointerType::get(rewriter.getContext()), descriptor, count);
    return success();
  }
};

template <typename Op>
class StringStorageWriteLowering : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto storage = cast<sec::StorageType>(op.getStorage().getType());
    if (!isSlotCarrier(storage.getElementType()))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), adaptor.getStorage());
    return success();
  }
};

// A Place on a string local is the local's descriptor slot; reading and
// writing it load and store the descriptor (MD-039 §§ 3-4).
// Rules: rules/foundations/operators.md — § 29.9; rules/memory/layout.md — § 20(6).
class StringPlaceStorageLowering : public OpConversionPattern<sec::PlaceStorageOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::PlaceStorageOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringSlotPlace(op) && !sec::isArenaSlotPlace(op.getResult()))
      return failure();
    rewriter.replaceOp(op, adaptor.getStorage());
    return success();
  }
};

class StringPlaceReadLowering : public OpConversionPattern<sec::PlaceReadOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::PlaceReadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringSlotPlace(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(
        op, getTypeConverter()->convertType(op.getResult().getType()), adaptor.getPlace());
    return success();
  }
};

// sec-lower-value-representations admits a string slot write (and a
// trivially admitted read) as its layout-validated form; the descriptor
// itself is the whole value (layout.md § 20(6)).
class StringReprLoadLowering : public OpConversionPattern<sec::ReprLoadValidatedOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprLoadValidatedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringSlotPlace(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(
        op, getTypeConverter()->convertType(op.getResult().getType()), adaptor.getPlace());
    return success();
  }
};

class StringReprStoreLowering : public OpConversionPattern<sec::ReprStoreValidatedOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ReprStoreValidatedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringSlotPlace(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), adaptor.getPlace());
    return success();
  }
};

class StringPlaceWriteLowering : public OpConversionPattern<sec::PlaceWriteOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::PlaceWriteOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringSlotPlace(op))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), adaptor.getPlace());
    return success();
  }
};

class StringStorageLoadLowering : public OpConversionPattern<sec::StorageLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageLoadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isSlotCarrier(op.getResult().getType()))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(
        op, getTypeConverter()->convertType(op.getResult().getType()), adaptor.getStorage());
    return success();
  }
};

// Result and union operations that only carry a string payload keep their
// semantics with the converted descriptor type; sec-lower-tagged-values then
// places the descriptor in its payload slot (layout.md §§ 15, 20(6)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 7, 26.
class StringTransportLowering : public ConversionPattern {
public:
  StringTransportLowering(TypeConverter &converter, MLIRContext *context,
                          StringRef name)
      : ConversionPattern(converter, name, 1, context) {}
  LogicalResult matchAndRewrite(Operation *op, ArrayRef<Value> operands,
                                ConversionPatternRewriter &rewriter) const override {
    // Scalar named strings erase to the descriptor via their dedicated
    // pattern; nominal containers retain their wrapper during leaf conversion
    // (P22 section 16; rules/memory/layout.md sections 18,20).
    if (auto named = dyn_cast<sec::NamedConvertOp>(op))
      if (isStringCarrier(named.getValue().getType()) || isPointerCarrier(named.getValue().getType()))
        return failure();
    SmallVector<Type> types;
    if (failed(getTypeConverter()->convertTypes(op->getResultTypes(), types)))
      return failure();
    OperationState state(op->getLoc(), op->getName());
    state.addOperands(operands);
    state.addTypes(types);
    state.addAttributes(op->getAttrs());
    state.addSuccessors(op->getSuccessors());
    Operation *replacement = rewriter.create(state);
    rewriter.replaceOp(op, replacement->getResults());
    return success();
  }
};

} // namespace

// Whether a Place is an ordinary local Arena slot with no projection.
bool sec::isArenaSlotPlace(Value place) {
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  if (!type || !isa<sec::ArenaType>(type.getElementType()))
    return false;
  if (auto root = place.getDefiningOp<sec::PlaceStorageOp>())
    return root.getAddressSpace() == "ordinary";
  // A field or element Place of an owned aggregate, before and after
  // sec-lower-dynamic-arrays computed its address.
  if (place.getDefiningOp<sec::LoweredTypedAddressOp>())
    return true;
  return isAddressedPlace(place);
}

// Whether a type is `ref Arena` or `ref mut Arena`.
bool sec::isArenaReferenceType(Type type) {
  if (auto shared = dyn_cast<sec::RefType>(type))
    return isa<sec::ArenaType>(shared.getElementType());
  if (auto exclusive = dyn_cast<sec::RefMutType>(type))
    return isa<sec::ArenaType>(exclusive.getElementType());
  return false;
}

// Whether a Place is an Arena slot reached whole: a local's own slot or the
// referent of an address-only Arena reference (P26-07 slice;
// reference_model.md § 13), whose address is that slot.
bool sec::isArenaReferentPlace(Value place) {
  if (isArenaSlotPlace(place))
    return true;
  auto deref = place.getDefiningOp<sec::PlaceDerefOp>();
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  return deref && type && isa<sec::ArenaType>(type.getElementType()) && isArenaReferenceType(deref.getReference().getType());
}

// The physical form of a dynamic-epoch reference (layout.md § 22(6)).
static Type epochReferenceStruct(MLIRContext *context, Type pointer) {
  return LLVM::LLVMStructType::getLiteral(context, {pointer, pointer, IntegerType::get(context, 64)});
}

// Whether a type is a dynamic-epoch reference into a native Arena.New[T], or
// one derived from it: a bool, integer, float, char or rune referent, semantic or already
// resolved to its carrier, or a struct of such fields. No other reference to such a referent reaches the
// native track, so the type selects the {address, domain, epoch} value of
// layout.md § 22(6) (P26-08/P26-16 slice).
bool sec::isEpochReferenceType(Type type) {
  if (auto reference = dyn_cast<sec::RefMutType>(type))
    return isEpochReferentElement(reference.getElementType());
  auto reference = dyn_cast<sec::RefType>(type);
  return reference && isEpochReferentElement(reference.getElementType());
}

// Whether a type may be the referent of a native Arena.New[T], or a stored
// field or element of one: a bool, integer, float, char, rune or string (a
// named one through its base), an integer enum (its carrier), or a non-empty fixed
// array or struct whose elements or fields all are such types.
// Rules: rules/memory/arena.md — §§ 19, 24-25; rules/memory/layout.md — §§ 13, 18, 22(6).
bool sec::isEpochReferentElement(Type element) {
  while (auto named = dyn_cast<sec::NamedType>(element))
    element = named.getBase();
  if (auto structType = dyn_cast<sec::StructType>(element))
    return !structType.getFields().empty() && llvm::all_of(structType.getFields(), [](Attribute attribute) {
             return isEpochReferentElement(cast<sec::StructFieldAttr>(attribute).getType());
           });
  if (auto enumType = dyn_cast<sec::EnumType>(element))
    return (enumType.getRepresentation() == "integer" || enumType.getRepresentation() == "open-integer") &&
           isa<IntegerType, sec::IntType, sec::UIntType>(enumType.getUnderlying());
  if (auto array = dyn_cast<sec::ArrayType>(element)) {
    uint64_t length = 0;
    return !array.getLength().getValue().getAsInteger(10, length) && length > 0 &&
           isEpochReferentElement(array.getElementType());
  }
  if (auto unionType = dyn_cast<sec::UnionType>(element))
    return !unionType.getVariants().empty() && llvm::all_of(unionType.getVariants(), [](Attribute attribute) {
      auto variant = cast<sec::UnionVariantAttr>(attribute);
      bool payload = !variant.getPayload() || isa<NoneType>(variant.getPayload()) || isEpochReferentElement(variant.getPayload());
      return payload && llvm::all_of(variant.getFields(), [](Attribute field) {
               return isEpochReferentElement(cast<sec::UnionFieldAttr>(field).getType());
             });
    });
  // sec-lower-decimals has already replaced a decimal by its literal
  // {coefficient, scale} carrier when this pass runs.
  if (auto carrier = dyn_cast<LLVM::LLVMStructType>(element))
    return !carrier.isIdentified() && carrier.getBody().size() == 2 && isa<IntegerType>(carrier.getBody()[0]) &&
           isa<IntegerType>(carrier.getBody()[1]);
  return isa<IntegerType, Float32Type, Float64Type, sec::IntType, sec::UIntType, sec::FloatType, sec::CharType,
             sec::RuneType, sec::StringType, sec::DecimalType, sec::Decimal128Type>(element);
}

// Whether a Place is the referent of a dynamic-epoch reference, or a stored
// field path below it.
bool sec::isEpochReferentPlace(Value place) {
  if (auto field = place.getDefiningOp<sec::PlaceFieldOp>())
    return isEpochReferentPlace(field.getBase());
  if (auto field = place.getDefiningOp<sec::ReprProjectFieldOp>())
    return isEpochReferentPlace(field.getBase());
  if (auto element = place.getDefiningOp<sec::PlaceArrayElementOp>())
    return isEpochReferentPlace(element.getBase());
  if (auto element = place.getDefiningOp<sec::ReprProjectElementOp>())
    return isEpochReferentPlace(element.getBase());
  auto deref = place.getDefiningOp<sec::PlaceDerefOp>();
  return deref && isEpochReferenceType(deref.getReference().getType());
}

// Whether a Place is the read-only value root of a dynamic-epoch reference
// holder, which sec-lower-strings folds into the held value itself.
static bool isEpochHolderPlace(Value place) {
  auto root = place.getDefiningOp<sec::PlaceValueOp>();
  return root && sec::isEpochReferenceType(root->getOperand(0).getType());
}

// Whether a Place is the slot of a local that holds a dynamic-epoch reference
// and may be rebound, or the slot a cleanup record names (Cleanups.cpp).
static bool isEpochHolderSlot(Value place) {
  auto root = place.getDefiningOp<sec::PlaceStorageOp>();
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  if (!type || !sec::isEpochReferenceType(type.getElementType()))
    return false;
  auto recorded = place.getDefiningOp<sec::LoweredTypedAddressOp>();
  return (root && root.getAddressSpace() == "ordinary") || (recorded && isa<LLVM::LLVMPointerType>(recorded.getAddress().getType()));
}

// The owned-Arena subset sec-lower-strings lowers natively: owned backing
// from the system heap or the MD-136
// empty default without backing, the 64-bit
// runtime epoch with a checked or proven-bounded advance, and handles held
// in ordinary local slots, and an Arena over a borrowed buffer. Static and target-provided
// Arenas, New/Alloc and every other plan stay at the lowering-support gate.
// Rules: rules/memory/arena.md — §§ 12-13, 35-46, 132;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 111-117.
bool sec::isLoweredOwnedArenaOperation(Operation *op) {
  auto text = [op](StringRef name) {
    auto attribute = op->getAttrOfType<StringAttr>(name);
    return attribute ? attribute.getValue() : StringRef();
  };
  auto width = op->getAttrOfType<IntegerAttr>("epoch_width");
  // An empty default (backing "none") needs no provider (arena.md § 131(3));
  // a received Arena returns backing through the system heap,
  // or holds none that it could return where that provider is absent.
  StringRef provider = text("provider_plan");
  // Lent backing needs none either (§ 10(4)).
  bool hosted = (text("backing_kind") == "owned" && provider == kSystemHeapProvider) || text("backing_kind") == "none" ||
                (text("backing_kind") == "borrowed" && text("growth_kind") == "fixed") ||
                (text("backing_kind") == "received" && (provider == kSystemHeapProvider || provider == "absent"));
  if (isa<sec::ArenaCreateOwnedFixedOp, sec::ArenaCreateGrowableOp>(op))
    return text("backing_kind") == "owned" && hosted && isa<sec::ArenaType>(op->getResult(0).getType());
  if (isa<sec::ArenaCreateBorrowedOp>(op))
    return text("backing_kind") == "borrowed" && isa<sec::ArenaType>(op->getResult(0).getType());
  if (isa<sec::ArenaCreateDefaultOp>(op))
    return text("backing_kind") == "none" && isa<sec::ArenaType>(op->getResult(0).getType());
  if (isa<sec::ArenaReleaseOp, sec::ArenaDestroyOp>(op))
    return hosted && isa<sec::ArenaType>(op->getOperand(0).getType());
  // P26-07 slice: Reset and the headroom read through an address-only
  // `ref mut Arena` reach the caller's slot; the value says at run time
  // whether it is a default or owns its backing.
  if (text("backing_kind") == "caller-supplied" && text("growth_kind") == "caller-supplied")
    hosted = true;
  if (isa<sec::ArenaResetOp>(op))
    return hosted && width && width.getInt() == 64 && isArenaReferentPlace(op->getOperand(0)) &&
           (text("epoch_advance") == "checked" || text("epoch_advance") == "proven-bounded");
  if (isa<sec::ArenaHasResetHeadroomOp>(op))
    return hosted && width && width.getInt() == 64 && isArenaReferentPlace(op->getOperand(0)) &&
           text("headroom_query") == "runtime-predicate";
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
    return !destroy.getIfOwned() && !destroy.getSkipped() &&
           (isArenaSlotPlace(destroy.getPlace()) ||
            (isa<sec::ArenaType>(cast<sec::PlaceType>(destroy.getPlace().getType()).getElementType()) &&
             isTakeablePlace(destroy.getPlace()))) &&
           isArenaDestructionPlan(op, destroy.getDestructionPlan());
  if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
    return isa<sec::ArenaType>(destroy.getValue().getType()) && isArenaDestructionPlan(op, destroy.getDestructionPlan());
  if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op))
    return isArenaReferentPlace(initialize.getPlace());
  if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op))
    return isArenaReferentPlace(move.getPlace()) || (isa<sec::ArenaType>(move.getType()) && isTakeablePlace(move.getPlace()));
  // A value move transfers the Arena value unchanged (arena.md § 7(3)).
  if (auto move = dyn_cast<sec::OwnMoveOp>(op))
    return isa<sec::ArenaType>(move->getOperand(0).getType());
  // P26-07 slice: a proven borrow of an Arena slot is its address, and the
  // referent of such a reference is that slot again.
  if (isa<sec::RefBorrowMutOp, sec::RefBorrowSharedOp>(op)) {
    auto policy = op->getAttrOfType<StringAttr>("validity_policy");
    return policy && policy.getValue() == "proven" && isArenaReferentPlace(op->getOperand(0));
  }
  // A reborrow of a whole Arena takes the received reference itself, or the
  // place it names; both are the caller's slot address.
  if (isa<sec::RefReborrowMutOp, sec::RefReborrowSharedOp>(op)) {
    auto policy = op->getAttrOfType<StringAttr>("validity_policy");
    Value source = op->getOperand(0);
    // Derived from a dynamic-epoch reference: a new address in its epoch.
    if (policy && policy.getValue() == "dynamic-epoch" && isEpochReferenceType(op->getResult(0).getType()))
      return isEpochReferenceType(source.getType()) || isEpochReferentPlace(source);
    return policy && policy.getValue() == "proven" &&
           (isArenaReferenceType(source.getType()) || isArenaReferentPlace(source));
  }
  // Moving a proven Arena reference keeps its address; its end runs no code.
  if (isa<sec::RefMoveOp, sec::RefEndBorrowOp>(op) && isArenaReferenceType(op->getOperand(0).getType()))
    return true;
  if (auto copy = dyn_cast<sec::RefCopySharedOp>(op))
    return isArenaReferenceType(copy.getResult().getType()) || sec::detail::referenceFacts(copy.getResult()).dynamic && isEpochReferenceType(copy.getResult().getType());
  if (auto deref = dyn_cast<sec::PlaceDerefOp>(op))
    return isArenaReferentPlace(deref.getPlace()) || isEpochReferenceType(deref.getReference().getType());
  // P26-08/P26-16 slice: Arena.New[T] of a scalar T on a fixed or growable
  // owned Arena local with the system heap yields a dynamic-epoch reference;
  // every use reads its holder, validates it with ref.is_valid and reads or
  // writes the referent only on the valid edge (reference_model.md § 45).
  if (auto allocate = dyn_cast<sec::ArenaNewOp>(op)) {
    auto facts = op->getAttrOfType<DictionaryAttr>("sec.reference");
    auto policy = facts ? facts.getAs<StringAttr>("validity_policy") : StringAttr();
    StringRef backing = text("backing_kind");
    bool admitted =
        (backing == "owned" && (text("growth_kind") == "fixed" || text("growth_kind") == "growable-nonrelocating") &&
         provider == kSystemHeapProvider && isArenaReferentPlace(allocate.getArena())) ||
        (backing == "none" && arenaDefaultGrows(op) && isArenaReferentPlace(allocate.getArena())) ||
        (backing == "borrowed" && text("growth_kind") == "fixed" && isArenaReferentPlace(allocate.getArena())) ||
        (backing == "received" && provider == kSystemHeapProvider && isArenaReferentPlace(allocate.getArena())) ||
        (backing == "caller-supplied" && isArenaReferentPlace(allocate.getArena()));
    return admitted && isEpochReferenceType(allocate.getReference().getType()) && policy &&
           policy.getValue() == "dynamic-epoch";
  }
  // The frame address of an Arena or of a holder that a cleanup record keeps,
  // and the Place read back from it (Cleanups.cpp).
  if (auto address = dyn_cast<sec::LoweredTypedAddressOp>(op)) {
    auto place = dyn_cast<sec::PlaceType>(address.getAddress().getType());
    if (!place)
      place = dyn_cast<sec::PlaceType>(address.getPointer().getType());
    return place && (isa<sec::ArenaType>(place.getElementType()) || isEpochReferenceType(place.getElementType()));
  }
  if (isa<sec::RefIsValidOp>(op))
    return isEpochReferenceType(op->getOperand(0).getType());
  if (isa<sec::PlaceValueOp>(op))
    return isEpochReferenceType(op->getOperand(0).getType());
  if (auto slot = dyn_cast<sec::PlaceStorageOp>(op))
    return isEpochHolderSlot(slot.getResult());
  if (auto read = dyn_cast<sec::PlaceReadOp>(op))
    return isEpochHolderPlace(read.getPlace()) || isEpochHolderSlot(read.getPlace()) || isEpochReferentPlace(read.getPlace());
  if (auto write = dyn_cast<sec::PlaceWriteOp>(op))
    return isEpochReferentPlace(write.getPlace());
  if (auto field = dyn_cast<sec::PlaceFieldOp>(op))
    return isEpochReferentPlace(field.getBase());
  if (auto field = dyn_cast<sec::ReprProjectFieldOp>(op))
    return isEpochReferentPlace(field.getBase());
  if (auto element = dyn_cast<sec::PlaceArrayElementOp>(op))
    return isEpochReferentPlace(element.getBase());
  if (auto element = dyn_cast<sec::ReprProjectElementOp>(op))
    return isEpochReferentPlace(element.getBase());
  if (auto bounds = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(op))
    return isEpochReferentPlace(bounds.getBase());
  return false;
}

namespace {

struct LowerStringsPass : sec::impl::SecLowerStringsBase<LowerStringsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = &getContext();
    bool any = false;
    module.walk([&](Operation *op) {
      // A static still declared here may hold strings or raw pointers.
      if (isStringOperation(op) || isa<sec::ABICallbackAddressOp, sec::StaticGlobalOp>(op))
        any = true;
    });
    StringPlan plan = stringPlan(module);
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    converter.addConversion([plan](sec::StringType) -> Type { return plan.descriptor; });
    // A raw pointer is an opaque address (raw_pointers.md § 33).
    converter.addConversion([plan](sec::RawPtrType) -> Type { return plan.pointer; });
    // An allocation context names its Arena state (P19 § 119).
    converter.addConversion([plan](sec::AllocContextType) -> Type { return plan.pointer; });
    // An Arena value is {base, cursor, capacity, allocator} (layout.md § 21(8)).
    converter.addConversion([plan](sec::ArenaType) -> Type { return arenaValue(plan); });
    // A Result or union carrying a string payload converts that payload.
    sec::addScalarContainerConversions(converter, context);
    // A named string is the base descriptor; registered after the container
    // conversions so it outranks their named-type rule (layout.md § 18; P23 § 6).
    converter.addConversion([plan](sec::NamedType type) -> std::optional<Type> {
      if (isPointerCarrier(type))
        return Type(plan.pointer);
      if (!isStringCarrier(type))
        return std::nullopt;
      return Type(plan.descriptor);
    });
    // A Place on a string or Arena local is its slot address; registered after the
    // container conversions so it outranks their element rewrite.
    converter.addConversion([plan](sec::PlaceType type) -> std::optional<Type> {
      if (!isStringCarrier(type.getElementType()) && !isa<sec::ArenaType>(type.getElementType()))
        return std::nullopt;
      return Type(plan.pointer);
    });
    // An address-only Arena reference is its referent slot's address (P26-07);
    // registered after the container conversions so it outranks them.
    converter.addConversion([plan, context](sec::RefType type) -> std::optional<Type> {
      if (sec::isEpochReferenceType(type))
        return epochReferenceStruct(context, plan.pointer);
      if (!isa<sec::ArenaType>(type.getElementType()))
        return std::nullopt;
      return Type(plan.pointer);
    });
    converter.addConversion([plan, context](sec::RefMutType type) -> std::optional<Type> {
      // A dynamic-epoch reference is {address, domain, epoch:u64}
      // (layout.md § 22(6); P26-08/P26-16 slice).
      if (sec::isEpochReferenceType(type))
        return epochReferenceStruct(context, plan.pointer);
      if (!isa<sec::ArenaType>(type.getElementType()))
        return std::nullopt;
      return Type(plan.pointer);
    });
    // The referent Place of such a reference is its address, and so is the
    // slot of a local that holds one.
    converter.addConversion([plan](sec::PlaceType type) -> std::optional<Type> {
      if (!sec::isEpochReferentElement(type.getElementType()) && !sec::isEpochReferenceType(type.getElementType()))
        return std::nullopt;
      return Type(plan.pointer);
    });
    // String storage is its descriptor slot; storage of a container keeps its
    // identity with the converted element for sec-lower-tagged-values.
    converter.addConversion([&converter, context](sec::StorageType type) -> std::optional<Type> {
      if (isSlotCarrier(type.getElementType()))
        return Type(LLVM::LLVMPointerType::get(context));
      Type element = converter.convertType(type.getElementType());
      if (!element)
        return std::nullopt;
      return Type(sec::StorageType::get(context, element));
    });
    auto materialize = [](OpBuilder &builder, Type type, ValueRange inputs, Location location) -> Value {
      if (inputs.size() != 1)
        return Value();
      return builder.create<UnrealizedConversionCastOp>(location, type, inputs).getResult(0);
    };
    converter.addSourceMaterialization(materialize);
    converter.addTargetMaterialization(materialize);

    // Nothing to do for a module without string values or signatures.
    bool signatures = false;
    module.walk([&](func::FuncOp func) {
      if (!converter.isSignatureLegal(func.getFunctionType()))
        signatures = true;
    });
    if (!any && !signatures)
      return;

    // A dynamic-epoch reference holder read is the held value itself: fold
    // sec.place.read(sec.place.value(%r)) to %r before conversion.
    SmallVector<sec::PlaceReadOp> holderReads;
    module.walk([&](sec::PlaceReadOp read) {
      if (isEpochHolderPlace(read.getPlace()))
        holderReads.push_back(read);
    });
    for (sec::PlaceReadOp read : holderReads) {
      Operation *root = read.getPlace().getDefiningOp();
      read.getResult().replaceAllUsesWith(root->getOperand(0));
      read.erase();
      if (root->use_empty())
        root->erase();
    }
    // The verified sec.reference facts of a transported dynamic-epoch value
    // (the Ok unwrap of New) are discharged by its ref.is_valid uses; the
    // converted {address, domain, epoch} carries them physically.
    module.walk([](sec::ResultUnwrapOkOp unwrap) {
      if (sec::isEpochReferenceType(unwrap.getResult().getType()))
        unwrap->removeAttr("sec.reference");
    });

    LiteralTable literals(module);
    Helpers helpers(module, plan);
    Shared shared{plan, literals, helpers, moduleNamesSystemHeap(module)};

    ConversionTarget target(*context);
    target.addLegalDialect<LLVM::LLVMDialect>();
    target.addLegalOp<UnrealizedConversionCastOp>();
    target.markUnknownOpDynamicallyLegal([&](Operation *op) {
      return !isStringOperation(op) && converter.isLegal(op);
    });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) && converter.isLegal(&op.getBody());
    });

    RewritePatternSet patterns(context);
    patterns.add<ConstStringLowering, SubrangeLowering, ByteLenLowering, RuneLenLowering, EqualsLowering,
                 CompareLowering, DataPtrLowering, RawPtrToUIntLowering, RawPtrCmpLowering, LoweredAtomicLowering, AtomicFenceLowering, AsmLowering, RawPtrReadLowering<sec::RawPtrReadOp>, RawPtrReadLowering<sec::VolatileReadOp>,
                 RawPtrWriteLowering<sec::RawPtrWriteOp>, RawPtrWriteLowering<sec::VolatileWriteOp>, RawPtrOffsetLowering, RawPtrAddBytesLowering,
                 RawPtrDifferenceLowering, RawPtrFromUIntLowering, StorageAddressLowering,
                 RawPtrNullLowering, RawPtrViewLowering, CallbackAddressLowering, RawPtrFieldLowering, RawPtrElementLowering,
                 TypedAddressLowering, RebaseReferenceLowering, IntCarrierLowering, GrowDynamicArrayLowering,
                 AllocContextTargetLowering, AllocContextAbsentLowering, StringMaterializeLowering, ArenaResetLowering,
                 ArenaHeadroomLowering, ArenaCreateDefaultLowering, ArenaInitializePlaceLowering, ArenaMoveFromPlaceLowering, ArenaMoveLowering,
                 ArenaCreateLowering<sec::ArenaCreateOwnedFixedOp>, ArenaCreateLowering<sec::ArenaCreateGrowableOp>, ArenaCreateBorrowedLowering,
                 ArenaReleaseLowering<sec::ArenaReleaseOp>, ArenaReleaseLowering<sec::ArenaDestroyOp>,
                 ArenaReleaseLowering<sec::OwnDestroyValueOp>, ArenaReleaseLowering<sec::OwnDestroyPlaceOp>,
                 ArenaAddressLowering<sec::RefBorrowMutOp>, ArenaAddressLowering<sec::RefBorrowSharedOp>,
                 ArenaAddressLowering<sec::RefReborrowMutOp>, ArenaAddressLowering<sec::RefReborrowSharedOp>,
                 ArenaAddressLowering<sec::PlaceDerefOp>, ArenaAddressLowering<sec::RefMoveOp>, ArenaAddressLowering<sec::RefCopySharedOp>,
                 ArenaBorrowEndLowering, ArenaNewLowering, EpochValidLowering,
                 EpochPlaceReadLowering<sec::PlaceReadOp>, EpochPlaceReadLowering<sec::ReprLoadValidatedOp>,
                 EpochPlaceWriteLowering<sec::PlaceWriteOp>, EpochPlaceWriteLowering<sec::ReprStoreValidatedOp>,
                 EpochPlaceFieldLowering<sec::PlaceFieldOp>, EpochPlaceFieldLowering<sec::ReprProjectFieldOp>,
                 EpochPlaceElementLowering<sec::PlaceArrayElementOp>,
                 EpochPlaceElementLowering<sec::ReprProjectElementOp>, EpochIndexInBoundsLowering>(
        converter, context, shared);
    patterns.add<NeedleLowering<sec::StringStartsWithOp>>(converter, context, shared, "__sec_string_starts_with");
    patterns.add<NeedleLowering<sec::StringEndsWithOp>>(converter, context, shared, "__sec_string_ends_with");
    patterns.add<NeedleLowering<sec::StringContainsOp>>(converter, context, shared, "__sec_string_contains");
    patterns.add<PositionLowering<sec::StringIndexOfOp>>(converter, context, shared, "__sec_string_index_of");
    patterns.add<PositionLowering<sec::StringLastIndexOfOp>>(converter, context, shared, "__sec_string_last_index_of");
    patterns.add<PayloadReadLowering<sec::StringByteAtOp>>(converter, context, shared, "__sec_string_byte_at");
    patterns.add<PayloadReadLowering<sec::StringDecodeNextOp>>(converter, context, shared, "__sec_string_decode_next");
    patterns.add<StringFunctionLowering, StringNamedConvertLowering>(converter, context);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    populateBranchOpInterfaceTypeConversionPattern(patterns, converter);
    for (StringRef name : {sec::ResultOkOp::getOperationName(),
                           sec::ResultErrOp::getOperationName(),
                           sec::ResultIsErrOp::getOperationName(),
                           sec::ResultUnwrapOkOp::getOperationName(),
                           sec::ResultUnwrapErrOp::getOperationName(),
                           sec::UnionConstructOp::getOperationName(),
                           sec::UnionIsVariantOp::getOperationName(),
                           sec::UnionUnwrapPayloadOp::getOperationName(),
                           sec::UnionUnwrapFieldOp::getOperationName(),
                           sec::StructConstructOp::getOperationName(),
                           sec::ForeignUnionConstructOp::getOperationName(),
                           sec::StructExtractOp::getOperationName(),
                           sec::StructReplaceFieldOp::getOperationName(),
                           sec::StructSpreadFieldsOp::getOperationName(),
                           sec::NamedConvertOp::getOperationName(),
                           sec::ArrayConstructOp::getOperationName(),
                           sec::ArrayFillOp::getOperationName(),
                           sec::ArrayLenOp::getOperationName(),
                           sec::ArrayIndexInBoundsOp::getOperationName(),
                           sec::ArrayExtractOp::getOperationName(),
                           sec::ArrayReplaceOp::getOperationName(),
                           sec::StorageDeclareOp::getOperationName(),
                           sec::StorageInitOp::getOperationName(),
                           sec::StorageLoadOp::getOperationName(),
                           sec::StorageStoreOp::getOperationName(),
                           sec::StorageInitEmptyOp::getOperationName(),
                           sec::StorageIsEmptyOp::getOperationName(),
                           sec::StaticLoadOp::getOperationName(),
                           sec::StaticStoreOp::getOperationName()})
      patterns.add<StringTransportLowering>(converter, context, name);
    // The string slot outranks the generic container transport.
    patterns.add<StringStorageDeclareLowering, StringStorageWriteLowering<sec::StorageInitOp>,
                 StringStorageWriteLowering<sec::StorageStoreOp>, StringStorageLoadLowering,
                 StringPlaceStorageLowering, StringPlaceReadLowering, StringPlaceWriteLowering,
                 StringReprLoadLowering, StringReprStoreLowering>(
        converter, context, /*benefit=*/2);
    if (failed(applyPartialConversion(module, target, std::move(patterns))))
      return signalPassFailure();
    foldBridgePairs(module);
    // A static's string leaves name their literal globals, which
    // sec-lower-tagged-values addresses in the constant initializer.
    module.walk([&](sec::StaticGlobalOp global) {
      Type converted = converter.convertType(global.getType());
      Attribute tree = global->getAttr("sec.static_initializer");
      if (!converted || converted == global.getType() || !tree)
        return;
      global->setAttr("sec.static_initializer", resolveStringLeaves(literals, tree));
      global.setType(converted);
    });
    sec::convertLayoutTableTypes(module, converter);
    // P26-07 slice: a proven Arena reference parameter is now its referent
    // slot's address; its sec.reference facts were discharged statically.
    module.walk([](func::FuncOp func) {
      // A declaration has no entry block: read the signature, not its arguments.
      ArrayRef<Type> inputs = func.getFunctionType().getInputs();
      for (unsigned index = 0; index < inputs.size(); ++index)
        if (isa<LLVM::LLVMPointerType>(inputs[index]) && func.getArgAttr(index, "sec.reference"))
          func.removeArgAttr(index, "sec.reference");
    });
  }
};

} // namespace
