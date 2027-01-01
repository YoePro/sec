package semantic

import (
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const physicalPlanSource = `module main
fn Sum(items: ref int[]) int {
    let mut total := 0
    for item in items { total += item }
    return total
}
fn Fresh() Result[int, AllocationError] {
    let mut backing := try Arena.WithCapacity(64)
    let cell := try backing.New[int]()
    *cell = 5
    return Ok(*cell)
}
fn main() int {
    let values := [1, 2, 3]
    let first := ref values[0]
    let view := ref values[1..]
    return *first + Sum(view)
}
`

// buildArchModule analyzes and builds source for the canonical plan of a Linux
// architecture.
func buildArchModule(t *testing.T, source, arch string) *Module {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "plans.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.Allocation = layout.AssumedAllocation("hosted") // armv7 has no qualified heap
	a := sema.NewAnalyzerWithScalarPlan(plan)
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 27})
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// physicalPlans returns every reference plan of the module by its producer.
func physicalPlans(t *testing.T, module *Module) map[OpKind][]ReferencePhysicalPlan {
	t.Helper()
	plans := map[OpKind][]ReferencePhysicalPlan{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				plan, ok, err := module.ReferencePhysicalPlanOf(op)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					plans[op.Kind] = append(plans[op.Kind], plan)
				}
			}
		}
	}
	return plans
}

func dischargeOf(plan ReferencePhysicalPlan, guarantee ReferenceGuarantee) GuaranteeDischarge {
	for _, discharge := range plan.Discharges {
		if discharge.Guarantee == guarantee {
			return discharge
		}
	}
	return GuaranteeDischarge{}
}

// Each guarantee of a reference has its own discharge, and the plan names the
// layout record of the representation the reference's facts select.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 7, 8, 12, 38.
func TestReferencePhysicalPlans(t *testing.T) {
	for _, arch := range []string{"amd64", "armv7"} {
		module := buildArchModule(t, physicalPlanSource, arch)
		plans := physicalPlans(t, module)
		direct, view := plans[OpReferenceBorrowShared], plans[OpSliceBorrowShared]
		dynamic := 0
		for _, produced := range plans {
			for _, plan := range produced {
				if plan.Policy == "dynamic-epoch" {
					dynamic++
					if temporal := dischargeOf(plan, GuaranteeTemporal); temporal.Kind != DischargeCheck || temporal.Evidence != string(OpReferenceIsValid) {
						t.Errorf("%s dynamic temporal: %+v", arch, temporal)
					}
				}
			}
		}
		if dynamic == 0 {
			t.Errorf("%s: no dynamic-epoch plan", arch)
		}
		if len(direct) == 0 || len(view) == 0 {
			t.Fatalf("%s: missing plans: %v", arch, plans)
		}
		for name, plan := range map[string]ReferencePhysicalPlan{"direct": direct[0], "view": view[0]} {
			if plan.Policy != "proven" || len(plan.Discharges) != 8 {
				t.Errorf("%s %s: %+v", arch, name, plan)
			}
			if temporal := dischargeOf(plan, GuaranteeTemporal); temporal.Kind != DischargeStatic || temporal.Evidence != "lexical-borrow" {
				t.Errorf("%s %s temporal: %+v", arch, name, temporal)
			}
			if space := dischargeOf(plan, GuaranteeAddressSpace); space.Kind != DischargeTarget {
				t.Errorf("%s %s address space: %+v", arch, name, space)
			}
		}
	}
}

// A plan cached for another target, representation, domain, epoch or proof
// never has the key of this one.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 8, 37.
func TestReferencePhysicalPlanKeys(t *testing.T) {
	key := func(arch string, change func(*Operation)) string {
		module := buildArchModule(t, physicalPlanSource, arch)
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Kind != OpReferenceBorrowShared {
						continue
					}
					facts := *op.Reference
					op.Reference = &facts
					if change != nil {
						change(&op)
					}
					plan, _, err := module.ReferencePhysicalPlanOf(op)
					if err != nil {
						t.Fatal(err)
					}
					return plan.CacheKey()
				}
			}
		}
		t.Fatal("no reference")
		return ""
	}
	same := key("amd64", nil)
	if same != key("amd64", nil) {
		t.Fatal("the key is not deterministic")
	}
	for name, other := range map[string]string{
		"target": key("armv7", nil),
		"domain": key("amd64", func(op *Operation) { op.Reference.InvalidationDomain = 9 }),
		"proof":  key("amd64", func(op *Operation) { op.Reference.ProofProvenance = "static-storage" }),
		"origin": key("amd64", func(op *Operation) { op.Reference.OriginStorages = []uint32{77} }),
		"raw":    key("amd64", func(op *Operation) { op.Reference.ProofProvenance = "unsafe-caller-contract" }),
	} {
		if other == same {
			t.Errorf("%s: a changed fact kept the key\n%s", name, same)
		}
	}
}

// A layout record of another representation than the facts select is refused,
// also when it describes the same type.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 43, 46.
func TestReferencePhysicalPlanRejectsForeignRecord(t *testing.T) {
	module := buildArchModule(t, physicalPlanSource, "amd64")
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind != OpReferenceBorrowShared {
					continue
				}
				facts := *op.Reference
				facts.Validity, facts.ProofProvenance = ReferenceDynamicEpoch, ""
				facts.InvalidationDomain, facts.EpochDependency = 3, 4
				op.Reference = &facts
				if err := verifyReferencePhysicalPlan(module, *op); err == nil || !strings.Contains(err.Error(), `select "dynamic-epoch"`) {
					t.Fatalf("accepted a proven record for a dynamic reference: %v", err)
				}
				return
			}
		}
	}
	t.Fatal("no reference")
}
