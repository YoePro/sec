package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// OpDecimalConvert is the exact explicit conversion of a built-in integer
// or binary float to a decimal or decimal128, or between decimal and
// decimal128. The result is the exact value at the nearest exact scale to
// the source scale (0 for an integer or float). With ConversionFailures =
// [PrecisionLoss] its results are the candidate, the failed flag and the
// PrecisionLoss flag (the minimal coefficient does not fit, or no int32
// scale holds the value). A float source adds NonFinite first:
// [NonFinite, PrecisionLoss]. A proven exact conversion has only the result.
// Rules: rules/types/types.md — § 25; rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 23, 28.
const OpDecimalConvert OpKind = "decimal.convert"

// OpDecimalToFloat converts a decimal or decimal128 to a binary float. The
// value is rounded once from the exact decimal rational by RoundingMode, at
// the float's precision with subnormals. A rounded result beyond the finite
// range is OutOfRange, never infinity (core-library.md § 10.6(2)).
//   - The explicit conversion float(d) is exact: [OutOfRange, PrecisionLoss]
//     with nearest-even.
//   - ToFloat*([mode]) is [OutOfRange] by nearest-even or its mode.
//
// Its results are the candidate, the failed flag and one flag per failure.
// A proven exact conversion has only the candidate.
// Rules: rules/library/core-library.md — § 10.6; rules/types/types.md — § 25;
// rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 20, 23, 30.
const OpDecimalToFloat OpKind = "decimal.to-float"

// exactDecimalToFloatFailures and floatToDecimalFailures are the failures of
// the unrounded conversions, in priority order (types.md § 25(9)).
var (
	exactDecimalToFloatFailures = []sema.ConversionFailureKind{sema.ConversionFailureOutOfRange, sema.ConversionFailurePrecisionLoss}
	floatToDecimalFailures      = []sema.ConversionFailureKind{sema.ConversionFailureNonFinite, sema.ConversionFailurePrecisionLoss}
)

// verifyDecimalToFloat checks decimal.to-float: one plain decimal operand,
// a plain binary-float candidate, a known rounding and either no failures,
// [OutOfRange] or the exact [OutOfRange, PrecisionLoss] with nearest-even.
// Rules: rules/library/core-library.md — § 10.6; rules/types/types.md — § 25.
func verifyDecimalToFloat(module *Module, op Operation, values map[ValueID]Value) error {
	types := module.Types
	if len(op.Operands) != 1 || !isPlainDecimalType(types, values[op.Operands[0]].Type) {
		return fmt.Errorf("decimal.to-float requires one decimal or decimal128 operand")
	}
	known := false
	for _, kind := range floatRoundKindOf {
		known = known || kind == op.RoundingMode
	}
	if !known {
		return fmt.Errorf("decimal.to-float has unknown rounding %q", op.RoundingMode)
	}
	if len(op.Results) == 0 || integerCarrierOf(types, op.Results[0].Type) != op.Results[0].Type || !typeHasKind(types, op.Results[0].Type, TypeFloat) {
		return fmt.Errorf("decimal.to-float requires a plain binary-float candidate")
	}
	failures := op.ConversionFailures
	exact := len(failures) == 2 && failures[0] == string(sema.ConversionFailureOutOfRange) && failures[1] == string(sema.ConversionFailurePrecisionLoss)
	rounded := len(failures) == 1 && failures[0] == string(sema.ConversionFailureOutOfRange)
	switch {
	case len(failures) == 0 && len(op.Results) == 1:
		return nil
	case !exact && !rounded || len(op.Results) != 2+len(failures):
		return fmt.Errorf("decimal.to-float yields a candidate, failed and the OutOfRange reason (then PrecisionLoss when exact)")
	case exact && op.RoundingMode != "nearest-even":
		return fmt.Errorf("an exact decimal.to-float rounds nearest-even")
	}
	for _, flag := range op.Results[1:] {
		if !typeHasKind(types, flag.Type, TypeBool) {
			return fmt.Errorf("decimal.to-float requires bool flags")
		}
	}
	return nil
}

// verifyDecimalConvert checks an integer or plain decimal operand, a plain
// decimal result and either no failures or exactly PrecisionLoss.
// Rules: rules/types/types.md — § 25; rules/mlir/packages/sec-mlir-dialect_package21.md — § 28.
func verifyDecimalConvert(module *Module, op Operation, values map[ValueID]Value) error {
	types := module.Types
	if len(op.Operands) != 1 || len(op.Results) == 0 {
		return fmt.Errorf("invalid decimal.convert")
	}
	result := op.Results[0].Type
	if integerCarrierOf(types, result) != result || !typeHasKind(types, result, TypeDecimal, TypeDecimal128) {
		return fmt.Errorf("decimal.convert must produce a plain decimal or decimal128")
	}
	source := values[op.Operands[0]].Type
	float := typeHasKind(types, source, TypeFloat)
	if integerCarrierOf(types, source) != source || !(isBuiltinIntegerType(types, source) || float || typeHasKind(types, source, TypeDecimal, TypeDecimal128)) {
		return fmt.Errorf("decimal.convert converts a built-in integer, a binary float or a plain decimal")
	}
	want := []string{string(sema.ConversionFailurePrecisionLoss)}
	if float {
		want = []string{string(sema.ConversionFailureNonFinite), string(sema.ConversionFailurePrecisionLoss)}
	}
	if len(op.ConversionFailures) == 0 && len(op.Results) == 1 {
		// An unchecked conversion is exact by its types (package21.md § 39:
		// no unverified i64/i128 narrowing).
		resultBits := decimalCoefficientBitsOf(types, result)
		if typeHasKind(types, source, TypeDecimal, TypeDecimal128) && decimalCoefficientBitsOf(types, source) > resultBits {
			return fmt.Errorf("decimal.convert narrowing decimal128 to decimal needs its PrecisionLoss check")
		}
		if isBuiltinIntegerType(types, source) {
			integer, _ := types.Lookup(source)
			magnitude := int(integer.BitWidth)
			if magnitude == 0 {
				// A target-sized int/uint has the plan's width; without a
				// plan it is checked at the widest supported (64) bits.
				magnitude = int(module.PointerWidthBits)
				if magnitude == 0 {
					magnitude = 64
				}
			}
			if integer.Signed {
				magnitude--
			}
			if magnitude > resultBits-1 {
				return fmt.Errorf("decimal.convert from an integer wider than the decimal coefficient needs its PrecisionLoss check")
			}
		}
		return nil
	}
	valid := len(op.ConversionFailures) == len(want) && len(op.Results) == 2+len(want)
	for index := 0; valid && index < len(want); index++ {
		valid = op.ConversionFailures[index] == want[index]
	}
	for index := 1; valid && index < len(op.Results); index++ {
		valid = typeHasKind(types, op.Results[index].Type, TypeBool)
	}
	if !valid {
		return fmt.Errorf("decimal.convert is proven exact or fails with PrecisionLoss (after NonFinite for a float source)")
	}
	return nil
}

// exactDecimalToIntegerFailures are the failures of an exact (unrounded)
// decimal-to-integer conversion, in priority order.
var exactDecimalToIntegerFailures = []sema.ConversionFailureKind{sema.ConversionFailureOutOfRange, sema.ConversionFailurePrecisionLoss}

// buildDecimalConversion lowers an explicit unrounded conversion with a
// decimal side from Sema's ResolvedDecimalConversionPlan: integer to
// decimal and decimal to decimal are decimal.convert (exact, or checked with
// PrecisionLoss), decimal to integer is decimal.to-integer truncating with
// OutOfRange then PrecisionLoss. Failures route to the conversion's try
// point. Named targets, unit transforms and contract checks stay with their
// owners; decimal to bool compares with zero (types.md § 9.1); binary-float
// conversions are decimal.to-float (exact, OutOfRange then PrecisionLoss)
// and decimal.convert from the float (NonFinite then PrecisionLoss).
// Rules: rules/types/types.md — § 25; rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 20, 23, 26, 28.
func (fb *functionBuilder) buildDecimalConversion(call *ast.CallExpression, plan sema.ResolvedDecimalConversionPlan) (builtValue, bool, error) {
	if len(call.Arguments) != 1 || plan.RoundingMode != "" {
		return builtValue{}, false, nil
	}
	if _, rounded := fb.owner.analyzer.RoundedConversionOf(call); rounded {
		return builtValue{}, false, nil
	}
	token := call.Token
	name := plan.SourceType.Name + " to " + plan.TargetType.Name
	// A producer boundary, contract checks and unit transforms keep their
	// owners (named contract, constant and unit conversion paths).
	if plan.Unavailable != "" || plan.ContractCheck ||
		plan.Factor != nil && plan.Factor.Cmp(big.NewRat(1, 1)) != 0 || plan.Offset != nil && plan.Offset.Sign() != 0 {
		return builtValue{}, false, nil
	}
	types := fb.owner.module.Types
	sourceType, err := fb.owner.internType(plan.SourceType)
	if err != nil {
		return builtValue{}, true, err
	}
	targetType, err := fb.owner.internType(plan.TargetType)
	if err != nil {
		return builtValue{}, true, err
	}
	sourceCarrier := integerCarrierOf(types, sourceType)
	if carrier := integerCarrierOf(types, targetType); carrier != targetType {
		// A named decimal without contracts is its converted carrier under
		// the nominal identity; contracts keep the named and fixed-scale paths.
		base, known := fb.owner.analyzer.NamedScalarCarrierOf(plan.TargetType)
		if !known || len(plan.TargetType.Contracts) != 0 {
			return builtValue{}, false, nil
		}
		plan.TargetType = base
		value, handled, err := fb.buildDecimalConversion(call, plan)
		if err != nil || !handled {
			return value, handled, err
		}
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(token)}, targetType), true, nil
	}
	sourceDecimal := typeHasKind(types, sourceCarrier, TypeDecimal, TypeDecimal128)
	if sourceDecimal && typeHasKind(types, targetType, TypeBool) {
		// types.md § 9.1(4)-(6): zero at any scale is false, any other value
		// true; the conversion is infallible.
		if _, protected := fb.failurePoint(call); protected {
			fb.failures.routed[call] = true
		}
		value, err := fb.buildExpr(call.Arguments[0], sourceType)
		if err != nil {
			return builtValue{}, true, err
		}
		value = fb.readDecimalCarrier(value, call)
		loc := location(token)
		zero := DecimalConstant{Coefficient: new(big.Int), Scale: 0, Lexeme: "0e0"}
		constant := fb.result(Operation{Kind: OpConstDecimal, Decimal: &zero, Location: loc}, sourceCarrier)
		return fb.result(Operation{Kind: OpDecimalCompare, IntegerCompare: IntegerCompareNE, Operands: []ValueID{value.id, constant.id}, Location: loc}, targetType), true, nil
	}
	targetDecimal := typeHasKind(types, targetType, TypeDecimal, TypeDecimal128)
	sourceInteger := isBuiltinIntegerType(types, sourceCarrier)
	targetInteger := isBuiltinIntegerType(types, targetType)
	sourceFloat := sourceCarrier == sourceType && typeHasKind(types, sourceCarrier, TypeFloat)
	targetFloat := typeHasKind(types, targetType, TypeFloat)
	if !(targetDecimal && (sourceInteger || sourceDecimal || sourceFloat)) && !(sourceDecimal && (targetInteger || targetFloat)) {
		return builtValue{}, true, fb.unsupported("decimal conversion "+name, token)
	}
	for _, float := range []TypeID{sourceCarrier, targetType} {
		if _, wide := wideFloatType(types, float); wide {
			return builtValue{}, true, fb.unsupported("decimal conversion "+name+" of an 80-bit or 128-bit C long double", token)
		}
	}
	operand := func() (builtValue, error) {
		value, err := fb.buildExpr(call.Arguments[0], sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readDecimalCarrier(value, call), nil
	}
	point, protected := fb.failurePoint(call)
	if targetFloat {
		// types.md § 25: float(d) is exact-or-fail; the candidate is the
		// nearest-even value.
		template := Operation{Kind: OpDecimalToFloat, RoundingMode: "nearest-even"}
		if len(plan.Failures) == 0 {
			if protected {
				fb.failures.routed[call] = true
			}
			value, err := operand()
			if err != nil {
				return builtValue{}, true, err
			}
			template.Operands, template.Location = []ValueID{value.id}, location(token)
			return fb.result(template, targetType), true, nil
		}
		if !sameFailures(plan.Failures, exactDecimalToFloatFailures) {
			return builtValue{}, true, fb.unsupported("decimal conversion "+name+" without its OutOfRange/PrecisionLoss plan", token)
		}
		if !protected {
			return builtValue{}, true, fb.unsupported("checked decimal conversion "+name+" (needs try)", token)
		}
		numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.SourceType, TargetType: plan.TargetType, Failures: plan.Failures, RuntimeCheck: true}
		value, err := fb.buildCheckedConversionWith(call, numeric, point, targetType, operand, template)
		return value, true, err
	}
	if targetInteger {
		if len(plan.Failures) == 0 && plan.Constant != nil && plan.Constant.IsInt() {
			// `int(3.0m)`: Sema evaluated the conversion of a constant, whose
			// operand has no effect (types.md § 25(7)).
			if protected {
				fb.failures.routed[call] = true
			}
			return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Constant.Num()), Location: location(token)}, targetType), true, nil
		}
		if !sameFailures(plan.Failures, exactDecimalToIntegerFailures) {
			return builtValue{}, true, fb.unsupported("decimal conversion "+name+" without its OutOfRange/PrecisionLoss plan", token)
		}
		if !protected {
			return builtValue{}, true, fb.unsupported("checked decimal conversion "+name+" (needs try)", token)
		}
		numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.SourceType, TargetType: plan.TargetType, Failures: plan.Failures, RuntimeCheck: true}
		value, err := fb.buildCheckedConversionWith(call, numeric, point, targetType, operand, Operation{Kind: OpDecimalToInteger, RoundingMode: "truncate"})
		return value, true, err
	}
	if len(plan.Failures) == 0 {
		if protected {
			// Proven exact: the try point has no failure edge.
			fb.failures.routed[call] = true
		}
		value, err := operand()
		if err != nil || value.typ == targetType {
			return value, true, err
		}
		return fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Location: location(token)}, targetType), true, nil
	}
	wantFailures := []sema.ConversionFailureKind{sema.ConversionFailurePrecisionLoss}
	if sourceFloat {
		wantFailures = floatToDecimalFailures
	}
	if !sameFailures(plan.Failures, wantFailures) {
		return builtValue{}, true, fb.unsupported("decimal conversion "+name+" without its failure plan", token)
	}
	if !protected {
		return builtValue{}, true, fb.unsupported("checked decimal conversion "+name+" (needs try)", token)
	}
	numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.SourceType, TargetType: plan.TargetType, Failures: plan.Failures, RuntimeCheck: true}
	value, err := fb.buildCheckedConversionWith(call, numeric, point, targetType, operand, Operation{Kind: OpDecimalConvert})
	return value, true, err
}

// sameFailures reports whether two ordered failure lists are equal.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — § 41.
func sameFailures(got, want []sema.ConversionFailureKind) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

// buildDecimalToIntegerMember lowers ToInt/ToInt32/ToInt64/ToInt128 and
// ToFloat/ToFloat32/ToFloat64 of a decimal value to Result[T,
// ConversionError]. A runtime mode dispatches over the RoundingMode cases.
// The success edge is Ok(candidate), and each reason flag is its
// payload-less ConversionError variant.
//   - ToInt* without a mode is the exact truncating decimal.to-integer with
//     OutOfRange then PrecisionLoss; with a mode it rounds once and has
//     only OutOfRange.
//   - ToFloat* is decimal.to-float by nearest-even or the mode, with only
//     OutOfRange (§ 10.6(2)).
//
// Rules: rules/library/core-library.md — §§ 10.2, 10.6; rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 20, 23.
func (fb *functionBuilder) buildDecimalToIntegerMember(plan sema.ResolvedDecimalMemberPlan, value builtValue, arguments []ast.Expression, resultType, boolType TypeID, token lexer.Token) (builtValue, error) {
	loc := location(token)
	if plan.ResultType.Kind != sema.ResultType || len(plan.ResultType.TypeArgs) != 2 {
		return builtValue{}, fb.unsupported("decimal "+plan.Name+" without its Result type", token)
	}
	integerType, err := fb.owner.internType(plan.ResultType.TypeArgs[0])
	if err != nil {
		return builtValue{}, err
	}
	errorType, err := fb.owner.internType(plan.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	toFloat := typeHasKind(fb.owner.module.Types, integerType, TypeFloat) && integerCarrierOf(fb.owner.module.Types, integerType) == integerType
	if !isBuiltinIntegerType(fb.owner.module.Types, integerType) && !toFloat {
		return builtValue{}, fb.unsupported("decimal "+plan.Name+" to a non-integer", token)
	}
	kind, defaultMode := OpDecimalToInteger, "truncate"
	if toFloat {
		kind, defaultMode = OpDecimalToFloat, "nearest-even"
	}
	definition, ok := fb.owner.unionDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("ConversionError union definition", token)
	}
	failures := []string{string(sema.ConversionFailureOutOfRange)}
	if plan.RoundingArgument < 0 && !toFloat {
		failures = append(failures, string(sema.ConversionFailurePrecisionLoss))
	}
	variants := make([]UnionVariantIndex, len(failures))
	for position, failure := range failures {
		found := false
		for index, variant := range definition.Variants {
			if variant.Name == failure && variant.Kind == UnionVariantEmpty {
				variants[position], found = UnionVariantIndex(index), true
			}
		}
		if !found {
			return builtValue{}, fb.unsupported("ConversionError."+failure, token)
		}
	}
	// emit converts by one fixed mode and branches its results to join.
	join := fb.newBlock()
	parameters := []Value{fb.newValue(integerType, OwnershipImmediate, loc), fb.newValue(boolType, OwnershipImmediate, loc)}
	for range failures {
		parameters = append(parameters, fb.newValue(boolType, OwnershipImmediate, loc))
	}
	join.Parameters = parameters
	emit := func(mode string) {
		results := []Value{fb.newValue(integerType, OwnershipImmediate, loc)}
		for range parameters[1:] {
			results = append(results, fb.newValue(boolType, OwnershipImmediate, loc))
		}
		fb.emit(Operation{Kind: kind, RoundingMode: mode, ConversionFailures: failures, Operands: []ValueID{value.id}, Results: results, Location: loc})
		arguments := make([]ValueID, len(results))
		for index, result := range results {
			arguments[index] = result.ID
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: arguments}}, Location: loc})
	}
	switch {
	case plan.RoundingArgument < 0:
		emit(defaultMode)
	case plan.RoundingMode != "":
		mode := floatRoundKindOf[plan.RoundingMode]
		if mode == "" {
			return builtValue{}, fb.unsupported("decimal "+plan.Name+" rounding "+plan.RoundingMode, token)
		}
		emit(mode)
	default:
		if err := fb.dispatchRoundingMode(plan, arguments, boolType, token, emit); err != nil {
			return builtValue{}, err
		}
	}
	fb.current = join
	failed := parameters[1]
	errorBlock, successBlock, done := fb.newBlock(), fb.newBlock(), fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	done.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: loc})
	fb.current = errorBlock
	for position := range failures {
		if position < len(failures)-1 {
			reasonBlock, next := fb.newBlock(), fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{parameters[2+position].ID}, Successors: []BranchTarget{{Block: reasonBlock.ID}, {Block: next.ID}}, Location: loc})
			fb.current = reasonBlock
			fb.branchConversionErr(variants[position], errorType, resultType, done, loc)
			fb.current = next
			continue
		}
		// The last remaining reason is the one that holds.
		fb.branchConversionErr(variants[position], errorType, resultType, done, loc)
	}
	fb.current = successBlock
	okResult := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{parameters[0].ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: done.ID, Arguments: []ValueID{okResult.id}}}, Location: loc})
	fb.current = done
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// branchConversionErr builds Err(ConversionError.variant) and branches it to
// done.
// Rules: rules/library/core-library.md — § 10.6.
func (fb *functionBuilder) branchConversionErr(variant UnionVariantIndex, errorType, resultType TypeID, done *Block, loc Location) {
	errorValue := fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: variant, Location: loc}, errorType)
	errResult := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{errorValue.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: done.ID, Arguments: []ValueID{errResult.id}}}, Location: loc})
}

// dispatchRoundingMode evaluates a runtime RoundingMode argument and calls
// emit once per enum case, in declaration order, on the path where the
// argument equals that case; the last case needs no comparison. emit must
// end its block with a branch.
// Rules: rules/library/core-library.md — § 10.3.
func (fb *functionBuilder) dispatchRoundingMode(plan sema.ResolvedDecimalMemberPlan, arguments []ast.Expression, boolType TypeID, token lexer.Token, emit func(mode string)) error {
	loc := location(token)
	index := plan.RoundingArgument
	if index < 0 || index >= len(arguments) || index+1 >= len(plan.Operands) {
		return fb.unsupported("decimal "+plan.Name+" without its RoundingMode argument", token)
	}
	modeType, err := fb.owner.internType(plan.Operands[index+1].Type)
	if err != nil {
		return err
	}
	definition, ok := fb.owner.enumDefinition(modeType)
	if !ok || len(definition.Cases) == 0 {
		return fb.unsupported("RoundingMode enum definition", token)
	}
	mode, err := fb.buildExpr(arguments[index], modeType)
	if err != nil {
		return err
	}
	for position, enumCase := range definition.Cases {
		kind := floatRoundKindOf[enumCase.Name]
		if kind == "" {
			return fb.unsupported("RoundingMode."+enumCase.Name, token)
		}
		if position == len(definition.Cases)-1 {
			emit(kind)
			return nil
		}
		constant := fb.result(Operation{Kind: OpEnumConstant, EnumCase: enumCase.ID, Location: loc}, modeType)
		equal := fb.result(Operation{Kind: OpEnumCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{mode.id, constant.id}, Location: loc}, boolType)
		taken, next := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: taken.ID}, {Block: next.ID}}, Location: loc})
		fb.current = taken
		emit(kind)
		fb.current = next
	}
	return nil
}
