// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics
// MD-114 § 7: an operation that does not bound the value proves nothing.
module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @short_shift(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "4"}> : () -> ui8
    %s, %sf, %se = "sec.int.shift_checked"(%v, %c) <{kind = "right_unsigned"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    // expected-error@+1 {{not established by replacement SSA}}
    %r = "sec.register.update"(%x, %s) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}

// -----

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @dynamic_shift(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %s, %sf, %se = "sec.int.shift_checked"(%v, %w) <{kind = "right_unsigned"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    // expected-error@+1 {{not established by replacement SSA}}
    %r = "sec.register.update"(%x, %s) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}

// -----

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @small_divisor(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "31"}> : () -> ui8
    %q, %qf, %qe = "sec.int.binary_checked"(%v, %c) <{kind = "divide"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    // expected-error@+1 {{not established by replacement SSA}}
    %r = "sec.register.update"(%x, %q) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}

// -----

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @large_modulus(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "9"}> : () -> ui8
    %q, %qf, %qe = "sec.int.binary_checked"(%v, %c) <{kind = "remainder"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    // expected-error@+1 {{not established by replacement SSA}}
    %r = "sec.register.update"(%x, %q) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}

// -----

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "registers", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.registers = [#sec.register_def<identity = "m::R", width = 3, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "Bits", offset = 0, width = 3, type = ui8, access = "read-write", shadow = false, reserved = false>]>]} {
  func.func @zero_divisor(%x: !sec.register<"m::R">, %v: ui8, %w: ui8) -> !sec.register<"m::R"> {
    %c = "sec.const.int"() <{value = "0"}> : () -> ui8
    %q, %qf, %qe = "sec.int.binary_checked"(%v, %c) <{kind = "divide"}> : (ui8, ui8) -> (ui8, i1, !sec.arithmetic_failure_reason)
    // expected-error@+1 {{not established by replacement SSA}}
    %r = "sec.register.update"(%x, %q) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "interval", low = "0", high = "7">} : (!sec.register<"m::R">, ui8) -> !sec.register<"m::R">
    return %r : !sec.register<"m::R">
  }
}
