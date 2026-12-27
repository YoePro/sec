package sema

import (
	"slices"
	"strings"
	"testing"
)

const deferOwnerTypes = `module main

type Handle struct {
    id: int,
}

impl Handle {
    free {
        Push(self.id)
    }
}

fn Push(value: int) void {
    discard value
}

fn Take(->h: Handle) int {
    return h.id
}
`

// A defer keeps the owners it reaches through references, and only those.
// Rules: rules/control-flow/defer.md — §§ 8, 10, 11; rules/memory/arena.md — § 44(1).
func TestDeferRequiresReferencedOwners(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, deferOwnerTypes+`
fn Run(flag: bool) Result[int, AllocationError] {
    if flag {
        let mut arena := try Arena.WithCapacity(64)
        let mut spare := try Arena.WithCapacity(64)
        let slot := try arena.New[int]()
        let other := try spare.New[int]()
        *other = 1
        *slot = 2
        let mut items: int[] := []
        let part := ref items[..]
        let unused := Handle{ id: 3 }
        Push(unused.id)
        defer {
            Push(*slot)
            for item in part {
                Push(item)
            }
        }
    }
    return Ok(0)
}
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	// The lines of `arena` and `items` in the program.
	var lines []int
	for token, binding := range analyzer.bindingIDs {
		if analyzer.DeferRequiresOwner(binding) {
			lines = append(lines, token.Line)
		}
	}
	slices.Sort(lines)
	first := strings.Count(deferOwnerTypes, "\n") + 4
	if !slices.Equal(lines, []int{first, first + 6}) {
		t.Fatalf("required owners at lines %v, want the Arena at %d and the array at %d", lines, first, first+6)
	}
}

// Every iteration has its own instance of a body binding: only a defer of the
// same iteration keeps it from being moved.
// Rules: rules/control-flow/defer.md — §§ 10, 13.
func TestDeferHoldsOnlyItsOwnIteration(t *testing.T) {
	loop := func(first, second string) string {
		return deferOwnerTypes + `
fn main() int {
    for i in 1..3 {
        let h := Handle{ id: i }
` + first + second + `    }
    return 0
}
`
	}
	registered := "        defer {\n            Push(h.id)\n        }\n"
	moved := "        if i == 2 {\n            Push(Take(<-h))\n            continue\n        }\n"
	if errors := analyzeSource(t, loop(moved, registered)); len(errors) != 0 {
		t.Fatalf("a defer of an earlier iteration holds this one: %v", errors)
	}
	errors := analyzeSource(t, loop(registered, moved))
	if len(errors) == 0 || !strings.Contains(errors[0].Error(), "required by defer") {
		t.Fatalf("the registered instance was moved: %v", errors)
	}
}

// Integer cases that together admit every value leave no unmatched path.
// Rules: rules/control-flow/flowcontrol_switch.md — §§ 32-33.
func TestSwitchIntegerDomainCoverage(t *testing.T) {
	for _, test := range []struct {
		name, typ, cases string
		complete         bool
	}{
		{"relations", "int", "case < 0: return 1\n case 0: return 2\n case > 0: return 3", true},
		{"fixed width", "int8", "case -128..-1: return 1\n case 0..126: return 2\n case 127: return 3", true},
		{"unsigned", "uint8", "case <= 9: return 1\n case > 9: return 2", true},
		{"contract", "Percent", "case 0..49: return 1\n case 50..100: return 2", true},
		{"gap", "int8", "case < 0: return 1\n case > 0: return 2", false},
		{"open end", "uint8", "case 0..254: return 1", false},
		{"target width", "int", "case < 0: return 1\n case 0..9223372036854775807: return 2", false},
		{"unknown bound", "int", "case < limit: return 1\n case >= limit: return 2", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzer(t, "module main\ntype Percent int range 0..100\nfn F(n: "+test.typ+", limit: int) int {\n switch n {\n "+test.cases+"\n }\n}\nfn main() int { return 0 }\n")
			complete := !strings.Contains(joinErrors(errors), "must return int")
			if complete != test.complete {
				t.Fatalf("complete = %v, want %v: %v", complete, test.complete, errors)
			}
			for statement, flow := range analyzer.resolvedSwitchFlows {
				if statement != nil && flow.Exhaustive != test.complete {
					t.Fatalf("published coverage %v, want %v", flow.Exhaustive, test.complete)
				}
			}
		})
	}
}

func joinErrors(errors []Error) string {
	var lines []string
	for _, err := range errors {
		lines = append(lines, err.Error())
	}
	return strings.Join(lines, "\n")
}
