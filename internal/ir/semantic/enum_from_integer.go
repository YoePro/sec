package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildCheckedIntegerToEnum builds `State(raw)` for an integer not proven to
// be a value of the enum as a Result over EnumValueError. The source is first
// converted to the enum's own carrier: a failure there is OutOfRange. A closed
// enum then tests its declared values, which fails with UndeclaredValue; an
// open bit[N] enum tests 0..2^N-1, which fails with OutOfRange. The enum value
// exists only on the edge where every test passed.
// Rules: rules/declarations/enums.md — §§ 12.3-12.4;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 26, 42.
func (fb *functionBuilder) buildCheckedIntegerToEnum(call *ast.CallExpression, conversion sema.ResolvedEnumConversion, resultType TypeID) (builtValue, error) {
	enumType, err := fb.owner.internType(conversion.EnumType)
	if err != nil {
		return builtValue{}, err
	}
	sourceType, err := fb.owner.internType(conversion.IntegerType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	module := fb.owner.module
	definition, known := enumDefinition(module, enumType)
	result, resolved := module.Types.Lookup(resultType)
	if !known || !resolved || result.Kind != TypeResult || !isBuiltinIntegerType(module.Types, definition.Underlying) {
		return builtValue{}, fb.unsupported("checked conversion to enum "+conversion.EnumType.Name, call.Token)
	}
	errors, known := enumDefinition(module, result.Error)
	if !known {
		return builtValue{}, fb.unsupported("EnumValueError definition", call.Token)
	}
	carrier := definition.Underlying
	if definition.RepresentationKind == EnumRepresentationBitBacked {
		// An open enum is stored in the smallest standard unsigned integer of
		// at least N bits (layout.md § 14(3a)).
		width := uint16(8)
		for width < definition.BitWidth {
			width *= 2
		}
		carrier = module.Types.Intern(Type{Kind: TypeUint, Name: fmt.Sprintf("uint%d", width), BitWidth: width})
	}
	value, err := fb.buildExpr(call.Arguments[0], sourceType)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(call.Token)
	merge := fb.newBlock()
	merged := fb.newValue(resultType, OwnershipImmediate, loc)
	merge.Parameters = []Value{merged}
	finish := func(block *Block, built builtValue) {
		fb.current = block
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{built.id}}}, Location: loc})
	}
	fail := func(block *Block, name string) error {
		for index, member := range errors.Cases {
			if member.Name == name {
				fb.current = block
				failure := fb.result(Operation{Kind: OpEnumConstant, EnumCase: EnumCaseID(index), Location: loc}, result.Error)
				finish(block, fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{failure.id}, Location: loc}, resultType))
				return nil
			}
		}
		return fb.unsupported("EnumValueError."+name, call.Token)
	}
	if value.typ != carrier {
		candidate := fb.newValue(carrier, OwnershipImmediate, loc)
		failed := fb.newValue(boolType, OwnershipImmediate, loc)
		fb.emit(Operation{Kind: OpNumericConvertChecked, Operands: []ValueID{value.id}, Results: []Value{candidate, failed},
			ConversionFailure: string(sema.ConversionFailureOutOfRange), Location: loc})
		failure, success := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID}, {Block: success.ID}}, Location: loc})
		if err := fail(failure, "OutOfRange"); err != nil {
			return builtValue{}, err
		}
		fb.current = success
		value = builtValue{id: candidate.ID, typ: carrier}
	}
	test := Operation{Kind: OpEnumIsDeclared, Operands: []ValueID{value.id}, EnumType: enumType, Location: loc}
	reason := "UndeclaredValue"
	if definition.RepresentationKind == EnumRepresentationBitBacked {
		limit := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(definition.BitWidth)), big.NewInt(1))
		highest := fb.result(Operation{Kind: OpConstInt, Integer: limit, Location: loc}, value.typ)
		test = Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareLE, Operator: "<=", Operands: []ValueID{value.id, highest.id}, Location: loc}
		reason = "OutOfRange"
	}
	admitted := fb.result(test, boolType)
	success, failure := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{admitted.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: loc})
	if err := fail(failure, reason); err != nil {
		return builtValue{}, err
	}
	fb.current = success
	converted := fb.result(Operation{Kind: OpEnumFromInteger, Operands: []ValueID{value.id}, Location: loc}, enumType)
	finish(success, fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{converted.id}, Location: loc}, resultType))
	fb.current = merge
	return builtValue{id: merged.ID, typ: resultType}, nil
}
