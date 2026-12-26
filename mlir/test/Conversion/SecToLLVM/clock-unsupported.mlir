// RUN: sec-mlir-opt %s --verify-diagnostics --sec-check-lowering-support
// The compiler's host clock never replaces a target clock without a lowering
// (rules/platform/platform_model.md § 14.1).
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @read() {
    // expected-error @+1 {{does not lower 'sec.clock.read_utc' yet}}
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return
  }
}
