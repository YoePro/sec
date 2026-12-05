// RUN: sec-mlir-opt %s -o /dev/null
// Positive companions: const.int accepts normalized builtin integer results;
// a value defined before the branch dominates both edges of the join.
module {
  func.func @valid_integer() -> i32 {
    %value = "sec.const.int"() <{value = "0"}> : () -> i32
    return %value : i32
  }
  func.func @valid_dominance(%condition: i1) -> i32 {
    %value = arith.constant 1 : i32
    cf.cond_br %condition, ^left, ^join
  ^left:
    cf.br ^join
  ^join:
    return %value : i32
  }
}
