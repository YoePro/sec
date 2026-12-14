// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package14.md §§ 25-27,
// sec-mlir-dialect_package17.md § 65, default_values.md §§ 37, 49: the
// template form of sec.array.default consumes the one built default of a
// non-trivial element and constructs every element from it.

// CHECK-LABEL: func.func @template
// CHECK: "sec.array.default"(%{{.*}}) : (!sec.dynamic_array<i64>) -> !sec.array<!sec.dynamic_array<i64>, "2">
module {
  func.func @template(%element: !sec.dynamic_array<i64>) -> !sec.array<!sec.dynamic_array<i64>, "2"> {
    %value = "sec.array.default"(%element) : (!sec.dynamic_array<i64>) -> !sec.array<!sec.dynamic_array<i64>, "2">
    return %value : !sec.array<!sec.dynamic_array<i64>, "2">
  }
}

// -----

module {
  func.func @element_type(%element: i64) -> !sec.array<i32, "2"> {
    // expected-error@+1 {{element default must have the result element type}}
    %value = "sec.array.default"(%element) : (i64) -> !sec.array<i32, "2">
    return %value : !sec.array<i32, "2">
  }
}

// -----

module {
  func.func @zero_length(%element: i32) -> !sec.array<i32, "0"> {
    // expected-error@+1 {{a zero-length array default constructs no element and takes no element default}}
    %value = "sec.array.default"(%element) : (i32) -> !sec.array<i32, "0">
    return %value : !sec.array<i32, "0">
  }
}
