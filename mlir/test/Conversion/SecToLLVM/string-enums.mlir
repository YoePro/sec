// RUN: sec-mlir-opt %s --split-input-file --sec-lower-integer-enums | FileCheck %s
// Rules: rules/declarations/enums.md §§ 12.5-12.6, 13, 19.

!program = !sec.enum<identity = "main::P", underlying = !sec.string, representation = "string", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "One", value = "one">, #sec.enum_case<ordinal = 1, name = "Alias", value = "one">, #sec.enum_case<ordinal = 2, name = "None", value = "">]>

// A constant is its declared text, and equality is content equality.
// CHECK-LABEL: func.func @differs
// CHECK-SAME: (%[[P:.*]]: !sec.string) -> i1
// CHECK: %[[ONE:.*]] = "sec.const.string"() <{value = "one"}>
// CHECK: %[[EQ:.*]] = "sec.string.equals"(%[[P]], %[[ONE]])
// CHECK: arith.xori %[[EQ]]
func.func @differs(%p: !program) -> i1 {
  %one = "sec.enum.constant"() <{caseOrdinal = 1 : i32}> : () -> !program
  %ne = "sec.enum.cmp"(%p, %one) <{predicate = "ne"}> : (!program, !program) -> i1
  return %ne : i1
}

// Admission compares each distinct declared text once; the enum is the string.
// CHECK-LABEL: func.func @admit
// CHECK-COUNT-2: "sec.string.equals"
// CHECK-NOT: "sec.string.equals"
// CHECK: cf.cond_br
// CHECK: return %{{.*}} : !sec.string
func.func @admit(%text: !sec.string) -> !sec.string {
  %known = "sec.enum.is_declared"(%text) <{enum_type = !program}> : (!sec.string) -> i1
  cf.cond_br %known, ^yes, ^no
^yes:
  %p = "sec.enum.from_string"(%text) : (!sec.string) -> !program
  %back = "sec.enum.to_string"(%p) : (!program) -> !sec.string
  return %back : !sec.string
^no:
  return %text : !sec.string
}

// A string whose possible values are all proven declared needs no test.
// CHECK-LABEL: func.func @proven
// CHECK-NOT: "sec.string.equals"
// CHECK: return %{{.*}} : !sec.string
func.func @proven(%text: !sec.string) -> !program {
  %p = "sec.enum.from_string"(%text) <{proven = ["", "one"]}> : (!sec.string) -> !program
  return %p : !program
}
