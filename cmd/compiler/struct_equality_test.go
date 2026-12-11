package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

const structEqualityProgram = `module main

type Kind enum { Circle, Square }
type Level int range 1..10
type Ratio float64 range -1..1

type Inner struct {
    level: Level,
    kind: Kind,
    mark: char,
}

type Figure struct {
    size: int64,
    scale: float64,
    ratio: Ratio,
    inner: Inner,
    visible: bool,
    wait: duration,
}

fn Same(first: Figure, second: Figure) bool {
    return first == second
}

fn Differs(first: Figure, second: Figure) bool {
    return first != second
}

fn main() int {
    let figure := Figure { size: 3, scale: 1.5, ratio: 0.5, inner: Inner { level: 2, kind: Kind.Circle, mark: 'a' }, visible: true, wait: duration(2000<ms>) }
    if Same(figure, figure) && !Differs(figure, figure) {
        return 0
    }
    return 1
}
`

// struct.md § 13 / operators.md § 51(5): derived struct equality reaches
// verified Sec MLIR as field projections compared in declaration order with
// each field's own equality (integer, float, constrained named, enum, char,
// bool, duration, nested struct). Physical struct values reach LLVM with
// SEC-MLIR-P24 (lowering.layout, P24-45), not here.
// Rules: rules/declarations/struct.md — § 13; rules/foundations/operators.md — § 51.
func TestStructEqualityEmitsVerifiedSecMLIR(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "figure.sec")
	if err := os.WriteFile(file, []byte(structEqualityProgram), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "figure.mlir")
	if _, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", file, "-o", output); code != 0 {
		t.Fatalf("emit-sec-mlir exit %d: %s", code, stderr)
	}
	contents, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	text := string(contents)
	for _, want := range []string{`"sec.struct.extract"`, `"sec.enum.cmp"`, `"sec.float.cmp"`, `"sec.int.cmp"`, `%bool_not_`, `cf.cond_br`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in Sec MLIR:\n%s", want, text)
		}
	}
}
