package sema

import (
	"strings"
	"testing"
)

const spawnArenaPrefix = `module main

fn Read(values: ref int32[]) int32 { return values[0] }
fn UseArena(arena: ref mut Arena) void { arena.Reset() }
fn Hold(-> worker: Task[int32]) void { discard await worker }
fn Plain(value: int32) int32 { return value }

fn F(flag: bool) Result[void, AllocationError] { defer { discard flag }
    let mut buffer: byte[64]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    let x := try arena.Alloc[int32](1u)
`

// A spawned task or thread that receives an Arena-backed reference, or the
// Arena itself by reference, retains that dependency until completion
// metadata discharges it: a definite await or join of the handle. Reset and
// Release before that are rejected; a conditional completion or a handle
// moved elsewhere keeps the dependency (conservative).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 141;
// rules/concurrency/spawn.md — §§ 12–13; rules/memory/arena.md — §§ 36, 44.
func TestArenaDependencyRetainedBySpawnedExecution(t *testing.T) {
	const live = "while dependency"
	for name, tc := range map[string]struct{ body, want string }{
		"task then reset":     {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    arena.Reset()\n    discard await worker\n", live},
		"task then release":   {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    arena.Release()\n    discard await worker\n", live},
		"await then reset":    {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    discard await worker\n    arena.Reset()\n", ""},
		"thread then reset":   {"    let worker := try spawn thread Read(x) { Err(_) => { return Ok() } }\n    arena.Reset()\n    join worker\n", live},
		"join then reset":     {"    let worker := try spawn thread Read(x) { Err(_) => { return Ok() } }\n    join worker\n    arena.Reset()\n", ""},
		"await on both paths": {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    if flag {\n        discard await worker\n    } else {\n        discard await worker\n    }\n    arena.Reset()\n", ""},
		"await on one path":   {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    if flag {\n        discard await worker\n    } else {\n        Hold(<-worker)\n    }\n    arena.Reset()\n", live},
		"handle moved away":   {"    let worker := try spawn Read(x) { Err(_) => { return Ok() } }\n    Hold(<-worker)\n    arena.Reset()\n", live},
		"arena by reference":  {"    let worker := try spawn UseArena(ref mut arena) { Err(_) => { return Ok() } }\n    arena.Reset()\n    discard await worker\n", "while it is mutably borrowed"},
		"no Arena input":      {"    discard x\n    let worker := try spawn Plain(1) { Err(_) => { return Ok() } }\n    arena.Reset()\n    discard await worker\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, spawnArenaPrefix+tc.body+"    return Ok()\n}\n")
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				return
			}
			for _, err := range errs {
				if strings.Contains(err.Message, tc.want) && strings.Contains(err.Help, "await or join") {
					return
				}
			}
			t.Fatalf("want %q with spawn help, got %v", tc.want, errs)
		})
	}
}

// Arena-backed foreign retention stays on the FFI contract: a ref argument is
// a call-bounded borrow, so a later Reset is accepted; a RawPtr passed to
// foreign code is an unknown (conservative) foreign retention fact, and the
// raw pointer does not keep the Arena alive, so Reset is accepted while the
// safe Arena view still becomes stale.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 142;
// rules/platform/ffi.md — §§ 10, 12; rules/memory/raw_pointers.md — §§ 17(5), 24(6).
func TestArenaForeignRetentionBoundary(t *testing.T) {
	const prefix = "module main\n\nextern \"C\" fn Inspect(value: ref int32) int32\nunsafe extern \"C\" fn Keep(value: RawPtr[int32]) void\n\nfn F() Result[void, AllocationError] {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n    let x := try arena.Alloc[int32](2u)\n"
	_, errs := analyzeSourceWithAnalyzerRaw(t, prefix+"    discard Inspect(x[0])\n    arena.Reset()\n    return Ok()\n}\n")
	if len(errs) != 0 {
		t.Fatalf("a call-bounded foreign borrow must not block Reset: %v", errs)
	}
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, prefix+"    unsafe {\n        let raw: RawPtr[int32] := x[0].Ptr\n        Keep(raw)\n    }\n    arena.Reset()\n    let y := x[1]\n    discard y\n    return Ok()\n}\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "cannot use x after arena arena was reset") {
		t.Fatalf("RawPtr must not keep the Arena alive; only the stale safe view is rejected: %v", errs)
	}
	unknown := false
	for _, fact := range analyzer.EscapeAnalysis().Facts() {
		if fact.Mode == EscapeModeForeignRetention && fact.Unknown && len(fact.Sources) == 1 && fact.Sources[0].Name == "raw" {
			unknown = true
		}
	}
	if !unknown {
		t.Fatal("the RawPtr passed to foreign code must be an unknown foreign retention fact")
	}
}
