// RUN: sec-mlir-opt %s --sec-verify-reference-discharges -split-input-file -verify-diagnostics -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md §§ 20, 32, 45-46: a
// validity test counts only until something may end its epoch, every origin of
// a use has one discharge, and a derived reference keeps the raw proof.

// No test at all.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// Reset between the test and the dereference.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// Reset between the dereference and the read of its Place.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return
  }
}

// -----

// Reset between the test and its own branch.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// Reset on one of two joining paths.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">, %c: i1) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    cf.cond_br %c, ^one, ^two
  ^one:
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    cf.br ^two
  ^two:
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// Reset at the end of a loop body reaches the next iteration.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">, %c: i1) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    cf.br ^loop
  ^loop:
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    cf.cond_br %c, ^loop, ^out
  ^out:
    return
  }
}

// -----

// A call that receives the Arena may reset it.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.arena>) attributes {sec.extern = false}
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %m: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    // expected-note @+1 {{'sec.call.direct' may end that epoch before the use}}
    "sec.call.direct"(%m) <{callee = @g}> {sec.argument_actions = ["mutable-reference"]} : (!sec.ref_mut<!sec.arena>) -> ()
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "trust-me", address_stability = "Stable", provenance = "parameter"}}) {
    // expected-error @+1 {{static validity proof "trust-me" the compiler does not establish}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%d: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %q: !sec.ref<!sec.int> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %c: i1) {
    cf.cond_br %c, ^join(%d : !sec.ref<!sec.int>), ^join(%q : !sec.ref<!sec.int>)
  ^join(%r: !sec.ref<!sec.int>):
    // expected-error @+1 {{proven on one path and dynamic-epoch on another}}
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) {
    %r = "sec.ref.from_raw"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "raw-pointer", validity_policy = "proven", validity_proof = "unsafe-caller-contract"}> : (!sec.raw_ptr<!sec.int>) -> !sec.ref<!sec.int>
    // expected-error @+1 {{replaces the unsafe caller's contract of a raw-formed reference}}
    %s = "sec.ref.copy_shared"(%r) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "raw-pointer", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.ref<!sec.int>) -> !sec.ref<!sec.int>
    return
  }
}

// -----

// Reset between the validation for a call and that call.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  // expected-note @+1 {{the reference originates here, in invalidation domain 1}}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    // expected-note @+1 {{'sec.arena.reset' may end that epoch before the use}}
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    // expected-error @+1 {{uses a dynamic-epoch reference whose validity test does not hold here}}
    "sec.call.direct"(%b) <{callee = @g}> {sec.argument_actions = ["mutable-reference"]} : (!sec.ref_mut<!sec.int>) -> ()
    return
  }
}

// -----

// A reference validated for a call is used outside it.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    // expected-error @+1 {{is validated for one call but used by 'sec.place.deref'}}
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    %p = "sec.place.deref"(%b) : (!sec.ref_mut<!sec.int>) -> !sec.place<!sec.int, "rw">
    return
  }
}

// -----

// The callee also receives an Arena it could reset.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, !sec.arena) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    %c = "sec.own.move_from_place"(%a) : (!sec.place<!sec.arena, "rw">) -> !sec.arena
    // expected-error @+1 {{receives an Arena it could reset together with a reference validated only before the call}}
    "sec.call.direct"(%b, %c) <{callee = @g}> {sec.argument_actions = ["mutable-reference", "move"]} : (!sec.ref_mut<!sec.int>, !sec.arena) -> ()
    return
  }
}

// -----

// The callee could hand the reference back without its epoch.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> (!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    // expected-error @+1 {{may return a reference that was validated only for the call}}
    %q = "sec.call.direct"(%b) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.reference = {borrow_id = 7 : i32, lifetime_id = 7 : i32, validity_policy = "proven", validity_proof = "lexical-borrow", address_stability = "Stable", provenance = "local"}} : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    return
  }
}

// -----

// The callee hands the reference back, but the result claims another epoch.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> (!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.return_origins = ["param#0"], sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    // expected-error @+1 {{may return a reference that was validated only for the call}}
    %q = "sec.call.direct"(%b) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.reference = {borrow_id = 7 : i32, lifetime_id = 7 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 2 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    return
  }
}

// -----

// The callee hands the reference back, in the epoch it was lent.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @g(!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> (!sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.return_origins = ["param#0"], sec.source_name = "g", sec.extern = false, sec.unsafe = false}
  func.func @f(%r: !sec.ref_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %b = "sec.ref.reborrow_mut"(%r) <{address_stability = "Stable", borrow_id = 9 : i32, lifetime_id = 9 : i32, source_borrow = 1 : i32, provenance = "arena", validity_policy = "proven", validity_proof = "call-bounded-validation"}> : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    %q = "sec.call.direct"(%b) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.reference = {borrow_id = 7 : i32, lifetime_id = 7 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.ref_mut<!sec.int>) -> !sec.ref_mut<!sec.int>
    return
  }
}

// -----

// The callee resets the Arena the call claims it preserves.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @g(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false} {
    %p = "sec.place.deref"(%a) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    // expected-note @+1 {{may reset that Arena in the callee}}
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return
  }
  func.func @f(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false} {
    // expected-error @+1 {{claims that its callee preserves the Arena of operand 0}}
    "sec.call.direct"(%a) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.preserved_arenas = array<i32: 0>} : (!sec.ref_mut<!sec.arena>) -> ()
    return
  }
}

// -----

// The callee lends the Arena on to a call that may reset it.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @h(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::h", sec.source_name = "h", sec.extern = false, sec.unsafe = false} {
    return
  }
  func.func @g(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false} {
    // expected-note @+1 {{may reset that Arena in the callee}}
    "sec.call.direct"(%a) <{callee = @h}> {sec.argument_actions = ["mutable-reference"]} : (!sec.ref_mut<!sec.arena>) -> ()
    return
  }
  func.func @f(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false} {
    // expected-error @+1 {{claims that its callee preserves the Arena of operand 0}}
    "sec.call.direct"(%a) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.preserved_arenas = array<i32: 0>} : (!sec.ref_mut<!sec.arena>) -> ()
    return
  }
}

// -----

// The claim names an operand the call does not have.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @g(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::g", sec.source_name = "g", sec.extern = false, sec.unsafe = false} {
    return
  }
  func.func @f(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false} {
    // expected-error @+1 {{preserves operand 1, which lends no mutable Arena}}
    "sec.call.direct"(%a) <{callee = @g}> {sec.argument_actions = ["mutable-reference"], sec.preserved_arenas = array<i32: 1>} : (!sec.ref_mut<!sec.arena>) -> ()
    return
  }
}
