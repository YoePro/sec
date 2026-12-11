package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
)

// MD-150 § 4: a value-producing getter of a constrained float is
// Result[T, ContractError] exactly when the type-level contracts (inherited
// ones included) admit a receiver whose result violates them; otherwise it
// stays T. Classification adds no channel and a receiver-specific proof never
// changes the signature.
//
// Rules:
//   - rules/library/core-library.md — § 9.4(4)
//   - rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — § 4(1)–(6)
func TestFloatCheckedGetters(t *testing.T) {
	for _, tc := range []struct {
		name, declaration, read, want string
	}{
		{"abs leaves a range", "type Offset float64 range -100..50", "Abs", "Result[Offset, ContractError]"},
		{"floor stays inside", "type Offset float64 range -100..50", "Floor", "Offset"},
		{"truncate toward zero stays inside", "type Offset float64 range -100..50", "Truncate", "Offset"},
		{"floor below a fractional minimum", "type Frac float64 range 0.5..10", "Floor", "Result[Frac, ContractError]"},
		{"round ties to even below the minimum", "type Frac float64 range 0.5..10", "Round", "Result[Frac, ContractError]"},
		{"abs of a nonnegative range", "type Frac float64 range 0.5..10", "Abs", "Frac"},
		{"ceiling reaches an exclusive maximum", "type Unit float64 range 0..<1", "Ceiling", "Result[Unit, ContractError]"},
		{"floor of an exclusive range", "type Unit float64 range 0..<1", "Floor", "Unit"},
		{"finite is closed", "type Finite float64 finite", "Round", "Finite"},
		{"membership closed under abs", "type Step float64 in [-2.5, 2.5, -2.0, 2.0]", "Abs", "Step"},
		{"membership not closed under floor", "type Step float64 in [-2.5, 2.5, -2.0, 2.0]", "Floor", "Result[Step, ContractError]"},
		{"inherited contract", "type Offset float64 range -100..50\ntype Near Offset range -10..5", "Abs", "Result[Near, ContractError]"},
		{"float32 carrier", "type Small float32 range -1..0.5", "Abs", "Result[Small, ContractError]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzer(t, "module main\n\n"+tc.declaration+"\n\nfn Read(value: "+typeNameOf(tc.declaration)+") void {\n    let result := value."+tc.read+"\n    discard result\n}\n")
			assertSemaErrors(t, errors, nil)
			got := ""
			for expr, typ := range analyzer.expressionTypes {
				if member, ok := expr.(*ast.MemberExpression); ok && member.Property != nil && member.Property.Value == tc.read {
					got = typeDisplayName(typ)
				}
			}
			if got != tc.want {
				t.Fatalf("value.%s : %s, want %s", tc.read, got, tc.want)
			}
		})
	}

	usage := analyzeSourceRaw(t, `module main

type Offset float64 range -100..50

fn Distance(value: Offset) Result[Offset, ContractError] {
    let absolute := try value.Abs
    return Ok(absolute)
}

fn Unchecked(value: Offset) float64 {
    return float64(value).Abs
}
`)
	if len(usage) != 0 {
		t.Fatalf("ordinary Result handling and the explicit carrier path must be valid: %v", usage)
	}

	errors := analyzeSourceRaw(t, `module main

type Offset float64 range -100..50
let base: Offset := -80.0

fn Constant() void {
    let absolute := base.Abs
    discard absolute
}
`)
	joined := ""
	for _, err := range errors {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "Offset.Abs of -80 is 80, which violates a contract of Offset") {
		t.Fatalf("missing constant-evaluation contract diagnostic in:\n%s", joined)
	}
}

func typeNameOf(declaration string) string {
	lines := strings.Split(declaration, "\n")
	return strings.Fields(lines[len(lines)-1])[1]
}
