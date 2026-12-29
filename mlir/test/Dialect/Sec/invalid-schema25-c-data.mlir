// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics

// The C data facts of a layout record, and the incomplete C structs of a
// module (sec_mlir_dialect_v25.md § 15).
!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {flexible = 1 : i64}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {bitfields = [{field = 0 : i64, first_bit = 0 : i64, storage = 0 : i64, width = 3 : i64}, {field = 1 : i64, first_bit = 3 : i64, storage = 0 : i64, width = 5 : i64}]}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data flexible must name the final field after another one}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {flexible = 0 : i64}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "3">, tags = []>]>
// expected-error @+1 {{record L1 c_data flexible must name an array of no elements}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {flexible = 1 : i64}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data bitfield lies outside its struct or overlaps another}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {bitfields = [{field = 0 : i64, first_bit = 0 : i64, storage = 0 : i64, width = 3 : i64}, {field = 1 : i64, first_bit = 2 : i64, storage = 0 : i64, width = 5 : i64}]}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data bitfield lies outside its struct or overlaps another}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {bitfields = [{field = 2 : i64, first_bit = 0 : i64, storage = 0 : i64, width = 3 : i64}]}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data bitfield entries need exactly i64 field, first_bit, storage and width}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {bitfields = [{field = 0 : i64}]}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data has an unknown fact}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {other}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{record L1 c_data must be a nonempty dictionary on a complete struct record}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{C data facts require schema 25, module declares schema 24}}
module attributes {sec.dialect_version = 24 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {flexible = 1 : i64}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.incomplete_types = ["main::S"]} {
}

// -----

// expected-error @+1 {{sec.incomplete_types needs unique nonempty identities}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.incomplete_types = ["main::S", "main::S"]} {
}

// -----

// expected-error @+1 {{sec.incomplete_types requires schema 25}}
module attributes {sec.dialect_version = 24 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.incomplete_types = ["main::S"]} {
}

// -----

!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "n", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "d", type = !sec.array<ui8, "0">, tags = []>]>
// expected-error @+1 {{incomplete C struct "main::P" has fields or a layout}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.incomplete_types = ["main::P"], sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 4 : i64, c_data = {flexible = 1 : i64}, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [4 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !p}}} {
}
