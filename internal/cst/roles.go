package cst

import (
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Role records a parser-owned grammatical meaning on a concrete source
// element. Roles enrich the lossless token tape; they never replace its exact
// source spelling, trivia, or byte ranges.
type Role string

const (
	// GenericConstraintConjunction marks the real & token joining two valid
	// constraints in a generic parameter declaration.
	GenericConstraintConjunction Role = "generic-constraint-conjunction"
	// ContextualMatrixOperator marks an identifier-spelled x that the parser
	// resolved as an infix matrix-multiplication operator.
	ContextualMatrixOperator Role = "contextual-matrix-operator"
	// PostfixMutationAlias marks a statement-only ++ or -- token normalized by
	// the parser to its canonical compound assignment.
	PostfixMutationAlias Role = "postfix-mutation-alias"
	// UnitMetadataName marks a declaration in a parsed named-unit impl,
	// including a legacy impl whose target is a same-file unit declaration.
	UnitMetadataName Role = "unit-metadata-name"
	// UnitMetadataCompactToken marks punctuation within a parsed metadata
	// value: enum qualification, dimension exponents and Reference unit suffixes.
	UnitMetadataCompactToken Role = "unit-metadata-compact-token"
	// UnitExpressionCompactToken marks a real operator or grouping delimiter in
	// a parser-confirmed structural unit expression.
	UnitExpressionCompactToken Role = "unit-expression-compact-token"
	// UnitAnnotationOpen and UnitAnnotationClose mark the `<` and `>` around
	// a parser-confirmed unit expression; no space follows `<` or precedes
	// `>` (rules/tooling/formatter.md § 22(8)–(9)).
	UnitAnnotationOpen  Role = "unit-annotation-open"
	UnitAnnotationClose Role = "unit-annotation-close"
	// CallableParameterListOpen marks the real opening parenthesis of a parsed
	// function, lambda, or initializer parameter list.
	CallableParameterListOpen Role = "callable-parameter-list-open"
	// CallableParameterListClose marks the matching real closing parenthesis of
	// a complete parsed callable parameter list.
	CallableParameterListClose Role = "callable-parameter-list-close"
	// ExecutionRequirementListOpen identifies a parser-owned require list.
	// Rules: rules/tooling/formatter.md §16(13a), §11.
	ExecutionRequirementListOpen Role = "execution-requirement-list-open"
	// LayoutModifierArgumentOpen marks the opening delimiter of a C bitfield
	// width or the opening parenthesis of a complete
	// struct layout modifier, which hugs its name (`pack(1)`).
	// Rules: rules/foundations/grammar.md § 19(1).
	LayoutModifierArgumentOpen Role = "layout-modifier-argument-open"
	// CallableParameterColon marks the declaration colon of a complete callable
	// parameter, excluding the colon-free shorthand ref self form.
	CallableParameterColon Role = "callable-parameter-colon"
	// CallableParameterTypeStart marks the first concrete type token after the
	// colon, including a variadic spread marker when present.
	CallableParameterTypeStart Role = "callable-parameter-type-start"
	// TypeArgumentListOpen marks the real opening bracket of a complete parsed
	// generic type-argument list, excluding sequence types and indexing.
	TypeArgumentListOpen Role = "type-argument-list-open"
	// TypeArgumentListClose marks the matching real closing bracket.
	TypeArgumentListClose Role = "type-argument-list-close"
	// LambdaCaptureListOpen marks the real opening parenthesis of a parsed
	// explicit lambda capture list.
	LambdaCaptureListOpen Role = "lambda-capture-list-open"
	// LambdaCaptureListClose marks the matching real closing parenthesis of a
	// complete parsed explicit lambda capture list.
	LambdaCaptureListClose Role = "lambda-capture-list-close"
	// CommaListOpen marks the real opening delimiter of a parsed
	// comma-separated call argument list, array literal, or struct literal
	// field list whose grammar permits a trailing comma.
	CommaListOpen Role = "comma-list-open"
	// CommaListClose marks the matching real closing delimiter.
	CommaListClose Role = "comma-list-close"
	// BinaryOperator marks the operator token of a parsed infix expression.
	BinaryOperator Role = "binary-operator"
	// AssignmentOperator marks the operator of an assignment statement and the
	// initialization operator (:= or :<-) of a let declaration.
	AssignmentOperator Role = "assignment-operator"
	// PrefixOperator marks the operator token of a parsed unary prefix
	// expression, including the <- consuming call-site marker.
	PrefixOperator Role = "prefix-operator"
	// MemberAccessSeparator is the real dot of a parsed receiver/member pair.
	// Rules: rules/tooling/formatter.md — §§6,17(6–7);
	// rules/memory/raw_pointers.md — §§17(7),18A,36(5).
	MemberAccessSeparator Role = "member-access-separator"
	// ForeignQualifierSeparator marks each ':' of a parser-confirmed `::` in
	// a c:: foreign-qualified name. The qualification is one contiguous
	// name: no space separates the family, separators, and segments.
	//
	// Rules: rules/platform/ffi.md §5-6; rules/foundations/grammar.md ForeignTypeReference.
	ForeignQualifierSeparator Role = "foreign-qualifier-separator"
	// DeclarationColon marks a parser-confirmed declaration or literal-field colon.
	DeclarationColon Role = "declaration-colon"
	// SpacedKeyword marks a statement or control-flow keyword that is followed
	// by exactly one space when its operand continues on the same line.
	SpacedKeyword Role = "spaced-keyword"
	// HeaderCompoundHyphen belongs to a parser-confirmed register modifier,
	// rather than subtraction or a hyphen inside source-sensitive text.
	HeaderCompoundHyphen Role = "header-compound-hyphen"
	// Compact delimiters have no inner horizontal padding; padded brace
	// delimiters retain one inner space around non-empty source content.
	CompactDelimiterOpen    Role = "compact-delimiter-open"
	CompactDelimiterClose   Role = "compact-delimiter-close"
	PaddedDelimiterOpen     Role = "padded-delimiter-open"
	PaddedDelimiterClose    Role = "padded-delimiter-close"
	SingleLineComma         Role = "single-line-comma"
	SingleLineTrailingComma Role = "single-line-trailing-comma"
	// NamedTypeBaseStart marks the first base-type token of a simple named-type
	// declaration such as `type Port int range 1..65535`.
	NamedTypeBaseStart Role = "named-type-base-start"
	// NamedTypeContractStart marks the first contract or default-clause token
	// of a simple named-type declaration.
	NamedTypeContractStart Role = "named-type-contract-start"
	// EmptyCollectionLiteralClose marks the closing brace of an empty
	// compiler-known collection literal, written directly after its opener.
	EmptyCollectionLiteralClose Role = "empty-collection-literal-close"
	// PostfixDelimiterOpen marks the `(` of a call or the `[` of an index or
	// slice, which attaches to the expression before it.
	PostfixDelimiterOpen Role = "postfix-delimiter-open"
	// AsmSectionEntry marks the first token of a line that holds entries of a
	// section of a structured asm. Its line is one level inside the label.
	AsmSectionEntry Role = "asm-section-entry"
	// SpacedBefore marks a parser-confirmed token preceded by exactly one space
	// when it continues the same line, such as a named-type contract start or
	// default clause.
	SpacedBefore Role = "spaced-before"
	// MLIRBodyMarker marks the contextual `mlir` before an MLIR function body.
	MLIRBodyMarker Role = "mlir-body-marker"
	// MLIRBodyOpen marks the opening brace of an MLIR function body, after
	// which the source belongs to the author byte for byte (§ 33).
	MLIRBodyOpen Role = "mlir-body-open"
	// ControlBodyOpen marks the real opening brace of a switch or match body,
	// which is not an executable BlockStatement.
	ControlBodyOpen Role = "control-body-open"
	// ExecutableBlockOpen marks the real opening brace of a parser-confirmed
	// executable or try handler-list block, excluding aggregate literals and
	// structural declarations.
	ExecutableBlockOpen Role = "executable-block-open"
	// ExecutableBlockClose marks its matching real closing brace.
	ExecutableBlockClose Role = "executable-block-close"
	// DeclarationGroupSeparator marks a comma that separates two declarators
	// belonging to one parser-confirmed declaration group.
	DeclarationGroupSeparator Role = "declaration-group-separator"
	// BindingName, BindingTypeStart and BindingInitializer identify the
	// structural columns of parser-owned let and type-first declarations.
	// Rules: rules/tooling/formatter.md — § 9(1)–(10).
	BindingName        Role = "binding-name"
	BindingTypeStart   Role = "binding-type-start"
	BindingInitializer Role = "binding-initializer"
	// BindingMultiline excludes an initializer spanning physical lines from
	// a single-line alignment table.
	BindingMultiline Role = "binding-multiline"
	// MatchPatternPayloadOpen marks the opening parenthesis of a parsed variant
	// payload-binding pattern.
	MatchPatternPayloadOpen Role = "match-pattern-payload-open"
	// MatchPatternPayloadClose marks its real closing parenthesis.
	MatchPatternPayloadClose Role = "match-pattern-payload-close"
	// MatchPatternFieldsOpen marks the opening brace of a parsed shallow field
	// pattern.
	MatchPatternFieldsOpen Role = "match-pattern-fields-open"
	// MatchPatternFieldsClose marks its real closing brace.
	MatchPatternFieldsClose Role = "match-pattern-fields-close"
	// MatchPatternFieldSeparator marks a comma between parsed shallow fields.
	MatchPatternFieldSeparator Role = "match-pattern-field-separator"
	// MatchPatternFieldColon marks an explicit field-to-binding separator.
	MatchPatternFieldColon Role = "match-pattern-field-colon"
	// MatchGuardKeyword marks the where token of a parsed match arm or try
	// handler guard.
	MatchGuardKeyword Role = "match-guard-keyword"
	// HandlerArrow marks the real => token of a parsed match arm or try handler.
	HandlerArrow Role = "handler-arrow"
	// SwitchCaseSeparator marks a comma between parser-confirmed case items.
	SwitchCaseSeparator Role = "switch-case-separator"
	// SwitchCaseColon marks the colon terminating a valid case or default header.
	SwitchCaseColon Role = "switch-case-colon"
	// RedundantControlConditionDelimiter marks the complete outer parenthesis
	// pair around a parser-confirmed if, while, or switch condition.
	RedundantControlConditionDelimiter Role = "redundant-control-condition-delimiter"
	// TestDeclarationName marks the exact string token in a valid top-level
	// source-test header.
	TestDeclarationName Role = "test-declaration-name"
	// AvailabilityBlockOpen marks the real opening brace owned by an if or
	// while whose condition is a compiler-known state query: an ownership
	// availability test or a union `is Variant` / `is empty` state test.
	AvailabilityBlockOpen Role = "availability-block-open"
	// AttachedAttributeEnd marks the final real token of a complete attribute
	// that the parser attached to a declaration.
	AttachedAttributeEnd Role = "attached-attribute-end"
	// AttributedDeclarationStart marks the first real token of the declaration
	// owned by an attached attribute set.
	AttributedDeclarationStart Role = "attributed-declaration-start"
	// RangeOperator marks .. or ..< in a parser-confirmed range or slice.
	RangeOperator Role = "range-operator"
	// RangeOperatorOpenStart marks .. or ..< in a range without a lower bound,
	// such as the switch case pattern `..<0`; only its upper-bound side is
	// compact.
	RangeOperatorOpenStart Role = "range-operator-open-start"
	// RangeOperatorOpenEnd marks .. in a range without an upper bound; only
	// its lower-bound side is compact.
	RangeOperatorOpenEnd Role = "range-operator-open-end"
	// RangeStepKeyword marks contextual step in a parser-confirmed for range.
	RangeStepKeyword Role = "range-step-keyword"
	// StructFieldColon marks the real colon in a parser-confirmed struct or
	// register field; both share one structural alignment engine.
	StructFieldColon Role = "struct-field-colon"
	// StructFieldTypeStart marks the first real token of its declared type.
	StructFieldTypeStart Role = "struct-field-type-start"
	// StructFieldTag marks a parser-confirmed raw struct-field tag token.
	StructFieldTag Role = "struct-field-tag"
	// EnumValueAssignment marks the real = token of a complete explicit enum
	// member initializer.
	EnumValueAssignment Role = "enum-value-assignment"
)

// HasRole reports whether this concrete element carries a grammatical role.
func (e Element) HasRole(role Role) bool {
	for _, candidate := range e.Roles {
		if candidate == role {
			return true
		}
	}
	return false
}

// ApplyProgramRoles projects parser-owned grammatical facts onto matching
// real CST tokens. The parser remains the sole grammar authority; CST roles
// give source-to-source tools exact byte ownership without reparsing text.
//
// Rules:
//   - rules/tooling/formatter.md — §5 "Required syntax representation"
//   - rules/tooling/formatter.md — §25 "Malformed and incomplete source"
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/foundations/lexical_structure.md — §10 "Contextual operator x"
//   - rules/foundations/operators.md — "Increment and decrement aliases"
//   - rules/types/units.md — "Unit metadata"
//   - rules/types/units.md — "Structural unit expressions"
//   - rules/tooling/testing.md — §5.1 "Canonical form"
//   - rules/memory/ownership.md — §21 "is available and is not available"
//   - rules/tooling/formatter.md — §18 "Control flow"
//   - rules/tooling/formatter.md — §20 "Patterns and destructuring"
//   - rules/tooling/formatter.md — §23 "assert, ranges, and step"
//   - rules/tooling/formatter.md — §9(5–10) structural field alignment
//   - rules/tooling/formatter.md — §15(4) enum assignment alignment
//   - rules/tooling/formatter.md — §16(14–17) "attributes"
//   - rules/tooling/formatter.md — §16(12) "multiline capture lists"
//   - rules/tooling/formatter.md — §8(3–8) "brace placement"
//   - rules/tooling/formatter.md — §27(17–19) parenthesis corrections
func (d *Document) ApplyProgramRoles(program *ast.Program) {
	if d == nil || program == nil {
		return
	}
	d.ExpressionContinuations = nil
	d.continuationAnchors, d.bindingExtents = nil, nil
	defer d.applyLineFacts()
	continuationLayouts := map[concreteTokenKey]bool{}
	indexes := make(map[concreteTokenKey]int, len(d.Elements))
	for index, element := range d.Elements {
		if element.Kind == Token {
			indexes[keyForToken(element.Token)] = index
		}
	}

	mark := func(token lexer.Token, role Role) {
		elementIndex, ok := indexes[keyForToken(token)]
		if !ok {
			return
		}
		d.Elements[elementIndex].Roles = appendUniqueRole(d.Elements[elementIndex].Roles, role)
	}
	markGroup := func(token lexer.Token, role Role) {
		elementIndex, ok := indexes[keyForToken(token)]
		if !ok {
			return
		}
		d.Elements[elementIndex].Roles = appendUniqueRole(d.Elements[elementIndex].Roles, role)
		for _, group := range d.Groups {
			if group.Open == elementIndex && group.Close >= 0 {
				d.Elements[group.Close].Roles = appendUniqueRole(d.Elements[group.Close].Roles, role)
				return
			}
		}
	}
	markGroupPair := func(token lexer.Token, openRole, closeRole Role) {
		elementIndex, ok := indexes[keyForToken(token)]
		if !ok {
			return
		}
		d.Elements[elementIndex].Roles = appendUniqueRole(d.Elements[elementIndex].Roles, openRole)
		for _, group := range d.Groups {
			if group.Open == elementIndex && group.Close >= 0 {
				d.Elements[group.Close].Roles = appendUniqueRole(d.Elements[group.Close].Roles, closeRole)
				return
			}
		}
	}
	markPreviousToken := func(token lexer.Token, expected lexer.TokenType, role Role) {
		elementIndex, ok := indexes[keyForToken(token)]
		if !ok {
			return
		}
		for index := elementIndex - 1; index >= 0; index-- {
			if d.Elements[index].Kind != Token {
				continue
			}
			if d.Elements[index].Token.Type == expected {
				d.Elements[index].Roles = appendUniqueRole(d.Elements[index].Roles, role)
			}
			return
		}
	}
	markNextGroup := func(token lexer.Token, expected lexer.TokenType, openRole, closeRole Role) {
		elementIndex, ok := indexes[keyForToken(token)]
		if !ok {
			return
		}
		for index := elementIndex + 1; index < len(d.Elements); index++ {
			if d.Elements[index].Kind != Token {
				continue
			}
			if d.Elements[index].Token.Type == expected {
				d.Elements[index].Roles = appendUniqueRole(d.Elements[index].Roles, openRole)
				for _, group := range d.Groups {
					if group.Open == index && group.Close >= 0 {
						d.Elements[group.Close].Roles = appendUniqueRole(d.Elements[group.Close].Roles, closeRole)
						return
					}
				}
			}
			return
		}
	}
	// nextTokenAtDepth returns the first token after start, outside any nested
	// delimiter group, that satisfies accept; it stops at a closer that would
	// leave the starting nesting level.
	nextTokenAtDepth := func(start lexer.Token, accept func(lexer.TokenType) bool) int {
		elementIndex, ok := indexes[keyForToken(start)]
		if !ok {
			return -1
		}
		depth := 0
		for index := elementIndex + 1; index < len(d.Elements); index++ {
			element := d.Elements[index]
			if element.Kind != Token {
				continue
			}
			typ := element.Token.Type
			if depth == 0 && accept(typ) {
				return index
			}
			switch typ {
			case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
				depth++
			case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
				if depth == 0 {
					return -1
				}
				depth--
			}
		}
		return -1
	}
	markIndex := func(index int, role Role) {
		if index >= 0 {
			d.Elements[index].Roles = appendUniqueRole(d.Elements[index].Roles, role)
		}
	}
	// markLayoutModifiers gives each complete MD-019 modifier one space
	// before its name and a hugging `(`; the brace after a struct's
	// modifiers keeps one space (rules/foundations/grammar.md § 19(1)).
	markLayoutModifiers := func(modifiers []*ast.LayoutModifier, bodyBrace bool) {
		var last *ast.LayoutModifier
		for _, modifier := range modifiers {
			if modifier == nil || modifier.EndToken.Type != lexer.RPAREN {
				return
			}
			mark(modifier.Token, SpacedBefore)
			markIndex(nextTokenAtDepth(modifier.Token, func(typ lexer.TokenType) bool { return typ == lexer.LPAREN }), LayoutModifierArgumentOpen)
			last = modifier
		}
		if bodyBrace && last != nil {
			markIndex(nextTokenAtDepth(last.EndToken, func(typ lexer.TokenType) bool { return typ == lexer.LBRACE }), SpacedBefore)
		}
	}
	// markDeclarationHeader gives a word-structured declaration header one
	// canonical space between its words, from the declaration keyword up to the
	// opening body brace or the end of the line. Bracketed, parenthesized, and
	// angle-bracketed parts stay attached to the word on their left, member dots
	// and commas keep their own spacing, an enum-underlying colon binds left, and
	// the body brace follows one space.
	//
	// Rules:
	//   - rules/tooling/formatter.md — §3 canonical model, §6(4) declaration colon, §8(1) same-line braces
	//   - rules/foundations/grammar.md — EnumDeclaration, UnitDeclaration, InterfaceDeclaration, ImplDeclaration, SingleImport
	markDeclarationHeader := func(start lexer.Token) {
		startIndex, ok := indexes[keyForToken(start)]
		if !ok {
			return
		}
		line := start.Line
		depth := 0
		previous := -1
		for index := startIndex; index < len(d.Elements); index++ {
			element := d.Elements[index]
			if element.Kind != Token {
				if element.Kind == Comment {
					return
				}
				continue
			}
			if element.Token.Line != line {
				return
			}
			typ := element.Token.Type
			if depth == 0 && previous >= 0 {
				left := d.Elements[previous].Token.Type
				switch {
				case typ == lexer.LBRACE:
					markIndex(index, SpacedBefore)
					return
				case typ == lexer.COLON:
					markIndex(index, DeclarationColon)
				case left == lexer.COLON:
				case typ == lexer.LBRACKET || typ == lexer.LPAREN || typ == lexer.LT || typ == lexer.DOT || typ == lexer.COMMA ||
					left == lexer.DOT:
				case left == lexer.COMMA:
					markIndex(index, SpacedBefore)
				default:
					markIndex(previous, SpacedKeyword)
				}
			}
			switch typ {
			case lexer.LBRACKET, lexer.LPAREN, lexer.LT:
				depth++
			case lexer.RBRACKET, lexer.RPAREN, lexer.GT:
				if depth > 0 {
					depth--
				}
			}
			if depth == 0 {
				previous = index
			}
		}
	}
	// markTypeFirstDeclarator assigns spacing roles to `T mut: name`,
	// `T: name := value`, and the parenthesized group `T (name := value, ...)`.
	// The declarator's own name is the anchor; the colon binds to the type or
	// `mut` on its left, `mut` follows the type after one space, and a group's
	// opening parenthesis follows the type after one space.
	//
	// Rules:
	//   - rules/types/types.md — "Type-first declarations", "Parenthesized immutable type-first groups"
	//   - rules/tooling/formatter.md — §6(4) declaration colon, §3 canonical spacing
	markTypeFirstDeclarator := func(node *ast.LetStatement) {
		nameIndex, ok := indexes[keyForToken(node.Name.Token)]
		if !ok {
			return
		}
		previous := func(index int) int {
			for index--; index >= 0; index-- {
				if d.Elements[index].Kind == Token {
					return index
				}
			}
			return -1
		}
		before := previous(nameIndex)
		if before < 0 {
			return
		}
		switch d.Elements[before].Token.Type {
		case lexer.COLON:
			markIndex(before, DeclarationColon)
			if mutIndex := previous(before); mutIndex >= 0 && d.Elements[mutIndex].Token.Type == lexer.MUT {
				markIndex(mutIndex, SpacedBefore)
			}
		case lexer.LPAREN:
			markIndex(before, SpacedBefore)
		}
	}
	markCallableParameters := func(open lexer.Token, parameters []*ast.Parameter) {
		mark(open, CallableParameterListOpen)
		for _, parameter := range parameters {
			if parameter == nil || parameter.Name == nil || parameter.Type == nil || parameter.Type.Invalid {
				return
			}
		}
		for _, parameter := range parameters {
			d.applyOwnershipSpacingRoles(parameter, indexes, mark)
			nameIndex, nameOK := indexes[keyForToken(parameter.Name.Token)]
			typeIndex, typeOK := indexes[keyForToken(parameter.Type.Token)]
			if !nameOK || !typeOK || typeIndex <= nameIndex {
				continue
			}
			colonIndex := -1
			for index := nameIndex + 1; index < typeIndex; index++ {
				if d.Elements[index].Kind == Token && d.Elements[index].Token.Type == lexer.COLON {
					colonIndex = index
					break
				}
			}
			if colonIndex < 0 {
				continue
			}
			typeStart := -1
			for index := colonIndex + 1; index <= typeIndex; index++ {
				if d.Elements[index].Kind == Token {
					typeStart = index
					break
				}
			}
			if typeStart < 0 {
				continue
			}
			d.Elements[colonIndex].Roles = appendUniqueRole(d.Elements[colonIndex].Roles, CallableParameterColon)
			d.Elements[typeStart].Roles = appendUniqueRole(d.Elements[typeStart].Roles, CallableParameterTypeStart)
		}
		markGroupPair(open, CallableParameterListOpen, CallableParameterListClose)
	}

	d.applyUnitMetadataRoles(program, indexes, mark)

	// markSpacingRoles marks the operator, keyword, and body-brace positions
	// whose same-line horizontal spacing is canonical.
	//
	// Rules:
	//   - rules/tooling/formatter.md — §6(4)–(8) "Indentation and basic whitespace"
	//   - rules/tooling/formatter.md — §8(1)–(3), §18(1) same-line braces and "} else {"
	//   - rules/tooling/formatter.md — §21(5) consuming call-site marker attachment
	markSpacingRoles := func(node any) {
		switch node := node.(type) {
		case *ast.MemberExpression:
			if node.Object != nil && node.Property != nil && node.Token.Type == lexer.DOT {
				mark(node.Token, MemberAccessSeparator)
			}
		case *ast.InfixExpression:
			if node.Left != nil && node.Right != nil {
				mark(node.Token, BinaryOperator)
				if node.Operator == "not in" {
					markIndex(nextTokenAtDepth(node.Token, func(typ lexer.TokenType) bool { return typ == lexer.IN }), BinaryOperator)
				}
			}
		case *ast.PrefixExpression:
			if node.Right != nil {
				mark(node.Token, PrefixOperator)
			}
		case *ast.AssignmentStatement:
			if node.Target != nil && node.Value != nil && node.PostfixAlias.Type == "" {
				markIndex(nextTokenAtDepth(node.Token, isAssignmentOperatorToken), AssignmentOperator)
			}
		case *ast.LetStatement:
			if node.Name == nil {
				break
			}
			mark(node.Name.Token, BindingName)
			d.recordBindingExtent(node, indexes)
			// Typed declarations such as `float: low := 1.0` start with their
			// type name, not a let keyword.
			if node.Token.Type == lexer.LET {
				mark(node.Token, SpacedKeyword)
			}
			if node.Mutable && node.Token.Type == lexer.LET {
				markIndex(nextTokenAtDepth(node.Token, func(typ lexer.TokenType) bool { return typ == lexer.MUT }), SpacedKeyword)
			}
			if node.Token.Type != lexer.LET {
				markTypeFirstDeclarator(node)
			}
			if node.Type != nil && !node.Type.Invalid {
				colon := nextTokenAtDepth(node.Name.Token, func(typ lexer.TokenType) bool { return true })
				if colon >= 0 && d.Elements[colon].Token.Type == lexer.COLON {
					markIndex(colon, DeclarationColon)
					mark(typeReferenceFirstToken(node.Type), BindingTypeStart)
				}
			}
			if node.Value != nil && !node.SynthesizedDefault {
				initializer := nextTokenAtDepth(node.Name.Token, func(typ lexer.TokenType) bool {
					return typ == lexer.DECLARE || typ == lexer.MOVE_DECLARE
				})
				markIndex(initializer, AssignmentOperator)
				markIndex(initializer, BindingInitializer)
			}
		case *ast.TypeDeclStatement:
			// rules/tooling/formatter.md §3 and §6: one canonical space separates
			// the words of a named-type header, its sequential contracts, and its
			// default clause (rules/foundations/grammar.md "Type contracts",
			// "Default clause"). Gaps inside contract operands keep their roles.
			if node.Name == nil {
				break
			}
			if node.StructType != nil {
				markLayoutModifiers(node.StructType.LayoutModifiers, true)
			}
			mark(node.Token, SpacedKeyword)
			if node.ForeignABI != "" {
				// `extern "ABI" type Name struct`: one space after each word.
				any := func(lexer.TokenType) bool { return true }
				if abi := nextTokenAtDepth(node.Token, any); abi >= 0 && d.Elements[abi].Token.Type == lexer.STRING {
					markIndex(abi, SpacedKeyword)
					markIndex(nextTokenAtDepth(d.Elements[abi].Token, any), SpacedKeyword)
				}
			}
			if len(node.GenericParameters) == 0 {
				mark(node.Name.Token, SpacedKeyword)
			} else {
				// After a generic parameter list the following header word
				// carries the space instead of the declared name.
				markIndex(nextTokenAtDepth(node.Name.Token, func(typ lexer.TokenType) bool { return typ != lexer.LBRACKET }), SpacedBefore)
			}
			if node.ErrorType {
				mark(node.ErrorToken, SpacedBefore)
			}
			if node.StructType != nil && !node.StructType.Bodyless || node.Union || node.RegisterType != nil {
				markIndex(nextTokenAtDepth(node.Name.Token, func(typ lexer.TokenType) bool { return typ == lexer.LBRACE }), SpacedBefore)
			}
			// rules/tooling/formatter.md §7(6) and §9(2): simple named-type
			// declarations expose their base-type and first contract/default
			// anchors for homogeneous group alignment.
			if isSimpleNamedTypeDeclaration(node) {
				markIndex(nextTokenAtDepth(node.Name.Token, func(lexer.TokenType) bool { return true }), NamedTypeBaseStart)
				if contracts := typeDeclarationContracts(node.Contract); len(contracts) > 0 {
					token, _ := contractSpacingToken(contracts[0])
					mark(token, NamedTypeContractStart)
				} else if node.Default != nil {
					mark(node.DefaultToken, NamedTypeContractStart)
				}
			}
			for _, contract := range typeDeclarationContracts(node.Contract) {
				token, hasOperand := contractSpacingToken(contract)
				mark(token, SpacedBefore)
				if hasOperand {
					mark(token, SpacedKeyword)
				}
			}
			if node.Default != nil {
				mark(node.DefaultToken, SpacedBefore)
				mark(node.DefaultToken, SpacedKeyword)
			}
		case *ast.EnumDeclaration:
			if node.Name != nil {
				markDeclarationHeader(node.Token)
			}
		case *ast.UnitDeclStatement:
			markDeclarationHeader(node.Token)
		case *ast.InterfaceDeclaration:
			if node.Name != nil {
				markDeclarationHeader(node.Token)
			}
		case *ast.ImplStatement:
			markDeclarationHeader(node.Token)
		case *ast.MLIRImportStatement:
			mark(node.Token, SpacedKeyword)
			mark(node.ImportToken, SpacedKeyword)
		case *ast.ImportStatement:
			if node.PathToken.Type != lexer.EOF && node.Token.Type == lexer.IMPORT && node.Token.Line == node.PathToken.Line {
				markDeclarationHeader(node.Token)
			}
		case *ast.RegisterField:
			// rules/tooling/formatter.md §6(4): the register field colon binds
			// left. Register fields, including reserved `_` fields, are clients
			// of the same structural field-alignment engine as struct fields
			// (MD-013; md010-md014 correction §§ 5.20–5.23, 9.4; formatter.md
			// § 22(1), § 22(4)), so they carry the same colon and type anchors.
			if node.Name != nil {
				colon := nextTokenAtDepth(node.Name.Token, func(lexer.TokenType) bool { return true })
				if colon >= 0 && d.Elements[colon].Token.Type == lexer.COLON {
					markIndex(colon, DeclarationColon)
					// The type anchor is the first token after the colon:
					// `bit`, `bit[N]`, or a named field type.
					for typeStart := colon + 1; typeStart < len(d.Elements); typeStart++ {
						if d.Elements[typeStart].Kind != Token {
							continue
						}
						if d.Elements[typeStart].Token.Line == d.Elements[colon].Token.Line && d.Elements[typeStart].Token.Type != lexer.RBRACE {
							markIndex(colon, StructFieldColon)
							markIndex(typeStart, StructFieldTypeStart)
						}
						break
					}
				}
			}
		case *ast.CollectionLiteral:
			// rules/collections/collections.md §13.3 writes the canonical
			// empty literal as `list[T] {}`: one space before an empty brace pair.
			if node.Type != nil && !node.Invalid && node.Open.Type == lexer.LBRACE && node.Close.Type == lexer.RBRACE {
				mark(node.Open, SpacedBefore)
				mark(node.Close, EmptyCollectionLiteralClose)
			}
		case *ast.ReturnStatement:
			if node.Value != nil {
				mark(node.Token, SpacedKeyword)
			}
		case *ast.DiscardStatement:
			// rules/memory/ownership.md explicit discard statement keyword.
			if node.Token.Type == lexer.DISCARD && (node.Value != nil || node.Name != nil) {
				mark(node.Token, SpacedKeyword)
			}
		case *ast.DetachStatement:
			// rules/concurrency/tasks.md §22: contextual `detach handle [discard]`.
			if node.Token.Lexeme == "detach" && node.Value != nil {
				mark(node.Token, SpacedKeyword)
				if node.DiscardResult && node.DiscardToken.Type == lexer.DISCARD {
					mark(node.DiscardToken, SpacedBefore)
				}
			}
		case *ast.SelectBranch:
			// grammar.md § 63: `join handle =>` keeps one space after join.
			if node.Kind == ast.SelectJoinBranch && node.Value != nil {
				mark(node.Token, SpacedKeyword)
			}
		case *ast.JoinStatement:
			// rules/concurrency/threads.md § 34: contextual `join handle`.
			if node.Token.Lexeme == "join" && node.Value != nil {
				mark(node.Token, SpacedKeyword)
			}
		case *ast.AssertStatement:
			// rules/errors/panic.md §15.1 and formatter.md §23(1) statement syntax.
			if node.Token.Type == lexer.ASSERT && node.Condition != nil {
				mark(node.Token, SpacedKeyword)
				if node.Message != nil {
					if index, ok := indexes[keyForToken(node.Message.Token)]; ok {
						for previous := index - 1; previous >= 0; previous-- {
							if d.Elements[previous].Kind == Whitespace {
								continue
							}
							if d.Elements[previous].Kind == Token && d.Elements[previous].Token.Type == lexer.COMMA {
								markIndex(previous, SingleLineComma)
							}
							break
						}
					}
				}
			}
		case *ast.PanicStatement:
			// rules/errors/panic.md §17 `panic "message"`.
			if node.Token.Type == lexer.PANIC && node.Message != nil {
				mark(node.Token, SpacedKeyword)
			}
		case *ast.PropertySetter:
			// rules/errors/errorhandling.md §24: `try set value ErrorType`.
			if node.Parameter != nil && !node.Invalid {
				mark(node.Token, SpacedKeyword)
				if node.ErrorType != nil {
					mark(node.Parameter.Token, SpacedKeyword)
				}
			}
		case *ast.InterfaceProperty:
			if node.SetterParameter != nil {
				mark(node.SetToken, SpacedKeyword)
				if node.SetterErrorType != nil {
					mark(node.SetterParameter.Token, SpacedKeyword)
				}
			}
		case *ast.IfStatement:
			mark(node.Token, SpacedKeyword)
			if node.Alternative != nil && node.Consequence != nil && node.Consequence.Token.Type == lexer.LBRACE {
				if closeIndex, ok := indexes[keyForToken(node.Consequence.Token)]; ok {
					for _, group := range d.Groups {
						if group.Open != closeIndex || group.Close < 0 {
							continue
						}
						for index := group.Close + 1; index < len(d.Elements); index++ {
							if d.Elements[index].Kind == Token {
								if d.Elements[index].Token.Type == lexer.ELSE {
									markIndex(index, SpacedKeyword)
									d.Elements[index].Roles = appendUniqueRole(d.Elements[index].Roles, BinaryOperator)
								}
								break
							}
						}
						break
					}
				}
			}
		case *ast.WhileStatement:
			mark(node.Token, SpacedKeyword)
		case *ast.CallExpression:
			// rules/tooling/formatter.md: the direct single-call authorization
			// `unsafe Call()` keeps exactly one space after `unsafe` (MD-079).
			if node.HasUnsafePrefix() {
				mark(node.Unsafe, SpacedKeyword)
			}
		case *ast.ForStatement:
			mark(node.Token, SpacedKeyword)
			d.applyForBindingSpacingRoles(node, indexes, mark)
			if len(node.Bindings) > 0 && node.Iterable != nil {
				last := node.Bindings[len(node.Bindings)-1].Token
				markIndex(nextTokenAtDepth(last, func(typ lexer.TokenType) bool { return typ == lexer.IN }), BinaryOperator)
			}
		case *ast.SwitchStatement:
			mark(node.Token, SpacedKeyword)
			markIndex(nextTokenAtDepth(node.Token, func(typ lexer.TokenType) bool { return typ == lexer.LBRACE }), ControlBodyOpen)
		case *ast.MatchExpression:
			if node.Token.Type == lexer.MATCH {
				mark(node.Token, SpacedKeyword)
				markIndex(nextTokenAtDepth(node.Token, func(typ lexer.TokenType) bool { return typ == lexer.LBRACE }), ControlBodyOpen)
			}
		}
	}
	visitProgramNodes(program, func(node any) {
		var anchor lexer.Token
		var expression any
		switch statement := node.(type) {
		case *ast.ImplStatement:
			// § 15(10)–(11): a continued `implements` list continues one
			// level below its `impl` header.
			if len(statement.Implements) > 0 {
				anchor, expression = statement.Token, statement.Implements
			}
		case *ast.ReturnStatement:
			anchor, expression = statement.Token, statement.Value
		case *ast.IfStatement:
			anchor, expression = statement.Token, statement.Condition
		case *ast.WhileStatement:
			// § 18(14): loop conditions continue like if conditions.
			anchor, expression = statement.Token, statement.Condition
		case *ast.ForStatement:
			if statement.Iterable != nil {
				anchor, expression = statement.Token, statement.Iterable
			}
		case *ast.LetStatement:
			// § 6(3): an inline-start let value continues one level deeper;
			// the continuation is anchored on the initialization operator.
			if statement.Value != nil {
				anchor, expression = d.valueOperator(statement.Value, indexes), statement.Value
			}
		case *ast.AssignmentStatement:
			if statement.Value != nil {
				anchor, expression = d.valueOperator(statement.Value, indexes), statement.Value
			}
		case *ast.AssertStatement:
			// § 23(3)–(4): the condition and an optional message continue
			// one level below `assert`; the message's end bounds the relation.
			if statement.Condition != nil {
				anchor, expression = statement.Token, statement.Condition
				if statement.Message != nil {
					expression = statement.Message
				}
			}
		}
		if expression != nil && anchor.Type != "" {
			key := keyForToken(anchor)
			if !continuationLayouts[key] {
				d.recordExpressionContinuation(anchor, expression, indexes)
				continuationLayouts[key] = true
			}
		}
		d.applyHeaderSpacingRoles(node, indexes, mark)
		d.applyOwnershipSpacingRoles(node, indexes, mark)
		markSpacingRoles(node)
		d.applyAttributeRoles(node, indexes)
		d.applyImportRoles(node, mark)
		d.applyHardwareMemberRoles(node, mark)
		if open, ok := postfixDelimiter(node); ok {
			mark(open, PostfixDelimiterOpen)
		}
		if word, negated, ok := stateTestWord(node); ok {
			mark(word, SpacedBefore)
			mark(word, SpacedKeyword)
			if negated {
				markIndex(nextTokenAtDepth(word, func(lexer.TokenType) bool { return true }), SpacedKeyword)
			}
		}
		switch node := node.(type) {
		case *ast.ExecutionRequirementClause:
			// Preserve written order and attachment; only complete valid clauses
			// receive list-layout roles (formatter.md §§16(13a),25).
			if !node.Invalid && node.Open.Type == lexer.LPAREN && node.Close.Type == lexer.RPAREN {
				mark(node.Token, SpacedBefore)
				mark(node.Open, ExecutionRequirementListOpen)
				markGroupPair(node.Open, CommaListOpen, CommaListClose)
			}
		case *ast.GenericParameter:
			// MD-117: the declaration spread belongs to the parameter kind,
			// and stays attached to its name rather than to an array/spread value.
			// Rules: rules/declarations/generics.md — §16A; formatter.md — §6.
			if node.TypePack {
				mark(node.PackToken, PrefixOperator)
			}
			for index, operator := range node.ConstraintOperators {
				// A separator whose right-hand constraint is recovered is part of an
				// uncertain region and deliberately receives no formatting role.
				if index+1 >= len(node.Constraints) || node.Constraints[index+1] == nil ||
					node.Constraints[index+1].Invalid {
					continue
				}
				mark(operator, GenericConstraintConjunction)
			}
		case *ast.Identifier:
			for _, separator := range node.ForeignSeparators {
				mark(separator, ForeignQualifierSeparator)
			}
		case *ast.TypeReference:
			for _, separator := range node.ForeignSeparators {
				mark(separator, ForeignQualifierSeparator)
			}
			if !node.Invalid && node.UnitExpression != nil {
				d.markUnitAnnotation(node.UnitExpression)
			}
			// rules/types/types.md "Safe references" and "Function types";
			// rules/tooling/formatter.md §3 and §16(13): `ref T`, `ref mut T`,
			// and `fn(Params) Return` use one space between their words.
			if !node.Invalid && node.Ref && node.Token.Type == lexer.REF {
				mark(node.Token, SpacedKeyword)
				if node.MutableRef {
					markIndex(nextTokenAtDepth(node.Token, func(typ lexer.TokenType) bool { return true }), SpacedKeyword)
				}
			}
			if !node.Invalid && node.FunctionReturnType != nil && !node.FunctionReturnType.Invalid {
				mark(typeReferenceFirstToken(node.FunctionReturnType), SpacedBefore)
			}
			if !node.Invalid && (len(node.TypeArgs) > 0 || len(node.ConstArgs) > 0) &&
				node.TypeArgumentOpen.Type == lexer.LBRACKET && node.TypeArgumentClose.Type == lexer.RBRACKET {
				mark(node.TypeArgumentOpen, TypeArgumentListOpen)
				mark(node.TypeArgumentClose, TypeArgumentListClose)
			}
		case *ast.InfixExpression:
			if node.Operator == "x" && node.Left != nil && node.Right != nil {
				mark(node.Token, ContextualMatrixOperator)
			}
		case *ast.AssignmentStatement:
			if node.PostfixAlias.Type == lexer.INCREMENT || node.PostfixAlias.Type == lexer.DECREMENT {
				mark(node.PostfixAlias, PostfixMutationAlias)
			}
		case *ast.TestDeclaration:
			if !node.Invalid && node.Name != nil && node.Body != nil && node.Body.Token.Type == lexer.LBRACE {
				mark(node.Name.Token, TestDeclarationName)
			}
		case *ast.IfStatement:
			if isStateQueryCondition(node.Condition) &&
				node.Consequence != nil && node.Consequence.Token.Type == lexer.LBRACE {
				mark(node.Consequence.Token, AvailabilityBlockOpen)
			}
			if node.Consequence != nil && node.ConditionOpen.Type == lexer.LPAREN && node.ConditionClose.Type == lexer.RPAREN {
				mark(node.ConditionOpen, RedundantControlConditionDelimiter)
				mark(node.ConditionClose, RedundantControlConditionDelimiter)
			}
		case *ast.UnitExpression:
			switch node.Kind {
			case ast.UnitExpressionMultiply, ast.UnitExpressionDivide, ast.UnitExpressionPower:
				mark(node.Token, UnitExpressionCompactToken)
			case ast.UnitExpressionGroup:
				markGroup(node.Token, UnitExpressionCompactToken)
			}
		case *ast.FunctionDeclaration:
			// rules/tooling/formatter.md §16(1) and §16(4): `fn Name(...) Return`
			// keeps one space after `fn` and before the return type.
			if node.Name != nil && node.Token.Type == lexer.FN {
				mark(node.Token, SpacedKeyword)
			}
			// `extern "ABI" fn name(...)`: the extern keyword, ABI string, and
			// fn keyword are each followed by one space.
			if node.Name != nil && node.Token.Type == lexer.EXTERN {
				any := func(lexer.TokenType) bool { return true }
				mark(node.Token, SpacedKeyword)
				abi := nextTokenAtDepth(node.Token, any)
				if abi >= 0 && d.Elements[abi].Token.Type == lexer.STRING {
					markIndex(abi, SpacedKeyword)
					if fnIndex := nextTokenAtDepth(d.Elements[abi].Token, any); fnIndex >= 0 && d.Elements[fnIndex].Token.Type == lexer.FN {
						markIndex(fnIndex, SpacedKeyword)
					}
				}
			}
			if node.ReturnType != nil && !node.ReturnType.Invalid {
				mark(typeReferenceFirstToken(node.ReturnType), SpacedBefore)
			}
			if node.MLIRBody != nil {
				// rules/tooling/formatter.md § 33: only the marker is laid out.
				mark(node.MLIRBody.Marker, SpacedBefore)
				mark(node.MLIRBody.Marker, MLIRBodyMarker)
				mark(node.MLIRBody.Open, SpacedBefore)
				mark(node.MLIRBody.Open, MLIRBodyOpen)
			}
			markCallableParameters(node.ParameterOpen, node.Parameters)
		case *ast.LambdaExpression:
			if node.CaptureOpen.Type == lexer.LPAREN {
				markGroupPair(node.CaptureOpen, LambdaCaptureListOpen, LambdaCaptureListClose)
			}
			markCallableParameters(node.ParameterOpen, node.Parameters)
		case *ast.TargetGroup:
			mark(node.Open, SpacedBefore)
		case *ast.AsmStatement:
			if index, ok := indexes[keyForToken(node.Token)]; ok && node.Block != nil {
				d.markAsmSections(index)
			}
		case *ast.BlockStatement:
			if node.Token.Type == lexer.LBRACE {
				markGroupPair(node.Token, ExecutableBlockOpen, ExecutableBlockClose)
			}
		case *ast.InitDeclaration:
			markCallableParameters(node.ParameterOpen, node.Parameters)
		case *ast.LetGroupStatement:
			for _, declaration := range node.Lets[1:] {
				if declaration != nil && declaration.Name != nil {
					markPreviousToken(declaration.Name.Token, lexer.COMMA, DeclarationGroupSeparator)
				}
			}
		case *ast.MatchPattern:
			switch {
			case node.Kind == ast.MatchPatternVariant && node.Binding != nil:
				markNextGroup(node.NameToken, lexer.LPAREN, MatchPatternPayloadOpen, MatchPatternPayloadClose)
			case node.Kind == ast.MatchPatternFields:
				markNextGroup(node.NameToken, lexer.LBRACE, MatchPatternFieldsOpen, MatchPatternFieldsClose)
				// § 20(3)–(5): a nonempty field pattern is a comma list
				// (grammar.md FieldPattern) with the ordinary list layout.
				if len(node.Fields) > 0 {
					markNextGroup(node.NameToken, lexer.LBRACE, CommaListOpen, CommaListClose)
				}
				for index, field := range node.Fields {
					if field == nil {
						continue
					}
					if index > 0 {
						markPreviousToken(field.Token, lexer.COMMA, MatchPatternFieldSeparator)
					}
					if field.Binding != nil && field.Binding.Token != field.Token {
						markPreviousToken(field.Binding.Token, lexer.COLON, MatchPatternFieldColon)
					}
				}
			}
		case *ast.MatchArm:
			mark(node.WhereToken, MatchGuardKeyword)
			mark(node.ArrowToken, HandlerArrow)
		case *ast.TryHandler:
			if node.Guard != nil {
				mark(node.GuardToken, MatchGuardKeyword)
			}
			mark(node.ArrowToken, HandlerArrow)
		case *ast.TryExpression:
			// Formatter §19(2–4): handler lists use ordinary block layout.
			// The parser owns this brace, independently of the operand or
			// any field-pattern brace inside an arm.
			if node.HandlersOpen.Type == lexer.LBRACE {
				markGroupPair(node.HandlersOpen, ExecutableBlockOpen, ExecutableBlockClose)
			}
		case *ast.TryAssignmentStatement:
			if node.HandlersOpen.Type == lexer.LBRACE {
				markGroupPair(node.HandlersOpen, ExecutableBlockOpen, ExecutableBlockClose)
			}
		case *ast.CallExpression:
			// rules/tooling/formatter.md — §11(2), §17(2) multiline argument lists.
			if node.ArgumentsOpen.Type == lexer.LPAREN {
				markGroupPair(node.ArgumentsOpen, CommaListOpen, CommaListClose)
			}
		case *ast.OkExpression:
			if node.ArgumentsOpen.Type == lexer.LPAREN {
				markGroupPair(node.ArgumentsOpen, CommaListOpen, CommaListClose)
			}
		case *ast.ErrExpression:
			if node.ArgumentsOpen.Type == lexer.LPAREN {
				markGroupPair(node.ArgumentsOpen, CommaListOpen, CommaListClose)
			}
		case *ast.NewExpression:
			if node.ArgumentsOpen.Type == lexer.LPAREN {
				markGroupPair(node.ArgumentsOpen, CommaListOpen, CommaListClose)
			}
		case *ast.SetLiteral:
			// grammar.md § 72A: a set literal is a comma list in braces; an
			// explicitly typed one keeps one space before its brace.
			if node.Open.Type == lexer.LBRACE && node.Close.Type == lexer.RBRACE && !node.Invalid {
				if node.Type != nil {
					mark(node.Open, SpacedBefore)
				}
				if len(node.Elements) == 0 {
					if node.Type != nil {
						mark(node.Close, EmptyCollectionLiteralClose)
					}
				} else {
					markGroupPair(node.Open, CommaListOpen, CommaListClose)
				}
			}
		case *ast.ArrayLiteral:
			// rules/tooling/formatter.md — §11(2) multiline collection elements.
			if node.Token.Type == lexer.LBRACKET {
				markGroupPair(node.Token, CommaListOpen, CommaListClose)
			}
		case *ast.StructLiteral:
			if node.Open.Type == lexer.LBRACE {
				// A typed aggregate literal reads `Point { X: 1 }` (§ 15(2)).
				if node.Type != nil {
					mark(node.Open, SpacedBefore)
				}
				markGroupPair(node.Open, CommaListOpen, CommaListClose)
			}
		case *ast.SwitchCase:
			if node.Body == nil || node.ColonToken.Type != lexer.COLON {
				break
			}
			mark(node.ColonToken, SwitchCaseColon)
			if !node.Default && len(node.Items) > 0 && node.Token.Type == lexer.CASE {
				mark(node.Token, SpacedKeyword)
			}
			for index := 1; index < len(node.Items); index++ {
				markPreviousToken(switchCaseItemToken(node.Items[index]), lexer.COMMA, SwitchCaseSeparator)
			}
		case *ast.WhileStatement:
			if isStateQueryCondition(node.Condition) && node.Body != nil && node.Body.Token.Type == lexer.LBRACE {
				mark(node.Body.Token, AvailabilityBlockOpen)
			}
			if node.Body != nil && node.ConditionOpen.Type == lexer.LPAREN && node.ConditionClose.Type == lexer.RPAREN {
				mark(node.ConditionOpen, RedundantControlConditionDelimiter)
				mark(node.ConditionClose, RedundantControlConditionDelimiter)
			}
		case *ast.SwitchStatement:
			if node.Subject != nil && node.SubjectOpen.Type == lexer.LPAREN && node.SubjectClose.Type == lexer.RPAREN {
				mark(node.SubjectOpen, RedundantControlConditionDelimiter)
				mark(node.SubjectClose, RedundantControlConditionDelimiter)
			}
		case *ast.RangeExpression:
			if node.Token.Type == lexer.RANGE || node.Token.Type == lexer.RANGE_EXCLUSIVE {
				switch {
				case node.Start == nil && node.End != nil:
					mark(node.Token, RangeOperatorOpenStart)
				case node.End == nil && node.Start != nil:
					mark(node.Token, RangeOperatorOpenEnd)
				default:
					mark(node.Token, RangeOperator)
				}
			}
		case *ast.SliceExpression:
			if node.RangeToken.Type == lexer.RANGE || node.RangeToken.Type == lexer.RANGE_EXCLUSIVE {
				mark(node.RangeToken, RangeOperator)
			}
		case *ast.ForStatement:
			if node.Step != nil && node.StepToken.Type == lexer.IDENT && node.StepToken.Lexeme == "step" {
				mark(node.StepToken, RangeStepKeyword)
			}
		case *ast.StructField:
			if node.Type != nil && !node.Type.Invalid {
				// § 9(8a): the colon binds to its field name like every
				// other declaration colon.
				markPreviousToken(node.Type.Token, lexer.COLON, DeclarationColon)
				markPreviousToken(node.Type.Token, lexer.COLON, StructFieldColon)
				mark(node.Type.Token, StructFieldTypeStart)
				// ffi.md § 20: `bit[N]` stands one space after the C base type
				// and binds to its width.
				if width := node.Bitfield; width != nil && width.EndToken.Type == lexer.RBRACKET {
					mark(width.Token, SpacedBefore)
					markIndex(nextTokenAtDepth(width.Token, func(typ lexer.TokenType) bool { return typ == lexer.LBRACKET }), LayoutModifierArgumentOpen)
				}
				markLayoutModifiers(node.LayoutModifiers, false)
				if node.TagToken.Type == lexer.RAW_STRING {
					mark(node.TagToken, StructFieldTag)
				}
			}
		case *ast.EnumValue:
			// The default marker belongs to this member, including recovered
			// colon initializers; it is not a switch/default body label.
			// Rules: rules/declarations/enums.md — §§5,8.2;
			// rules/tooling/formatter.md — §§6,15(4).
			if !node.Invalid && node.Default {
				mark(node.DefaultToken, SpacedBefore)
			}
			if !node.Invalid && node.Initializer != nil && node.InitializerToken.Type == lexer.ASSIGN {
				mark(node.InitializerToken, EnumValueAssignment)
			}
		}
	})
}

func switchCaseItemToken(item ast.SwitchCaseItem) lexer.Token {
	switch item := item.(type) {
	case *ast.SwitchValueCase:
		return item.Token
	case *ast.SwitchRangeCase:
		return item.Token
	case *ast.SwitchRelationalCase:
		return item.Token
	default:
		return lexer.Token{}
	}
}

type concreteTokenKey struct {
	line   int
	column int
	typ    lexer.TokenType
}

func keyForToken(token lexer.Token) concreteTokenKey {
	return concreteTokenKey{line: token.Line, column: token.Column, typ: token.Type}
}

func appendUniqueRole(roles []Role, role Role) []Role {
	for _, candidate := range roles {
		if candidate == role {
			return roles
		}
	}
	return append(roles, role)
}

func visitProgramNodes(program *ast.Program, visitNode func(any)) {
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		if !value.IsValid() {
			return
		}
		if value.Kind() == reflect.Interface {
			if !value.IsNil() {
				visit(value.Elem())
			}
			return
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return
			}
			if value.CanInterface() {
				visitNode(value.Interface())
			}
			if value.Type().Elem().PkgPath() == "sec/internal/ast" {
				visit(value.Elem())
			}
			return
		}
		switch value.Kind() {
		case reflect.Struct:
			if value.Type().PkgPath() != "sec/internal/ast" {
				return
			}
			for index := 0; index < value.NumField(); index++ {
				visit(value.Field(index))
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				visit(value.Index(index))
			}
		}
	}
	visit(reflect.ValueOf(program))
}

// isStateQueryCondition reports a condition that ends in a contextual state
// word, whose following body brace must stay separated from it.
//
// Rules:
//   - rules/tooling/formatter.md — § 8(1) braces on the construct header line, § 18 "Control flow"
//   - rules/declarations/unions.md — §8 "`is` tests for union state and active variant"
//   - rules/memory/ownership.md — §21 "is available and is not available"
//   - rules/platform/ffi.md — §11 "is null"
func isStateQueryCondition(condition ast.Expression) bool {
	switch condition.(type) {
	case *ast.AvailabilityExpression, *ast.StateTestExpression, *ast.NullTestExpression:
		return true
	}
	return false
}

// isAssignmentOperatorToken reports the statement assignment operators.
//
// Rules:
//   - rules/foundations/operators.md — assignment is not part of expression precedence
func isAssignmentOperatorToken(typ lexer.TokenType) bool {
	switch typ {
	case lexer.ASSIGN, lexer.MOVE_ASSIGN, lexer.PLUS_ASSIGN, lexer.MINUS_ASSIGN,
		lexer.ASTERISK_ASSIGN, lexer.SLASH_ASSIGN, lexer.PERCENT_ASSIGN,
		lexer.BIT_AND_ASSIGN, lexer.BIT_OR_ASSIGN, lexer.BIT_XOR_ASSIGN,
		lexer.SHIFT_LEFT_ASSIGN, lexer.SHIFT_RIGHT_ASSIGN:
		return true
	}
	return false
}

// typeDeclarationContracts flattens a parsed sequential contract conjunction
// in source order.
//
// Rule: rules/foundations/grammar.md — "Type contracts" (sequential contracts).
func typeDeclarationContracts(contract ast.Contract) []ast.Contract {
	if contract == nil {
		return nil
	}
	if list, ok := contract.(*ast.ContractList); ok {
		return list.Contracts
	}
	return []ast.Contract{contract}
}

// contractSpacingToken returns the contract's leading word and whether an
// operand follows it on the contract's own grammar.
//
// Rule: rules/foundations/grammar.md — "Type contracts".
func contractSpacingToken(contract ast.Contract) (lexer.Token, bool) {
	switch contract := contract.(type) {
	case *ast.RangeContract:
		return contract.Token, contract.Min != nil
	case *ast.MembershipContract:
		return contract.Token, true
	case *ast.MarkerContract:
		return contract.Token, contract.Value != nil
	case *ast.RegexContract:
		return contract.Token, contract.Pattern != nil
	default:
		return lexer.Token{}, false
	}
}

// isSimpleNamedTypeDeclaration reports whether a type declaration is a single
// line named type over an existing type, without generics, aggregate bodies,
// variants, or implements clauses.
//
// Rules:
//   - rules/tooling/formatter.md — §7(6) "Adjacent simple named-type declarations"
//   - rules/types/types.md — named type declarations
func isSimpleNamedTypeDeclaration(node *ast.TypeDeclStatement) bool {
	return node.Name != nil && len(node.GenericParameters) == 0 && node.BaseType != nil && !node.BaseType.Invalid &&
		node.StructType == nil && node.RegisterType == nil && !node.Union && len(node.Variants) == 0 &&
		len(node.UnionVariants) == 0 && len(node.Implements) == 0 && node.AssignedType == nil
}

// typeReferenceFirstToken returns the first source token of a type reference.
// Postfix sequence types (`int[2]`, `byte[]`) retain their bracket as Token, so
// the first token is that of their element type.
//
// Rule: rules/foundations/grammar.md — TypeReference and TypeSuffixes.
func typeReferenceFirstToken(typ *ast.TypeReference) lexer.Token {
	for typ != nil && !typ.Ref && typ.Token.Type == lexer.LBRACKET && typ.ElementType != nil {
		typ = typ.ElementType
	}
	if typ == nil {
		return lexer.Token{}
	}
	return typ.Token
}

// markUnitAnnotation marks the `<` before and the `>` after a unit
// expression, found from its token span on the concrete tape (the AST
// offsets of a fresh parse, which the role pass runs on).
// Rules: rules/tooling/formatter.md — § 22(8)–(9).
func (d *Document) markUnitAnnotation(unit *ast.UnitExpression) {
	value := reflect.ValueOf(unit)
	span := Span{Start: verticalNodeStart(value), End: continuationExpressionTokenEnd(value)}
	if span.Start < 0 || span.End <= span.Start {
		return
	}
	first := sort.Search(len(d.Elements), func(i int) bool { return d.Elements[i].Span.Start >= span.Start })
	open := first - 1
	for open >= 0 && d.Elements[open].Kind == Whitespace {
		open--
	}
	close := d.elementEndingAt(span.End) + 1
	for close < len(d.Elements) && d.Elements[close].Kind == Whitespace {
		close++
	}
	if open < 0 || close >= len(d.Elements) || d.Elements[open].Kind != Token || d.Elements[close].Kind != Token ||
		d.Elements[open].Token.Type != lexer.LT || d.Elements[close].Token.Type != lexer.GT {
		return
	}
	d.Elements[open].Roles = appendUniqueRole(d.Elements[open].Roles, UnitAnnotationOpen)
	d.Elements[close].Roles = appendUniqueRole(d.Elements[close].Roles, UnitAnnotationClose)
}

// postfixDelimiter returns the delimiter that a call, an index or a slice
// attaches to the expression before it.
// Rules: rules/foundations/operators.md — § 105(4); rules/tooling/formatter.md — § 6.
func postfixDelimiter(node any) (lexer.Token, bool) {
	var open lexer.Token
	switch node := node.(type) {
	case *ast.CallExpression:
		open = node.ArgumentsOpen
	case *ast.OkExpression:
		open = node.ArgumentsOpen
	case *ast.ErrExpression:
		open = node.ArgumentsOpen
	case *ast.IndexExpression:
		open = node.Token
	case *ast.SliceExpression:
		open = node.Token
	}
	return open, open.Type == lexer.LPAREN || open.Type == lexer.LBRACKET
}

// stateTestWord returns the contextual `is` of a state test and whether `not`
// follows it.
// Rules: rules/foundations/operators.md — §§ 10.4, 105, 106(4).
func stateTestWord(node any) (lexer.Token, bool, bool) {
	var word lexer.Token
	negated := false
	switch node := node.(type) {
	case *ast.StateTestExpression:
		word, negated = node.Token, node.Negated
	case *ast.NullTestExpression:
		word, negated = node.Token, node.Negated
	case *ast.OptionBindingTestExpression:
		word, negated = node.Token, node.Negated
	case *ast.IfStatement:
		if node.OptionBinding != nil {
			word = node.OptionBinding.IsToken
		}
	case *ast.MatchExpression:
		if node.OptionAbsenceTest {
			word, negated = node.Token, node.OptionAbsenceNegated
		}
	}
	return word, negated, word.Lexeme == "is"
}
