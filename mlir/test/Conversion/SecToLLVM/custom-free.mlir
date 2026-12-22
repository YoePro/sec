// RUN: sec-mlir-opt %s --sec-lower-cleanups --sec-lower-destruction | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm | FileCheck %s --check-prefix=LLVM
// Rules: rules/memory/destruction.md §§ 7.2, 15.5, 15.7(4); P17 §§ 19-27.
// A custom free borrows the whole value from a slot and runs first. The value
// is read back after it, since the free may have changed a field, and its
// owned fields follow in reverse declaration order.

!inner = !sec.struct<identity = "main::Inner", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
!outer = !sec.struct<identity = "main::Outer", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "first", type = !inner, tags = []>, #sec.struct_field<ordinal = 1, name = "second", type = !inner, tags = []>]>

module attributes {sec.dialect_version = 21 : i32, sec.layout_plan = "linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16,ptr64:8]/a[unresolved]/p24-resolver-6-arena-value", sec.layout_plan_id = "Pe5372e959ecc8ce6", sec.layouts = {L1 = {admission = "proof", align = 8 : i64, completeness = "complete", kind = "descriptor", obligations = ["descriptor-invariant", "reference-alignment-proof", "reference-liveness-proof", "reference-provenance-proof"], proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref_mut<!inner>}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64], field_sizes = [8 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !inner}, L3 = {admission = "proof", align = 8 : i64, completeness = "complete", kind = "descriptor", obligations = ["descriptor-invariant", "reference-alignment-proof", "reference-liveness-proof", "reference-provenance-proof"], proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref_mut<!outer>}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], field_sizes = [8 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !outer}, L5 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}, sec.abi.call_plans = {A1 = {callable = "main::@free:Inner()", convention = "Sec", fingerprint = "abi1:9759b824fa872342abe079c2032b690d6cedc09a7fa2366b9547b940637299eb", model = "sec/sysv-x86_64", parameters = [{operand = 0 : i64, source_name = "self", align = 8 : i64, kind = "direct", representation = "s8/a8/6de25cfd8d5d751cc12189fa", source_type = "ref-mut:main:struct:Inner", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [0 : i64], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}]}], stack = {align = 16 : i64, bytes = 0 : i64, home = 0 : i64}}, A2 = {callable = "main::@free:Outer()", convention = "Sec", fingerprint = "abi1:9759b824fa872342abe079c2032b690d6cedc09a7fa2366b9547b940637299eb", model = "sec/sysv-x86_64", parameters = [{operand = 0 : i64, source_name = "self", align = 8 : i64, kind = "direct", representation = "s8/a8/6de25cfd8d5d751cc12189fa", source_type = "ref-mut:main:struct:Outer", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [0 : i64], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}]}], stack = {align = 16 : i64, bytes = 0 : i64, home = 0 : i64}}, A3 = {callable = "main::Work(main::Outer)", convention = "Sec", fingerprint = "abi1:fda16188fe35e533d820d30a0f22fc47e739ecd3b5086e7f98bff34cd0e1513e", model = "sec/sysv-x86_64", result = {align = 8 : i64, kind = "direct", representation = "s8/a8/1a91deb3742283487d66c3b5", source_type = ":int:int", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}]}, parameters = [{operand = 0 : i64, source_name = "value", align = 8 : i64, kind = "direct", representation = "s16/a8/fdedba79522182d4144e1fd0", source_type = "main:struct:Outer", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [0 : i64, 0 : i64], width = 64 : i64}, {class = "integer", extension = "none", offset = 64 : i64, path = [1 : i64, 0 : i64], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}, {class = "integer", count = 1 : i64, first = 1 : i64}]}], stack = {align = 16 : i64, bytes = 0 : i64, home = 0 : i64}}, A4 = {callable = "main::main()", convention = "Sec", fingerprint = "abi1:49034952912e5e2d01c17cc25cf257eb7df220be20889111f54670943f2a0170", model = "sec/sysv-x86_64", result = {align = 8 : i64, kind = "direct", representation = "s8/a8/1a91deb3742283487d66c3b5", source_type = ":int:int", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}]}, parameters = [], stack = {align = 16 : i64, bytes = 0 : i64, home = 0 : i64}}}, sec.abi.model = {compiler = "1", physical = "sysv-x86_64", schema = "sec-abi-1"}, sec.destruction_plans = [{id = "destroy:main:struct:Inner", type = !inner, kind = "struct", custom_free = true, free_type = "Inner", free_function = @sec_fn_0}, {id = "destroy:main:struct:Outer", type = !outer, kind = "struct", custom_free = true, free_type = "Outer", free_function = @sec_fn_1, fields = [{field = 1 : i32, plan = "destroy:main:struct:Inner"}, {field = 0 : i32, plan = "destroy:main:struct:Inner"}]}], sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["l.sec"]} {
  // CHECK: func.func @sec_fn_2(%arg0:
  // CHECK: call @[[OUTER:__sec_destroy_[0-9]+]](%arg0)
  // A moved argument is the callee's to destroy.
  // CHECK: func.func @sec_fn_3(
  // CHECK: sec.call.direct{{.*}}["copy-trivial"]
  // CHECK-NOT: __sec_destroy
  // CHECK: return
  // CHECK: func.func private @[[OUTER]](%arg0:
  // CHECK: "sec.storage.init"(%[[SLOT:.*]], %arg0)
  // CHECK: %[[PLACE:.*]] = "sec.place.storage"(%[[SLOT]])
  // CHECK: %[[SELF:.*]] = "sec.ref.borrow_mut"(%[[PLACE]])
  // CHECK-NEXT: call @sec_fn_1(%[[SELF]])
  // CHECK-NEXT: %[[LEFT:.*]] = "sec.own.move_from_place"(%[[PLACE]])
  // CHECK-NEXT: %[[SECOND:.*]] = "sec.struct.extract"(%[[LEFT]]) <{action = "copy-trivial", field = 1 : i32}>
  // CHECK-NEXT: call @[[INNER:__sec_destroy_[0-9]+]](%[[SECOND]])
  // CHECK-NEXT: %[[FIRST:.*]] = "sec.struct.extract"(%[[LEFT]]) <{action = "copy-trivial", field = 0 : i32}>
  // CHECK-NEXT: call @[[INNER]](%[[FIRST]])
  // CHECK-NEXT: return
  // CHECK: func.func private @[[INNER]](
  // CHECK: call @sec_fn_0(
  // LLVM-NOT: sec.own
  // LLVM: llvm.func {{.*}}@__sec_destroy_0(
  func.func @sec_fn_0(%v0: !sec.ref_mut<!inner> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver", origin_storages = [2 : i32]}}) attributes {sec.function_id = "main::@free:Inner()", sec.source_name = "@free:Inner", sec.extern = false, sec.unsafe = false, sec.may_allocate = "unknown", sec.abi.call_plan = #sec.abi.call_plan<id = 1, fingerprint = "abi1:9759b824fa872342abe079c2032b690d6cedc09a7fa2366b9547b940637299eb">, sec.parameter_names = ["self"]} {
    %v1 = "sec.place.deref"(%v0) : (!sec.ref_mut<!inner>) -> !sec.place<!inner, "rw">
    %v2 = "sec.place.field"(%v1) <{field = 0 : i32}> : (!sec.place<!inner, "rw">) -> !sec.place<!sec.int, "rw">
    %v3 = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    "sec.place.write"(%v2, %v3) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    return
  }
  func.func @sec_fn_1(%v0: !sec.ref_mut<!outer> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver", origin_storages = [3 : i32]}}) attributes {sec.function_id = "main::@free:Outer()", sec.source_name = "@free:Outer", sec.extern = false, sec.unsafe = false, sec.may_allocate = "unknown", sec.abi.call_plan = #sec.abi.call_plan<id = 2, fingerprint = "abi1:9759b824fa872342abe079c2032b690d6cedc09a7fa2366b9547b940637299eb">, sec.parameter_names = ["self"]} {
    %v1 = "sec.place.deref"(%v0) : (!sec.ref_mut<!outer>) -> !sec.place<!outer, "rw">
    %v2 = "sec.place.field"(%v1) <{field = 0 : i32}> : (!sec.place<!outer, "rw">) -> !sec.place<!inner, "rw">
    %v3 = "sec.place.field"(%v2) <{field = 0 : i32}> : (!sec.place<!inner, "rw">) -> !sec.place<!sec.int, "rw">
    %v4 = "sec.const.int"() <{value = "7"}> : () -> !sec.int
    "sec.place.write"(%v3, %v4) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    return
  }
  func.func @sec_fn_2(%v0: !outer) -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Work(main::Outer)", sec.source_name = "Work", sec.extern = false, sec.unsafe = false, sec.may_allocate = "unknown", sec.abi.call_plan = #sec.abi.call_plan<id = 3, fingerprint = "abi1:fda16188fe35e533d820d30a0f22fc47e739ecd3b5086e7f98bff34cd0e1513e">, sec.parameter_names = ["value"]} {
    "sec.cleanup.track_owned"(%v0) <{cleanup_action_id = 1 : i32, cleanup_scope_id = 1 : i32, cleanup_registration_ordinal = 1 : i32, destruction_plan = "destroy:main:struct:Outer"}> : (!outer) -> ()
    %v1 = "sec.place.value"(%v0) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!outer) -> !sec.place<!outer, "ro">
    %v2 = "sec.place.field"(%v1) <{field = 0 : i32}> : (!sec.place<!outer, "ro">) -> !sec.place<!inner, "ro">
    %v3 = "sec.place.field"(%v2) <{field = 0 : i32}> : (!sec.place<!inner, "ro">) -> !sec.place<!sec.int, "ro">
    %v4 = "sec.place.read"(%v3) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    "sec.cleanup.run_function"() <{exit_kind = "return"}> : () -> ()
    return %v4 : !sec.int
  }
  func.func @sec_fn_3() -> (!sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false, sec.may_allocate = "unknown", sec.abi.call_plan = #sec.abi.call_plan<id = 4, fingerprint = "abi1:49034952912e5e2d01c17cc25cf257eb7df220be20889111f54670943f2a0170">} {
    %v0 = "sec.const.int"() <{value = "1"}> : () -> !sec.int
    %v1 = "sec.struct.construct"(%v0) <{field_actions = ["construct-direct"], field_origins = ["explicit"]}> {sec.layout = #sec.layout<id = 2, plan = "Pe5372e959ecc8ce6">} : (!sec.int) -> !inner
    %v2 = "sec.const.int"() <{value = "2"}> : () -> !sec.int
    %v3 = "sec.struct.construct"(%v2) <{field_actions = ["construct-direct"], field_origins = ["explicit"]}> {sec.layout = #sec.layout<id = 2, plan = "Pe5372e959ecc8ce6">} : (!sec.int) -> !inner
    %v4 = "sec.struct.construct"(%v1, %v3) <{field_actions = ["construct-direct", "construct-direct"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 4, plan = "Pe5372e959ecc8ce6">} : (!inner, !inner) -> !outer
    %v5 = "sec.call.direct"(%v4) <{callee = @sec_fn_2}> {sec.argument_actions = ["move"], sec.abi.call_plan = #sec.abi.call_plan<id = 3, fingerprint = "abi1:fda16188fe35e533d820d30a0f22fc47e739ecd3b5086e7f98bff34cd0e1513e">} : (!outer) -> !sec.int
    return %v5 : !sec.int
  }
}
