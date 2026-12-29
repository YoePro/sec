package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// StructLayoutModifiers are the validated MD-019 layout modifiers of one
// struct declaration. A nil value is an absent modifier. Source tokens stay
// attached so later layout resolution and IR can attribute each requirement.
//
// Rules:
//   - rules/declarations/struct.md — § 15A
//   - rules/compiler/semantic_ir.md — § 104(5)
type StructLayoutModifiers struct {
	Pack          *big.Int
	PackToken     lexer.Token
	MinAlign      *big.Int
	MinAlignToken lexer.Token
	Fields        map[string]FieldLayoutModifiers
}

// FieldLayoutModifiers are the validated modifiers of one stored field.
type FieldLayoutModifiers struct {
	MinAlign        *big.Int
	MinAlignToken   lexer.Token
	ByteOffset      *big.Int
	ByteOffsetToken lexer.Token
}

// StructLayoutModifiersOf returns the validated layout modifiers written on
// the declaration of typ. Generic instances share their declaration's unless
// a modifier depends on a generic parameter: a concrete specialization then
// has its own evaluated modifiers, and the unspecialized template reports
// none (its layout is not known before specialization).
//
// Rules:
//   - rules/declarations/struct.md — § 15A
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
func (a *Analyzer) StructLayoutModifiersOf(typ Type) (StructLayoutModifiers, bool) {
	if a == nil || a.structLayoutModifiers == nil {
		return StructLayoutModifiers{}, false
	}
	typ = dereferenceType(typ)
	if _, dependent := a.genericStructLayouts[typeDeclarationIdentity(typ)]; dependent {
		if len(typ.TypeArgs) == 0 || typeMentionsGenericParameter(typ) {
			return StructLayoutModifiers{}, false
		}
		return a.specializedStructLayout(typ, nil)
	}
	modifiers, ok := a.structLayoutModifiers[typeDeclarationIdentity(typ)]
	return modifiers, ok
}

// StructLayoutModifierFact is the tooling view of one validated modifier:
// its canonical spelling, the declaration it constrains and its meaning.
// Rules: rules/declarations/struct.md — § 15A; rules/tooling/lsp.md (hover).
type StructLayoutModifierFact struct {
	Spelling string
	Owner    string
	Meaning  string
	// Specializations lists "Type[Args]: value" for a modifier whose
	// argument depends on a generic parameter (empty otherwise).
	Specializations []string
}

// StructLayoutModifierAt returns the fact for a modifier name token.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) StructLayoutModifierAt(file string, line, column int) (StructLayoutModifierFact, bool) {
	if a == nil {
		return StructLayoutModifierFact{}, false
	}
	fact, ok := a.layoutModifierFacts[sourceTokenKey{File: file, Line: line, Column: column}]
	return fact, ok
}

// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) recordLayoutModifierFact(modifier *ast.LayoutModifier, value *big.Int, owner string) {
	text := ""
	if value != nil {
		text = value.String()
	} else if modifier.Argument != nil {
		text = trimEnclosingParentheses(modifier.Argument.String())
	}
	spelling := modifier.Name + "(" + text + ")"
	meaning := ""
	switch modifier.Name {
	case layoutModifierPack:
		meaning = "caps the ordinary alignment used to place each field at " + text + " byte(s); explicit minAlign still applies, and fields placed below their natural alignment cannot be borrowed"
	case layoutModifierMinAlign:
		meaning = "requires at least " + text + "-byte alignment; the physical alignment may be larger"
	case layoutModifierByteOffset:
		meaning = "places the field exactly " + text + " byte(s) from the start of the object"
	}
	if value == nil {
		meaning += "; the argument depends on a generic parameter and is evaluated for each concrete specialization"
	}
	if a.layoutModifierFacts == nil {
		a.layoutModifierFacts = map[sourceTokenKey]StructLayoutModifierFact{}
	}
	a.layoutModifierFacts[sourceTokenKey{File: modifier.Token.File, Line: modifier.Token.Line, Column: modifier.Token.Column}] = StructLayoutModifierFact{
		Spelling: spelling, Owner: owner, Meaning: meaning,
	}
}

const (
	layoutModifierPack       = "pack"
	layoutModifierMinAlign   = "minAlign"
	layoutModifierByteOffset = "byteOffset"
)

// validateStructLayoutModifiers validates every written layout modifier of
// top-level and impl-nested struct declarations after their field types are
// resolved, and records the accepted facts.
//
// Rules:
//   - rules/foundations/grammar.md — § 19(1)
//   - rules/declarations/struct.md — § 15A(1)-(5)
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
func (a *Analyzer) validateStructLayoutModifiers(program *ast.Program) {
	if program == nil {
		return
	}
	a.withProgramModules(program, func(statement ast.Statement) {
		switch statement := statement.(type) {
		case *ast.TypeDeclStatement:
			if statement.Name != nil {
				a.validateStructDeclarationLayout(statement.Name.Value, statement)
			}
		case *ast.ImplStatement:
			if statement.Target == nil {
				return
			}
			for _, member := range statement.Members {
				if nested, ok := member.(*ast.TypeDeclStatement); ok && nested.Name != nil {
					a.validateStructDeclarationLayout(statement.Target.Name+"."+nested.Name.Value, nested)
				}
			}
		}
	})
	a.finishLayoutSpecializations()
}

// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) validateStructDeclarationLayout(name string, declaration *ast.TypeDeclStatement) {
	structType := declaration.StructType
	if structType == nil || declaration.Name == nil || a.invalidTypeDeclaration(declaration.Name.Token) {
		return
	}
	written := len(structType.LayoutModifiers) > 0
	for _, field := range structType.Fields {
		if field != nil && len(field.LayoutModifiers) > 0 {
			written = true
		}
	}
	if !written {
		return
	}
	typ, ok := a.types[name]
	if !ok || typ.Kind != StructType {
		return
	}
	generic := genericParameterNameValues(declaration.GenericParameters)
	facts := StructLayoutModifiers{Fields: map[string]FieldLayoutModifiers{}}
	var dependent []dependentLayoutModifier
	seen := map[string]lexer.Token{}
	for _, modifier := range structType.LayoutModifiers {
		if !a.acceptLayoutModifier(modifier, seen, "a struct type", layoutModifierPack, layoutModifierMinAlign) {
			continue
		}
		if a.deferredLayoutModifier(modifier, generic, "struct "+name) {
			dependent = append(dependent, dependentLayoutModifier{Modifier: modifier})
			continue
		}
		value, valid := a.layoutModifierArgument(modifier, nil)
		if !valid {
			continue
		}
		a.recordLayoutModifierFact(modifier, value, "struct "+name)
		switch modifier.Name {
		case layoutModifierPack:
			facts.Pack, facts.PackToken = value, modifier.Token
		case layoutModifierMinAlign:
			facts.MinAlign, facts.MinAlignToken = value, modifier.Token
		}
	}
	for _, field := range structType.Fields {
		if field == nil || field.Name == nil || len(field.LayoutModifiers) == 0 {
			continue
		}
		fieldFacts := FieldLayoutModifiers{}
		seenField := map[string]lexer.Token{}
		for _, modifier := range field.LayoutModifiers {
			if !a.acceptLayoutModifier(modifier, seenField, "a struct field", layoutModifierMinAlign, layoutModifierByteOffset) {
				continue
			}
			if a.deferredLayoutModifier(modifier, generic, "field "+name+"."+field.Name.Value) {
				dependent = append(dependent, dependentLayoutModifier{Modifier: modifier, Field: field.Name.Value})
				continue
			}
			value, valid := a.layoutModifierArgument(modifier, nil)
			if !valid {
				continue
			}
			a.recordLayoutModifierFact(modifier, value, "field "+name+"."+field.Name.Value)
			switch modifier.Name {
			case layoutModifierMinAlign:
				fieldFacts.MinAlign, fieldFacts.MinAlignToken = value, modifier.Token
			case layoutModifierByteOffset:
				fieldFacts.ByteOffset, fieldFacts.ByteOffsetToken = value, modifier.Token
			}
		}
		if fieldFacts.MinAlign != nil || fieldFacts.ByteOffset != nil {
			facts.Fields[field.Name.Value] = fieldFacts
		}
	}
	if a.structLayoutModifiers == nil {
		a.structLayoutModifiers = map[string]StructLayoutModifiers{}
	}
	a.structLayoutModifiers[typeDeclarationIdentity(typ)] = facts
	start := len(a.errors)
	a.validateStructFieldPlacements(typ, structType, facts)
	if len(dependent) > 0 {
		if a.genericStructLayouts == nil {
			a.genericStructLayouts = map[string]genericStructLayout{}
		}
		a.genericStructLayouts[typeDeclarationIdentity(typ)] = genericStructLayout{
			Name: name, Declaration: declaration, Base: facts, Dependent: dependent,
			PlacementInvalid: len(a.errors) > start,
		}
	}
}

// deferredLayoutModifier reports whether a modifier argument names a
// generic parameter of its struct; such an argument is evaluated per
// concrete specialization and CompilationPlan (§ 4(6)), never for the
// template.
func (a *Analyzer) deferredLayoutModifier(modifier *ast.LayoutModifier, generic []string, owner string) bool {
	if modifier.Argument == nil || len(generic) == 0 || !expressionMentionsIdentifier(modifier.Argument, generic) {
		return false
	}
	a.recordLayoutModifierFact(modifier, nil, owner)
	return true
}

// acceptLayoutModifier checks the modifier name against its attachment and
// rejects a repeated kind on one declaration.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) acceptLayoutModifier(modifier *ast.LayoutModifier, seen map[string]lexer.Token, owner string, allowed ...string) bool {
	if modifier == nil {
		return false
	}
	known := modifier.Name == layoutModifierPack || modifier.Name == layoutModifierMinAlign || modifier.Name == layoutModifierByteOffset
	permitted := false
	for _, name := range allowed {
		if modifier.Name == name {
			permitted = true
		}
	}
	switch {
	case !known:
		a.addErrorAtTokenWithMetadata(modifier.Token, diagnostics.StructLayoutModifierInvalidPlacement,
			"After `struct` only pack(N) and minAlign(N) are allowed; after a field type only minAlign(N) and byteOffset(N).",
			"unknown struct layout modifier %q on %s", modifier.Name, owner)
		return false
	case !permitted:
		help := "pack(N) is type-level only: write it after `struct`."
		if modifier.Name == layoutModifierByteOffset {
			help = "byteOffset(N) places one stored field: write it after the field type."
		}
		a.addErrorAtTokenWithMetadata(modifier.Token, diagnostics.StructLayoutModifierInvalidPlacement, help,
			"layout modifier %s is not allowed on %s", modifier.Name, owner)
		return false
	}
	if previous, repeated := seen[modifier.Name]; repeated {
		a.addErrorAtTokenWithMetadata(modifier.Token, diagnostics.StructLayoutModifierInvalidPlacement,
			"A layout modifier kind occurs at most once on one declaration; remove the repetition.",
			"layout modifier %s is repeated on %s (first at %d:%d)", modifier.Name, owner, previous.Line, previous.Column)
		return false
	}
	seen[modifier.Name] = modifier.Token
	return true
}

// layoutModifierArgument evaluates the compile-time required integer
// argument: a positive power of two for pack/minAlign, nonnegative for
// byteOffset.
//
// Rules:
//   - rules/declarations/struct.md — § 15A(2), (3), (5)
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
func (a *Analyzer) layoutModifierArgument(modifier *ast.LayoutModifier, substitution map[string]Type) (*big.Int, bool) {
	invalid := func(token lexer.Token, format string, args ...any) (*big.Int, bool) {
		help := "pack(N) and minAlign(N) take a compile-time positive power of two; byteOffset(N) a compile-time nonnegative integer."
		a.reportLayoutError(token, diagnostics.StructLayoutModifierInvalidArgument, help, format, args...)
		return nil, false
	}
	if modifier.Argument == nil {
		return invalid(modifier.Token, "layout modifier %s requires an argument", modifier.Name)
	}
	token := expressionToken(modifier.Argument)
	var value *big.Int
	var outcome compileTimeOutcome
	if substitution != nil || expressionMentionsSizeOf(modifier.Argument) {
		// Type-form SizeOf reads the active plan's layout of the named (or,
		// for a specialization, substituted) type.
		var constant DefaultConstant
		constant, outcome = a.semanticCompileTimeConstantResolving(modifier.Argument, map[string]bool{}, Type{}, nil, a.layoutSizeOfResolver(substitution))
		if outcome == compileTimeEvaluated {
			if constant.Integer == nil {
				outcome = compileTimeNotConstant
			} else {
				value = new(big.Int).Set(constant.Integer)
			}
		}
	} else {
		value, outcome = a.semanticCompileTimeInteger(modifier.Argument)
	}
	if outcome == compileTimeAlreadyInvalid {
		return nil, false
	}
	if outcome != compileTimeEvaluated || value == nil {
		return invalid(token, "layout modifier %s argument %s is not a compile-time integer", modifier.Name, modifier.Argument.String())
	}
	if modifier.Name == layoutModifierByteOffset {
		if value.Sign() < 0 {
			return invalid(token, "byteOffset(%s) is negative", value.String())
		}
		return value, true
	}
	if value.Sign() <= 0 || new(big.Int).And(value, new(big.Int).Sub(value, big.NewInt(1))).Sign() != 0 {
		return invalid(token, "%s(%s) is not a positive power of two", modifier.Name, value.String())
	}
	return value, true
}

// expressionMentionsIdentifier reports whether expr names one of names.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func expressionMentionsIdentifier(expr ast.Expression, names []string) bool {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if expr == nil {
			return false
		}
		for _, name := range names {
			if expr.Value == name {
				return true
			}
		}
	case *ast.MemberExpression:
		return expressionMentionsIdentifier(expr.Object, names)
	case *ast.InfixExpression:
		return expressionMentionsIdentifier(expr.Left, names) || expressionMentionsIdentifier(expr.Right, names)
	case *ast.PrefixExpression:
		return expressionMentionsIdentifier(expr.Right, names)
	case *ast.CallExpression:
		if expressionMentionsIdentifier(expr.Callee, names) {
			return true
		}
		for _, argument := range expr.Arguments {
			if expressionMentionsIdentifier(argument, names) {
				return true
			}
		}
	}
	return false
}

// validateStructFieldPlacements rejects explicit offsets that violate the
// field's effective alignment, reorder fields or overlap an earlier stored
// field whose extent is known.
//
// Rules:
//   - rules/declarations/struct.md — § 15A(4)-(5)
//   - rules/memory/layout.md — §§ 28(6), 29(5), 47.3(4)
func (a *Analyzer) validateStructFieldPlacements(typ Type, structType *ast.StructType, facts StructLayoutModifiers) {
	if hasForeignBitfields(typ) {
		return // The C ABI places these fields; ffi.md § 23 compares the offsets.
	}
	// lowestNext is the smallest offset a later explicit field may take:
	// the end of the furthest field whose extent is known, or the start of
	// an explicitly placed field of unknown size.
	lowestNext := new(big.Int)
	lowestKnown := true
	for _, astField := range structType.Fields {
		if astField == nil || astField.Name == nil {
			continue
		}
		fieldType, ok := lookupStructField(typ, astField.Name.Value)
		if !ok {
			lowestKnown = false
			continue
		}
		fieldFacts := facts.Fields[astField.Name.Value]
		offset := fieldFacts.ByteOffset
		if offset != nil {
			alignment, known := a.effectiveFieldAlignment(typ, astField.Name.Value, fieldType, facts, map[string]bool{})
			switch {
			case known && new(big.Int).Rem(offset, alignment).Sign() != 0:
				a.reportLayoutError(fieldFacts.ByteOffsetToken, diagnostics.StructLayoutModifierConflict,
					"byteOffset must be a multiple of the field's effective alignment (its type alignment capped by pack, raised by minAlign).",
					"byteOffset(%s) of field %s violates its required alignment of %s bytes", offset.String(), astField.Name.Value, alignment.String())
			case !known && fieldFacts.MinAlign != nil && new(big.Int).Rem(offset, fieldFacts.MinAlign).Sign() != 0:
				a.reportLayoutError(fieldFacts.ByteOffsetToken, diagnostics.StructLayoutModifierConflict,
					"byteOffset must be a multiple of the field's minAlign.",
					"byteOffset(%s) of field %s violates its minAlign(%s)", offset.String(), astField.Name.Value, fieldFacts.MinAlign.String())
			case lowestKnown && offset.Cmp(lowestNext) < 0:
				a.reportLayoutError(fieldFacts.ByteOffsetToken, diagnostics.StructLayoutModifierConflict,
					"Explicit offsets keep declaration order and cannot overlap earlier stored fields; overlap needs a union or overlay contract.",
					"byteOffset(%s) of field %s overlaps or precedes earlier fields that extend to byte %s", offset.String(), astField.Name.Value, lowestNext.String())
			}
			lowestNext = new(big.Int).Set(offset)
			lowestKnown = true
		}
		size, sized := a.ResolvedTypeSizeOf(fieldType)
		if !sized || offset == nil && fieldFacts.MinAlign == nil && facts.Pack == nil {
			// Without an explicit position the automatic cursor is only a
			// lower bound; adding the size keeps the bound sound.
			if sized {
				lowestNext = new(big.Int).Add(lowestNext, size)
			} else {
				lowestKnown = false
			}
			continue
		}
		lowestNext = new(big.Int).Add(lowestNext, size)
	}
}

// declaredAlignment is the guaranteed alignment of every object of typ:
// the resolved natural alignment, or for a struct with layout modifiers
// the maximum of its type minAlign and its fields' effective alignments.
// It reports false when the alignment is not known for the target plan.
//
// Rules:
//   - rules/memory/layout.md — §§ 28(6), 47.3(1), 47.3(4)
func (a *Analyzer) declaredAlignment(typ Type, visiting map[string]bool) (*big.Int, bool) {
	typ = dereferenceType(typ)
	// The canonical resolver is the one layout authority (layout.md § 47.5);
	// the local derivation below only serves plans without verified facts.
	if model := a.parameterCostModel(); model.resolver != nil {
		if resolved := model.resolver.Resolve(a.LayoutRequirementOf(typ)); resolved.Complete() && resolved.AlignBytes != nil {
			return new(big.Int).Set(resolved.AlignBytes), true
		}
	}
	if facts, ok := a.StructLayoutModifiersOf(typ); ok && typ.Kind == StructType {
		identity := typeDeclarationIdentity(typ)
		if visiting[identity] {
			return nil, false
		}
		visiting[identity] = true
		defer delete(visiting, identity)
		result := big.NewInt(1)
		if facts.MinAlign != nil {
			result = maxBig(result, facts.MinAlign)
		}
		for _, field := range typ.Fields {
			alignment, known := a.effectiveFieldAlignment(typ, field.Name, field.Type, facts, visiting)
			if !known {
				return nil, false
			}
			result = maxBig(result, alignment)
		}
		return result, true
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		return nil, false
	}
	resolved := model.resolver.Resolve(a.LayoutRequirementOf(typ))
	if !resolved.Complete() || resolved.AlignBytes == nil || resolved.AlignBytes.Sign() <= 0 {
		return nil, false
	}
	return new(big.Int).Set(resolved.AlignBytes), true
}

// effectiveFieldAlignment is the field type's alignment capped by the
// enclosing pack(N) and raised by the field's minAlign (a nested type's own
// minAlign is part of its declared alignment and so survives only through
// that raise, matching § 28(6) for the cap-free case).
func (a *Analyzer) effectiveFieldAlignment(owner Type, field string, fieldType Type, facts StructLayoutModifiers, visiting map[string]bool) (*big.Int, bool) {
	fieldFacts := facts.Fields[field]
	natural, known := a.declaredAlignment(fieldType, visiting)
	if !known {
		if fieldFacts.MinAlign != nil && facts.Pack != nil && fieldFacts.MinAlign.Cmp(facts.Pack) >= 0 {
			return new(big.Int).Set(fieldFacts.MinAlign), true
		}
		return nil, false
	}
	result := natural
	if facts.Pack != nil && result.Cmp(facts.Pack) > 0 {
		result = new(big.Int).Set(facts.Pack)
		if nested, ok := a.StructLayoutModifiersOf(fieldType); ok && nested.MinAlign != nil {
			result = maxBig(result, nested.MinAlign)
		}
	}
	if fieldFacts.MinAlign != nil {
		result = maxBig(result, fieldFacts.MinAlign)
	}
	return result, true
}

// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func maxBig(left, right *big.Int) *big.Int {
	if left.Cmp(right) >= 0 {
		return new(big.Int).Set(left)
	}
	return new(big.Int).Set(right)
}

// checkMisalignedFieldBorrow rejects `ref`/`ref mut` to a field path whose
// address a packed struct does not guarantee to meet the referent type's
// alignment. Paths that cross no packed struct are naturally aligned.
//
// Rules:
//   - rules/declarations/struct.md — § 15A(7)
//   - rules/memory/layout.md — § 27(3)-(4)
func (a *Analyzer) checkMisalignedFieldBorrow(expr ast.Expression, token lexer.Token) bool {
	if a.rejectBitfieldAddress(expr, token) {
		return true
	}
	guaranteed, crossesPack, known := a.guaranteedPlaceAlignment(expr)
	if !crossesPack {
		return false
	}
	referent, ok := a.expressionTypes[expr]
	if !ok {
		return false
	}
	required, requiredKnown := a.declaredAlignment(referent, map[string]bool{})
	if known && requiredKnown && guaranteed.Cmp(required) >= 0 {
		return false
	}
	help := "Copy the field into a local, borrow the local and write it back, or add minAlign(N) to the field so its alignment is guaranteed."
	if !known || !requiredKnown {
		a.addErrorAtTokenWithMetadata(token, diagnostics.MisalignedFieldReference, help,
			"cannot borrow %s: the alignment of a field placed by a packed struct cannot be proven for this target", expr.String())
		return true
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.MisalignedFieldReference, help,
		"cannot borrow %s: a packed struct guarantees only %s-byte alignment, %s requires %s", expr.String(), guaranteed.String(), referent.Name, required.String())
	return true
}

// guaranteedPlaceAlignment computes the alignment guaranteed for the address
// of a member/index path, and whether the path crosses a packed struct.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) guaranteedPlaceAlignment(expr ast.Expression) (*big.Int, bool, bool) {
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		if expr.Property == nil {
			return nil, false, false
		}
		ownerType, ok := a.expressionTypes[expr.Object]
		if !ok {
			return nil, false, false
		}
		reached := ownerType.Kind == ReferenceType
		owner := dereferenceType(ownerType)
		if owner.Kind != StructType {
			return nil, false, false
		}
		fieldType, ok := lookupStructField(owner, expr.Property.Value)
		if !ok {
			return nil, false, false
		}
		facts, _ := a.StructLayoutModifiersOf(owner)
		var base *big.Int
		crosses, baseKnown := false, true
		if reached {
			// A reference always meets its referent's alignment.
			base, baseKnown = a.declaredAlignment(owner, map[string]bool{})
		} else {
			base, crosses, baseKnown = a.guaranteedPlaceAlignment(expr.Object)
			if base == nil && !crosses {
				base, baseKnown = a.declaredAlignment(owner, map[string]bool{})
			}
		}
		if facts.Pack == nil {
			if !crosses {
				return nil, false, false
			}
			fieldAlignment, known := a.effectiveFieldAlignment(owner, expr.Property.Value, fieldType, facts, map[string]bool{})
			if !known || !baseKnown {
				return nil, true, false
			}
			if fieldAlignment.Cmp(base) < 0 {
				return fieldAlignment, true, true
			}
			return base, true, true
		}
		fieldAlignment, known := a.effectiveFieldAlignment(owner, expr.Property.Value, fieldType, facts, map[string]bool{})
		if !known || !baseKnown {
			return nil, true, false
		}
		if fieldAlignment.Cmp(base) < 0 {
			return fieldAlignment, true, true
		}
		return base, true, true
	case *ast.IndexExpression:
		base, crosses, known := a.guaranteedPlaceAlignment(expr.Left)
		if !crosses {
			return nil, false, false
		}
		elementType, ok := a.expressionTypes[expr]
		if !ok || !known {
			return nil, true, false
		}
		elementAlignment, elementKnown := a.declaredAlignment(elementType, map[string]bool{})
		if !elementKnown {
			return nil, true, false
		}
		if elementAlignment.Cmp(base) < 0 {
			return elementAlignment, true, true
		}
		return base, true, true
	}
	return nil, false, false
}
