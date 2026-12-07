// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true --verify-diagnostics
// Rules: rules/tooling/testing.md §§ 32-33; sec-mlir-dialect_package19.md § 60.
// A test entry is an entry root that creates its own allocation context, so
// the generated harness calls it without inputs.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{a test entry takes no inputs; an entry root creates its own allocation context}}
  func.func @entry(%flag: i1) -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "entry"}} {
    %o = "sec.const.int"() <{value = "0"}> : () -> ui8
    return %o : ui8
  }
}
