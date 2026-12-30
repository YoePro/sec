package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	secmlirlowering "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
)

// Freestanding and rtos plans record the hosted string descriptor at their
// own index width (layout.md § 20(6), (8); owner decision 2026-12-13): the
// native-track strings, named strings and string aggregates of the native
// fixtures lower to the LLVM dialect and LLVM IR on 32-bit Cortex-M, RISC-V32,
// wasm32 and FreeRTOS plans and on wasm64, with no Sec operation left. These
// targets do not emit objects yet, so the check stops at LLVM IR. They have no
// command exit status, so no command entry is asked for (initialization.md § 23).
// Rules: rules/memory/layout.md — § 20(6)-(8);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 6-7, 35.
func TestStringsLowerOnFreestandingAndRTOSPlans(t *testing.T) {
	mlirBin := os.Getenv("SEC_MLIR_BIN")
	if mlirBin == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	toolchain := mlirtoolchain.NewToolchain(mlirBin)
	targets := map[string]string{
		"baremetal-cortex-m4": "!llvm.struct<(ptr, i32)>",
		"baremetal-riscv32":   "!llvm.struct<(ptr, i32)>",
		"unknown-wasm32":      "!llvm.struct<(ptr, i32)>",
		"freertos-cortex-m4":  "!llvm.struct<(ptr, i32)>",
		"unknown-wasm64":      "!llvm.struct<(ptr, i64)>",
	}
	for _, fixture := range []string{"string_values", "string_search", "string_positions", "named_strings", "string_aggregates"} {
		path := filepath.Join("..", "..", "testdata", "build", "native", fixture+".sec")
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for name, descriptor := range targets {
			t.Run(fixture+"/"+name, func(t *testing.T) {
				target, ok := parseCompilerTarget(name)
				if !ok {
					t.Fatalf("unknown target %s", name)
				}
				definition, ok := findTargetDefinition(target)
				if !ok {
					t.Fatalf("no definition for %s", name)
				}
				plan, err := definition.scalarPlan()
				if err != nil {
					t.Fatal(err)
				}
				analyzed := parseAndAnalyzeSourceForTargetWithAnalyzerMode(string(source), path, target, false)
				module, err := semantic.Build(analyzed.Program, analyzed.Analyzer, semantic.BuildOptions{RequestedModule: "main", SourceFiles: []string{path}, MaxPackage: nativeTrackMaxPackage})
				if err != nil {
					t.Fatal(err)
				}
				text, err := secmlirlowering.EmitWithOptions(module, plan, secmlirlowering.EmitOptions{})
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				secPath, dialectPath, irPath := filepath.Join(dir, "in.sec.mlir"), filepath.Join(dir, "out.llvm.mlir"), filepath.Join(dir, "out.ll")
				if err := os.WriteFile(secPath, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := toolchain.LowerSecToLLVM(secPath, dialectPath, ""); err != nil {
					t.Fatal(err)
				}
				lowered, err := os.ReadFile(dialectPath)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(lowered), descriptor) || strings.Contains(string(lowered), "\"sec.") {
					t.Fatalf("want descriptor %s and no Sec operation in:\n%s", descriptor, lowered)
				}
				if err := toolchain.TranslateToLLVMIR(dialectPath, irPath); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
