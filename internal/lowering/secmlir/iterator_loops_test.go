package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// A compiler-known Iterator[T] loop over reusable iterator storage lowers
// from Sema's ResolvedForIteration plan: each iteration borrows the storage
// as Sema planned, calls the resolved concrete Next directly, tests Some and
// binds the copy-trivial payload (or discards it); None and break leave the
// loop. Semantic IR and schema 13 pass every verifier. A fresh temporary
// iterator is evaluated once into loop-owned storage; an owning one is
// destroyed after the loop and on each return out of it.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — § 37 "Iterator protocol"
//   - rules/compiler/semantic_ir.md — § 65(2), § 66(1)
func TestSchema13IteratorLoops(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/semantic_ir/iterator_loops.sec")
	if err != nil {
		t.Fatal(err)
	}
	build := func(text string) (*semantic.Module, error) {
		t.Helper()
		parsed := parser.New(lexer.NewWithFile(text, "iterator.sec")).Parse()
		if parsed.HasErrors {
			t.Fatal(parsed.Diagnostics)
		}
		analyzer := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64})
		if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
			t.Fatal(errors)
		}
		return semantic.Build(parsed.Program, analyzer, semantic.BuildOptions{RequestedModule: "main", SourceFiles: []string{"iterator.sec"}, MaxPackage: 18})
	}
	module, err := build(string(source))
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	text := semantic.Format(module)
	if got := strings.Count(text, "for-iterator"); got != 2 {
		t.Errorf("want 2 iterator loops, got %d:\n%s", got, text)
	}
	for _, want := range []string{
		`call.direct "main::Counter.Next()"(%5[mutable-reference])`,
		"union.is-variant %6 variant=#0", "[loop=@1 edge=condition]",
		"union.unwrap-payload %6 variant=#0[copy-trivial]", "[loop=@1 edge=break]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Semantic IR lacks %q:\n%s", want, text)
		}
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 13})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(output), `"sec.union.is_variant"`); got != 2 {
		t.Errorf("want 2 Some tests in the emitted module, got %d", got)
	}
	verify := exec.Command(tool, "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, result)
	}

	fresh := strings.Replace(string(source), "    let mut counter := Counter { current: 0, limit: 3 }\n    let mut total := 0\n    for value in counter {",
		"    let mut total := 0\n    for value in MakeCounter() {", 1)
	fresh = strings.Replace(fresh, "fn main() int {", "fn MakeCounter() Counter {\n    return Counter { current: 0, limit: 3 }\n}\n\nfn main() int {", 1)
	if fresh == string(source) {
		t.Fatal("fresh-temporary rewrite did not apply")
	}
	retained := buildVerified(t, build, fresh)
	if got := strings.Count(retained, "MakeCounter()\"("); got != 1 {
		t.Errorf("want one evaluation of the fresh iterator, got %d:\n%s", got, retained)
	}

	owning := buildVerified(t, build, `module main

type Queue struct {
    Items: int[],
    At: uint,
}

impl Queue implements Iterator[int] {
    fn Next() Option[int] {
        if self.At == self.Items.Len {
            return None()
        }
        self.At += 1
        return Some(self.Items[self.At - 1u])
    }
}

fn Make() Queue {
    let items: int[] := []
    return Queue { Items: <-items, At: 0u }
}

fn First(stop: int) int {
    for value in Make() {
        if value == stop {
            return value
        }
        if value > 9 {
            break
        }
    }
    return -1
}

fn main() int {
    return First(1)
}
`)
	// One destruction for the return inside the loop, one for the loop's exit.
	if got := strings.Count(owning, "temporary-end"); got != 2 {
		t.Errorf("want the iterator destroyed on both ways out, got %d:\n%s", got, owning)
	}
}

// buildVerified builds and verifies one module and returns its text.
func buildVerified(t *testing.T, build func(string) (*semantic.Module, error), text string) string {
	t.Helper()
	module, err := build(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	return semantic.Format(module)
}
