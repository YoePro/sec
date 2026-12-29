package sema

import (
	"slices"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// declaresIncompleteType reports a C struct declared without a body.
// Rules: rules/platform/ffi.md — § 17.
func declaresIncompleteType(stmt *ast.TypeDeclStatement) bool {
	return stmt != nil && stmt.StructType != nil && stmt.StructType.Bodyless
}

// reportIncompleteForeignType rejects a use that needs the size of a C struct
// declared without a body.
// Rules: rules/platform/ffi.md — §§ 17, 47, 53.
func (a *Analyzer) reportIncompleteForeignType(token lexer.Token, typ Type, problem string) {
	name := typeDisplayName(typ)
	a.addErrorAtTokenWithMetadata(token, diagnostics.IncompleteForeignType,
		"Use RawPtr["+name+"], or ref or ref mut in a parameter, or declare the struct with its fields.",
		"incomplete C struct %s %s", name, problem)
}

// rejectIncompleteSizeOf rejects SizeOf of an incomplete C struct.
// Rules: rules/platform/ffi.md — § 17.
func (a *Analyzer) rejectIncompleteSizeOf(expr *ast.MemberExpression, typ Type) bool {
	if !typ.ForeignIncomplete || expr.Property == nil || expr.Property.Value != "SizeOf" {
		return false
	}
	a.reportIncompleteForeignType(expr.Property.Token, typ, "has no SizeOf")
	return true
}

// rejectIncompleteTypeArguments rejects a call that infers an incomplete C
// struct for a type parameter; one written out is rejected as a type.
// Rules: rules/platform/ffi.md — § 17.
func (a *Analyzer) rejectIncompleteTypeArguments(function Function, call lexer.Token) {
	names := make([]string, 0, len(function.GenericSubstitution))
	for name, typ := range function.GenericSubstitution {
		if typ.ForeignIncomplete {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		a.reportIncompleteForeignType(call, function.GenericSubstitution[name], "cannot be the type argument "+name+" of "+function.Name)
	}
}

// validateForeignStructs checks every extern "C" struct once all types and
// layout modifiers are known: each field has a C representation, and written
// modifiers describe a placement the C declaration really has.
// Rules: rules/platform/ffi.md — §§ 14–17, 21, 23, 49.
func (a *Analyzer) validateForeignStructs(program *ast.Program) {
	if program == nil {
		return
	}
	a.withProgramModules(program, func(statement ast.Statement) {
		declaration, ok := statement.(*ast.TypeDeclStatement)
		if !ok || declaration.ForeignABI == "" || declaration.Name == nil || declaration.StructType == nil ||
			a.invalidTypeDeclaration(declaration.Name.Token) {
			return
		}
		typ, known := a.types[declaration.Name.Value]
		if !known || typ.Kind != StructType {
			return
		}
		body := declaration.StructType
		if body.Bodyless {
			for _, modifier := range body.LayoutModifiers {
				a.addErrorAtTokenWithMetadata(modifier.Token, diagnostics.StructLayoutModifierInvalidPlacement,
					"Remove the modifier, or declare the struct with its fields.",
					"incomplete C struct %s has no layout that %s could change", typ.Name, modifier.Name)
			}
			return
		}
		if len(body.Fields) != 0 && len(typ.UnnamedBitfields) == len(body.Fields) {
			a.addErrorAtTokenWithMetadata(declaration.Name.Token, diagnostics.IllegalForeignType,
				"Name the bitfield that holds data, or declare the storage as byte[N].",
				"C type %s has only unnamed bitfields; C gives such a type no meaning", typ.Name)
			return
		}
		if len(body.Fields) == 0 {
			a.addErrorAtTokenWithMetadata(declaration.Name.Token, diagnostics.IllegalForeignType,
				"Leave out the braces if the C struct is incomplete: extern \"C\" type "+typ.Name+" struct.",
				"C struct %s has no fields; a complete C struct has at least one", typ.Name)
			return
		}
		start := len(a.errors)
		for _, field := range body.Fields {
			if field == nil || field.Name == nil || field.Type == nil || field.Bitfield != nil {
				continue // resolveBitfield has checked the base type.
			}
			fieldType, found := lookupStructField(typ, field.Name.Value)
			if !found {
				continue
			}
			if verdict := a.foreignTypeLegality(fieldType, foreignStoredField); !verdict.legal {
				a.addErrorAtTokenWithMetadata(field.Type.Token, diagnostics.IllegalForeignType, verdict.help,
					"field %s of C struct %s has type %s, which has no C representation there: %s",
					field.Name.Value, typ.Name, typeDisplayName(fieldType), verdict.reason)
			}
		}
		if len(a.errors) == start {
			a.validateForeignBitfieldLayout(typ, declaration.Name.Token)
		}
		if len(a.errors) == start {
			a.validateForeignStructPlacement(typ, body)
		}
	})
}

// validateForeignStructPlacement compares written modifiers with the placement
// C gives the same fields. pack and minAlign have C counterparts; an exact
// offset has none, so it must be where C puts the field anyway, and a packed C
// struct does not keep the alignment a nested type asks for.
// Rules: rules/platform/ffi.md — § 23; rules/declarations/struct.md — § 15A;
// MD-019 correction §§ 6(4), 7(4), 10(4).
func (a *Analyzer) validateForeignStructPlacement(typ Type, body *ast.StructType) {
	facts, written := a.StructLayoutModifiersOf(typ)
	model := a.parameterCostModel()
	if !written || model.resolver == nil {
		return
	}
	requirement := a.LayoutRequirementOf(typ)
	if requirement.Kind != layout.LayoutStruct || len(requirement.Fields) != len(typ.Fields) {
		return
	}
	inC := requirement
	inC.Fields = append([]layout.FieldRequirement(nil), requirement.Fields...)
	for index := range inC.Fields {
		inC.Fields[index].ByteOffset = nil
	}
	placed := model.resolver.Resolve(inC)
	if !placed.Complete() {
		return
	}
	for index, field := range typ.Fields {
		own := facts.Fields[field.Name]
		child, ok := model.resolver.Layout(placed.Fields[index].Layout)
		if ok && facts.Pack != nil && child.ExplicitMinAlign != nil && child.ExplicitMinAlign.Cmp(facts.Pack) > 0 &&
			(own.MinAlign == nil || own.MinAlign.Cmp(child.ExplicitMinAlign) < 0) {
			a.reportLayoutError(field.Token, diagnostics.StructLayoutModifierConflict,
				"Write minAlign("+child.ExplicitMinAlign.String()+") on the field if the C declaration aligns it, or remove pack.",
				"field %s of C struct %s needs %s-byte alignment for its type, which pack(%s) does not keep in C",
				field.Name, typ.Name, child.ExplicitMinAlign, facts.Pack)
			continue
		}
		if own.ByteOffset == nil {
			continue
		}
		if actual := placed.Fields[index].Offset; actual != nil && actual.Cmp(own.ByteOffset) != 0 {
			a.reportLayoutError(own.ByteOffsetToken, diagnostics.StructLayoutModifierConflict,
				"Declare the padding of the C struct as a field, or correct the offset.",
				"byteOffset(%s) of field %s is not where C places it in %s; the selected C ABI uses offset %s",
				own.ByteOffset, field.Name, typ.Name, actual)
		}
	}
}
