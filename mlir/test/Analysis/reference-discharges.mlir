// RUN: sec-mlir-opt %s --sec-verify-physical-references --sec-verify-physical-descriptors --sec-verify-reference-discharges -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md §§ 32, 43-46.

// Tested again after the Reset; another domain's Reset ends nothing; a proven
// reference needs no test; each iteration tests anew.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}, %a: !sec.place<!sec.arena, "rw">, %c: i1, %q: !sec.ref<!sec.int> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %ok = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %ok, ^good, ^bad
  ^bad:
    "sec.fail.reference_generation"() <{reason = "panic.invalid-reference-generation"}> : () -> ()
  ^good:
    %p = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 2 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %y = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %again = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %again, ^loop, ^bad
  ^loop:
    %z = "sec.ref.is_valid"(%r) : (!sec.ref<!sec.int>) -> i1
    cf.cond_br %z, ^body, ^bad
  ^body:
    %p2 = "sec.place.deref"(%r) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    %x2 = "sec.place.read"(%p2) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    "sec.arena.reset"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %p3 = "sec.place.deref"(%q) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    %x3 = "sec.place.read"(%p3) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    cf.cond_br %c, ^loop, ^out
  ^out:
    return
  }
}
