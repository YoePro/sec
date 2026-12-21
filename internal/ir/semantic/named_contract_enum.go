package semantic

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// constrainedEnum reports a named enum with contracts. It is represented as a
// named type over its enum, so its contracts stay verifiable facts; a named
// enum without contracts keeps its own enum definition.
// Rules: rules/types/contracts.md — §§ 5, 12(1); rules/compiler/semantic_ir.md — § 7(4).
func constrainedEnum(t sema.Type) bool {
	return t.Kind == sema.EnumType && t.Named && len(t.Contracts) > 0 && t.NamedBase != nil
}

// enumCarrier returns the enum a named enum type's base chain ends in.
// Rules: rules/compiler/semantic_ir.md — § 7(4).
func (fb *functionBuilder) enumCarrier(typeID TypeID) (TypeID, bool) {
	carrier := integerCarrierOf(fb.owner.module.Types, typeID)
	return carrier, typeHasKind(fb.owner.module.Types, carrier, TypeEnum)
}

// enumConstant builds one declared case. A constrained named enum builds the
// case of its carrier and publishes it as a construction whose contracts are
// all proven; a case outside a membership contract has no such proof.
// Rules: rules/types/contracts.md — §§ 5, 12(1); rules/declarations/enums.md — § 7;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17.
func (fb *functionBuilder) enumConstant(enumCase EnumCaseID, typeID TypeID, token lexer.Token) (builtValue, error) {
	loc := location(token)
	carrier, ok := fb.enumCarrier(typeID)
	if !ok || carrier == typeID {
		return fb.result(Operation{Kind: OpEnumConstant, EnumCase: enumCase, Location: loc}, typeID), nil
	}
	definition, found := enumDefinition(fb.owner.module, carrier)
	if !found || int(enumCase) >= len(definition.Cases) {
		return builtValue{}, fb.unsupported("constant of constrained enum without its declared case", token)
	}
	named, _ := fb.owner.module.Types.Lookup(typeID)
	sequence := make([]ContractSequenceEntry, 0, len(named.Contracts))
	for index, fact := range named.Contracts {
		proven := false
		for _, member := range fact.Values {
			proven = proven || fact.Kind == "In" && member == definition.Cases[enumCase].Value.String()
		}
		if !proven {
			return builtValue{}, fb.unsupported("constant of "+named.Name+" without a proof of its "+fact.Kind+" contract", token)
		}
		sequence = append(sequence, ContractSequenceEntry{EffectiveIndex: index, Kind: fact.Kind, Proof: ContractProofProvenTrue})
	}
	value := fb.result(Operation{Kind: OpEnumConstant, EnumCase: enumCase, Location: loc}, carrier)
	return fb.result(Operation{Kind: OpNamedConstructValidated, Operands: []ValueID{value.id}, ContractSequence: sequence, Location: loc}, typeID), nil
}

// buildEnumMembershipPredicate compares an enum value with one declared case
// per member value; equality is numeric, so every alias of a member matches.
// Rules: rules/types/contracts.md — § 5; rules/declarations/enums.md — § 7;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 25, 29.
func (fb *functionBuilder) buildEnumMembershipPredicate(predicate sema.ResolvedContractPredicate, value builtValue, carrierType, boolType TypeID, rejected *Block, token lexer.Token, loc Location) error {
	definition, found := enumDefinition(fb.owner.module, carrierType)
	if !found || predicate.Kind != "In" {
		return fb.unsupported(predicate.Kind+" contract check on an enum", token)
	}
	passed := fb.newBlock()
	for _, member := range predicate.Values {
		enumCase, declared := enumCaseByValue(definition, member)
		if !declared {
			return fb.unsupported("enum membership value without a declared case", token)
		}
		constant := fb.result(Operation{Kind: OpEnumConstant, EnumCase: enumCase, Location: loc}, carrierType)
		equal := fb.result(Operation{Kind: OpEnumCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{value.id, constant.id}, Location: loc}, boolType)
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
		fb.current = next
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: rejected.ID}}, Location: loc})
	fb.current = passed
	return nil
}

// enumCaseByValue returns the first declared case of a value.
// Rules: rules/declarations/enums.md — § 7.
func enumCaseByValue(definition EnumDefinition, value *big.Int) (EnumCaseID, bool) {
	for _, declared := range definition.Cases {
		if declared.Value != nil && declared.Value.Cmp(value) == 0 {
			return declared.ID, true
		}
	}
	return 0, false
}

// enumDefault materializes an enum default: the member marked default,
// otherwise the first declared member, and for a constrained named enum its
// explicit default or first admitted member, by identity rather than
// underlying value.
// Rules: rules/types/default_values.md — §§ 20–23, 32;
// rules/mlir/packages/sec-mlir-dialect_package22.md — § 21.
func (fb *functionBuilder) enumDefault(typ sema.Type, resolution sema.DefaultResolution, typeID TypeID, loc Location) (builtValue, error) {
	token := lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column}
	carrier, _ := fb.enumCarrier(typeID)
	definition, ok := fb.owner.enumDefinition(carrier)
	if !ok {
		return builtValue{}, fb.unsupported("default of "+typ.Name, token)
	}
	member := resolution.Value.Lexeme
	if dot := strings.LastIndexByte(member, '.'); dot >= 0 {
		member = member[dot+1:]
	}
	caseID, ok := enumCaseIDByName(definition, member)
	if !ok {
		return builtValue{}, fmt.Errorf("enum default member %q is not a case of %s", member, typ.Name)
	}
	return fb.enumConstant(caseID, typeID, token)
}
