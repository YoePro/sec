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
    // expected-error @+1 {{requires one input register per operand and one output register per result}}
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
