// RUN: sec-mlir-opt %s --sec-verify-cleanups | FileCheck %s

// A defer body that consumes a captured owner cancels the owner's outer
// registration after the consume; the owner's cleanup runs after the defer
// and is skipped (defer.md section 25; P17 sections 38, 55).
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "slice-ops-32", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  // CHECK-LABEL: func.func @consumed_by_defer
  func.func @consumed_by_defer(%v0: !sec.int) {
    %s1 = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "r", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.int>
    %p1 = "sec.place.storage"(%s1) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.int>) -> !sec.place<!sec.int, "rw">
    "sec.own.initialize_place"(%p1, %v0) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    "sec.cleanup.track_owned"(%p1) <{cleanup_action_id = 1 : i32, cleanup_scope_id = 1 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "p"}> : (!sec.place<!sec.int, "rw">) -> ()
    %p2 = "sec.place.storage"(%s1) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.int>) -> !sec.place<!sec.int, "rw">
    // CHECK: sec.cleanup.defer_register
    "sec.cleanup.defer_register"(%p2) <{cleanup_action_id = 2 : i32, cleanup_scope_id = 1 : i32, cleanup_registration_ordinal = 2 : i32, defer_id = 1 : i32}> ({
    ^bb0(%c: !sec.place<!sec.int, "rw">):
      %m = "sec.own.move_from_place"(%c) : (!sec.place<!sec.int, "rw">) -> !sec.int
      // CHECK: sec.cleanup.cancel
      "sec.cleanup.cancel"() <{cleanup_action_id = 1 : i32, reason = "transferred"}> : () -> ()
      "sec.cleanup.defer_yield"() : () -> ()
    }) : (!sec.place<!sec.int, "rw">) -> ()
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }
}
