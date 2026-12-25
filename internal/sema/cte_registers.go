package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema/membership"
)

// registerConstant is a detached register value during evaluation: its type
// and its N bits as an unsigned integer. It carries no byte order, which
// matters only when the value is stored.
// Rules: rules/declarations/registers.md — §§ 7-8, 12.3.
func registerConstant(register Type, bits *big.Int) DefaultConstant {
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(register.RegisterWidth)), big.NewInt(1))
	return DefaultConstant{Kind: RegisterType, register: &register, Integer: new(big.Int).And(bits, mask)}
}

// registerConversion executes `T(x)` and `IntegerType(r)`. Building a register
// takes the low N bits of a value whose bit pattern fits; reading one extends
// the bits by the integer's own signedness.
// Rules: rules/declarations/registers.md — § 12.3.
func (x *cteExecutor) registerConversion(target Type, value DefaultConstant, at lexer.Token) (converted DefaultConstant, ok, handled bool) {
	if target.Kind == RegisterType {
		if value.register != nil && sameConcreteType(*value.register, target) {
			return value, true, true
		}
		if value.Integer == nil || value.register != nil {
			return DefaultConstant{}, false, false
		}
		if !registerBitPatternFits(value.Integer, target.RegisterWidth) {
			x.fail(cteSemanticOperationFailed, at, "the bit pattern of %s needs more than the %d bits of %s", value.Integer.String(), target.RegisterWidth, typeDisplayName(target))
			return DefaultConstant{}, false, true
		}
		return registerConstant(target, value.Integer), true, true
	}
	if value.register == nil || target.Kind != IntType && target.Kind != UintType {
		return DefaultConstant{}, false, false
	}
	bits := registerConversionConstant(ResolvedRegisterConversion{Kind: RegisterToBits, Register: *value.register, Signed: target.Kind == IntType}, value.Integer)
	converted, ok = x.inDomain(DefaultConstant{Kind: target.Kind, Integer: bits, Lexeme: bits.String()}, target, at, "conversion out of range")
	return converted, ok, true
}

// registerConversionConstant is the value of a register conversion of a known
// integer: the N bits themselves, or those bits read as a signed integer.
// Rules: rules/declarations/registers.md — § 12.3.
func registerConversionConstant(conversion ResolvedRegisterConversion, value *big.Int) *big.Int {
	width := uint(conversion.Register.RegisterWidth)
	modulus := new(big.Int).Lsh(big.NewInt(1), width)
	bits := new(big.Int).Mod(value, modulus)
	if conversion.Kind == RegisterToBits && conversion.Signed && width > 0 && bits.Bit(int(width-1)) == 1 {
		bits.Sub(bits, modulus)
	}
	return bits
}

// convertedRegisterConstant applies a register conversion to the known value of
// its operand; every other conversion keeps the value. It uses the types the
// call and its operand name, so it also serves a binding whose initializer is
// read before the conversion itself is resolved. A type whose declaration has
// not been analyzed yet gives no value.
// Rules: rules/declarations/registers.md — § 12.3.
func (a *Analyzer) convertedRegisterConstant(call *ast.CallExpression, value *big.Int) (*big.Int, bool) {
	target := a.types[a.resolveTypeName(callExpressionName(call))]
	if target.Kind == "" || target.Kind == InvalidType || target.Kind == RegisterType && target.RegisterWidth == 0 {
		return nil, false
	}
	if target.Kind == RegisterType {
		return registerConversionConstant(ResolvedRegisterConversion{Kind: RegisterFromBits, Register: target}, value), true
	}
	operand := call.Arguments[0]
	source := a.expressionTypes[operand]
	switch operand := operand.(type) {
	case *ast.CallExpression:
		if a.isExplicitConversionExpression(operand) {
			source = a.types[a.resolveTypeName(callExpressionName(operand))]
			if source.Kind == "" || source.Kind == InvalidType {
				return nil, false
			}
		}
	case *ast.Identifier:
		if symbol, exists := a.symbols.lookup(operand.Value); exists {
			source = symbol.Type
		}
	}
	if source.Kind != RegisterType {
		return value, true
	}
	return registerConversionConstant(ResolvedRegisterConversion{Kind: RegisterToBits, Register: source, Signed: target.Kind == IntType}, value), true
}

// registerFieldValue reads one field of a register value with the field's
// declared type.
// Rules: rules/declarations/registers.md — §§ 5-7.
func (x *cteExecutor) registerFieldValue(object DefaultConstant, name string, at lexer.Token) (DefaultConstant, bool) {
	field, found := lookupRegisterFieldInfo(*object.register, name)
	if !found {
		x.fail(cteImplementationGap, at, "field %s is not part of the evaluated %s value", name, typeDisplayName(*object.register))
		return DefaultConstant{}, false
	}
	bits := new(big.Int).Rsh(object.Integer, uint(field.BitOffset))
	bits.And(bits, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(field.Width)), big.NewInt(1)))
	switch field.Type.Kind {
	case BoolType:
		return DefaultConstant{Kind: BoolType, Bool: bits.Sign() != 0}, true
	case RegisterType:
		return registerConstant(field.Type, bits), true
	case EnumType:
		for _, member := range field.Type.EnumValues {
			declared, known := field.Type.EnumConsts[member]
			if !known || declared.Value == nil || declared.Value.Cmp(bits) != 0 {
				continue
			}
			if key, keyed := enumValueClassKey(declared); keyed {
				owner := nominalConstantOwner(field.Type)
				return DefaultConstant{Kind: EnumType, Lexeme: owner + "." + member, String: member,
					Nominal: membership.Value{Owner: owner, Member: member, Key: key, Type: typeDisplayName(field.Type), TypeName: field.Type.Name}}, true
			}
		}
		x.fail(cteImplementationGap, at, "the undeclared encoding %s of %s is not represented by the compile-time evaluator yet", bits.String(), typeDisplayName(field.Type))
		return DefaultConstant{}, false
	case IntType, UintType:
		return DefaultConstant{Kind: field.Type.Kind, Integer: bits, Lexeme: bits.String()}, true
	}
	x.fail(cteImplementationGap, at, "register field %s of type %s is not executed by the compile-time evaluator yet", name, typeDisplayName(field.Type))
	return DefaultConstant{}, false
}

// withRegisterField replaces one field, or a field of a nested register, and
// keeps every other bit.
// Rules: rules/declarations/registers.md — §§ 7, 12.3.
func (x *cteExecutor) withRegisterField(object DefaultConstant, path []string, value DefaultConstant, at lexer.Token) (DefaultConstant, bool) {
	field, found := lookupRegisterFieldInfo(*object.register, path[0])
	if !found {
		x.fail(cteImplementationGap, at, "field %s is not part of the evaluated %s value", path[0], typeDisplayName(*object.register))
		return DefaultConstant{}, false
	}
	if len(path) > 1 {
		nested, ok := x.registerFieldValue(object, path[0], at)
		if !ok || nested.register == nil {
			return DefaultConstant{}, false
		}
		if value, ok = x.withRegisterField(nested, path[1:], value, at); !ok {
			return DefaultConstant{}, false
		}
	}
	bits := value.Integer
	switch {
	case value.Kind == BoolType:
		bits = big.NewInt(0)
		if value.Bool {
			bits = big.NewInt(1)
		}
	case value.Nominal.Member != "" && field.Type.Kind == EnumType:
		bits = field.Type.EnumConsts[value.Nominal.Member].Value
	}
	if bits == nil || bits.Sign() < 0 || bits.BitLen() > int(field.Width) {
		x.fail(cteImplementationGap, at, "assignment to register field %s is not executed by the compile-time evaluator yet", path[0])
		return DefaultConstant{}, false
	}
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(field.Width)), big.NewInt(1))
	kept := new(big.Int).AndNot(object.Integer, mask.Lsh(mask, uint(field.BitOffset)))
	return registerConstant(*object.register, kept.Or(kept, new(big.Int).Lsh(bits, uint(field.BitOffset)))), true
}
