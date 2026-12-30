// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-lower-cleanups
// A match that moves one payload and keeps another leaves ownership that only a
// flag can tell apart, which the policy forbids (destruction.md § 11.2(3)-(6)).

!handle = !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
!slot = !sec.union<identity = "main::Slot", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "None", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "Full", kind = "single", payload = !handle, fields = []>, #sec.union_variant<index = 2, name = "Two", kind = "single", payload = !handle, fields = []>]>
module attributes {sec.dialect_version = 14 : i32, sec.destruction_plans = [{id = "destroy:main:struct:Handle", type = !handle, kind = "struct", custom_free = true, free_type = "Handle", free_function = @free}, {id = "destroy:main:union:Slot", type = !slot, kind = "active-variant", variants = [{variant = 1 : i32, plan = "destroy:main:struct:Handle"}, {variant = 2 : i32, plan = "destroy:main:struct:Handle"}]}], sec.ownership_bookkeeping = "forbidden", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["m.sec"]} {
  func.func @free(%v0: !sec.ref_mut<!handle> {sec.reference = {borrow_id = 348 : i32, lifetime_id = 348 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver", origin_storages = [827 : i32]}}) attributes {sec.function_id = "main::@free:Handle()", sec.source_name = "@free:Handle", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["self"]} {
    return
  }
  func.func @sink(%v0: !handle {sec.consuming = true}) attributes {sec.function_id = "main::Sink(main::Handle)", sec.source_name = "Sink", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["h"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 2 : i32, cleanup_scope_id = 320 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!handle) -> ()
    "sec.own.discard"(%v0) <{destruction_plan = "destroy:main:struct:Handle", discard_origin = "explicit"}> {sec.discard_provenance = "explicit"} : (!handle) -> ()
    "sec.cleanup.cancel"() <{cleanup_action_id = 2 : i32, reason = "discarded"}> : () -> ()
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }
  func.func @kept(%v0: !slot {sec.consuming = true}) attributes {sec.function_id = "main::Kept(main::Slot)", sec.source_name = "Kept", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["s"]} {
    // expected-error @+1 {{whether this value is still owned is decided only at run time, which the ownership bookkeeping policy forbids}}
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 6 : i32, cleanup_scope_id = 327 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:union:Slot"}> : (!slot) -> ()
    %v1 = "sec.union.is_variant"(%v0) <{variant = 1 : i32}> : (!slot) -> i1
    cf.cond_br %v1, ^bb2, ^bb3
  ^bb1:
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  ^bb2:
    "sec.cleanup.cancel"() <{cleanup_action_id = 6 : i32, reason = "moved"}> : () -> ()
    %v2 = "sec.union.unwrap_payload"(%v0) <{payloadAction = "move", variant = 1 : i32}> : (!slot) -> !handle
    "sec.cleanup.track_owned"(%v2) <{cleanup_action_id = 7 : i32, cleanup_scope_id = 328 : i32, cleanup_registration_ordinal = 2 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!handle) -> ()
    %v3 = "sec.own.move"(%v2) : (!handle) -> !handle
    "sec.cleanup.cancel"() <{cleanup_action_id = 7 : i32, reason = "transferred"}> : () -> ()
    "sec.call.direct"(%v3) <{callee = @sink}> {sec.argument_actions = ["move"]} : (!handle) -> ()
    "sec.cleanup.run_scope"() <{scope_ids = array<i32: 328>, exit_kind = "fallthrough"}> : () -> ()
    cf.br ^bb1
  ^bb3:
    %v4 = "sec.union.is_variant"(%v0) <{variant = 2 : i32}> : (!slot) -> i1
    cf.cond_br %v4, ^bb4, ^bb5
  ^bb4:
    cf.br ^bb1
  ^bb5:
    %v5 = "sec.union.is_variant"(%v0) <{variant = 0 : i32}> : (!slot) -> i1
    cf.cond_br %v5, ^bb6, ^bb7
  ^bb6:
    cf.br ^bb1
  ^bb7:
    "sec.unreachable"() <{reason = "exhaustive-match-fallthrough"}> {sec.synthesized = true, sec.match_pattern_kind = "union-variant"} : () -> ()
  }
}

// -----

// expected-error @+1 {{sec.ownership_bookkeeping must be the module attribute "forbidden"}}
module attributes {sec.ownership_bookkeeping = "allowed"} {
}
