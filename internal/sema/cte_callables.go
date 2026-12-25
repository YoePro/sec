package sema

import (
	"math/big"
	"unicode/utf8"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// compileTimeCallable is a callable value of the evaluator: a named function,
// or a lambda with the values it captured. It never leaves the evaluation.
// Rules: rules/declarations/lambda-functions.md — §§ 3, 20-22;
// rules/compiler/compile_time_evaluation.md — § 36.
type compileTimeCallable struct {
	name       string
	parameters []*ast.Parameter
	body       *ast.BlockStatement
	returnType Type
	// values are the captured bindings, keyed by their declarations.
	values       map[sourceTokenKey]DefaultConstant
	substitution map[string]Type
}

// callableValue evaluates a named function or a lambda used as a value.
// Rules: rules/declarations/lambda-functions.md — §§ 3, 20-22.
func (x *cteExecutor) callableValue(expr ast.Expression) (DefaultConstant, bool, bool) {
	identity, ok := x.a.ResolvedCallableIdentityOf(expr)
	if !ok {
		return DefaultConstant{}, false, false
	}
	typ, typed := x.typeOf(expr)
	if !typed || typ.FunctionReturnType == nil {
		return DefaultConstant{}, false, false
	}
	callable := &compileTimeCallable{returnType: *typ.FunctionReturnType, substitution: x.specialization()}
	switch expr := expr.(type) {
	case *ast.LambdaExpression:
		callable.name, callable.parameters, callable.body = "lambda", expr.Parameters, expr.Body
		callable.values = map[sourceTokenKey]DefaultConstant{}
		for _, capture := range expr.Captures {
			if capture.IsBorrow() {
				x.fail(cteImplementationGap, capture.Token, "a borrowed capture is not executed by the compile-time evaluator yet")
				return DefaultConstant{}, false, true
			}
		}
		for declaration, value := range x.frame().values {
			callable.values[declaration] = value
		}
	case *ast.Identifier:
		declaration, found := x.declarationOf(expr.Token)
		function := x.functions[declaration]
		if !found || function == nil || function.Body == nil {
			return DefaultConstant{}, false, false
		}
		callable.name, callable.parameters, callable.body = function.Name.Value, function.Parameters, function.Body
		if len(function.GenericParameters) != 0 {
			return DefaultConstant{}, false, false
		}
	default:
		return DefaultConstant{}, false, false
	}
	x.depend(CTEDependsOnDeclaration, string(identity.Body))
	return DefaultConstant{Kind: FunctionType, Token: expressionToken(expr), callable: callable}, true, true
}

// callValue calls a callable value the evaluator holds.
// Rules: rules/declarations/lambda-functions.md — § 27;
// rules/compiler/compile_time_evaluation.md — §§ 48-49.
func (x *cteExecutor) callValue(call *ast.CallExpression) (DefaultConstant, bool, bool) {
	callee := call.Callee
	if callee == nil {
		callee = call.Function
	}
	if typ, typed := x.typeOf(callee); !typed || typ.Kind != FunctionType {
		return DefaultConstant{}, false, false
	}
	value, ok := x.eval(callee)
	if !ok {
		return DefaultConstant{}, false, true
	}
	callable := value.callable
	if callable == nil || callable.body == nil || len(call.Arguments) != len(callable.parameters) {
		return DefaultConstant{}, false, false
	}
	if len(x.frames) >= cteMaxCallDepth {
		x.fail(cteResourceLimit, call.Token, "the CallDepth budget of %d nested calls was reached", cteMaxCallDepth)
		return DefaultConstant{}, false, true
	}
	frame := newCTEFrame(nil)
	frame.substitution = callable.substitution
	for declaration, value := range callable.values {
		frame.values[declaration] = value
	}
	for index, argument := range call.Arguments {
		parameter := callable.parameters[index]
		if parameter.Ref || parameter.MutableRef || parameter.Variadic {
			x.fail(cteImplementationGap, expressionToken(argument), "a reference or variadic parameter of a callable value is not executed by the compile-time evaluator yet")
			return DefaultConstant{}, false, true
		}
		value, ok := x.eval(argument)
		if !ok {
			return DefaultConstant{}, false, true
		}
		if len(ownedIdentities(value, nil)) != 0 {
			x.fail(cteImplementationGap, expressionToken(argument), "an owned argument of a callable value is not executed by the compile-time evaluator yet")
			return DefaultConstant{}, false, true
		}
		frame.values[sourceTokenLocation(parameter.Name.Token)] = value
	}
	result, ok := x.runBody(callable.name, call.Token, frame, callable.body, callable.returnType)
	return result, ok, true
}

// runBody runs a callable body in its prepared frame.
// Rules: rules/compiler/compile_time_evaluation.md — §§ 20, 49, 59.
func (x *cteExecutor) runBody(name string, at lexer.Token, frame *cteFrame, body *ast.BlockStatement, returnType Type) (DefaultConstant, bool) {
	x.frames = append(x.frames, frame)
	x.calls = append(x.calls, cteCallSite{Function: name, Call: at})
	x.returns = append(x.returns, returnType)
	control, value := x.invocation(body)
	x.returns = x.returns[:len(x.returns)-1]
	x.calls = x.calls[:len(x.calls)-1]
	x.frames = x.frames[:len(x.frames)-1]
	if x.failure != nil {
		return DefaultConstant{}, false
	}
	if control == cteReturn {
		return x.inDomain(value, returnType, at, "returned value out of range")
	}
	if returnType.Kind == VoidType {
		return DefaultConstant{Kind: VoidType}, true
	}
	x.fail(cteImplementationGap, at, "%s finished without returning a value", name)
	return DefaultConstant{}, false
}

// construct runs `new T(...)`: the implicit default construction, or the
// selected init with a receiver that has no fields yet.
// Rules: rules/declarations/impl.md — §§ 15-16; rules/declarations/static.md — § 15.
func (x *cteExecutor) construct(expr *ast.NewExpression) (DefaultConstant, bool) {
	construction, ok := x.a.resolvedConstructions[expr]
	if !ok || construction.ErrorType != nil {
		x.fail(cteImplementationGap, expr.Token, "construction %s is not executed by the compile-time evaluator yet", expr.String())
		return DefaultConstant{}, false
	}
	target := substituteGenericType(construction.Target, x.specialization())
	if construction.Implicit {
		return x.defaultValue(DefaultValueOf(target), target, expr.Token)
	}
	receiver := &DefaultConstant{Kind: StructType, Token: expr.Token, Aggregate: &CompileTimeAggregate{Type: target, Fields: map[string]DefaultConstant{}}}
	for _, field := range target.Fields {
		receiver.Aggregate.Names = append(receiver.Aggregate.Names, field.Name)
	}
	if target.Kind != StructType || target.CustomFree {
		x.fail(cteImplementationGap, expr.Token, "construction of %s is not executed by the compile-time evaluator yet", typeDisplayName(target))
		return DefaultConstant{}, false
	}
	x.constructed = receiver
	_, ok = x.call(construction.Call)
	x.constructed = nil
	if !ok {
		return DefaultConstant{}, false
	}
	for _, name := range receiver.Aggregate.Names {
		if _, initialized := receiver.Aggregate.Fields[name]; !initialized {
			x.fail(cteImplementationGap, expr.Token, "field %s of %s has no value after construction", name, typeDisplayName(target))
			return DefaultConstant{}, false
		}
	}
	return *receiver, true
}

// characterScalar is the scalar value of a character constant.
// Rules: rules/types/types.md — "char", "rune".
func characterScalar(value DefaultConstant) (*big.Int, bool) {
	if value.Integer != nil {
		return value.Integer, true
	}
	if value.Kind != CharType && value.Kind != RuneType {
		return nil, false
	}
	scalar, size := utf8.DecodeRuneInString(value.String)
	if size == 0 || size != len(value.String) || scalar == utf8.RuneError && size == 1 {
		return nil, false
	}
	return big.NewInt(int64(scalar)), true
}

// textProperty reads a compiler-known property of a text constant.
// Rules: rules/compiler/compiler_known_members.md — § 34.
func textProperty(value DefaultConstant, name string) (DefaultConstant, bool) {
	if value.Kind != StringType || value.Aggregate != nil {
		return DefaultConstant{}, false
	}
	count := 0
	switch name {
	case "Len":
		count = utf8.RuneCountInString(value.String)
	case "SizeOf":
		count = len(value.String)
	case "IsEmpty":
		return DefaultConstant{Kind: BoolType, Bool: value.String == ""}, true
	default:
		return DefaultConstant{}, false
	}
	return integerConstant(big.NewInt(int64(count))), true
}

// integerConstant is an evaluator integer.
// Rules: rules/compiler/compile_time_evaluation.md — § 11.
func integerConstant(value *big.Int) DefaultConstant {
	return DefaultConstant{Kind: IntType, Lexeme: value.String(), Integer: value}
}

// integerTypeConstant folds `int8.Max`, `int8.Min` and `int8.Bits`.
// Rules: rules/compiler/compiler_known_members.md —
// "Fundamental numeric associated properties".
func (a *Analyzer) integerTypeConstant(expr ast.Expression) (DefaultConstant, bool) {
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return DefaultConstant{}, false
	}
	known := a.compilerKnownMemberFacts[sourceTokenLocation(member.Property.Token)].ID
	if known != "CKM-NUMERIC-MIN" && known != "CKM-NUMERIC-MAX" && known != "CKM-NUMERIC-BITS" {
		return DefaultConstant{}, false
	}
	owner, typed := a.StaticMemberOwnerOf(member)
	low, high, integer := scalarIntegerDomain(owner)
	if !typed || !integer {
		return DefaultConstant{}, false
	}
	switch known {
	case "CKM-NUMERIC-MIN":
		return integerConstant(low), true
	case "CKM-NUMERIC-MAX":
		return integerConstant(high), true
	}
	bits := high.BitLen()
	if low.Sign() < 0 {
		bits++
	}
	return integerConstant(big.NewInt(int64(bits))), true
}

// holdsCallable reports a value whose identity a rendered spelling does not
// carry, so results computed from it are never reused.
// Rules: rules/compiler/compile_time_evaluation.md — § 60.
func holdsCallable(value DefaultConstant) bool {
	if value.callable != nil {
		return true
	}
	if value.Aggregate == nil {
		return false
	}
	for _, field := range value.Aggregate.Fields {
		if holdsCallable(field) {
			return true
		}
	}
	for _, element := range value.Aggregate.Elements {
		if holdsCallable(element) {
			return true
		}
	}
	return value.Aggregate.Payload != nil && holdsCallable(*value.Aggregate.Payload)
}
