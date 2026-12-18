// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics

// P22-24 (package22 §§ 24, 26; dialect v18 §§ 1-8): structural negatives of
// the schema-18 named-contract operations and their module table.

!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>

// A check exists only from schema 18.
module attributes {sec.dialect_version = 17 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @old(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{requires a schema-18 module}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Unknown predicate kinds are rejected.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @unknown(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{has unknown or unresolved contract kind "Bogus"}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Bogus", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Regex has no resolved semantics before MD-010: no check may accept it.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @regex(%x: !sec.string, %ok: i1) -> !sec.named<"main::T", !sec.string> {
  // expected-error@+1 {{has unknown or unresolved contract kind "Regex"}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Regex", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::T", !sec.string>}> : (!sec.string, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.string, i1) -> !sec.named<"main::T", !sec.string>
    return %q : !sec.named<"main::T", !sec.string>
  }
}

// -----

// Unique applies only to fixed arrays.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @unique(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{contract kind Unique does not apply to the carrier}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Unique", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Byte lengths apply only to strings, not to another collection family.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @bytes(%x: !sec.array<!sec.int, "3">, %ok: i1) -> !sec.named<"main::A", !sec.array<!sec.int, "3">> {
  // expected-error@+1 {{contract kind MinByteLen does not apply to the carrier}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "MinByteLen", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::A", !sec.array<!sec.int, "3">>}> : (!sec.array<!sec.int, "3">, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.array<!sec.int, "3">, i1) -> !sec.named<"main::A", !sec.array<!sec.int, "3">>
    return %q : !sec.named<"main::A", !sec.array<!sec.int, "3">>
  }
}

// -----

// The checked value is the carrier of the target.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @carrier(%x: !sec.uint, %y: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{checks a value of the carrier of its target}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.uint, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%y, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// A proven contract has no check.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @proven(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{contract_proof must be runtime-check}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "proven-true", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// The sequence lists every effective contract in order.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @reordered(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{sequence entry 0 is missing, duplicated or reordered}}
    %q = "sec.contract.validated_named"(%x, %d, %c) <{contract_sequence = [{index = 1 : i64, kind = "Even", proof = "runtime-check"}, {index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// A runtime entry names the check of its own contract.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @misattributed(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{runtime sequence entry 0 does not name the check of that contract}}
    %q = "sec.contract.validated_named"(%x, %d, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Every check guards the constructed value.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @other_value(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{runtime sequence entry 0 checked another value}}
    %q = "sec.contract.validated_named"(%y, %c, %d) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Every runtime entry has its check operand.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @missing_check(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{runtime sequence entry 1 has no check operand}}
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// No check operand is left unaccounted for.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @extra_check(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{has more check operands than runtime sequence entries}}
    %q = "sec.contract.validated_named"(%x, %c, %d) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "proven-true"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Only runtime checks and Sema proofs discharge a contract.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @assumed(%x: !sec.int, %y: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{sequence entry 1 has proof "assumed"}}
    %q = "sec.contract.validated_named"(%x, %c, %d) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "assumed"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Each declaring type lists a declaration index once.
// expected-error@+1 {{has a negative or duplicate origin declaration index}}
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 0 : i64, kind = "Even", origin = "main::Q"}]}} {
}

// -----

// The table admits no unresolved kind.
// expected-error@+1 {{has unknown or unresolved contract kind "Regex"}}
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::T" = [{declaration_index = 0 : i64, kind = "Regex", origin = "main::T"}]}} {
}

// -----

// The table exists only from schema 18.
// expected-error@+1 {{sec.named_contracts requires a schema-18 module}}
module attributes {sec.dialect_version = 17 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
}

// -----

// Only a prevalidated default carries a contract proof.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @proof(%x: !sec.int) -> !sec.int {
  // expected-error@+1 {{sec.contract_proof is "prevalidated-default" on sec.named.convert}}
    %y = "sec.int.unary_plus"(%x) {sec.contract_proof = "prevalidated-default"} : (!sec.int) -> !sec.int
    return %y : !sec.int
  }
}
