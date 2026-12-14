// RUN: sec-mlir-opt %s -split-input-file --sec-verify-ownership -verify-diagnostics

// P19 sections 6, 84, 158; copy_move.md section 4.1: owning wrappers do not
// make Arena copyable. Deliberately omit destruction plans: intrinsic owner
// classification must not depend on optional/forged metadata. Each copy path
// is checked independently, including a zero-length, move-only array.

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @named_value(%v: !named) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!named) -> !named
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @named_place(%v: !sec.place<!named, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!named, "ro">) -> !named
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @named_read(%v: !sec.place<!named, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!named, "ro">) -> !named
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @distinct_value(%v: !distinct) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!distinct) -> !distinct
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @distinct_place(%v: !sec.place<!distinct, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!distinct, "ro">) -> !distinct
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @distinct_read(%v: !sec.place<!distinct, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!distinct, "ro">) -> !distinct
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @one_value(%v: !one) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!one) -> !one
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @one_place(%v: !sec.place<!one, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!one, "ro">) -> !one
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @one_read(%v: !sec.place<!one, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!one, "ro">) -> !one
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @zero_value(%v: !zero) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!zero) -> !zero
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @zero_place(%v: !sec.place<!zero, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!zero, "ro">) -> !zero
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @zero_read(%v: !sec.place<!zero, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!zero, "ro">) -> !zero
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @holder_value(%v: !holder) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!holder) -> !holder
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @holder_place(%v: !sec.place<!holder, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!holder, "ro">) -> !holder
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @holder_read(%v: !sec.place<!holder, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!holder, "ro">) -> !holder
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @result_value(%v: !result) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!result) -> !result
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @result_place(%v: !sec.place<!result, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!result, "ro">) -> !result
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @result_read(%v: !sec.place<!result, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!result, "ro">) -> !result
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @union_value(%v: !union) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!union) -> !union
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @union_place(%v: !sec.place<!union, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!union, "ro">) -> !union
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @union_read(%v: !sec.place<!union, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!union, "ro">) -> !union
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @nested_value(%v: !nested) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!nested) -> !nested
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @nested_place(%v: !sec.place<!nested, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy_from_place"(%v) <{copy_mode = "trivial"}> : (!sec.place<!nested, "ro">) -> !nested
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @nested_read(%v: !sec.place<!nested, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%v) <{action = "copy-trivial"}> : (!sec.place<!nested, "ro">) -> !nested
    return
  }
}
