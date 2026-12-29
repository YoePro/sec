package secmlir

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"sec/internal/ir/semantic"
)

// namedContractSchema is the first schema with the P22 named-contract
// operations and their module table (dialect v18 § 1).
const namedContractSchema = 18

// emitContractCheck lowers a Semantic IR contract.check whose predicate is
// already expanded with ordinary operations. From schema 18 it is
// sec.contract.check over the carrier value and the expansion result,
// carrying the contract identity as compiler metadata. Earlier schemas have
// no such operation: the expansion result is carried into a block parameter
// by cf.br so the following cond_br reads it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18, 23-24;
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 3.
func (e *emitter) emitContractCheck(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 2 || len(operation.Results) != 1 || operation.ContractCheck == nil {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	id := operation.Results[0].ID
	if e.schemaVersion < namedContractSchema {
		fmt.Fprintf(&e.out, "cf.br ^contract_check_%d(%s : i1) ", id, valueName(operation.Operands[1]))
		e.emitOperationAttributes(operation, true)
		e.emitLocation(operation.Location)
		fmt.Fprintf(&e.out, "\n  ^contract_check_%d(%s: i1):\n", id, valueName(id))
		return nil
	}
	plan := operation.ContractCheck
	target, err := e.typeText(plan.Target)
	if err != nil {
		return err
	}
	origin, err := e.contractOriginIdentity(plan.Target, plan.OriginType)
	if err != nil {
		return err
	}
	carrier, err := e.valueTypeText(operation.Operands[0], values)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "%s = \"sec.contract.check\"(%s, %s) <{contract_declaration_index = %d : i64, contract_kind = %s, contract_origin_type = %s, contract_predicate_plan_id = %d : i64, contract_proof = %s, contract_target = %s}> : (%s, i1) -> i1",
		valueName(id), valueName(operation.Operands[0]), valueName(operation.Operands[1]), plan.DeclarationIndex,
		mlirString(contractKindName(plan.Kind)), mlirString(origin), plan.EffectiveIndex, mlirString(plan.Proof), target, carrier)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// emitValidatedNamed writes a Semantic IR named.construct-validated. From
// schema 18 it is sec.contract.validated_named with the ordered contract
// sequence; each runtime entry passes its check result as an operand, so
// the success dominance of every check is verifiable. Earlier schemas
// write the nominal sec.named.convert on the same success edge.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 17-18, 23-24;
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 4.
func (e *emitter) emitValidatedNamed(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if e.schemaVersion < namedContractSchema {
		return e.emitSemanticIntegerOperation(operation, "sec.named.convert", "", "", values)
	}
	if len(operation.Operands) != 1 || len(operation.Results) != 1 || len(operation.ContractSequence) == 0 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	operands := []semantic.ValueID{operation.Operands[0]}
	entries := make([]string, 0, len(operation.ContractSequence))
	for _, entry := range operation.ContractSequence {
		entries = append(entries, fmt.Sprintf("{index = %d : i64, kind = %s, proof = %s}", entry.EffectiveIndex, mlirString(contractKindName(entry.Kind)), mlirString(entry.Proof)))
		if entry.Proof == semantic.ContractProofRuntimeCheck {
			operands = append(operands, entry.Check)
		}
	}
	names := make([]string, len(operands))
	for index, operand := range operands {
		names[index] = valueName(operand)
	}
	fmt.Fprintf(&e.out, "%s = \"sec.contract.validated_named\"(%s) <{contract_sequence = [%s]}> : (", valueName(operation.Results[0].ID), strings.Join(names, ", "), strings.Join(entries, ", "))
	if err := e.emitOperandTypes(operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// emitNamedConvert writes a nominal conversion. From schema 18 a
// compiler-synthesized default carries Sema's prevalidation, the only way
// a non-constant value may enter a constrained type without a check.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 21, 26.
func (e *emitter) emitNamedConvert(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if typ, ok := e.module.Types.Lookup(operation.Results[0].Type); ok && typ.Kind == semantic.TypeBool {
		// bool and c::bool are one MLIR type (ffi.md § 7).
		return e.emitSemanticIntegerOperation(operation, "builtin.unrealized_conversion_cast", "", "", values)
	}
	if e.schemaVersion >= namedContractSchema && operation.DefaultOrigin != nil {
		e.extraAttributes = append(e.extraAttributes, `sec.contract_proof = "prevalidated-default"`)
	}
	return e.emitSemanticIntegerOperation(operation, "sec.named.convert", "", "", values)
}

// emitNamedContractTable writes, from schema 18, the effective contracts of
// every constrained named type as the module attribute
// sec.named_contracts = {"<identity>" = [{kind, origin, declaration_index}]},
// sorted by identity and in effective order: the immutable predicate plans
// a sec.contract.check names by its plan ordinal.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9-12, 24;
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3, 8.
func (e *emitter) emitNamedContractTable() error {
	if e.schemaVersion < namedContractSchema {
		return nil
	}
	plans := map[string]string{}
	for _, typ := range e.module.Types.All() {
		if typ.Kind != semantic.TypeNamed || len(typ.Contracts) == 0 || typ.Identity == "" {
			continue
		}
		entries := make([]string, 0, len(typ.Contracts))
		for _, fact := range typ.Contracts {
			origin, index := typ.Identity, fact.DeclarationIndex
			if fact.Origin != nil {
				index = fact.Origin.DeclarationIndex
				if fact.Origin.Type != 0 {
					identity, err := e.contractOriginIdentity(fact.Origin.Type, 0)
					if err != nil {
						return err
					}
					origin = identity
				}
			}
			entries = append(entries, fmt.Sprintf("{declaration_index = %d : i64, kind = %s, origin = %s}", index, mlirString(contractKindName(fact.Kind)), mlirString(origin)))
		}
		plans[typ.Identity] = "[" + strings.Join(entries, ", ") + "]"
	}
	if len(plans) == 0 {
		return nil
	}
	identities := make([]string, 0, len(plans))
	for identity := range plans {
		identities = append(identities, identity)
	}
	sort.Strings(identities)
	e.out.WriteString("sec.named_contracts = {")
	for index, identity := range identities {
		if index > 0 {
			e.out.WriteString(", ")
		}
		fmt.Fprintf(&e.out, "%s = %s", mlirString(identity), plans[identity])
	}
	e.out.WriteString("}, ")
	return nil
}

// contractOriginIdentity is the nominal identity of the type declaring a
// contract: origin, or target itself when the fact has no origin bundle.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9-12.
func (e *emitter) contractOriginIdentity(target, origin semantic.TypeID) (string, error) {
	if origin == 0 {
		origin = target
	}
	typ, ok := e.module.Types.Lookup(origin)
	if !ok || typ.Identity == "" {
		return "", fmt.Errorf("contract origin !%d has no nominal identity", origin)
	}
	return typ.Identity, nil
}

// contractKindName is the core ContractKind case name of a contract kind:
// facts keep the source spelling (multipleOf, minByteLen), plans the case
// name (MultipleOf, MinByteLen); both differ only in the first letter.
// Rules: rules/types/contracts.md — § 13.1.
func contractKindName(kind string) string {
	first, size := utf8.DecodeRuneInString(kind)
	if size == 0 {
		return kind
	}
	return string(unicode.ToUpper(first)) + kind[size:]
}
