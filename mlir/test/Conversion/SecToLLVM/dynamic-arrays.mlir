// RUN: sec-mlir-opt %s --sec-check-lowering-support --sec-lower-dynamic-arrays | FileCheck %s
// Rules: rules/memory/layout.md § 21(7); rules/compiler/compiler_known_members.md
// §§ 59-61, 73; rules/mlir/packages/sec-mlir-dialect_package18.md §§ 20-37, 54,
// 63-67; rules/mlir/packages/sec-mlir-dialect_package23.md § 19.
// An owning T[] is the descriptor {data, len, capacity, allocator} in its slot
// and signature. Growth keeps one sec.lowered.grow_dynamic_array for
// sec-lower-strings; storage-domain transitions are erased, elements move
// through typed raw addresses, and a borrowed rune array reaches
// string.materialize as its loaded descriptor.

!alloc_error = !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "InvalidSize", value = "2">]>
!runes = !sec.dynamic_array<!sec.rune>
!ints = !sec.dynamic_array<!sec.int>

module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16,ptr64:8]/a[unresolved]/p24-resolver-6-arena-value", sec.layout_plan_id = "Pe5372e959ecc8ce6", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "ints", type = !ints, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}], sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @borrow(
  // CHECK-SAME: %[[CONTEXT:.*]]: !sec.alloc_context, %[[RUNES:.*]]: !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK-NOT: sec.place
  // CHECK: %[[DESCRIPTOR:.*]] = llvm.load {{.*}} -> !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: "sec.string.materialize"(%[[CONTEXT]], %[[DESCRIPTOR]])
  func.func @borrow(%context: !sec.alloc_context, %runes: !runes) -> !sec.string {
    %place = "sec.place.value"(%runes) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!runes) -> !sec.place<!runes, "ro">
    %text = "sec.string.materialize"(%context, %place) <{segment_kinds = ["builtin-formatted"], failure = "panic", panic_reason = 13 : i32, formatters = ["CKM-TOSTRING-RUNE-SEQUENCE"]}> : (!sec.alloc_context, !sec.place<!runes, "ro">) -> !sec.string
    return %text : !sec.string
  }

  // CHECK-LABEL: func.func @append(
  // CHECK-NOT: sec.storage.establish_domain
  // CHECK: sec.lowered.grow_dynamic_array
  // CHECK-NOT: sec.storage.establish_domain
  // CHECK: sec.raw_ptr.write
  // CHECK-NOT: sec.own.destroy_place
  // CHECK: return
  func.func @append(%context: !sec.alloc_context, %value: !sec.int) {
    %empty = "sec.dynamic_array.empty"() : () -> !ints
    %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!ints>
    %place = "sec.place.storage"(%slot) <{place_root_id = 2 : i32, storage_identity = 2 : i32, address_space = "ordinary"}> : (!sec.storage<!ints>) -> !sec.place<!ints, "rw">
    "sec.own.initialize_place"(%place, %empty) : (!sec.place<!ints, "rw">, !ints) -> ()
    %failed, %error = "sec.dynamic_array.grow_backing"(%place, %context) <{count = "1", domain = 2 : i32, transition = "establish-domain", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!ints, "rw">, !sec.alloc_context) -> (i1, !alloc_error)
    cf.cond_br %failed, ^end, ^grown
  ^grown:
    "sec.storage.establish_domain"(%place) <{domain = 2 : i32, transition = "establish-domain", allocation = 1 : i32, allocation_context = 1 : i32, origin = "Arena", relation = "Owned", authority = "Arena", stability = "Movable", space = "ordinary"}> : (!sec.place<!ints, "rw">) -> ()
    "sec.dynamic_array.append_prepared"(%place, %value) : (!sec.place<!ints, "rw">, !sec.int) -> ()
    cf.br ^end
  ^end:
    "sec.own.destroy_place"(%place) <{destruction_plan = "ints", cause = "temporary-end"}> : (!sec.place<!ints, "rw">) -> ()
    return
  }
}
