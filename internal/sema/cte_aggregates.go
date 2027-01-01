package sema

import (
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema/membership"
)

// CompileTimeAggregate is a struct value during semantic CTE
// (compile_time_evaluation.md §§ 11, 20, 32): its struct type and field values
// in declaration order. Values are immutable once shared; a field write
// clones the aggregate first, which keeps Sec value semantics for copies.
type CompileTimeAggregate struct {
	Type   Type
	Names  []string
	Fields map[string]DefaultConstant
	// Variant and Payload hold an Option, Result or union value: the active
	// variant and its payload (nil for a payload-free variant such as None).
	Variant string
	Payload *DefaultConstant
	// Elements are a fixed array's values in index order
	// (compile_time_evaluation.md § 32).
	Elements []DefaultConstant
	// Owner is the logical identity of a value of a custom-free type
	// (cte_ownership.go); copies of the same value share it.
	Owner int
}

func (aggregate *CompileTimeAggregate) clone() *CompileTimeAggregate {
	copy := &CompileTimeAggregate{Type: aggregate.Type, Names: append([]string(nil), aggregate.Names...), Fields: make(map[string]DefaultConstant, len(aggregate.Fields)), Variant: aggregate.Variant, Payload: aggregate.Payload, Owner: aggregate.Owner, Elements: append([]DefaultConstant(nil), aggregate.Elements...)}
	for name, value := range aggregate.Fields {
		copy.Fields[name] = value
	}
	return copy
}

// structLiteral evaluates the entries of a struct literal in source order and
// assembles the final fields from Sema's construction plan, taking omitted
// fields from their resolved defaults.
func (x *cteExecutor) structLiteral(literal *ast.StructLiteral) (DefaultConstant, bool) {
	plan, ok := x.a.ResolvedStructLiteralPlanOf(literal)
	if !ok || !plan.FullyInitialized {
		x.fail(cteImplementationGap, literal.Token, "struct literal %s has no complete construction plan the compile-time evaluator can execute", literal.String())
		return DefaultConstant{}, false
	}
	if plan.StructType.ForeignUnion {
		// Reading another member than the stored one depends on the target's
		// bytes, which compile-time values do not have.
		x.fail(cteForbiddenEffect, literal.Token, "the C union %s has no compile-time value", typeDisplayName(plan.StructType))
		return DefaultConstant{}, false
	}
	entries := make([]DefaultConstant, len(plan.Entries))
	for index, entry := range plan.Entries {
		value, ok := x.eval(entry.Expression)
		if !ok {
			return DefaultConstant{}, false
		}
		entries[index] = value
	}
	aggregate := &CompileTimeAggregate{Type: plan.StructType, Fields: map[string]DefaultConstant{}}
	for _, field := range plan.FinalFields {
		var value DefaultConstant
		switch field.SourceKind {
		case StructFieldSourceExplicit:
			value = entries[field.SourceEntryIndex]
		case StructFieldSourceDefault:
			value, ok = x.defaultValue(field.Default, field.FieldType, literal.Token)
			if !ok {
				return DefaultConstant{}, false
			}
		case StructFieldSourceSpread:
			value, ok = x.fieldOf(entries[field.SourceEntryIndex], field.FieldName, literal.Token)
			if ok && len(ownedIdentities(value, nil)) != 0 {
				x.fail(cteImplementationGap, literal.Token, "a spread of the owned field %s is not executed by the compile-time evaluator yet", field.FieldName)
				ok = false
			}
			if !ok {
				return DefaultConstant{}, false
			}
		default:
			x.fail(cteImplementationGap, literal.Token, "field %s of %s is not executed by the compile-time evaluator yet", field.FieldName, literal.String())
			return DefaultConstant{}, false
		}
		value, ok = x.inDomain(value, field.FieldType, literal.Token, "field value out of range")
		if !ok {
			return DefaultConstant{}, false
		}
		aggregate.Names = append(aggregate.Names, field.FieldName)
		aggregate.Fields[field.FieldName] = value
	}
	value := DefaultConstant{Kind: StructType, Aggregate: aggregate}
	if !x.chargeAggregate(value, literal.Token) {
		return DefaultConstant{}, false
	}
	return value, true
}

// defaultValue converts a resolved default into an evaluator value.
// Rules: rules/types/default_values.md — §§31-32, 40-41;
// rules/compiler/compile_time_evaluation.md — §§24, 32.
func (x *cteExecutor) defaultValue(resolution DefaultResolution, typ Type, at lexer.Token) (DefaultConstant, bool) {
	switch resolution.Kind {
	case ArrayDefault:
		return x.arrayDefault(resolution, typ, at)
	case StructDefault:
		aggregate := &CompileTimeAggregate{Type: typ, Fields: map[string]DefaultConstant{}}
		for _, field := range resolution.Fields {
			fieldType := Type{}
			for _, declared := range typ.Fields {
				if declared.Name == field.Name {
					fieldType = declared.Type
				}
			}
			value, ok := x.defaultValue(field.Value, fieldType, at)
			if !ok {
				return DefaultConstant{}, false
			}
			aggregate.Names = append(aggregate.Names, field.Name)
			aggregate.Fields[field.Name] = value
		}
		return DefaultConstant{Kind: StructType, Aggregate: aggregate}, true
	case PrimitiveDefault, NamedDefault, RangeDefault, MembershipDefault, ExplicitTypeDefault, EnumDefault:
		value := resolution.Value
		if value.Kind == "" && value.Integer == nil && value.Exact == nil && value.Lexeme == "" && value.Nominal.Owner == "" {
			if resolution.Kind == MembershipDefault {
				return x.membershipDefault(typ, at)
			}
			// A default established by semantic CTE is read from its fact,
			// establishing it on demand (§§ 38, 41).
			if request, pending := x.factRequest(canonicalTypeIdentity(typ), "default", 0); pending {
				return x.establishFact(request, at)
			}
			x.fail(cteImplementationGap, at, "the default of %s is not executed by the compile-time evaluator yet", typeDisplayName(typ))
			return DefaultConstant{}, false
		}
		return value, true
	}
	x.fail(cteImplementationGap, at, "the %s default of %s is not executed by the compile-time evaluator yet", resolution.Kind, typeDisplayName(typ))
	return DefaultConstant{}, false
}

// membershipDefault is the first listed value of a type whose list is being
// established by semantic CTE.
// Rules: rules/types/contracts.md — § 7(4); rules/compiler/compile_time_evaluation.md — § 38.
func (x *cteExecutor) membershipDefault(typ Type, at lexer.Token) (DefaultConstant, bool) {
	established, ok := x.establishMembership(typ, at)
	if !ok {
		return DefaultConstant{}, false
	}
	for _, contract := range established.Contracts {
		membership, ok := contract.(MembershipContract)
		if !ok {
			continue
		}
		for _, value := range membership.Values {
			if defaultConstantSatisfies(established, value) {
				return renamedAggregate(value, typ), true
			}
		}
	}
	x.fail(cteImplementationGap, at, "%s has no established default", typeDisplayName(typ))
	return DefaultConstant{}, false
}

// renamedAggregate gives an aggregate value the name of the type it is
// converted to; its parts stay as they are.
// Rules: rules/types/types.md — § 26; rules/types/contracts.md — § 5(3).
func renamedAggregate(value DefaultConstant, typ Type) DefaultConstant {
	if value.Aggregate != nil {
		value.Aggregate = value.Aggregate.clone()
		value.Aggregate.Type = typ
	}
	return value
}

// fieldOf reads a stored field of an evaluated struct value.
func (x *cteExecutor) fieldOf(object DefaultConstant, name string, at lexer.Token) (DefaultConstant, bool) {
	if value, ok := sequenceProperty(object, name); ok {
		return value, true
	}
	if value, ok := textProperty(object, name); ok {
		return value, true
	}
	if object.register != nil {
		return x.registerFieldValue(object, name, at)
	}
	if object.Aggregate == nil {
		x.fail(cteImplementationGap, at, "field %s of a non-struct value is not executed by the compile-time evaluator yet", name)
		return DefaultConstant{}, false
	}
	value, ok := object.Aggregate.Fields[name]
	if !ok {
		x.fail(cteImplementationGap, at, "field %s is not part of the evaluated %s value", name, typeDisplayName(object.Aggregate.Type))
		return DefaultConstant{}, false
	}
	return value, true
}

// withField returns a copy of a struct value with one field path replaced.
func (x *cteExecutor) withField(object DefaultConstant, path []string, value DefaultConstant, at lexer.Token) (DefaultConstant, bool) {
	if len(path) == 0 {
		return value, true
	}
	if object.register != nil {
		return x.withRegisterField(object, path, value, at)
	}
	if object.Aggregate == nil {
		x.fail(cteImplementationGap, at, "assignment to field %s of a non-struct value is not executed by the compile-time evaluator yet", path[0])
		return DefaultConstant{}, false
	}
	index, element := elementAt(object, path[0])
	current, ok := object.Aggregate.Fields[path[0]]
	if element {
		current, ok = object.Aggregate.Elements[index], true
	}
	if !ok && len(path) == 1 && slices.Contains(object.Aggregate.Names, path[0]) {
		// An init gives the field its first value.
		ok = true
	}
	if !ok && strings.HasPrefix(path[0], "#") {
		x.fail(cteSemanticOperationFailed, at, "index %s is outside the %d elements of the assigned sequence", path[0][1:], len(object.Aggregate.Elements))
		return DefaultConstant{}, false
	}
	if !ok {
		x.fail(cteImplementationGap, at, "field %s is not part of the evaluated %s value", path[0], typeDisplayName(object.Aggregate.Type))
		return DefaultConstant{}, false
	}
	updated, ok := x.withField(current, path[1:], value, at)
	if !ok {
		return DefaultConstant{}, false
	}
	aggregate := object.Aggregate.clone()
	if element {
		aggregate.Elements[index] = updated
	} else {
		aggregate.Fields[path[0]] = updated
	}
	object.Aggregate = aggregate
	if !x.chargeAggregate(object, at) {
		return DefaultConstant{}, false
	}
	return object, true
}

// memberPath splits `root.a.b` into its root expression and field names.
func memberPath(expr ast.Expression) (ast.Expression, []string) {
	path := []string{}
	for {
		// A reference and its referent are one Place here.
		if referent, ok := dereferenced(expr); ok {
			expr = referent
			continue
		}
		member, ok := expr.(*ast.MemberExpression)
		if !ok || member.Property == nil {
			break
		}
		path = append([]string{member.Property.Value}, path...)
		expr = member.Object
	}
	return expr, path
}

// receiverPlace navigates an implicit receiver member Place Sema resolved
// for a bare identifier inside a method body.
func (x *cteExecutor) receiverPlace(identifier *ast.Identifier) (DefaultConstant, bool, bool) {
	receiver := x.frame().receiver
	if receiver == nil {
		return DefaultConstant{}, false, false
	}
	if identifier.Value == "self" {
		return *receiver, true, true
	}
	place, ok := x.a.ResolvedPlaceOf(identifier)
	if !ok || place.RootKind != PlaceRootReceiver {
		return DefaultConstant{}, false, false
	}
	value := *receiver
	for _, projection := range place.Projections {
		if projection.Kind != PlaceField {
			x.fail(cteImplementationGap, identifier.Token, "receiver member %s is not executed by the compile-time evaluator yet", identifier.Value)
			return DefaultConstant{}, false, true
		}
		var ok bool
		value, ok = x.fieldOf(value, projection.Name, identifier.Token)
		if !ok {
			return DefaultConstant{}, false, true
		}
	}
	if len(place.Projections) == 0 && place.Root != "self" {
		value, ok = x.fieldOf(value, identifier.Value, identifier.Token)
		if !ok {
			return DefaultConstant{}, false, true
		}
	}
	return value, true, true
}

// arrayLiteral evaluates a fixed-array literal from Sema's literal plan: its
// elements in source order and range segments expanded in ascending order
// (compile_time_evaluation.md § 32; collections.md § 5.6a).
func (x *cteExecutor) arrayLiteral(literal *ast.ArrayLiteral) (DefaultConstant, bool) {
	plan, ok := x.a.ResolvedArrayLiteralPlanOf(literal)
	typ, typed := x.a.expressionTypes[literal]
	if !ok || !typed || plan.Length == nil || arrayShapeOf(typ) != ArrayShapeFixed {
		x.fail(cteImplementationGap, literal.Token, "array literal %s has no fixed-array plan the compile-time evaluator can execute", literal.String())
		return DefaultConstant{}, false
	}
	var elements []DefaultConstant
	for _, entry := range plan.Entries {
		switch entry.Kind {
		case ArrayLiteralElement:
			if entry.SourceIndex < 0 || entry.SourceIndex >= len(literal.Elements) {
				x.fail(cteImplementationGap, literal.Token, "array literal %s has an unresolved element", literal.String())
				return DefaultConstant{}, false
			}
			value, ok := x.eval(literal.Elements[entry.SourceIndex])
			if !ok {
				return DefaultConstant{}, false
			}
			elements = append(elements, value)
		case ArrayLiteralRange:
			if entry.RangeLower == nil || entry.RangeUpper == nil || entry.Length == nil {
				x.fail(cteImplementationGap, literal.Token, "array literal %s has an unresolved range segment", literal.String())
				return DefaultConstant{}, false
			}
			for value := new(big.Int).Set(entry.RangeLower); entry.Length.Sign() > 0 && value.Cmp(entry.RangeUpper) <= 0; value = new(big.Int).Add(value, big.NewInt(1)) {
				elements = append(elements, DefaultConstant{Kind: entry.Type.Kind, Integer: new(big.Int).Set(value), Token: literal.Token})
			}
		case ArrayLiteralSpread:
			spread, isSpread := literal.Elements[entry.SourceIndex].(*ast.SpreadExpression)
			if !isSpread {
				x.fail(cteImplementationGap, literal.Token, "array literal %s has an unresolved spread", literal.String())
				return DefaultConstant{}, false
			}
			sequence, ok := x.sequenceOf(spread.Value)
			if !ok {
				return DefaultConstant{}, false
			}
			elements = append(elements, sequence.Elements...)
		default:
			x.fail(cteImplementationGap, literal.Token, "array literal %s spreads a value the compile-time evaluator does not materialize yet", literal.String())
			return DefaultConstant{}, false
		}
	}
	if big.NewInt(int64(len(elements))).Cmp(plan.Length) != 0 {
		x.fail(cteImplementationGap, literal.Token, "array literal %s does not match its planned length", literal.String())
		return DefaultConstant{}, false
	}
	return DefaultConstant{Kind: ArrayType, Token: literal.Token, Aggregate: &CompileTimeAggregate{Type: typ, Elements: elements}}, true
}

// setLiteral executes a set literal as a typed transient evaluator set: each
// element is evaluated once from left to right, an element equal to an
// existing member is not inserted and is ended exactly once, and distinct
// members count against a bounded capacity. Exceeding the capacity stops
// evaluation of later elements, ends the members already inserted and
// reports exceeded instead of a partial set. The set lives only in evaluator
// storage (TransientMemory budget); no target allocator is used.
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — §8(8), §§24–25, 34
//   - rules/collections/collections.md — §15.1A(2)–(4), (6)
func (x *cteExecutor) setLiteral(literal *ast.SetLiteral) (DefaultConstant, bool, bool) {
	typ, typed := x.a.expressionTypes[literal]
	if !typed || !isDefaultableEmptySetType(typ) {
		x.fail(cteImplementationGap, literal.Token, "set literal %s has no resolved set type the compile-time evaluator can execute", literal.String())
		return DefaultConstant{}, false, false
	}
	carrier := setLiteralCarrier(typ)
	for carrier.NamedBase != nil {
		carrier = *carrier.NamedBase
	}
	var capacity *big.Int
	if len(carrier.ConstArgs) == 1 {
		capacity = big.NewInt(int64(carrier.ConstArgs[0]))
	}
	members := []DefaultConstant{}
	for _, element := range literal.Elements {
		value, ok := x.eval(element)
		if !ok {
			return DefaultConstant{}, false, false
		}
		duplicate := false
		for _, member := range members {
			equal, ok := x.valuesEqual(member, value, expressionToken(element), "set literal element")
			if !ok {
				return DefaultConstant{}, false, false
			}
			if equal {
				duplicate = true
				break
			}
		}
		if duplicate {
			x.destroyValue(value, true, expressionToken(element))
			if x.failure != nil {
				return DefaultConstant{}, false, false
			}
			continue
		}
		if capacity != nil && big.NewInt(int64(len(members)+1)).Cmp(capacity) > 0 {
			x.destroyValue(value, true, expressionToken(element))
			for index := len(members) - 1; index >= 0 && x.failure == nil; index-- {
				x.destroyValue(members[index], true, literal.Token)
			}
			if x.failure != nil {
				return DefaultConstant{}, false, false
			}
			return DefaultConstant{Kind: carrier.Kind, Token: literal.Token, Aggregate: &CompileTimeAggregate{Type: typ}}, true, true
		}
		members = append(members, value)
	}
	value := DefaultConstant{Kind: carrier.Kind, Token: literal.Token, Aggregate: &CompileTimeAggregate{Type: typ, Elements: members}}
	if !x.chargeAggregate(value, literal.Token) {
		return DefaultConstant{}, false, false
	}
	return value, false, true
}

// collectionError builds a CollectionError member value for a protected
// evaluator construction failure. Rules: rules/collections/collections.md — §15.1A(5).
func (x *cteExecutor) collectionError(member string) DefaultConstant {
	errorType := x.a.types["CollectionError"]
	owner := nominalConstantOwner(errorType)
	return DefaultConstant{Kind: errorType.Kind, Nominal: membership.Value{Owner: owner, Member: member, Key: "variant:" + member, Type: typeDisplayName(errorType), TypeName: errorType.Name}, Lexeme: owner + "." + member, String: member}
}
