// RUN: sec-mlir-opt %s --sec-verify-places --sec-verify-ownership | FileCheck %s
// Rules: rules/compiler/semantic_ir.md § 28(7); MD-130 §§ 2(3), 4, MD130-44.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = si32, tags = []>]>
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "7", is_mutable = true, sym_name = "global", type = si32}> {sec.static_id = 1 : i32, sec.address_taken = true} : () -> ()
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "pair", type = !pair}> {sec.static_id = 2 : i32, sec.address_taken = true, sec.static_initializer = ["7"]} : () -> ()
  // CHECK-LABEL: func.func @replace
  func.func @replace(%replacement: si32) {
    %root = "sec.place.static"() <{global = @pair, place_root_id = 3 : i32, storage_identity = 2 : i32, address_space = "ordinary"}> : () -> !sec.place<!pair, "rw">
    %field = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!pair, "rw">) -> !sec.place<si32, "rw">
    // CHECK: "sec.own.replace_place"
    "sec.own.replace_place"(%field, %replacement) <{destruction_plan = "int", old_cleanup_action_id = 0 : i32, new_cleanup_action_id = 0 : i32}> : (!sec.place<si32, "rw">, si32) -> ()
    return
  }
  // A permitted copy is a separate SSA value: moving/discarding it does not
  // consume the static owner. No source-spelling test may replace this distinction.
  // CHECK-LABEL: func.func @copy_then_discard
  func.func @copy_then_discard() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 2 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<si32, "rw">
    %copy = "sec.own.copy_from_place"(%root) <{copy_mode = "trivial"}> : (!sec.place<si32, "rw">) -> si32
    %moved = "sec.own.move"(%copy) : (si32) -> si32
    // CHECK: "sec.own.discard"
    "sec.own.discard"(%moved) <{discard_origin = "explicit"}> : (si32) -> ()
    return
  }
}
