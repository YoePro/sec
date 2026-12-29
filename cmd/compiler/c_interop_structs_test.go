package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/mlir"
	"sec/internal/testsupport"
)

// C structs, bitfields, unions and enums cross in both directions, by value, by reference and
// through a C function pointer, between Sec and an object of the platform's C compiler.
// Rules: rules/platform/ffi.md — §§ 15–24; rules/platform/abi.md — §§ 10–14.
func TestForeignTypesMatchTheCCompiler(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	for _, name := range []string{"structs", "enums", "unions", "bitfields", "flexible", "integers", "long_double"} {
		t.Run(name, func(t *testing.T) {
			if name == "long_double" && runtime.GOARCH != "amd64" {
				t.Skip("the fixture has the range of x87's long double")
			}
			source := "../../testdata/build/c_interop/" + name
			text, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source+".sec", "-o", "-")
			if code != 0 {
				t.Fatalf("emit-llvm: %d %s", code, stderr)
			}
			dir := t.TempDir()
			ir, program := filepath.Join(dir, "sec.ll"), filepath.Join(dir, "program")
			// The C side owns main.
			if err := os.WriteFile(ir, []byte(strings.ReplaceAll(text, "@main()", "@sec_entry()")), 0o600); err != nil {
				t.Fatal(err)
			}
			if name == "long_double" {
				// LLVM's text form of a wide constant differs between versions,
				// so the compiler's own LLVM reads it.
				object := filepath.Join(dir, "sec.o")
				if err := mlir.NewToolchain("").CompileObject(ir, object, "x86_64-pc-linux-gnu"); err != nil {
					t.Fatal(err)
				}
				ir = object
			}
			if output, err := exec.Command(clang, "-Wno-override-module", "-O1", ir, source+".c", "-lm", "-o", program).CombinedOutput(); err != nil {
				t.Fatalf("clang: %v\n%s", err, output)
			}
			if output, err := exec.Command(program).CombinedOutput(); err != nil {
				t.Fatalf("Sec and C disagree: %v %s", err, output)
			}
		})
	}
}

// The C ABI of the target decides whether int, uint and 128-bit integers cross;
// no ABI has a 256-bit integer.
// Rules: rules/platform/ffi.md — § 9; rules/platform/abi.md — § 19.
func TestForeignIntegersFollowTheTargetABI(t *testing.T) {
	directory := t.TempDir()
	write := func(name, declaration string) string {
		path := filepath.Join(directory, name+".sec")
		if err := os.WriteFile(path, []byte("module main\n\n"+declaration+"\n\nfn main() void { }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	native := write("native", `extern "C" fn Native(value: int, other: ref mut uint) uint`)
	wide := write("wide", `extern "C" fn Wide(value: int128) uint128`)
	wider := write("wider", `extern "C" fn Wider(value: RawPtr[int256]) int256`)
	for target, supported := range map[string]bool{"linux-amd64": true, "linux-arm64": true, "darwin-arm64": true, "linux-riscv64": true,
		"windows-amd64": false, "windows-arm64": false, "linux-armv7": false, "baremetal-riscv32": false} {
		t.Run(target, func(t *testing.T) {
			if _, stderr, code := runCLIForDiagnostics(t, "check", native, "--target", target); code != 0 {
				t.Errorf("int and uint: %d %s", code, stderr)
			}
			_, stderr, code := runCLIForDiagnostics(t, "check", wide, "--target", target)
			if (code == 0) != supported || !supported && strings.Count(stderr, "the foreign ABI defines no 128-bit integer") != 2 {
				t.Errorf("int128: %d %s", code, stderr)
			}
			if _, stderr, code := runCLIForDiagnostics(t, "check", wider, "--target", target); code == 0 || strings.Count(stderr, "S1079") != 1 {
				t.Errorf("int256: %d %s", code, stderr)
			}
		})
	}
}

// The Arm targets, whose objects this host cannot run, get the signatures
// clang writes for the same C declarations.
// Rules: rules/platform/abi.md — §§ 10–15; rules/platform/ffi.md — § 49.
func TestForeignStructSignaturesPerTarget(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for target, want := range map[string][]string{
		"linux-arm64": {
			"declare [2 x i64] @MixedNext([2 x i64])",
			"declare void @LargeNext(ptr noalias sret(<{ [5 x i8], [3 x i8], [8 x i8], double }>) align 8, ptr align 8)",
			"declare [2 x i64] @TightNext([2 x i64])",
			"declare [2 x i64] @PointMove([2 x i64], i32)",
			"declare void @AlignedNext(ptr noalias sret(<{ i32, [28 x i8] }>) align 32, ptr align 32)",
			"declare [3 x float] @PixelTurn([3 x float])",
			"declare fp128 @Halve(fp128)",
			"declare fp128 @OneNext(fp128)",
			"declare [2 x fp128] @PairSwap([2 x fp128])",
			"declare void @TaggedNext(ptr noalias sret({ i32, fp128, i8 }) align 16, ptr align 16)",
			"declare i128 @EitherNext(i128)",
		},
		"linux-armv7": {
			"declare i32 @FlagsNext(i32)",
			"declare void @TightNext(ptr noalias sret(<{ i8, [4 x i8], [0 x i8], i32 }>) align 1, i32, i32, i32)",
			"declare void @RealNext(ptr noalias sret({ float, [1 x i8] }) align 4, i32, i32)",
			"declare void @PointMove(ptr noalias sret({ i32, double }) align 8, i64, i64, i32)",
			"declare void @BytesNext(ptr noalias sret(<{ i8, i32, i8 }>) align 1, i32, i32)",
			"declare void @AlignedNext(ptr noalias sret(<{ i32, [28 x i8] }>) align 32, i32, i32, i32, i32, i32, i32, i32, i32)",
		},
	} {
		t.Run(target, func(t *testing.T) {
			text := ""
			names := []string{"structs", "bitfields"}
			if target == "linux-arm64" {
				names = append(names, "long_double")
			}
			for _, name := range names {
				ir, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/c_interop/"+name+".sec", "--target", target, "-o", "-")
				if code != 0 {
					t.Fatalf("emit-llvm %s: %d %s", name, code, stderr)
				}
				text += ir
			}
			for _, signature := range want {
				if !strings.Contains(text, signature) {
					t.Errorf("%s lacks %s", target, signature)
				}
			}
		})
	}
}

// What the lowering does not do with a wide `long double` is named before the
// MLIR verifier sees it.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 17.
func TestLongDoubleBoundaries(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for name, test := range map[string]struct{ source, feature string }{
		"to-decimal":   {"fn F(x: c::long_double) Result[decimal, ConversionError] { return Ok(try decimal(x)) }", "of an 80-bit or 128-bit C long double"},
		"from-decimal": {"fn F(x: decimal) Result[c::long_double, ConversionError] { return Ok(try c::long_double(x)) }", "of an 80-bit or 128-bit C long double"},
		"contract":     {"type Share c::long_double range 0.0..1.0\nfn F(x: c::long_double) Result[Share, ConversionError] { return Ok(try Share(x)) }", "float contract requires a selected binary32/binary64 format"},
		"text":         {"fn F(x: c::long_double) Result[string, StringError] { return Ok(try x.ToString()) }", "does not lower 'sec.string.materialize'"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name+".sec")
			if err := os.WriteFile(path, []byte("module main\n\n"+test.source+"\n\nfn main() void { }\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runCLIForDiagnostics(t, "emit-llvm", path, "--target", "linux-amd64", "-o", "-")
			if code == 0 || !strings.Contains(stderr, "[unsupported-lowering]") || !strings.Contains(stderr, test.feature) {
				t.Errorf("%d %s", code, stderr)
			}
		})
	}
}
