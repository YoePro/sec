// RUN: not sec-mlir-opt %s -o /dev/null 2>&1 | FileCheck %s
// The integer operation verifier must reject a builtin floating value where the Sec integer
// operation requires an integer result; a generic parser failure is not this oracle.
module {
  func.func @invalid() -> f32 {
    %value = "sec.const.int"() <{value = "0"}> : () -> f32
    return %value : f32
  }
}
// CHECK: error: 'sec.const.int' op result must have a Sec integer semantic type
