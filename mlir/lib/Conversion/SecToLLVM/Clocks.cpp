// The UTC wall clock behind the core-only _now value.
//
// sec.clock.read_utc has two results, the signed days since 1970-01-01 and
// the nanoseconds since that UTC midnight. Every evaluation is its own call;
// the system clock is an external effect, so LLVM merges or removes none.
// clock_gettime(CLOCK_REALTIME) is POSIX time: 86400 seconds a day, no leap
// second and no time zone. Windows counts the same days in units of 100 ns
// since 1601-01-01.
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

namespace {
constexpr StringLiteral helperName = "__sec_clock_read_utc";

// How a system answers the current time.
struct SystemClock {
  // The C symbol. NetBSD keeps a version in the name of the function with a
  // 64-bit time_t, and so do glibc and musl on a 32-bit Linux that once had a
  // 32-bit one.
  StringRef symbol;
  // The width of the nanoseconds, a C long; the seconds are 64-bit on all.
  unsigned nanosecondBits = 64;
  // The call fills a FILETIME and cannot fail.
  bool fileTime = false;
};

std::optional<SystemClock> systemClock(ModuleOp module) {
  auto fact = [&](StringRef name) {
    auto value = module ? module->getAttrOfType<StringAttr>(name) : StringAttr();
    return value ? value.getValue() : StringRef();
  };
  if (fact("sec.target_profile") != "hosted")
    return std::nullopt;
  StringRef os = fact("sec.target_os"), arch = fact("sec.target_arch");
  bool wide = llvm::is_contained({"amd64", "arm64", "riscv64"}, arch);
  bool arm32 = llvm::is_contained({"armv6", "armv7"}, arch);
  if (!wide && !arm32)
    return std::nullopt;
  if (os == "windows" && wide)
    return SystemClock{"GetSystemTimePreciseAsFileTime", 64, true};
  if (os == "netbsd" && wide)
    return SystemClock{"__clock_gettime50"};
  if (os == "linux" && arm32)
    return SystemClock{"__clock_gettime64", 32};
  if (os == "freebsd" && arm32)
    return SystemClock{"clock_gettime", 32};
  if (wide && llvm::is_contained({"linux", "macos", "freebsd", "openbsd"}, os))
    return SystemClock{"clock_gettime"};
  return std::nullopt;
}
} // namespace

bool sec::hasLoweredWallClock(Operation *operation) {
  return systemClock(operation->getParentOfType<ModuleOp>()).has_value();
}

namespace {

// The helper: seconds and nanoseconds since the epoch, split into whole days
// rounded toward negative infinity and the rest of the day.
func::FuncOp createHelper(ModuleOp module, const SystemClock &system, Type days, Type nanoseconds) {
  Location loc = UnknownLoc::get(module.getContext());
  OpBuilder b(module.getBodyRegion());
  Type i32 = b.getI32Type(), i64 = b.getI64Type();
  auto pointer = LLVM::LLVMPointerType::get(b.getContext());
  auto clock = module.lookupSymbol<LLVM::LLVMFuncOp>(system.symbol);
  if (!clock)
    clock = b.create<LLVM::LLVMFuncOp>(
        loc, system.symbol,
        system.fileTime ? LLVM::LLVMFunctionType::get(LLVM::LLVMVoidType::get(b.getContext()), {pointer})
                        : LLVM::LLVMFunctionType::get(i32, {i32, pointer}));

  auto helper = b.create<func::FuncOp>(loc, helperName, b.getFunctionType({}, {days, nanoseconds}));
  helper.setPrivate();
  Block *entry = helper.addEntryBlock();
  auto constant = [&](Type type, int64_t value) -> Value {
    return b.create<LLVM::ConstantOp>(loc, type, b.getIntegerAttr(type, value));
  };

  b.setInsertionPointToEnd(entry);
  Value seconds, fraction;
  if (system.fileTime) {
    // Two 32-bit halves, the low one first; as one integer the ticks of the
    // days since 1601, which the epoch follows by 134774 days.
    Value slot = b.create<LLVM::AllocaOp>(loc, pointer, i64, constant(i64, 1));
    b.create<LLVM::CallOp>(loc, clock, ValueRange{slot});
    Value ticks = b.create<LLVM::LoadOp>(loc, i64, slot);
    Value perSecond = constant(i64, 10000000);
    Value since1601 = b.create<LLVM::UDivOp>(loc, ticks, perSecond);
    seconds = b.create<LLVM::SubOp>(loc, since1601, constant(i64, 134774LL * 86400));
    fraction = b.create<LLVM::MulOp>(loc, b.create<LLVM::URemOp>(loc, ticks, perSecond), constant(i64, 100));
  } else {
    Block *refused = helper.addBlock(), *read = helper.addBlock();
    // A 32-bit long leaves four bytes of padding behind it.
    Type field = b.getIntegerType(system.nanosecondBits);
    SmallVector<Type> fields{i64, field};
    if (system.nanosecondBits == 32)
      fields.push_back(field);
    Type timespec = LLVM::LLVMStructType::getLiteral(b.getContext(), fields);
    Value slot = b.create<LLVM::AllocaOp>(loc, pointer, timespec, constant(i64, 1), /*alignment=*/8);
    Value status = b.create<LLVM::CallOp>(loc, clock, ValueRange{constant(i32, 0), slot}).getResult();
    Value failed = b.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, status, constant(i32, 0));
    b.create<LLVM::CondBrOp>(loc, failed, refused, read);

    b.setInsertionPointToEnd(refused);
    b.create<LLVM::Trap>(loc);
    b.create<LLVM::UnreachableOp>(loc);

    b.setInsertionPointToEnd(read);
    Value time = b.create<LLVM::LoadOp>(loc, timespec, slot);
    seconds = b.create<LLVM::ExtractValueOp>(loc, time, 0);
    fraction = b.create<LLVM::ExtractValueOp>(loc, time, 1);
    if (system.nanosecondBits < 64)
      fraction = b.create<LLVM::ZExtOp>(loc, i64, fraction);
  }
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
        helper = createHelper(getOperation(), *systemClock(getOperation()), read.getEpochDays().getType(), read.getNanoseconds().getType());
      OpBuilder b(read);
      auto call = b.create<func::CallOp>(read.getLoc(), helper, ValueRange{});
      read.replaceAllUsesWith(call.getResults());
      read.erase();
    }
  }
};
} // namespace
