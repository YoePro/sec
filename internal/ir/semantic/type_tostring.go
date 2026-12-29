package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildTypeToString builds the ToString of a value whose type has no text of
// its own. An enum gives the name of its member, and the number of an
// encoding an open bit enum does not name; every other type gives the full
// name of the type. Only that number is materialized at runtime.
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1(3), 59(6), 61A.
func (fb *functionBuilder) buildTypeToString(call, object ast.Expression, token lexer.Token) (builtValue, error) {
	resultSema, typed := fb.owner.analyzer.TypeOf(call)
	receiver, receiverTyped := fb.owner.analyzer.TypeOf(object)
	if !typed || !receiverTyped {
		return builtValue{}, fmt.Errorf("ToString call without Sema types")
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	carrier, known := fb.owner.module.Types.Lookup(resultType)
	if !known || carrier.Kind != TypeResult || !typeHasKind(fb.owner.module.Types, carrier.Success, TypeString) {
		return builtValue{}, fmt.Errorf("ToString must return Result[string, StringError]")
	}
	receiver = fb.owner.concreteType(receiver)
	if receiver.Kind == sema.ReferenceType && receiver.Element != nil && receiver.Element.Kind != sema.SliceType {
		receiver = *receiver.Element
	}
	loc := location(token)
	if receiver.Kind == sema.EnumType {
		receiverType, err := fb.owner.internType(receiver)
		if err != nil {
			return builtValue{}, err
		}
		value, err := fb.buildFormattedOperand(object, receiverType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.buildEnumToString(value, carrier, resultType, token)
	}
	if !fb.isObservedPlace(object) {
		// The receiver is still evaluated, once.
		receiverType, err := fb.owner.internType(receiver)
		if err != nil {
			return builtValue{}, err
		}
		owned := !fb.owner.triviallyDestructible(receiver)
		if owned && !isFreshOwner(object) {
			return builtValue{}, fb.unsupported("ToString of an owned "+receiver.Name+" reached through a computed path", token)
		}
		value, err := fb.buildFormattedOperand(object, receiverType)
		if err != nil {
			return builtValue{}, err
		}
		if owned {
			fb.holdTemporary(value, receiver, token)
		}
	}
	return fb.okText(sema.TypeSummary(receiver), carrier.Success, resultType, loc), nil
}

// isObservedPlace reports a receiver spelled as a binding or a chain of its
// fields, whose evaluation has no effect. A property read runs its getter.
// Rules: rules/compiler/compiler_known_members.md — § 61A(4).
func (fb *functionBuilder) isObservedPlace(expr ast.Expression) bool {
	if _, property := fb.owner.analyzer.ResolvedPropertyAccessOf(expr); property {
		return false
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		return true
	case *ast.MemberExpression:
		return fb.isObservedPlace(expr.Object)
	}
	return false
}

// okText is Ok(text) without a materialization.
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1, 55, 61A.
func (fb *functionBuilder) okText(text string, stringType, resultType TypeID, loc Location) builtValue {
	constant := fb.result(Operation{Kind: OpConstString, String: text, Location: loc}, stringType)
	return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{constant.id}, Location: loc}, resultType)
}

// buildEnumToString selects the name of the first declared member equal to
// value. A closed enum always has one, so its last member needs no test.
// Rules: rules/compiler/compiler_known_members.md — § 61A;
// rules/declarations/enums.md — §§ 7, 9, 10.
func (fb *functionBuilder) buildEnumToString(value builtValue, carrier Type, resultType TypeID, token lexer.Token) (builtValue, error) {
	loc := location(token)
	at := slices.IndexFunc(fb.owner.module.Enums, func(enum EnumDefinition) bool { return enum.TypeID == value.typ })
	if at < 0 {
		return builtValue{}, fmt.Errorf("enum ToString without an enum definition")
	}
	enum := fb.owner.module.Enums[at]
	cases := make([]EnumCase, 0, len(enum.Cases))
	seen := map[string]bool{}
	for _, member := range enum.Cases {
		key := ""
		if member.Text != nil {
			key = *member.Text
		} else if member.Value != nil {
			key = member.Value.String()
		}
		if !seen[key] {
			seen[key] = true
			cases = append(cases, member)
		}
	}
	boolType := fb.owner.module.Types.Intern(Type{Kind: TypeBool, Name: "bool"})
	done := fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	done.Parameters = []Value{joined}
	finish := func(result builtValue) {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: done.ID, Arguments: []ValueID{result.id}}}, Location: loc})
	}
	open := enum.Open()
	for index, member := range cases {
		if index == len(cases)-1 && !open {
			finish(fb.okText(member.Name, carrier.Success, resultType, loc))
			break
		}
		constant := fb.result(Operation{Kind: OpEnumConstant, EnumCase: member.ID, Location: loc}, value.typ)
		equal := fb.result(Operation{Kind: OpEnumCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{value.id, constant.id}, Location: loc}, boolType)
		named, next := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: named.ID}, {Block: next.ID}}, Location: loc})
		fb.current = named
		finish(fb.okText(member.Name, carrier.Success, resultType, loc))
		fb.current = next
	}
	if open {
		if fb.allocationContext == nil || !fb.owner.lowersAllocationContexts() {
			return builtValue{}, fb.unsupported("ToString of an open enum without a resolved allocation capability", token)
		}
		context := *fb.allocationContext
		numberType, err := fb.owner.internType(fb.owner.analyzer.Types()[unsignedCarrierName(enum.BitWidth)])
		if err != nil {
			return builtValue{}, err
		}
		formatter := "CKM-TOSTRING-UNSIGNED-INTEGER"
		if enum.ForeignABI != "" {
			numberType = enum.Underlying
			if underlying, _ := fb.owner.module.Types.Lookup(numberType); underlying.Signed {
				formatter = "CKM-TOSTRING-SIGNED-INTEGER"
			}
		}
		number := fb.result(Operation{Kind: OpEnumToInteger, Operands: []ValueID{value.id}, ConversionProof: &ConversionProof{Basis: string(sema.IntegerConversionSourceDomain)}, Location: loc}, numberType)
		finish(fb.result(Operation{Kind: OpStringMaterialize, Operands: []ValueID{context.Value, number.id}, AllocationContext: &context, Location: loc,
			StringMaterialization: &StringMaterializationFacts{
				Segments: []sema.StringConcatSegmentKind{sema.StringConcatBuiltinFormatted}, Formatters: []string{formatter},
				Failure: sema.StringMaterializationTry, ErrorType: carrier.Error,
			}}, resultType))
	}
	fb.current = done
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// unsignedCarrierName names the smallest unsigned integer that holds every
// encoding of a bit enum of width bits.
// Rules: rules/declarations/enums.md — §§ 10, 12.1.
func unsignedCarrierName(width uint16) string {
	for _, carrier := range []struct {
		width uint16
		name  string
	}{{32, "uint32"}, {64, "uint64"}, {128, "uint128"}} {
		if width <= carrier.width {
			return carrier.name
		}
	}
	return "uint256"
}
