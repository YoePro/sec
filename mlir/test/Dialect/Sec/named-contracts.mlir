// RUN: sec-mlir-opt %s --split-input-file --sec-verify-named-contracts | sec-mlir-opt --split-input-file --sec-verify-named-contracts | FileCheck %s
// RUN: sec-mlir-opt %s --split-input-file --sec-verify-named-contracts --sec-lower-named-contract-predicates | FileCheck %s --check-prefix=LOWER

// P22-21..24 (package22 §§ 24, 26; dialect v18 §§ 1-8): schema-18
// named-contract checks and validated construction parse, print
// deterministically, verify and lower to their accepted flags and the
// nominal sec.named.convert on the success edge.

!kind = !sec.enum<identity = "core::ContractKind", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Range", value = "0">, #sec.enum_case<ordinal = 1, name = "In", value = "1">, #sec.enum_case<ordinal = 2, name = "Odd", value = "2">, #sec.enum_case<ordinal = 3, name = "Even", value = "3">, #sec.enum_case<ordinal = 4, name = "MultipleOf", value = "4">, #sec.enum_case<ordinal = 5, name = "Finite", value = "5">, #sec.enum_case<ordinal = 6, name = "Regex", value = "6">, #sec.enum_case<ordinal = 7, name = "MinLen", value = "7">, #sec.enum_case<ordinal = 8, name = "MaxLen", value = "8">, #sec.enum_case<ordinal = 9, name = "ExactLen", value = "9">, #sec.enum_case<ordinal = 10, name = "NotEmpty", value = "10">, #sec.enum_case<ordinal = 11, name = "Unique", value = "11">, #sec.enum_case<ordinal = 12, name = "MinByteLen", value = "12">, #sec.enum_case<ordinal = 13, name = "MaxByteLen", value = "13">, #sec.enum_case<ordinal = 14, name = "ExactByteLen", value = "14">]>
!contract_error = !sec.union<identity = "core::ContractError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Violation", kind = "fields", fields = [#sec.union_field<name = "Kind", type = !kind>, #sec.union_field<name = "DeclarationIndex", type = !sec.uint>]>]>
!conversion_error = !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "InvalidScalar", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "PrecisionLoss", kind = "empty", fields = []>, #sec.union_variant<index = 3, name = "ScaleOverflow", kind = "empty", fields = []>, #sec.union_variant<index = 4, name = "NonFinite", kind = "empty", fields = []>, #sec.union_variant<index = 5, name = "Contract", kind = "single", payload = !contract_error, fields = []>, #sec.union_variant<index = 6, name = "InvalidDomain", kind = "empty", fields = []>]>
!p = !sec.named<"main::P", !sec.int>
!result = !sec.result<!p, !conversion_error>

// A checked conversion with try: Range, then Even; each false edge builds
// ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex }).
// CHECK: sec.named_contracts = {"main::P" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::P"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::P"}]}
// CHECK-LABEL: func.func @convert
// CHECK: "sec.contract.check"(%{{.*}}, %{{.*}}) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::P", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::P", !sec.int>}>
// CHECK: "sec.contract.check"(%{{.*}}, %{{.*}}) <{contract_declaration_index = 1 : i64, contract_kind = "Even"
// CHECK: "sec.contract.validated_named"(%{{.*}}, %{{.*}}, %{{.*}}) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}>
// LOWER-LABEL: func.func @convert(
// LOWER-SAME: %[[X:[^:]*]]: !sec.int, %[[RANGE:[^:]*]]: i1, %[[EVEN:[^:]*]]: i1
// LOWER-NOT: sec.contract
// LOWER: cf.cond_br %[[RANGE]]
// LOWER: cf.cond_br %[[EVEN]]
// LOWER: "sec.named.convert"(%[[X]]) : (!sec.int) -> !sec.named<"main::P", !sec.int>
// LOWER-NOT: sec.contract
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
    %n = "sec.contract.validated_named"(%x, %c0, %c1) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}> : (!sec.int, i1, i1) -> !p
    %ok = "sec.result.ok"(%n) : (!p) -> !result
    return %ok : !result
  }
}

// -----

// Without try the false edge is the ContractFailure panic; a Sema-proven
// contract has no check and stays in the sequence as proven-true; constants,
// prevalidated defaults and widening from a derived type need no check.
// CHECK-LABEL: func.func @panics
// CHECK: "sec.fail.panic"() <{reason = "ContractFailure"}>
// CHECK: "sec.contract.validated_named"
// CHECK-LABEL: func.func @proven
// CHECK: {index = 0 : i64, kind = "Range", proof = "proven-true"}, {index = 1 : i64, kind = "Odd", proof = "runtime-check"}
// CHECK-LABEL: func.func @nominal
// CHECK: {sec.contract_proof = "prevalidated-default"}
// LOWER-LABEL: func.func @panics
// LOWER-NOT: sec.contract.
// LOWER: "sec.named.convert"
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Q" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Q"}], "main::R" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::R"}, {declaration_index = 1 : i64, kind = "Odd", origin = "main::R"}]}} {
  func.func @panics(%x: !sec.int, %ok: i1) -> !sec.named<"main::Q", !sec.int> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "Range", contract_origin_type = "main::Q", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Q", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::Q", !sec.int>
    return %q : !sec.named<"main::Q", !sec.int>
  }
  func.func @proven(%x: !sec.int, %odd: i1) -> !sec.named<"main::R", !sec.int> {
    %c = "sec.contract.check"(%x, %odd) <{contract_declaration_index = 1 : i64, contract_kind = "Odd", contract_origin_type = "main::R", contract_predicate_plan_id = 1 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::R", !sec.int>}> : (!sec.int, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %r = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "proven-true"}, {index = 1 : i64, kind = "Odd", proof = "runtime-check"}]}> : (!sec.int, i1) -> !sec.named<"main::R", !sec.int>
    return %r : !sec.named<"main::R", !sec.int>
  }
  func.func @nominal(%d: !sec.named<"main::D", !sec.named<"main::Q", !sec.int>>, %x: !sec.int) -> (!sec.named<"main::Q", !sec.int>, !sec.named<"main::Q", !sec.int>, !sec.named<"main::Q", !sec.int>) {
    %c = "sec.const.int"() <{value = "42"}> : () -> !sec.int
    %constant = "sec.named.convert"(%c) : (!sec.int) -> !sec.named<"main::Q", !sec.int>
    %default = "sec.named.convert"(%x) {sec.contract_proof = "prevalidated-default"} : (!sec.int) -> !sec.named<"main::Q", !sec.int>
    %widened = "sec.named.convert"(%d) : (!sec.named<"main::D", !sec.named<"main::Q", !sec.int>>) -> !sec.named<"main::Q", !sec.int>
    return %constant, %default, %widened : !sec.named<"main::Q", !sec.int>, !sec.named<"main::Q", !sec.int>, !sec.named<"main::Q", !sec.int>
  }
}

// -----

// Membership compares the whole value, so it applies to a fixed array too
// (contracts.md § 5(3)).
// CHECK-LABEL: func.func @array_member
// CHECK: contract_kind = "In"
// LOWER-LABEL: func.func @array_member
// LOWER-NOT: sec.contract.
// LOWER: "sec.named.convert"
module attributes {sec.dialect_version = 18 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.named_contracts = {"main::Pair" = [{declaration_index = 0 : i64, kind = "In", origin = "main::Pair"}]}} {
  func.func @array_member(%x: !sec.array<!sec.int, "2">, %ok: i1) -> !sec.named<"main::Pair", !sec.array<!sec.int, "2">> {
    %c = "sec.contract.check"(%x, %ok) <{contract_declaration_index = 0 : i64, contract_kind = "In", contract_origin_type = "main::Pair", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check", contract_target = !sec.named<"main::Pair", !sec.array<!sec.int, "2">>}> : (!sec.array<!sec.int, "2">, i1) -> i1
    cf.cond_br %c, ^passed, ^failed
  ^failed:
    "sec.fail.panic"() <{reason = "ContractFailure"}> : () -> ()
  ^passed:
    %q = "sec.contract.validated_named"(%x, %c) <{contract_sequence = [{index = 0 : i64, kind = "In", proof = "runtime-check"}]}> : (!sec.array<!sec.int, "2">, i1) -> !sec.named<"main::Pair", !sec.array<!sec.int, "2">>
    return %q : !sec.named<"main::Pair", !sec.array<!sec.int, "2">>
  }
}
