// RUN: sec-mlir-opt %s --sec-verify-arenas --sec-verify-ownership --cse --canonicalize --symbol-dce | sec-mlir-opt | FileCheck %s
// MD-136 / arena.md section 131(3)-(4): each invocation creates fresh domains.
// CSE must retain repeated constructors even with identical factory and extent.
// CHECK: func.func private @factory
// CHECK: "sec.arena.create_default"
// CHECK-LABEL: func.func @caller
// CHECK-COUNT-2: "sec.array.default_each"

!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "first", type = !sec.array<!sec.arena, "5000">, tags = []>, #sec.struct_field<ordinal = 1, name = "second", type = !sec.array<!sec.arena, "5000">, tags = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    "func.return"(%a) {sec.return_action = "move"} : (!sec.arena) -> ()
  }
  func.func @caller() -> !pair {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %pair = "sec.struct.construct"(%a, %b) <{field_actions = ["construct-direct", "construct-direct"], field_origins = ["default", "default"]}> : (!sec.array<!sec.arena, "5000">, !sec.array<!sec.arena, "5000">) -> !pair
    "func.return"(%pair) {sec.return_action = "move"} : (!pair) -> ()
  }
}
