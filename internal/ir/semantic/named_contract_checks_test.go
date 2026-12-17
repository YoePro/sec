package semantic

import (
	"strings"
	"testing"
)

const contractCheckSource = `module main

type Small int8 range 1..10 odd multipleOf 3
type Universal int multipleOf 1

fn Panicking(v: int8) Small {
    return Small(v)
}

fn Proven(v: int) Universal {
    return Universal(v)
}
`

// contractCheckModule builds contractCheckSource and returns the module and
// the named function.
func contractCheckModule(t *testing.T, name string) (*Module, *Function) {
	t.Helper()
	module, err := analyzedModule(t, contractCheckSource, 22)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		if fn.Name == name {
			return module, fn
		}
	}
	t.Fatalf("missing function %s", name)
	return nil, nil
}

// findContractOperation returns the block and index of the n-th operation of kind.
func findContractOperation(fn *Function, kind OpKind, n int) (*Block, int) {
	for _, block := range fn.Blocks {
		for index, op := range block.Operations {
			if op.Kind == kind {
				if n == 0 {
					return block, index
				}
				n--
			}
		}
	}
	return nil, -1
}

// P22-16/17: every runtime contract of a conversion becomes a
// contract.check with its predicate identity (kind, target, effective
// ordinal, declaring type and public declaration index), its false edge
// panics with ContractFailure without try (the try payload needs the core
// library and is covered natively), and the nominal value comes only from
// named.construct-validated with the ordered sequence of all effective
// contracts; a proven contract is a proven-true entry without a check.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 17-19, 23, 26;
// rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — §§ 3-5, 8, 10-11.
func TestContractChecksGuardValidatedConstruction(t *testing.T) {
	module, _ := contractCheckModule(t, "Panicking")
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
	for _, want := range []string{
		"contract.check %", "{kind=Range,", "{kind=Odd,", "{kind=MultipleOf,", "effective=2, declaration=2", "proof=runtime-check}",
		"named.construct-validated %", ":Range:runtime-check:%", ":Odd:runtime-check:%", ":MultipleOf:runtime-check:%",
		"0:MultipleOf:proven-true]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Count(text, "named.construct-validated") != 2 || strings.Contains(text, "named.convert %") || strings.Count(text, "panic reason=ContractFailure") < 3 {
		t.Fatalf("every constrained construction must be validated, none an unchecked named.convert, and each check must panic on its false edge:\n%s", text)
	}
}

// The verifier rejects tampered contract operations: a wrong kind, a wrong
// declaration index, a missing, reordered or misattributed sequence entry,
// an unproven skip, swapped success and violation edges, an unchecked
// named.convert of a runtime value into the constrained type, and a second
// use of a check result.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 26;
// rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 10.
func TestContractCheckVerifierRejectsTampering(t *testing.T) {
	for _, tamper := range []struct {
		name   string
		mutate func(*Function)
		want   string
	}{
		{"kind", func(fn *Function) {
			block, index := findContractOperation(fn, OpContractCheck, 1)
			plan := *block.Operations[index].ContractCheck
			plan.Kind = "Even"
			block.Operations[index].ContractCheck = &plan
		}, "does not match contract"},
		{"declaration-index", func(fn *Function) {
			block, index := findContractOperation(fn, OpContractCheck, 0)
			plan := *block.Operations[index].ContractCheck
			plan.DeclarationIndex = 1
			block.Operations[index].ContractCheck = &plan
		}, "declaration index"},
		{"missing-entry", func(fn *Function) {
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			block.Operations[index].ContractSequence = block.Operations[index].ContractSequence[:2]
		}, "sequence has 2 entries"},
		{"reordered-entries", func(fn *Function) {
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			sequence := append([]ContractSequenceEntry(nil), block.Operations[index].ContractSequence...)
			sequence[0], sequence[1] = sequence[1], sequence[0]
			block.Operations[index].ContractSequence = sequence
		}, "missing, duplicated or reordered"},
		{"misattributed-check", func(fn *Function) {
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			sequence := append([]ContractSequenceEntry(nil), block.Operations[index].ContractSequence...)
			sequence[0].Check = sequence[1].Check
			block.Operations[index].ContractSequence = sequence
		}, "does not name the contract.check"},
		{"unproven-skip", func(fn *Function) {
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			sequence := append([]ContractSequenceEntry(nil), block.Operations[index].ContractSequence...)
			sequence[2].Proof = "assumed"
			block.Operations[index].ContractSequence = sequence
		}, "has proof"},
		{"swapped-edges", func(fn *Function) {
			check, _ := findContractOperation(fn, OpContractCheck, 0)
			terminator := &check.Operations[len(check.Operations)-1]
			terminator.Successors = []BranchTarget{terminator.Successors[1], terminator.Successors[0]}
		}, "violation edge"},
		{"unchecked-construction", func(fn *Function) {
			block, index := findContractOperation(fn, OpNamedConstructValidated, 0)
			block.Operations[index].Kind = OpNamedConvert
			block.Operations[index].ContractSequence = nil
		}, "unchecked named.convert into constrained Small"},
		{"second-use", func(fn *Function) {
			check, index := findContractOperation(fn, OpContractCheck, 0)
			result := check.Operations[index].Results[0].ID
			extra := Operation{Kind: OpBoolNot, Operands: []ValueID{result}, Results: []Value{{ID: 100000, Type: check.Operations[index].Results[0].Type, Ownership: OwnershipImmediate}}, Location: check.Operations[index].Location}
			check.Operations = append(check.Operations[:index+1], append([]Operation{extra}, check.Operations[index+1:]...)...)
		}, "used only by the cond.br"},
	} {
		t.Run(tamper.name, func(t *testing.T) {
			module, fn := contractCheckModule(t, "Panicking")
			tamper.mutate(fn)
			err := Verify(module)
			if err == nil || !strings.Contains(err.Error(), tamper.want) {
				t.Fatalf("want %q, got %v", tamper.want, err)
			}
		})
	}
}
