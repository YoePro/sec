// RUN: sec-mlir-opt %s --sec-lower-integer-enums | FileCheck %s
// Rules: rules/memory/layout.md § 14(6). A bodiless function keeps the
// signedness of an enum carrier it takes or returns.
module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK: func.func private @turn(si8 {sec.scalar_kind = "int8"}) -> (si8 {sec.scalar_kind = "int8"})
  func.func private @turn(!sec.enum<identity = "main::Level", underlying = si8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Cold", value = "-10">, #sec.enum_case<ordinal = 1, name = "Hot", value = "90">]>) -> !sec.enum<identity = "main::Level", underlying = si8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Cold", value = "-10">, #sec.enum_case<ordinal = 1, name = "Hot", value = "90">]> attributes {sec.function_id = "lib::Turn(lib::Level)", sec.source_name = "Turn", sec.extern = false, sec.imported = true, sec.unsafe = false, sec.parameter_names = ["l"]}
}
