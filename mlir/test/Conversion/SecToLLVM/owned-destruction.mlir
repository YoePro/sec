// RUN: sec-mlir-opt %s --sec-lower-cleanups --sec-lower-destruction | FileCheck %s
// Rules: rules/memory/destruction.md §§ 6-13, 16-17; P17 §§ 19-27, 38-44; P18 §§ 28-31.
// An owner of several Arenas is destroyed by one private function per plan:
// a struct runs its owned fields, a union only its active payload, an owning
// array its elements in reverse order. A field that moved out on the path to a
// cleanup is left alone there; where paths with and without the move join, one
// i1 flag for that field remains and the cleanup tests it.

!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "memory", type = !sec.arena, tags = []>]>
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "left", type = !holder, tags = []>, #sec.struct_field<ordinal = 1, name = "right", type = !holder, tags = []>]>
!store = !sec.union<identity = "main::Store", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "None", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "Held", kind = "single", payload = !holder, fields = []>]>

module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16,ptr64:8]/a[unresolved]/p24-resolver-6-arena-value", sec.layout_plan_id = "Pe5372e959ecc8ce6", sec.layouts = {L1 = {admission = "proof", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], field_sizes = [8 : i64, 32 : i64], kind = "struct", obligations = ["descriptor-invariant", "element-backing-proof"], proof = "resolved", size = 40 : i64, stride = 40 : i64, type = !holder}, L2 = {admission = "proof", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 40 : i64], field_sizes = [40 : i64, 40 : i64], kind = "struct", obligations = ["descriptor-invariant", "element-backing-proof"], proof = "resolved", size = 80 : i64, stride = 80 : i64, type = !pair}}, sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}, {id = "destroy:main:struct:Holder", type = !holder, kind = "struct", fields = [{field = 1 : i32, plan = "destroy::struct:Arena"}]}, {id = "destroy:main:struct:Pair", type = !pair, kind = "struct", fields = [{field = 1 : i32, plan = "destroy:main:struct:Holder"}, {field = 0 : i32, plan = "destroy:main:struct:Holder"}]}, {id = "destroy:main:union:Store", type = !store, kind = "active-variant", variants = [{variant = 1 : i32, plan = "destroy:main:struct:Holder"}]}, {id = "destroy:array:dynamic:main:struct:Holder", type = !sec.dynamic_array<!holder>, kind = "dynamic-array", element = "destroy:main:struct:Holder", backing = ["destroy-elements-reverse", "end-domain", "reclaim-per-allocation-plan"]}], sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["lit1.sec"]} {
  // CHECK-LABEL: func.func @take(
  // CHECK: call @__sec_destroy_0(%arg0)
  func.func @take(%v0: !holder) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Take(main::Holder)", sec.source_name = "Take", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["value"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 2 : i32, cleanup_scope_id = 320 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Holder"}> : (!holder) -> ()
    %v1 = "sec.struct.extract"(%v0) <{action = "copy-trivial", field = 0 : i32}> : (!holder) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v1 : !sec.int
  }
  // CHECK-LABEL: func.func @sometimes(
  // CHECK-NOT: llvm.alloca
  // CHECK: cf.cond_br %arg1, ^{{bb[0-9]+}}, ^[[WHOLE:bb[0-9]+]]
  // CHECK: "sec.own.move_from_place"
  // CHECK: sec.call.direct
  // CHECK: "sec.place.field"(%{{.*}}) <{field = 1 : i32}>
  // CHECK: call @__sec_destroy_0
  // CHECK-NOT: call @__sec_destroy_0
  // CHECK: return
  // CHECK: ^[[WHOLE]]:
  // CHECK: "sec.place.field"(%{{.*}}) <{field = 1 : i32}>
  // CHECK: call @__sec_destroy_0
  // CHECK: "sec.place.field"(%{{.*}}) <{field = 0 : i32}>
  // CHECK: call @__sec_destroy_0
  func.func @sometimes(%v0: !pair, %v1: i1 {sec.scalar_kind = "bool"}) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Sometimes(main::Pair,bool)", sec.source_name = "Sometimes", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["pair", "flag"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 3 : i32, cleanup_scope_id = 321 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Pair"}> : (!pair) -> ()
    %v2 = "sec.own.move"(%v0) {sec.layout = #sec.layout<id = 2, plan = "Pe5372e959ecc8ce6">} : (!pair) -> !pair
    "sec.cleanup.cancel"() <{cleanup_action_id = 3 : i32, reason = "moved"}> : () -> ()
    %s1 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "both", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!pair>
    %v3 = "sec.place.storage"(%s1) <{place_root_id = 338 : i32, storage_identity = 330 : i32, address_space = "ordinary"}> : (!sec.storage<!pair>) -> !sec.place<!pair, "rw">
    "sec.own.initialize_place"(%v3, %v2) : (!sec.place<!pair, "rw">, !pair) -> ()
    "sec.cleanup.track_owned"(%v3) <{cleanup_action_id = 4 : i32, cleanup_scope_id = 321 : i32, cleanup_registration_ordinal = 2 : i32, destruction_plan = "destroy:main:struct:Pair"}> : (!sec.place<!pair, "rw">) -> ()
    cf.cond_br %v1, ^bb1, ^bb2 
  ^bb1:
    %v4 = "sec.place.storage"(%s1) <{place_root_id = 338 : i32, storage_identity = 330 : i32, address_space = "ordinary"}> : (!sec.storage<!pair>) -> !sec.place<!pair, "rw">
    %v5 = "sec.place.field"(%v4) <{field = 0 : i32}> : (!sec.place<!pair, "rw">) -> !sec.place<!holder, "rw">
    %v6 = "sec.own.move_from_place"(%v5) {sec.layout = #sec.layout<id = 1, plan = "Pe5372e959ecc8ce6">} : (!sec.place<!holder, "rw">) -> !holder
    %v7 = "sec.call.direct"(%v6) <{callee = @take}> {sec.argument_actions = ["move"]} : (!holder) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v7 : !sec.int
  ^bb2:
    %v8 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v8 : !sec.int
  }
  // CHECK-LABEL: func.func @joined(
  // CHECK: %[[GONE:.*]] = llvm.alloca
  // CHECK-NOT: llvm.alloca
  // CHECK: "sec.own.move_from_place"
  // CHECK-NEXT: %[[MOVED:.*]] = arith.constant true
  // CHECK-NEXT: llvm.store %[[MOVED]], %[[GONE]]
  // CHECK: sec.call.direct
  // CHECK: "sec.place.field"(%{{.*}}) <{field = 1 : i32}>
  // CHECK: call @__sec_destroy_0
  // CHECK: %[[LEFT:.*]] = llvm.load %[[GONE]]
  // CHECK: cf.cond_br %[[LEFT]], ^{{bb[0-9]+}}, ^[[TAKE:bb[0-9]+]]
  // CHECK: ^[[TAKE]]:
  // CHECK: "sec.place.field"(%{{.*}}) <{field = 0 : i32}>
  // CHECK: call @__sec_destroy_0
  // CHECK-NOT: sec.cleanup
  // CHECK-NOT: sec.own.destroy_place
  func.func @joined(%v0: !pair, %v1: i1 {sec.scalar_kind = "bool"}) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Joined(main::Pair,bool)", sec.source_name = "Joined", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["pair", "flag"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 3 : i32, cleanup_scope_id = 321 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Pair"}> : (!pair) -> ()
    %v2 = "sec.own.move"(%v0) {sec.layout = #sec.layout<id = 2, plan = "Pe5372e959ecc8ce6">} : (!pair) -> !pair
    "sec.cleanup.cancel"() <{cleanup_action_id = 3 : i32, reason = "moved"}> : () -> ()
    %s1 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "both", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!pair>
    %v3 = "sec.place.storage"(%s1) <{place_root_id = 338 : i32, storage_identity = 330 : i32, address_space = "ordinary"}> : (!sec.storage<!pair>) -> !sec.place<!pair, "rw">
    "sec.own.initialize_place"(%v3, %v2) : (!sec.place<!pair, "rw">, !pair) -> ()
    "sec.cleanup.track_owned"(%v3) <{cleanup_action_id = 4 : i32, cleanup_scope_id = 321 : i32, cleanup_registration_ordinal = 2 : i32, destruction_plan = "destroy:main:struct:Pair"}> : (!sec.place<!pair, "rw">) -> ()
    cf.cond_br %v1, ^bb1, ^bb2 
  ^bb1:
    %v4 = "sec.place.storage"(%s1) <{place_root_id = 338 : i32, storage_identity = 330 : i32, address_space = "ordinary"}> : (!sec.storage<!pair>) -> !sec.place<!pair, "rw">
    %v5 = "sec.place.field"(%v4) <{field = 0 : i32}> : (!sec.place<!pair, "rw">) -> !sec.place<!holder, "rw">
    %v6 = "sec.own.move_from_place"(%v5) {sec.layout = #sec.layout<id = 1, plan = "Pe5372e959ecc8ce6">} : (!sec.place<!holder, "rw">) -> !holder
    %v7 = "sec.call.direct"(%v6) <{callee = @take}> {sec.argument_actions = ["move"]} : (!holder) -> !sec.int
    cf.br ^bb3
  ^bb2:
    cf.br ^bb3
  ^bb3:
    %v8 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v8 : !sec.int
  }
  // CHECK-LABEL: func.func @drop(
  // CHECK: call @__sec_destroy_1(%arg0)
  func.func @drop(%v0: !store) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Drop(main::Store)", sec.source_name = "Drop", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["store"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 5 : i32, cleanup_scope_id = 323 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:union:Store"}> : (!store) -> ()
    %v1 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v1 : !sec.int
  }
  // CHECK-LABEL: func.func @drop_all(
  // CHECK: call @__sec_destroy_2(%arg0)
  func.func @drop_all(%v0: !sec.dynamic_array<!holder>) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::DropAll(own main::Holder[])", sec.source_name = "DropAll", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["all"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 6 : i32, cleanup_scope_id = 324 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:array:dynamic:main:struct:Holder"}> : (!sec.dynamic_array<!holder>) -> ()
    %v1 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v1 : !sec.int
  }
}

// CHECK-LABEL: func.func private @__sec_destroy_0(
// CHECK: %[[ARENA:.*]] = "sec.struct.extract"(%arg0) <{action = "copy-trivial", field = 1 : i32}>
// CHECK: "sec.own.destroy_value"(%[[ARENA]]) <{cause = "compiler-generated", destruction_plan = "destroy::struct:Arena"}>
// CHECK-LABEL: func.func private @__sec_destroy_1(
// CHECK: %[[HELD:.*]] = "sec.union.is_variant"(%arg0) <{variant = 1 : i32}>
// CHECK: cf.cond_br %[[HELD]]
// CHECK: "sec.union.unwrap_payload"
// CHECK: call @__sec_destroy_0
// CHECK-LABEL: func.func private @__sec_destroy_2(
// CHECK: "sec.dynamic_array.len"
// CHECK: ^[[LOOP:bb[0-9]+]](%[[LEFTOVER:[0-9]+]]: i64)
// CHECK: llvm.icmp "ne" %[[LEFTOVER]]
// CHECK: %[[INDEX:.*]] = llvm.sub %[[LEFTOVER]]
// CHECK: "sec.own.move_from_place"
// CHECK: call @__sec_destroy_0
// CHECK: cf.br ^[[LOOP]](%[[INDEX]] : i64)
