// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/types/temporal.md § 2.
func.func @days() {
  // expected-error @+1 {{epoch days must be si32}}
  %d, %n = "sec.clock.read_utc"() : () -> (ui32, ui64)
  return
}

// -----

func.func @nanoseconds() {
  // expected-error @+1 {{nanoseconds since midnight must be ui64}}
  %d, %n = "sec.clock.read_utc"() : () -> (si32, si64)
  return
}
