package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildStringFill lowers contextual string `try fill(fragment, count)`: the
// fragment and then the count are evaluated once, and one string.materialize
// writes count repetitions of the fragment in a single allocation. Its
// StringError becomes Err(CollectionError.AllocationFailed); no panic endpoint
// and no partial text exist, and a zero count is the empty string.
// Rules: rules/compiler/compiler_known_members.md — § 50(1)–(2A);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22.
func (fb *functionBuilder) buildStringFill(call *ast.CallExpression, plan sema.ResolvedStringFillPlan) (builtValue, error) {
	token := call.Token
	loc := location(token)
	if len(call.Arguments) != 2 {
		return builtValue{}, fmt.Errorf("string fill lacks its fragment or count")
	}
	resultType, err := fb.owner.internType(plan.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	carrier, _ := fb.owner.module.Types.Lookup(resultType)
	stringType, collectionType := carrier.Success, carrier.Error
	errorType, err := fb.owner.internType(plan.FailureType)
	if err != nil {
		return builtValue{}, err
	}
	collection, ok := fb.owner.enumDefinition(collectionType)
	if !ok {
		return builtValue{}, fb.unsupported("CollectionError enum definition", token)
	}
	allocationFailed, ok := enumCaseIDByName(collection, "AllocationFailed")
	if !ok {
		return builtValue{}, fb.unsupported("CollectionError.AllocationFailed", token)
	}

	fragmentType, err := fb.owner.internType(plan.FragmentType)
	if err != nil {
		return builtValue{}, err
	}
	fragment, err := fb.buildExpr(call.Arguments[0], fragmentType)
	if err != nil {
		return builtValue{}, err
	}
	fragment = fb.readCarrier(fragment, loc)
	kind := sema.StringConcatString
	switch plan.FragmentType.Kind {
	case sema.CharType:
		kind = sema.StringConcatChar
	case sema.RuneType:
		kind = sema.StringConcatRune
	}
	if plan.ZeroCount {
		empty := fb.result(Operation{Kind: OpConstString, Location: loc}, stringType)
		return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{empty.id}, Location: loc}, resultType), nil
	}
	count, err := fb.buildFillCount(call.Arguments[1], plan.ConstantCount)
	if err != nil {
		return builtValue{}, err
	}
	if fb.allocationContext == nil || !fb.owner.lowersAllocationContexts() {
		return builtValue{}, fb.unsupported("string fill without a resolved allocation capability", token)
	}
	context := *fb.allocationContext
	materializedType := fb.owner.module.Types.Intern(Type{Kind: TypeResult, Name: "Result", Success: stringType, Error: errorType})
	facts := &StringMaterializationFacts{
		Segments: []sema.StringConcatSegmentKind{kind, sema.StringConcatRepeatCount},
		Failure:  sema.StringMaterializationTry, ErrorType: errorType,
	}
	text := fb.result(Operation{Kind: OpStringMaterialize, Operands: []ValueID{context.Value, fragment.id, count.id}, StringMaterialization: facts, AllocationContext: &context, Location: loc}, materializedType)

	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	failed := fb.result(Operation{Kind: OpResultIsErr, Operands: []ValueID{text.id}, Location: loc}, boolType)
	failure, success, join := fb.newBlock(), fb.newBlock(), fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.id}, Successors: []BranchTarget{{Block: failure.ID}, {Block: success.ID}}, Location: loc})

	// Every materialization failure is an allocation failure of the fill.
	fb.current = failure
	cause := fb.result(Operation{Kind: OpResultUnwrapErr, Operands: []ValueID{text.id}, Location: loc}, errorType)
	fb.emit(Operation{Kind: OpDiscardValue, Operands: []ValueID{cause.id}, DiscardProvenance: DiscardCompilerTemporary, DiscardTrivial: true, Location: loc})
	reason := fb.result(Operation{Kind: OpEnumConstant, EnumCase: allocationFailed, Location: loc}, collectionType)
	refused := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{reason.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{refused.id}}}, Location: loc})

	fb.current = success
	filled := fb.result(Operation{Kind: OpResultUnwrapOk, Operands: []ValueID{text.id}, Location: loc}, stringType)
	accepted := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{filled.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{accepted.id}}}, Location: loc})

	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// buildFillCount builds the count of an allocating fill: an unsigned value read
// as its carrier, or the proven non-negative constant of a signed count.
// Rules: rules/compiler/compiler_known_members.md — § 50(2A).
func (fb *functionBuilder) buildFillCount(expr ast.Expression, constant *big.Int) (builtValue, error) {
	countSema, ok := fb.owner.analyzer.TypeOf(expr)
	if !ok {
		return builtValue{}, fmt.Errorf("fill count has no resolved type")
	}
	if countSema.Kind == sema.UintType {
		countType, err := fb.owner.internType(countSema)
		if err != nil {
			return builtValue{}, err
		}
		count, err := fb.buildExpr(expr, countType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readCarrier(count, location(expressionToken(expr))), nil
	}
	if constant == nil || constant.Sign() < 0 {
		return builtValue{}, fmt.Errorf("fill count of kind %s is neither unsigned nor a proven non-negative constant", countSema.Kind)
	}
	countType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(constant), Location: location(expressionToken(expr))}, countType), nil
}
