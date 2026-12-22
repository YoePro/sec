package sema

import (
	"strings"
	"testing"
)

// impl.md § 10: an impl inside an impl implements a type its owner declares,
// at any depth and wherever its free or members stand, and never an unrelated
// module-level type.
// Rules: rules/declarations/impl.md — §§ 10, 19.
func TestNestedImplementations(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main
type Vehicle struct { engine: Vehicle.Engine }
impl Vehicle {
    type Engine struct { power: int }
    impl Engine {
        type Part struct { id: int }
        impl Part {
            fn Id() int { return self.id }
            free { }
        }
    }
}
impl extends Vehicle.Engine {
    fn Double() int { return self.power * 2 }
}
fn Use(v: Vehicle, p: Vehicle.Engine.Part) int { return v.engine.Double() + p.Id() }
`)
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if !analyzer.types["Vehicle.Engine.Part"].CustomFree {
		t.Fatal("the free of a nested type is not registered")
	}
	for _, tc := range []struct{ body, want string }{
		{"impl Engine { }", "nested impl target Engine is not owned by Vehicle"},
		{"type Seat struct { n: int }\n impl Seat { }\n impl Seat { }", "duplicate impl block for Vehicle.Seat"},
	} {
		_, errs := analyzeSourceWithAnalyzerRaw(t, "module main\ntype Engine struct { n: int }\ntype Vehicle struct { n: int }\nimpl Vehicle { "+tc.body+" }\n")
		if len(errs) != 1 || !strings.Contains(errs[0].Message, tc.want) {
			t.Fatalf("%s: errors = %v, want %q", tc.body, errs, tc.want)
		}
	}
}
