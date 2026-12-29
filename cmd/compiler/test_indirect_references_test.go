package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	semantic "sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

const indirectlyReferencedCode = `module calc

interface Named {
    fn Id() int
}

interface Figure implements Named {
    fn Area() int
}

type Square struct { side: int }
type Line struct { length: int }

impl Square implements Figure {
    fn Id() int { return 1 }
    fn Area() int { return self.side * self.side }
}

impl Line implements Figure {
    fn Id() int { return 2 }
    fn Area() int { return self.length - self.length }
}

fn id(value: ref Named) int { return value.Id() }
fn measure(figure: ref Figure) int { return figure.Area() * 10 + id(figure) }

fn apply(value: int, step: fn(int) int) int { return step(value) }
fn double(value: int) int { return value * 2 }

fn join(a: string, b: string) Result[string, StringError] {
    let text := try a + b
    return Ok(text)
}

test "square" {
    let square := Square{side: 3}
    testing.ExpectEqual(91, measure(ref square))
}

test "line" {
    let line := Line{length: 3}
    testing.ExpectEqual(2, measure(ref line))
}

test "named function" {
    testing.ExpectEqual(8, apply(4, double))
}

test "lambda" {
    let step := fn(value: int) int { return value + 1 }
    testing.ExpectEqual(5, apply(4, step))
}

test "closure" {
    let by := Add(1, 2)
    let step := capture(by) fn(value: int) int { return value + by }
    testing.ExpectEqual(7, apply(4, step))
}

test "lambda in a subtest" {
    testing.Run("inner", fn() void {
        let step := fn(value: int) int { return value - 1 }
        testing.ExpectEqual(3, apply(4, step))
        testing.Run("allocates", fn() void {
            let text := try join("a", "b")
            testing.ExpectEqual("ab", text)
        })
    })
}
`

// TestSecTestKeepsIndirectlyReferencedCode runs tests that reach functions
// through values and interface tables instead of calls, all together and one
// at a time: each artifact holds the code its test needs, and only the
// dispatch tables that test uses. A subtest allocates in the context of its test.
// Rules: rules/tooling/testing.md — §§ 22.11, 28.7; rules/declarations/lambda-functions.md — § 38;
// rules/declarations/interfaces.md — § 7.2.
func TestSecTestKeepsIndirectlyReferencedCode(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": indirectlyReferencedCode})
	functions, tables := map[string]bool{}, 0
	observeTestArtifact = func(modules []*semantic.Module) {
		functions, tables = map[string]bool{}, 0
		for _, module := range modules {
			tables += len(module.InterfaceTables)
			for _, function := range module.Functions {
				functions[string(function.ID)] = true
			}
		}
	}
	defer func() { observeTestArtifact = nil }()
	for _, test := range []struct {
		pattern, summary string
		tables           int
		double           bool
	}{
		{".", "6 selected: 6 passed", 4, true},
		{"^line$", "1 selected: 1 passed", 2, false},
		{"^named function$", "1 selected: 1 passed", 0, true},
		{"^closure$", "1 selected: 1 passed", 0, false},
	} {
		var out bytes.Buffer
		if status := runTestCommand([]string{"--run", test.pattern, dir}, &out); status != testExitSuccess || !strings.Contains(out.String(), test.summary) {
			t.Fatalf("--run %s = %d\n%s", test.pattern, status, out.String())
		}
		if tables != test.tables || functions["callable-adapter:calc::double(int)"] != test.double {
			t.Fatalf("--run %s kept %d dispatch tables and %v", test.pattern, tables, functions)
		}
	}
}
