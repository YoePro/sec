// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry=main::f() | FileCheck %s
// The selected CPU survives to standard LLVM per-definition attributes, while
// foreign declarations keep their own implementation requirements.
// Rules: platform_model.md §§ 6, 8–9; inline_assembly.md §§ 110–117;
// sec_mlir_dialect_v20.md § 1, processor metadata.
// CHECK-LABEL: llvm.func hidden @f()
// CHECK-SAME: "target-cpu", "x86-64-v2"
// CHECK-SAME: "target-features", "-avx,+popcnt"
// CHECK-SAME: "tune-cpu", "generic"
// CHECK: llvm.inline_asm has_side_effects
// CHECK-LABEL: llvm.func @foreign()
// CHECK-NOT: passthrough
// CHECK-LABEL: llvm.func @main() -> i32
// CHECK-SAME: "target-cpu", "x86-64-v2"
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.processor_cpu = "x86-64-v2", sec.processor_features = "-avx,+popcnt", sec.processor_tune = "generic"} {
  func.func @f() -> i64 attributes {sec.function_id = "main::f()", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = []} : () -> ()
    %zero = arith.constant 0 : i64
    return %zero : i64
  }
  func.func private @foreign() attributes {sec.extern = true}
}
