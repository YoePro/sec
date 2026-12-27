package semantic

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildNamedContractConversion lowers a runtime-checked conversion into a
// constrained named type from Sema's plan: the intrinsic conversion
// into the carrier first (its failure is ConversionError.OutOfRange), then
// every declared contract in order, each violation constructing
// ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex })
// for the enclosing try, and finally the nominal value, which exists only on
// the path where every check passed. Without try a violation is the
// ContractFailure panic Sema announces with its advisory.
//
// Rules:
//   - rules/types/contracts.md — §§ 12, 13, 13.1
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 11–13, 16, 18–19
func (fb *functionBuilder) buildNamedContractConversion(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion) (builtValue, error) {
	if rounding, rounded := fb.owner.analyzer.RoundedConversionOf(call); rounded {
		// The contracts apply to the rounded value (units.md § 30(5)).
		return fb.buildRoundedConversion(call, call.Arguments[0], rounding)
	}
	if plan.Unavailable != "" {
		return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+": "+plan.Unavailable, call.Token)
	}
	if plan.FixedScale != nil {
		return fb.buildFixedScaleDecimalConversion(call, plan)
	}
	point, protected := fb.failurePoint(call)
	carrierType, err := fb.owner.internType(plan.CarrierType)
	if err != nil {
		return builtValue{}, err
	}
	if reason := namedContractReadiness(fb.owner.module.Types, carrierType, plan); reason != "" {
		return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+": "+reason, call.Token)
	}
	if element := plan.CarrierType.Element; plan.CarrierType.Kind == sema.ArrayType && element != nil {
		for _, predicate := range plan.Predicates {
			if predicate.Kind == "Unique" && !namedContractPredicateProven(plan, predicate) && fb.fn != nil && fb.fn.NoPanic {
				return builtValue{}, fb.unsupported("unique contract under @noPanic requires loop index and bounds safety evidence", call.Token)
			}
			if predicate.Kind == "Unique" && !namedContractPredicateProven(plan, predicate) &&
				(!fb.owner.triviallyDestructible(*element) || predicate.Equality == nil && fb.owner.copyClassificationOf(*element) != sema.CopyTrivial) {
				return builtValue{}, fb.unsupported("unique requires represented non-consuming element reads", call.Token)
			}
		}
	}
	if plan.CarrierType.Kind == sema.StringType && fb.owner.module.PointerWidthBits == 0 {
		return builtValue{}, fb.unsupported("string length contract without selected uint width", call.Token)
	}
	targetType, err := fb.owner.internType(plan.TargetType)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(call.Token)
	var value builtValue
	switch {
	case plan.Intrinsic == nil && plan.CarrierType.Kind == sema.StringType:
		if value, err = fb.buildStringOperand(call.Arguments[0], call.Token); err != nil {
			return builtValue{}, err
		}
	case plan.CarrierType.Kind == sema.UnionType:
		return fb.buildUnionContractConversion(call, plan, targetType, point, protected)
	case plan.Intrinsic == nil && plan.CarrierType.Kind == sema.ArrayType && plan.SourceType.Named:
		// A named array is read as the array it names first.
		sourceType, err := fb.owner.internType(plan.SourceType)
		if err != nil {
			return builtValue{}, err
		}
		if value, err = fb.buildExpr(call.Arguments[0], sourceType); err != nil {
			return builtValue{}, err
		}
		value = fb.readArrayCarrier(value, call.Token)
	case plan.Intrinsic == nil:
		if value, err = fb.buildExpr(call.Arguments[0], carrierType); err != nil {
			return builtValue{}, err
		}
	case plan.Intrinsic.Exact && plan.Intrinsic.Proof.Proven():
		sourceType, err := fb.owner.internType(plan.SourceType)
		if err != nil {
			return builtValue{}, err
		}
		source, err := fb.buildExpr(call.Arguments[0], sourceType)
		if err != nil {
			return builtValue{}, err
		}
		value = fb.result(Operation{Kind: OpNumericConvertExact, Operands: []ValueID{source.id}, ConversionProof: conversionProofOf(plan.Intrinsic.Proof), Location: loc}, carrierType)
	case protected:
		// The intrinsic target-domain failure precedes every contract.
		if value, err = fb.buildCheckedIntegerConversionOperand(call, *plan.Intrinsic, point, func(source TypeID) (builtValue, error) {
			return fb.buildExpr(call.Arguments[0], source)
		}); err != nil {
			return builtValue{}, err
		}
	default:
		return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+" with an intrinsic range check outside try", call.Token)
	}
	return fb.constructValidated(call, plan, value, carrierType, targetType, point, protected)
}

// constructValidated runs every contract of plan that Sema did not prove over
// the carrier value, in order, and constructs the constrained value on the edge
// where all of them passed.
// Rules: rules/types/contracts.md — §§ 12, 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 18, 23.
func (fb *functionBuilder) constructValidated(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion, value builtValue, carrierType, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	loc := location(call.Token)
	runtimePredicates := 0
	checks := map[int]ValueID{}
	for _, predicate := range plan.Predicates {
		if namedContractPredicateProven(plan, predicate) {
			continue
		}
		runtimePredicates++
		if err := fb.buildContractPredicate(call, predicate, value, carrierType, targetType, checks, point, protected, loc); err != nil {
			return builtValue{}, err
		}
	}
	if protected && runtimePredicates == 0 && plan.Intrinsic == nil {
		// Every contract was decided from the type (a fixed extent against
		// its length contracts): the try point has no failure edge.
		fb.failures.routed[call] = true
	}
	if len(plan.TargetType.Contracts) == 0 {
		// Without a contract only the name changes.
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, targetType), nil
	}
	sequence, err := namedContractSequence(plan, checks)
	if err != nil {
		return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+": "+err.Error(), call.Token)
	}
	return fb.result(Operation{Kind: OpNamedConstructValidated, Operands: []ValueID{value.id}, ContractSequence: sequence, Location: loc}, targetType), nil
}

// buildContractPredicate emits one declared contract check on the carrier
// value: the predicate's ordinary expansion branches to a rejected block,
// both outcomes meet in contract.check, and control continues in a block
// entered only when the check passed (package22.md §§ 18, 23).
// Rules: rules/types/contracts.md — §§ 4–8, 13.1.
func (fb *functionBuilder) buildContractPredicate(call *ast.CallExpression, predicate sema.ResolvedContractPredicate, value builtValue, carrierType, target TypeID, checks map[int]ValueID, point sema.TryFailurePoint, protected bool, loc Location) error {
	boolType, err := fb.boolType()
	if err != nil {
		return err
	}
	rejected := fb.newBlock()
	finish := func() error {
		check, failed := fb.joinContractCheck(value, rejected, fb.contractCheckPlan(target, predicate), boolType, loc)
		checks[predicate.EffectiveIndex] = check.id
		return fb.finishContractPredicate(call, predicate, failed, point, protected, loc)
	}
	constant := func(number *big.Int) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(number), Location: loc}, carrierType)
	}
	compare := func(predicate IntegerComparePredicate, left, right ValueID) builtValue {
		return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: predicate, Operands: []ValueID{left, right}, Location: loc}, boolType)
	}
	// failIf branches to the rejected block when condition holds.
	failIf := func(condition builtValue) {
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: rejected.ID}, {Block: next.ID}}, Location: loc})
		fb.current = next
	}
	if typ, _ := fb.owner.module.Types.Lookup(carrierType); typ.Kind == TypeString {
		if predicate.Kind == "In" {
			fb.buildStringMembershipPredicate(predicate, value, carrierType, boolType, rejected, loc)
			return finish()
		}
		if err := fb.buildStringLengthContract(predicate, value, boolType, failIf, call.Token, loc); err != nil {
			return err
		}
		return finish()
	}
	if predicate.FormatBits != 0 {
		if err := fb.buildFloatContractPredicate(predicate, value, carrierType, boolType, failIf, call.Token, loc); err != nil {
			return err
		}
		return finish()
	}
	if typ, _ := fb.owner.module.Types.Lookup(carrierType); typ.Kind == TypeDecimal || typ.Kind == TypeDecimal128 {
		if err := fb.buildDecimalMembershipPredicate(predicate, value, carrierType, boolType, rejected, call.Token, loc); err != nil {
			return err
		}
		return finish()
	}
	if typ, _ := fb.owner.module.Types.Lookup(carrierType); typ.Kind == TypeEnum {
		if err := fb.buildEnumMembershipPredicate(predicate, value, carrierType, boolType, rejected, call.Token, loc); err != nil {
			return err
		}
		return finish()
	}
	switch predicate.Kind {
	case "Range":
		if predicate.Min != nil {
			failIf(compare(IntegerCompareLT, value.id, constant(predicate.Min).id))
		}
		if predicate.Max != nil {
			above := IntegerCompareGT
			if predicate.Exclusive {
				above = IntegerCompareGE
			}
			failIf(compare(above, value.id, constant(predicate.Max).id))
		}
	case "In":
		passed := fb.newBlock()
		for _, member := range predicate.Values {
			equal := compare(IntegerCompareEQ, value.id, constant(member).id)
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: rejected.ID}}, Location: loc})
		fb.current = passed
	case "Odd", "Even":
		low := fb.result(Operation{Kind: OpIntBitwise, IntegerBitwise: IntegerBitwiseAnd, Operands: []ValueID{value.id, constant(big.NewInt(1)).id}, Location: loc}, carrierType)
		odd := compare(IntegerCompareNE, low.id, constant(new(big.Int)).id)
		if predicate.Kind == "Odd" {
			odd = fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{odd.id}, Location: loc}, boolType)
		}
		failIf(odd)
	case "MultipleOf":
		// Keep the shaped divisor's sign: abs(MinInt) is not representable
		// in the signed carrier, whereas the original negative divisor is.
		divisor := new(big.Int).Set(predicate.Divisor)
		if new(big.Int).Abs(divisor).Cmp(big.NewInt(1)) == 0 {
			break
		}
		// |divisor| > 1 neither divides by zero nor overflows the remainder.
		remainder := Operation{Kind: OpIntBinaryChecked, IntegerBinary: IntegerCheckedRemainder, Operands: []ValueID{value.id, constant(divisor).id}, Operator: "%", Location: loc}
		rest, err := fb.emitCheckedOperator(remainder, carrierType, nil, nil, nil)
		if err != nil {
			return err
		}
		failIf(compare(IntegerCompareNE, rest.id, constant(new(big.Int)).id))
	case "Unique":
		if err := fb.buildFixedArrayUniqueCheck(value, predicate.Equality, rejected, call.Token, loc); err != nil {
			return err
		}
	default:
		return fb.unsupported(predicate.Kind+" contract check", call.Token)
	}
	return finish()
}

// finishContractPredicate fills the violation block of one check: the
// ContractFailure panic without try, otherwise the canonical
// ConversionError.Contract payload, or the bare ContractError of a compound
// update, routed to the enclosing try. Control
// continues in the block where the check passed.
// Rules: rules/types/contracts.md — §§ 12(2), 13.1.
func (fb *functionBuilder) finishContractPredicate(call *ast.CallExpression, predicate sema.ResolvedContractPredicate, violation *Block, point sema.TryFailurePoint, protected bool, loc Location) error {
	passed := fb.current
	fb.current = violation
	if !protected {
		if err := fb.emitPanic(diagnostics.PanicReasonContractFailure, "", false, loc); err != nil {
			return err
		}
		fb.current = passed
		return nil
	}
	failure, err := fb.contractPointError(point.ErrorType, predicate, call.Token, loc)
	if err != nil {
		return err
	}
	fb.routeFailure(call, failure, loc)
	fb.current = passed
	return nil
}

// contractPointError constructs the violation of predicate for a failure point
// of errorType: the bare ContractError of a value check outside a conversion,
// otherwise ConversionError.Contract.
// Rules: rules/types/contracts.md — §§ 12(2)–(3), 13.1.
func (fb *functionBuilder) contractPointError(errorType sema.Type, predicate sema.ResolvedContractPredicate, token lexer.Token, loc Location) (builtValue, error) {
	if errorType.Name != "ContractError" {
		return fb.contractViolationError(errorType, predicate, token, loc)
	}
	contractType, err := fb.owner.internType(errorType)
	if err != nil {
		return builtValue{}, err
	}
	return fb.contractErrorViolation(contractType, predicate, token, loc)
}

// routedArithmeticError makes the error value of a failed checked operator at
// a failure point: its ArithmeticError, or, for the update of a constrained
// destination, that error as ContractError.Arithmetic.
// Rules: rules/types/contracts.md — § 12(3); rules/foundations/operators.md — § 87(4).
func (fb *functionBuilder) routedArithmeticError(point sema.Type, errorType TypeID, reason ValueID, token lexer.Token, loc Location) (builtValue, error) {
	if point.Name != "ContractError" {
		return fb.result(Operation{Kind: OpArithmeticErrorFromReason, Operands: []ValueID{reason}, Location: loc}, errorType), nil
	}
	contract, ok := fb.owner.unionDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("ContractError union definition", token)
	}
	index := unionVariantIndexByName(contract, "Arithmetic")
	if index < 0 || contract.Variants[index].Kind != UnionVariantSingle {
		return builtValue{}, fb.unsupported("ContractError.Arithmetic", token)
	}
	payload := fb.result(Operation{Kind: OpArithmeticErrorFromReason, Operands: []ValueID{reason}, Location: loc}, contract.Variants[index].Payload)
	return fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: UnionVariantIndex(index), Operands: []ValueID{payload.id}, PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}, Location: loc}, errorType), nil
}

// contractViolationError constructs
// ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex }).
// Rules: rules/types/contracts.md — § 13.1.
func (fb *functionBuilder) contractViolationError(errorType sema.Type, predicate sema.ResolvedContractPredicate, token lexer.Token, loc Location) (builtValue, error) {
	conversionType, err := fb.owner.internType(errorType)
	if err != nil {
		return builtValue{}, err
	}
	conversion, ok := fb.owner.unionDefinition(conversionType)
	if !ok {
		return builtValue{}, fb.unsupported("ConversionError union definition", token)
	}
	contractIndex := unionVariantIndexByName(conversion, "Contract")
	if contractIndex < 0 || conversion.Variants[contractIndex].Kind != UnionVariantSingle {
		return builtValue{}, fb.unsupported("ConversionError.Contract", token)
	}
	contractType := conversion.Variants[contractIndex].Payload
	payload, err := fb.contractErrorViolation(contractType, predicate, token, loc)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: UnionVariantIndex(contractIndex), Operands: []ValueID{payload.id}, PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}, Location: loc}, conversionType), nil
}

// contractErrorViolation constructs ContractError.Violation { Kind,
// DeclarationIndex } for one violated predicate.
// Rules: rules/types/contracts.md — § 13.1.
func (fb *functionBuilder) contractErrorViolation(contractType TypeID, predicate sema.ResolvedContractPredicate, token lexer.Token, loc Location) (builtValue, error) {
	contract, ok := fb.owner.unionDefinition(contractType)
	if !ok {
		return builtValue{}, fb.unsupported("ContractError union definition", token)
	}
	violationIndex := unionVariantIndexByName(contract, "Violation")
	if violationIndex < 0 || contract.Variants[violationIndex].Kind != UnionVariantFields {
		return builtValue{}, fb.unsupported("ContractError.Violation", token)
	}
	operands := map[string]ValueID{}
	for _, field := range contract.Variants[violationIndex].PayloadFields {
		switch field.Name {
		case "Kind":
			kinds, ok := fb.owner.enumDefinition(field.Type)
			if !ok {
				return builtValue{}, fb.unsupported("ContractKind enum definition", token)
			}
			caseID, ok := enumCaseIDByName(kinds, predicate.Kind)
			if !ok {
				return builtValue{}, fb.unsupported("ContractKind."+predicate.Kind, token)
			}
			operands[field.Name] = fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: loc}, field.Type).id
		case "DeclarationIndex":
			operands[field.Name] = fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(predicate.DeclarationIndex)), Location: loc}, field.Type).id
		default:
			return builtValue{}, fb.unsupported("ContractError.Violation field "+field.Name, token)
		}
	}
	violation := Operation{Kind: OpUnionConstruct, UnionVariant: UnionVariantIndex(violationIndex), Location: loc}
	for _, field := range contract.Variants[violationIndex].PayloadFields {
		violation.Operands = append(violation.Operands, operands[field.Name])
		violation.UnionFields = append(violation.UnionFields, field.Name)
		violation.PayloadActions = append(violation.PayloadActions, UnionPayloadCopyTrivial)
	}
	return fb.result(violation, contractType), nil
}

// unionVariantIndexByName finds a variant by its declared name, or -1.
// Rules: rules/declarations/unions.md — variant identity by declared name.
func unionVariantIndexByName(definition UnionDefinition, name string) int {
	for index, variant := range definition.Variants {
		if variant.Name == name {
			return index
		}
	}
	return -1
}

// buildFloatContractPredicate checks one contract of a float carrier: Range
// with ordered comparisons against Sema's inward-rounded bounds, so NaN
// fails, and Finite through classification.
// Rules: rules/types/contracts.md — §§ 4, 8, 13.1; rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 24–26, 32.
func (fb *functionBuilder) buildFloatContractPredicate(predicate sema.ResolvedContractPredicate, value builtValue, carrierType, boolType TypeID, failIf func(builtValue), token lexer.Token, loc Location) error {
	float := func(bits uint64) builtValue {
		// The canonical bits are authoritative; the lexeme is the shortest
		// exact spelling of the same value, for printing only.
		lexeme := strconv.FormatFloat(math.Float64frombits(bits), 'g', -1, 64)
		if predicate.FormatBits == 32 {
			lexeme = strconv.FormatFloat(float64(math.Float32frombits(uint32(bits))), 'g', -1, 32)
		}
		return fb.result(Operation{Kind: OpConstFloat, FloatLexeme: lexeme, Float: &FloatConstant{Bits: bits, Format: predicate.FormatBits, Canonical: true}, Location: loc}, carrierType)
	}
	fails := func(op Operation) {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, carrierType, op)
		holds := fb.result(op, boolType)
		failIf(fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{holds.id}, Location: loc}, boolType))
	}
	switch predicate.Kind {
	case "Range":
		if predicate.MinBits != nil {
			fails(Operation{Kind: OpFloatCompare, IntegerCompare: IntegerCompareGE, Operands: []ValueID{value.id, float(*predicate.MinBits).id}, Location: loc})
		}
		if predicate.MaxBits != nil {
			upper := IntegerCompareLE
			if predicate.MaxStrict {
				upper = IntegerCompareLT
			}
			fails(Operation{Kind: OpFloatCompare, IntegerCompare: upper, Operands: []ValueID{value.id, float(*predicate.MaxBits).id}, Location: loc})
		}
	case "Finite":
		fails(Operation{Kind: OpFloatClassify, FloatCore: "finite", Operands: []ValueID{value.id}, Location: loc})
	case "In":
		// Any ordered-equal member (or NaN by classification) passes; the
		// chain's fall-through fails unconditionally.
		passed := fb.newBlock()
		member := func(holds builtValue) {
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{holds.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		for _, bits := range predicate.FloatValues {
			op := Operation{Kind: OpFloatCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{value.id, float(bits).id}, Location: loc}
			op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, carrierType, op)
			member(fb.result(op, boolType))
		}
		if predicate.FloatNaN {
			op := Operation{Kind: OpFloatClassify, FloatCore: "nan", Operands: []ValueID{value.id}, Location: loc}
			op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, carrierType, op)
			member(fb.result(op, boolType))
		}
		always := true
		failIf(fb.result(Operation{Kind: OpConstBool, Bool: &always, Location: loc}, boolType))
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: passed.ID}}, Location: loc})
		fb.current = passed
	default:
		return fb.unsupported(predicate.Kind+" contract check on a float carrier", token)
	}
	return nil
}

// buildDecimalMembershipPredicate checks an In contract of a variable-scale
// decimal carrier: the value passes when it compares equal to one exact
// member, numerically and independently of either scale, and otherwise
// branches to rejected.
// Rules: rules/types/contracts.md — §§ 5, 13.1; rules/foundations/operators.md — § 27 (decimal comparison);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 25.
func (fb *functionBuilder) buildDecimalMembershipPredicate(predicate sema.ResolvedContractPredicate, value builtValue, carrierType, boolType TypeID, rejected *Block, token lexer.Token, loc Location) error {
	if predicate.Kind != "In" || len(predicate.DecimalValues) == 0 {
		return fb.unsupported(predicate.Kind+" contract check on a variable-scale decimal carrier", token)
	}
	passed := fb.newBlock()
	for _, member := range predicate.DecimalValues {
		constant := DecimalConstant{Coefficient: new(big.Int).Set(member.Coefficient), Scale: member.Scale, Lexeme: fmt.Sprintf("%se%d", member.Coefficient, -int64(member.Scale))}
		right := fb.result(Operation{Kind: OpConstDecimal, Decimal: &constant, Location: loc}, carrierType)
		equal := fb.result(Operation{Kind: OpDecimalCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{value.id, right.id}, Location: loc}, boolType)
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
		fb.current = next
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: rejected.ID}}, Location: loc})
	fb.current = passed
	return nil
}
