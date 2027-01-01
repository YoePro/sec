package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// The io.Println shape runs natively on linux-amd64 without FFI: a module
// with an overloaded-style RawSyscall over structured asm, a module with
// STDOUT, _sysWrite and Println over string.Ptr and uint(ptr), and a main
// that prints three lines (one empty, one non-ASCII). Both library modules
// are emitted at schema 20 (raw pointers, sec.asm); the asm keeps exactly
// its declared registers and clobbers. asm_rawptr passes a RawPtr[byte]
// directly as the rsi operand and checks the raw syscall result. mlir/test/Conversion/SecToLLVM/raw-pointers.mlir checks
// the string.data_ptr and raw_ptr.to_uint lowering itself.
// Rules: rules/platform/inline_assembly.md — §§ 15, 18, 25, 30, 40, 42;
// rules/memory/raw_pointers.md — §§ 9, 17(7), 32-33.
func TestPrintlnShapeRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := "../../testdata/build/native/println"
	text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", dir+"/sys/sys.sec", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-sec-mlir sys: %d %s", code, stderr)
	}
	for _, want := range []string{
		"sec.dialect_version = 21 : i32",
		`"sec.asm"(%v0, %v1, %v2, %v3) {text = "syscall", inputs = ["rax", "rdi", "rsi", "rdx"], outputs = ["rax"], clobbers = ["rcx", "r11", "memory"], output_aliases = ["result"]} : (ui64, ui64, ui64, ui64) -> si64`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("sys Sec MLIR lacks %s:\n%s", want, text)
		}
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", dir+"/main.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, want := string(output), "Hej\n\nåäö ✓\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	direct := filepath.Join(t.TempDir(), "direct")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/asm_rawptr.sec", "-o", direct); code != 0 {
		t.Fatalf("build asm_rawptr: %d %s", code, stderr)
	}
	output, err = exec.CommandContext(ctx, direct).Output()
	if err != nil || string(output) != "direkt\n" {
		t.Fatalf("asm_rawptr: %v %q (status 1: wrong syscall result)", err, output)
	}
}

// Typed raw access runs natively: Read/Write of int, uint, int32, byte and
// float pointees, element-scaled Offset and Difference, AddBytes, the
// uint-to-RawPtr conversion, `.Ptr` of scalar locals, null and is [not] null.
// Rules: rules/memory/raw_pointers.md — §§ 7(9a), 9, 11-12, 14, 17(7)-(9), 33.
func TestRawPointerAccessRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/raw_pointer_access.sec"); err != nil {
		t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
	}
}

// `.Ptr` of every plain-data Place runs natively: named, bool and RawPtr
// locals, struct and array locals, fields, runtime-indexed elements and
// nested chains, with struct Read/Write and Offset/Difference over structs.
// Rules: rules/memory/raw_pointers.md — §§ 11-14, 17(7)-(9), 33.
func TestRawPointerPlacesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/raw_pointer_places.sec"); err != nil {
		t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
	}
}

// Raw Read/Write of constrained named, integer-enum, Option, Result, union,
// decimal, rune and string-carrying pointees runs natively, each moving the
// representation the rest of the track places.
// Rules: rules/memory/raw_pointers.md — §§ 11-12, 17(7); rules/memory/layout.md — §§ 14-16, 19, 20(6).
func TestRawPointerTaggedAndValuePointeesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, fixture := range []string{"raw_pointer_tagged", "raw_pointer_values"} {
		if err := runNativeProgram(t, "../../testdata/build/native/"+fixture+".sec"); err != nil {
			t.Fatalf("%s: status = %v, want 0 (another status names the failing case)", fixture, err)
		}
	}
}

// An element address keeps the ordinary fixed-array bounds check: index 0
// writes and returns normally, index 3 stops at the bounds failure (a trap,
// as an ordinary out-of-range index) instead of writing past the array.
// Rules: rules/memory/raw_pointers.md — § 17(7); rules/memory/unsafe.md — § 7.
func TestRawPointerElementAddressKeepsBoundsCheck(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	err := runNativeProgram(t, "../../testdata/build/native/raw_pointer_element_bounds.sec")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != -1 {
		t.Fatalf("run = %v, want termination by the bounds failure (not a normal exit)", err)
	}
}

// A mutable RawPtr binding is one pointer slot, and raw-pointer equality
// compares address identity natively (eq and ne).
// Rules: rules/memory/raw_pointers.md — §§ 16, 33, 39(4).
func TestRawPointerEqualityAndStorageRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/raw_pointer_equality.sec"); err != nil {
		t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
	}
}

// The platform's own linux/amd64 RawSyscall runs natively: its asm cores use
// fixed-width operands and the public uint/int forms convert exactly.
// Rules: rules/platform/inline_assembly.md — §§ 23-25, 95-97.
func TestPlatformRawSyscallRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/platform_raw_syscall.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program).Output()
	if err != nil || string(output) != "plattform\n" {
		t.Fatalf("run: %v %q", err, output)
	}
}

// A benchmark-shaped program prints its results natively through
// out.PrintInt: a stack byte[24] default-initialized, digits written from the
// back, the tail written with buffer.Ptr.Offset(i) and a handled checked
// uint conversion of the length, plus recursion, loops, a bool sieve, struct
// updates and fixed-array iteration.
// Rules: rules/memory/raw_pointers.md — §§ 9, 33; rules/types/default_values.md — § 5;
// rules/control-flow/flowcontrol_for.md — § 15; rules/errors/errorhandling.md — §§ 15, 17.
func TestPrintNumbersRunsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/print_numbers/main.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, want := string(output), "start\n500500\n75025\n111\n168\n34\n1705\n44\n-1234\n0\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

// Fixed-array for loops, a heterogeneous Err(_) try and rune-by-value string
// traversal run natively.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 5, 12, 15, 19;
// rules/errors/errorhandling.md — §§ 15, 17; rules/types/types.md — § 25(5).
func TestFixedArrayForAndDiscardTryRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, fixture := range []string{"fixed_array_for", "try_discard_heterogeneous", "string_traversal"} {
		if err := runNativeProgram(t, "../../testdata/build/native/"+fixture+".sec"); err != nil {
			t.Fatalf("%s: status = %v, want 0 (another status names the failing case)", fixture, err)
		}
	}
}
