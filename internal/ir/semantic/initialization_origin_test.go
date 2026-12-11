package semantic

import (
	"strings"
	"testing"
)

const initializationOriginSource = `module main

type Level int range 1..10
type Pick int in [2, 4, 8]
type Port int range 1..65535 default 8080

type Color enum {
    Red,
    Green default,
}

type P struct {
    a: int,
    r: Level,
    c: Color,
}

type Figure union { Dot { size: Level, label: int } Empty0 }

fn main() int {
    let mut xs: int[]
    let mut p: P
    let mut level: Level
    let mut pick: Pick
    let mut port: Port
    let mut arr: Level[3]
    let mut e: int := 4
    discard xs
    discard level
    discard pick
    discard port
    discard arr
    let q := P { a: 2 }
    let f := Figure.Dot { label: 1 }
    discard f
    return p.a + q.a + e
}
`

// default_values.md "Backend lowering" and A.5–A.9: Semantic IR keeps the
// origin of every compiler-synthesized default — the requesting context
// (declaration, omitted struct field, omitted union payload field, field of
// an aggregate default, fixed-array element) and the Sema default kind
// (primitive, range-, membership-derived, explicit type default, enum,
// struct, array, empty owning dynamic array) — and marks each declaration
// initializer explicit or default. The verifier rejects a mismatch.
// Rules: rules/types/default_values.md — "Backend lowering", A.5–A.9.
func TestInitializationOriginsInSemanticIR(t *testing.T) {
	module, err := analyzedModule(t, initializationOriginSource, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{
		"dynamic-array.empty default-origin=declaration/empty-dynamic-array",
		"default-origin=aggregate-field/primitive",
		"default-origin=aggregate-field/range",
		"default-origin=aggregate-field/enum",
		"default-origin=declaration/struct",
		"default-origin=declaration/range",
		"const.int 2 default-origin=declaration/membership",
		"const.int 8080 default-origin=declaration/explicit",
		"default-origin=array-element/range",
		"array.fill %",
		"default-origin=declaration/array",
		"default-origin=omitted-field/range",
		"default-origin=omitted-field/enum",
		"default-origin=payload-field/range",
		"init=explicit",
		"init=default",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	data, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(data)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if Format(restored) != text {
		t.Fatal("initialization origins changed across serialization")
	}

	// A declaration marked default must store a declaration default, and one
	// marked explicit must not.
	for _, test := range []struct {
		name   string
		mutate func(*Operation) bool
		want   string
	}{
		{"default without origin", func(op *Operation) bool {
			if op.Initialization == InitializationExplicit && op.Kind == OpStorageInit {
				op.Initialization = InitializationDefault
				return true
			}
			return false
		}, "is not a declaration default"},
		{"explicit over default", func(op *Operation) bool {
			if op.Initialization == InitializationDefault && op.Kind == OpStorageInit {
				op.Initialization = InitializationExplicit
				return true
			}
			return false
		}, "marked explicit stores the declaration default"},
		{"unknown context", func(op *Operation) bool {
			if op.DefaultOrigin != nil {
				op.DefaultOrigin = &DefaultOrigin{Context: "elsewhere", Kind: op.DefaultOrigin.Kind}
				return true
			}
			return false
		}, "unknown default context"},
		{"misplaced initialization", func(op *Operation) bool {
			if op.Kind == OpStorageDeclare {
				op.Initialization = InitializationExplicit
				return true
			}
			return false
		}, "cannot carry an initialization kind"},
	} {
		broken, err := analyzedModule(t, initializationOriginSource, 21)
		if err != nil {
			t.Fatal(err)
		}
		mutated := false
		for _, fn := range broken.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if !mutated && test.mutate(&block.Operations[index]) {
						mutated = true
					}
				}
			}
		}
		if !mutated {
			t.Fatalf("%s: no operation to mutate", test.name)
		}
		if err := Verify(broken); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: Verify = %v, want %q", test.name, err, test.want)
		}
	}
}
