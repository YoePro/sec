package semantic

import (
	"strings"
	"testing"
)

// checkedNamedAssignmentSource assigns checked conversions into constrained
// locals, fields and referents without try. The try form needs the core
// ConversionError and is covered natively
// (cmd/compiler/checked_named_assignment_native_test.go).
const checkedNamedAssignmentSource = `module main

type Percent int8 range 0..100

type Gauge struct {
    level: Percent
}

fn Local(raw: int8) Percent {
    let mut p: Percent := 1
    p = Percent(raw)
    return p
}

fn Field(raw: int8, g: ref mut Gauge) void {
    g.level = Percent(raw)
}

fn Referent(raw: int8, r: ref mut Percent) void {
    *r = Percent(raw)
}

fn main() int {
    return 0
}
`

// P22-19: a constrained assignment from a checked conversion stores only the
// value of named.construct-validated, which carries the commit plan (form and
// P17 transfer); the store reads that value after every contract check
// succeeded, so a failed check panics before the destination changes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 20, 23, 26;
// rules/types/contracts.md — § 12(2).
func TestCheckedNamedAssignmentCommit(t *testing.T) {
	module, err := analyzedModule(t, checkedNamedAssignmentSource, 22)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	encoded, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Deserialize(encoded); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	text := Format(module)
	if got := strings.Count(text, "{commit=panic:copy}"); got != 3 {
		t.Errorf("panic commits = %d, want 3:\n%s", got, text)
	}
	for _, fn := range module.Functions {
		if fn.Name == "main" {
			continue
		}
		block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
		if block == nil {
			t.Fatalf("%s: no named.construct-validated", fn.Name)
		}
		op := block.Operations[index]
		if op.AssignmentCommit == nil || op.AssignmentCommit.Form != AssignmentCommitPanic {
			t.Fatalf("%s: validated construction without panic commit plan", fn.Name)
		}
		if findOperationUsing(fn, op.Results[0].ID) == nil {
			t.Fatalf("%s: validated value is not committed", fn.Name)
		}
	}
}

// findOperationUsing returns the first operation that reads value.
func findOperationUsing(fn *Function, value ValueID) *Operation {
	for _, block := range fn.Blocks {
		for index := range block.Operations {
			for _, operand := range operationOperands(block.Operations[index]) {
				if operand == value {
					return &block.Operations[index]
				}
			}
		}
	}
	return nil
}

// The verifier rejects an unknown commit form or transfer, a try commit
// without the ConversionError channel and a panic commit with one.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 20, 26.
func TestCheckedNamedAssignmentCommitVerifier(t *testing.T) {
	for _, tamper := range []struct {
		name   string
		mutate func(*CheckedNamedAssignmentCommitPlan, TypeID)
		want   string
	}{
		{"form", func(plan *CheckedNamedAssignmentCommitPlan, _ TypeID) { plan.Form = "store-first" }, "has form"},
		{"transfer", func(plan *CheckedNamedAssignmentCommitPlan, _ TypeID) { plan.Transfer = "move" }, "has transfer"},
		{"try-channel", func(plan *CheckedNamedAssignmentCommitPlan, other TypeID) {
			plan.Form, plan.Channel = AssignmentCommitTry, other
		}, "ConversionError channel"},
		{"panic-channel", func(plan *CheckedNamedAssignmentCommitPlan, other TypeID) { plan.Channel = other }, "panic commit has an error channel"},
	} {
		t.Run(tamper.name, func(t *testing.T) {
			module, err := analyzedModule(t, checkedNamedAssignmentSource, 22)
			if err != nil {
				t.Fatal(err)
			}
			var fn *Function
			for _, candidate := range module.Functions {
				if candidate.Name == "Local" {
					fn = candidate
				}
			}
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			plan := *block.Operations[index].AssignmentCommit
			tamper.mutate(&plan, block.Operations[index].Results[0].Type)
			block.Operations[index].AssignmentCommit = &plan
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), tamper.want) {
				t.Fatalf("want %q, got %v", tamper.want, err)
			}
		})
	}
}

// A place whose evaluation must precede the conversion (operators.md
// § 12(3)) stays an explicit unsupported lowering instead of a reordered
// or store-first one.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 20; rules/foundations/operators.md — § 12.
func TestCheckedNamedAssignmentRejectsEffectfulPlace(t *testing.T) {
	source := strings.Replace(checkedNamedAssignmentSource, "fn main() int {", `fn Next() uint {
    return 1
}

fn Element(raw: int8) void {
    let mut levels: Percent[3] := [1, 2, 3]
    levels[Next()] = Percent(raw)
    discard levels
}

fn main() int {`, 1)
	_, err := analyzedModule(t, source, 22)
	if err == nil || !strings.Contains(err.Error(), "operators.md § 12(3)") {
		t.Fatalf("want the place-order gate, got %v", err)
	}
}
