// RUN: sec-mlir-opt %s --sec-lower-floats | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-floats --sec-lower-checked-integers | FileCheck %s --check-prefix=PHYS
// MD-150: a named (possibly chained) binary float lowers on its f32/f64
// carrier between casts; the named identity has no bits, and erasing it folds
// every cast pair (including chains of several named operations).

// CHECK-LABEL: func.func @chain
// CHECK: builtin.unrealized_conversion_cast %{{.*}} : !sec.named<"main::M", f64> to f64
// CHECK: arith.addf %{{.*}}, %{{.*}} : f64
// CHECK: builtin.unrealized_conversion_cast %{{.*}} : f64 to !sec.named<"main::M", f64>
// PHYS-LABEL: func.func @chain(%{{.*}}: f64, %{{.*}}: f64) -> i1
// PHYS: arith.addf
// PHYS: arith.mulf
// PHYS: arith.cmpf olt
// PHYS-NOT: unrealized_conversion_cast
func.func @chain(%a: !sec.named<"main::M", f64>, %b: !sec.named<"main::M", f64>) -> i1 {
  %s = "sec.float.binary"(%a, %b) {kind = "add", sec.float_format = 64 : i32, sec.float_source_scalar = "float64"} : (!sec.named<"main::M", f64>, !sec.named<"main::M", f64>) -> !sec.named<"main::M", f64>
  %p = "sec.float.binary"(%s, %b) {kind = "mul", sec.float_format = 64 : i32, sec.float_source_scalar = "float64"} : (!sec.named<"main::M", f64>, !sec.named<"main::M", f64>) -> !sec.named<"main::M", f64>
  %c = "sec.float.cmp"(%p, %a) {predicate = "lt"} : (!sec.named<"main::M", f64>, !sec.named<"main::M", f64>) -> i1
  return %c : i1
}

// PHYS-LABEL: func.func @chained_named(%{{.*}}: f32) -> f32
// PHYS: arith.negf
// PHYS-NOT: unrealized_conversion_cast
func.func @chained_named(%a: !sec.named<"main::R", !sec.named<"main::N", f32>>) -> !sec.named<"main::R", !sec.named<"main::N", f32>> {
  %r = "sec.float.neg"(%a) : (!sec.named<"main::R", !sec.named<"main::N", f32>>) -> !sec.named<"main::R", !sec.named<"main::N", f32>>
  return %r : !sec.named<"main::R", !sec.named<"main::N", f32>>
}
