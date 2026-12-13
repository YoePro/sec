package semantic

import (
	"errors"
	"strings"
	"testing"
)

// struct.md § 13 / operators.md § 51(5): derived struct equality compares
// the stored fields in declaration order, recursing into nested structs,
// and leaves at the first unequal field; != is the negated result. A field
// without a runtime equality plan names the boundary instead of guessing.
// Rules: rules/declarations/struct.md — § 13; rules/foundations/operators.md — § 51.
func TestStructEqualityLowersFieldByField(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Kind enum { A, B }
type Level int range 1..10

type Inner struct {
    level: Level,
    kind: Kind,
}

type Point struct {
    x: int,
    y: float64,
    inner: Inner,
    flag: bool,
}

fn Same(a: Point, b: Point) bool {
    return a == b
}

fn Differs(a: Point, b: Point) bool {
    return a != b
}

fn main() int {
    let p := Point { x: 1, y: 2.0, inner: Inner { level: 3, kind: Kind.A }, flag: true }
    if Same(p, p) && !Differs(p, p) {
        return 0
    }
    return 1
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		if fn.Name != "Same" && fn.Name != "Differs" {
			continue
		}
		counts := map[OpKind]int{}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				counts[op.Kind]++
			}
		}
		// Four Point fields and two Inner fields are read from both sides;
		// five scalar leaves (x, y, level, kind, flag) each exit early when
		// unequal; flag compares through a typed bool merge.
		if counts[OpStructExtractField] != 12 || counts[OpIntCompare] != 2 || counts[OpFloatCompare] != 1 || counts[OpEnumCompare] != 1 {
			t.Fatalf("%s operations = %v", fn.Name, counts)
		}
		wantNot := 1
		if fn.Name == "Differs" {
			wantNot = 2
		}
		if counts[OpBoolNot] != wantNot {
			t.Fatalf("%s bool.not = %d, want %d", fn.Name, counts[OpBoolNot], wantNot)
		}
	}
}

func TestStructEqualityNamesUnloweredFieldEquality(t *testing.T) {
	// A field type without a resolved equality names the field; a named
	// string field compares its base content (P23 §§ 6, 12).
	_, err := analyzedModule(t, `module main

type Tagged struct {
    id: int,
    choice: Option[int],
}

fn Same(a: Tagged, b: Tagged) bool {
    return a == b
}

fn main() int {
    return 0
}
`, 21)
	var unsupported *UnsupportedFeatureError
	if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "derived struct equality (equality of field choice of type") {
		t.Fatalf("err = %v", err)
	}
	module, err := analyzedModule(t, `module main

type Label string

type Tagged struct {
    id: int,
    name: Label,
}

fn Same(a: Tagged, b: Tagged) bool {
    return a == b
}

fn main() int {
    return 0
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	if text := Format(module); !strings.Contains(text, "string.equals %") || !strings.Contains(text, "named.convert %") {
		t.Fatalf("named string field equality must read its base:\n%s", text)
	}
}
