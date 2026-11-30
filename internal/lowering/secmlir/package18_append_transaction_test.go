package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// MD-135 through schema-14 Sec MLIR: a <- source of a non-trivial element is
// moved and its cleanup cancelled only right before append_prepared, the
// unaccepted temporary is destroyed on the failure edge, and the module
// passes the dynamic-array, storage-transition, ownership, cleanup and
// destruction-plan verifiers for both pointer widths (T01-T04, T15-T16,
// T54-T56, T66 executable boundary: native T[] allocation still waits for
// its provider).
// Rules: rules/collections/collections.md — § 6.7A; rules/mlir/packages/sec-mlir-dialect_package18.md — Amendment MD-135.
func TestPackage18NonTrivialAppendTransaction(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Source() Result[uint, CollectionError] {
    let mut outer: int[][]
    let mut inner: int[]
    try inner.Append(1)
    try outer.Append(<-inner)
    return Ok(outer.Len)
}

fn Handler() uint {
    let mut outer: int[][]
    let mut inner: int[]
    try outer.Append(<-inner) {
        Err(error) => {
            discard error
            return inner.Len
        }
    }
    return outer.Len
}

fn Temporary() Result[void, CollectionError] {
    let mut outer: int[][]
    try outer.Append([])
    return Ok()
}

fn main() int {
    return 0
}
`
	for _, target := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		module, err := buildPackage18Source(t, source, target.arch, target.width)
		if err != nil {
			t.Fatal(err)
		}
		output, err := EmitWithOptions(module, testPlan(target.width), EmitOptions{DialectVersion: 14})
		if err != nil {
			t.Fatal(err)
		}
		text := string(output)
		lines := strings.Split(text, "\n")
		for index, line := range lines {
			if strings.Contains(line, `"sec.dynamic_array.append_prepared"`) && strings.Contains(lines[index-1], `"sec.cleanup.cancel"`) &&
				!strings.Contains(lines[index-2], `"sec.own.move_from_place"`) {
				t.Fatalf("the source move must directly precede its cancel and append_prepared:\n%s", text)
			}
		}
		if strings.Count(text, `"sec.own.move_from_place"`) < 2 {
			t.Fatalf("both moved sources must lower:\n%s", text)
		}
		verify := exec.Command(tool, "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places",
			"--sec-verify-slice-guards", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-cleanups",
			"--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
		verify.Stdin = bytes.NewReader(output)
		if result, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s\n%s", err, result, text)
		}
	}
}
