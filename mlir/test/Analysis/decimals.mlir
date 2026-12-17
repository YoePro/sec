// RUN: sec-mlir-opt %s --sec-verify-decimal-values --sec-verify-decimal-conversions --sec-verify-decimal-guards | FileCheck %s

// Schema 17 (dialect v17, package21 §§ 29, 33): a proven widening, a
// checked narrowing whose failure edge constructs ConversionError.PrecisionLoss,
// an exact decimal-to-integer conversion testing OutOfRange then
// PrecisionLoss, and a RoundTo whose (candidate, failed) pair is forwarded
// through a join before its guard.
module attributes {sec.dialect_version = 17 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @widen(%v: si64, %d: !sec.decimal) -> (!sec.decimal, !sec.decimal128) {
    %a = "sec.decimal.convert"(%v) <{failures = []}> : (si64) -> !sec.decimal
    %b = "sec.decimal.convert"(%d) <{failures = []}> : (!sec.decimal) -> !sec.decimal128
    return %a, %b : !sec.decimal, !sec.decimal128
  }
  func.func @narrow(%v: !sec.decimal128) -> !sec.decimal {
    %r, %failed, %loss = "sec.decimal.convert"(%v) <{failures = ["PrecisionLoss"]}> : (!sec.decimal128) -> (!sec.decimal, i1, i1)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    %e = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 1 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z = "sec.const.decimal"() <{coefficient = "0", lexeme = "0m", scale = 0 : i32}> : () -> !sec.decimal
    return %z : !sec.decimal
  ^success:
    return %r : !sec.decimal
  }
  func.func @to_int(%a: !sec.decimal) -> si32 {
    %c, %failed, %range, %loss = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "truncate"}> : (!sec.decimal) -> (si32, i1, i1, i1)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    cf.cond_br %range, ^range, ^lost
  ^range:
    %e0 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 0 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z0 = "sec.const.int"() <{value = "0"}> : () -> si32
    return %z0 : si32
  ^lost:
    %e1 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 1 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z1 = "sec.const.int"() <{value = "1"}> : () -> si32
    return %z1 : si32
  ^success:
    return %c : si32
  }
  func.func @to_float(%a: !sec.decimal) -> f64 {
    %c, %failed, %range, %loss = "sec.decimal.to_float"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "nearest-even"}> : (!sec.decimal) -> (f64, i1, i1, i1)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    cf.cond_br %range, ^range, ^lost
  ^range:
    %e0 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 1 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z0 = "sec.const.float"() <{bits = 0 : i64, lexeme = "0.0"}> : () -> f64
    return %z0 : f64
  ^lost:
    %e1 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 2 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z1 = "sec.const.float"() <{bits = 0 : i64, lexeme = "0.0"}> : () -> f64
    return %z1 : f64
  ^success:
    return %c : f64
  }
  func.func @from_float(%v: f64) -> !sec.decimal {
    %d, %failed, %nonfinite, %loss = "sec.decimal.convert"(%v) <{failures = ["NonFinite", "PrecisionLoss"]}> : (f64) -> (!sec.decimal, i1, i1, i1)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    cf.cond_br %nonfinite, ^nonfinite, ^lost
  ^nonfinite:
    %e0 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 0 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z0 = "sec.const.decimal"() <{coefficient = "0", lexeme = "0m", scale = 0 : i32}> : () -> !sec.decimal
    return %z0 : !sec.decimal
  ^lost:
    %e1 = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 2 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>]>
    %z1 = "sec.const.decimal"() <{coefficient = "0", lexeme = "0m", scale = 0 : i32}> : () -> !sec.decimal
    return %z1 : !sec.decimal
  ^success:
    return %d : !sec.decimal
  }
  func.func @joined(%a: !sec.decimal, %s: si32, %floor: i1) -> !sec.decimal {
    cf.cond_br %floor, ^down, ^up
  ^down:
    %r0, %f0 = "sec.decimal.round_to"(%a, %s) <{mode = "floor"}> : (!sec.decimal, si32) -> (!sec.decimal, i1)
    cf.br ^join(%r0, %f0 : !sec.decimal, i1)
  ^up:
    %r1, %f1 = "sec.decimal.round_to"(%a, %s) <{mode = "ceiling"}> : (!sec.decimal, si32) -> (!sec.decimal, i1)
    cf.br ^join(%r1, %f1 : !sec.decimal, i1)
  ^join(%r: !sec.decimal, %failed: i1):
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    return %a : !sec.decimal
  ^success:
    return %r : !sec.decimal
  }
}

// CHECK: sec.dialect_version = 17
// CHECK-LABEL: func.func @widen
// CHECK-LABEL: func.func @narrow
// CHECK-LABEL: func.func @to_int
// CHECK-LABEL: func.func @to_float
// CHECK-LABEL: func.func @from_float
// CHECK-LABEL: func.func @joined
