// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics

// A register static holds its stored bytes: exactly ceil(N/8) of them, each an
// unsigned byte (layout.md § 17(6)-(8); registers.md § 8).

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // expected-error@+1 {{register static initializer lists every stored byte}}
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18"]} : () -> ()
}

// -----

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // expected-error@+1 {{register static initializer component must be a byte}}
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18", "256"]} : () -> ()
}

// -----

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // expected-error@+1 {{register static initializer lists every stored byte}}
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18", "52", "0"]} : () -> ()
}

// -----

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // expected-error@+1 {{register static initializer component must be a byte}}
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18", true]} : () -> ()
}
