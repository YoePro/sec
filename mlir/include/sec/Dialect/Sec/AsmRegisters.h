// The registers that a sec.asm contract can name on each target. The compiler
// front end has the same table (internal/platform/assembly/registers.go); this
// one checks its output independently.
//
// Rules: rules/platform/inline_assembly.md — §§ 9, 18-20, 24, 37-41, 73.

#ifndef SEC_DIALECT_SEC_ASM_REGISTERS_H
#define SEC_DIALECT_SEC_ASM_REGISTERS_H

#include "llvm/ADT/StringRef.h"
#include <string>

namespace sec {

struct AsmRegister {
  enum Class {
    Unknown,
    General,      // integers and raw pointers of exactly `bits`
    ScalarFloat,  // one f32 or f64; 128 bits hold either
    MachineState, // clobber only: status, vector and mask registers, memory
  };
  Class kind = Unknown;
  unsigned bits = 0;
  // The same for names of one physical register, such as rax and eax.
  std::string unit;
};

// Whether the target has inline assembly.
bool hasAsmRegisters(llvm::StringRef arch);

AsmRegister resolveAsmRegister(llvm::StringRef arch, llvm::StringRef name);

// Whether two registers share physical storage.
bool asmRegistersOverlap(const AsmRegister &left, const AsmRegister &right);

} // namespace sec

#endif // SEC_DIALECT_SEC_ASM_REGISTERS_H
