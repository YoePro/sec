package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// checkUnionPayloadFields resolves named fields and defaults and rejects
// invalid payload ownership before the outer construction can commit.
// Rules: rules/declarations/unions.md — payload construction;
// rules/memory/copy_move.md — §§10.4,12; rules/types/default_values.md — "Diagnostics".
func (a *Analyzer) checkUnionPayloadFields(unionType Type, variant UnionVariant, expr *ast.StructLiteral, token lexer.Token) bool {
	valid := true
	expected := map[string]StructField{}
	for _, field := range variant.PayloadFields {
		expected[field.Name] = field
	}

	seen := map[string]lexer.Token{}
	for _, field := range expr.Fields {
		if field != nil && field.Spread {
			a.addErrorAtToken(field.Token, "spread is not supported in union payload literals")
			valid = false
			continue
		}
		if field == nil || field.Name == nil {
			valid = false
			continue
		}
		name := field.Name.Value
		if _, exists := seen[name]; exists {
			a.addErrorAtToken(field.Name.Token, "duplicate payload field %s for %s.%s", name, typeDisplayName(unionType), variant.Name)
			valid = false
			continue
		}
		seen[name] = field.Name.Token

		expectedField, ok := expected[name]
		if !ok {
			a.addErrorAtToken(field.Name.Token, "unknown payload field %s for %s.%s", name, typeDisplayName(unionType), variant.Name)
			valid = false
			continue
		}

		if field.SynthesizedDefault && needsCompactArenaDefault(DefaultValueOf(expectedField.Type)) {
			if _, exists := a.compactArenaDefaults[field.Value]; !exists {
				field.Value = a.defaultExpression(DefaultValueOf(expectedField.Type), expectedField.Type, token)
			}
		}
		if !a.checkUnionPayloadOperand(unionType, variant, name, field.Value, expectedField.Type) {
			valid = false
		}
	}

	for _, field := range variant.PayloadFields {
		if _, supplied := seen[field.Name]; supplied {
			continue
		}
		resolution := DefaultValueOf(field.Type)
		value := a.defaultExpression(resolution, field.Type, token)
		if value == nil {
			start := len(a.errors)
			// rules/types/default_values.md, "Diagnostics": types.no-default-value
			// unless the cause is an ambiguous nearest-to-zero tie.
			if id, help, reason, ambiguous := noDefaultDiagnostic(field.Type); ambiguous {
				a.addErrorAtTokenWithMetadata(token, id, "initialize the payload field explicitly or "+help, "missing payload field %s for %s.%s because %s", field.Name, typeDisplayName(unionType), variant.Name, reason)
			} else {
				a.addErrorAtTokenWithMetadata(token, diagnostics.TypeNoDefaultValue, "initialize the payload field explicitly", "missing payload field %s for %s.%s because %s has no default value", field.Name, typeDisplayName(unionType), variant.Name, typeDisplayName(field.Type))
			}
			a.relateMissingDefault(start, field.Type, field.Token)
			valid = false
			continue
		}
		expr.Fields = append(expr.Fields, &ast.StructLiteralField{Token: token, Name: &ast.Identifier{Token: field.Token, Value: field.Name}, Value: value, SynthesizedDefault: true})
	}
	return valid
}

// resolveResultValueInitializer checks contextual Ok/Err payloads as owning
// construction, preserving explicit transfers and rejecting implicit ones.
// Rules: rules/errors/errorhandling.md — §5 "Ok and Err";
// rules/memory/copy_move.md — §§9.2,10.3(1–4),12.1(2–3).
func (a *Analyzer) resolveResultValueInitializer(resultType Type, expr ast.Expression) (Type, bool) {
	if len(resultType.TypeArgs) != 2 {
		return Type{Kind: InvalidType}, false
	}
	var payload ast.Expression
	var expected Type
	var name string
	switch expr := expr.(type) {
	case *ast.OkExpression:
		payload, expected, name = expr.Value, resultType.TypeArgs[0], "Ok"
	case *ast.ErrExpression:
		payload, expected, name = expr.Value, resultType.TypeArgs[1], "Err"
	default:
		return Type{}, false
	}
	if payload == nil {
		if name == "Ok" && expected.Kind == VoidType {
			return resultType, true
		}
		a.addErrorAtToken(expressionToken(expr), "%s requires a payload of type %s", name, typeDisplayName(expected))
		return Type{Kind: InvalidType}, true
	}
	valueType, _ := a.inferOwningConstructionValue(payload, expected)
	if valueType.Kind == InvalidType {
		return valueType, true
	}
	if a.rejectImplicitBorrow(expected, valueType, payload) {
		return Type{Kind: InvalidType}, true
	}
	if !a.canInitialize(expected, valueType, payload) {
		a.addTypeMismatchError(expressionToken(payload), expected, valueType, payload, "cannot initialize %s with %s(%s)", typeDisplayName(resultType), name, typeDisplayName(valueType))
		return Type{Kind: InvalidType}, true
	}
	if !a.validateOwningConstructionSource(payload, TransferSiteConstruction) {
		return Type{Kind: InvalidType}, true
	}
	return resultType, true
}

// checkUnionPayloadOperand applies one typed-initialization and ownership rule
// to named and unnamed payloads. The AST container selects operands only; it
// cannot change copying, explicit moves, terminal returns or source validity.
// Rules: rules/declarations/unions.md §§5.2–5.4,7.8;
// rules/memory/copy_move.md §§9–10; rules/memory/ownership.md §17.
func (a *Analyzer) checkUnionPayloadOperand(owner Type, variant UnionVariant, field string, value ast.Expression, expected Type) bool {
	before := len(a.errors)
	actual, _ := a.inferOwningConstructionValue(value, expected)
	if actual.Kind == InvalidType || len(a.errors) != before {
		return false
	}
	if a.rejectImplicitBorrow(expected, actual, value) {
		return false
	}
	if !a.canInitialize(expected, actual, value) {
		if field == "" {
			if !a.reportCallableRequirementErasure(expressionToken(value), expected, actual, value, "%s variant %s.%s payload must be %s, got %s", sumSourceKind(owner), typeDisplayName(owner), variant.Name, typeDisplayName(expected), typeDisplayName(actual)) &&
				!a.reportCallableCopyErasure(expressionToken(value), expected, actual, value, "%s variant %s.%s payload must be %s, got %s", sumSourceKind(owner), typeDisplayName(owner), variant.Name, typeDisplayName(expected), typeDisplayName(actual)) {
				a.addTaskCategoryError(expressionToken(value), owner, "%s variant %s.%s payload must be %s, got %s", sumSourceKind(owner), typeDisplayName(owner), variant.Name, typeDisplayName(expected), typeDisplayName(actual))
			}
		} else {
			a.addTypeMismatchError(expressionToken(value), expected, actual, value, "payload field %s for %s.%s must be %s, got %s", field, typeDisplayName(owner), variant.Name, typeDisplayName(expected), typeDisplayName(actual))
		}
		return false
	}
	if a.checkCompileTimeContractExpression(expected, value) {
		return false
	}
	return a.validateOwningConstructionSource(value, TransferSiteConstruction) && a.commitConstructionMove(value, actual)
}

// commitConstructionMove makes a moved field or payload source unavailable
// before the next operand is evaluated, so one Place cannot initialize two
// owners of the same aggregate.
// Rules: rules/memory/copy_move.md §§9.2,10; rules/memory/destruction.md §14.2.
func (a *Analyzer) commitConstructionMove(value ast.Expression, typ Type) bool {
	if source, explicit := explicitMoveArgument(value); explicit {
		a.markExplicitMoveSource(source.Right)
		return true
	}
	if a.terminalReturnDepth == 0 || !requiresOwnershipTransfer(typ) {
		return true
	}
	if a.rejectVariadicPackElementReturn(value, typ) || a.rejectImplicitIndexedReturnExtraction(value, typ) {
		return false
	}
	if _, reusable := a.resolvePlace(value); !reusable {
		return true
	}
	if !a.validateNamedOwnershipSource(ast.OwnershipMove, value, expressionToken(value), false, false, TransferSiteConstruction) {
		return false
	}
	a.markMoveSource(value)
	return true
}

// visitUnionOwnershipOperands follows the selected constructor's typed source
// edges, shared by move/resource transfer and terminal-return validation. It
// uses the accepted registry before final action freezing, never call spelling
// or constructor AST shape; ordinary calls are opaque to this traversal.
// Rules: rules/declarations/unions.md §§5,7.8;
// rules/memory/ownership.md §17;
// rules/corrections/applied/return-context-ownership-forwarding-correction-20260903.md §1.
func (a *Analyzer) visitUnionOwnershipOperands(expr ast.Expression, visit func(ast.Expression) bool) (bool, bool) {
	plan, known := a.resolvedUnionConstructions[expr]
	if !known {
		return false, false
	}
	changed := false
	for _, operand := range plan.PayloadPreparation {
		if !operand.Defaulted && visit(operand.Source) {
			changed = true
		}
	}
	return changed, true
}
