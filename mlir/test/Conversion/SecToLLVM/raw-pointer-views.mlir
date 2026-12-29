// RUN: sec-mlir-opt %s | sec-mlir-opt | FileCheck %s --check-prefix=KEEP
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md § 9: a view
// keeps the address, so it leaves no instruction.
// KEEP: "sec.raw_ptr.view"(%{{.*}}) : (!sec.raw_ptr<none>) -> !sec.raw_ptr<!sec.int>
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @second
// CHECK-SAME: (%[[P:.*]]: !llvm.ptr, %{{.*}}: i64) -> !llvm.ptr
// CHECK: %[[Q:.*]] = llvm.getelementptr %[[P]]
// CHECK: llvm.return %[[Q]] : !llvm.ptr
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @second(%p: !sec.raw_ptr<none>, %one: !sec.int) -> !sec.raw_ptr<none> attributes {sec.function_id = "main::second", sec.source_name = "second", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "one"]} {
    %0 = "sec.raw_ptr.view"(%p) : (!sec.raw_ptr<none>) -> !sec.raw_ptr<!sec.int>
    %1 = "sec.raw_ptr.offset"(%0, %one) : (!sec.raw_ptr<!sec.int>, !sec.int) -> !sec.raw_ptr<!sec.int>
    %2 = "sec.raw_ptr.view"(%1) : (!sec.raw_ptr<!sec.int>) -> !sec.raw_ptr<none>
    return %2 : !sec.raw_ptr<none>
  }
}
