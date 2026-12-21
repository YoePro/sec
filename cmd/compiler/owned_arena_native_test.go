package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestOwnedArenaRuns builds and runs owned Arenas natively: WithCapacity and
// Growable over the hosted provider, HasResetHeadroom, checked and
// proven-bounded Reset, explicit and conditional Release, an InvalidSize
// creation failure propagated by try, the implicit destruction at scope and
// function exit, across early return, loop continue/break, a move into a
// callee and a return to the caller, plus the allocation-free default Arena{}
// and an omitted Arena initialization, also inside @noAlloc, and default and
// owned Arenas received by value (call result, moved parameter) that are
// observed, reset, released or destroyed there, and default and owned
// Arenas reset and observed through `ref mut Arena` / `ref Arena`
// parameters, also forwarded to another call (the exit status names the
// failing case).
// Rules: rules/memory/arena.md — §§ 7, 12-13, 29, 35-46, 51, 68, 131-132;
// rules/memory/reference_model.md — § 13;
// rules/memory/layout.md — § 21(8); rules/platform/target_profiles.md — § 41A.
func TestOwnedArenaRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/owned-arena/main.sec"); err != nil {
		t.Fatalf("owned-arena: status = %v, want 0 (another status names the failing case)", err)
	}
}

// TestArenaNewRuns builds and runs Arena.New[T] natively on fixed and
// growable owned Arenas: bool, integer, float, byte, uint64 and rune referents start at
// their zero default and keep independent values, exhausted capacity is
// AllocationError.OutOfMemory without changing earlier allocations, Reset
// lets later allocations reuse the backing, and a failed New propagates by
// try after its Arena was released; a Growable Arena grows by fresh chunks
// keeping earlier results and reuses its chunks after Reset (the exit
// status names the failing case); an out-of-bounds referent element traps.
// Rules: rules/memory/arena.md — §§ 13, 16-32, 35; rules/memory/layout.md — § 22(6);
// rules/memory/reference_model.md — §§ 33-34, 45.
func TestArenaNewRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	fixture := "../../testdata/build/native/arena-new/main.sec"
	if err := runNativeProgram(t, fixture); err != nil {
		t.Fatalf("arena-new: status = %v, want 0 (another status names the failing case)", err)
	}
	// An element index outside the referent array is the bounds panic
	// endpoint (a trap), not a write past the allocation.
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.sec")
	if err := os.WriteFile(outside, []byte(strings.Replace(string(source), "match Arrays(2)", "match Arrays(4)", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, outside); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("an out-of-bounds referent element did not trap: %v", err)
	}
}

// TestOwnedArenaNativeBoundaries keeps the Arena forms the native track does
// not lower yet at named capability boundaries instead of skipping their
// destruction: a reference to an Arena field (only whole Arena locals and
// Arena reference parameters are address-only references here, P26-07), a
// reference of any other type in a program that uses Arenas, an Arena
// stored in a struct field (struct destruction plan), a discarded
// Result[Arena, AllocationError] temporary, Arena.New of a T beyond
// scalars, integer enums and fixed arrays and structs of them (a struct with a string field), and Alloc,
// whose slice waits for MD-167.
// Rules: rules/memory/arena.md — §§ 46, 131; rules/compiler/compiler_pipeline.md — no hidden fallback.
func TestOwnedArenaNativeBoundaries(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for name, test := range map[string]struct{ body, want string }{
		"projection":       {"type Box struct {\n    arena: Arena\n}\n\nfn Clear(arena: ref mut Arena) int {\n    arena.Reset()\n    return 0\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut box := Box{arena: Arena{}}\n    return Ok(Clear(ref mut box.arena))\n}\n", "RefExpression"},
		"non-arena":        {"fn Peek(value: ref mut int) int {\n    *value = 1\n    return 0\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut arena := Arena{}\n    arena.Reset()\n    let mut count := 0\n    return Ok(Peek(ref mut count))\n}\n", "reference type ref mut int"},
		"field":            {"type Holder struct {\n    arena: Arena\n}\n\nfn Run() Result[int, AllocationError] {\n    let arena := try Arena.WithCapacity(64)\n    let holder := Holder{arena: <-arena}\n    return Ok(0)\n}\n", "sec.own.destroy_value"},
		"discard":          {"fn Run() Result[int, AllocationError] {\n    discard Arena.WithCapacity(64)\n    return Ok(0)\n}\n", "sec.own.discard"},
		"new-string-field": {"type Box struct {\n    name: string\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    let value := try arena.New[Box]()\n    discard value\n    return Ok(0)\n}\n", "reference type ref mut Box"},
		"alloc":            {"fn Run() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    let values := try arena.Alloc[int](2)\n    discard values\n    return Ok(0)\n}\n", "allocation lowering is unsupported"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.sec")
			program := "module main\n\n" + test.body + "\nfn main() int {\n    match Run() {\n        Ok(code) => {\n            return code\n        }\n        Err(_) => {\n            return 9\n        }\n    }\n}\n"
			if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
				t.Fatal(err)
			}
			_, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", filepath.Join(dir, "program"))
			if code == 0 || !strings.Contains(stderr, "unsupported-lowering") || !strings.Contains(stderr, test.want) {
				t.Fatalf("code %d, stderr:\n%s", code, stderr)
			}
		})
	}
}
