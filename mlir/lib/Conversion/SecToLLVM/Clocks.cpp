// The UTC wall clock behind the core-only _now value.
//
// sec.clock.read_utc has two results, the signed days since 1970-01-01 and
// the nanoseconds since that UTC midnight. Every evaluation is its own call;
// the system clock is an external effect, so LLVM merges or removes none.
// clock_gettime(CLOCK_REALTIME) is POSIX time: 86400 seconds a day, no leap
// second and no time zone.
//
// Rules:
//   - rules/types/temporal.md — §§ 2, 3
//   - rules/platform/platform_model.md — §§ 14.1, 15
//   - rules/compiler/compiler_known_members.md — §§ 17, 19

#include "Clocks.h"
#include "sec/Conversion/SecToLLVM/Passes.h"

#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecOps.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERCLOCK
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

bool sec::hasLoweredWallClock(Operation *operation) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto is = [&](StringRef name, ArrayRef<StringRef> values) {
    auto fact = module ? module->getAttrOfType<StringAttr>(name) : StringAttr();
    return fact && llvm::is_contained(values, fact.getValue());
  };
  // The systems where CLOCK_REALTIME is 0 and a timespec two 64-bit fields. A
  // 32-bit time_t depends on the C library, and NetBSD versions the symbol.
  return is("sec.target_os", {"linux", "macos", "freebsd", "openbsd"}) && is("sec.target_profile", {"hosted"}) &&
         is("sec.target_arch", {"amd64", "arm64", "riscv64"});
}

namespace {
constexpr StringLiteral helperName = "__sec_clock_read_utc";

// The helper: seconds and nanoseconds since the epoch, split into whole days
// rounded toward negative infinity and the rest of the day.
func::FuncOp createHelper(ModuleOp module, Type days, Type nanoseconds) {
  Location loc = UnknownLoc::get(module.getContext());
  OpBuilder b(module.getBodyRegion());
  Type i32 = b.getI32Type(), i64 = b.getI64Type();
  auto pointer = LLVM::LLVMPointerType::get(b.getContext());
  auto clock = module.lookupSymbol<LLVM::LLVMFuncOp>("clock_gettime");
  if (!clock)
    clock = b.create<LLVM::LLVMFuncOp>(loc, "clock_gettime", LLVM::LLVMFunctionType::get(i32, {i32, pointer}));

  auto helper = b.create<func::FuncOp>(loc, helperName, b.getFunctionType({}, {days, nanoseconds}));
  helper.setPrivate();
  Block *entry = helper.addEntryBlock();
  Block *refused = helper.addBlock(), *read = helper.addBlock();
  auto constant = [&](Type type, int64_t value) -> Value {
    return b.create<LLVM::ConstantOp>(loc, type, b.getIntegerAttr(type, value));
  };

  b.setInsertionPointToEnd(entry);
  Type timespec = LLVM::LLVMStructType::getLiteral(b.getContext(), {i64, i64});
  Value slot = b.create<LLVM::AllocaOp>(loc, pointer, timespec, constant(i64, 1));
  Value status = b.create<LLVM::CallOp>(loc, clock, ValueRange{constant(i32, 0), slot}).getResult();
  Value failed = b.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, status, constant(i32, 0));
  b.create<LLVM::CondBrOp>(loc, failed, refused, read);

  b.setInsertionPointToEnd(refused);
  b.create<LLVM::Trap>(loc);
  b.create<LLVM::UnreachableOp>(loc);

  b.setInsertionPointToEnd(read);
  Value time = b.create<LLVM::LoadOp>(loc, timespec, slot);
  Value seconds = b.create<LLVM::ExtractValueOp>(loc, time, 0);
  Value fraction = b.create<LLVM::ExtractValueOp>(loc, time, 1);
  Value perDay = constant(i64, 86400), zero = constant(i64, 0);
  Value rest = b.create<LLVM::SRemOp>(loc, seconds, perDay);
  Value before = b.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::slt, rest, zero);
  Value shift = b.create<LLVM::SelectOp>(loc, before, perDay, zero);
  Value second = b.create<LLVM::AddOp>(loc, rest, shift);
  Value midnight = b.create<LLVM::SubOp>(loc, seconds, second);
  Value day = b.create<LLVM::TruncOp>(loc, i32, b.create<LLVM::SDivOp>(loc, midnight, perDay));
  Value scaled = b.create<LLVM::MulOp>(loc, second, constant(i64, 1000000000));
  Value nanos = b.create<LLVM::AddOp>(loc, scaled, fraction);
  // The results keep the operation's Sec types; the integer lowering later
  // makes both sides of these casts the same type.
  auto typed = [&](Type type, Value value) {
    return b.create<UnrealizedConversionCastOp>(loc, type, value).getResult(0);
  };
  b.create<func::ReturnOp>(loc, ValueRange{typed(days, day), typed(nanoseconds, nanos)});
  return helper;
}

struct LowerClockPass : sec::impl::SecLowerClockBase<LowerClockPass> {
  void runOnOperation() override {
    SmallVector<sec::ClockReadUTCOp> reads;
    getOperation().walk([&](sec::ClockReadUTCOp read) { reads.push_back(read); });
    func::FuncOp helper;
    for (sec::ClockReadUTCOp read : reads) {
      if (!sec::hasLoweredWallClock(read)) {
        read.emitError("[unsupported-lowering] the selected target's UTC wall clock has no lowering yet");
        return signalPassFailure();
      }
      if (!helper)
        helper = createHelper(getOperation(), read.getEpochDays().getType(), read.getNanoseconds().getType());
      OpBuilder b(read);
      auto call = b.create<func::CallOp>(read.getLoc(), helper, ValueRange{});
      read.replaceAllUsesWith(call.getResults());
      read.erase();
    }
  }
};
} // namespace
