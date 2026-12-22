package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const obligationSource = `module main
type E struct { }
type S struct { e: E, n: int64, }
type Figure union { Dot Line(int64) }
enum State { Idle = 17, Ready = 29 }
fn Field(v: ref S) int64 { return v.n }
fn Constant() int64 {
	let values := [int64(1), int64(2), int64(3)]
	return values[1]
}
fn Dynamic(i: int) int64 {
	let mut values := [int64(1), int64(2), int64(3)]
	values[i] = 4
	return values[i]
}
fn Variant(figure: Figure) int64 {
	return match figure {
		Dot => int64(0)
		Line(length) => length
	}
}
fn Make() State { return State(29) }
`

func buildObligationModule(t *testing.T, arch string) *Module {
	t.Helper()
	p := parser.New(lexer.NewWithFile(obligationSource, "obligations.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := sema.NewAnalyzer()
	if arch != "" {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		a = sema.NewAnalyzerWithScalarPlan(plan)
	}
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	return module
}

// obligationsOf returns the ledger records of one function.
func obligationsOf(module *Module, function string) []ObligationRecord {
	var records []ObligationRecord
	for _, record := range ObligationLedgerOf(module) {
		for _, fn := range module.Functions {
			if fn.ID == record.Function && fn.Name == function {
				records = append(records, record)
			}
		}
	}
	return records
}

// findObligation returns the first record of op kind and obligation.
func findObligation(t *testing.T, records []ObligationRecord, op OpKind, kind ObligationKind) ObligationRecord {
	t.Helper()
	for _, record := range records {
		if record.Op == op && record.Obligation == kind {
			return record
		}
	}
	t.Fatalf("no %s obligation on %s in %+v", kind, op, records)
	return ObligationRecord{}
}

// TestObligationLedgerRecordsOutcomes derives the P24 obligation ledger of a
// planned module: every bounds, active-variant, borrow, representation-
// validity and placement obligation carries one of the three outcomes with
// its evidence, linked to the exact function, block, operation position and
// source location, and the printed module shows it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 42;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 9.
func TestObligationLedgerRecordsOutcomes(t *testing.T) {
	for _, arch := range []string{"amd64", "armv7"} {
		t.Run(arch, func(t *testing.T) {
			module := buildObligationModule(t, arch)
			if err := VerifyObligationLedger(module); err != nil {
				t.Fatalf("%v\n%s", err, Format(module))
			}

			constant := findObligation(t, obligationsOf(module, "Constant"), OpArrayExtract, ObligationBounds)
			if constant.Outcome != StaticallyDischarged || constant.Proof != string(ArrayIndexProofConstant) {
				t.Fatalf("constant index bounds = %+v", constant)
			}
			dynamic := obligationsOf(module, "Dynamic")
			for _, op := range []OpKind{OpArrayReplace, OpArrayExtract} {
				record := findObligation(t, dynamic, op, ObligationBounds)
				if record.Outcome != RuntimeMaterialized || record.Guard == 0 {
					t.Fatalf("dynamic %s bounds = %+v", op, record)
				}
			}

			variant := obligationsOf(module, "Variant")
			payload := findObligation(t, variant, OpUnionUnwrapPayload, ObligationActiveVariant)
			if payload.Outcome != RuntimeMaterialized || payload.Guard == 0 {
				t.Fatalf("payload active variant = %+v", payload)
			}
			fn := layoutRefFunction(t, module, "Variant")
			guard := ""
			for _, b := range fn.Blocks {
				for _, op := range b.Operations {
					for _, result := range op.Results {
						if result.ID == payload.Guard {
							guard = string(op.Kind)
						}
					}
				}
			}
			if guard != string(OpUnionIsVariant) && guard != string(OpResultIsErr) {
				t.Fatalf("payload guard %%%d is defined by %q", payload.Guard, guard)
			}
			field := findObligation(t, obligationsOf(module, "Field"), OpPlaceField, ObligationPlacement)
			if field.Outcome != StaticallyDischarged || field.Proof != obligationProofLayoutRef || field.Layout == 0 {
				t.Fatalf("field placement = %+v", field)
			}
			borrow := findObligation(t, obligationsOf(module, "Field"), OpReferenceDerefPlace, ObligationReferenceValid)
			if borrow.Outcome == "" {
				t.Fatalf("reference validity = %+v", borrow)
			}

			enum := findObligation(t, obligationsOf(module, "Make"), OpEnumFromInteger, ObligationRepresentation)
			if enum.Outcome != StaticallyDischarged || enum.Proof != obligationProofConstCase {
				t.Fatalf("enum discriminant = %+v", enum)
			}
			if enum.Location.File != "obligations.sec" || enum.Location.Line == 0 {
				t.Fatalf("enum obligation location = %+v", enum.Location)
			}

			text := Format(module)
			for _, want := range []string{"\n  obligations {\n", "bounds runtime-materialized guard=%", "active-variant runtime-materialized guard=%",
				"representation-validity(enum-discriminant) statically-discharged proof=\"constant-case\"", "address-space-alignment"} {
				if !strings.Contains(text, want) {
					t.Fatalf("printed module lacks %q:\n%s", want, text)
				}
			}
		})
	}
	// Without a plan there is no representation lowering and no ledger.
	unplanned := buildObligationModule(t, "")
	if unplanned.LayoutPlan != nil || strings.Contains(Format(unplanned), "obligations {") || VerifyObligationLedger(unplanned) != nil {
		t.Fatal("an unplanned module carries an obligation ledger")
	}
}

// TestObligationLedgerRejectsErasedDischarge removes or weakens the evidence
// of individual obligations: a dropped bounds guard or variant guard, a
// static bounds claim without proof, a guard replaced by a physical load and
// an enum discriminant formed from a runtime integer each leave an
// obligation without valid outcome, which the ledger verifier and the
// executable layout gate reject.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 42–43.
func TestObligationLedgerRejectsErasedDischarge(t *testing.T) {
	cases := []struct {
		name     string
		function string
		mutate   func(fn *Function) bool
		want     string
	}{
		{"bounds guard dropped", "Dynamic", func(fn *Function) bool {
			return mutateFirstOperation(fn, func(op *Operation) bool {
				if op.Kind != OpArrayExtract || op.ArrayCheckKind != ArrayIndexRuntimeCheck {
					return false
				}
				op.ArrayGuard = 0
				return true
			})
		}, "bounds obligation has no discharge"},
		{"static bounds without proof", "Constant", func(fn *Function) bool {
			return mutateFirstOperation(fn, func(op *Operation) bool {
				if op.Kind != OpArrayExtract {
					return false
				}
				op.ArrayProofKind = ""
				return true
			})
		}, "statically discharged without a proof"},
		{"variant guard retargeted", "Variant", func(fn *Function) bool {
			// Every union.is-variant now tests the Dot variant, so no guard
			// proves the unwrapped Line payload.
			changed := false
			for _, b := range fn.Blocks {
				for index := range b.Operations {
					if op := &b.Operations[index]; op.Kind == OpUnionIsVariant {
						op.UnionVariant, changed = 0, true
					}
				}
			}
			return changed
		}, "active-variant obligation has no discharge"},
		{"guard is a physical load", "Dynamic", func(fn *Function) bool {
			var load ValueID
			for _, b := range fn.Blocks {
				for _, op := range b.Operations {
					if op.Kind == OpStorageLoad || op.Kind == OpPlaceRead {
						load = op.Results[0].ID
					}
				}
			}
			return load != 0 && mutateFirstOperation(fn, func(op *Operation) bool {
				if op.Kind != OpArrayExtract || op.ArrayCheckKind != ArrayIndexRuntimeCheck {
					return false
				}
				op.ArrayGuard = load
				return true
			})
		}, "uses physical"},
		{"enum from runtime integer", "Make", func(fn *Function) bool {
			// The operand no longer comes from a constant case value.
			return mutateFirstOperation(fn, func(op *Operation) bool {
				if op.Kind != OpConstInt || op.Integer == nil || op.Integer.Int64() != 29 {
					return false
				}
				op.Kind, op.Integer = OpIntUnaryPlus, nil
				return true
			})
		}, "representation-validity obligation (enum-discriminant) has no discharge"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			module := buildObligationModule(t, "amd64")
			if !c.mutate(layoutRefFunction(t, module, c.function)) {
				t.Fatal("mutation found no target operation")
			}
			err := VerifyObligationLedger(module)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("ledger error = %v, want %q", err, c.want)
			}
			if !strings.Contains(err.Error(), "obligations.sec:") {
				t.Fatalf("ledger error lacks the source location: %v", err)
			}
			// The gate rejects too; a projection whose own proof broke may
			// already fail its layout model before the ledger check.
			if gate := VerifyExecutableLayout(module, *module.LayoutPlan, true); gate == nil {
				t.Fatalf("executable gate accepted an erased obligation (%s)", c.want)
			}
		})
	}
}

// mutateFirstOperation applies mutate to operations in order until it reports a change.
func mutateFirstOperation(fn *Function, mutate func(*Operation) bool) bool {
	for _, b := range fn.Blocks {
		for index := range b.Operations {
			if mutate(&b.Operations[index]) {
				return true
			}
		}
	}
	return false
}
