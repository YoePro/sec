// RUN: sec-mlir-opt %s --split-input-file --sec-check-lowering-support --sec-lower-clock | FileCheck %s
// The name and the record each hosted system gives its current time
// (rules/types/temporal.md § 3; rules/platform/platform_model.md § 14.1).

// Windows counts 100 ns units since 1601-01-01, 11644473600 seconds before the
// epoch, and cannot refuse.
// CHECK: llvm.func @GetSystemTimePreciseAsFileTime(!llvm.ptr)
// CHECK-NOT: llvm.intr.trap
// CHECK: llvm.udiv
// CHECK: llvm.mlir.constant(11644473600 : i64)
// CHECK: llvm.urem
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "windows", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-windows-msvc", sec.target_abi = "msvc", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @read() -> ui64 {
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %n : ui64
  }
}

// -----

// CHECK: llvm.func @__clock_gettime50(i32, !llvm.ptr) -> i32
// CHECK: !llvm.struct<(i64, i64)>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "netbsd", sec.target_arch = "arm64", sec.target_triple = "aarch64-unknown-netbsd", sec.target_abi = "system-v", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @read() -> ui64 {
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %n : ui64
  }
}

// -----

// CHECK: llvm.func @__clock_gettime64(i32, !llvm.ptr) -> i32
// CHECK: !llvm.struct<(i64, i32, i32)>
// CHECK: llvm.zext
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnueabihf", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @read() -> ui64 {
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %n : ui64
  }
}

// -----

// CHECK: llvm.func @clock_gettime(i32, !llvm.ptr) -> i32
// CHECK: !llvm.struct<(i64, i32, i32)>
// CHECK: llvm.zext
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = "freebsd", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-freebsd-gnueabihf", sec.target_abi = "gnueabihf", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @read() -> ui64 {
    %d, %n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %n : ui64
  }
}
