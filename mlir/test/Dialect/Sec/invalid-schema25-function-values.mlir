// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md §§ 1, 4-6, 8.
// expected-error @+1 {{function values require schema 25, module declares schema 24}}
module attributes {sec.dialect_version = 24 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    // expected-error @+1 {{names no function with a body: @shared}}
    %f = "sec.callable.function"() <{target = @shared}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    // expected-error @+1 {{names a function that reads captures: @pair}}
    %f = "sec.callable.function"() <{target = @pair}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    // expected-error @+1 {{holds 2 captures and @plain reads 0}}
    %c = "sec.callable.closure"(%small, %on) <{target = @plain, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    // expected-error @+1 {{needs one mode and one offset}}
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    // expected-error @+1 {{has the mode "shared-borrow"}}
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "shared-borrow"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    // expected-error @+1 {{disagree about where the environment lies}}
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 16, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    // expected-error @+1 {{needs the size and alignment of an environment in the frame}}
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 3>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    // expected-error @+1 {{changes a capture only through a mutable reference}}
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    // expected-error @+1 {{does not hold capture 1 as @pair reads it}}
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 4>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    // expected-error @+1 {{has a negative offset}}
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = -1 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, -1>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @shared(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:fn(int) int", sec.source_name = "fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "fn(int) int"}
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @plain(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::plain", sec.source_name = "plain", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    return %v : !sec.int
  }
  func.func private @pair(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::pair", sec.source_name = "pair", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %small = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> : (!sec.raw_ptr<ui8>) -> si16
    %on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
    return %v : !sec.int
  }
  func.func private @state(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::state", sec.source_name = "state", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %n = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64, frame = array<i64: 8, 8>, in_place}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %small: si16, %on: i1, %v: !sec.int) -> !sec.int attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %f = "sec.callable.function"() <{target = @plain}> : () -> !sec.callable<"fn(int) int">
    %m = "sec.callable.strengthen"(%f) : (!sec.callable<"fn(int) int">) -> !sec.callable<"mut fn(int) int">
    // expected-error @+1 {{does not only ask more of its caller}}
    %w = "sec.callable.strengthen"(%m) : (!sec.callable<"mut fn(int) int">) -> !sec.callable<"fn(int) int">
    %c = "sec.callable.closure"(%small, %on) <{target = @pair, modes = ["copy-capture", "copy-capture"], offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
    %s = "sec.callable.closure"(%v) <{target = @state, modes = ["copy-capture"], offsets = array<i64: 0>, frame = array<i64: 8, 8>}> : (!sec.int) -> !sec.callable<"mut fn(int) int">
    %a = "sec.call.direct"(%context, %m, %v) <{callee = @mutable}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int
    %b = "sec.call.direct"(%context, %c, %a) <{callee = @shared}> {sec.argument_actions = ["allocation-context", "copy-trivial", "copy-trivial"]} : (!sec.alloc_context, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
    return %b : !sec.int
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @held(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::held", sec.source_name = "held", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %x = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%x: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> () attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false} {
    // expected-error @+1 {{has the mode "copy-capture"}}
    %c = "sec.callable.closure"(%x) <{target = @held, modes = ["copy-capture"], offsets = array<i64: 0>}> : (!sec.ref_mut<!sec.int>) -> !sec.callable<"mut fn(int) int">
    return
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @held(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::held", sec.source_name = "held", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %x = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref_mut<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%x: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> () attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false} {
    %c = "sec.callable.closure"(%x) <{target = @held, modes = ["move-capture"], offsets = array<i64: 0>}> : (!sec.ref_mut<!sec.int>) -> !sec.callable<"mut fn(int) int">
    return
  }
}
// -----
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @mutable(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"mut fn(int) int">, !sec.int) -> !sec.int attributes {sec.function_id = "callable-slot:mut fn(int) int", sec.source_name = "mut fn(int) int", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true, sec.callable_slot = "mut fn(int) int"}
  func.func private @held(%context: !sec.alloc_context {sec.hidden_allocation_context = true}, %environment: !sec.raw_ptr<ui8>, %v: !sec.int) -> !sec.int attributes {sec.function_id = "callable-adapter:main::held", sec.source_name = "held", sec.extern = false, sec.unsafe = false, sec.requires_allocation_context = true} {
    %x = "sec.callable.capture"(%environment) <{index = 0 : i32, offset = 0 : i64}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}} : (!sec.raw_ptr<ui8>) -> !sec.ref<!sec.int>
    return %v : !sec.int
  }
  func.func @use(%x: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> () attributes {sec.function_id = "main::use", sec.source_name = "use", sec.extern = false, sec.unsafe = false} {
    %c = "sec.callable.closure"(%x) <{target = @held, modes = ["copy-capture"], offsets = array<i64: 0>}> : (!sec.ref<!sec.int>) -> !sec.callable<"mut fn(int) int">
    return
  }
}
