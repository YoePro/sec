// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/compiler/semantic_ir.md § 20(5)-(6), rules/types/units.md
// §§ 28-30: an integer unit.convert computes (x·a·d + c·b)/(b·d) exactly in a
// wide domain; a float one multiplies by the binary factor; a decimal one is
// value * factor + offset with the decimal operator rules; unit.to_integer
// divides the exact rational once by the mode and range-checks the result;
// its mode "exact" truncates and reports a nonzero remainder as PrecisionLoss.

// CHECK-LABEL: func.func @sec_fn_0
// CHECK-NOT: sec.unit.
// CHECK: arith.divsi
// CHECK: arith.mulf
// CHECK: return
// LLVM-LABEL: llvm.func hidden @sec_fn_0
// LLVM-NOT: sec.unit.
// LLVM: llvm.sdiv
// LLVM: llvm.fmul
// LLVM: llvm.return

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0(%i: si64 {sec.scalar_kind = "int64"}, %x: f64 {sec.scalar_kind = "float64"}, %d: !sec.decimal {sec.scalar_kind = "decimal"}, %c: !sec.decimal {sec.scalar_kind = "decimal"}, %r: si64 {sec.scalar_kind = "int64"}) -> (si64 {sec.scalar_kind = "int64"}, f64 {sec.scalar_kind = "float64"}, !sec.decimal {sec.scalar_kind = "decimal"}, i1, si16 {sec.scalar_kind = "int16"}, i1, si64 {sec.scalar_kind = "int64"}, i1) attributes {sec.function_id = "main::Units(int64,float64,decimal,decimal,int64)", sec.source_name = "Units", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["i", "x", "d", "c", "r"]} {
    %0 = "sec.unit.convert"(%i) <{factor = "1/1000", offset = "0", proof = "integer-value-range", source = "unit::int64<Milli>", target = "unit::int64<Meter>"}> : (si64) -> si64
    %1 = "sec.unit.convert"(%x) <{factor = "2", offset = "0", proof = "floating-value-range"}> : (f64) -> f64
    %2, %f2, %r2 = "sec.unit.convert"(%d) <{factor = "1", offset = "5463/20", proof = "exact-decimal"}> : (!sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    %3, %f3, %o3 = "sec.unit.to_integer"(%c) <{factor = "1", failures = ["OutOfRange"], mode = "nearest-even", offset = "5463/20"}> : (!sec.decimal) -> (si16, i1, i1)
    %4, %f4, %o4 = "sec.unit.to_integer"(%r) <{factor = "1/60", failures = ["OutOfRange"], mode = "floor", offset = "0"}> : (si64) -> (si64, i1, i1)
    %5, %f5, %o5, %p5 = "sec.unit.to_integer"(%d) <{factor = "1000000000", failures = ["OutOfRange", "PrecisionLoss"], mode = "exact", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1, i1)
    return %0, %1, %2, %f2, %3, %f3, %4, %p5 : si64, f64, !sec.decimal, i1, si16, i1, si64, i1
  }
}
