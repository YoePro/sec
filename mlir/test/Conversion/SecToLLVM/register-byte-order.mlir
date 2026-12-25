// RUN: sec-mlir-opt %s -split-input-file --sec-lower-registers | FileCheck %s
// Rules: rules/memory/layout.md § 17(6)-(8); rules/declarations/registers.md § 8.
// The 0x1234 pattern of a big-endian register is the bytes 12 34 on a little-
// and a big-endian target alike, in both directions; a register without a
// declared byte order follows the target.

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // CHECK: "sec.static.global"{{.*}}type = !sec.array<ui8, "2">{{.*}}sec.static_initializer = ["18", "52"]
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18", "52"]} : () -> ()
  // CHECK-LABEL: func.func @wire_out
  // CHECK: %[[HIGH:.*]] = llvm.lshr %{{.*}}, %{{.*}} : i16
  // CHECK-NEXT: %[[FIRST:.*]] = llvm.trunc %[[HIGH]] : i16 to i8
  // CHECK-NEXT: %[[B0:.*]] = "sec.lowered.int_carrier"(%[[FIRST]])
  // CHECK-NEXT: %[[SECOND:.*]] = llvm.trunc %{{.*}} : i16 to i8
  // CHECK-NEXT: %[[B1:.*]] = "sec.lowered.int_carrier"(%[[SECOND]])
  // CHECK-NEXT: "sec.array.construct"(%[[B0]], %[[B1]])
  func.func @wire_out(%value: ui16) -> !Wire {
    %word = "sec.register.from_bits"(%value) {sec.register_fit_proof = {basis = "source-domain"}} : (ui16) -> !Wire
    return %word : !Wire
  }
  // CHECK-LABEL: func.func @wire_in
  // CHECK: "sec.const.int"() <{value = "0"}>
  // CHECK: %[[B0:.*]] = llvm.zext
  // CHECK: %[[HIGH:.*]] = llvm.shl %[[B0]]
  // CHECK: "sec.const.int"() <{value = "1"}>
  // CHECK: %[[B1:.*]] = llvm.zext
  // CHECK-NOT: llvm.shl
  // CHECK: llvm.or %[[HIGH]], %[[B1]]
  func.func @wire_in(%word: !Wire) -> ui16 {
    %value = "sec.register.to_bits"(%word) : (!Wire) -> ui16
    return %value : ui16
  }
  // CHECK-LABEL: func.func @plain_out
  // CHECK: %[[FIRST:.*]] = llvm.trunc %{{.*}} : i16 to i8
  // CHECK-NEXT: %[[B0:.*]] = "sec.lowered.int_carrier"(%[[FIRST]])
  // CHECK: %[[HIGH:.*]] = llvm.lshr %{{.*}}, %{{.*}} : i16
  // CHECK-NEXT: %[[SECOND:.*]] = llvm.trunc %[[HIGH]] : i16 to i8
  // CHECK-NEXT: %[[B1:.*]] = "sec.lowered.int_carrier"(%[[SECOND]])
  // CHECK-NEXT: "sec.array.construct"(%[[B0]], %[[B1]])
  func.func @plain_out(%value: ui16) -> !Plain {
    %word = "sec.register.from_bits"(%value) {sec.register_fit_proof = {basis = "source-domain"}} : (ui16) -> !Plain
    return %word : !Plain
  }
  // CHECK-LABEL: func.func @plain_in
  // CHECK: "sec.const.int"() <{value = "0"}>
  // CHECK: %[[B0:.*]] = llvm.zext
  // CHECK-NOT: llvm.shl
  // CHECK: "sec.const.int"() <{value = "1"}>
  // CHECK: %[[B1:.*]] = llvm.zext
  // CHECK: %[[HIGH:.*]] = llvm.shl %[[B1]]
  // CHECK: llvm.or %[[B0]], %[[HIGH]]
  func.func @plain_in(%word: !Plain) -> ui16 {
    %value = "sec.register.to_bits"(%word) : (!Plain) -> ui16
    return %value : ui16
  }
}

// -----

!Wire = !sec.register<"main::Wire">
!Plain = !sec.register<"main::Plain">
module attributes {
  sec.registers = [
    #sec.register_def<identity = "main::Wire", width = 16, order = "msb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "High", offset = 8, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Low", offset = 0, width = 8, type = ui8, access = "read-write", shadow = false, reserved = false>]>,
    #sec.register_def<identity = "main::Plain", width = 16, order = "lsb-first", fields = [#sec.register_field<ordinal = 0, name = "All", offset = 0, width = 16, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "ppc64", sec.target_triple = "powerpc64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "big", sec.target_data_layout = "E-m:e-Fi64-i64:64-i128:128-n32:64-S128-v256:256:256-v512:512:512", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Wire}, L2 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Plain}}} {
  // CHECK: "sec.static.global"{{.*}}type = !sec.array<ui8, "2">{{.*}}sec.static_initializer = ["18", "52"]
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "word", type = !Wire}> {sec.static_initializer = ["18", "52"]} : () -> ()
  // CHECK-LABEL: func.func @wire_out
  // CHECK: %[[HIGH:.*]] = llvm.lshr %{{.*}}, %{{.*}} : i16
  // CHECK-NEXT: %[[FIRST:.*]] = llvm.trunc %[[HIGH]] : i16 to i8
  // CHECK-NEXT: %[[B0:.*]] = "sec.lowered.int_carrier"(%[[FIRST]])
  // CHECK-NEXT: %[[SECOND:.*]] = llvm.trunc %{{.*}} : i16 to i8
  // CHECK-NEXT: %[[B1:.*]] = "sec.lowered.int_carrier"(%[[SECOND]])
  // CHECK-NEXT: "sec.array.construct"(%[[B0]], %[[B1]])
  func.func @wire_out(%value: ui16) -> !Wire {
    %word = "sec.register.from_bits"(%value) {sec.register_fit_proof = {basis = "source-domain"}} : (ui16) -> !Wire
    return %word : !Wire
  }
  // CHECK-LABEL: func.func @wire_in
  // CHECK: "sec.const.int"() <{value = "0"}>
  // CHECK: %[[B0:.*]] = llvm.zext
  // CHECK: %[[HIGH:.*]] = llvm.shl %[[B0]]
  // CHECK: "sec.const.int"() <{value = "1"}>
  // CHECK: %[[B1:.*]] = llvm.zext
  // CHECK-NOT: llvm.shl
  // CHECK: llvm.or %[[HIGH]], %[[B1]]
  func.func @wire_in(%word: !Wire) -> ui16 {
    %value = "sec.register.to_bits"(%word) : (!Wire) -> ui16
    return %value : ui16
  }
  // CHECK-LABEL: func.func @plain_out
  // CHECK: %[[HIGH:.*]] = llvm.lshr %{{.*}}, %{{.*}} : i16
  // CHECK-NEXT: %[[FIRST:.*]] = llvm.trunc %[[HIGH]] : i16 to i8
  // CHECK-NEXT: %[[B0:.*]] = "sec.lowered.int_carrier"(%[[FIRST]])
  // CHECK-NEXT: %[[SECOND:.*]] = llvm.trunc %{{.*}} : i16 to i8
  // CHECK-NEXT: %[[B1:.*]] = "sec.lowered.int_carrier"(%[[SECOND]])
  // CHECK-NEXT: "sec.array.construct"(%[[B0]], %[[B1]])
  func.func @plain_out(%value: ui16) -> !Plain {
    %word = "sec.register.from_bits"(%value) {sec.register_fit_proof = {basis = "source-domain"}} : (ui16) -> !Plain
    return %word : !Plain
  }
  // CHECK-LABEL: func.func @plain_in
  // CHECK: "sec.const.int"() <{value = "0"}>
  // CHECK: %[[B0:.*]] = llvm.zext
  // CHECK: %[[HIGH:.*]] = llvm.shl %[[B0]]
  // CHECK: "sec.const.int"() <{value = "1"}>
  // CHECK: %[[B1:.*]] = llvm.zext
  // CHECK-NOT: llvm.shl
  // CHECK: llvm.or %[[HIGH]], %[[B1]]
  func.func @plain_in(%word: !Plain) -> ui16 {
    %value = "sec.register.to_bits"(%word) : (!Plain) -> ui16
    return %value : ui16
  }
}
