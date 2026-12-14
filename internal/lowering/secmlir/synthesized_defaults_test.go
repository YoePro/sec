package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// synthesizedDefaultsSource covers the synthesized defaults of mutable
// bindings: scalars and strings, enums, structs with range fields, owned
// structs, a struct with an owning dynamic-array field, omitted fields,
// fixed arrays of named, struct, owned and string elements, owning dynamic
// arrays, and the template form for non-trivial fixed-array elements.
const synthesizedDefaultsSource = `module main

type Handle struct { id: int }
impl Handle { free {} }
type Small int range 3..9
type Pt struct { x: int, y: Small }
type Holder struct { h: Handle, n: int }
type Bag struct { v: int[], n: Small }
enum Color { red, green }

fn Scalar() int {
    let mut x: int
    x = x + 1
    return x
}

fn Text() uint {
    let mut s: string
    s = s
    return len(s)
}

fn Choice() int {
    let mut c: Color
    if c == Color.red {
        c = Color.green
    }
    return 0
}

fn Point() int {
    let mut p: Pt
    p.x = 2
    return p.x
}

fn Owned() int {
    let mut h: Holder
    h.n = 2
    return h.n
}

fn WithOwner() uint {
    let mut b: Bag
    b.n = 4
    return b.v.Len
}

fn Omitted() uint {
    let b := Bag { }
    return b.v.Len
}

fn OmittedOwned() int {
    let h := Holder { n: 1 }
    return h.h.id
}

fn Named() Small {
    let mut a: Small[3]
    a[0] = 4
    return a[1]
}

fn Points() int {
    let mut a: Pt[2]
    a[1].x = 3
    return a[0].x
}

fn TakeHandles(-> a: Handle[2]) int {
    discard a
    return 0
}

fn Handles() int {
    let mut a: Handle[2]
    return TakeHandles(<-a)
}

fn Strings() uint {
    let mut a: string[2]
    a[0] = "x"
    return a[1].SizeOf
}

fn Points2() uint {
    let mut a: Pt[]
    return a.Len
}

fn TakeBags(-> a: Bag[2]) uint {
    discard a
    return 0
}

fn Bags() uint {
    let mut a: Bag[2]
    return TakeBags(<-a)
}

fn TakeOwners(-> a: int[2][]) uint {
    discard a
    return 0
}

fn Owners() uint {
    let mut a: int[2][]
    return TakeOwners(<-a)
}

fn main() int {
    return 0
}
`

// The synthesized defaults of mutable bindings, struct fields, fixed arrays
// and owning dynamic arrays lower through Semantic IR to schema-14 Sec MLIR
// and pass the real dialect's ownership, cleanup, destruction-plan and
// dynamic-array verifiers on 32- and 64-bit plans; the non-trivial
// fixed-array elements use the template form of sec.array.default.
// Rules: rules/types/default_values.md — "Backend lowering", §§ 29, 37, 49;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 24–27;
// rules/mlir/packages/sec-mlir-dialect_package17.md — § 65;
// rules/mlir/packages/sec-mlir-dialect_package18.md — § 7.
func TestSynthesizedDefaultsVerifyWithRealDialect(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage18Source(t, synthesizedDefaultsSource, arch, width)
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 14})
			if err != nil {
				t.Fatal(err)
			}
			text := string(output)
			if strings.Count(text, `"sec.array.default"(%`) != 2 || !strings.Contains(text, `"sec.dynamic_array.empty"`) {
				t.Fatalf("want two template array defaults and empty owners:\n%s", text)
			}
			verify := exec.Command(tool, "--sec-verify-ownership", "--sec-verify-cleanups", "--sec-verify-destruction-plans",
				"--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-strings", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}
