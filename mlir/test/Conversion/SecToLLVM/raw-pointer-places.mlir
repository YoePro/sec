// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/raw_pointers.md §§ 11-14, 17(7)-(9), 33: a struct
// pointee is read as its placed physical struct; a field address is a GEP to
// the field's placed position and an element address a GEP into the placed
// array (neither inbounds); bool moves as one byte, a rune as i32 and a string as its descriptor; .Ptr of struct storage
// is the slot sec-lower-tagged-values allocates.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @read_point
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i64, i32)>
// CHECK-LABEL: llvm.func hidden @field_y
// CHECK: llvm.getelementptr %{{.*}}[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, i32)>
// CHECK-NOT: inbounds
// CHECK-LABEL: llvm.func hidden @element
// CHECK: llvm.getelementptr %{{.*}}[0, %{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<3 x i64>
// CHECK-LABEL: llvm.func hidden @read_bool
// CHECK: %[[BYTE:.*]] = llvm.load %{{.*}} : !llvm.ptr -> i8
// CHECK: llvm.trunc %[[BYTE]] : i8 to i1
// CHECK-LABEL: llvm.func hidden @read_string
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
// CHECK-LABEL: llvm.func hidden @write_rune
// CHECK: llvm.store %{{.*}}, %{{.*}} : i32, !llvm.ptr
// CHECK-LABEL: llvm.func hidden @struct_slot
// CHECK: %[[SLOT:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(i64, i32)>
// CHECK: llvm.getelementptr %[[SLOT]][0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, i32)>
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @read_point(%p: !sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.int attributes {sec.function_id = "main::read_point", sec.source_name = "read_point", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.raw_ptr.read"(%p) : (!sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>
    %1 = "sec.struct.extract"(%0) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>) -> !sec.int
    return %1 : !sec.int
  }
  func.func @field_y(%p: !sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.raw_ptr<si32> attributes {sec.function_id = "main::field_y", sec.source_name = "field_y", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.raw_ptr.field"(%p) {field = 1 : i32} : (!sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.raw_ptr<si32>
    return %0 : !sec.raw_ptr<si32>
  }
  func.func @element(%p: !sec.raw_ptr<!sec.array<!sec.int, "3">>, %i: !sec.int) -> !sec.raw_ptr<!sec.int> attributes {sec.function_id = "main::element", sec.source_name = "element", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "i"]} {
    %0 = "sec.raw_ptr.element"(%p, %i) : (!sec.raw_ptr<!sec.array<!sec.int, "3">>, !sec.int) -> !sec.raw_ptr<!sec.int>
    return %0 : !sec.raw_ptr<!sec.int>
  }
  func.func @read_bool(%p: !sec.raw_ptr<i1>) -> i1 attributes {sec.function_id = "main::read_bool", sec.source_name = "read_bool", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.raw_ptr.read"(%p) : (!sec.raw_ptr<i1>) -> i1
    return %0 : i1
  }
  func.func @read_string(%p: !sec.raw_ptr<!sec.string>) -> !sec.string attributes {sec.function_id = "main::read_string", sec.source_name = "read_string", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.raw_ptr.read"(%p) : (!sec.raw_ptr<!sec.string>) -> !sec.string
    return %0 : !sec.string
  }
  func.func @write_rune(%p: !sec.raw_ptr<!sec.rune>, %v: !sec.rune) attributes {sec.function_id = "main::write_rune", sec.source_name = "write_rune", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "v"]} {
    "sec.raw_ptr.write"(%p, %v) : (!sec.raw_ptr<!sec.rune>, !sec.rune) -> ()
    return
  }
  func.func @struct_slot(%v: !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>) -> !sec.raw_ptr<!sec.int> attributes {sec.function_id = "main::struct_slot", sec.source_name = "struct_slot", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["v"]} {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "pt", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>
    "sec.storage.init"(%s, %v) : (!sec.storage<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>, !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>) -> ()
    %p = "sec.storage.address"(%s) : (!sec.storage<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>
    %0 = "sec.raw_ptr.field"(%p) {field = 0 : i32} : (!sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = si32, tags = []>]>>) -> !sec.raw_ptr<!sec.int>
    return %0 : !sec.raw_ptr<!sec.int>
  }
}
