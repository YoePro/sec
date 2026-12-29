package sema

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// UnnamedBitfield is a C bitfield written `_`. It has no field identity; it
// only takes part in the placement of the fields around it.
// Rules: rules/platform/ffi.md — § 20.
type UnnamedBitfield struct {
	// Before is the index of the named field that follows it.
	Before int
	Type   Type
	Width  uint16
}

// IsBitfield reports a field declared with a C bitfield width.
// Rules: rules/platform/ffi.md — § 20.
func (field StructField) IsBitfield() bool { return field.BitWidth != 0 }

// BitfieldInterval returns the values a named C bitfield holds; ok is false for
// a boolean bitfield and for every other field.
// Rules: rules/platform/ffi.md — § 20.
func (field StructField) BitfieldInterval() (minimum, maximum *big.Int, ok bool) {
	if !field.IsBitfield() || !isIntegerType(field.Type) {
		return nil, nil, false
	}
	one := big.NewInt(1)
	if field.Type.Kind == IntType {
		limit := new(big.Int).Lsh(one, uint(field.BitWidth-1))
		return new(big.Int).Neg(limit), new(big.Int).Sub(limit, one), true
	}
	return new(big.Int), new(big.Int).Sub(new(big.Int).Lsh(one, uint(field.BitWidth)), one), true
}

// EmptyByteArrayType is uint8[0], the stored form of a bitfield whose bytes
// belong to an earlier one.
// Rules: rules/platform/ffi.md — § 20.
func EmptyByteArrayType() Type {
	element := builtinType("uint8")
	return Type{Name: "uint8[0]", Kind: ArrayType, Element: &element, ArrayShape: ArrayShapeFixed, ArrayLengthDecimal: "0"}
}

// hasForeignBitfields reports a C struct or union with a bitfield of its own.
// Rules: rules/platform/ffi.md — § 20.
func hasForeignBitfields(typ Type) bool {
	for _, field := range typ.Fields {
		if field.IsBitfield() {
			return true
		}
	}
	return len(typ.UnnamedBitfields) != 0
}

// bitfieldRequirement marks the layout requirement of a C bitfield.
// Rules: rules/platform/ffi.md — § 20.
func bitfieldRequirement(field StructField) *layout.BitfieldRequirement {
	if !field.IsBitfield() {
		return nil
	}
	return &layout.BitfieldRequirement{Width: field.BitWidth}
}

// bitfieldBaseBits returns the width of a type that can carry a C bitfield.
// Rules: rules/platform/ffi.md — § 20.
func bitfieldBaseBits(typ Type) (uint16, bool) {
	switch {
	case typ.Kind == BoolType && isForeignCScalar(typ):
		return 1, true
	case !isIntegerType(typ) || typ.MinInteger == nil || typ.MaxInteger == nil || len(typ.Contracts) != 0 || hasUnitSemantics(typ):
		return 0, false
	}
	bits := typ.MaxInteger.BitLen()
	if typ.Kind == IntType {
		bits++
	}
	return uint16(bits), bits <= 64
}

// resolveBitfield evaluates the width written on one field of a struct or
// union declaration. A zero width is returned only for an unnamed bitfield.
// Rules: rules/platform/ffi.md — § 20; rules/foundations/grammar.md — § 35(5).
func (a *Analyzer) resolveBitfield(owner Type, field *ast.StructField, fieldType Type) (uint16, bool) {
	written, subject := field.Bitfield, "bitfield "+field.Name.Value+" of "+owner.Name
	report := func(token lexer.Token, help, format string, args ...any) (uint16, bool) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidForeignBitfield, help, "%s", fmt.Sprintf(format, args...))
		return 0, false
	}
	if owner.ForeignABI != "C" {
		return report(written.Token, "Declare the type as extern \"C\" if it describes C data, or use a register type for a Sec bit layout.",
			"bit[N] on field %s is a C bitfield width; %s is not declared extern \"C\"", field.Name.Value, owner.Name)
	}
	if len(field.LayoutModifiers) != 0 {
		modifier := field.LayoutModifiers[0]
		return report(modifier.Token, "Remove the modifier; the C ABI alone places a bitfield.",
			"%s cannot have the layout modifier %s", subject, modifier.Name)
	}
	bits, capable := bitfieldBaseBits(fieldType)
	if !capable {
		return report(field.Type.Token, "Use a C integer type such as c::uint, a fixed-width integer of at most 64 bits, or c::bool.",
			"%s has type %s, which cannot carry a C bitfield", subject, typeDisplayName(fieldType))
	}
	if written.Width == nil {
		return report(written.EndToken, "Write the number of bits, for example bit[3].", "%s has no width", subject)
	}
	value, constant := a.integerConstantValueUsing(written.Width, a.registerWidthConstants[a.currentModule])
	token := expressionToken(written.Width)
	switch {
	case !constant:
		return report(token, "Use an integer constant.", "the width of %s must be a compile-time integer", subject)
	case value.Sign() < 0:
		return report(token, "Use a width from 0.", "the width of %s is negative", subject)
	case value.Sign() == 0 && field.Name.Value != "_":
		return report(token, "Write _ instead of the name; a zero-width bitfield only affects the placement of the next one.",
			"%s has zero width; only an unnamed bitfield can", subject)
	case value.Cmp(big.NewInt(int64(bits))) > 0:
		return report(token, "Use a smaller width or a wider C base type.",
			"the width %s of %s is more than %s holds (%d)", value, subject, typeDisplayName(fieldType), bits)
	}
	return uint16(value.Uint64()), true
}

// validateForeignBitfieldLayout rejects a struct or union whose bitfields the
// selected C ABI model cannot place.
// Rules: rules/platform/ffi.md — §§ 20, 49; rules/platform/abi.md — § 20.
func (a *Analyzer) validateForeignBitfieldLayout(typ Type, token lexer.Token) {
	model := a.parameterCostModel()
	if model.resolver == nil || !hasForeignBitfields(typ) {
		return
	}
	resolved := model.resolver.Resolve(a.LayoutRequirementOf(typ))
	if resolved.Completeness != layout.LayoutUnsupported && resolved.Completeness != layout.LayoutInvalid {
		return
	}
	reason := "it has no rule for them"
	if len(resolved.Missing) != 0 {
		reason = resolved.Missing[0]
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidForeignBitfield,
		"Declare the storage as an integer or byte[N] field and extract the bits in a wrapper.",
		"the selected C ABI model cannot place the bitfields of %s: %s", typ.Name, reason)
}

// bitfieldMember returns the C bitfield that expr selects.
// Rules: rules/platform/ffi.md — § 20.
func (a *Analyzer) bitfieldMember(expr ast.Expression) (StructField, bool) {
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return StructField{}, false
	}
	owner, known := a.expressionTypes[member.Object]
	if !known {
		return StructField{}, false
	}
	owner = dereferenceType(owner)
	if owner.ForeignABI != "C" {
		return StructField{}, false
	}
	for _, field := range owner.Fields {
		if field.Name == member.Property.Value {
			return field, field.IsBitfield()
		}
	}
	return StructField{}, false
}

// rejectBitfieldAddress rejects a reference to or the address of a C bitfield.
// Rules: rules/platform/ffi.md — §§ 20, 53.
func (a *Analyzer) rejectBitfieldAddress(expr ast.Expression, token lexer.Token) bool {
	field, ok := a.bitfieldMember(expr)
	if !ok {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.ForeignBitfieldAccess,
		"Copy the value into a local, use the local, and assign the field again if it changed.",
		"C bitfield %s is not independently addressable", field.Name)
	return true
}

// checkBitfieldValue requires a value proven to fit a C bitfield. C would
// silently drop the high bits; Sec never does.
// Rules: rules/platform/ffi.md — § 20; rules/declarations/registers.md — § 12.
func (a *Analyzer) checkBitfieldValue(field StructField, value ast.Expression, valueType Type) bool {
	minimum, maximum, bounded := field.BitfieldInterval()
	if !bounded {
		return true
	}
	if low, high, known := a.bitfieldValueInterval(value, valueType); known && low.Cmp(minimum) >= 0 && high.Cmp(maximum) <= 0 {
		return true
	}
	token := expressionToken(value)
	if constant, ok := a.integerConstantValue(value); ok {
		a.addErrorAtTokenWithMetadata(token, diagnostics.ForeignBitfieldAccess, "Use a value from "+minimum.String()+" to "+maximum.String()+".",
			"value %s does not fit C bitfield %s (%s bit[%d], %s..%s)", constant, field.Name, typeDisplayName(field.Type), field.BitWidth, minimum, maximum)
		return false
	}
	help := "Prove the range first, for example with an if condition"
	if minimum.Sign() == 0 {
		help += fmt.Sprintf(", or keep only the low bits with %s(bit[%d](value))", typeDisplayName(field.Type), field.BitWidth)
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.ForeignBitfieldAccess, help+".",
		"cannot store %s in C bitfield %s (%s bit[%d]): the value is not proven to fit %s..%s",
		value.String(), field.Name, typeDisplayName(field.Type), field.BitWidth, minimum, maximum)
	return false
}

// checkBitfieldAssignment checks a write to a C bitfield. The result of a
// compound assignment has no proof, so it must be computed and fitted first.
// Rules: rules/platform/ffi.md — § 20; rules/declarations/registers.md — § 12.
func (a *Analyzer) checkBitfieldAssignment(stmt *ast.AssignmentStatement, valueType Type) bool {
	field, ok := a.bitfieldMember(stmt.Target)
	if !ok {
		return true
	}
	if _, _, bounded := field.BitfieldInterval(); bounded && stmt.Operator != "=" {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.ForeignBitfieldAccess,
			"Compute the new value, make sure that it fits, and assign it with =.",
			"compound assignment %s to C bitfield %s cannot prove that the result fits bit[%d]", stmt.Operator, field.Name, field.BitWidth)
		return false
	}
	return a.checkBitfieldValue(field, stmt.Value, valueType)
}

// bitfieldValueInterval is the proven interval of a value written to a C
// bitfield. An explicit integer conversion keeps the value it converts.
// Rules: rules/platform/ffi.md — §§ 7, 20; rules/types/types.md — § 25.
func (a *Analyzer) bitfieldValueInterval(value ast.Expression, valueType Type) (*big.Int, *big.Int, bool) {
	if call, ok := value.(*ast.CallExpression); ok && len(call.Arguments) == 1 {
		if conversion, converted := a.ResolvedIntegerConversionOf(call); converted {
			low, high, known := a.bitfieldValueInterval(call.Arguments[0], conversion.SourceType)
			if targetLow, targetHigh, bounded := scalarIntegerDomain(valueType); known && bounded {
				raiseMin(low, targetLow)
				lowerMax(high, targetHigh)
			}
			return low, high, known
		}
	}
	return a.scalarValueInterval(value, valueType)
}
