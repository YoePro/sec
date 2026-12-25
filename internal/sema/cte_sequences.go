package sema

import (
	"math/big"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Fixed arrays, shared slices and variadic packs are one kind of evaluator
// value: a sequence of elements in index order. A path step `#3` names the
// element at an index, beside the field names of a struct path.

// sequenceStep is the path step of one element.
// Rules: rules/collections/collections.md — § 5.
func sequenceStep(index int) string {
	return "#" + strconv.Itoa(index)
}

// elementAt reads the element a path step names.
// Rules: rules/collections/collections.md — § 5.
func elementAt(value DefaultConstant, step string) (int, bool) {
	if value.Aggregate == nil || !strings.HasPrefix(step, "#") {
		return 0, false
	}
	index, err := strconv.Atoi(step[1:])
	return index, err == nil && index >= 0 && index < len(value.Aggregate.Elements)
}

// placePath splits a Place such as `root.a[i].b` into its root and its path.
// The indexes are evaluated once, from left to right.
// Rules: rules/compiler/compile_time_evaluation.md — § 32;
// rules/collections/collections.md — § 5.
func (x *cteExecutor) placePath(expr ast.Expression) (ast.Expression, []string, bool) {
	root, path := memberPath(expr)
	indexed, ok := root.(*ast.IndexExpression)
	if !ok {
		return root, path, true
	}
	root, inner, ok := x.placePath(indexed.Left)
	if !ok {
		return root, nil, false
	}
	index, ok := x.eval(indexed.Index)
	if !ok {
		return root, nil, false
	}
	if index.Integer == nil || !index.Integer.IsInt64() {
		x.fail(cteImplementationGap, expressionToken(indexed.Index), "index %s is not executed by the compile-time evaluator yet", indexed.Index.String())
		return root, nil, false
	}
	return root, append(append(inner, sequenceStep(int(index.Integer.Int64()))), path...), true
}

// frozenPlace is the same Place with its index values fixed: a reference keeps
// naming the element that existed when it was formed.
// Rules: rules/memory/references.md — § 3; rules/collections/collections.md — § 5.
func (x *cteExecutor) frozenPlace(expr ast.Expression) (ast.Expression, bool) {
	if referent, ok := dereferenced(expr); ok {
		return x.frozenPlace(referent)
	}
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		object, ok := x.frozenPlace(expr.Object)
		if object == expr.Object {
			return expr, ok
		}
		frozen := *expr
		frozen.Object = object
		return &frozen, ok
	case *ast.IndexExpression:
		left, ok := x.frozenPlace(expr.Left)
		if !ok {
			return expr, false
		}
		index, ok := x.eval(expr.Index)
		if !ok {
			return expr, false
		}
		if index.Integer == nil {
			x.fail(cteImplementationGap, expressionToken(expr.Index), "index %s is not executed by the compile-time evaluator yet", expr.Index.String())
			return expr, false
		}
		return indexedPlace(left, index.Integer, expr.Token), true
	}
	return expr, true
}

// indexedPlace names one element of a sequence Place.
// Rules: rules/collections/collections.md — § 5.
func indexedPlace(sequence ast.Expression, index *big.Int, at lexer.Token) *ast.IndexExpression {
	literal := at
	literal.Lexeme = index.String()
	return &ast.IndexExpression{Token: at, Left: sequence, Index: &ast.IntegerLiteral{Token: literal, Value: index.Int64(), BigValue: new(big.Int).Set(index)}}
}

// dereferenced is the reference that `*reference` reads through.
// Rules: rules/memory/references.md — § 3.
func dereferenced(expr ast.Expression) (ast.Expression, bool) {
	prefix, ok := expr.(*ast.PrefixExpression)
	if !ok || prefix.Operator != "*" || prefix.Right == nil {
		return nil, false
	}
	return prefix.Right, true
}

// sharedSlice is the slice a `ref a[1..2]` expression borrows.
// Rules: rules/collections/slices.md — § 4.
func sharedSlice(expr ast.Expression) (*ast.SliceExpression, bool) {
	reference, ok := expr.(*ast.RefExpression)
	if !ok || reference.Mutable {
		return nil, false
	}
	slice, ok := reference.Value.(*ast.SliceExpression)
	return slice, ok
}

// bindAlias makes a reference binding name its Place for the frame.
// Rules: rules/memory/references.md — § 3.
func (x *cteExecutor) bindAlias(binding sourceTokenKey, place ast.Expression) bool {
	frozen, ok := x.frozenPlace(place)
	if !ok {
		return false
	}
	if x.frame().aliases == nil {
		x.frame().aliases = map[sourceTokenKey]ast.Expression{}
	}
	x.frame().aliases[binding] = frozen
	return true
}

// sequenceOf evaluates an expression that must be a sequence value.
// Rules: rules/collections/collections.md — § 5; rules/declarations/functions.md — § 28.
func (x *cteExecutor) sequenceOf(expr ast.Expression) (*CompileTimeAggregate, bool) {
	value, ok := x.eval(expr)
	if !ok {
		return nil, false
	}
	if value.Aggregate == nil || value.Kind != ArrayType && value.Kind != SliceType {
		x.fail(cteImplementationGap, expressionToken(expr), "%s is not a sequence the compile-time evaluator executes yet", expr.String())
		return nil, false
	}
	return value.Aggregate, true
}

// index reads one element. An index outside the sequence is the operation
// failure ordinary execution panics with.
// Rules: rules/collections/collections.md — § 5;
// rules/compiler/compile_time_evaluation.md — § 47.
func (x *cteExecutor) index(expr *ast.IndexExpression) (DefaultConstant, bool) {
	sequence, ok := x.sequenceOf(expr.Left)
	if !ok {
		return DefaultConstant{}, false
	}
	index, ok := x.eval(expr.Index)
	if !ok {
		return DefaultConstant{}, false
	}
	if index.Integer == nil {
		x.fail(cteImplementationGap, expressionToken(expr.Index), "index %s is not executed by the compile-time evaluator yet", expr.Index.String())
		return DefaultConstant{}, false
	}
	if index.Integer.Sign() < 0 || index.Integer.Cmp(big.NewInt(int64(len(sequence.Elements)))) >= 0 {
		x.fail(cteSemanticOperationFailed, expressionToken(expr.Index), "index %s is outside the %d elements of %s", index.Integer, len(sequence.Elements), expr.Left.String())
		return DefaultConstant{}, false
	}
	return sequence.Elements[index.Integer.Int64()], true
}

// slice forms a shared view of a sequence. No element can change while the
// view is alive, so its elements are the ones it had when it was formed.
// Rules: rules/collections/slices.md — § 4; rules/memory/borrowing.md — § 11.
func (x *cteExecutor) slice(expr *ast.SliceExpression) (DefaultConstant, bool) {
	typ, typed := x.typeOf(expr)
	if !typed || typ.Kind != SliceType || typ.ReferenceMutable {
		x.fail(cteImplementationGap, expr.Token, "slice %s is not executed by the compile-time evaluator yet", expr.String())
		return DefaultConstant{}, false
	}
	sequence, ok := x.sequenceOf(expr.Left)
	if !ok {
		return DefaultConstant{}, false
	}
	bound := func(expr ast.Expression, omitted int) (*big.Int, bool) {
		if expr == nil {
			return big.NewInt(int64(omitted)), true
		}
		value, ok := x.eval(expr)
		if ok && value.Integer == nil {
			x.fail(cteImplementationGap, expressionToken(expr), "slice bound %s is not executed by the compile-time evaluator yet", expr.String())
			return nil, false
		}
		return value.Integer, ok
	}
	start, ok := bound(expr.Start, 0)
	if !ok {
		return DefaultConstant{}, false
	}
	end, ok := bound(expr.End, len(sequence.Elements))
	if !ok {
		return DefaultConstant{}, false
	}
	if expr.End != nil && !expr.Exclusive {
		end = new(big.Int).Add(end, big.NewInt(1))
	}
	if start.Sign() < 0 || start.Cmp(end) > 0 || end.Cmp(big.NewInt(int64(len(sequence.Elements)))) > 0 {
		x.fail(cteSemanticOperationFailed, expr.Token, "slice %s is outside the %d elements of %s", expr.String(), len(sequence.Elements), expr.Left.String())
		return DefaultConstant{}, false
	}
	return DefaultConstant{Kind: SliceType, Token: expr.Token, Aggregate: &CompileTimeAggregate{Type: typ, Elements: sequence.Elements[start.Int64():end.Int64()]}}, true
}

// sequenceProperty reads the element count of a sequence.
// Rules: rules/compiler/compiler_known_members.md — "Len", "IsEmpty".
func sequenceProperty(value DefaultConstant, name string) (DefaultConstant, bool) {
	if value.Aggregate == nil || value.Kind != ArrayType && value.Kind != SliceType {
		return DefaultConstant{}, false
	}
	length := big.NewInt(int64(len(value.Aggregate.Elements)))
	switch name {
	case "Len":
		return DefaultConstant{Kind: IntType, Lexeme: length.String(), Integer: length}, true
	case "IsEmpty":
		return DefaultConstant{Kind: BoolType, Bool: length.Sign() == 0}, true
	}
	return DefaultConstant{}, false
}

// loopBody runs one iteration and reports whether the loop ends with it.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 30-32.
func (x *cteExecutor) loopBody(body *ast.BlockStatement) (cteControl, DefaultConstant, bool) {
	control, value := x.block(body)
	switch {
	case x.failure != nil || control == cteBreak:
		return cteNormal, DefaultConstant{}, true
	case control == cteReturn:
		return control, value, true
	}
	return cteNormal, DefaultConstant{}, false
}

// forSequence executes `for item in sequence` and `for index, item in
// sequence`. A reference binding names the element's own Place.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 4-9, 14, 19.
func (x *cteExecutor) forSequence(statement *ast.ForStatement) (cteControl, DefaultConstant) {
	bindings := statement.Bindings
	if statement.Step != nil || len(bindings) == 0 || len(bindings) > 2 {
		x.fail(cteImplementationGap, statement.Token, "this for loop form is not executed by the compile-time evaluator yet")
		return cteNormal, DefaultConstant{}
	}
	item := bindings[len(bindings)-1]
	place := statement.Iterable
	if item.Mode != ast.ForBindingValue {
		if !isPlaceExpression(place) {
			x.fail(cteImplementationGap, statement.Token, "a reference loop binding over a temporary is not executed by the compile-time evaluator yet")
			return cteNormal, DefaultConstant{}
		}
		frozen, ok := x.frozenPlace(place)
		if !ok {
			return cteNormal, DefaultConstant{}
		}
		place = frozen
	}
	source, ok := x.eval(statement.Iterable)
	if !ok {
		return cteNormal, DefaultConstant{}
	}
	sequence := source.Aggregate
	if source.Kind == StringType && sequence == nil {
		// Text yields its scalar values by value (§ 19).
		sequence = &CompileTimeAggregate{}
		for _, scalar := range source.String {
			sequence.Elements = append(sequence.Elements, DefaultConstant{Kind: RuneType, String: string(scalar), Integer: big.NewInt(int64(scalar))})
		}
	} else if sequence == nil || source.Kind != ArrayType && source.Kind != SliceType {
		x.fail(cteImplementationGap, statement.Token, "a loop over %s is not executed by the compile-time evaluator yet", statement.Iterable.String())
		return cteNormal, DefaultConstant{}
	}
	for index, element := range sequence.Elements {
		if len(ownedIdentities(element, nil)) != 0 && item.Mode == ast.ForBindingValue {
			x.fail(cteImplementationGap, statement.Token, "a loop over owned elements is not executed by the compile-time evaluator yet")
			return cteNormal, DefaultConstant{}
		}
		position := big.NewInt(int64(index))
		var pending []sourceTokenKey
		if len(bindings) == 2 && !bindings[0].Discard {
			key := sourceTokenLocation(bindings[0].Token)
			x.frame().values[key] = DefaultConstant{Kind: IntType, Lexeme: position.String(), Integer: position}
			pending = append(pending, key)
		}
		if !item.Discard {
			key := sourceTokenLocation(item.Token)
			if item.Mode == ast.ForBindingValue {
				x.frame().values[key] = element
			} else if !x.bindAlias(key, indexedPlace(place, position, item.Token)) {
				return cteNormal, DefaultConstant{}
			}
			pending = append(pending, key)
		}
		x.frame().pending = pending
		if control, value, ends := x.loopBody(statement.Body); ends {
			return control, value
		}
	}
	return cteNormal, DefaultConstant{}
}

// callOperand is one argument after spread expansion: an expression, or an
// element a spread already evaluated.
type callOperand struct {
	expression ast.Expression
	value      *DefaultConstant
}

// callOperands expands the spread arguments of a call in source order.
// Rules: rules/declarations/spread.md — §§ 3-4.
func (x *cteExecutor) callOperands(arguments []ast.Expression) ([]callOperand, bool) {
	operands := make([]callOperand, 0, len(arguments))
	for _, argument := range arguments {
		if _, _, consuming := consumingPackSpread(argument); consuming {
			x.fail(cteImplementationGap, expressionToken(argument), "consuming spread %s is not executed by the compile-time evaluator yet", argument.String())
			return nil, false
		}
		spread, ok := argument.(*ast.SpreadExpression)
		if !ok {
			operands = append(operands, callOperand{expression: argument})
			continue
		}
		sequence, ok := x.sequenceOf(spread.Value)
		if !ok {
			return nil, false
		}
		for index := range sequence.Elements {
			operands = append(operands, callOperand{expression: spread.Value, value: &sequence.Elements[index]})
		}
	}
	return operands, true
}

// variadicPack evaluates the arguments of a homogeneous variadic parameter.
// Rules: rules/declarations/functions.md — §§ 28, 35-36.
func (x *cteExecutor) variadicPack(parameter FunctionParameter, operands []callOperand, substitution map[string]Type, at lexer.Token) (DefaultConstant, bool) {
	element := substituteGenericType(parameter.Type, substitution)
	if element.Kind == GenericTypePackType || element.Kind == ReferenceType || parameter.Ref || parameter.MutableRef {
		x.fail(cteImplementationGap, at, "variadic parameter %s is not executed by the compile-time evaluator yet", parameter.Name)
		return DefaultConstant{}, false
	}
	elements := make([]DefaultConstant, 0, len(operands))
	for _, operand := range operands {
		value, ok := x.operandValue(operand)
		if !ok {
			return DefaultConstant{}, false
		}
		if len(ownedIdentities(value, nil)) != 0 {
			x.fail(cteImplementationGap, expressionToken(operand.expression), "an owned variadic argument is not executed by the compile-time evaluator yet")
			return DefaultConstant{}, false
		}
		elements = append(elements, value)
	}
	return DefaultConstant{Kind: ArrayType, Token: at, Aggregate: &CompileTimeAggregate{Type: NewVariadicPackType(element), Elements: elements}}, true
}

// operandValue is the value of one expanded argument.
// Rules: rules/declarations/spread.md — § 4.
func (x *cteExecutor) operandValue(operand callOperand) (DefaultConstant, bool) {
	if operand.value != nil {
		return *operand.value, true
	}
	return x.eval(operand.expression)
}

// constraintCallee is the method the concrete argument implements a
// constraint's requirement with, in the running specialization.
// Rules: rules/compiler/monomorphization.md — §§ 5.3, 10.2-10.3.
func (x *cteExecutor) constraintCallee(required Function) Function {
	argument, substituted := x.specialization()[required.ImplTarget]
	if !substituted || required.CompilerKnownID != "" || x.functions[sourceTokenLocation(required.Token)] != nil && x.functions[sourceTokenLocation(required.Token)].Body != nil {
		return required
	}
	required.Parameters = append([]FunctionParameter(nil), required.Parameters...)
	for index := range required.Parameters {
		required.Parameters[index].Type = substituteGenericType(required.Parameters[index].Type, x.specialization())
	}
	required.ReturnType = substituteGenericType(required.ReturnType, x.specialization())
	if method, found := x.a.ConstraintMethodOf(argument, required); found {
		return method
	}
	return required
}

// typeOf is the resolved type of an expression in the running specialization.
// Rules: rules/compiler/monomorphization.md — § 5.3.
func (x *cteExecutor) typeOf(expr ast.Expression) (Type, bool) {
	typ, ok := x.a.ResolvedTypeOf(expr)
	return substituteGenericType(typ, x.specialization()), ok
}

// concreteOwner is the type that declares a member in the running
// specialization: a generic parameter stands for its concrete argument.
// Rules: rules/compiler/monomorphization.md — §§ 5.3, 10.2.
func (x *cteExecutor) concreteOwner(owner Type) Type {
	owner = substituteGenericType(owner, x.specialization())
	if declared, ok := x.a.types[owner.Name]; ok && len(owner.Properties) == 0 && len(owner.TypeArgs) == 0 {
		return declared
	}
	return owner
}

// interfaceCall dispatches a requirement called through a view on the type of
// the value the view names.
// Rules: rules/declarations/interfaces.md — §§ 7.1, 9.1.
func (x *cteExecutor) interfaceCall(call *ast.CallExpression, resolved ResolvedCall) (DefaultConstant, bool) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok {
		x.fail(cteImplementationGap, call.Token, "interface call %s has no receiver in this compile-time evaluation", call.String())
		return DefaultConstant{}, false
	}
	receiver, ok := x.placeValue(member.Object)
	if x.failure != nil {
		return DefaultConstant{}, false
	}
	if ok && receiver.Aggregate != nil {
		if method, found := x.a.ConstraintMethodOf(receiver.Aggregate.Type, resolved.Function); found {
			resolved.Function, resolved.Kind = method, ResolvedDirectCall
			return x.callResolved(call, resolved, nil)
		}
	}
	x.fail(cteImplementationGap, call.Token, "interface dispatch of %s is not executed by the compile-time evaluator yet", resolved.Function.Name)
	return DefaultConstant{}, false
}
