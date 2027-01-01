package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	mlirtoolchain "sec/internal/mlir"
)

// outsideDeclaration names a function the module needs from outside itself.
// LLVM's own intrinsics are operations of the backend, not a runtime.
var outsideDeclaration = regexp.MustCompile(`(?m)^declare [^@\n]*@"?([\w.$]+)`)

// TestBareMetalProgramsNeedNoRuntime lowers programs over automatic, static and
// caller-supplied storage to LLVM IR for bare-metal targets, whose heap is
// disabled. No module declares an allocator, a Sec runtime or a C library
// function, so neither the storage nor the panic path brings one in.
// Rules: rules/platform/target_profiles.md — §§ 6, 7; rules/memory/allocation.md — § 22(7)-(9);
// rules/compiler/initialization.md — § 11.
func TestBareMetalProgramsNeedNoRuntime(t *testing.T) {
	mlirBin := os.Getenv("SEC_MLIR_BIN")
	if mlirBin == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	toolchain := mlirtoolchain.NewToolchain(mlirBin)
	for _, name := range []string{"baremetal-cortex-m0", "baremetal-cortex-m3", "baremetal-cortex-m7", "baremetal-riscv32"} {
		target, ok := parseCompilerTarget(name)
		if !ok {
			t.Fatalf("unknown target %s", name)
		}
		for _, fixture := range []string{"fixed_storage", "statics", "static_edges"} {
			t.Run(name+"/"+fixture, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join("..", "..", "testdata", "build", "native", fixture+".sec")
				source, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				analyzed := parseAndAnalyzeSourceForTargetWithAnalyzerMode(string(source), path, target, false)
				text, _ := emitSecDialect(analyzed, path, target, nativeTrackMaxPackage)
				dir := t.TempDir()
				secPath, dialectPath := filepath.Join(dir, "in.sec.mlir"), filepath.Join(dir, "out.llvm.mlir")
				irPath := filepath.Join(dir, "out.ll")
				if err := os.WriteFile(secPath, text, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := toolchain.LowerSecToLLVM(secPath, dialectPath, ""); err != nil {
					t.Fatal(err)
				}
				if err := toolchain.TranslateToLLVMIR(dialectPath, irPath); err != nil {
					t.Fatal(err)
				}
				ir, err := os.ReadFile(irPath)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(ir), "\ndefine ") {
					t.Error("the module defines nothing")
				}
				for _, match := range outsideDeclaration.FindAllStringSubmatch(string(ir), -1) {
					if !strings.HasPrefix(match[1], "llvm.") {
						t.Errorf("the program needs %s from outside", match[1])
					}
				}
			})
		}
	}
}
