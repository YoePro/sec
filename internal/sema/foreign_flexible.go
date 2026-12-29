package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// flexibleMember returns the C flexible-array member of a struct type.
// Rules: rules/platform/ffi.md — § 22.
func flexibleMember(typ Type) (StructField, bool) {
	if len(typ.Fields) == 0 || !typ.Fields[len(typ.Fields)-1].ForeignFlexible {
		return StructField{}, false
	}
	return typ.Fields[len(typ.Fields)-1], true
}

// TypeText writes the declared type of a field: a C flexible-array member is
// c::flex[T], although its stored form is an array of no elements.
// Rules: rules/platform/ffi.md — § 22.
func (field StructField) TypeText() string {
	if field.ForeignFlexible && field.Type.Element != nil {
		return "c::flex[" + typeDisplayName(*field.Type.Element) + "]"
	}
	return typeDisplayName(field.Type)
}

// reportFlexiblePosition rejects c::flex[T] outside a struct field.
// Rules: rules/platform/ffi.md — §§ 22, 45, 53.
func (a *Analyzer) reportFlexiblePosition(token lexer.Token) (Type, bool) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidFlexibleArray,
		"Use RawPtr[T] for an address of elements whose number is known elsewhere.",
		"c::flex[T] describes only the final field of an extern \"C\" struct")
	return Type{Kind: InvalidType}, false
}

// resolveFlexibleField resolves a field declared c::flex[T]. The stored form is
// an array of no elements: it takes no size, but aligns the struct for T, which
// is where C starts the elements.
// Rules: rules/platform/ffi.md — § 22; rules/declarations/struct.md — § 15.
func (a *Analyzer) resolveFlexibleField(owner Type, field *ast.StructField, last bool) (Type, bool) {
	token := field.Type.Token
	report := func(help, format string, args ...any) (Type, bool) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidFlexibleArray, help, format, args...)
		return Type{Kind: InvalidType}, false
	}
	const position = "flexible-array member %s must be the final field of an extern \"C\" struct"
	switch {
	case owner.ForeignABI != "C":
		return report("Declare the type as extern \"C\" if it describes C data, or use T[] for elements that Sec owns.",
			position+"; %s is not declared extern \"C\"", field.Name.Value, owner.Name)
	case owner.ForeignUnion:
		return report("Put the elements in a struct.", position+"; %s is a C union", field.Name.Value, owner.Name)
	case !last:
		return report("Move the field last, as in the C declaration.", position, field.Name.Value)
	case len(owner.Fields) == 0:
		return report("Declare the fields that precede the elements in C.",
			"flexible-array member %s is the only field of %s; C requires a named field before it", field.Name.Value, owner.Name)
	case len(field.Type.TypeArgs) != 1:
		return Type{Kind: InvalidType}, false
	}
	element, ok := a.resolveType(field.Type.TypeArgs[0])
	if !ok {
		return Type{Kind: InvalidType}, false
	}
	token = field.Type.TypeArgs[0].Token
	if verdict := a.foreignTypeLegality(element, foreignStoredField); !verdict.legal {
		return report(verdict.help, "flexible-array member %s of %s has elements of type %s, which have no C representation there: %s",
			field.Name.Value, owner.Name, typeDisplayName(element), verdict.reason)
	}
	return NewFixedArrayType(element, new(big.Int)), true
}

// checkFlexibleMemberUse allows only the address of a C flexible-array member,
// and only behind a reference: a value of the struct holds no elements.
// Rules: rules/platform/ffi.md — §§ 22, 53; rules/memory/raw_pointers.md — § 17.
func (a *Analyzer) checkFlexibleMemberUse(expr *ast.MemberExpression) bool {
	name := expr.Property.Value
	if a.flexibleAddress != expr {
		a.addErrorAtTokenWithMetadata(expr.Property.Token, diagnostics.FlexibleArrayAccess,
			"Take the address with "+name+".Ptr in an unsafe block, and use the element count that the C protocol gives.",
			"flexible-array member %s has no known number of elements, so it has no value", name)
		return false
	}
	for object := expr.Object; ; {
		if a.expressionTypes[object].Kind == ReferenceType {
			return true
		}
		member, ok := object.(*ast.MemberExpression)
		if !ok {
			if root, named := object.(*ast.Identifier); named && root.Value == "self" {
				return true
			}
			a.addErrorAtTokenWithMetadata(expr.Property.Token, diagnostics.FlexibleArrayAccess,
				"Read the struct through a reference to the C allocation, for example pointer.AsRef.",
				"%s is a value, which holds none of the elements of flexible-array member %s", object.String(), name)
			return false
		}
		object = member.Object
	}
}

// rejectFlexibleLiteralField rejects a written flexible-array member in a
// struct literal: the value holds only the fields before it.
// Rules: rules/platform/ffi.md — §§ 16, 22.
func (a *Analyzer) rejectFlexibleLiteralField(typ Type, field *ast.StructLiteralField) bool {
	member, ok := flexibleMember(typ)
	if !ok || member.Name != field.Name.Value {
		return false
	}
	a.addErrorAtTokenWithMetadata(field.Name.Token, diagnostics.FlexibleArrayAccess,
		"Leave the field out, and write the elements through "+member.Name+".Ptr of the C allocation.",
		"a value of %s holds no elements of flexible-array member %s", typeDisplayName(typ), member.Name)
	return true
}

// selectsFlexibleMember reports an expression that names a C flexible-array
// member, whose number of elements is not known.
// Rules: rules/platform/ffi.md — § 22; rules/memory/raw_pointers.md — § 14(10).
func (a *Analyzer) selectsFlexibleMember(expr ast.Expression) bool {
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return false
	}
	field, flexible := flexibleMember(dereferenceType(a.expressionTypes[member.Object]))
	return flexible && field.Name == member.Property.Value
}
