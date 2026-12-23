//===- TestHarness.cpp - Static test harness and hosted event transport ---===//
//
// Lowers the explicit test entries of a TestCompilationPlan artifact
// (functions carrying sec.test_entry) into a static harness: a generated
// platform `main` runs every test entry once, in TestId order, and reports
// the logical events of testing.md § 36.1 as fixed 16-byte records
// {kind, TestId, AssertionId, payload} (four little-endian u32) through the
// hosted provider channel, file descriptor 3. Each sec.test.event becomes one
// such record; an equality failure's expected and actual values precede it. Before each test the harness reads one byte from the gate,
// file descriptor 4: end of file stops scheduling further tests (CLI
// fail-fast, testing.md § 29.2) without interrupting a running test; a gate
// that is not open lets every test run. Nothing is derived from symbol names; no heap, registry or
// reflection is used (testing.md §§ 27.3-27.4, 32, 33.3, 35.4, 36).
// In a multi-module test plan each test module instead lowers to a named
// runner of its entries, and main runs the runners in plan order (§ 26.3).
//
// Rules:
//   - rules/tooling/testing.md — §§ 26.3, 27.3-27.4, 32, 33.1-33.4, 35.4, 36
//
//===----------------------------------------------------------------------===//

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/StringSwitch.h"

namespace sec {
#define GEN_PASS_DEF_SECOUTLINETESTEVENTS
#define GEN_PASS_DEF_SECLOWERTESTHARNESS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// Event kinds of the hosted record; internal/testexec decodes the same codes.
enum TestEventCode : int32_t {
  RunStarted = 1,
  TestStarted = 2,
  TestFinished = 3,
  RunFinished = 4,
  SubtestStarted = 5,
  SubtestFinished = 6,
  ExpectFailed = 16,
  RequireFailed = 17,
  Fail = 18,
  Skip = 19,
  Log = 20,
  UnexpectedError = 21,
  // The expected and actual values of an equality failure precede its
  // expect-failed/require-failed record as the low and high 32 bits of
  // their zero-extended 64-bit patterns (testing.md §§ 18.6, 19.1-19.3).
  ExpectedValue = 22,
  ExpectedValueHigh = 23,
  ActualValue = 24,
  ActualValueHigh = 25,
  // The scalar payload of an unexpected union error precedes its record the
  // same way (testing.md § 10.3).
  ErrorPayload = 26,
  ErrorPayloadHigh = 27,
  // A runtime text precedes its record as one length record and the bytes,
  // four per record: the message or subtest name, or the expected and actual
  // values of a string equality failure (testing.md §§ 12-19, 22.3, 36.3).
  MessageText = 28,
  ExpectedText = 30,
  ActualText = 32,
};

constexpr int32_t kEventChannel = 3;
constexpr llvm::StringLiteral kEmitHelper = "sec.test.emit";
constexpr llvm::StringLiteral kTextHelper = "sec.test.text";
// The transported prefix of one text; the length record keeps its full size.
constexpr int64_t kTextLimit = 4096;
constexpr llvm::StringLiteral kGateHelper = "sec.test.gate";
constexpr int32_t kGateChannel = 4;
constexpr llvm::StringLiteral kEventSink = "sec.test_event_sink";

std::optional<int32_t> eventCode(StringRef kind) {
  return llvm::StringSwitch<std::optional<int32_t>>(kind)
      .Case("expect-failed", ExpectFailed)
      .Case("require-failed", RequireFailed)
      .Case("fail", Fail)
      .Case("skip", Skip)
      .Case("log", Log)
      .Case("unexpected-error", UnexpectedError)
      .Case("subtest-started", SubtestStarted)
      .Case("subtest-finished", SubtestFinished)
      .Default(std::nullopt);
}

// OutlineTestEventsPass runs first: each sec.test.event becomes a call of a
// private event-sink declaration whose leading operands are the constant
// kind, TestId and AssertionId. The value operand then follows every type
// conversion like any call argument; the harness pass replaces the calls.
struct OutlineTestEventsPass
    : sec::impl::SecOutlineTestEventsBase<OutlineTestEventsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    SmallVector<sec::TestEventOp> events;
    module.walk([&](sec::TestEventOp event) { events.push_back(event); });
    MLIRContext *context = module.getContext();
    Type i32 = IntegerType::get(context, 32);
    unsigned next = 0;
    llvm::DenseMap<Type, func::FuncOp> sinks; // by sink function type
    for (sec::TestEventOp event : events) {
      auto function = event->getParentOfType<func::FuncOp>();
      // A subtest body reports under its root test's TestId.
      IntegerAttr testId;
      if (auto entry = function->getAttrOfType<DictionaryAttr>("sec.test_entry"))
        testId = entry.getAs<IntegerAttr>("id");
      else if (auto subtest = function->getAttrOfType<DictionaryAttr>("sec.subtest"))
        testId = subtest.getAs<IntegerAttr>("test");
      std::optional<int32_t> code = eventCode(event.getKind());
      if (!testId || !code) {
        event.emitError("test event outside a test entry or with an unknown kind");
        return signalPassFailure();
      }
      SmallVector<Type> inputs{i32, i32, i32};
      inputs.append(event.getValue().getTypes().begin(), event.getValue().getTypes().end());
      func::FuncOp &sink = sinks[FunctionType::get(context, inputs, {})];
      if (!sink) {
        OpBuilder builder = OpBuilder::atBlockEnd(module.getBody());
        sink = builder.create<func::FuncOp>(
            module.getLoc(), ("sec.test.event." + llvm::Twine(next++)).str(),
            FunctionType::get(context, inputs, {}));
        sink.setPrivate();
        sink->setAttr(kEventSink, UnitAttr::get(context));
      }
      OpBuilder builder(event);
      auto constant = [&](int64_t value) -> Value {
        return builder.create<arith::ConstantOp>(event.getLoc(), i32, builder.getI32IntegerAttr(value));
      };
      SmallVector<Value> operands{constant(*code), constant(testId.getInt()),
                                  constant(event.getAssertion())};
      operands.append(event.getValue().begin(), event.getValue().end());
      builder.create<func::CallOp>(event.getLoc(), sink, operands);
      event.erase();
    }
  }
};

struct LowerTestHarnessPass
    : sec::impl::SecLowerTestHarnessBase<LowerTestHarnessPass> {
  using SecLowerTestHarnessBase::SecLowerTestHarnessBase;
  ModuleOp module;

  // emitHelper is the internal record writer: it builds the record in its own
  // stack slot and writes it to the provider channel (no heap).
  LLVM::LLVMFuncOp emitHelper(OpBuilder &builder, Location location) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(kEmitHelper))
      return existing;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    Type i32 = IntegerType::get(context, 32);
    Type i64 = IntegerType::get(context, 64);
    auto write = module.lookupSymbol<LLVM::LLVMFuncOp>("write");
    if (!write)
      write = builder.create<LLVM::LLVMFuncOp>(
          location, "write", LLVM::LLVMFunctionType::get(i64, {i32, pointer, i64}));
    auto helper = builder.create<LLVM::LLVMFuncOp>(
        location, kEmitHelper,
        LLVM::LLVMFunctionType::get(LLVM::LLVMVoidType::get(context),
                                    {i32, i32, i32, i32}),
        LLVM::Linkage::Internal);
    Block *entry = helper.addEntryBlock(builder);
    builder.setInsertionPointToStart(entry);
    Type record = LLVM::LLVMArrayType::get(i32, 4);
    Value one = builder.create<LLVM::ConstantOp>(location, i64, 1);
    Value slot = builder.create<LLVM::AllocaOp>(location, pointer, record, one);
    for (unsigned field = 0; field < 4; ++field) {
      Value index = builder.create<LLVM::ConstantOp>(location, i64, field);
      Value address = builder.create<LLVM::GEPOp>(location, pointer, i32, slot,
                                                  ValueRange{index});
      builder.create<LLVM::StoreOp>(location, entry->getArgument(field), address);
    }
    Value channel = builder.create<LLVM::ConstantOp>(location, i32, kEventChannel);
    Value size = builder.create<LLVM::ConstantOp>(location, i64, 16);
    builder.create<LLVM::CallOp>(location, write, ValueRange{channel, slot, size});
    builder.create<LLVM::ReturnOp>(location, ValueRange{});
    return helper;
  }

  // textHelper writes one text: a record with its byte length, then its first
  // kTextLimit bytes in records of the next code, four bytes each and zero
  // padded, in memory order. It uses one stack slot and no heap (§ 36.4).
  LLVM::LLVMFuncOp textHelper(OpBuilder &builder, Location location) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(kTextHelper))
      return existing;
    LLVM::LLVMFuncOp emit = emitHelper(builder, location);
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    Type i8 = builder.getI8Type(), i32 = builder.getI32Type(), i64 = builder.getI64Type();
    auto helper = builder.create<LLVM::LLVMFuncOp>(
        location, kTextHelper,
        LLVM::LLVMFunctionType::get(LLVM::LLVMVoidType::get(context),
                                    {i32, i32, i32, pointer, i64}),
        LLVM::Linkage::Internal);
    Block *entry = helper.addEntryBlock(builder);
    Region &body = helper.getBody();
    Block *condition = builder.createBlock(&body, body.end(), {i64}, {location});
    Block *chunk = builder.createBlock(&body, body.end());
    Block *done = builder.createBlock(&body, body.end());
    Value kind = entry->getArgument(0), test = entry->getArgument(1), assertion = entry->getArgument(2);
    Value data = entry->getArgument(3), length = entry->getArgument(4);
    builder.setInsertionPointToStart(entry);
    auto wide = [&](int64_t value) -> Value {
      return builder.create<LLVM::ConstantOp>(location, i64, value);
    };
    Value slot = builder.create<LLVM::AllocaOp>(location, pointer, i32, wide(1));
    Value reported = builder.create<LLVM::TruncOp>(
        location, i32, builder.create<LLVM::UMinOp>(location, length, wide(0xffffffffll)));
    builder.create<LLVM::CallOp>(location, emit, ValueRange{kind, test, assertion, reported});
    Value limit = builder.create<LLVM::UMinOp>(location, length, wide(kTextLimit));
    Value bytes = builder.create<LLVM::AddOp>(
        location, kind, builder.create<LLVM::ConstantOp>(location, i32, 1));
    builder.create<LLVM::BrOp>(location, ValueRange{wide(0)}, condition);
    builder.setInsertionPointToStart(condition);
    Value offset = condition->getArgument(0);
    Value more = builder.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::ult, offset, limit);
    builder.create<LLVM::CondBrOp>(location, more, chunk, done);
    builder.setInsertionPointToStart(chunk);
    builder.create<LLVM::StoreOp>(location, builder.create<LLVM::ConstantOp>(location, i32, 0), slot);
    Value size = builder.create<LLVM::UMinOp>(
        location, builder.create<LLVM::SubOp>(location, limit, offset), wide(4));
    Value source = builder.create<LLVM::GEPOp>(location, pointer, i8, data, ValueRange{offset});
    builder.create<LLVM::MemcpyOp>(location, slot, source, size, /*isVolatile=*/false);
    Value word = builder.create<LLVM::LoadOp>(location, i32, slot);
    builder.create<LLVM::CallOp>(location, emit, ValueRange{bytes, test, assertion, word});
    builder.create<LLVM::BrOp>(
        location, ValueRange{builder.create<LLVM::AddOp>(location, offset, wide(4))}, condition);
    builder.setInsertionPointToStart(done);
    builder.create<LLVM::ReturnOp>(location, ValueRange{});
    return helper;
  }

  // emitText reports one string operand; sec-lower-strings runs later and
  // gives the bridged value its {data, byte length} descriptor.
  void emitText(OpBuilder &builder, Location location, Value test, Value assertion, Value text, int32_t kind) {
    MLIRContext *context = module.getContext();
    Type pointer = LLVM::LLVMPointerType::get(context);
    Type i32 = builder.getI32Type(), i64 = builder.getI64Type();
    unsigned width = DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue();
    Type count = builder.getIntegerType(width);
    Type descriptor = LLVM::LLVMStructType::getLiteral(context, {pointer, count});
    Value value = builder.create<UnrealizedConversionCastOp>(location, descriptor, text).getResult(0);
    Value data = builder.create<LLVM::ExtractValueOp>(location, value, 0);
    Value length = builder.create<LLVM::ExtractValueOp>(location, value, 1);
    if (width < 64)
      length = builder.create<LLVM::ZExtOp>(location, i64, length);
    Value code = builder.create<LLVM::ConstantOp>(location, i32, kind);
    builder.create<LLVM::CallOp>(location, textHelper(builder, location),
                                 ValueRange{code, test, assertion, data, length});
  }

  LLVM::LLVMFuncOp readDeclaration(OpBuilder &builder, Location location) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>("read"))
      return existing;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    MLIRContext *context = module.getContext();
    Type i64 = IntegerType::get(context, 64);
    return builder.create<LLVM::LLVMFuncOp>(
        location, "read",
        LLVM::LLVMFunctionType::get(i64, {IntegerType::get(context, 32),
                                          LLVM::LLVMPointerType::get(context), i64}));
  }

  // gateHelper reads one byte from the gate channel and continues unless the
  // gate reached end of file (read returned 0); an unopened gate (-1) or a
  // byte lets the next test start.
  LLVM::LLVMFuncOp gateHelper(OpBuilder &builder, Location location) {
    if (auto existing = module.lookupSymbol<LLVM::LLVMFuncOp>(kGateHelper))
      return existing;
    LLVM::LLVMFuncOp read = readDeclaration(builder, location);
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToEnd(module.getBody());
    MLIRContext *context = module.getContext();
    Type i1 = IntegerType::get(context, 1);
    Type i8 = IntegerType::get(context, 8);
    Type i32 = IntegerType::get(context, 32);
    Type i64 = IntegerType::get(context, 64);
    Type pointer = LLVM::LLVMPointerType::get(context);
    auto helper = builder.create<LLVM::LLVMFuncOp>(
        location, kGateHelper, LLVM::LLVMFunctionType::get(i1, {}),
        LLVM::Linkage::Internal);
    Block *entry = helper.addEntryBlock(builder);
    builder.setInsertionPointToStart(entry);
    Value one = builder.create<LLVM::ConstantOp>(location, i64, 1);
    Value slot = builder.create<LLVM::AllocaOp>(location, pointer, i8, one);
    Value channel = builder.create<LLVM::ConstantOp>(location, i32, kGateChannel);
    Value count = builder.create<LLVM::CallOp>(location, read, ValueRange{channel, slot, one}).getResult();
    Value zero = builder.create<LLVM::ConstantOp>(location, i64, 0);
    Value open = builder.create<LLVM::ICmpOp>(location, LLVM::ICmpPredicate::ne, count, zero);
    builder.create<LLVM::ReturnOp>(location, open);
    return helper;
  }

  void emitRecord(OpBuilder &builder, Location location, Value kind,
                  Value test, Value assertion, Value payload) {
    if (!payload)
      payload = builder.create<LLVM::ConstantOp>(location, builder.getI32Type(), 0);
    builder.create<LLVM::CallOp>(location, emitHelper(builder, location),
                                 ValueRange{kind, test, assertion, payload});
  }

  void emitRecord(OpBuilder &builder, Location location, int32_t kind,
                  int64_t test, int64_t assertion, Value payload) {
    Type i32 = builder.getI32Type();
    auto constant = [&](int64_t value) -> Value {
      return builder.create<LLVM::ConstantOp>(location, i32, value);
    };
    emitRecord(builder, location, constant(kind), constant(test), constant(assertion), payload);
  }

  // payloadOf widens an integer event operand (an integer-represented error
  // identity or an outcome) to the record's u32 payload; other values report 0.
  static Value payloadOf(OpBuilder &builder, Location location, Value value) {
    auto integer = value ? dyn_cast<IntegerType>(value.getType()) : IntegerType();
    if (!integer)
      return Value();
    Type i32 = builder.getI32Type();
    if (integer.getWidth() < 32)
      return builder.create<arith::ExtUIOp>(location, i32, value);
    if (integer.getWidth() > 32)
      return builder.create<arith::TruncIOp>(location, i32, value);
    return value;
  }

  // valueBits returns the zero-extended 64-bit pattern of a scalar event
  // operand: an integer widens, a float is reinterpreted as its bits first.
  static Value valueBits(OpBuilder &builder, Location location, Value value) {
    Type i64 = builder.getI64Type();
    if (auto floating = dyn_cast<mlir::FloatType>(value.getType()))
      value = builder.create<arith::BitcastOp>(
          location, builder.getIntegerType(floating.getWidth()), value);
    auto integer = dyn_cast<IntegerType>(value.getType());
    if (!integer || integer.getWidth() > 64)
      return Value();
    if (integer.getWidth() < 64)
      value = builder.create<arith::ExtUIOp>(location, i64, value);
    return value;
  }

  // emitValueRecords reports one equality value as its low and high halves.
  void emitValueRecords(OpBuilder &builder, Location location, Value test,
                        Value assertion, Value value, int32_t low, int32_t high) {
    Type i32 = builder.getI32Type();
    Value bits = valueBits(builder, location, value);
    if (!bits)
      return;
    Value lowHalf = builder.create<arith::TruncIOp>(location, i32, bits);
    Value shift = builder.create<arith::ConstantOp>(location, builder.getI64Type(),
                                                    builder.getI64IntegerAttr(32));
    Value highHalf = builder.create<arith::TruncIOp>(
        location, i32, builder.create<arith::ShRUIOp>(location, bits, shift));
    auto code = [&](int32_t kind) -> Value {
      return builder.create<LLVM::ConstantOp>(location, i32, kind);
    };
    emitRecord(builder, location, code(low), test, assertion, lowHalf);
    emitRecord(builder, location, code(high), test, assertion, highHalf);
  }

  void runOnOperation() override {
    module = getOperation();
    OpBuilder builder(module.getContext());
    SmallVector<std::pair<int64_t, func::FuncOp>> entries;
    bool failed = false;
    module.walk([&](func::FuncOp function) {
      auto entry = function->getAttrOfType<DictionaryAttr>("sec.test_entry");
      if (!entry)
        return;
      // A test entry is an entry root that creates its own allocation
      // context (P19 § 60): the harness calls it without inputs.
      if (function.getFunctionType().getNumInputs() != 0) {
        function.emitError("a test entry takes no inputs; an entry root creates "
                           "its own allocation context");
        failed = true;
        return;
      }
      entries.push_back({entry.getAs<IntegerAttr>("id").getInt(), function});
    });
    if (failed)
      return signalPassFailure();

    if (!module.getOps<sec::TestEventOp>().empty()) {
      module.emitError("sec.test.event must be outlined by sec-outline-test-events first");
      return signalPassFailure();
    }
    SmallVector<func::CallOp> calls;
    SmallVector<func::FuncOp> sinks;
    module.walk([&](func::FuncOp function) {
      if (function->hasAttr(kEventSink))
        sinks.push_back(function);
    });
    module.walk([&](func::CallOp call) {
      auto callee = module.lookupSymbol<func::FuncOp>(call.getCallee());
      if (callee && callee->hasAttr(kEventSink))
        calls.push_back(call);
    });
    for (func::CallOp call : calls) {
      builder.setInsertionPoint(call);
      Value payload;
      auto code = call.getOperand(0).getDefiningOp<arith::ConstantOp>();
      bool unexpected = code && cast<IntegerAttr>(code.getValue()).getInt() == UnexpectedError;
      SmallVector<Value> texts;
      for (Value operand : call.getOperands().drop_front(3))
        if (isa<sec::StringType>(operand.getType()))
          texts.push_back(operand);
      if (!texts.empty()) {
        Value test = call.getOperand(1), assertion = call.getOperand(2);
        if (call.getNumOperands() >= 5 && !isa<sec::StringType>(call.getOperand(3).getType())) {
          emitValueRecords(builder, call.getLoc(), test, assertion, call.getOperand(3), ExpectedValue, ExpectedValueHigh);
          emitValueRecords(builder, call.getLoc(), test, assertion, call.getOperand(4), ActualValue, ActualValueHigh);
        }
        if (texts.size() >= 2) {
          emitText(builder, call.getLoc(), test, assertion, texts[0], ExpectedText);
          emitText(builder, call.getLoc(), test, assertion, texts[1], ActualText);
        }
        if (texts.size() % 2 == 1)
          emitText(builder, call.getLoc(), test, assertion, texts.back(), MessageText);
        emitRecord(builder, call.getLoc(), call.getOperand(0), test, assertion, Value());
        call.erase();
        continue;
      }
      if (call.getNumOperands() == 4 || unexpected)
        payload = payloadOf(builder, call.getLoc(), call.getOperand(3));
      if (call.getNumOperands() == 5 && unexpected) {
        emitValueRecords(builder, call.getLoc(), call.getOperand(1), call.getOperand(2),
                         call.getOperand(4), ErrorPayload, ErrorPayloadHigh);
      } else if (call.getNumOperands() == 5) {
        emitValueRecords(builder, call.getLoc(), call.getOperand(1), call.getOperand(2),
                         call.getOperand(3), ExpectedValue, ExpectedValueHigh);
        emitValueRecords(builder, call.getLoc(), call.getOperand(1), call.getOperand(2),
                         call.getOperand(4), ActualValue, ActualValueHigh);
      }
      emitRecord(builder, call.getLoc(), call.getOperand(0), call.getOperand(1),
                 call.getOperand(2), payload);
      call.erase();
    }
    for (func::FuncOp sink : sinks)
      sink.erase();

    llvm::sort(entries, [](auto &left, auto &right) { return left.first < right.first; });
    Location location = module.getLoc();
    MLIRContext *context = module.getContext();
    Type i1 = IntegerType::get(context, 1);
    Type i32 = IntegerType::get(context, 32);
    builder.setInsertionPointToEnd(module.getBody());
    // A runner of a multi-module plan runs its entries and reports whether
    // the gate let all of them start; only main brackets the run.
    StringRef symbol = runner.empty() ? StringRef("main") : StringRef(runner);
    if (SymbolTable::lookupSymbolIn(module, symbol)) {
      module.emitError() << "the harness symbol '" << symbol << "' is already defined";
      return signalPassFailure();
    }
    SmallVector<StringRef> external;
    if (!runner.empty() && !runners.empty()) {
      module.emitError("a test runner does not call other runners");
      return signalPassFailure();
    }
    StringRef(runners).split(external, ',', -1, false);
    auto harness = builder.create<func::FuncOp>(
        location, symbol, FunctionType::get(context, {}, {runner.empty() ? i32 : i1}));
    builder.setInsertionPointToStart(harness.addEntryBlock());
    Value count;
    if (runner.empty()) {
      int64_t total = testCount < 0 ? int64_t(entries.size()) : int64_t(testCount);
      count = builder.create<LLVM::ConstantOp>(location, i32, total);
      emitRecord(builder, location, RunStarted, 0, 0, count);
    }
    // The run's status is decided by the host from the events (testing.md
    // § 30); the harness itself completes normally, also when the gate stops
    // scheduling (no RunFinished then).
    Block *stopped = new Block();
    LLVM::LLVMFuncOp gate = gateHelper(builder, location);
    for (auto &[id, function] : entries) {
      Location at = function.getLoc();
      Value open = builder.create<LLVM::CallOp>(at, gate, ValueRange{}).getResult();
      Block *run = new Block();
      harness.getBody().push_back(run);
      builder.create<cf::CondBranchOp>(at, open, run, stopped);
      builder.setInsertionPointToStart(run);
      emitRecord(builder, at, TestStarted, id, 0, Value());
      Value outcome = builder.create<func::CallOp>(at, function, ValueRange{}).getResult(0);
      emitRecord(builder, at, TestFinished, id, 0, payloadOf(builder, at, outcome));
    }
    for (StringRef name : external) {
      func::FuncOp callee = module.lookupSymbol<func::FuncOp>(name);
      if (!callee) {
        OpBuilder::InsertionGuard guard(builder);
        builder.setInsertionPointToEnd(module.getBody());
        callee = builder.create<func::FuncOp>(location, name, FunctionType::get(context, {}, {i1}));
        callee.setPrivate();
      }
      Value continued = builder.create<func::CallOp>(location, callee, ValueRange{}).getResult(0);
      Block *next = new Block();
      harness.getBody().push_back(next);
      builder.create<cf::CondBranchOp>(location, continued, next, stopped);
      builder.setInsertionPointToStart(next);
    }
    if (runner.empty()) {
      emitRecord(builder, location, RunFinished, 0, 0, count);
      harness.getBody().push_back(stopped);
      builder.create<cf::BranchOp>(location, stopped);
      builder.setInsertionPointToStart(stopped);
      Value zero = builder.create<arith::ConstantOp>(location, i32, builder.getI32IntegerAttr(0));
      builder.create<func::ReturnOp>(location, zero);
      return;
    }
    Value all = builder.create<arith::ConstantOp>(location, i1, builder.getBoolAttr(true));
    builder.create<func::ReturnOp>(location, all);
    harness.getBody().push_back(stopped);
    builder.setInsertionPointToStart(stopped);
    Value none = builder.create<arith::ConstantOp>(location, i1, builder.getBoolAttr(false));
    builder.create<func::ReturnOp>(location, none);
  }
};

} // namespace
