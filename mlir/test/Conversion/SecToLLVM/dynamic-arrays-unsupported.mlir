// RUN: sec-mlir-opt %s --sec-check-lowering-support --verify-diagnostics
// The lowering-internal bridges of sec-lower-dynamic-arrays are never input,
// so a module that spells one is refused by the entry gate.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @bridge(%address: !llvm.ptr) {
    // expected-error@+1 {{the Sec MLIR -> LLVM track does not lower 'sec.lowered.typed_address' yet}}
    %typed = "sec.lowered.typed_address"(%address) : (!llvm.ptr) -> !sec.raw_ptr<!sec.int>
    return
  }
}
