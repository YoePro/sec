package sema

import (
	"strings"
	"testing"
)

const quantityCompoundUnits = `
module main

unit m physical
unit kg physical

impl <m> {
	Dimension: [length^1]
	Kind: length
	Scale: 1
}

impl <kg> {
	Dimension: [mass^1]
	Kind: mass
	Scale: 1
}
`

const quantityCompoundTypes = quantityCompoundUnits + `
type Length float64<m>
type Depth float64<m> range 1.0..10.0
type Level int range 5..100
type Box struct {
    Deep: Depth,
}
`

// A compound assignment keeps the destination's type: a plain number scales a
// quantity, a second quantity would change its unit, and the operand of a
// constrained destination is not itself held to the contract.
// Rules: rules/foundations/operators.md — §§ 84(3), 86(1); rules/types/units.md — § 27;
// rules/types/contracts.md — § 12(3).
func TestQuantityCompoundAssignmentOperands(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"literal scale", "let mut a: float64<m> := 6.0<m>\n a *= 2.0\n a /= 4.0\n discard a", ""},
		{"typed scale", "let mut a: float64<m> := 6.0<m>\n let k: float64 := 1.5\n a *= k\n discard a", ""},
		{"named", "let mut a: Length := 6.0<m>\n a *= 2.0\n a += a\n discard a", ""},
		{"decimal by integer", "let mut a: decimal<kg> := 6.0<kg>\n let k: int32 := 3\n a *= k\n discard a", ""},
		{"below the contract", "let mut b := Box { Deep: 4.0<m> }\n b.Deep *= 0.5\n b.Deep += 0.25<m>\n discard b.Deep", ""},
		{"integer below the contract", "let mut n: Level := 50\n n -= 2\n discard n", ""},
		{"product of quantities", "let mut a: float64<m> := 6.0<m>\n let b: float64<m> := 2.0<m>\n a *= b\n discard a", "cannot multiply float64<m> to float64<m>"},
		{"quotient of quantities", "let mut a: float64<m> := 6.0<m>\n let b: float64<m> := 2.0<m>\n a /= b\n discard a", "cannot divide float64<m> to float64<m>"},
		{"square", "let mut a: int<m> := 6<m>\n a *= a\n discard a", "cannot multiply int<m> to int<m>"},
		{"other carrier", "let mut a: float64<m> := 6.0<m>\n let k: float32 := 1.5\n a *= k\n discard a", "cannot multiply float32 to float64<m>"},
		{"fraction for an integer", "let mut a: int<m> := 6<m>\n a *= 1.5\n discard a", "cannot multiply"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeSourceWithAnalyzerRaw(t, quantityCompoundTypes+"\nfn main() int {\n "+test.body+"\n return 0\n}\n")
			var got []string
			for _, err := range errors {
				if !strings.HasPrefix(err.Error(), "Info") {
					got = append(got, err.Error())
				}
			}
			if test.want == "" && len(got) > 0 || test.want != "" && (len(got) != 1 || !strings.Contains(got[0], test.want)) {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

// The compile-time value of a static quantity is the number in its own unit,
// and the least decimal coefficient is one signed literal.
// Rules: rules/declarations/static.md — §§ 15-16; rules/types/units.md — § 16;
// rules/memory/layout.md — § 19.
func TestStaticQuantityAndLeastDecimalValues(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, quantityCompoundUnits+`
static let Limit: float64<m> := 2.5<m>
static let Twice: float64<m> := Limit * 2.0
static let Debt: decimal<kg> := -1.25<kg>
static let Low: decimal := -922337203685477580.8

fn main() int {
    return 0
}
`)
	if len(errors) != 0 {
		t.Fatalf("errors: %v", errors)
	}
	want := map[string]string{"Limit": "2.5", "Twice": "5", "Debt": "-125/2", "Low": "-9223372036854775808/1"}
	for _, static := range analyzer.ResolvedStaticDeclarations() {
		scalar := static.Initializer.Scalar
		if scalar == nil {
			t.Fatalf("%s has no compile-time value", static.Name)
		}
		got := strings.TrimSuffix(scalar.Lexeme, ".0")
		if scalar.Decimal != nil && scalar.FloatBits == 0 {
			got = scalar.Decimal.Coefficient.String() + "/" + string(rune('0'+scalar.Decimal.Scale))
		}
		if got != want[static.Name] {
			t.Errorf("%s = %s, want %s", static.Name, got, want[static.Name])
		}
		delete(want, static.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing statics %v", want)
	}
}
