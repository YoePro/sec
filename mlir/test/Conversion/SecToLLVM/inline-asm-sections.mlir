// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/inline_assembly.md §§ 158.2-158.7: an alias becomes the
// operand of its target, an immediate gets the marker of the target only as an
// operand by itself, a chosen input register differs from every output, also
// from one that shares a fixed input, a memory range becomes the conservative
// memory clobber, a stack contract reserves an aligned stack on amd64, and
// noreturn ends the block in a trap.

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "movq ${1}, ${0}\0Aaddq $$8, ${0}\0Amovq 8(${2}), ${0}\0Amovq (${3}), ${0}\0A.long 8", "=&r,r,r,r,~{memory}" %{{.*}}, %{{.*}}, %{{.*}} : (i64, !llvm.ptr, !llvm.ptr) -> i64
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "movq ${3}, ${1}", "=&{rax},=&r,0,r" %{{.*}}, %{{.*}} : (i64, i64) -> !llvm.struct<(i64, i64)>
// CHECK: llvm.trunc
// CHECK: llvm.inline_asm has_side_effects is_align_stack asm_dialect = att "pushq ${0}\0Apopq ${0}", "r"
// CHECK: llvm.inline_asm has_side_effects is_align_stack asm_dialect = att "call ${0:P}", "s"
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "1: jmp 1b", ""
// CHECK-NEXT: llvm.intr.trap
// CHECK-NEXT: llvm.unreachable
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    %0 = "sec.asm"(%a, %b, %b, %b, %c) {text = "movq {src}, {dst}\0Aaddq {n}, {dst}\0Amovq {n}({base}), {dst}\0Amovq {cell}, {dst}\0A.long {n}", inputs = ["reg", "addr", "mem"], outputs = ["reg"], clobbers = [], input_aliases = ["src", "base", "cell"], output_aliases = ["dst"], immediates = {"n" = 8 : i128}, memory = ["read"]} : (ui64, !sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>, !sec.int) -> ui64
    %1, %2 = "sec.asm"(%0, %a) {text = "movq {src}, {dst}", inputs = ["rax", "reg"], outputs = ["eax", "reg"], clobbers = [], input_aliases = ["", "src"], output_aliases = ["", "dst"]} : (ui64, ui64) -> (ui32, ui64)
    "sec.asm"(%2) {text = "pushq {v}\0Apopq {v}", inputs = ["reg"], outputs = [], clobbers = [], input_aliases = ["v"], stack = 8 : i64} : (ui64) -> ()
    "sec.asm"() {text = "call {again}", inputs = [], outputs = [], clobbers = [], symbols = {"again" = @f}} : () -> ()
    "sec.asm"() {text = "1: jmp 1b", inputs = [], outputs = [], clobbers = [], noreturn} : () -> ()
    "sec.unreachable"() <{reason = "asm-noreturn"}> {sec.synthesized = true} : () -> ()
  }
}

// -----

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "fmov ${0:d}, ${2:d}\0Aldr ${1:w}, [${3:x}]\0Aldr ${1:w}, [${4:x}, #4]\0Aadd ${1:w}, ${1:w}, ${1:w}, lsl #4\0Amov ${1:w}, #4\0Abl ${5}", "=&w,=&r,w,r,r,s"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "arm64", sec.target_triple = "aarch64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int, %d: f64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c", "d"]} {
    %0, %1 = "sec.asm"(%d, %b, %b) {text = "fmov {x}, {d}\0Aldr {y}, {cell}\0Aldr {y}, [{base}, {n}]\0Aadd {y}, {y}, {y}, lsl {n}\0Amov {y}, #{n}\0Abl {again}", inputs = ["reg", "mem", "addr"], outputs = ["reg", "reg"], clobbers = [], input_aliases = ["d", "cell", "base"], output_aliases = ["x", "y"], immediates = {"n" = 4 : i128}, symbols = {"again" = @f}} : (f64, !sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> (f64, ui32)
    return
  }
}

// -----

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "vmov.f64 ${0:P}, ${2:P}\0Aldr ${1}, [${3}]\0Aldr ${1}, [${4}, #4]\0Abl ${5}", "=&w,=&r,w,r,r,s"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int, %d: f64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c", "d"]} {
    %0, %1 = "sec.asm"(%d, %b, %b) {text = "vmov.f64 {x}, {d}\0Aldr {y}, {cell}\0Aldr {y}, [{base}, {n}]\0Abl {again}", inputs = ["reg", "mem", "addr"], outputs = ["reg", "reg"], clobbers = [], input_aliases = ["d", "cell", "base"], output_aliases = ["x", "y"], immediates = {"n" = 4 : i128}, symbols = {"again" = @f}} : (f64, !sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> (f64, ui32)
    return
  }
}

// -----

// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "ld ${0}, 0(${1})\0Ald ${0}, 4(${2})\0Aaddi ${0}, ${0}, 4\0Acall ${3}", "=&r,r,r,s"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "riscv64", sec.target_triple = "riscv64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    %0 = "sec.asm"(%b, %b) {text = "ld {y}, {cell}\0Ald {y}, {n}({base})\0Aaddi {y}, {y}, {n}\0Acall {again}", inputs = ["mem", "addr"], outputs = ["reg"], clobbers = [], input_aliases = ["cell", "base"], output_aliases = ["y"], immediates = {"n" = 4 : i128}, symbols = {"again" = @f}} : (!sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> ui64
    return
  }
}
