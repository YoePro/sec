// RUN: not sec-mlir-opt %s -split-input-file --sec-verify-arenas -o /dev/null 2>&1 | FileCheck %s

// SEC-MLIR-P19 section 158 "New non-trivial T": an Arena never runs element
// destructors, so New of a type whose destruction plan is non-trivial fails.

!h = !sec.struct<identity = "main::H", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"], sec.destruction_plans = [{id = "h", type = !h, kind = "struct", custom_free = true, free_type = "H", free_function = @free}]} {
  func.func @free(%self: !sec.ref_mut<!h> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver"}}) {
    return
  }
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved::int:int64:size=8:align=8:plan=linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16]/a[unresolved]/p24-resolver-3-integer-enums", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!h>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}
