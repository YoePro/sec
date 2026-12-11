package sema

import "sec/internal/ast"

// discardableValue checks only proven possible active payloads. Type-only
// discardability remains the default; no variant proof is invented for an
// arbitrary call, aliased field, borrowed referent or unknown generic value.
// knownVariantTest owns proof validity, including mutations and call epochs.
// Rules: rules/control-flow/discard.md — §§16(8–9),17–18;
// rules/declarations/unions.md — §8.3; rules/errors/errorhandling.md — §17.
func (a *Analyzer) discardableValue(expr ast.Expression, typ Type) bool {
	if a.isDiscardable(typ) {
		return true
	}
	if identifier, ok := expr.(*ast.Identifier); ok && typ.Kind == ResultType {
		if symbol, exists := a.symbols.lookup(identifier.Value); exists && !symbol.Mutable && symbol.ResultDiscardable && sameConcreteType(symbol.Type, typ) {
			return true
		}
	}
	if plan, known := a.resolvedUnionConstructions[expr]; known && sameConcreteType(plan.UnionType, typ) {
		// Named fields are evaluated in source order but have declaration
		// indices; use the typed preparation rather than pairing AST arguments.
		for _, operand := range plan.PayloadPreparation {
			if !a.isDiscardable(operand.Type) && (operand.Defaulted || operand.Source == nil || !a.discardableValue(operand.Source, operand.Type)) {
				return false
			}
		}
		return true
	}
	variants := provableMatchVariants(typ)
	if len(variants) == 0 {
		return false
	}
	constructed := a.constructedVariantOf(expr, typ)
	identifier, binding := expr.(*ast.Identifier)
	possible := false
	for _, name := range variants {
		if constructed != "" && constructed != name {
			continue
		}
		if binding {
			if holds, known := a.knownVariantTest(identifier.Value, name); known && !holds {
				continue
			}
		}
		possible = true
		payloads, valid := discardVariantPayloads(typ, name)
		if !valid {
			return false
		}
		arguments := []ast.Expression(nil)
		if constructed == name {
			switch value := expr.(type) {
			case *ast.OkExpression:
				arguments = []ast.Expression{value.Value}
			case *ast.ErrExpression:
				arguments = []ast.Expression{value.Value}
			case *ast.CallExpression:
				arguments = value.Arguments
			}
		}
		for i, payload := range payloads {
			if a.isDiscardable(payload) {
				continue
			}
			if i >= len(arguments) || arguments[i] == nil || !a.discardableValue(arguments[i], payload) {
				return false
			}
		}
	}
	// An inconsistent or empty proof set must never prove discardability.
	return possible
}

// discardVariantPayloads reads the already resolved payload types, without
// treating generic identity arguments as active owned payloads. Unknown shapes
// retain the conservative type-only result rather than becoming empty variants.
// Rules: rules/control-flow/discard.md — §§16–18;
// rules/types/types.md — recursive discardability.
func discardVariantPayloads(typ Type, name string) ([]Type, bool) {
	if typ.Kind == ResultType {
		if len(typ.TypeArgs) != 2 {
			return nil, false
		}
		switch name {
		case "Ok":
			return []Type{typ.TypeArgs[0]}, true
		case "Err":
			return []Type{typ.TypeArgs[1]}, true
		}
		return nil, false
	}
	if typ.Kind != UnionType {
		return nil, false
	}
	for _, variant := range typ.UnionVariants {
		if variant.Name != name {
			continue
		}
		var payloads []Type
		if variant.Payload != nil {
			payloads = append(payloads, *variant.Payload)
		}
		for _, field := range variant.PayloadFields {
			payloads = append(payloads, field.Type)
		}
		return payloads, true
	}
	return nil, false
}
