package semantic

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/sema"
)

// P22 contract operations of the additive Semantic IR v1 amendment
// (package22.md § 23; named-contracts amendment §§ 3-5).
const (
	// OpContractCheck is ContractCheckOp: the bool result of one resolved
	// contract predicate over the checked carrier value. Operands are the
	// carrier value and the predicate's expansion result; the predicate is
	// expanded with ordinary operations (§ 23 permits this) and the check
	// fixes its identity, so a cond.br on the result has the violation on
	// its false edge.
	OpContractCheck OpKind = "contract.check"
	// OpNamedConstructValidated is ConstructNamedValidatedOp: nominal
	// construction from the carrier value on the edge where every effective
	// contract succeeded, never an unchecked nominal cast.
	OpNamedConstructValidated OpKind = "named.construct-validated"
)

// Contract proof classes carried by contract.check and the sequence.
const (
	ContractProofRuntimeCheck = "runtime-check"
	ContractProofProvenTrue   = "proven-true"
)

// ContractCheckPlan identifies the resolved predicate of a contract.check:
// the constrained target type, the effective contract ordinal that indexes
// the target's ContractFacts (the immutable predicate plan), the core
// ContractKind name, the declaring type and the public zero-based
// DeclarationIndex used in ContractError.Violation, and the proof class.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 19, 23;
// rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 3.
type ContractCheckPlan struct {
	Target           TypeID
	EffectiveIndex   int
	Kind             string
	OriginType       TypeID `json:",omitempty"`
	DeclarationIndex int
	Proof            string
}

// ContractSequenceEntry is one effective contract of a validated
// construction, in canonical effective order: a runtime check names the
// contract.check result that guards the construction; a proven contract
// was discharged by Sema and has no check.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — §§ 4-5.
type ContractSequenceEntry struct {
	EffectiveIndex int
	Kind           string
	Proof          string
	Check          ValueID `json:",omitempty"`
}

// contractCheckPlan returns the check identity of predicate for target.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 23.
func (fb *functionBuilder) contractCheckPlan(target TypeID, predicate sema.ResolvedContractPredicate) *ContractCheckPlan {
	plan := &ContractCheckPlan{Target: target, EffectiveIndex: predicate.EffectiveIndex, Kind: predicate.Kind, DeclarationIndex: predicate.DeclarationIndex, Proof: ContractProofRuntimeCheck}
	if typ, ok := fb.owner.module.Types.Lookup(target); ok && predicate.EffectiveIndex >= 0 && predicate.EffectiveIndex < len(typ.Contracts) {
		if origin := typ.Contracts[predicate.EffectiveIndex].Origin; origin != nil {
			plan.OriginType = origin.Type
		}
	}
	return plan
}

// joinContractCheck closes the expansion of one predicate: the passing path
// (the current block) and the rejected block meet in a block whose bool
// parameter feeds contract.check. A cond.br on the check continues on its
// true edge and returns the violation block on its false edge.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18, 23.
func (fb *functionBuilder) joinContractCheck(value builtValue, rejected *Block, plan *ContractCheckPlan, boolType TypeID, loc Location) (builtValue, *Block) {
	decided := fb.newBlock()
	passed := fb.newValue(boolType, OwnershipImmediate, loc)
	decided.Parameters = []Value{passed}
	for _, edge := range []struct {
		block  *Block
		passed bool
	}{{fb.current, true}, {rejected, false}} {
		fb.current = edge.block
		flag := edge.passed
		constant := fb.result(Operation{Kind: OpConstBool, Bool: &flag, Location: loc}, boolType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: decided.ID, Arguments: []ValueID{constant.id}}}, Location: loc})
	}
	fb.current = decided
	check := fb.result(Operation{Kind: OpContractCheck, Operands: []ValueID{value.id, passed.ID}, ContractCheck: plan, Location: loc}, boolType)
	violation := fb.newBlock()
	next := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{check.id}, Successors: []BranchTarget{{Block: next.ID}, {Block: violation.ID}}, Location: loc})
	fb.current = next
	return check, violation
}

// namedContractSequence lists every effective contract of plan in order:
// the runtime ones with their contract.check results, the others as
// proven by Sema. A contract that is neither has no admissible sequence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17, 23.
func namedContractSequence(plan sema.ResolvedNamedContractConversion, checks map[int]ValueID) ([]ContractSequenceEntry, error) {
	var sequence []ContractSequenceEntry
	if len(plan.ContractProofs) > 0 {
		proofs := append([]sema.ResolvedContractProof(nil), plan.ContractProofs...)
		sort.SliceStable(proofs, func(i, j int) bool { return proofs[i].EffectiveIndex < proofs[j].EffectiveIndex })
		for _, proof := range proofs {
			entry := ContractSequenceEntry{EffectiveIndex: proof.EffectiveIndex, Kind: proof.Kind}
			if check, ok := checks[proof.EffectiveIndex]; ok {
				entry.Proof, entry.Check = ContractProofRuntimeCheck, check
			} else if proof.Class == sema.ContractProvenTrue {
				entry.Proof = ContractProofProvenTrue
			} else {
				return nil, fmt.Errorf("contract %d (%s) is neither checked nor proven", proof.EffectiveIndex, proof.Kind)
			}
			sequence = append(sequence, entry)
		}
		return sequence, nil
	}
	for _, predicate := range plan.Predicates {
		check, ok := checks[predicate.EffectiveIndex]
		if !ok {
			return nil, fmt.Errorf("contract %d (%s) has no proof record", predicate.EffectiveIndex, predicate.Kind)
		}
		sequence = append(sequence, ContractSequenceEntry{EffectiveIndex: predicate.EffectiveIndex, Kind: predicate.Kind, Proof: ContractProofRuntimeCheck, Check: check})
	}
	return sequence, nil
}

// formatContractCheck prints a contract.check with its predicate identity.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 11.
func formatContractCheck(out *strings.Builder, op Operation) {
	fmt.Fprintf(out, " %%%d, %%%d", op.Operands[0], op.Operands[1])
	if plan := op.ContractCheck; plan != nil {
		fmt.Fprintf(out, " {kind=%s, target=!%d, effective=%d, declaration=%d, origin=!%d, proof=%s}", plan.Kind, plan.Target, plan.EffectiveIndex, plan.DeclarationIndex, plan.OriginType, plan.Proof)
	}
}

// formatNamedConstructValidated prints a validated construction with its
// ordered contract sequence.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 11.
func formatNamedConstructValidated(out *strings.Builder, op Operation) {
	fmt.Fprintf(out, " %%%d {sequence=[", op.Operands[0])
	for index, entry := range op.ContractSequence {
		if index > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(out, "%d:%s:%s", entry.EffectiveIndex, entry.Kind, entry.Proof)
		if entry.Proof == ContractProofRuntimeCheck {
			fmt.Fprintf(out, ":%%%d", entry.Check)
		}
	}
	out.WriteString("]}")
	formatAssignmentCommit(out, op.AssignmentCommit)
}

// verifyContractCheck checks one contract.check against the immutable
// ContractFacts of its target: a carrier value of the target and a bool
// expansion result, the matching kind and declaring origin, the public
// declaration index of that origin and the runtime proof class.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 23, 26.
func verifyContractCheck(types *TypeTable, op Operation, values map[ValueID]Value) error {
	plan := op.ContractCheck
	if plan == nil || len(op.Operands) != 2 || len(op.Results) != 1 || !typeHasKind(types, op.Results[0].Type, TypeBool) || !typeHasKind(types, values[op.Operands[1]].Type, TypeBool) {
		return fmt.Errorf("contract.check takes a carrier value and a bool and yields bool with its predicate plan")
	}
	fact, err := contractFactOf(types, plan.Target, plan.EffectiveIndex)
	if err != nil {
		return fmt.Errorf("contract.check: %w", err)
	}
	if integerCarrierOf(types, plan.Target) != values[op.Operands[0]].Type {
		return fmt.Errorf("contract.check must read the carrier value of its target")
	}
	// Facts keep the source spelling (multipleOf); plans the ContractKind
	// case name (MultipleOf).
	if !strings.EqualFold(fact.Kind, plan.Kind) {
		return fmt.Errorf("contract.check kind %s does not match contract %d (%s)", plan.Kind, plan.EffectiveIndex, fact.Kind)
	}
	if fact.Origin != nil && (fact.Origin.Type != plan.OriginType || fact.Origin.DeclarationIndex != plan.DeclarationIndex) {
		return fmt.Errorf("contract.check origin or declaration index does not match contract %d", plan.EffectiveIndex)
	}
	if plan.DeclarationIndex < 0 || plan.Proof != ContractProofRuntimeCheck {
		return fmt.Errorf("contract.check needs a declaration index and the runtime-check proof")
	}
	return nil
}

// contractFactOf returns the effective contract index of a constrained
// named target.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 23.
func contractFactOf(types *TypeTable, target TypeID, index int) (ContractFact, error) {
	typ, ok := types.Lookup(target)
	if !ok || typ.Kind != TypeNamed || len(typ.Contracts) == 0 {
		return ContractFact{}, fmt.Errorf("target !%d is not a constrained named type", target)
	}
	if index < 0 || index >= len(typ.Contracts) {
		return ContractFact{}, fmt.Errorf("contract %d is out of range for !%d", index, target)
	}
	return typ.Contracts[index], nil
}

// verifyNamedConstructValidated checks a validated construction: carrier
// operand and constrained result, and one sequence entry per effective
// contract in order, each a runtime check or a Sema proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18, 23, 26.
func verifyNamedConstructValidated(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || len(op.Results) != 1 {
		return fmt.Errorf("invalid named.construct-validated")
	}
	target := op.Results[0].Type
	typ, ok := types.Lookup(target)
	if !ok || typ.Kind != TypeNamed || len(typ.Contracts) == 0 || integerCarrierOf(types, target) != values[op.Operands[0]].Type {
		return fmt.Errorf("named.construct-validated builds a constrained named type from its carrier")
	}
	if len(op.ContractSequence) != len(typ.Contracts) {
		return fmt.Errorf("named.construct-validated sequence has %d entries for %d contracts", len(op.ContractSequence), len(typ.Contracts))
	}
	for index, entry := range op.ContractSequence {
		if entry.EffectiveIndex != index || !strings.EqualFold(entry.Kind, typ.Contracts[index].Kind) {
			return fmt.Errorf("named.construct-validated sequence entry %d is missing, duplicated or reordered", index)
		}
		if entry.Proof != ContractProofRuntimeCheck && entry.Proof != ContractProofProvenTrue {
			return fmt.Errorf("named.construct-validated sequence entry %d has proof %q", index, entry.Proof)
		}
	}
	return verifyAssignmentCommit(types, op.AssignmentCommit)
}

// verifyContractSequences checks the control flow of the P22 operations in
// fn: every contract.check result is used only by the cond.br ending its
// block, the true edge enters a block reached only from there, and the
// false edge enters a violation block reached only from there that panics
// with ContractFailure or builds ContractError.Violation with the check's
// kind and declaration index. Every runtime entry of a validated
// construction names a check of the same contract over the same value
// whose true edge dominates the construction, in effective order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18-19, 26;
// rules/types/contracts.md — §§ 12(2), 13.1.
func verifyContractSequences(module *Module, fn *Function, blocks map[BlockID]*Block, dom map[BlockID]map[BlockID]bool) error {
	type checkSite struct {
		op      Operation
		block   BlockID
		success BlockID
	}
	preds := map[BlockID]int{}
	uses := map[ValueID]int{}
	checks := map[ValueID]checkSite{}
	defs := map[ValueID]Operation{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				defs[result.ID] = op
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if err := verifyNominalConstruction(module, op, defs); err != nil {
				return err
			}
			for _, successor := range op.Successors {
				preds[successor.Block]++
			}
			for _, operand := range operationOperands(op) {
				uses[operand]++
			}
			if op.Kind == OpContractCheck && len(op.Results) == 1 {
				checks[op.Results[0].ID] = checkSite{op: op, block: block.ID}
			}
		}
	}
	for id, site := range checks {
		block := blocks[site.block]
		terminator := block.Operations[len(block.Operations)-1]
		if terminator.Kind != OpCondBranch || len(terminator.Operands) != 1 || terminator.Operands[0] != id || uses[id] != 1 {
			return fmt.Errorf("contract.check %%%d must be used only by the cond.br ending its block", id)
		}
		success, violation := terminator.Successors[0].Block, terminator.Successors[1].Block
		if preds[success] != 1 || preds[violation] != 1 || success == violation {
			return fmt.Errorf("contract.check %%%d edges must enter blocks reached only from it", id)
		}
		if err := verifyContractViolationBlock(module, blocks[violation], site.op.ContractCheck); err != nil {
			return fmt.Errorf("contract.check %%%d: %w", id, err)
		}
		site.success = success
		checks[id] = site
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpNamedConstructValidated || len(op.Results) != 1 || len(op.Operands) != 1 {
				continue
			}
			previous := BlockID(0)
			hasPrevious := false
			for _, entry := range op.ContractSequence {
				if entry.Proof != ContractProofRuntimeCheck {
					continue
				}
				site, ok := checks[entry.Check]
				if !ok || site.op.ContractCheck.Target != op.Results[0].Type || site.op.ContractCheck.EffectiveIndex != entry.EffectiveIndex {
					return fmt.Errorf("named.construct-validated entry %d does not name the contract.check of that contract", entry.EffectiveIndex)
				}
				if site.op.Operands[0] != op.Operands[0] {
					return fmt.Errorf("named.construct-validated entry %d checked another value", entry.EffectiveIndex)
				}
				if site.success != block.ID && !dom[block.ID][site.success] {
					return fmt.Errorf("named.construct-validated is not dominated by the success edge of contract %d", entry.EffectiveIndex)
				}
				if hasPrevious && site.block != previous && !dom[site.block][previous] {
					return fmt.Errorf("contract %d is checked before the success of an earlier contract", entry.EffectiveIndex)
				}
				previous, hasPrevious = site.success, true
			}
		}
	}
	return nil
}

// verifyContractViolationBlock checks the false edge of a contract check:
// the ContractFailure panic without try, or the canonical
// ContractError.Violation { Kind, DeclarationIndex } of that check.
// Rules: rules/types/contracts.md — §§ 12(2), 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — § 19.
func verifyContractViolationBlock(module *Module, block *Block, plan *ContractCheckPlan) error {
	defs := map[ValueID]Operation{}
	for _, op := range block.Operations {
		for _, result := range op.Results {
			defs[result.ID] = op
		}
		if op.Kind == OpPanic && op.PanicReason == "ContractFailure" {
			return nil
		}
		if op.Kind != OpUnionConstruct || len(op.UnionFields) != 2 || len(op.Operands) != 2 {
			continue
		}
		var kind, index Operation
		for position, field := range op.UnionFields {
			switch field {
			case "Kind":
				kind = defs[op.Operands[position]]
			case "DeclarationIndex":
				index = defs[op.Operands[position]]
			}
		}
		if kind.Kind != OpEnumConstant || index.Kind != OpConstInt || index.Integer == nil || len(kind.Results) != 1 {
			continue
		}
		if enumCaseName(module, kind.Results[0].Type, kind.EnumCase) != plan.Kind || !index.Integer.IsInt64() || index.Integer.Int64() != int64(plan.DeclarationIndex) {
			return fmt.Errorf("violation payload does not carry %s at declaration index %d", plan.Kind, plan.DeclarationIndex)
		}
		return nil
	}
	return fmt.Errorf("violation edge neither panics with ContractFailure nor builds ContractError.Violation")
}

// enumCaseName returns the declared name of a case of an enum type.
// Rules: rules/declarations/enums.md — case identity.
func enumCaseName(module *Module, typeID TypeID, id EnumCaseID) string {
	for _, definition := range module.Enums {
		if definition.TypeID != typeID {
			continue
		}
		for _, enumCase := range definition.Cases {
			if enumCase.ID == id {
				return enumCase.Name
			}
		}
	}
	return ""
}

// verifyNominalConstruction rejects an unchecked nominal construction: a
// named.convert into a constrained named type must publish a compile-time
// constant (proved by verifyNamedConstantContracts) or a prevalidated
// default. A runtime value reaches such a type only through
// named.construct-validated, fixed-scale decimal types included (their grid
// contracts are checked through contract.check as well).
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 17-18, 21, 26;
// rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — §§ 5, 8.
func verifyNominalConstruction(module *Module, op Operation, defs map[ValueID]Operation) error {
	types := module.Types
	if isNamedArrayDefault(op) && len(op.Results) == 1 {
		typ, ok := types.Lookup(op.Results[0].Type)
		if !ok || typ.Kind != TypeNamed || len(typ.Contracts) == 0 {
			return nil
		}
		return verifyNamedArrayDefaultContracts(module, op, typ, defs)
	}
	if op.Kind != OpNamedConvert || len(op.Results) != 1 || len(op.Operands) != 1 || op.DefaultOrigin != nil {
		return nil
	}
	typ, ok := types.Lookup(op.Results[0].Type)
	if !ok || typ.Kind != TypeNamed || len(typ.Contracts) == 0 {
		return nil
	}
	constant := func(kind OpKind) bool {
		switch kind {
		case OpConstInt, OpConstBool, OpConstString, OpConstDecimal, OpConstFloat:
			return true
		}
		return false
	}
	source := defs[op.Operands[0]]
	// A signed literal is the negation of its constant magnitude.
	if constant(source.Kind) || source.Kind == OpFloatNeg && len(source.Operands) == 1 && constant(defs[source.Operands[0]].Kind) {
		return nil
	}
	return fmt.Errorf("unchecked named.convert into constrained %s; a runtime value needs named.construct-validated", typ.Name)
}
