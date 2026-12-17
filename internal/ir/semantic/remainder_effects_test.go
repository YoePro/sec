package semantic

import (
	"math/big"
	"strings"
	"testing"
)

// The standalone verifier derives no-panic reachability from actual SSA
// constants, never a saved proof bit: zero, -1, unknown divisors and division
// retain their ordinary failure edges even after a caller forges @noPanic.
// Rules: rules/foundations/operators.md — integer remainder;
// rules/errors/panic.md — §21; rules/mlir/packages/sec-mlir-dialect_package22.md — §22.
func TestNoPanicConstantRemainderEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
		replace    *big.Int
		allow      bool
	}{
		{"positive", "v % 3", nil, true},
		{"negative", "v % 3", big.NewInt(-3), true},
		{"zero", "v % 3", big.NewInt(0), false},
		{"minus one", "v % 3", big.NewInt(-1), false},
		{"unknown", "v % d", nil, false},
		{"division stays conservative", "v / 3", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parameters := "v: int"
			if tc.name == "unknown" {
				parameters += ", d: int"
			}
			module, err := analyzedModule(t, "module main\nfn Compute("+parameters+") int { return "+tc.expr+" }", 22)
			if err != nil {
				t.Fatal(err)
			}
			fn := module.Functions[0]
			fn.NoPanic, fn.NoPanicSource = true, "written"
			if tc.replace != nil {
				changed := false
				for _, block := range fn.Blocks {
					for i := range block.Operations {
						op := &block.Operations[i]
						if op.Kind == OpConstInt && op.Integer.Cmp(big.NewInt(3)) == 0 {
							op.Integer = new(big.Int).Set(tc.replace)
							changed = true
						}
					}
				}
				if !changed {
					t.Fatal("missing divisor")
				}
			}
			err = Verify(module)
			if tc.allow {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "@noPanic") {
				t.Fatalf("unsafe evidence accepted: %v", err)
			}
		})
	}
}
