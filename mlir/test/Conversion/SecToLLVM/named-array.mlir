// RUN: sec-mlir-opt %s | FileCheck %s --check-prefix=SEC
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/types/contracts.md § 9, layout.md § 18: a constrained named
// fixed array carries only nominal identity over its array; named.convert
// verifies against the same array and erases to its operand in
// sec-lower-tagged-values.

// SEC-LABEL: func.func @sec_fn_0
// SEC: "sec.named.convert"(%{{.*}}) : (!sec.array<si64, "3">) -> !sec.named<"main::Distinct", !sec.array<si64, "3">>
// LLVM-LABEL: llvm.func hidden @sec_fn_0
// LLVM-NOT: sec.named
// LLVM-SAME: -> !llvm.array<3 x i64>
// LLVM: llvm.return %arg0
module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0(%v: !sec.array<si64, "3">) -> !sec.named<"main::Distinct", !sec.array<si64, "3">> attributes {sec.function_id = "main::Wrap(int64[3])", sec.source_name = "Wrap", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["v"]} {
    %0 = "sec.named.convert"(%v) : (!sec.array<si64, "3">) -> !sec.named<"main::Distinct", !sec.array<si64, "3">>
    return %0 : !sec.named<"main::Distinct", !sec.array<si64, "3">>
  }
  // P22 defaults retain nominal identity in a mutable holder. The storage
  // carrier must become a pointer along with its named array value.
  // LLVM-LABEL: llvm.func hidden @sec_fn_1
  // LLVM: llvm.alloca
  // LLVM: llvm.store
  // LLVM: llvm.load
  // LLVM: llvm.return
  func.func @sec_fn_1(%v: !sec.named<"main::Distinct", !sec.array<si64, "3">>) -> !sec.named<"main::Distinct", !sec.array<si64, "3">> attributes {sec.function_id = "main::Hold(Distinct)", sec.source_name = "Hold", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["v"]} {
    %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "value", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.named<"main::Distinct", !sec.array<si64, "3">>>
    "sec.storage.init"(%slot, %v) : (!sec.storage<!sec.named<"main::Distinct", !sec.array<si64, "3">>>, !sec.named<"main::Distinct", !sec.array<si64, "3">>) -> ()
    %loaded = "sec.storage.load"(%slot) : (!sec.storage<!sec.named<"main::Distinct", !sec.array<si64, "3">>>) -> !sec.named<"main::Distinct", !sec.array<si64, "3">>
    return %loaded : !sec.named<"main::Distinct", !sec.array<si64, "3">>
  }

}

