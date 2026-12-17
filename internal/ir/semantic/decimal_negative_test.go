package semantic

import (
	"math/big"
	"strings"
	"testing"

	"sec/internal/sema"
)

// decimalNegativeSource holds one of each checked decimal form P21 § 39
// tampers with: a constant, a checked division, a checked narrowing and an
// exact widening.
const decimalNegativeSource = roundedConversionPrelude + `
fn Const() decimal {
    return 1.5m
}
fn Div(a: decimal, b: decimal) Result[decimal, ArithmeticError] {
    return Ok(try a / b)
}
fn Narrow(v: decimal128) Result[decimal, ConversionError] {
    return Ok(try decimal(v))
}
fn Widen(v: uint64) decimal128 {
    return decimal128(v)
}
fn main() int {
    return 42
}
`

// TestDecimalSemanticIRVerifierRejectsTampering is the Semantic IR half of
// the P21 § 39 negative matrix (the MLIR half is in invalid-decimals.mlir,
// invalid-decimal-guards.mlir, invalid-decimal-provenance.mlir and
// invalid-decimal-ops.mlir): each case changes one verified fact of a real
// source module and the verifier must name it. The untouched module
// verifies.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 27–28, 33, 39;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3(2), 5, 7(3).
func TestDecimalSemanticIRVerifierRejectsTampering(t *testing.T) {
	baseline, err := analyzedModule(t, decimalNegativeSource, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(baseline); err != nil {
		t.Fatalf("untouched module: %v", err)
	}
	for _, test := range []struct {
		name, function string
		want           string
		mutate         func(t *testing.T, module *Module, fn *Function) bool
	}{
		{"coefficient beyond 64 bits", "Const()", "does not fit its 64-bit coefficient", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateFirst(fn, OpConstDecimal, func(op *Operation) {
				op.Decimal.Coefficient = new(big.Int).Lsh(big.NewInt(1), 63)
			})
		}},
		{"fabricated scale policy", "Div(decimal,decimal)", "preferred scale", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateFirst(fn, OpDecimalBinaryChecked, func(op *Operation) {
				op.DecimalOperation.PreferredScale = string(sema.DecimalPreferredSumScale)
			})
		}},
		{"missing division-by-zero reason", "Div(decimal,decimal)", "must list division-by-zero", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateFirst(fn, OpDecimalBinaryChecked, func(op *Operation) {
				op.DecimalOperation.Failures = []ArithmeticFailureReason{ArithmeticFailurePrecisionExhausted}
			})
		}},
		{"wrong conversion reason", "Narrow(decimal128)", "fails with PrecisionLoss", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateFirst(fn, OpDecimalConvert, func(op *Operation) {
				op.ConversionFailures = []string{string(sema.ConversionFailureOutOfRange)}
			})
		}},
		{"lost provenance", "Div(decimal,decimal)", "no source provenance", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateFirst(fn, OpDecimalBinaryChecked, func(op *Operation) { op.Location = Location{} })
		}},
		{"candidate used on the failure edge", "Narrow(decimal128)", "decimal.convert", func(t *testing.T, module *Module, fn *Function) bool {
			// Swapped polarity: the success block becomes the failure edge.
			return decimalMutateGuard(fn, OpDecimalConvert, func(branch *Operation, _ *Block) {
				branch.Successors[0], branch.Successors[1] = branch.Successors[1], branch.Successors[0]
			})
		}},
		{"missing conversion guard", "Narrow(decimal128)", "decimal.convert candidate", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateGuard(fn, OpDecimalConvert, func(branch *Operation, block *Block) {
				decimalUnguard(module, fn, branch, block)
			})
		}},
		{"missing arithmetic guard", "Div(decimal,decimal)", "must be immediately guarded", func(t *testing.T, module *Module, fn *Function) bool {
			return decimalMutateGuard(fn, OpDecimalBinaryChecked, func(branch *Operation, block *Block) {
				decimalUnguard(module, fn, branch, block)
			})
		}},
		{"unchecked physical narrowing", "Widen(uint64)", "needs its PrecisionLoss check", func(t *testing.T, module *Module, fn *Function) bool {
			// uint64 is exact in decimal128 but not in the 64-bit coefficient.
			narrow := module.Types.Intern(Type{Kind: TypeDecimal, Name: "decimal"})
			return decimalMutateFirst(fn, OpDecimalConvert, func(op *Operation) { op.Results[0].Type = narrow })
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			module, err := analyzedModule(t, decimalNegativeSource, 18)
			if err != nil {
				t.Fatal(err)
			}
			fn := decimalNegativeFunction(t, module, test.function)
			if !test.mutate(t, module, fn) {
				t.Fatalf("nothing to mutate in %s", test.function)
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want an error containing %q, got %v", test.want, err)
			}
		})
	}
}

// decimalNegativeFunction returns the function whose identity ends in name.
func decimalNegativeFunction(t *testing.T, module *Module, name string) *Function {
	t.Helper()
	for index := range module.Functions {
		if base, _, _ := strings.Cut(name, "("); module.Functions[index].Name == base || strings.HasSuffix(module.Functions[index].Name, "::"+name) || strings.HasSuffix(module.Functions[index].Name, "::"+base) {
			return module.Functions[index]
		}
	}
	t.Fatalf("no function %s", name)
	return nil
}

// decimalMutateFirst applies change to the first operation of kind in fn.
func decimalMutateFirst(fn *Function, kind OpKind, change func(*Operation)) bool {
	for _, block := range fn.Blocks {
		for index := range block.Operations {
			if block.Operations[index].Kind == kind {
				change(&block.Operations[index])
				return true
			}
		}
	}
	return false
}

// decimalMutateGuard applies change to the conditional branch on the failed flag
// of the first operation of kind.
func decimalMutateGuard(fn *Function, kind OpKind, change func(*Operation, *Block)) bool {
	var failed ValueID
	found := false
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == kind && len(op.Results) >= 2 {
				failed, found = op.Results[1].ID, true
			}
		}
	}
	if !found {
		return false
	}
	for _, block := range fn.Blocks {
		for index := range block.Operations {
			op := &block.Operations[index]
			if op.Kind == OpCondBranch && len(op.Operands) == 1 && op.Operands[0] == failed {
				change(op, block)
				return true
			}
		}
	}
	return false
}

// decimalUnguard makes branch test a fresh constant false instead
// of the failed flag: the failure is no longer guarded.
func decimalUnguard(module *Module, fn *Function, branch *Operation, block *Block) {
	boolType := module.Types.Intern(Type{Kind: TypeBool, Name: "bool"})
	next := ValueID(0)
	for _, b := range fn.Blocks {
		for _, parameter := range b.Parameters {
			next = max(next, parameter.ID)
		}
		for _, op := range b.Operations {
			for _, result := range op.Results {
				next = max(next, result.ID)
			}
		}
	}
	next++
	value := false
	constant := Operation{Kind: OpConstBool, Bool: &value, Results: []Value{{ID: next, Type: boolType, Ownership: OwnershipImmediate}}, Location: branch.Location}
	branch.Operands = []ValueID{next}
	position := len(block.Operations) - 1
	block.Operations = append(block.Operations[:position], constant, block.Operations[position])
}
