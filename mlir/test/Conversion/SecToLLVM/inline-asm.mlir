// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/inline_assembly.md §§ 10, 15, 18, 29-30, 37-40, 42:
// sec.asm lowers to one side-effecting AT&T llvm.inline_asm whose
// constraints come only from the Sec contract (no default clobbers), a
// RawPtr operand stays a pointer, a literal $ is escaped, several outputs
// come back through one struct, and an asm without outputs is kept.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @syscall
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "syscall", "={rax},{rax},{rdi},{rsi},{rdx},~{rcx},~{r11},~{memory}" %{{.*}}, %{{.*}}, %{{.*}}, %{{.*}} : (i64, i64, !llvm.ptr, i64) -> i64
// CHECK-LABEL: llvm.func hidden @pair
// CHECK: %[[PAIR:.*]] = llvm.inline_asm has_side_effects asm_dialect = att "movl $$7, %eax; movl $$9, %edx", "={eax},={edx}"{{ +}}: () -> !llvm.struct<(i32, i32)>
// CHECK: llvm.extractvalue %[[PAIR]][0]
// CHECK: llvm.extractvalue %[[PAIR]][1]
// CHECK-LABEL: llvm.func hidden @pause
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "pause", ""{{ +}}: () -> ()
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @syscall(%n: ui64, %fd: ui64, %p: !sec.raw_ptr<ui8>, %len: ui64) -> si64 attributes {sec.function_id = "main::syscall(uint64,uint64,RawPtr[byte],uint64)", sec.source_name = "syscall", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["n", "fd", "p", "len"]} {
    %0 = "sec.asm"(%n, %fd, %p, %len) {text = "syscall", inputs = ["rax", "rdi", "rsi", "rdx"], outputs = ["rax"], clobbers = ["rcx", "r11", "memory"]} : (ui64, ui64, !sec.raw_ptr<ui8>, ui64) -> si64
    return %0 : si64
  }
  func.func @pair() -> ui32 attributes {sec.function_id = "main::pair()", sec.source_name = "pair", sec.extern = false, sec.unsafe = true, sec.parameter_names = []} {
    %0, %1 = "sec.asm"() {text = "movl $7, %eax; movl $9, %edx", inputs = [], outputs = ["eax", "edx"], clobbers = []} : () -> (ui32, ui32)
    %2 = "sec.int.bitwise"(%0, %1) {kind = "xor"} : (ui32, ui32) -> ui32
    return %2 : ui32
  }
  func.func @pause() attributes {sec.function_id = "main::pause()", sec.source_name = "pause", sec.extern = false, sec.unsafe = true, sec.parameter_names = []} {
    "sec.asm"() {text = "pause", inputs = [], outputs = [], clobbers = []} : () -> ()
    return
  }
}
