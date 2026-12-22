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

// TestArenaReferencesRun builds and runs references in programs that use
// Arenas: `ref mut` to an Arena field reaches that field's own domain, and a reference of another type beside an Arena
// is an ordinary proven address (P26).
// Rules: rules/memory/arena.md — §§ 35, 46; rules/memory/reference_model.md — §§ 13, 16.
func TestArenaReferencesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for name, body := range map[string]string{
		"field":     "type Box struct {\n    arena: Arena\n}\n\nfn Clear(arena: ref mut Arena) int {\n    arena.Reset()\n    return 0\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut box := Box{arena: Arena{}}\n    return Ok(Clear(ref mut box.arena))\n}\n",
		"non-arena": "fn Peek(value: ref mut int) int {\n    *value = 1\n    return 0\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut arena := Arena{}\n    arena.Reset()\n    let mut count := 4\n    let peeked := Peek(ref mut count)\n    return Ok(peeked + count - 1)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "main.sec")
			program := "module main\n\n" + body + "\nfn main() int {\n    match Run() {\n        Ok(code) => {\n            return code\n        }\n        Err(_) => {\n            return 9\n        }\n    }\n}\n"
			if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := runNativeProgram(t, source); err != nil {
				t.Fatalf("status = %v, want 0", err)
			}
		})
	}
}

// TestOwnedArenaNativeBoundaries keeps the Arena forms the native track does
// not lower yet at named capability boundaries instead of skipping their
// destruction: a call whose callee could reset the Arena of a reference it
// receives or could return that reference (reference_model.md § 45(6)), a
// holder shared with an ordinary reference and the slice of Alloc (MD-167).
// Rules: rules/memory/arena.md — §§ 46, 131; rules/compiler/compiler_pipeline.md — no hidden fallback.
func TestOwnedArenaNativeBoundaries(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for name, test := range map[string]struct{ body, want string }{
		"mixed-holder":       {"fn Run() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    let mut local := 3\n    let mut current := ref mut local\n    *current = 4\n    current = try arena.New[int]()\n    return Ok(*current)\n}\n", "holds both an Arena reference and an ordinary one"},
		"argument-and-arena": {"fn Both(cell: ref mut int, arena: ref mut Arena) void {\n    arena.Reset()\n    *cell = 3\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    let mut other := try Arena.WithCapacity(64)\n    let cell := try arena.New[int]()\n    Both(cell, ref mut other)\n    return Ok(0)\n}\n", "an Arena reference together with an Arena it could reset"},
		"returned-either":    {"fn Either(first: ref mut int, second: ref mut int) ref mut int {\n    if *first == 0 {\n        return second\n    }\n    return first\n}\n\nfn Run() Result[int, AllocationError] {\n    let mut local := 3\n    let mut arena := try Arena.WithCapacity(64)\n    let cell := try arena.New[int]()\n    let either := Either(cell, ref mut local)\n    return Ok(*either)\n}\n", "may return an Arena reference or another one"},
		"alloc":              {"fn Run() Result[int, AllocationError] {\n    let mut arena := try Arena.WithCapacity(64)\n    let values := try arena.Alloc[int](2)\n    discard values\n    return Ok(0)\n}\n", "sec.arena.alloc"},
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

// TestImportedArenaReferencesRun uses Arena references that functions of
// another module return: a new allocation and one it was lent.
// Rules: rules/memory/reference_model.md — § 45(6); rules/memory/lifetime_analysis.md — § 28.
func TestImportedArenaReferencesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/imported_arena_references/main.sec"); err != nil {
		t.Fatalf("status = %v, want 0", err)
	}
}
