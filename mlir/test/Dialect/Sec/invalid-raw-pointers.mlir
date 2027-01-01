// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/memory/raw_pointers.md §§ 9, 17(7), 32-33: raw pointers start
// at schema 20; string.Ptr is RawPtr[byte] of a string value; uint(ptr)
// yields the whole target-sized uint, never a narrower integer.

// expected-error @+1 {{raw-pointer and atomic types require schema 20, module declares schema 19}}
module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui8>) attributes {sec.function_id = "main::f(RawPtr[byte])", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.string) attributes {sec.function_id = "main::f(string)", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires a !sec.string value and a !sec.raw_ptr<ui8> result}}
    %0 = "sec.string.data_ptr"(%p) : (!sec.string) -> !sec.raw_ptr<ui16>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui8>) attributes {sec.function_id = "main::f(RawPtr[byte])", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires a !sec.raw_ptr operand and a !sec.uint result}}
    %0 = "sec.raw_ptr.to_uint"(%p) : (!sec.raw_ptr<ui8>) -> ui32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui8>) attributes {sec.function_id = "main::f(RawPtr[byte])", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{admits only the eq and ne predicates}}
    %0 = "sec.raw_ptr.cmp"(%p, %p) {predicate = "lt"} : (!sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> i1
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{must yield the pointee type}}
    %0 = "sec.raw_ptr.read"(%p) : (!sec.raw_ptr<!sec.int>) -> !sec.float
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>, %v: !sec.uint) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{must store the pointee type}}
    "sec.raw_ptr.write"(%p, %v) : (!sec.raw_ptr<!sec.int>, !sec.uint) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.unit_dimension>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires a !sec.raw_ptr to a scalar or plain-data pointee}}
    %0 = "sec.raw_ptr.read"(%p) : (!sec.raw_ptr<!sec.unit_dimension>) -> !sec.unit_dimension
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>, %n: !sec.uint) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "n"]} {
    // expected-error @+1 {{moves a raw pointer by a target-sized int and keeps its type}}
    %0 = "sec.raw_ptr.offset"(%p, %n) : (!sec.raw_ptr<!sec.int>, !sec.uint) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>, %n: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "n"]} {
    // expected-error @+1 {{requires a !sec.raw_ptr<ui8>}}
    %0 = "sec.raw_ptr.add_bytes"(%p, %n) : (!sec.raw_ptr<!sec.int>, !sec.int) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: !sec.raw_ptr<!sec.int>, %b: !sec.raw_ptr<ui8>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{compares two raw pointers of one type and returns a target-sized int}}
    %0 = "sec.raw_ptr.difference"(%a, %b) : (!sec.raw_ptr<!sec.int>, !sec.raw_ptr<ui8>) -> !sec.int
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%u: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["u"]} {
    // expected-error @+1 {{converts a target-sized uint to a !sec.raw_ptr}}
    %0 = "sec.raw_ptr.from_uint"(%u) : (ui32) -> !sec.raw_ptr<ui8>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = []} {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "n", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.int>
    // expected-error @+1 {{takes a plain-data local's storage and returns !sec.raw_ptr of its element}}
    %0 = "sec.storage.address"(%s) : (!sec.storage<!sec.int>) -> !sec.raw_ptr<!sec.float>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = []} {
    // expected-error @+1 {{yields a !sec.raw_ptr}}
    %0 = "sec.raw_ptr.null"() : () -> !sec.uint
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>]>>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{names no stored field of the struct}}
    %0 = "sec.raw_ptr.field"(%p) {field = 3 : i32} : (!sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>]>>) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>]>>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{must return !sec.raw_ptr of the field's type}}
    %0 = "sec.raw_ptr.field"(%p) {field = 0 : i32} : (!sec.raw_ptr<!sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>]>>) -> !sec.raw_ptr<ui8>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{projects a !sec.raw_ptr to a struct onto one of its fields}}
    %0 = "sec.raw_ptr.field"(%p) {field = 0 : i32} : (!sec.raw_ptr<!sec.int>) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.array<!sec.int, "3">>, %i: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "i"]} {
    // expected-error @+1 {{requires a target-sized int or uint index}}
    %0 = "sec.raw_ptr.element"(%p, %i) : (!sec.raw_ptr<!sec.array<!sec.int, "3">>, ui32) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.array<!sec.int, "3">>, %i: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "i"]} {
    // expected-error @+1 {{projects a !sec.raw_ptr to a fixed array onto one of its elements}}
    %0 = "sec.raw_ptr.element"(%p, %i) : (!sec.raw_ptr<!sec.array<!sec.int, "3">>, !sec.int) -> !sec.raw_ptr<ui8>
    return
  }
}
