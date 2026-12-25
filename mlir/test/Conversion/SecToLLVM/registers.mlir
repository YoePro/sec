// RUN: sec-mlir-opt %s --sec-lower-registers | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/memory/layout.md §§ 14(3a), 17(6)-(8); rules/declarations/registers.md
// §§ 7-8, 12.3: a detached register is its exact bytes in the declared byte
// order with alignment 1; a bit-backed enum is its smallest unsigned storage.
// Executed by testdata/build/native/registers.sec.

!Mode = !sec.enum<identity = "main::Mode", underlying = ui2, representation = "bit-backed", bitWidth = 2, cases = [#sec.enum_case<ordinal = 0, name = "Off", value = "0">, #sec.enum_case<ordinal = 1, name = "On", value = "1">]>
!Word = !sec.register<"main::Word">
module attributes {
  sec.registers = [#sec.register_def<identity = "main::Word", width = 12, order = "lsb-first", byte_order = "big-endian", fields = [#sec.register_field<ordinal = 0, name = "Mode", offset = 0, width = 2, type = !Mode, access = "read-write", shadow = false, reserved = false>, #sec.register_field<ordinal = 1, name = "Count", offset = 2, width = 10, type = ui16, access = "read-write", shadow = false, reserved = false>]>],
  sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>,
  sec.layouts = {L1 = {admission = "validate", align = 1 : i64, completeness = "complete", kind = "register", obligations = ["register-unused-bits"], proof = "resolved", size = 2 : i64, stride = 2 : i64, type = !Word}}} {
  // CHECK: L1 = {{{.*}}element_count = 2 : i64, element_stride = 1 : i64, kind = "array"{{.*}}type = !sec.array<ui8, "2">
  // CHECK-NOT: sec.registers
  // CHECK-LABEL: func.func @mode(%arg0: !sec.array<ui8, "2">)
  // CHECK-SAME: underlying = ui8, representation = "integer"
  // LLVM-LABEL: llvm.func hidden @mode(%arg0: !llvm.array<2 x i8>) -> i8
  func.func @mode(%word: !Word) -> !Mode {
    %mode = "sec.register.extract"(%word) {sec.field_path = [0 : i32]} : (!Word) -> !Mode
    return %mode : !Mode
  }
  // Byte 0 of a big-endian register holds its high bits.
  // CHECK-LABEL: func.func @bits
  // CHECK: %[[BITS:.*]] = "sec.lowered.int_carrier"(%arg0) {{.*}} : (ui8) -> i12
  // CHECK: %[[WIDE:.*]] = llvm.zext %[[BITS]] : i12 to i16
  // CHECK: %[[EIGHT:.*]] = llvm.mlir.constant(8 : i16) : i16
  // CHECK: llvm.lshr %[[WIDE]], %[[EIGHT]] : i16
  // CHECK: "sec.array.construct"
  func.func @bits(%value: ui8) -> !Word {
    %word = "sec.register.from_bits"(%value) {sec.register_fit_proof = {basis = "source-domain"}} : (ui8) -> !Word
    return %word : !Word
  }
  // An update keeps every other bit.
  // CHECK-LABEL: func.func @update
  // CHECK: llvm.mlir.constant(-4 : i12) : i12
  // CHECK: llvm.and
  // CHECK: llvm.or
  func.func @update(%word: !Word, %mode: !Mode) -> !Word {
    %next = "sec.register.update"(%word, %mode) {sec.field_path = [0 : i32], sec.write_proof = #sec.register_write_proof<basis = "typed">} : (!Word, !Mode) -> !Word
    return %next : !Word
  }
  // CHECK-LABEL: func.func @fits
  // CHECK: llvm.icmp "ule"
  // CHECK: llvm.icmp "sge"
  func.func @fits(%value: si16) -> i1 {
    %ok = "sec.register.fits_bits"(%value) <{register_type = !Word}> : (si16) -> i1
    return %ok : i1
  }
}
