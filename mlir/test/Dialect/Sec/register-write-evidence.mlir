// RUN: sec-mlir-opt %s | FileCheck %s
// MD-114 § 7: a shift, division, remainder or mask by a represented value
// bounds the replacement of a register field.
// CHECK-COUNT-5: "sec.register.update"
module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @shift(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "5"}> : () -> ui8
    %s, %sf, %se = "sec.int.shift_checked"(%v, %c) <{kind = "right_unsigned"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    %r = "sec.register.update"(%x, %s) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
  func.func @divide(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "32"}> : () -> ui8
    %q, %qf, %qe = "sec.int.binary_checked"(%v, %c) <{kind = "divide"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    %r = "sec.register.update"(%x, %q) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
  func.func @remainder(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "8"}> : () -> ui8
    %q, %qf, %qe = "sec.int.binary_checked"(%v, %c) <{kind = "remainder"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    %r = "sec.register.update"(%x, %q) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
  func.func @masked_shift(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %m = "sec.const.int"() <{value = "31"}> : () -> ui8
    %c = "sec.const.int"() <{value = "2"}> : () -> ui8
    %a = "sec.int.bitwise"(%v, %m) <{kind = "and"}> : (ui8, ui8) -> ui8
    %s, %sf, %se = "sec.int.shift_checked"(%a, %c) <{kind = "right_unsigned"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    %r = "sec.register.update"(%x, %s) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
  func.func @mask_of_shift(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "5"}> : () -> ui8
    %s, %sf, %se = "sec.int.shift_checked"(%v, %c) <{kind = "right_unsigned"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    %a = "sec.int.bitwise"(%s, %w) <{kind = "and"}> : (ui8, ui8) -> ui8
    %r = "sec.register.update"(%x, %a) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}
