// RUN: sec-mlir-opt %s --verify-diagnostics --sec-check-lowering-support
// The compiler's host clock never replaces a target clock without a lowering
// (rules/platform/platform_model.md § 14.1).
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "unknown", sec.target_arch = "wasm32", sec.target_triple = "wasm32-unknown-unknown", sec.target_abi = "wasm-basic-c", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @read() {
    // expected-error @+1 {{does not lower 'sec.clock.read_utc' yet}}
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return
  }
}
