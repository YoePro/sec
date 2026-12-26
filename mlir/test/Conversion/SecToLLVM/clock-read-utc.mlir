// RUN: sec-mlir-opt %s --cse --canonicalize --sec-lower-clock | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/types/temporal.md § 3; rules/platform/platform_model.md § 14.1.
// Every read is its own call of the clock, also when two are alike or a result
// is unused.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK: llvm.func @clock_gettime(i32, !llvm.ptr) -> i32
  // CHECK: func.func private @__sec_clock_read_utc() -> (si32, ui64)
  // CHECK: llvm.intr.trap
  // CHECK-LABEL: func.func @reads
  // CHECK-COUNT-2: call @__sec_clock_read_utc()
  // CHECK-NOT: sec.clock.read_utc
  // LLVM: llvm.func internal @__sec_clock_read_utc() -> !llvm.struct<(i32, i64)>
  // LLVM: llvm.func {{.*}}@reads
  // LLVM-COUNT-2: llvm.call @__sec_clock_read_utc()
  func.func @reads() -> ui64 {
    %d0, %n0 = "sec.clock.read_utc"() : () -> (si32, ui64)
    %d1, %n1 = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %n1 : ui64
  }
}
