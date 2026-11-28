package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// MD-153 through schema-15 Sec MLIR: a HasResetHeadroom read becomes the
// read-only sec.arena.has_reset_headroom (one i1, transition none, the
// unchanged state and epoch, the runtime predicate at the 64-bit width), the
// guarded Reset keeps its transition with the proven-bounded advance citing
// that observation, and the module passes the Arena, Place, ownership and
// cleanup verifiers. An unguarded Reset in the same domain stays checked
// (T19, T21, T58, T60, T61).
// Rules: rules/memory/arena.md — § 132(11); rules/mlir/packages/sec-mlir-dialect_package19.md — MD-153 note.
func TestPackage19ArenaHeadroomObservation(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Cycle() void {
    let mut buffer: byte[64]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    if arena.HasResetHeadroom {
        arena.Reset()
    }
    arena.Reset()
}

fn Default() void {
    let mut arena: Arena
    if !arena.HasResetHeadroom {
        return
    }
    arena.Reset()
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	if strings.Count(text, `"sec.arena.has_reset_headroom"`) != 2 || strings.Count(text, `epoch_advance = "proven-bounded"`) != 2 || strings.Count(text, `epoch_advance = "checked"`) != 1 {
		t.Fatalf("schema-15 headroom module:\n%s", text)
	}
	for _, want := range []string{`headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@`, `epoch_proof = "has-reset-headroom@`, `transition = "none"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("schema-15 module lacks %q:\n%s", want, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, `"sec.arena.has_reset_headroom"`) && !strings.Contains(line, ") -> i1") {
			t.Fatalf("observation must produce one i1: %s", line)
		}
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards",
		"--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}
