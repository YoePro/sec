// RUN: sec-mlir-opt --sec-lower-cleanups %s | FileCheck %s
// Native owned-value cleanup (destruction.md §§ 6-13, 35; P17 §§ 38-44,
// 99-102), generated from a P17 module with a custom-free Handle: a parameter
// is destroyed at function exit; an early return destroys the inner local,
// runs the defer and destroys the outer local, latest registration first; a
// moved local is cancelled and never destroyed; a loop-body local is
// destroyed at continue, break and the end of each iteration. Every state here
// is known on every path, so none keeps a runtime flag (§ 11.1(3)); an owner a
// loop defer reads (per_execution) is a record that keeps its Place and is
// destroyed when the exit reaches that record.

// CHECK-LABEL: func.func @sec_fn_2(
// CHECK-NOT: llvm.alloca
// CHECK-NOT: cf.cond_br
// CHECK: "sec.own.destroy_value"(%arg0) <{cause = "function-exit", destruction_plan = "destroy:main:struct:Handle"}>
// CHECK-NOT: sec.cleanup

// CHECK-LABEL: func.func @sec_fn_4(
// CHECK-NOT: llvm.alloca
// CHECK: %[[OUTER:[0-9]+]] = "sec.call.direct"
// CHECK: cf.cond_br %arg0, ^[[THEN:bb[0-9]+]], ^[[ELSE:bb[0-9]+]]
// CHECK: ^[[THEN]]:
// CHECK: %[[INNER:[0-9]+]] = "sec.call.direct"
// CHECK: "sec.own.destroy_value"(%[[INNER]])
// CHECK: "sec.call.direct"
// CHECK: "sec.own.destroy_value"(%[[OUTER]])
// CHECK: return
// CHECK: ^[[ELSE]]:
// CHECK: %[[MOVED:[0-9]+]] = "sec.call.direct"
// CHECK: "sec.own.move"(%[[MOVED]])
// CHECK-NOT: "sec.own.destroy_value"(%[[MOVED]])
// CHECK: "sec.own.destroy_value"(%[[OUTER]])
// CHECK: return

// CHECK-LABEL: func.func @sec_fn_5(
// CHECK-COUNT-3: <{cause = "scope-exit", destruction_plan = "destroy:main:struct:Handle"}>
// CHECK-NOT: sec.cleanup

// CHECK-LABEL: func.func @per_execution(
// CHECK: %[[HEAD:.*]] = llvm.alloca %{{.*}} x !llvm.ptr
// CHECK: %[[RECORD:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(ptr, i32, array<1 x ptr>)>
// CHECK: %[[PLACE:.*]] = "sec.place.value"(%arg0)
// CHECK: %[[ADDRESS:.*]] = "sec.lowered.typed_address"(%[[PLACE]])
// CHECK: %[[SLOT:.*]] = llvm.getelementptr %[[RECORD]][0, 2, 0]
// CHECK: llvm.store %[[ADDRESS]], %[[SLOT]]
// CHECK: llvm.store %[[RECORD]], %[[HEAD]]
// CHECK: %[[OWNER:.*]] = "sec.lowered.typed_address"(%{{.*}}) : (!llvm.ptr) -> !sec.place
// CHECK: "sec.own.destroy_place"(%[[OWNER]]) <{cause = "function-exit"
// CHECK-NOT: sec.cleanup

module attributes {sec.dialect_version = 14 : i32, sec.destruction_plans = [{id = "destroy:main:struct:Handle", type = !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>, kind = "struct", custom_free = true, free_type = "Handle", free_function = @sec_fn_0}], sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["o.sec"]} {
  func.func @sec_fn_0(%v0: !sec.ref_mut<!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver", origin_storages = [11 : i32]}}) attributes {sec.function_id = "main::@free:Handle()", sec.source_name = "@free:Handle", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["self"]} {
    return
  }
  func.func @sec_fn_1(%v0: !sec.int {sec.scalar_kind = "int"}) -> (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) attributes {sec.function_id = "main::Make(int)", sec.source_name = "Make", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["id"]} {
    %v1 = "sec.struct.construct"(%v0) <{field_actions = ["copy-trivial"], field_origins = ["explicit"]}> : (!sec.int) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "func.return"(%v1) {sec.return_action = "move"} : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
  }
  func.func @sec_fn_2(%v0: !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) attributes {sec.function_id = "main::Sink(main::Handle)", sec.source_name = "Sink", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["handle"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 1 : i32, cleanup_scope_id = 2 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }
  func.func @sec_fn_3(%v0: !sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Note(int)", sec.source_name = "Note", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["id"]} {
        return
  }
  func.func @sec_fn_4(%v0: i1 {sec.scalar_kind = "bool"}) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Branches(bool)", sec.source_name = "Branches", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["flag"]} {
    %v1 = "sec.const.int"() <{value = "1"}> : () -> !sec.int
    %v2 = "sec.call.direct"(%v1) <{callee = @sec_fn_1}> {sec.argument_actions = ["copy-trivial"], sec.result_action = "move"} : (!sec.int) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "sec.cleanup.track_owned"(%v2) <{cleanup_action_id = 2 : i32, cleanup_scope_id = 4 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    "sec.cleanup.defer_register"() <{cleanup_action_id = 3 : i32, cleanup_scope_id = 4 : i32, cleanup_registration_ordinal = 2 : i32, defer_id = 1 : i32}> ({
  ^bb1:
    %v3 = "sec.const.int"() <{value = "9"}> : () -> !sec.int
    "sec.call.direct"(%v3) <{callee = @sec_fn_3}> {sec.argument_actions = ["copy-trivial"]} : (!sec.int) -> ()
    "sec.cleanup.defer_yield"() : () -> ()
    }) : () -> ()
    cf.cond_br %v0, ^bb2, ^bb3 
  ^bb2:
    %v4 = "sec.const.int"() <{value = "2"}> : () -> !sec.int
    %v5 = "sec.call.direct"(%v4) <{callee = @sec_fn_1}> {sec.argument_actions = ["copy-trivial"], sec.result_action = "move"} : (!sec.int) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "sec.cleanup.track_owned"(%v5) <{cleanup_action_id = 4 : i32, cleanup_scope_id = 6 : i32, cleanup_registration_ordinal = 3 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    %v6 = "sec.struct.extract"(%v5) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v6 : !sec.int
  ^bb3:
    %v7 = "sec.const.int"() <{value = "3"}> : () -> !sec.int
    %v8 = "sec.call.direct"(%v7) <{callee = @sec_fn_1}> {sec.argument_actions = ["copy-trivial"], sec.result_action = "move"} : (!sec.int) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "sec.cleanup.track_owned"(%v8) <{cleanup_action_id = 5 : i32, cleanup_scope_id = 4 : i32, cleanup_registration_ordinal = 4 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    %v9 = "sec.own.move"(%v8) : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "sec.cleanup.cancel"() <{cleanup_action_id = 5 : i32, reason = "transferred"}> : () -> ()
    "sec.call.direct"(%v9) <{callee = @sec_fn_2}> {sec.argument_actions = ["move"]} : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    %v10 = "sec.struct.extract"(%v2) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v10 : !sec.int
  }
  func.func @sec_fn_5(%v0: !sec.int {sec.scalar_kind = "int"}) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Loop(int)", sec.source_name = "Loop", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["limit"]} {
    %v1 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    %s1 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "index", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.scalar_kind = "int"} : () -> !sec.storage<!sec.int>
    "sec.storage.init"(%s1, %v1) : (!sec.storage<!sec.int>, !sec.int) -> ()
    cf.br ^bb1 
  ^bb1:
    %v2 = "sec.storage.load"(%s1) : (!sec.storage<!sec.int>) -> !sec.int
    %v3 = "sec.int.cmp"(%v2, %v0) <{predicate = "lt"}> : (!sec.int, !sec.int) -> i1
    cf.cond_br %v3, ^bb2, ^bb3 
  ^bb2:
    %v4 = "sec.storage.load"(%s1) : (!sec.storage<!sec.int>) -> !sec.int
    %v5 = "sec.const.int"() <{value = "1"}> : () -> !sec.int
    %v6, %v7, %v8 = "sec.int.binary_checked"(%v4, %v5) <{kind = "add"}> : (!sec.int, !sec.int) -> (!sec.int, i1, !sec.arithmetic_failure_reason)
    cf.cond_br %v7, ^bb4(%v8 : !sec.arithmetic_failure_reason), ^bb5 
  ^bb3:
    %v19 = "sec.storage.load"(%s1) : (!sec.storage<!sec.int>) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v19 : !sec.int
  ^bb4(%v9: !sec.arithmetic_failure_reason):
    "sec.fail.arithmetic"(%v9) {sec.operator = "+"} : (!sec.arithmetic_failure_reason) -> ()
  ^bb5:
    "sec.storage.store"(%s1, %v6) : (!sec.storage<!sec.int>, !sec.int) -> ()
    %v10 = "sec.storage.load"(%s1) : (!sec.storage<!sec.int>) -> !sec.int
    %v11 = "sec.call.direct"(%v10) <{callee = @sec_fn_1}> {sec.argument_actions = ["copy-trivial"], sec.result_action = "move"} : (!sec.int) -> !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
    "sec.cleanup.track_owned"(%v11) <{cleanup_action_id = 6 : i32, cleanup_scope_id = 8 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Handle"}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    %v12 = "sec.struct.extract"(%v11) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.int
    %v13 = "sec.const.int"() <{value = "2"}> : () -> !sec.int
    %v14 = "sec.int.cmp"(%v12, %v13) <{predicate = "eq"}> : (!sec.int, !sec.int) -> i1
    cf.cond_br %v14, ^bb6, ^bb7 
  ^bb6:
    "sec.cleanup.run_scope"() <{scope_ids = array<i32: 9, 8>, exit_kind = "continue"}> : () -> ()
    cf.br ^bb1 
  ^bb7:
    %v15 = "sec.struct.extract"(%v11) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.int
    %v16 = "sec.const.int"() <{value = "4"}> : () -> !sec.int
    %v17 = "sec.int.cmp"(%v15, %v16) <{predicate = "eq"}> : (!sec.int, !sec.int) -> i1
    cf.cond_br %v17, ^bb8, ^bb9 
  ^bb8:
    "sec.cleanup.run_scope"() <{scope_ids = array<i32: 10, 8>, exit_kind = "break"}> : () -> ()
    cf.br ^bb3 
  ^bb9:
    %v18 = "sec.struct.extract"(%v11) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> !sec.int
    "sec.call.direct"(%v18) <{callee = @sec_fn_3}> {sec.argument_actions = ["copy-trivial"]} : (!sec.int) -> ()
    "sec.cleanup.run_scope"() <{scope_ids = array<i32: 8>, exit_kind = "fallthrough"}> : () -> ()
    cf.br ^bb1 
  }
  func.func @per_execution(%v0: !sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) attributes {sec.function_id = "main::PerExecution(main::Handle)", sec.source_name = "PerExecution", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["handle"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 1 : i32, cleanup_scope_id = 2 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Handle", per_execution}> : (!sec.struct<identity = "main::Handle", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>) -> ()
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }
}
