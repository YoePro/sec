// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-decimal-core --sec-lower-decimals | FileCheck %s

// Decimal core members (core-library.md §§ 10.2, 10.5) lower on the
// {coefficient, scale} carrier: abs keeps the scale and flags only the
// minimum coefficient, round_to rounds once to the requested scale and flags
// PrecisionExhausted, integral rounds once to an integer at the nearest exact
// scale to 0, and normalize strips exact trailing zeros. decimal.convert
// represents an integer or narrower/wider decimal exactly (types.md § 25),
// and an exact decimal.to_integer adds PrecisionLoss for a fraction.

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @abs(%a: !sec.decimal) -> (!sec.decimal, i1) {
    %r, %failed = "sec.decimal.abs"(%a) : (!sec.decimal) -> (!sec.decimal, i1)
    return %r, %failed : !sec.decimal, i1
  }
  func.func @round_to(%a: !sec.decimal128, %s: si32) -> (!sec.decimal128, i1) {
    %r, %failed = "sec.decimal.round_to"(%a, %s) <{mode = "floor"}> : (!sec.decimal128, si32) -> (!sec.decimal128, i1)
    return %r, %failed : !sec.decimal128, i1
  }
  func.func @integral(%a: !sec.decimal) -> !sec.decimal {
    %r = "sec.decimal.integral"(%a) <{mode = "nearest-even"}> : (!sec.decimal) -> !sec.decimal
    return %r : !sec.decimal
  }
  func.func @normalize(%a: !sec.decimal) -> !sec.decimal {
    %r = "sec.decimal.normalize"(%a) : (!sec.decimal) -> !sec.decimal
    return %r : !sec.decimal
  }
  func.func @from_integer(%v: ui64) -> (!sec.decimal, i1, i1) {
    %r, %failed, %loss = "sec.decimal.convert"(%v) <{failures = ["PrecisionLoss"]}> : (ui64) -> (!sec.decimal, i1, i1)
    return %r, %failed, %loss : !sec.decimal, i1, i1
  }
  func.func @narrow(%v: !sec.decimal128) -> (!sec.decimal, i1, i1) {
    %r, %failed, %loss = "sec.decimal.convert"(%v) <{failures = ["PrecisionLoss"]}> : (!sec.decimal128) -> (!sec.decimal, i1, i1)
    return %r, %failed, %loss : !sec.decimal, i1, i1
  }
  func.func @to_int_exact(%a: !sec.decimal) -> (si32, i1, i1, i1) {
    %c, %failed, %range, %loss = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "truncate"}> : (!sec.decimal) -> (si32, i1, i1, i1)
    return %c, %failed, %range, %loss : si32, i1, i1, i1
  }
  func.func @to_float_exact(%a: !sec.decimal128) -> (f64, i1, i1, i1) {
    %c, %failed, %range, %loss = "sec.decimal.to_float"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "nearest-even"}> : (!sec.decimal128) -> (f64, i1, i1, i1)
    return %c, %failed, %range, %loss : f64, i1, i1, i1
  }
  func.func @to_float32_floor(%a: !sec.decimal) -> (f32, i1, i1) {
    %c, %failed, %range = "sec.decimal.to_float"(%a) <{failures = ["OutOfRange"], mode = "floor"}> : (!sec.decimal) -> (f32, i1, i1)
    return %c, %failed, %range : f32, i1, i1
  }
  func.func @from_float(%v: f64) -> (!sec.decimal, i1, i1, i1) {
    %r, %failed, %nonfinite, %loss = "sec.decimal.convert"(%v) <{failures = ["NonFinite", "PrecisionLoss"]}> : (f64) -> (!sec.decimal, i1, i1, i1)
    return %r, %failed, %nonfinite, %loss : !sec.decimal, i1, i1, i1
  }
}

// CHECK-LABEL: func.func @abs
// CHECK: arith.cmpi slt, %{{.*}}, %{{.*}} : i256
// CHECK: arith.subi %{{.*}}, %{{.*}} : i256
// CHECK: arith.trunci %{{.*}} : i256 to i64
// CHECK-NOT: sec.decimal.abs
// CHECK-LABEL: func.func @round_to
// CHECK: arith.muli %{{.*}}, %{{.*}} : i512
// CHECK: arith.divsi %{{.*}}, %{{.*}} : i512
// CHECK-NOT: sec.decimal.round_to
// CHECK-LABEL: func.func @integral
// CHECK: arith.divsi %{{.*}}, %{{.*}} : i256
// CHECK-NOT: sec.decimal.integral
// CHECK-LABEL: func.func @normalize
// CHECK: arith.remsi %{{.*}}, %{{.*}} : i256
// CHECK-NOT: sec.decimal.normalize
// CHECK-LABEL: func.func @from_integer
// CHECK: arith.extui %{{.*}} : i64 to i256
// CHECK-NOT: sec.decimal.convert
// CHECK-LABEL: func.func @narrow
// CHECK: arith.trunci %{{.*}} : i512 to i256
// CHECK-NOT: sec.decimal.convert
// CHECK-LABEL: func.func @to_int_exact
// CHECK: arith.remsi %{{.*}}, %{{.*}} : i256
// CHECK: arith.ori
// CHECK-NOT: sec.decimal.to_integer

// core-library.md § 10.6(2), types.md § 25: decimal.to_float rounds the
// exact rational with integer arithmetic only. A positive scale divides
// |c|·2^K by 10^s in a domain sized from the format (1408 bits for
// decimal128 to f64, 320 bits for decimal to f32), and the
// result is assembled from IEEE bit fields. decimal.convert unpacks the
// float's bits into m·2^e. Neither uses float arithmetic or a call.
// CHECK-LABEL: func.func @to_float_exact
// CHECK-NOT: arith.{{(add|sub|mul|div)f}}
// CHECK: arith.divui %{{.*}}, %{{.*}} : i1408
// CHECK: arith.bitcast %{{.*}} : i64 to f64
// CHECK-NOT: call
// CHECK-LABEL: func.func @to_float32_floor
// CHECK: arith.divui %{{.*}}, %{{.*}} : i320
// CHECK: arith.bitcast %{{.*}} : i32 to f32
// CHECK-LABEL: func.func @from_float
// CHECK: arith.bitcast %{{.*}} : f64 to i64
// CHECK-NOT: arith.{{(add|sub|mul|div)f}}
// CHECK: return
