// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/inline_assembly.md §§ 9, 18, 35, 37-40, 66, 71, 81-82:
// registers belong to the module's target, status flags keep one Sec name, an
// input that is also a clobber becomes an unread output, a clobber that is an
// output is not repeated, .L labels are unique in each copy, and a call on
// amd64 gets an aligned stack.

// CHECK: %[[R:.*]] = llvm.inline_asm has_side_effects asm_dialect = att "nop", "={rax},={ecx},{rax},{ecx},~{flags},~{memory}" %{{.*}}, %{{.*}} : (i64, i32) -> !llvm.struct<(i64, i32)>
// CHECK: llvm.extractvalue %[[R]][0]
// CHECK-NOT: llvm.extractvalue
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "nop", "={ecx},{ecx}" %{{.*}} : (i32) -> i32
// CHECK: llvm.inline_asm has_side_effects is_align_stack asm_dialect = att "call *%rax", ""
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "jmp .Lend${:uid}; .long $$1; .Lend${:uid}:", ""
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) -> ui64 attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    %0 = "sec.asm"(%a, %b) {text = "nop", inputs = ["rax", "ecx"], outputs = ["rax"], clobbers = ["rcx", "rax", "flags", "memory"]} : (ui64, ui32) -> ui64
    "sec.asm"(%b) {text = "nop", inputs = ["ecx"], outputs = [], clobbers = ["ecx"]} : (ui32) -> ()
    "sec.asm"() {text = "call *%rax", inputs = [], outputs = [], clobbers = []} : () -> ()
    "sec.asm"() {text = "jmp .Lend; .long $1; .Lend:", inputs = [], outputs = [], clobbers = []} : () -> ()
    return %0 : ui64
  }
}

// -----

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "svc #0", "={x0},{x8},{w1},~{cc},~{memory}"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "arm64", sec.target_triple = "aarch64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) -> ui64 attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    %0 = "sec.asm"(%a, %b) {text = "svc #0", inputs = ["x8", "w1"], outputs = ["x0"], clobbers = ["flags", "memory"]} : (ui64, ui32) -> ui64
    return %0 : ui64
  }
}

// -----

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "ecall", "={a0},{a0},{a7},~{t0},~{memory}"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "riscv64", sec.target_triple = "riscv64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) -> ui64 attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    %0 = "sec.asm"(%a, %b) {text = "ecall", inputs = ["a0", "a7"], outputs = ["a0"], clobbers = ["t0", "memory"]} : (ui64, ui64) -> ui64
    return %0 : ui64
  }
}
