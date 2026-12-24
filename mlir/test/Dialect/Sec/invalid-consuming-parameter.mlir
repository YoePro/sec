// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics

// A forced-consuming parameter owns its argument, whatever its type.
module {
  func.func private @owns(!sec.int {sec.scalar_kind = "int", sec.consuming = true})
}

// -----

module {
  // expected-error @+1 {{sec.consuming = true marks a by-value function parameter}}
  func.func private @borrows(!sec.ref<!sec.int> {sec.consuming = true})
}

// -----

module {
  // expected-error @+1 {{sec.consuming = true marks a by-value function parameter}}
  func.func private @not_marked(!sec.int {sec.consuming = false})
}
