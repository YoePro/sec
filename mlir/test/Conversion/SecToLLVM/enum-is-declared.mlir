// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s

// A closed enum value from a runtime integer (enums.md § 12.3): the declared
// values are tested as ranges, an alias adds none, and the converted value is
// the tested carrier on the true edge.
!State = !sec.enum<identity = "main::State", underlying = ui8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Off", value = "0">, #sec.enum_case<ordinal = 1, name = "On", value = "1">, #sec.enum_case<ordinal = 2, name = "Active", value = "1">, #sec.enum_case<ordinal = 3, name = "Lost", value = "7">]>
module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @read(%raw: ui8) -> !State {
    %declared = "sec.enum.is_declared"(%raw) <{enum_type = !State}> : (ui8) -> i1
    cf.cond_br %declared, ^yes, ^no
  ^yes:
    %state = "sec.enum.from_integer"(%raw) : (ui8) -> !State
    return %state : !State
  ^no:
    %off = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !State
    return %off : !State
  }
}
// CHECK-LABEL: llvm.func hidden @read
// CHECK-SAME: (%[[RAW:.*]]: i8) -> i8
// CHECK: llvm.icmp "uge" %[[RAW]]
// CHECK: llvm.icmp "ule" %[[RAW]]
// CHECK: llvm.icmp "eq" %[[RAW]]
// CHECK: llvm.cond_br
// CHECK: llvm.return %[[RAW]] : i8
// CHECK-NOT: sec.enum
