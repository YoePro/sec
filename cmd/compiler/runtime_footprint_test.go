package main

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// footprintSource isolates a complete source module from its comparison twins.
// Rules: rules/compiler/compiler_pipeline.md — source selection;
// rules/errors/panic.md — §29(7); rules/memory/unsafe.md — §53(9).
func footprintSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/build/runtime_footprint/" + name + ".sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "program.sec")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A mathematically proven-safe checked operation must not retain its failure
// endpoint once the native pipeline discharges the check. The test reaches
// LLVM, rather than assuming a Sema annotation or source spelling is sufficient.
// Rules: rules/errors/panic.md — §§2(4),24(4),29(7).
func TestPanicFreeNativeFootprint(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := footprintSource(t, "panic_free")
	llvm, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	if strings.Contains(llvm, "llvm.trap") {
		t.Fatalf("proven panic-free program retains a failure endpoint:\n%s", llvm)
	}
	codeBytes := footprintExecutable(t, source, false)
	if bytes.Contains(codeBytes, []byte{0x0f, 0x0b}) {
		t.Fatal("panic-free Sec machine functions retain UD2")
	}
	live := footprintSource(t, "panic_live")
	liveLLVM, stderr, code := runCLIForDiagnostics(t, "emit-llvm", live, "-o", "-")
	if code != 0 || !strings.Contains(liveLLVM, "llvm.trap") {
		t.Fatalf("reachable panic endpoint lost: %d %s\n%s", code, stderr, liveLLVM)
	}
	if codeBytes := footprintExecutable(t, live, true); !bytes.Contains(codeBytes, []byte{0x0f, 0x0b}) {
		t.Fatal("reachable panic lost its machine trap")
	}

}

// Unsafe changes caller proof obligations, not the runtime calling convention
// or implementation. Equal safe/unsafe programs must produce equal LLVM bodies.
// Rules: rules/memory/unsafe.md — §§46,49(6),53(9),55(10).
func TestUnsafeHasNoRuntimeFootprint(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	var outputs []string
	var machine [][]byte
	for _, name := range []string{"safe", "unsafe"} {
		source := footprintSource(t, name)
		if name == "unsafe" {
			dialect, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
			if code != 0 || !strings.Contains(dialect, "sec.unsafe = true") {
				t.Fatalf("unsafe callable provenance lost before lowering: %d %s\n%s", code, stderr, dialect)
			}
		}
		llvm, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", "-")
		if code != 0 {
			t.Fatalf("%s emit-llvm: %d %s", name, code, stderr)
		}
		outputs = append(outputs, llvm)
		machine = append(machine, footprintExecutable(t, source, false))
	}
	if !bytes.Equal(machine[0], machine[1]) {
		t.Fatal("unsafe changes executable machine code")
	}
	if outputs[0] != outputs[1] {
		t.Fatalf("unsafe adds native representation:\nsafe:\n%s\nunsafe:\n%s", outputs[0], outputs[1])
	}
	rejected := footprintSource(t, "unsafe_no_context_invalid")
	llvm, stderr, code := runCLIForDiagnostics(t, "emit-llvm", rejected, "-o", "-")
	if code != 3 || llvm != "" || !strings.Contains(stderr, "S1240") {
		t.Fatalf("unsafe caller obligations were erased: %d %s %s", code, llvm, stderr)
	}

}

// Inspect actual linked Sec machine functions and dependencies, then execute
// the artifact. Standard C startup/libc is allowed; a Sec runtime is not.
// Rules: rules/errors/panic.md — §§24,29(7);
// rules/memory/unsafe.md — §§46,53(9).
func footprintExecutable(t *testing.T, source string, trap bool) []byte {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("ELF/x86 native footprint inspection requires Linux amd64")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "program")
	_, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", program)
	if code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	file, err := elf.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	libraries, err := file.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	for _, library := range libraries {
		if !strings.HasPrefix(library, "libc.") {
			t.Fatalf("unexpected runtime dependency: %s", library)
		}
	}
	text := file.Section(".text")
	if text == nil {
		t.Fatal("binary lacks text section")
	}
	data, err := text.Data()
	if err != nil {
		t.Fatal(err)
	}
	symbols, err := file.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	var machine []byte
	count := 0
	for _, symbol := range symbols {
		lower := strings.ToLower(symbol.Name)
		if strings.Contains(lower, "unsafe_flag") || strings.HasPrefix(lower, "sec_runtime") || strings.HasPrefix(lower, "__sec_runtime") || strings.HasPrefix(lower, "__sec_unsafe") || strings.HasPrefix(lower, "__sec_panic") {
			t.Fatalf("unexpected runtime symbol: %s", symbol.Name)
		}
		if elf.ST_TYPE(symbol.Info) == elf.STT_FUNC && (symbol.Name == "main" || strings.HasPrefix(symbol.Name, "sec_fn_")) {
			if symbol.Value < text.Addr || symbol.Size > uint64(len(data)) || symbol.Value-text.Addr > uint64(len(data))-symbol.Size {
				t.Fatal("invalid Sec code symbol", symbol)
			}
			offset := symbol.Value - text.Addr
			machine = append(machine, data[offset:offset+symbol.Size]...)
			count++
		}
	}
	if count < 2 {
		t.Fatal("Sec command entry/functions missing from binary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program)
	command.Dir = filepath.Dir(program)
	err = command.Run()
	if ctx.Err() != nil {
		t.Fatal("native execution did not terminate", ctx.Err())
	}
	var exit *exec.ExitError
	if trap {
		if !errors.As(err, &exit) || exit.Exited() {
			t.Fatalf("reachable panic did not trap: %v", err)
		}
	} else if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("native status=%v; want 7", err)
	}
	return machine
}
