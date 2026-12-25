// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/platform/inline_assembly.md §§18-24,26,28-31.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input rax cannot carry 'f32'; amd64 floating-point operands require a scalar XMM register}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["rax"], outputs = ["xmm0"], clobbers = []} : (f32) -> f32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{output rax cannot carry 'f64'; amd64 floating-point operands require a scalar XMM register}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["rax"], clobbers = []} : (f64) -> f64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm0 requires float32 or float64, not 'ui32'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["eax"], clobbers = []} : (ui32) -> ui32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: !sec.raw_ptr<ui8>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm1 requires float32 or float64, not '!sec.raw_ptr<ui8>'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm1"], outputs = ["rax"], clobbers = []} : (!sec.raw_ptr<ui8>) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f16) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm0 requires float32 or float64, not 'f16'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["xmm1"], clobbers = []} : (f16) -> f16
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f128) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm0 requires float32 or float64, not 'f128'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["xmm1"], clobbers = []} : (f128) -> f128
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: !sec.float) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm0 requires float32 or float64, not '!sec.float'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["xmm1"], clobbers = []} : (!sec.float) -> !sec.float
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm16 cannot carry 'f64'; amd64 floating-point operands require a scalar XMM register}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm16"], outputs = ["xmm0"], clobbers = []} : (f64) -> f64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{input xmm00 cannot carry 'f32'; amd64 floating-point operands require a scalar XMM register}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm00"], outputs = ["xmm0"], clobbers = []} : (f32) -> f32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%x: f32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["x"]} {
    // expected-error @+1 {{output xmm0 requires float32 or float64, not 'ui32'}}
    %0 = "sec.asm"(%x) {text = "nop", inputs = ["xmm0"], outputs = ["xmm0"], clobbers = []} : (f32) -> ui32
    return
  }
}
