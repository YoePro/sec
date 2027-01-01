package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildScalarToString builds the compiler-known no-argument ToString of a
// builtin bool, integer, float, decimal or char receiver, or of a char or
// rune sequence (§§ 59-61). bool selects the
// static "true"/"false" text without allocating (§ 55). An integer, float or
// decimal is one try materialization with a single builtin-formatted segment
// (§ 56; core-library.md § 10.7), and a char or rune one
// with a single char or rune segment (§ 57); its Result is the call's
// value, so the caller's try or match handles it like any Result (§§ 52.1,
// 56). handled is false for every other ToString form, which keeps its
// boundary.
// Rules: rules/compiler/compiler_known_members.md — §§ 12(1), 52.1, 55-57, 59-61;
// rules/library/core-library.md — § 10.7;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21.
func (fb *functionBuilder) buildScalarToString(call *ast.CallExpression, member *ast.MemberExpression, id string) (builtValue, bool, error) {
	if len(call.Arguments) != 0 {
		return builtValue{}, false, nil
	}
	return fb.buildScalarToStringOf(call, member.Object, member.Property.Token, id)
}

// buildNumericStringConversion builds an explicit string(numericValue): it
// is exactly the operand's no-argument ToString under another spelling, the
// same materialization, Result[string, StringError] and failure contract
// (types.md § 25.2(1)-(2); MD-051).
// Rules: rules/types/types.md — § 25.2(1)-(2); rules/compiler/compiler_known_members.md — § 56.
func (fb *functionBuilder) buildNumericStringConversion(call *ast.CallExpression, id string) (builtValue, error) {
	if len(call.Arguments) != 1 {
		return builtValue{}, fmt.Errorf("string(numericValue) takes one operand")
	}
	value, _, err := fb.buildScalarToStringOf(call, call.Arguments[0], call.Token, id)
	return value, err
}

// buildScalarToStringOf builds the ToString `id` of receiver `object` whose
// value is the result of `call`.
// Rules: rules/compiler/compiler_known_members.md — §§ 12(1), 52.1, 55-57, 59-61.
func (fb *functionBuilder) buildScalarToStringOf(call ast.Expression, object ast.Expression, token lexer.Token, id string) (builtValue, bool, error) {
	if id == "CKM-TOSTRING-VALUE" || id == "CKM-TOSTRING-BYTE-SEQUENCE" {
		value, err := fb.buildTypeToString(call, object, token)
		return value, true, err
	}
	if id != "CKM-TOSTRING-BOOL" && id != "CKM-TOSTRING-SIGNED-INTEGER" && id != "CKM-TOSTRING-UNSIGNED-INTEGER" && id != "CKM-TOSTRING-FLOAT" && id != "CKM-TOSTRING-DECIMAL" && id != "CKM-TOSTRING-CHAR" && id != "CKM-TOSTRING-RUNE" &&
		id != "CKM-TOSTRING-CHAR-SEQUENCE" && id != "CKM-TOSTRING-RUNE-SEQUENCE" && id != formatterFromByteArray && id != formatterConcat {
		return builtValue{}, false, nil
	}
	loc := location(token)
	resultSema, typed := fb.owner.analyzer.TypeOf(call)
	receiverSema, receiverTyped := fb.owner.analyzer.TypeOf(object)
	if !typed || !receiverTyped {
		return builtValue{}, true, fmt.Errorf("ToString call without Sema types")
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, true, err
	}
	carrier, known := fb.owner.module.Types.Lookup(resultType)
	if !known || carrier.Kind != TypeResult || !typeHasKind(fb.owner.module.Types, carrier.Success, TypeString) {
		return builtValue{}, true, fmt.Errorf("ToString must return Result[string, StringError]")
	}
	if receiverSema.Kind == sema.ReferenceType && receiverSema.Element != nil && receiverSema.Element.Kind != sema.SliceType {
		receiverSema = *receiverSema.Element
	}
	receiverType, err := fb.owner.internType(receiverSema)
	if err != nil {
		return builtValue{}, true, err
	}
	scalar := formattedScalar(id)
	sequence := id == "CKM-TOSTRING-CHAR-SEQUENCE" || id == "CKM-TOSTRING-RUNE-SEQUENCE"
	if id == formatterFromByteArray {
		sequence = true
		if !isByteSequence(fb.owner.module.Types, receiverType) {
			return builtValue{}, true, fb.unsupported("UTF-8 decoding of a "+receiverSema.Name+" value", token)
		}
	} else if id == formatterConcat {
		sequence = true
		if !isStringSequence(fb.owner.module.Types, receiverType) {
			return builtValue{}, true, fb.unsupported("string.Concat of a "+receiverSema.Name+" value", token)
		}
	} else if sequence && !isFormattedSequence(fb.owner.module.Types, receiverType) {
		return builtValue{}, true, fb.unsupported("ToString of a "+receiverSema.Name+" sequence receiver", token)
	}
	if !sequence && !typeHasKind(fb.owner.module.Types, receiverType, scalar) && !(scalar == TypeDecimal && typeHasKind(fb.owner.module.Types, receiverType, TypeDecimal128)) &&
		!(scalar == TypeUint && typeHasKind(fb.owner.module.Types, receiverType, TypeByte)) {
		return builtValue{}, true, fb.unsupported("ToString of a "+receiverSema.Name+" receiver", token)
	}
	if scalar != TypeBool && (fb.allocationContext == nil || !fb.owner.lowersAllocationContexts()) {
		return builtValue{}, true, fb.unsupported(receiverSema.Name+" ToString without a resolved allocation capability", token)
	}
	value, err := fb.buildFormattedOperand(object, receiverType)
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.formatScalar(value, id, carrier, resultType, loc), true, nil
}

// formattedScalar is the builtin kind the ToString `id` formats.
// Rules: rules/compiler/compiler_known_members.md — §§ 55-57.
func formattedScalar(id string) TypeKind {
	switch id {
	case "CKM-TOSTRING-BOOL":
		return TypeBool
	case "CKM-TOSTRING-UNSIGNED-INTEGER":
		return TypeUint
	case "CKM-TOSTRING-FLOAT":
		return TypeFloat
	case "CKM-TOSTRING-DECIMAL":
		return TypeDecimal
	case "CKM-TOSTRING-CHAR":
		return TypeChar
	case "CKM-TOSTRING-RUNE":
		return TypeRune
	}
	return TypeInt
}

// formatScalar gives the text `id` of a value that is already built. Every text
// but bool's is materialized with the function's allocation context.
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1, 55-57, 59-61.
func (fb *functionBuilder) formatScalar(value builtValue, id string, carrier Type, resultType TypeID, loc Location) builtValue {
	scalar := formattedScalar(id)
	// A named numeric receiver formats its carrier value (types.md
	// § 25.2(1); layout.md § 18): the nominal wrapper is dropped first.
	for {
		named, ok := fb.owner.module.Types.Lookup(value.typ)
		if !ok || named.Kind != TypeNamed {
			break
		}
		value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, named.Base)
	}
	if scalar == TypeBool {
		return fb.buildBoolToString(value, carrier.Success, resultType, loc)
	}
	context := *fb.allocationContext
	facts := &StringMaterializationFacts{
		Segments:   []sema.StringConcatSegmentKind{sema.StringConcatBuiltinFormatted},
		Formatters: []string{id},
		Failure:    sema.StringMaterializationTry,
		ErrorType:  carrier.Error,
	}
	if scalar == TypeChar {
		facts.Segments = []sema.StringConcatSegmentKind{sema.StringConcatChar}
		facts.Formatters = nil
	}
	if scalar == TypeRune {
		facts.Segments = []sema.StringConcatSegmentKind{sema.StringConcatRune}
		facts.Formatters = nil
	}
	op := Operation{Kind: OpStringMaterialize, Operands: []ValueID{context.Value, value.id}, StringMaterialization: facts, AllocationContext: &context, Location: loc}
	return fb.result(op, resultType)
}

// buildBoolToString joins Ok("true") and Ok("false") on the receiver.
// Rules: rules/compiler/compiler_known_members.md — § 55.
func (fb *functionBuilder) buildBoolToString(value builtValue, stringType, resultType TypeID, loc Location) builtValue {
	whenTrue, whenFalse, done := fb.newBlock(), fb.newBlock(), fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	done.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{value.id}, Successors: []BranchTarget{{Block: whenTrue.ID}, {Block: whenFalse.ID}}, Location: loc})
	for _, branch := range []struct {
		block *Block
		text  string
	}{{whenTrue, "true"}, {whenFalse, "false"}} {
		fb.current = branch.block
		text := fb.result(Operation{Kind: OpConstString, String: branch.text, Location: loc}, stringType)
		ok := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{text.id}, Location: loc}, resultType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: done.ID, Arguments: []ValueID{ok.id}}}, Location: loc})
	}
	fb.current = done
	return builtValue{id: joined.ID, typ: resultType}
}
