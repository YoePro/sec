package semantic

import (
	"strconv"

	"sec/internal/ast"
	"sec/internal/sema"
)

// spelling is the case's declared value in the readable form.
// Rules: rules/declarations/enums.md — §§ 7, 19.
func (c EnumCase) spelling() string {
	if c.Text != nil {
		return strconv.Quote(*c.Text)
	}
	return c.Value.String()
}

// buildStringEnumConversion builds `string(value)` and `Program(text)` of a
// string-backed enum. The enum's string is its declared value. A text Sema did
// not prove declared is tested first; the enum value exists only on the edge
// where the test passed, and the other one is EnumValueError.UndeclaredValue.
//
// Rules:
//   - rules/declarations/enums.md — §§ 12.5-12.6, 19
//   - rules/compiler/semantic_ir.md — § 124
func (fb *functionBuilder) buildStringEnumConversion(call *ast.CallExpression, conversion sema.ResolvedEnumConversion, resultType TypeID) (builtValue, error) {
	if fb.owner.maxPackage < stringValuePackage {
		return builtValue{}, fb.unsupported("string-backed enum conversion "+conversion.EnumType.Name, call.Token)
	}
	enumType, err := fb.owner.internType(conversion.EnumType)
	if err != nil {
		return builtValue{}, err
	}
	definition, known := enumDefinition(fb.owner.module, enumType)
	if !known || definition.RepresentationKind != EnumRepresentationString {
		return builtValue{}, fb.unsupported("string conversion of enum "+conversion.EnumType.Name, call.Token)
	}
	loc := location(call.Token)
	if conversion.Kind == sema.ResolvedEnumToString {
		value, err := fb.buildExpr(call.Arguments[0], enumType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpEnumToString, Operands: []ValueID{value.id}, Location: loc}, resultType), nil
	}
	text, err := fb.buildExpr(call.Arguments[0], definition.Underlying)
	if err != nil {
		return builtValue{}, err
	}
	if !conversion.Fallible {
		return fb.result(Operation{Kind: OpEnumFromString, Operands: []ValueID{text.id}, ProvenStrings: conversion.ProvenStrings, Location: loc}, enumType), nil
	}
	result, resolved := fb.owner.module.Types.Lookup(resultType)
	if !resolved || result.Kind != TypeResult {
		return builtValue{}, fb.unsupported("checked conversion to enum "+conversion.EnumType.Name, call.Token)
	}
	undeclared, known := enumCaseNamed(fb.owner.module, result.Error, "UndeclaredValue")
	if !known {
		return builtValue{}, fb.unsupported("EnumValueError.UndeclaredValue", call.Token)
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	admitted := fb.result(Operation{Kind: OpEnumIsDeclared, Operands: []ValueID{text.id}, EnumType: enumType, Location: loc}, boolType)
	success, failure, merge := fb.newBlock(), fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{admitted.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	reason := fb.result(Operation{Kind: OpEnumConstant, EnumCase: undeclared, Location: loc}, result.Error)
	failed := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{reason.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{failed.id}}}, Location: loc})
	fb.current = success
	converted := fb.result(Operation{Kind: OpEnumFromString, Operands: []ValueID{text.id}, Location: loc}, enumType)
	accepted := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{converted.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{accepted.id}}}, Location: loc})
	merged := fb.newValue(resultType, OwnershipImmediate, loc)
	merge.Parameters = []Value{merged}
	fb.current = merge
	return builtValue{id: merged.ID, typ: resultType}, nil
}

// enumCaseNamed is the declared case of an enum type with this name.
// Rules: rules/declarations/enums.md — § 7.
func enumCaseNamed(module *Module, enum TypeID, name string) (EnumCaseID, bool) {
	definition, known := enumDefinition(module, enum)
	if !known {
		return 0, false
	}
	for _, member := range definition.Cases {
		if member.Name == name {
			return member.ID, true
		}
	}
	return 0, false
}
