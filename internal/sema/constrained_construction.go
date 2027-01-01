package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// constantArrayElements bounds how many elements of a compact array source, a
// range segment or a fill, are written out to decide a contract at compile
// time; a longer one is checked at run time.
const constantArrayElements = 4096

// ResolvedConstrainedConstructionOf returns the contract plan of a literal,
// variant or fill that builds a value of a constrained type from its parts. A
// construction decided at compile time has no run-time predicate.
// Rules: rules/types/contracts.md — § 5(4).
func (a *Analyzer) ResolvedConstrainedConstructionOf(expr ast.Expression) (ResolvedNamedContractConversion, bool) {
	if a == nil || expr == nil {
		return ResolvedNamedContractConversion{}, false
	}
	plan, ok := a.constrainedConstructions[expr]
	if !ok {
		return ResolvedNamedContractConversion{}, false
	}
	plan.Predicates = cloneContractPredicates(plan.Predicates)
	plan.ContractProofs = append([]ResolvedContractProof(nil), plan.ContractProofs...)
	return plan, true
}

// recordConstrainedConstruction validates the value expr builds for typ: a
// known value now, any other value by checks that run before the value is used.
// It reports a known violation.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1)–(3), 13.1; rules/errors/panic.md — ContractFailure.
func (a *Analyzer) recordConstrainedConstruction(expr ast.Expression, typ Type) bool {
	delete(a.constrainedConstructions, expr)
	carrier := a.namedRepresentation(typ)
	if len(typ.GenericParameters) != 0 || !hasContracts(typ) || payloadlessUnion(carrier) {
		return false
	}
	if _, fixed := FixedArrayLength(carrier); carrier.Kind == ArrayType && !fixed {
		return false
	}
	// The probe analysis does not know every membership value yet; its executor
	// checks the value it builds.
	value, known := a.constructionConstant(expr, typ)
	known = known && !a.cteProbe
	if known && a.rejectAggregateViolation(typ, expr, value) {
		return true
	}
	plan := ResolvedNamedContractConversion{SourceType: carrier, CarrierType: carrier, TargetType: typ, ErrorType: a.types["ContractError"]}
	if !known {
		a.completeAggregateContractPlan(&plan)
	}
	plan.ContractProofs = namedContractProofs(plan, nil)
	if known {
		for index := range plan.ContractProofs {
			plan.ContractProofs[index].Class, plan.ContractProofs[index].Unavailable = ContractProvenTrue, ""
		}
	}
	if a.constrainedConstructions == nil {
		a.constrainedConstructions = map[ast.Expression]ResolvedNamedContractConversion{}
	}
	a.constrainedConstructions[expr] = plan
	if a.checkedConstruction(expr) {
		a.recordContractCheckEffect(expressionToken(expr), "this value", typ)
	}
	return false
}

// checkedConstruction reports a construction whose value a run-time check may
// reject.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1).
func (a *Analyzer) checkedConstruction(expr ast.Expression) bool {
	return len(a.constrainedConstructions[expr].Predicates) != 0
}

// appendConstructionPoint adds the contract failure of a construction whose
// value is checked at run time.
// Rules: rules/types/contracts.md — §§ 5(4), 12(3); rules/errors/runtime_checks.md — "What try converts".
func (a *Analyzer) appendConstructionPoint(points []TryFailurePoint, node ast.Expression) []TryFailurePoint {
	if !a.checkedConstruction(node) {
		return points
	}
	return append(points, TryFailurePoint{Kind: TryFailureContract, ErrorType: a.types["ContractError"], Expression: node, Token: expressionToken(node)})
}

// rejectAggregateViolation reports a known value that breaks a contract of typ.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1).
func (a *Analyzer) rejectAggregateViolation(typ Type, expr ast.Expression, value DefaultConstant) bool {
	contract, violated := firstViolatedContract(typ, value)
	if !violated {
		return false
	}
	token := expressionToken(expr)
	for _, err := range a.errors {
		if (err.ID == diagnostics.ValueViolatesContract || err.ID == diagnostics.CompileTimeEvaluationFailed) && err.File == token.File && err.Line == token.Line && err.Column == token.Column {
			return true
		}
	}
	a.addContractError(token, contract, diagnostics.ValueViolatesContract, "use a value satisfying every contract of the named type",
		"value %s violates %s contract %s", expr.String(), contractProofKind(contract), typeDisplayName(typ))
	return true
}

// constantAggregateConversion decides an explicit conversion of a known struct,
// array or payload-union value into a constrained type. known reports that no
// run-time check remains.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1).
func (a *Analyzer) constantAggregateConversion(target Type, expr ast.Expression) (value DefaultConstant, known bool) {
	if a.cteProbe || target.Kind != ArrayType && !aggregateMembershipType(target) {
		return DefaultConstant{}, false
	}
	return a.constructionConstant(expr, a.namedRepresentation(target))
}

// completeAggregateContractPlan resolves the run-time checks of a struct, fixed
// array or payload-union value: membership through the type's own equality, and
// unique over the direct elements of an array. A length the type fixes needs
// no check.
// Rules: rules/types/contracts.md — §§ 5(3)–(4), 9(4), 9(8).
func (a *Analyzer) completeAggregateContractPlan(plan *ResolvedNamedContractConversion) {
	for index, contract := range plan.TargetType.Contracts {
		if plan.Unavailable != "" {
			return
		}
		single := plan.TargetType
		single.Contracts = []Contract{contract}
		if fixedArrayContractsDecided(single) {
			continue
		}
		predicate, unavailable := a.aggregateContractPredicate(plan.TargetType, index)
		plan.Unavailable = unavailable
		plan.Predicates = append(plan.Predicates, predicate)
	}
}

// aggregateContractPredicate resolves one run-time check of an aggregate. The
// members of a membership list are resolved construction trees, so a consumer
// can compare a value with them part by part.
// Rules: rules/types/contracts.md — §§ 5(3), 5(5), 9(8).
func (a *Analyzer) aggregateContractPredicate(typ Type, index int) (ResolvedContractPredicate, string) {
	predicate := resolvedContractPredicate(typ, index)
	carrier := a.namedRepresentation(typ)
	switch contract := typ.Contracts[index].(type) {
	case MembershipContract:
		predicate.Kind = "In"
		part, unavailable := a.equalityPart(0, "value", carrier, 0)
		if unavailable != "" {
			return predicate, "membership of " + typeDisplayName(typ) + " through " + unavailable
		}
		predicate.Equality = &part
		for _, member := range contract.Values {
			predicate.Members = append(predicate.Members, explicitDefaultResolution(carrier, member))
		}
		return predicate, ""
	case MarkerContract:
		if contract.Name == "unique" && carrier.Kind == ArrayType && carrier.Element != nil {
			predicate.Kind = "Unique"
			if part, unavailable := a.equalityPart(0, "element", *carrier.Element, 0); unavailable == "" {
				predicate.Equality = &part
			}
			return predicate, ""
		}
	}
	predicate.Kind = contractProofKind(typ.Contracts[index])
	return predicate, predicate.Kind + " contract of " + typeDisplayName(typ)
}

// constructionConstant evaluates a construction whose every part is known. It
// runs no source function and never guesses: an unknown part makes the whole
// value unknown.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1); rules/compiler/compile_time_evaluation.md — semantic constants.
func (a *Analyzer) constructionConstant(expr ast.Expression, typ Type) (DefaultConstant, bool) {
	unknown := DefaultConstant{}
	if union, ok := a.resolvedUnionConstructions[expr]; ok && typ.Kind == UnionType {
		return a.variantConstant(union, typ)
	}
	switch node := expr.(type) {
	case *ast.ArrayLiteral:
		if typ.Kind != ArrayType || typ.Element == nil {
			return unknown, false
		}
		aggregate := &CompileTimeAggregate{Type: typ}
		for _, element := range node.Elements {
			if segment, ranged := element.(*ast.RangeExpression); ranged {
				if !a.appendRangeConstants(aggregate, segment, *typ.Element) {
					return unknown, false
				}
				continue
			}
			value, known := a.constructionConstant(element, *typ.Element)
			if !known {
				return unknown, false
			}
			aggregate.Elements = append(aggregate.Elements, value)
		}
		return DefaultConstant{Kind: ArrayType, Aggregate: aggregate}, true
	case *ast.CallExpression:
		length, fixed := FixedArrayLength(typ)
		if !a.fixedArrayFillCalls[node] || !fixed || len(node.Arguments) != 1 || length.Cmp(big.NewInt(constantArrayElements)) > 0 {
			break
		}
		value, known := a.constructionConstant(node.Arguments[0], *typ.Element)
		if !known {
			return unknown, false
		}
		aggregate := &CompileTimeAggregate{Type: typ}
		for range length.Int64() {
			aggregate.Elements = append(aggregate.Elements, value)
		}
		return DefaultConstant{Kind: ArrayType, Aggregate: aggregate}, true
	case *ast.StructLiteral:
		plan, ok := a.resolvedStructLiteralPlans[node]
		if !ok || !plan.FullyInitialized {
			return unknown, false
		}
		return a.structConstant(plan)
	case *ast.SpreadExpression, *ast.RangeExpression:
		return unknown, false
	}
	if typ.Kind == StructType || typ.Kind == UnionType || typ.Kind == ArrayType {
		return unknown, false
	}
	value, outcome := a.semanticCompileTimeConstantVisiting(expr, map[string]bool{}, typ)
	return value, outcome == compileTimeEvaluated
}

// appendRangeConstants writes out the values of a short range segment.
// Rules: rules/collections/collections.md — § 5.5 "Array literals"; rules/types/contracts.md — § 12(1).
func (a *Analyzer) appendRangeConstants(aggregate *CompileTimeAggregate, segment *ast.RangeExpression, element Type) bool {
	low, lowKnown := a.integerConstantValue(segment.Start)
	high, highKnown := a.integerConstantValue(segment.End)
	if !lowKnown || !highKnown {
		return false
	}
	if !segment.Exclusive {
		high = new(big.Int).Add(high, big.NewInt(1))
	}
	if new(big.Int).Sub(high, low).Cmp(big.NewInt(constantArrayElements)) > 0 {
		return false
	}
	for value := new(big.Int).Set(low); value.Cmp(high) < 0; value = new(big.Int).Add(value, big.NewInt(1)) {
		aggregate.Elements = append(aggregate.Elements, DefaultConstant{Kind: element.Kind, Lexeme: value.String(), Integer: value})
	}
	return true
}

// structConstant evaluates a struct literal from its resolved plan: written
// fields, spread fields and omitted fields with their defaults.
// Rules: rules/types/contracts.md — § 5(4); rules/declarations/struct.md — omitted fields.
func (a *Analyzer) structConstant(plan ResolvedStructLiteralPlan) (DefaultConstant, bool) {
	entries := map[int]ast.Expression{}
	for _, entry := range plan.Entries {
		entries[entry.SourceIndex] = entry.Expression
	}
	aggregate := &CompileTimeAggregate{Type: plan.StructType, Fields: map[string]DefaultConstant{}}
	for _, field := range plan.FinalFields {
		var value DefaultConstant
		known := false
		switch field.SourceKind {
		case StructFieldSourceDefault:
			value, known = a.resolvedDefaultConstant(field.Default, field.FieldType)
		case StructFieldSourceExplicit:
			value, known = a.constructionConstant(entries[field.SourceEntryIndex], field.FieldType)
		case StructFieldSourceSpread:
			spread, whole := a.constructionConstant(entries[field.SourceEntryIndex], plan.StructType)
			if whole && spread.Aggregate != nil {
				value, known = spread.Aggregate.Fields[field.FieldName]
			}
		}
		if !known {
			return DefaultConstant{}, false
		}
		aggregate.Names = append(aggregate.Names, field.FieldName)
		aggregate.Fields[field.FieldName] = value
	}
	return DefaultConstant{Kind: StructType, Aggregate: aggregate}, true
}

// variantConstant evaluates the construction of one union variant.
// Rules: rules/types/contracts.md — § 5(4); rules/declarations/unions.md — § 5.
func (a *Analyzer) variantConstant(plan ResolvedUnionConstruction, typ Type) (DefaultConstant, bool) {
	value := variantValue(typ, plan.VariantName, nil)
	fields := &CompileTimeAggregate{Fields: map[string]DefaultConstant{}}
	for _, operand := range plan.PayloadPreparation {
		var part DefaultConstant
		var known bool
		if operand.Default != nil {
			part, known = a.resolvedDefaultConstant(*operand.Default, operand.Type)
		} else {
			part, known = a.constructionConstant(operand.Source, operand.Type)
		}
		if !known {
			return DefaultConstant{}, false
		}
		if plan.Kind == ResolvedUnionVariantSingle {
			value.Aggregate.Payload = &part
			return value, true
		}
		fields.Names = append(fields.Names, operand.FieldName)
		fields.Fields[operand.FieldName] = part
	}
	if plan.Kind == ResolvedUnionVariantFields {
		value.Aggregate.Payload = &DefaultConstant{Kind: StructType, Aggregate: fields}
	}
	return value, true
}

// resolvedDefaultConstant is the value of a resolved default whose every part
// is already established.
// Rules: rules/types/default_values.md — §§ 31–33; rules/types/contracts.md — § 5(4).
func (a *Analyzer) resolvedDefaultConstant(resolution DefaultResolution, typ Type) (DefaultConstant, bool) {
	unknown := DefaultConstant{}
	switch resolution.Kind {
	case PrimitiveDefault, NamedDefault, RangeDefault, MembershipDefault, ExplicitTypeDefault, EnumDefault:
		value := resolution.Value
		established := value.Kind != "" || value.Integer != nil || value.Exact != nil || value.Lexeme != "" || value.Nominal.Owner != ""
		return value, established
	case StructDefault:
		aggregate := &CompileTimeAggregate{Type: typ, Fields: map[string]DefaultConstant{}}
		for _, field := range resolution.Fields {
			fieldType, _ := lookupStructField(typ, field.Name)
			value, known := a.resolvedDefaultConstant(field.Value, fieldType)
			if !known {
				return unknown, false
			}
			aggregate.Names = append(aggregate.Names, field.Name)
			aggregate.Fields[field.Name] = value
		}
		return DefaultConstant{Kind: StructType, Aggregate: aggregate}, true
	case ArrayDefault:
		length, fixed := FixedArrayLength(typ)
		if !fixed || typ.Element == nil || length.Cmp(big.NewInt(constantArrayElements)) > 0 {
			return unknown, false
		}
		aggregate := &CompileTimeAggregate{Type: typ}
		for index := range int(length.Int64()) {
			element := resolution.ArrayElementDefault
			if element == nil && index < len(resolution.Elements) {
				element = &resolution.Elements[index]
			}
			if element == nil {
				return unknown, false
			}
			value, known := a.resolvedDefaultConstant(*element, *typ.Element)
			if !known {
				return unknown, false
			}
			aggregate.Elements = append(aggregate.Elements, value)
		}
		return DefaultConstant{Kind: ArrayType, Aggregate: aggregate}, true
	case UnionDefault:
		value := variantValue(typ, resolution.Variant, nil)
		if resolution.Payload != nil {
			payload, known := a.resolvedDefaultConstant(*resolution.Payload, unionDefaultPayloadType(typ, resolution.Variant))
			value.Aggregate.Payload = &payload
			return value, known
		}
		variant, _ := unionVariantByName(typ, resolution.Variant)
		if len(variant.PayloadFields) == 0 {
			return value, true
		}
		fields := &CompileTimeAggregate{Fields: map[string]DefaultConstant{}}
		for _, field := range resolution.Fields {
			fieldType, _ := unionPayloadFieldType(variant, field.Name)
			part, known := a.resolvedDefaultConstant(field.Value, fieldType)
			if !known {
				return unknown, false
			}
			fields.Names = append(fields.Names, field.Name)
			fields.Fields[field.Name] = part
		}
		value.Aggregate.Payload = &DefaultConstant{Kind: StructType, Aggregate: fields}
		return value, true
	}
	return unknown, false
}
