// RUN: sec-mlir-opt %s --split-input-file --sec-verify-named-contracts --verify-diagnostics

// P22-23/24 (package22 § 26; dialect v18 §§ 3-8): --sec-verify-named-contracts
// rejects missing or misattributed plans, swapped edges, wrong violation
// payloads and error substitution, reused checks, reordered checks, failure
// edges into the construction, unchecked nominal construction and checks
// before intrinsic success.

// A check names a plan of the module table.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
  // expected-error@+1 {{has no sec.named_contracts plan}}
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Z", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Z", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "proven-true"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// The predicate plan ordinal is in range.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
  // expected-error@+1 {{predicate plan 2 is out of range}}
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 2 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "proven-true"}]}> : (!sec.int, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// A check is not misattributed to another contract of the plan.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
  // expected-error@+1 {{kind, origin or declaration index does not match predicate plan 0}}
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "proven-true"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// The declaring type and declaration index are those of the plan.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
  // expected-error@+1 {{kind, origin or declaration index does not match predicate plan 1}}
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// Branch polarity: the false edge is the violation.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
  // expected-error@+1 {{violation edge neither panics with ContractFailure nor builds ContractError.Violation}}
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_failed, ^range_passed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// The violation carries the check's declaration index.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
  // expected-error@+1 {{violation payload does not carry Even at declaration index 1}}
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// The violation carries the check's ContractKind.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
  // expected-error@+1 {{violation payload does not carry Even at declaration index 1}}
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 2 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// A contract failure is never substituted by another ConversionError variant.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
  // expected-error@+1 {{violation edge builds ConversionError.OutOfRange; a contract failure is ConversionError.Contract(Violation)}}
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_e = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_e = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_e = "sec.union.construct"(%k_e, %i_e) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_e = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 0 : i32}> : () -> !conversion_error
    cf.br ^failed(%e_e : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// Without try the violation panics with ContractFailure only.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @panics(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{violation edge panics with }}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "IntegerOverflow"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// A check guards one branch; its result is not reused as another condition.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @twice(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{result must guard exactly one cf.cond_br ending its block}}
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    cf.cond_br %c, ^built, ^dead
  ^dead:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^built:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Non-equivalent checks run in effective order.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Q"}]}} {
  func.func @reordered(%x: !sec.int, %ok: i1, %ok2: i1) -> !sec.named<"main::Q", !sec.int> {
    %d = "sec.contract.check"(%x, %ok2) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::Q", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %d, ^next, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^next:
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed2
  ^failed2:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
  // expected-error@+1 {{contract 1 is checked before the success of an earlier contract}}
    %q = "sec.contract.validated_named"(%x, %c, %d) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// The failure edge never enters the nominal construction.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @undominated(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    %k = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v = "sec.union.construct"(%k, %i) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    cf.br ^join
  ^passed:
    cf.br ^join
  ^join:
  // expected-error@+1 {{is not dominated by the success edge of contract 0}}
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// A runtime value never enters a constrained type unchecked.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}]}} {
  func.func @unchecked(%x: !sec.int) -> !sec.named<"main::Q", !sec.int> {
  // expected-error@+1 {{unchecked nominal construction of constrained}}
    %q = "sec.named.convert"(%x) : (!sec.int) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Contract checks run only after intrinsic conversion success.
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::S" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::S"}]}} {
  func.func @intrinsic(%x: !sec.int, %ok: i1) -> !sec.named<"main::S", si8> {
    %cand, %failed = "sec.numeric.convert_checked"(%x) <{failure = "OutOfRange"}> : (!sec.int) -> (si8, i1)
  // expected-error@+1 {{checks an intrinsic conversion candidate before its success edge}}
    %c = "sec.contract.check"(%cand, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::S", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::S", si8>}> : (si8, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%cand, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (si8, i1) -> !sec.named<"main::S", si8>
    return %q : !sec.named<"main::S", si8>
  }
}

// -----

// The sequence lists exactly the plan's contracts.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
  // expected-error@+1 {{sequence does not list the contract plan of}}
    %n = "sec.contract.validated_named"(%x, %c0) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// The sequence kinds are the plan's kinds.
!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}} {
  func.func @convert(%x: !sec.int, %range_ok: i1, %even_ok: i1) -> !result {
    %c0 = "sec.contract.check"(%x, %range_ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c0, ^range_passed, ^range_failed
  ^range_failed:
    %k_range_failed = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !kind
    %i_range_failed = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    %v_range_failed = "sec.union.construct"(%k_range_failed, %i_range_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_range_failed = "sec.union.construct"(%v_range_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_range_failed : !conversion_error)
  ^range_passed:
    %c1 = "sec.contract.check"(%x, %even_ok) <{contract_declaration_index = 1 : i64, contract_kind = "Even", contract_origin_type = "main::P", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !p}> : (!sec.int, i1) -> i1
    cf.cond_br %c1, ^even_passed, ^even_failed
  ^even_failed:
    %k_even_failed = "sec.enum.constant"() <{caseOrdinal = 3 : i32}> : () -> !kind
    %i_even_failed = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %v_even_failed = "sec.union.construct"(%k_even_failed, %i_even_failed) <{fieldNames = ["Kind", "DeclarationIndex"], payloadActions = ["copy-trivial", "copy-trivial"], variant = 0 : i32}> : (!kind, !sec.uint) -> !contract_error
    %e_even_failed = "sec.union.construct"(%v_even_failed) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 5 : i32}> : (!contract_error) -> !conversion_error
    cf.br ^failed(%e_even_failed : !conversion_error)
  ^failed(%e: !conversion_error):
    %r = "sec.result.err"(%e) : (!conversion_error) -> !result
    return %r : !result
  ^even_passed:
  // expected-error@+1 {{sequence kinds do not match the contract plan of}}
    %n = "sec.contract.validated_named"(%x, %c0) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Odd", proof = "proven-true"}]}> : (!sec.int, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}
