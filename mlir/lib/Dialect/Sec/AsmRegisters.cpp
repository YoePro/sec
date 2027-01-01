// Rules: rules/platform/inline_assembly.md — §§ 9, 18-20, 24, 37-41, 73.

#include "sec/Dialect/Sec/AsmRegisters.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/StringExtras.h"

using llvm::StringRef;
using namespace sec;

namespace {

// The canonical number after a prefix, such as 12 in xmm12, or -1.
int numbered(StringRef name, StringRef prefix, int count) {
  int number = -1;
  if (!name.consume_front(prefix) || name.getAsInteger(10, number) || number < 0 || number >= count ||
      llvm::Twine(number).str() != name)
    return -1;
  return number;
}

AsmRegister general(const llvm::Twine &unit, unsigned bits) { return {AsmRegister::General, bits, unit.str()}; }
AsmRegister scalarFloat(const llvm::Twine &unit, unsigned bits) { return {AsmRegister::ScalarFloat, bits, unit.str()}; }
AsmRegister state(const llvm::Twine &unit) { return {AsmRegister::MachineState, 0, unit.str()}; }

AsmRegister amd64Register(StringRef name) {
  if (llvm::is_contained({"mxcsr", "fpsr", "dirflag"}, name))
    return state(name);
  for (StringRef unit : {"ax", "bx", "cx", "dx", "si", "di", "bp"}) {
    std::string low = unit.ends_with("x") ? (unit.take_front() + "l").str() : (unit + "l").str();
    if (name == ("r" + unit).str()) return general("r" + unit, 64);
    if (name == ("e" + unit).str()) return general("r" + unit, 32);
    if (name == unit) return general("r" + unit, 16);
    if (name == low) return general("r" + unit, 8);
  }
  for (auto [suffix, bits] : {std::pair<StringRef, unsigned>{"", 64}, {"d", 32}, {"w", 16}, {"b", 8}}) {
    StringRef stem = name;
    if (int number = stem.consume_back(suffix) ? numbered(stem, "r", 16) : -1; number >= 8)
      return general("r" + llvm::Twine(number), bits);
  }
  if (int number = numbered(name, "xmm", 16); number >= 0)
    return scalarFloat("xmm" + llvm::Twine(number), 128);
  for (StringRef prefix : {"xmm", "ymm", "zmm"})
    if (int number = numbered(name, prefix, 32); number >= 0)
      return state("xmm" + llvm::Twine(number));
  return numbered(name, "k", 8) >= 0 ? state(name) : AsmRegister{};
}

AsmRegister arm64Register(StringRef name) {
  if (name == "lr")
    return general("x30", 64);
  if (name == "fpsr")
    return state(name);
  for (auto [prefix, bits] : {std::pair<StringRef, unsigned>{"x", 64}, {"w", 32}})
    if (int number = numbered(name, prefix, 31); number >= 0 && number != 29)
      return general("x" + llvm::Twine(number), bits);
  for (auto [prefix, bits] : {std::pair<StringRef, unsigned>{"d", 64}, {"s", 32}})
    if (int number = numbered(name, prefix, 32); number >= 0)
      return scalarFloat("v" + llvm::Twine(number), bits);
  for (StringRef prefix : {"v", "q"})
    if (int number = numbered(name, prefix, 32); number >= 0)
      return state("v" + llvm::Twine(number));
  return {};
}

AsmRegister armRegister(StringRef arch, StringRef name) {
  if (name == "fpscr")
    return state(name);
  int number = name == "ip" ? 12 : name == "lr" ? 14 : numbered(name, "r", 15);
  int frame = arch.starts_with("cortex-m") ? 7 : 11;
  if (number >= 0)
    return number == 13 || number == frame ? AsmRegister{} : general("r" + llvm::Twine(number), 32);
  if (arch == "cortex-m0" || arch == "cortex-m3")
    return {};
  if (numbered(name, "s", 32) >= 0)
    return scalarFloat(name, 32);
  if (numbered(name, "d", 16) >= 0 && arch != "cortex-m4")
    return scalarFloat(name, 64);
  return {};
}

AsmRegister riscvRegister(StringRef arch, StringRef name) {
  int number = numbered(name, "x", 32);
  if (int index = numbered(name, "a", 8); index >= 0) number = 10 + index;
  if (int index = numbered(name, "t", 7); index >= 0) number = index < 3 ? 5 + index : 25 + index;
  if (int index = numbered(name, "s", 12); index >= 0) number = index < 2 ? 8 + index : 16 + index;
  if (name == "ra") number = 1;
  // Zero, stack, global, thread and frame pointer are never operands.
  if (number < 0 || number == 0 || (number >= 2 && number <= 4) || number == 8)
    return {};
  return general("x" + llvm::Twine(number), arch == "riscv32" ? 32 : 64);
}

} // namespace

bool sec::hasAsmRegisters(StringRef arch) {
  return arch == "amd64" || arch == "arm64" || arch.starts_with("armv") || arch.starts_with("cortex-m") ||
         arch.starts_with("riscv");
}

AsmRegister sec::resolveAsmRegister(StringRef arch, StringRef name) {
  if (!hasAsmRegisters(arch))
    return {};
  if (name == "memory" || (name == "flags" && !arch.starts_with("riscv")))
    return state(name);
  if (arch == "amd64")
    return amd64Register(name);
  if (arch == "arm64")
    return arm64Register(name);
  return arch.starts_with("riscv") ? riscvRegister(arch, name) : armRegister(arch, name);
}

bool sec::isAsmOperandClass(StringRef name) { return name == "reg" || name == "mem" || name == "addr"; }

llvm::SmallVector<unsigned, 4> sec::asmRegisterWidths(StringRef arch, bool floating) {
  if (!hasAsmRegisters(arch))
    return {};
  if (floating) {
    if (arch == "cortex-m0" || arch == "cortex-m3" || arch.starts_with("riscv"))
      return {};
    return arch == "cortex-m4" ? llvm::SmallVector<unsigned, 4>{32} : llvm::SmallVector<unsigned, 4>{32, 64};
  }
  if (arch == "amd64")
    return {8, 16, 32, 64};
  if (arch == "arm64")
    return {32, 64};
  return {arch.starts_with("riscv") && arch != "riscv32" ? 64u : 32u};
}

bool sec::asmRegistersOverlap(const AsmRegister &left, const AsmRegister &right) {
  if (left.unit == right.unit)
    return true;
  // On ARM d1 is the pair s2 and s3.
  StringRef pair = left.unit, single = right.unit;
  if (!pair.starts_with("d"))
    std::swap(pair, single);
  int number = numbered(pair, "d", 16), half = numbered(single, "s", 32);
  return number >= 0 && half >= 0 && half / 2 == number;
}
