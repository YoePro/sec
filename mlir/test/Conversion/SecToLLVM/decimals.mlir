// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-decimal-core --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-decimal-core --sec-verify-checked-integer-guards --sec-verify-decimal-values | FileCheck %s --check-prefix=CORE
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM

// Exact decimals lower to their {coefficient, scale} carriers (layout.md
// § 19): signatures and calls carry !llvm.struct<(i64, i32)> and
// !llvm.struct<(i128, i32)>, constants build the struct, widening
// sign-extends the coefficient, comparison works in twice the coefficient
// width, and checked arithmetic yields (candidate, failed, reason) whose
// failure branch reaches the minimal panic endpoint (operators.md §§ 27-28).
// The exact rescale of the Scale setter multiplies or divides by a power of
// ten and reports (value, failed, exhausted) (core-library.md § 10.1).
// A fixed-scale operation (MD-049 § 12(4)) computes its exact result on the
// grid fixed_scale with constant powers of ten; a named decimal shares its
// carrier struct, so named.convert is the identity.

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sec_fn_0(%a: !sec.decimal {sec.scalar_kind = "decimal"}, %b: !sec.decimal {sec.scalar_kind = "decimal"}) -> (!sec.decimal {sec.scalar_kind = "decimal"}) attributes {sec.function_id = "main::Div(decimal,decimal)", sec.source_name = "Div", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "b"]} {
    %q, %failed, %reason = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["division-by-zero", "scale-overflow", "precision-exhausted", "overflow"], kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    cf.cond_br %failed, ^bb1(%reason : !sec.arithmetic_failure_reason), ^bb2
  ^bb1(%r: !sec.arithmetic_failure_reason):
    "sec.fail.arithmetic"(%r) {sec.operator = "/"} : (!sec.arithmetic_failure_reason) -> ()
  ^bb2:
    return %q : !sec.decimal
  }
  func.func @sec_fn_1(%a: !sec.decimal {sec.scalar_kind = "decimal"}) -> i1 attributes {sec.function_id = "main::Wide(decimal)", sec.source_name = "Wide", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a"]} {
    %c = "sec.const.decimal"() <{coefficient = "-125", lexeme = "-1.25m", scale = 2 : i32}> : () -> !sec.decimal128
    %w = "sec.decimal.widen"(%a) : (!sec.decimal) -> !sec.decimal128
    %lt = "sec.decimal.cmp"(%w, %c) <{predicate = "lt"}> : (!sec.decimal128, !sec.decimal128) -> i1
    return %lt : i1
  }
  func.func @sec_fn_2(%a: !sec.decimal {sec.scalar_kind = "decimal"}) -> (si32 {sec.scalar_kind = "int32"}) attributes {sec.function_id = "main::Scale(decimal)", sec.source_name = "Scale", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a"]} {
    %s = "sec.decimal.scale"(%a) : (!sec.decimal) -> si32
    return %s : si32
  }
  func.func @sec_fn_3(%a: !sec.decimal {sec.scalar_kind = "decimal"}, %s: si32 {sec.scalar_kind = "int32"}) -> (!sec.decimal {sec.scalar_kind = "decimal"}, i1, i1) attributes {sec.function_id = "main::Rescale(decimal,int32)", sec.source_name = "Rescale", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "s"]} {
    %r, %failed, %exhausted = "sec.decimal.rescale"(%a, %s) : (!sec.decimal, si32) -> (!sec.decimal, i1, i1)
    return %r, %failed, %exhausted : !sec.decimal, i1, i1
  }
  func.func @sec_fn_4(%a: !sec.named<"main::Cents", !sec.decimal> {sec.scalar_kind = "decimal"}, %b: !sec.named<"main::Cents", !sec.decimal> {sec.scalar_kind = "decimal"}) -> (!sec.named<"main::Cents", !sec.decimal> {sec.scalar_kind = "decimal"}) attributes {sec.function_id = "main::Mul(main::Cents,main::Cents)", sec.source_name = "Mul", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "b"]} {
    %x = "sec.named.convert"(%a) : (!sec.named<"main::Cents", !sec.decimal>) -> !sec.decimal
    %y = "sec.named.convert"(%b) : (!sec.named<"main::Cents", !sec.decimal>) -> !sec.decimal
    %p, %failed, %reason = "sec.decimal.binary_checked"(%x, %y) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], fixed_scale = 2 : i32, kind = "mul", preferred_scale = "sum-of-operand-scales", scale_policy = "fixed-scale"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    cf.cond_br %failed, ^bb1(%reason : !sec.arithmetic_failure_reason), ^bb2
  ^bb1(%r: !sec.arithmetic_failure_reason):
    "sec.fail.arithmetic"(%r) {sec.operator = "*"} : (!sec.arithmetic_failure_reason) -> ()
  ^bb2:
    %t = "sec.named.convert"(%p) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %t : !sec.named<"main::Cents", !sec.decimal>
  }
}

// CHECK-LABEL: func.func @sec_fn_0(%{{.*}}: !llvm.struct<(i64, i32)> {{.*}}, %{{.*}}: !llvm.struct<(i64, i32)> {{.*}}) -> (!llvm.struct<(i64, i32)>
// CHECK: arith.divsi %{{.*}}, %{{.*}} : i256
// CHECK: "sec.arithmetic_failure_reason.constant"() <{value = "division-by-zero"}>
// CHECK: cf.cond_br
// CHECK: "sec.fail.arithmetic"
// CHECK-LABEL: func.func @sec_fn_1(%{{.*}}: !llvm.struct<(i64, i32)> {{.*}}) -> i1
// CHECK: arith.constant -125 : i128
// CHECK: arith.extsi %{{.*}} : i64 to i128
// CHECK: arith.cmpi slt, %{{.*}}, %{{.*}} : i256
// CHECK-LABEL: func.func @sec_fn_2
// CHECK: llvm.extractvalue %{{.*}}[1] : !llvm.struct<(i64, i32)>
// CHECK-LABEL: func.func @sec_fn_3
// CHECK: arith.muli %{{.*}}, %{{.*}} : i256
// CHECK: arith.remsi %{{.*}}, %{{.*}} : i256
// CHECK: llvm.insertvalue
// CHECK-LABEL: func.func @sec_fn_4(%{{.*}}: !llvm.struct<(i64, i32)> {{.*}}, %{{.*}}: !llvm.struct<(i64, i32)> {{.*}}) -> (!llvm.struct<(i64, i32)>
// CHECK: arith.muli %{{.*}}, %{{.*}} : i256
// CHECK: arith.constant 100 : i256
// CHECK: arith.remsi %{{.*}}, %{{.*}} : i256
// CHECK: arith.constant 2 : i32
// CHECK-NOT: sec.named.convert
// CHECK-NOT: !sec.decimal

// LLVM-LABEL: llvm.func hidden @sec_fn_0(%{{.*}}: !llvm.struct<(i64, i32)>, %{{.*}}: !llvm.struct<(i64, i32)>) -> !llvm.struct<(i64, i32)>
// LLVM: llvm.sdiv %{{.*}}, %{{.*}} : i256
// LLVM: llvm.intr.trap
// LLVM-LABEL: llvm.func hidden @sec_fn_1
// LLVM: llvm.icmp "slt" %{{.*}}, %{{.*}} : i256

// package21 §§ 30-31: --sec-lower-decimal-core lowers the exact operations
// before physical layout. Types, including the named Cents identity, stay;
// coefficients and scales come from sec.decimal.parts and results are
// rebuilt by sec.decimal.from_parts; the guarded failure CFG is unchanged.
// The two-step run above yields the same carrier code as the one-step run.
// CORE-LABEL: func.func @sec_fn_0(%{{.*}}: !sec.decimal {{.*}}, %{{.*}}: !sec.decimal {{.*}}) -> (!sec.decimal
// CORE-NOT: sec.decimal.binary_checked
// CORE: "sec.decimal.parts"(%{{.*}}) : (!sec.decimal) -> (i64, i32)
// CORE: arith.divsi %{{.*}}, %{{.*}} : i256
// CORE: "sec.decimal.from_parts"(%{{.*}}, %{{.*}}) : (i64, i32) -> !sec.decimal
// CORE: "sec.arithmetic_failure_reason.constant"() <{value = "division-by-zero"}>
// CORE: cf.cond_br %{{.*}}, ^bb1(%{{.*}} : !sec.arithmetic_failure_reason), ^bb2
// CORE: "sec.fail.arithmetic"
// CORE: return %{{.*}} : !sec.decimal
// CORE-LABEL: func.func @sec_fn_1
// CORE: "sec.const.decimal"
// CORE: "sec.decimal.from_parts"(%{{.*}}, %{{.*}}) : (i128, i32) -> !sec.decimal128
// CORE: arith.cmpi slt, %{{.*}}, %{{.*}} : i256
// CORE-LABEL: func.func @sec_fn_3
// CORE: %[[R:.*]] = "sec.decimal.from_parts"
// CORE: arith.select %{{.*}}, %{{.*}}, %[[R]] : !sec.decimal
// CORE-LABEL: func.func @sec_fn_4(%{{.*}}: !sec.named<"main::Cents", !sec.decimal>
// CORE-NOT: llvm.
// CORE: "sec.decimal.from_parts"(%{{.*}}, %{{.*}}) : (i64, i32) -> !sec.decimal
// CORE: cf.cond_br
// CORE: "sec.named.convert"(%{{.*}}) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
