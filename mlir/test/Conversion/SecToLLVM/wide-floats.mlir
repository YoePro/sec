// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md § 17.

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0(%a: f80 {sec.scalar_kind = "c::long_double"}, %b: f128 {sec.scalar_kind = "c::long_double"}) -> i1 attributes {sec.function_id = "main::F", sec.source_name = "F", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "b"]} {
    %tenth = "sec.const.float"() <{lexeme = "0.1", wide_bits = "0x3ffbcccccccccccccccd"}> : () -> f80
    %half = "sec.const.float"() <{lexeme = "0.5", wide_bits = "0x3ffe8000000000000000"}> : () -> f80
    %sum = "sec.float.binary"(%a, %tenth) <{kind = "add"}> : (f80, f80) -> f80
    %product = "sec.float.binary"(%sum, %half) <{kind = "mul"}> : (f80, f80) -> f80
    %quad = "sec.const.float"() <{lexeme = "0.1", wide_bits = "0x3ffb999999999999999999999999999a"}> : () -> f128
    %difference = "sec.float.binary"(%b, %quad) <{kind = "sub"}> : (f128, f128) -> f128
    %first = "sec.float.cmp"(%product, %a) <{predicate = "lt"}> : (f80, f80) -> i1
    %second = "sec.float.cmp"(%difference, %b) <{predicate = "ne"}> : (f128, f128) -> i1
    cf.cond_br %first, ^a, ^b
  ^a:
    return %second : i1
  ^b:
    return %first : i1
  }
}

// A constant a double cannot hold travels as the bits of an integer.
// CHECK-LABEL: llvm.func{{.*}} @sec_fn_0(
// CHECK-DAG: %[[TENTH:.*]] = llvm.mlir.constant(302153978578547713559757 : i80) : i80
// CHECK-DAG: llvm.bitcast %[[TENTH]] : i80 to f80
// CHECK-DAG: llvm.mlir.constant(5.000000e-01 : f80) : f80
// CHECK-DAG: llvm.bitcast %{{.*}} : i128 to f128
// CHECK-DAG: llvm.fadd %{{.*}} : f80
// CHECK-DAG: llvm.fsub %{{.*}} : f128
// CHECK-NOT: 1.000000e-01
