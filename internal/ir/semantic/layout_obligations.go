package semantic

import (
	"fmt"
	"strings"

	"sec/internal/layout"
	"sec/internal/sema"
)

// ObligationKind is the family of one high-level obligation an operation
// carries into representation lowering (package24 § 42).
type ObligationKind string

const (
	ObligationBounds              ObligationKind = "bounds"
	ObligationActiveVariant       ObligationKind = "active-variant"
	ObligationReferenceValid      ObligationKind = "reference-validity"
	ObligationRepresentation      ObligationKind = "representation-validity"
	ObligationInitialization      ObligationKind = "initialization"
	ObligationCleanup             ObligationKind = "cleanup"
	ObligationPlacement           ObligationKind = "address-space-alignment"
	obligationProofLayoutRef                     = "layout-ref"
	obligationProofDefinite                      = "definite-initialization"
	obligationProofConstCase                     = "constant-case"
	obligationProofOpenDomain                    = "open-enum-domain"
	obligationProofContractPlan                  = "sema-contract-plan"
	obligationProofBorrow                        = "borrow-proven"
	obligationContractTypedPlace                 = "typed !sec.place under the emission plan"
	obligationContractCleanup                    = "P17 cleanup plan"
	obligationContractMovedSource                = "P17 moved-source state"
	obligationContractEpoch                      = "P15 borrow and epoch facts retained on the lower reference"
)

// ObligationOutcome is how an obligation is discharged (package24 § 42).
type ObligationOutcome string

const (
	// StaticallyDischarged names the proof that makes a runtime check
	// unnecessary.
	StaticallyDischarged ObligationOutcome = "statically-discharged"
	// RuntimeMaterialized names the dominating check or guard value.
	RuntimeMaterialized ObligationOutcome = "runtime-materialized"
	// TransferredToLowerLevel names the lower operation and the verified
	// contract that keeps the obligation after this level.
	TransferredToLowerLevel ObligationOutcome = "transferred-to-lower-level"
)

// ObligationRecord is one entry of a module's obligation ledger: the exact
// IR identity (function, block, operation position and kind) and source
// location of the operation, the obligation it carries and its outcome. The
// ledger is derived for a module analyzed under Module.LayoutPlan and is
// scoped to that plan; Layout names the record whose
// placement an address-space/alignment obligation relies on.
type ObligationRecord struct {
	Function   FunctionID
	Block      BlockID
	Index      int
	Op         OpKind
	Location   Location
	Obligation ObligationKind
	Detail     string            `json:",omitempty"`
	Outcome    ObligationOutcome `json:",omitempty"`
	Proof      string            `json:",omitempty"`
	Guard      ValueID           `json:",omitzero"`
	LowerOp    string            `json:",omitempty"`
	Contract   string            `json:",omitempty"`
	Layout     LayoutRefID       `json:",omitzero"`
}

// ObligationLedgerOf derives the obligation ledger of every function of the
// module from the proofs, guards and facts its operations already carry. It
// never invents a proof: an obligation without evidence keeps an empty
// outcome, which VerifyObligationLedger rejects.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 42;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 9.
func ObligationLedgerOf(module *Module) []ObligationRecord {
	var ledger []ObligationRecord
	for _, fn := range module.Functions {
		if fn == nil {
			continue
		}
		ledger = append(ledger, newObligationContext(module, fn).ledger()...)
	}
	return ledger
}

// obligationContext indexes one function for ledger derivation.
type obligationContext struct {
	module      *Module
	fn          *Function
	definitions map[ValueID]Operation
	dom         map[BlockID]map[BlockID]bool
	// trueEdges are, per conditional predicate, the true successor block.
	trueEdges map[ValueID]BlockID
}

// newObligationContext indexes fn's definitions, dominators and the true
// edges of its conditional branches.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 42.
func newObligationContext(module *Module, fn *Function) obligationContext {
	ctx := obligationContext{module: module, fn: fn, definitions: map[ValueID]Operation{}, trueEdges: map[ValueID]BlockID{}}
	blocks := map[BlockID]*Block{}
	preds := map[BlockID][]BlockID{}
	for _, block := range fn.Blocks {
		if block == nil {
			continue
		}
		blocks[block.ID] = block
		for _, op := range block.Operations {
			for _, result := range op.Results {
				ctx.definitions[result.ID] = op
			}
			for _, successor := range op.Successors {
				preds[successor.Block] = append(preds[successor.Block], block.ID)
			}
			if op.Kind == OpCondBranch && len(op.Operands) == 1 && len(op.Successors) == 2 {
				ctx.trueEdges[op.Operands[0]] = op.Successors[0].Block
			}
		}
	}
	if _, ok := blocks[fn.Entry]; ok {
		ctx.dom = dominators(fn.Entry, blocks, preds)
	}
	return ctx
}

// ledger derives the records of every operation of the function in order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 42.
func (ctx obligationContext) ledger() []ObligationRecord {
	var records []ObligationRecord
	for _, block := range ctx.fn.Blocks {
		for index, op := range block.Operations {
			for _, record := range ctx.obligationsOf(block.ID, op) {
				record.Function, record.Block, record.Index, record.Op, record.Location = ctx.fn.ID, block.ID, index, op.Kind, op.Location
				records = append(records, record)
			}
		}
	}
	return records
}

// obligationsOf lists the obligations one operation carries, in a fixed
// order, with the outcome its existing evidence establishes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 36–42.
func (ctx obligationContext) obligationsOf(block BlockID, op Operation) []ObligationRecord {
	var records []ObligationRecord
	// Bounds: every indexed access names its static proof or runtime guard.
	switch op.ArrayCheckKind {
	case ArrayIndexProvenSafe:
		records = append(records, ObligationRecord{Obligation: ObligationBounds, Outcome: StaticallyDischarged, Proof: string(op.ArrayProofKind)})
	case ArrayIndexRuntimeCheck:
		records = append(records, runtimeObligation(ObligationBounds, "", op.ArrayGuard))
	}
	// Active variant: a payload Place names its guard; a value-form unwrap
	// is proven by the union.is-variant whose true edge dominates it.
	switch op.Kind {
	case OpPlaceUnionPayload:
		records = append(records, runtimeObligation(ObligationActiveVariant, "", op.VariantGuard))
	case OpUnionUnwrapPayload, OpUnionUnwrapField:
		records = append(records, runtimeObligation(ObligationActiveVariant, "", ctx.dominatingGuard(block, func(test Operation) bool {
			return test.Kind == OpUnionIsVariant && len(test.Operands) == 1 && len(op.Operands) == 1 &&
				test.Operands[0] == op.Operands[0] && test.UnionVariant == op.UnionVariant
		})))
	}
	// Borrow and epoch validity of references and slices.
	if op.ReferenceGuard != 0 {
		records = append(records, runtimeObligation(ObligationReferenceValid, "epoch", op.ReferenceGuard))
	} else if op.Reference != nil {
		switch op.Reference.Validity {
		case ReferenceProven:
			proof := op.Reference.ProofProvenance
			if proof == "" {
				proof = obligationProofBorrow
			}
			records = append(records, ObligationRecord{Obligation: ObligationReferenceValid, Detail: "borrow", Outcome: StaticallyDischarged, Proof: proof})
		case ReferenceDynamicEpoch:
			records = append(records, ObligationRecord{Obligation: ObligationReferenceValid, Detail: "epoch", Outcome: TransferredToLowerLevel,
				LowerOp: string(op.Kind), Contract: fmt.Sprintf("%s (epoch dependency %d)", obligationContractEpoch, op.Reference.EpochDependency)})
		}
	}
	if record, ok := ctx.representationObligation(block, op); ok {
		records = append(records, record)
	}
	switch {
	case op.Kind == OpStorageLoad:
		records = append(records, ObligationRecord{Obligation: ObligationInitialization, Outcome: StaticallyDischarged, Proof: obligationProofDefinite})
	case op.Cleanup != nil:
		records = append(records, ObligationRecord{Obligation: ObligationCleanup, Outcome: TransferredToLowerLevel, LowerOp: string(op.Kind), Contract: obligationContractCleanup})
	case op.Kind == OpOwnMoveFromPlace:
		records = append(records, ObligationRecord{Obligation: ObligationCleanup, Detail: "moved-source", Outcome: TransferredToLowerLevel, LowerOp: string(op.Kind), Contract: obligationContractMovedSource})
	}
	// Address space and alignment of every Place with a layout ref.
	if op.Place != nil && op.Place.Layout != 0 {
		record := ObligationRecord{Obligation: ObligationPlacement, Detail: string(op.Place.AddressSpace), Layout: op.Place.Layout}
		if resolved, ok := ctx.module.LayoutRecordOf(op.Place.Layout); ok && resolved.Proof == LayoutProofResolved && resolved.AlignBytes != nil {
			record.Outcome, record.Proof = StaticallyDischarged, obligationProofLayoutRef
		} else {
			record.Outcome, record.LowerOp, record.Contract = TransferredToLowerLevel, string(op.Kind), obligationContractTypedPlace
		}
		records = append(records, record)
	}
	return records
}

// representationObligation is the representation-validity obligation of an
// operation that forms a typed value from another representation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 42;
// rules/declarations/enums.md — §§ 12.2, 12.4; rules/types/contracts.md — § 13.
func (ctx obligationContext) representationObligation(block BlockID, op Operation) (ObligationRecord, bool) {
	record := ObligationRecord{Obligation: ObligationRepresentation}
	switch op.Kind {
	case OpNumericConvertChecked:
		// The checked conversion itself materializes its failure flag.
		if len(op.Results) >= 2 {
			record.Outcome, record.Guard = RuntimeMaterialized, op.Results[1].ID
		}
		record.Detail = op.ConversionFailure
	case OpRegisterValueFromBits:
		if op.RegisterConversion == nil {
			return record, true
		}
		basis := sema.RegisterFitBasis(op.RegisterConversion.Basis)
		record.Detail = string(basis)
		if basis == sema.RegisterFitGuarded {
			return runtimeObligation(ObligationRepresentation, record.Detail, ctx.dominatingGuard(block, func(test Operation) bool {
				return test.Kind == OpRegisterValueFitsBits && len(test.Operands) == 1 && len(op.Operands) == 1 && test.Operands[0] == op.Operands[0] &&
					test.RegisterConversion != nil && test.RegisterConversion.Register == op.RegisterConversion.Register
			})), true
		}
		if basis != "" {
			record.Outcome, record.Proof = StaticallyDischarged, string(basis)
		}
	case OpEnumFromInteger:
		record.Detail = layout.ObligationEnumDiscriminant
		if len(op.Results) != 1 || len(op.Operands) != 1 {
			return record, true
		}
		definition, ok := enumDefinition(ctx.module, op.Results[0].Type)
		if !ok {
			return record, true
		}
		if definition.RepresentationKind == EnumRepresentationBitBacked {
			record.Outcome, record.Proof = StaticallyDischarged, obligationProofOpenDomain
			return record, true
		}
		if constant, ok := ctx.definitions[op.Operands[0]]; ok && constant.Kind == OpConstInt && constant.Integer != nil {
			for _, enumCase := range definition.Cases {
				if enumCase.Value != nil && enumCase.Value.Cmp(constant.Integer) == 0 {
					record.Outcome, record.Proof = StaticallyDischarged, obligationProofConstCase
				}
			}
			return record, true
		}
		return runtimeObligation(ObligationRepresentation, record.Detail, ctx.dominatingGuard(block, func(test Operation) bool {
			return test.Kind == OpEnumIsDeclared && len(test.Operands) == 1 && test.Operands[0] == op.Operands[0] && test.EnumType == op.Results[0].Type
		})), true
	case OpNamedConvert, OpNamedConstructValidated:
		// Only a named type with declared contracts adds an obligation; Sema's
		// conversion plan checks every contract before the nominal value (a
		// validated construction names those checks in its sequence).
		target, ok := ctx.module.LayoutRecordOf(op.Layout)
		if !ok || !hasNamedContractObligation(target.Obligations) {
			return ObligationRecord{}, false
		}
		record.Detail, record.Outcome, record.Proof = "named-contract", StaticallyDischarged, obligationProofContractPlan
	default:
		return ObligationRecord{}, false
	}
	return record, true
}

// hasNamedContractObligation reports whether a validity obligation list
// names a declared contract.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 26.
func hasNamedContractObligation(obligations []string) bool {
	for _, obligation := range obligations {
		if strings.HasPrefix(obligation, "named-contract:") {
			return true
		}
	}
	return false
}

// runtimeObligation is a runtime-materialized record; a missing guard keeps
// the outcome empty so the verifier rejects the erased check.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 42.
func runtimeObligation(kind ObligationKind, detail string, guard ValueID) ObligationRecord {
	record := ObligationRecord{Obligation: kind, Detail: detail, Guard: guard}
	if guard != 0 {
		record.Outcome = RuntimeMaterialized
	}
	return record
}

// dominatingGuard finds the predicate, among the tests matches accepts, whose
// conditional true edge dominates block.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 42.
func (ctx obligationContext) dominatingGuard(block BlockID, matches func(Operation) bool) ValueID {
	var guard ValueID
	for predicate, trueBlock := range ctx.trueEdges {
		test, ok := ctx.definitions[predicate]
		if !ok || !matches(test) || !ctx.dom[block][trueBlock] {
			continue
		}
		if guard == 0 || predicate < guard {
			guard = predicate
		}
	}
	return guard
}

// VerifyObligationLedger derives the ledger of a module analyzed under a
// plan and checks that every obligation has one of the three outcomes with
// its evidence: a static proof, a guard value produced by a check (never by
// a physical load or store), or a lower operation with its contract. The
// ledger is derived from the operations' own proofs and guards, so a pass
// that drops a guard or proof leaves an obligation without outcome.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 42–43.
func VerifyObligationLedger(module *Module) error {
	if module.LayoutPlan == nil {
		return nil
	}
	definitions := map[FunctionID]map[ValueID]Operation{}
	for _, fn := range module.Functions {
		if fn == nil {
			continue
		}
		defs := map[ValueID]Operation{}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				for _, result := range op.Results {
					defs[result.ID] = op
				}
			}
		}
		definitions[fn.ID] = defs
	}
	for _, record := range ObligationLedgerOf(module) {
		site := fmt.Sprintf("%s ^%d #%d %s at %s:%d:%d", record.Function, record.Block, record.Index, record.Op, record.Location.File, record.Location.Line, record.Location.Column)
		switch record.Outcome {
		case StaticallyDischarged:
			if record.Proof == "" {
				return fmt.Errorf("%s: %s obligation is statically discharged without a proof", site, record.Obligation)
			}
		case RuntimeMaterialized:
			guard, ok := definitions[record.Function][record.Guard]
			if !ok {
				return fmt.Errorf("%s: %s obligation names no runtime guard", site, record.Obligation)
			}
			if guard.Kind == OpStorageLoad || guard.Kind == OpStorageStore || guard.Kind == OpPlaceRead || guard.Kind == OpPlaceWrite {
				return fmt.Errorf("%s: %s obligation uses physical %s as its proof", site, record.Obligation, guard.Kind)
			}
		case TransferredToLowerLevel:
			if record.LowerOp == "" || record.Contract == "" {
				return fmt.Errorf("%s: %s obligation is transferred without a lower operation and contract", site, record.Obligation)
			}
		default:
			detail := ""
			if record.Detail != "" {
				detail = " (" + record.Detail + ")"
			}
			return fmt.Errorf("%s: %s obligation%s has no discharge: no static proof, runtime guard or lower-level contract", site, record.Obligation, detail)
		}
	}
	return nil
}

// formatObligationLedger prints the ledger deterministically.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 9;
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 42.
func formatObligationLedger(out *strings.Builder, module *Module) {
	if module.LayoutPlan == nil {
		return
	}
	ledger := ObligationLedgerOf(module)
	if len(ledger) == 0 {
		return
	}
	out.WriteString("\n  obligations {\n")
	for _, record := range ledger {
		fmt.Fprintf(out, "    %s ^%d #%d %s %s", record.Function, record.Block, record.Index, record.Op, record.Obligation)
		if record.Detail != "" {
			fmt.Fprintf(out, "(%s)", record.Detail)
		}
		fmt.Fprintf(out, " %s", record.Outcome)
		if record.Proof != "" {
			fmt.Fprintf(out, " proof=%q", record.Proof)
		}
		if record.Guard != 0 {
			fmt.Fprintf(out, " guard=%%%d", record.Guard)
		}
		if record.LowerOp != "" {
			fmt.Fprintf(out, " lower=%s contract=%q", record.LowerOp, record.Contract)
		}
		if record.Layout != 0 {
			fmt.Fprintf(out, " layout=#%d", record.Layout)
		}
		out.WriteByte('\n')
	}
	out.WriteString("  }\n")
}
