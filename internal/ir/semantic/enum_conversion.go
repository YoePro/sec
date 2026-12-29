package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildEnumConversion consumes Sema's exact-conversion proof and fallibility.
// Potentially failing enum-to-integer conversions cannot become unconditional
// enum.to-integer, even if inconsistent facts also supply a proven bound. The
// checked path extracts the unchanged carrier before numeric failure routing.
// Historical package scopes stop before operand evaluation or IR allocation.
// Rules: rules/declarations/enums.md — §12.1;
// rules/types/types.md — "Exact integer conversion proof";
// rules/compiler/semantic_ir.md — §124.
func (fb *functionBuilder) buildEnumConversion(call *ast.CallExpression, conversion sema.ResolvedEnumConversion, resultType TypeID) (builtValue, error) {
	if len(call.Arguments) != 1 {
		return builtValue{}, fb.unsupported("enum conversion arity", call.Token)
	}
	if conversion.Kind == sema.ResolvedEnumToInteger {
		if conversion.Fallible {
			if fb.owner.maxPackage < 20 {
				return builtValue{}, fb.unsupported("fallible enum to integer conversion "+conversion.EnumType.Name+" to "+conversion.IntegerType.Name+" (needs checked failure control flow)", call.Token)
			}
			return fb.buildCheckedEnumConversion(call, conversion)
		}
		if !conversion.Proof.Proven() {
			return builtValue{}, fb.unsupported("enum to integer conversion "+conversion.EnumType.Name+" to "+conversion.IntegerType.Name+" that is not proven exact (needs a checked conversion)", call.Token)
		}
	}
	if conversion.Kind == sema.ResolvedStringToEnum || conversion.Kind == sema.ResolvedEnumToString {
		return fb.buildStringEnumConversion(call, conversion, resultType)
	}
	if conversion.Fallible && conversion.Kind == sema.ResolvedIntegerToEnum {
		if fb.owner.maxPackage < 14 {
			return builtValue{}, fb.unsupported("checked integer to enum conversion "+conversion.EnumType.Name, call.Token)
		}
		return fb.buildCheckedIntegerToEnum(call, conversion, resultType)
	}
	operandType, err := fb.owner.internType(conversion.IntegerType)
	if conversion.Kind == sema.ResolvedEnumToInteger {
		operandType, err = fb.owner.internType(conversion.EnumType)
	}
	if err != nil {
		return builtValue{}, err
	}
	operand, err := fb.buildExpr(call.Arguments[0], operandType)
	if err != nil {
		return builtValue{}, err
	}
	kind := OpEnumFromInteger
	var proof *ConversionProof
	if conversion.Kind == sema.ResolvedEnumToInteger {
		kind = OpEnumToInteger
		proof = conversionProofOf(conversion.Proof)
	} else if operand, err = fb.openEnumCarrierValue(operand, conversion, location(call.Token)); err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: kind, Operands: []ValueID{operand.id}, ConversionProof: proof, Location: location(call.Token)}, resultType), nil
}

// openEnumCarrierValue brings an integer that Sema proved to fit an open enum
// to the integer the enum is stored in. A constant and a value that already has
// that type stay as they are.
//
// Rules:
//   - rules/platform/ffi.md — § 19
//   - rules/declarations/enums.md — § 12.2
func (fb *functionBuilder) openEnumCarrierValue(value builtValue, conversion sema.ResolvedEnumConversion, loc Location) (builtValue, error) {
	module := fb.owner.module
	enumType, err := fb.owner.internType(conversion.EnumType)
	if err != nil {
		return builtValue{}, err
	}
	definition, known := enumDefinition(module, enumType)
	if !known || !definition.Open() {
		return value, nil
	}
	carrier := enumCarrierType(module, definition)
	if value.typ == carrier {
		return value, nil
	}
	if operations := fb.current.Operations; len(operations) != 0 {
		last := operations[len(operations)-1]
		if last.Kind == OpConstInt && len(last.Results) == 1 && last.Results[0].ID == value.id {
			return value, nil
		}
	}
	proof := &ConversionProof{Basis: string(sema.IntegerConversionSourceDomain)}
	if source, ok := module.Types.Lookup(value.typ); ok && source.TargetSize {
		proof.PlanPointerWidthBits = module.PointerWidthBits
	}
	return fb.result(Operation{Kind: OpNumericConvertExact, Operands: []ValueID{value.id}, ConversionProof: proof, Location: loc}, carrier), nil
}
