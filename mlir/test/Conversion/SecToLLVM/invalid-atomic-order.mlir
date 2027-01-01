// RUN: split-file %s %t
// RUN: not sec-mlir-opt %t/order.mlir --sec-lower-to-llvm=entry= 2>&1 | FileCheck %s --check-prefix=ORDER
// RUN: not sec-mlir-opt %t/failure.mlir --sec-lower-to-llvm=entry= 2>&1 | FileCheck %s --check-prefix=FAILURE
// RUN: not sec-mlir-opt %t/missing.mlir --sec-lower-to-llvm=entry= 2>&1 | FileCheck %s --check-prefix=FAILURE
// Internal atomic accesses must not guess an order or dereference a missing one.
// Rules: rules/concurrency/atomics.md §§24,47;
// rules/concurrency/concurrency_memory_model.md §§22,47(4).
// ORDER: invalid canonical atomic memory order
// FAILURE: invalid canonical compare-exchange failure order

//--- order.mlir
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {

  func.func @read(%p: !llvm.ptr) -> ui32 attributes {sec.function_id = "main::read", sec.source_name = "read", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p"]} {
    %value = "sec.lowered.atomic"(%p) {access = "Load", order = "INVALID"} : (!llvm.ptr) -> ui32
    return %value : ui32
  }
}

//--- failure.mlir
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {

  func.func @exchange(%p: !llvm.ptr, %e: ui32, %d: ui32) -> ui32 attributes {sec.function_id = "main::exchange", sec.source_name = "exchange", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "e", "d"]} {
    %value, %success = "sec.lowered.atomic"(%p, %e, %d) {access = "CompareExchange", order = "SeqCst", failure_order = "INVALID"} : (!llvm.ptr, ui32, ui32) -> (ui32, i1)
    return %value : ui32
  }
}

//--- missing.mlir
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {

  func.func @exchange(%p: !llvm.ptr, %e: ui32, %d: ui32) -> ui32 attributes {sec.function_id = "main::exchange", sec.source_name = "exchange", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "e", "d"]} {
    %value, %success = "sec.lowered.atomic"(%p, %e, %d) {access = "CompareExchange", order = "SeqCst"} : (!llvm.ptr, ui32, ui32) -> (ui32, i1)
    return %value : ui32
  }
}
