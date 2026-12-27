package semantic

import (
	"strings"
	"testing"
)

// A test control flow decides is a constant. One it does not reads the states
// of exactly the parts some path ended, and names the owner last. A defer body
// that ends and reassigns an outer owner makes its registration responsible
// again.
//
// Rules:
//   - rules/memory/ownership.md — §§ 21.3, 35(35)–(37)
//   - rules/compiler/semantic_ir.md — §§ 38, 40(5), 44
func TestRuntimeAvailabilityOperations(t *testing.T) {
	for _, test := range []struct {
		name, body    string
		want, lacking []string
		tests         int
	}{
		{"decided", `    let value := Make(1)
    if value is available { Sink(<-value) }
    discard flag`, nil, []string{"own.is-available"}, 0},
		{"one path moved", `    let value := Make(1)
    if flag { Sink(<-value) }
    if value is available { Sink(<-value) }`, nil, nil, 1},
		{"each test reads its own", `    let first := Make(1)
    let second := Make(2)
    if flag { Sink(<-first) }
    if first is available { Sink(<-first) }
    if second is available { Sink(<-second) }`, nil, nil, 1},
		{"defer body restores", `    let mut value := Make(1)
    defer {
        discard value
        value = Make(2)
    }
    discard flag`, []string{"cleanup.restore action="}, []string{"own.is-available"}, 0},
		{"defer body without an assignment", `    let value := Make(1)
    defer { discard value }
    discard flag`, nil, []string{"cleanup.restore"}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, err := analyzedModule(t, ownedLocalSource+`
fn Sink(-> h: Handle) void {
}

fn Use(flag: bool) void {
`+test.body+`
}

fn main() int {
    return 0
}
`, 17)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			text := Format(module)
			if got := strings.Count(text, "own.is-available"); got != test.tests {
				t.Errorf("%d run-time tests, want %d:\n%s", got, test.tests, text)
			}
			for _, want := range test.want {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q:\n%s", want, text)
				}
			}
			for _, lacking := range test.lacking {
				if strings.Contains(text, lacking) {
					t.Errorf("unexpected %q:\n%s", lacking, text)
				}
			}
		})
	}
}

// The verifier accepts states and one tested owner, last.
// Rules: rules/compiler/semantic_ir.md — § 38.
func TestAvailabilityTestOperands(t *testing.T) {
	types := NewTypeTable()
	boolType := types.Intern(Type{Kind: TypeBool, Name: "bool"})
	boxType := types.Intern(Type{Kind: TypeStruct, Name: "Box", Module: "main", Identity: "main::Box"})
	module := &Module{Types: types}
	values := map[ValueID]Value{1: {ID: 1, Type: boolType}, 2: {ID: 2, Type: boolType}, 3: {ID: 3, Type: boxType}}
	for _, test := range []struct {
		name     string
		operands []ValueID
		result   TypeID
		want     string
	}{
		{"one state", []ValueID{1}, boolType, ""},
		{"states and owner", []ValueID{1, 2, 3}, boolType, ""},
		{"nothing", nil, boolType, "takes states and produces bool"},
		{"owner alone", []ValueID{3}, boolType, "operand 0 is neither a state nor the tested owner"},
		{"owner first", []ValueID{3, 1}, boolType, "operand 0 is neither a state nor the tested owner"},
		{"owner in the middle", []ValueID{1, 3, 2}, boolType, "operand 1 is neither a state nor the tested owner"},
		{"result", []ValueID{1}, boxType, "takes states and produces bool"},
	} {
		op := Operation{Operands: test.operands, Results: []Value{{ID: 4, Type: test.result}}}
		err := verifyAvailabilityTest(module, op, values)
		if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v, want %q", test.name, err, test.want)
		}
	}
}
