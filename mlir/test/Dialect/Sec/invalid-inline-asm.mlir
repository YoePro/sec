// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/platform/inline_assembly.md §§ 9, 18, 22-27, 37-40, 73: the
// sec.asm contract resolves against the module target. Unknown or stack
// registers, width mismatches, target-sized int/uint, duplicate registers or
// clobbers, unknown clobbers, an older schema and a register of another
// target fail.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input xmm0 requires float32 or float64, not 'ui64'}}
    %0 = "sec.asm"(%a) {text = "nop", inputs = ["xmm0"], outputs = ["rax"], clobbers = []} : (ui64) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 'rsp' is not an operand register of linux/amd64}}
    "sec.asm"(%a) {text = "nop", inputs = ["rsp"], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input rdi is 64 bits but its operand 'ui32' is 32 bits; asm performs no implicit width conversion}}
    "sec.asm"(%b) {text = "nop", inputs = ["rdi"], outputs = [], clobbers = []} : (ui32) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.uint) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input rdi uses target-sized '!sec.uint'; asm operands have a fixed width (inline_assembly.md § 25)}}
    "sec.asm"(%b) {text = "nop", inputs = ["rdi"], outputs = [], clobbers = []} : (!sec.uint) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.string) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input rdi cannot carry '!sec.string' as a direct register operand}}
    "sec.asm"(%b) {text = "nop", inputs = ["rdi"], outputs = [], clobbers = []} : (!sec.string) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 'rdi' is listed twice}}
    "sec.asm"(%a, %b) {text = "nop", inputs = ["rdi", "rdi"], outputs = [], clobbers = []} : (ui64, ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{clobber 'memory' is listed twice}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = ["memory", "memory"]} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{clobber 'rsp' is not a register of linux/amd64, memory or flags}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = ["rsp"]} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{requires assembly text}}
    "sec.asm"() {text = "", inputs = [], outputs = [], clobbers = []} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{requires one input per operand, two operands per memory range and one output per result}}
    "sec.asm"(%a) {text = "nop", inputs = [], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{inline asm operations require schema 20}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = []} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "arm64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 'rdi' is not an operand register of linux/arm64}}
    "sec.asm"(%a) {text = "nop", inputs = ["rdi"], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "unknown", sec.target_arch = "wasm32", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{target unknown/wasm32 has no inline assembly}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = []} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "arm64", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 'x29' is not an operand register of linux/arm64}}
    "sec.asm"(%a) {text = "nop", inputs = ["x29"], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "arm64", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input w0 is 32 bits but its operand 'ui64' is 64 bits}}
    "sec.asm"(%a) {text = "nop", inputs = ["w0"], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 'eax' is listed twice}}
    "sec.asm"(%a, %b) {text = "nop", inputs = ["rax", "eax"], outputs = [], clobbers = []} : (ui64, ui32) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @f(%a: f64, %b: f32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{input register 's3' is listed twice}}
    "sec.asm"(%a, %b) {text = "nop", inputs = ["d1", "s3"], outputs = [], clobbers = []} : (f64, f32) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "baremetal", sec.target_arch = "riscv32", sec.target_triple = "t", sec.target_abi = "a", sec.target_profile = "p", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @f(%a: ui64, %b: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    // expected-error @+1 {{clobber 'flags' is not a register of baremetal/riscv32}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = ["flags"]} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "riscv64", sec.target_triple = "riscv64-unknown-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{output reg cannot carry 'f64' on linux/riscv64}}
    %0 = "sec.asm"() {text = "nop", inputs = [], outputs = ["reg"], clobbers = []} : () -> f64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{input mem requires a raw pointer input, not 'ui64'}}
    "sec.asm"(%a) {text = "nop", inputs = ["mem"], outputs = [], clobbers = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{output addr requires a raw pointer input, not '!sec.raw_ptr<ui8>'}}
    %0 = "sec.asm"() {text = "nop", inputs = [], outputs = ["addr"], clobbers = []} : () -> !sec.raw_ptr<ui8>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{alias 'x' is declared twice}}
    %0 = "sec.asm"(%a) {text = "nop", inputs = ["reg"], outputs = ["reg"], clobbers = [], input_aliases = ["x"], output_aliases = ["x"]} : (ui64) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{alias 'x' is declared twice}}
    "sec.asm"(%a) {text = "nop", inputs = ["reg"], outputs = [], clobbers = [], input_aliases = ["x"], immediates = {"x" = 1 : i128}} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{requires one alias, possibly empty, for each input and output}}
    "sec.asm"(%a) {text = "nop", inputs = ["reg"], outputs = [], clobbers = [], input_aliases = []} : (ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{immediate 'x' is not an integer}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = [], immediates = {"x" = "1"}} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{symbol 'x' is not a reference}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = [], symbols = {"x" = "f"}} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{memory access 'fence' is not read, write or readwrite}}
    "sec.asm"(%b, %c) {text = "nop", inputs = [], outputs = [], clobbers = [], memory = ["fence"]} : (!sec.raw_ptr<ui8>, !sec.int) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{memory read requires a raw pointer and a size in bytes}}
    "sec.asm"(%a, %c) {text = "nop", inputs = [], outputs = [], clobbers = [], memory = ["read"]} : (ui64, !sec.int) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{requires a stack bound that is not negative}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = [], stack = -8 : i64} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{with noreturn cannot have an output}}
    %0 = "sec.asm"() {text = "nop", inputs = [], outputs = ["rax"], clobbers = [], noreturn} : () -> ui64
    "sec.unreachable"() <{reason = "asm-noreturn"}> {sec.synthesized = true} : () -> ()
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%a: ui64, %b: !sec.raw_ptr<ui8>, %c: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b", "c"]} {
    // expected-error @+1 {{with noreturn cannot continue to other Sec code}}
    "sec.asm"() {text = "nop", inputs = [], outputs = [], clobbers = [], noreturn} : () -> ()
    return
  }
}
