// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/inline_assembly.md §§18-24,30-31,37-40:
// scalar float width stays independent of the physical XMM container.
// CHECK-LABEL: llvm.func hidden @single
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "movss %xmm15, %xmm0", "={xmm0},{xmm15},~{xmm14}" %{{.*}} : (f32) -> f32
// CHECK-LABEL: llvm.func hidden @double
// CHECK: llvm.inline_asm has_side_effects asm_dialect = att "movsd %xmm1, %xmm0", "={xmm0},{xmm1}" %{{.*}} : (f64) -> f64
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @single(%x: f32) -> f32 attributes {sec.function_id = "main::single", sec.source_name = "single", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    %0 = "sec.asm"(%x) {text = "movss %xmm15, %xmm0", inputs = ["xmm15"], outputs = ["xmm0"], clobbers = ["xmm14"]} : (f32) -> f32
    return %0 : f32
  }
  func.func @double(%x: f64) -> f64 attributes {sec.function_id = "main::double", sec.source_name = "double", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    %0 = "sec.asm"(%x) {text = "movsd %xmm1, %xmm0", inputs = ["xmm1"], outputs = ["xmm0"], clobbers = []} : (f64) -> f64
    return %0 : f64
  }
}
