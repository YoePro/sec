// RUN: sec-mlir-opt %s --split-input-file --sec-check-lowering-support --verify-diagnostics
// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= --verify-diagnostics
// P20-28: incomplete materialization fails at track entry, with no fallback.
func.func @legacy_literal() -> f64 {
  // expected-error@+1 {{[unsupported-lowering] sec.const.float requires canonical bits before native lowering}}
  %v = "sec.const.float"() {lexeme = "1.25"} : () -> f64
  return %v : f64
}
// -----
func.func @checked_float_conversion_not_admitted(%x: f64) -> si32 {
  // expected-error@+1 {{admits only builtin Sec integer operand and candidate types}}
  %v, %failed = "sec.numeric.convert_checked"(%x) {failure = "OutOfRange"} : (f64) -> (si32, i1)
  return %v : si32
}
// -----
// Float-to-bool is sec.float.to_bool, never an exact numeric conversion
// (P20 § 55); exact float conversions themselves are admitted since P20.
func.func @float_to_bool_not_admitted(%x: f64) -> i1 {
  // expected-error@+1 {{admits only builtin Sec integer and float operand and result types}}
  %v = "sec.numeric.convert_exact"(%x) {sec.conversion_proof = {basis = "source-domain", plan_pointer_width = 0 : i32}} : (f64) -> i1
  return %v : i1
}
