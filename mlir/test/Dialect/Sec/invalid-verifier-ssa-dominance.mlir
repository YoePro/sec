// RUN: not sec-mlir-opt %s -o /dev/null 2>&1 | FileCheck %s
// Later standard MLIR verifier layers also need independent negative evidence.
module {
  func.func @invalid(%condition: i1) -> i32 {
    cf.cond_br %condition, ^left, ^join
  ^left:
    %value = arith.constant 1 : i32
    cf.br ^join
  ^join:
    return %value : i32
  }
}
// CHECK: error: operand #0 does not dominate this use
