// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-lower-to-llvm=entry=

// An untested integer never becomes a closed enum value (enums.md § 12.3).
!State = !sec.enum<identity = "main::State", underlying = ui8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Off", value = "0">, #sec.enum_case<ordinal = 1, name = "Lost", value = "7">]>
module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unguarded(%raw: ui8) -> !State {
    // expected-error@+1 {{does not lower 'sec.enum.from_integer' yet}}
    %state = "sec.enum.from_integer"(%raw) : (ui8) -> !State
    return %state : !State
  }
}
// -----
!State = !sec.enum<identity = "main::State", underlying = ui8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Off", value = "0">, #sec.enum_case<ordinal = 1, name = "Lost", value = "7">]>
module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @wrong_edge(%raw: ui8) -> !State {
    %declared = "sec.enum.is_declared"(%raw) <{enum_type = !State}> : (ui8) -> i1
    cf.cond_br %declared, ^yes, ^no
  ^yes:
    %off = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !State
    return %off : !State
  ^no:
    // expected-error@+1 {{does not lower 'sec.enum.from_integer' yet}}
    %state = "sec.enum.from_integer"(%raw) : (ui8) -> !State
    return %state : !State
  }
}
// -----
module {
  func.func @not_closed(%raw: ui8) -> i1 {
    // expected-error@+1 {{enum_type must be a closed !sec.enum}}
    %declared = "sec.enum.is_declared"(%raw) <{enum_type = ui8}> : (ui8) -> i1
    return %declared : i1
  }
}
