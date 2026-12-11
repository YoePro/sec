package sema

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// dependentLayoutModifier is one MD-019 layout modifier whose argument
// names a generic parameter of its struct. It is evaluated once per concrete
// specialization; Field is empty for a type-level modifier.
type dependentLayoutModifier struct {
	Modifier *ast.LayoutModifier
	Field    string
}

// genericStructLayout is the declaration-time record of a generic struct
// with at least one generic-dependent layout modifier.
type genericStructLayout struct {
	Name        string
	Declaration *ast.TypeDeclStatement
	Base        StructLayoutModifiers
	Dependent   []dependentLayoutModifier
	// PlacementInvalid suppresses repeating, at every specialization, a
	// placement conflict already reported for the declaration.
	PlacementInvalid bool
}

// layoutSpecializationSite is the specialization being validated and the
// source type reference that formed it.
type layoutSpecializationSite struct {
	Site     lexer.Token
	Instance Type
}

// pendingLayoutSpecialization is a concrete reference formed before the
// declaration's layout modifiers were validated.
type pendingLayoutSpecialization = layoutSpecializationSite

// layoutSizeOfResolver folds the type-form `X.SizeOf` (CKM-SIZEOF-TYPE)
// in a layout modifier argument from the active plan's resolved layout.
// substitution maps generic parameters of the enclosing struct to the
// arguments of the specialization being evaluated.
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — §§ 4(6), 16 "SizeOf"
//   - rules/compiler/compiler_known_members.md — Type-form `SizeOf`
func (a *Analyzer) layoutSizeOfResolver(substitution map[string]Type) compileTimeExpressionResolver {
	return func(expr ast.Expression) (DefaultConstant, compileTimeOutcome, bool) {
		member, ok := expr.(*ast.MemberExpression)
		if !ok || member.Property == nil || member.Property.Value != "SizeOf" {
			return DefaultConstant{}, compileTimeNotConstant, false
		}
		path, ok := typePathFromExpression(member.Object)
		if !ok {
			return DefaultConstant{}, compileTimeNotConstant, false
		}
		subject, found := substitution[path]
		if !found {
			subject, found = a.types[a.resolveTypeName(path)]
		}
		if !found || len(subject.GenericParameters) > 0 && len(subject.TypeArgs) == 0 || typeMentionsGenericParameter(subject) {
			return DefaultConstant{}, compileTimeNotConstant, false
		}
		size, sized := a.ResolvedTypeSizeOf(subject)
		if !sized {
			return DefaultConstant{}, compileTimeNotConstant, true
		}
		return DefaultConstant{Kind: IntType, Lexeme: size.String(), Integer: size}, compileTimeEvaluated, true
	}
}

// expressionMentionsSizeOf reports whether expr contains a `.SizeOf` read.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func expressionMentionsSizeOf(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		return expr.Property != nil && expr.Property.Value == "SizeOf" || expressionMentionsSizeOf(expr.Object)
	case *ast.InfixExpression:
		return expressionMentionsSizeOf(expr.Left) || expressionMentionsSizeOf(expr.Right)
	case *ast.PrefixExpression:
		return expressionMentionsSizeOf(expr.Right)
	}
	return false
}

// noteLayoutSpecialization validates the generic-dependent layout modifiers
// of a concrete struct specialization formed at site, once per
// specialization. References formed before the declarations were validated
// wait until validateStructLayoutModifiers finishes.
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
//   - rules/declarations/struct.md — § 15A
func (a *Analyzer) noteLayoutSpecialization(site lexer.Token, instance Type) {
	if instance.Kind != StructType || len(instance.TypeArgs) == 0 || typeMentionsGenericParameter(instance) {
		return
	}
	if !a.structLayoutModifiersValidated {
		a.pendingLayoutSpecializations = append(a.pendingLayoutSpecializations, pendingLayoutSpecialization{Site: site, Instance: instance})
		return
	}
	if _, dependent := a.genericStructLayouts[typeDeclarationIdentity(instance)]; !dependent {
		return
	}
	a.specializedStructLayout(instance, &layoutSpecializationSite{Site: site, Instance: instance})
}

// specializedStructLayout returns the layout modifiers of one concrete
// specialization: the declaration's evaluated modifiers plus every
// generic-dependent one evaluated for its arguments and the active plan.
// The first evaluation reports at site (nil evaluates silently); later
// calls reuse the recorded result.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) specializedStructLayout(instance Type, site *layoutSpecializationSite) (StructLayoutModifiers, bool) {
	record, dependent := a.genericStructLayouts[typeDeclarationIdentity(instance)]
	if !dependent {
		return StructLayoutModifiers{}, false
	}
	key := genericTypeInstanceKey(instance)
	if facts, done := a.structLayoutSpecializations[key]; done {
		return facts, facts.Fields != nil
	}
	substitution := map[string]Type{}
	for index, name := range genericParameterNameValues(record.Declaration.GenericParameters) {
		if index < len(instance.TypeArgs) {
			substitution[name] = instance.TypeArgs[index]
		}
	}
	previous := a.layoutSpecialization
	a.layoutSpecialization = site
	defer func() { a.layoutSpecialization = previous }()
	if site == nil {
		// A silent evaluation must not leave diagnostics behind.
		start := len(a.errors)
		defer func() { a.errors = a.errors[:start] }()
	}

	facts := StructLayoutModifiers{
		Pack: record.Base.Pack, PackToken: record.Base.PackToken,
		MinAlign: record.Base.MinAlign, MinAlignToken: record.Base.MinAlignToken,
		Fields: map[string]FieldLayoutModifiers{},
	}
	for name, field := range record.Base.Fields {
		facts.Fields[name] = field
	}
	valid := true
	for _, dependent := range record.Dependent {
		value, ok := a.layoutModifierArgument(dependent.Modifier, substitution)
		if !ok {
			valid = false
			continue
		}
		field := facts.Fields[dependent.Field]
		switch {
		case dependent.Field == "" && dependent.Modifier.Name == layoutModifierPack:
			facts.Pack, facts.PackToken = value, dependent.Modifier.Token
		case dependent.Field == "" && dependent.Modifier.Name == layoutModifierMinAlign:
			facts.MinAlign, facts.MinAlignToken = value, dependent.Modifier.Token
		case dependent.Modifier.Name == layoutModifierMinAlign:
			field.MinAlign, field.MinAlignToken = value, dependent.Modifier.Token
			facts.Fields[dependent.Field] = field
		case dependent.Modifier.Name == layoutModifierByteOffset:
			field.ByteOffset, field.ByteOffsetToken = value, dependent.Modifier.Token
			facts.Fields[dependent.Field] = field
		}
	}
	if a.structLayoutSpecializations == nil {
		a.structLayoutSpecializations = map[genericInstanceKey]StructLayoutModifiers{}
	}
	if !valid {
		// An invalid specialization records no facts; layout consumers treat
		// its alignment as unknown.
		a.structLayoutSpecializations[key] = StructLayoutModifiers{}
		return StructLayoutModifiers{}, false
	}
	a.structLayoutSpecializations[key] = facts
	if !record.PlacementInvalid && record.Declaration.StructType != nil {
		a.validateStructFieldPlacements(instance, record.Declaration.StructType, facts)
	}
	if site != nil {
		a.recordLayoutSpecializationFact(record, instance, facts)
	}
	return facts, true
}

// StructLayoutSpecializationOf returns the evaluated layout modifiers of a
// concrete specialization of a generic struct whose modifiers depend on its
// generic parameters.
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
//   - rules/declarations/struct.md — § 15A
func (a *Analyzer) StructLayoutSpecializationOf(instance Type) (StructLayoutModifiers, bool) {
	if a == nil || a.structLayoutSpecializations == nil {
		return StructLayoutModifiers{}, false
	}
	facts, ok := a.structLayoutSpecializations[genericTypeInstanceKey(dereferenceType(instance))]
	return facts, ok && facts.Fields != nil
}

// recordLayoutSpecializationFact appends the evaluated value of each
// dependent modifier for this specialization to its hover fact.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) recordLayoutSpecializationFact(record genericStructLayout, instance Type, facts StructLayoutModifiers) {
	for _, dependent := range record.Dependent {
		key := sourceTokenKey{File: dependent.Modifier.Token.File, Line: dependent.Modifier.Token.Line, Column: dependent.Modifier.Token.Column}
		fact, ok := a.layoutModifierFacts[key]
		if !ok {
			continue
		}
		var value *big.Int
		switch {
		case dependent.Field == "" && dependent.Modifier.Name == layoutModifierPack:
			value = facts.Pack
		case dependent.Field == "" && dependent.Modifier.Name == layoutModifierMinAlign:
			value = facts.MinAlign
		case dependent.Modifier.Name == layoutModifierMinAlign:
			value = facts.Fields[dependent.Field].MinAlign
		case dependent.Modifier.Name == layoutModifierByteOffset:
			value = facts.Fields[dependent.Field].ByteOffset
		}
		if value == nil {
			continue
		}
		fact.Specializations = append(fact.Specializations, typeDisplayName(instance)+": "+value.String())
		a.layoutModifierFacts[key] = fact
	}
}

// reportLayoutError reports a layout modifier diagnostic. While a
// specialization is validated it is reported at the type reference that
// formed the specialization and relates the modifier's declaration site.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) reportLayoutError(token lexer.Token, code, help, format string, args ...any) {
	site := a.layoutSpecialization
	if site == nil {
		a.addErrorAtTokenWithMetadata(token, code, help, format, args...)
		return
	}
	message := fmt.Sprintf(format, args...)
	a.addErrorAtTokenWithMetadataAndPrevious(site.Site, token, code, help,
		"in specialization %s: %s", typeDisplayName(site.Instance), message)
}

// finishLayoutSpecializations validates the specializations referenced
// before the layout modifiers were validated.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func (a *Analyzer) finishLayoutSpecializations() {
	a.structLayoutModifiersValidated = true
	pending := a.pendingLayoutSpecializations
	a.pendingLayoutSpecializations = nil
	for _, entry := range pending {
		a.noteLayoutSpecialization(entry.Site, entry.Instance)
	}
}

// trimEnclosingParentheses removes one pair of parentheses that encloses the
// whole printed expression, as the AST printer adds around infix operands.
// Rules: rules/declarations/struct.md — § 15A; rules/compiler/compile_time_evaluation.md — § 4(6).
func trimEnclosingParentheses(text string) string {
	if len(text) < 2 || text[0] != '(' || text[len(text)-1] != ')' {
		return text
	}
	depth := 0
	for index, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && index != len(text)-1 {
				return text
			}
		}
	}
	return text[1 : len(text)-1]
}
