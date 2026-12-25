// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-decimal-core --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/types/units.md § 30, rules/library/core-library.md § 10.3:
// sec.decimal.to_integer divides the coefficient by a power of ten, steps
// the quotient by the rounding mode, range-checks it against the target and
// yields (candidate, failed, OutOfRange).

// CHECK-LABEL: func.func @sec_fn_0
// CHECK-NOT: sec.decimal.to_integer
// CHECK: arith.divsi
// CHECK: return
// LLVM-LABEL: llvm.func hidden @sec_fn_0
// LLVM-NOT: sec.decimal.to_integer
// LLVM: llvm.sdiv
// LLVM: llvm.return

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0(%a: !sec.decimal {sec.scalar_kind = "decimal"}, %b: !sec.decimal128 {sec.scalar_kind = "decimal128"}) -> (si32 {sec.scalar_kind = "int32"}, i1, ui8 {sec.scalar_kind = "uint8"}, i1) attributes {sec.function_id = "main::Round(decimal,decimal128)", sec.source_name = "Round", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "b"]} {
    %x, %f0, %r0 = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange"], mode = "nearest-even"}> : (!sec.decimal) -> (si32, i1, i1)
    %y, %f1, %r1 = "sec.decimal.to_integer"(%b) <{failures = ["OutOfRange"], mode = "away-from-zero"}> : (!sec.decimal128) -> (ui8, i1, i1)
    return %x, %f0, %y, %f1 : si32, i1, ui8, i1
  }
}
