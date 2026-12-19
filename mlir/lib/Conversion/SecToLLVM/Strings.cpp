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
#include "llvm/ADT/StringExtras.h"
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

// Whether a type is builtin string or a named chain over it: nominal
// identity has no bits, so it is the same descriptor (layout.md § 18).
bool isStringCarrier(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::StringType>(type);
}

// Whether a storage element is a value this pass gives a stack slot: a
// string descriptor or a raw pointer (raw_pointers.md § 33).
bool isSlotCarrier(Type type) {
  return isStringCarrier(type) || isa<sec::RawPtrType>(type);
}

bool isStringOperation(Operation *op) {
  if (auto convert = dyn_cast<sec::NamedConvertOp>(op))
    return isStringCarrier(convert.getValue().getType());
  if (isa<sec::ConstStringOp, sec::StringByteLenOp, sec::StringEqualsOp,
          sec::StringCompareOp, sec::StringStartsWithOp, sec::StringEndsWithOp,
          sec::StringContainsOp, sec::StringIndexOfOp, sec::StringLastIndexOfOp,
          sec::StringByteAtOp, sec::StringDecodeNextOp>(op))
    return true;
  if (auto runes = dyn_cast<sec::StringRuneLenOp>(op))
    return isa<sec::StringType>(runes.getSource().getType());
  // The schema-20 raw-pointer boundary (raw_pointers.md §§ 9, 32-33).
  return isa<sec::StringDataPtrOp, sec::RawPtrToUIntOp, sec::RawPtrCmpOp, sec::AsmOp,
             sec::RawPtrReadOp, sec::RawPtrWriteOp, sec::RawPtrOffsetOp, sec::RawPtrAddBytesOp,
             sec::RawPtrDifferenceOp, sec::RawPtrFromUIntOp, sec::StorageAddressOp,
             sec::RawPtrNullOp, sec::RawPtrFieldOp, sec::RawPtrElementOp>(op);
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

private:
  ModuleOp module;
  const StringPlan &plan;
};

struct Shared {
  StringPlan plan;
  LiteralTable &literals;
  Helpers &helpers;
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

// Read/Write load and store the pointee at its ABI alignment with no
// non-null, dereferenceable or alias facts (raw_pointers.md §§ 11-12, 33).
class RawPtrReadLowering : public StringPattern<sec::RawPtrReadOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrReadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getPointer()), shared.plan, op);
    if (!machine)
      return failure();
    Value value = rewriter.create<LLVM::LoadOp>(loc, machine, adaptor.getPointer());
    if (isBoolPointee(pointeeOf(op.getPointer())))
      value = rewriter.create<LLVM::TruncOp>(loc, rewriter.getI1Type(), value);
    Type semantic = getTypeConverter()->convertType(op.getValue().getType());
    rewriter.replaceOp(op, bridge(rewriter, loc, value, semantic));
    return success();
  }
};

class RawPtrWriteLowering : public StringPattern<sec::RawPtrWriteOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::RawPtrWriteOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Type machine = rawPointee(pointeeOf(op.getPointer()), shared.plan, op);
    if (!machine)
      return failure();
    Value value;
    if (isBoolPointee(pointeeOf(op.getPointer())))
      value = rewriter.create<LLVM::ZExtOp>(loc, machine, bridge(rewriter, loc, adaptor.getValue(), rewriter.getI1Type()));
    else
      value = bridge(rewriter, loc, adaptor.getValue(), machine);
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, value, adaptor.getPointer());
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
    Value address = rewriter.create<arith::IndexCastOp>(loc, shared.plan.count, index);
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

// sec.asm becomes one side-effecting llvm.inline_asm in AT&T syntax, the
// canonical dialect of linux/amd64 (inline_assembly.md § 10). Constraints
// are generated from the Sec contract: "={reg}" per output, "{reg}" per
// input, "~{x}" per declared clobber and nothing else (§ 40). A literal `$`
// of the text is escaped, since it would otherwise name an LLVM operand.
class AsmLowering : public StringPattern<sec::AsmOp> {
public:
  using StringPattern::StringPattern;
  LogicalResult matchAndRewrite(sec::AsmOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    SmallVector<std::string> constraints;
    for (Attribute output : op.getOutputs())
      constraints.push_back("={" + cast<StringAttr>(output).getValue().str() + "}");
    for (Attribute input : op.getInputs())
      constraints.push_back("{" + cast<StringAttr>(input).getValue().str() + "}");
    for (Attribute clobber : op.getClobbers())
      constraints.push_back("~{" + cast<StringAttr>(clobber).getValue().str() + "}");
    std::string text;
    for (char c : op.getText()) {
      text.push_back(c);
      if (c == '$')
        text.push_back('$');
    }
    // Signed/unsigned carriers cross as signless integers of the same width;
    // bridges are folded with the finalize pass's own.
    auto signless = [&](Type type) -> Type {
      if (auto integer = dyn_cast<IntegerType>(type); integer && !integer.isSignless())
        return rewriter.getIntegerType(integer.getWidth());
      return type;
    };
    SmallVector<Value> operands;
    for (Value operand : adaptor.getOperands())
      operands.push_back(bridge(rewriter, loc, operand, signless(operand.getType())));
    SmallVector<Type> semantic, results;
    if (failed(getTypeConverter()->convertTypes(op.getResultTypes(), semantic)))
      return failure();
    for (Type type : semantic)
      results.push_back(signless(type));
    Type result;
    if (results.size() == 1)
      result = results.front();
    else if (results.size() > 1)
      result = LLVM::LLVMStructType::getLiteral(rewriter.getContext(), results);
    auto dialect = LLVM::AsmDialectAttr::get(rewriter.getContext(), LLVM::AsmDialect::AD_ATT);
    auto inline_ = rewriter.create<LLVM::InlineAsmOp>(
        loc, result, operands, text, llvm::join(constraints, ","),
        /*has_side_effects=*/true, /*is_align_stack=*/false, LLVM::tailcallkind::TailCallKind::None,
        dialect, /*operand_attrs=*/ArrayAttr());
    SmallVector<Value> values;
    if (results.size() == 1)
      values.push_back(inline_.getRes());
    for (int64_t index = 0; results.size() > 1 && index < int64_t(results.size()); ++index)
      values.push_back(rewriter.create<LLVM::ExtractValueOp>(loc, inline_.getRes(), ArrayRef<int64_t>{index}));
    for (auto [value, type] : llvm::zip_equal(values, semantic))
      value = bridge(rewriter, loc, value, type);
    rewriter.replaceOp(op, values);
    return success();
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

// Reading or publishing a named string is the identity on the descriptor.
class StringNamedConvertLowering : public OpConversionPattern<sec::NamedConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::NamedConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isStringCarrier(op.getValue().getType()))
      return failure();
    rewriter.replaceOp(op, adaptor.getValue());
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
      if (isStringCarrier(named.getValue().getType()))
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

struct LowerStringsPass : sec::impl::SecLowerStringsBase<LowerStringsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = &getContext();
    bool any = false;
    module.walk([&](Operation *op) {
      if (isStringOperation(op))
        any = true;
    });
    StringPlan plan = stringPlan(module);
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    converter.addConversion([plan](sec::StringType) -> Type { return plan.descriptor; });
    // A raw pointer is an opaque address (raw_pointers.md § 33).
    converter.addConversion([plan](sec::RawPtrType) -> Type { return plan.pointer; });
    // A Result or union carrying a string payload converts that payload.
    sec::addScalarContainerConversions(converter, context);
    // A named string is the base descriptor; registered after the container
    // conversions so it outranks their named-type rule (layout.md § 18; P23 § 6).
    converter.addConversion([plan](sec::NamedType type) -> std::optional<Type> {
      if (!isStringCarrier(type))
        return std::nullopt;
      return Type(plan.descriptor);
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

    LiteralTable literals(module);
    Helpers helpers(module, plan);
    Shared shared{plan, literals, helpers};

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
    patterns.add<ConstStringLowering, ByteLenLowering, RuneLenLowering, EqualsLowering,
                 CompareLowering, DataPtrLowering, RawPtrToUIntLowering, RawPtrCmpLowering, AsmLowering, RawPtrReadLowering,
                 RawPtrWriteLowering, RawPtrOffsetLowering, RawPtrAddBytesLowering,
                 RawPtrDifferenceLowering, RawPtrFromUIntLowering, StorageAddressLowering,
                 RawPtrNullLowering, RawPtrFieldLowering, RawPtrElementLowering>(converter, context, shared);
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
                           sec::StorageStoreOp::getOperationName()})
      patterns.add<StringTransportLowering>(converter, context, name);
    // The string slot outranks the generic container transport.
    patterns.add<StringStorageDeclareLowering, StringStorageWriteLowering<sec::StorageInitOp>,
                 StringStorageWriteLowering<sec::StorageStoreOp>, StringStorageLoadLowering>(
        converter, context, /*benefit=*/2);
    if (failed(applyPartialConversion(module, target, std::move(patterns))))
      return signalPassFailure();
    foldBridgePairs(module);
    sec::convertLayoutTableTypes(module, converter);
  }
};

} // namespace
