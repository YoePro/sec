// RUN: sec-mlir-opt %s --split-input-file --sec-lower-command-entry --verify-diagnostics | FileCheck %s

// CHECK-LABEL: func.func @main() -> i32
// CHECK: %[[S:.*]] = call @sec_fn_0() : () -> i64
// Linux reports eight bits: any other status becomes the failure status 1
// before the narrowing (initialization.md § 23).
// CHECK: %[[MAX:.*]] = arith.constant 255 : i64
// CHECK: %[[DIRECT:.*]] = arith.cmpi ule, %[[S]], %[[MAX]] : i64
// CHECK: %[[FAILURE:.*]] = arith.constant 1 : i64
// CHECK: %[[STATUS:.*]] = arith.select %[[DIRECT]], %[[S]], %[[FAILURE]] : i64
// CHECK: %[[T:.*]] = arith.trunci %[[STATUS]] : i64 to i32
// CHECK: return %[[T]] : i32
module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0() -> i64 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i64
    return %c : i64
  }
}

// -----

// expected-error @+1 {{command entry 'main::main()' is not defined in this module}}
module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0() -> i64 attributes {sec.function_id = "main::Other()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i64
    return %c : i64
  }
}

// -----

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{supports only the command entry `fn main() int`}}
  func.func @sec_fn_0(%x: i64) -> i64 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    return %x : i64
  }
}

// -----

// Static values end after the entry and before the status (dialect v21 § 25).
// CHECK-LABEL: func.func @main() -> i32
// CHECK: %[[S:.*]] = call @sec_fn_0() : () -> i64
// CHECK-NEXT: call @sec_fn_1() : () -> ()
// CHECK: return
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0() -> i64 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i64
    return %c : i64
  }
  func.func private @sec_fn_1() attributes {sec.function_id = "main::$static-teardown", sec.source_name = "$static-teardown", sec.extern = false, sec.unsafe = false, sec.static_teardown = true} {
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{sec.static_teardown must be the marker true on a private func.func definition}}
  func.func @sec_fn_0() attributes {sec.function_id = "main::end", sec.source_name = "end", sec.extern = false, sec.unsafe = false, sec.static_teardown = true} {
    return
  }
}

// -----

// Windows reports all 32 bits, so only a wider status is replaced.
// CHECK-LABEL: func.func @main() -> i32
// CHECK: %[[S:.*]] = call @sec_fn_0() : () -> i64
// CHECK: %[[LOW:.*]] = arith.trunci %[[S]] : i64 to i32
// CHECK: %[[BACK:.*]] = arith.extsi %[[LOW]] : i32 to i64
// CHECK: %[[DIRECT:.*]] = arith.cmpi eq, %[[BACK]], %[[S]] : i64
// CHECK: %[[STATUS:.*]] = arith.select %[[DIRECT]], %[[S]], %{{.*}} : i64
// CHECK: %[[T:.*]] = arith.trunci %[[STATUS]] : i64 to i32
// CHECK: return %[[T]] : i32
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "windows", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-windows-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0() -> i64 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i64
    return %c : i64
  }
}

// -----

// A 32-bit int is mapped too, and needs no narrowing.
// CHECK-LABEL: func.func @main() -> i32
// CHECK: %[[S:.*]] = call @sec_fn_0() : () -> i32
// CHECK: %[[DIRECT:.*]] = arith.cmpi ule, %[[S]], %{{.*}} : i32
// CHECK: %[[STATUS:.*]] = arith.select %[[DIRECT]], %[[S]], %{{.*}} : i32
// CHECK: return %[[STATUS]] : i32
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @sec_fn_0() -> i32 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i32
    return %c : i32
  }
}

// -----

// A system without a defined mapping gets none invented for it.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "freertos", sec.target_arch = "armv7", sec.target_triple = "armv7m-none-eabi", sec.target_abi = "gnu", sec.target_profile = "rtos", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  // expected-error @+1 {{no command termination status mapping is defined for the target system 'freertos'}}
  func.func @sec_fn_0() -> i32 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false} {
    %c = arith.constant 0 : i32
    return %c : i32
  }
}
