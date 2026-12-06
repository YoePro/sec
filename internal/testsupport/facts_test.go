package testsupport

import "testing"

func TestStructuredFactOracle(t *testing.T) {
	type fact struct {
		Identity string
		Path     []uint32
	}
	a, b := fact{"a", []uint32{1, 2}}, fact{"b", []uint32{3}}
	for _, c := range []struct {
		name   string
		actual []fact
		want   FactExpectation[fact]
		pass   bool
	}{
		{"exact-unordered", []fact{b, a}, FactExpectation[fact]{Mode: FactsExactly, Required: []fact{a, b}}, true},
		{"required-open", []fact{a, b}, FactExpectation[fact]{Mode: FactsContain, Required: []fact{a}}, true},
		{"forbidden-only", []fact{a}, FactExpectation[fact]{Mode: FactsContain, Forbidden: []fact{b}}, true},
		{"closed-empty", nil, FactExpectation[fact]{Mode: FactsExactly}, true},
		{"missing", []fact{a}, FactExpectation[fact]{Mode: FactsContain, Required: []fact{b}}, false},
		{"duplicate-required", []fact{a}, FactExpectation[fact]{Mode: FactsContain, Required: []fact{a, a}}, false},
		{"duplicate-actual", []fact{a, a}, FactExpectation[fact]{Mode: FactsExactly, Required: []fact{a}}, false},
		{"forbidden", []fact{a, b}, FactExpectation[fact]{Mode: FactsContain, Forbidden: []fact{b}}, false},
		{"contradiction", nil, FactExpectation[fact]{Mode: FactsContain, Required: []fact{a}, Forbidden: []fact{a}}, false},
		{"unknown-mode", []fact{a}, FactExpectation[fact]{Mode: "almost", Required: []fact{a}}, false},
		{"vacuous-open", []fact{a}, FactExpectation[fact]{Mode: FactsContain}, false},
		{"projection-order", []fact{{"a", []uint32{2, 1}}}, FactExpectation[fact]{Mode: FactsExactly, Required: []fact{a}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := CheckFacts(c.actual, c.want)
			if (err == nil) != c.pass {
				t.Fatalf("pass=%v, error=%v", c.pass, err)
			}
		})
	}
}
