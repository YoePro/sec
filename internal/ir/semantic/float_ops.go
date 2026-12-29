package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
	"sec/internal/sema/constant"
)

// Floating operations of Package 20 admitted early for the binary float
// subset: negation, the five arithmetic kinds and the six comparisons over
// one float type (float, float32, float64). Unary plus is an SSA identity.
// None fails at run time: overflow gives infinity and a zero divisor gives
// an infinity or NaN (package20.md §§ 20–26, 63–65).
const (
	OpFloatNeg     OpKind = "float.neg"
	OpFloatBinary  OpKind = "float.binary"
	OpFloatCompare OpKind = "float.compare"
)

// FloatBinaryKind is the arithmetic kind of float.binary; rem is the
// truncation remainder (package20.md § 23).
type FloatBinaryKind string

const (
	FloatBinaryAdd FloatBinaryKind = "add"
	FloatBinarySub FloatBinaryKind = "sub"
	FloatBinaryMul FloatBinaryKind = "mul"
	FloatBinaryDiv FloatBinaryKind = "div"
	FloatBinaryRem FloatBinaryKind = "rem"
)

func validFloatBinaryKind(kind FloatBinaryKind) bool {
	switch kind {
	case FloatBinaryAdd, FloatBinarySub, FloatBinaryMul, FloatBinaryDiv, FloatBinaryRem:
		return true
	}
	return false
}

// FloatConstant is the format-precise payload of const.float: the binary
// format and its canonical bit pattern, rounded once from the exact source
// value (package20.md §§ 12–19).
type FloatConstant struct {
	Bits      uint64
	High      uint64 // the bits above the lowest 64 of an 80- or 128-bit pattern
	Format    uint16 // 32, 64, 80 or 128
	Canonical bool
}

// Hex spells the whole bit pattern.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — § 74.
func (float FloatConstant) Hex() string {
	if float.High != 0 {
		return fmt.Sprintf("%x%016x", float.High, float.Bits)
	}
	return fmt.Sprintf("%x", float.Bits)
}

// floatLiteralBits rounds a source float literal directly into binary32 or
// binary64 with round-to-nearest, ties-to-even — never through a wider
// format. Base-prefixed integer forms (`0x10g`) denote the exact integer.
// A finite literal beyond the format's finite range is rejected; a tiny one
// becomes a subnormal or signed zero.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§13–17,82.
func floatLiteralBits(lexeme string, format uint16) (uint64, error) {
	return constant.FloatLiteralBits(lexeme, format)
}

// floatFormat is the binary format of a float type: float32 and float64 by
// name, and plain float by the module's plan width (MD-014). A named float
// uses its carrier's format (MD-150).
func (b *builder) floatFormat(typeID TypeID) (uint16, bool) {
	typ, ok := floatScalarType(b.module.Types, typeID)
	if !ok || typ.Kind != TypeFloat {
		return 0, false
	}
	if typ.BitWidth == 32 || typ.BitWidth == 64 {
		return typ.BitWidth, true
	}
	if width := b.module.PointerWidthBits; typ.BitWidth == 0 && (width == 32 || width == 64) {
		return width, true
	}
	return 0, false
}

// wideFloatFormat reports the two formats of C's `long double` that no Sec
// float has: x87's 80 bits and IEEE binary128.
// Rules: rules/platform/ffi.md — § 5.
func wideFloatFormat(bits uint16) bool { return bits == 80 || bits == 128 }

// wideFloatType is wideFloatFormat of a float type or a named type over one; a
// decimal of 128 bits is none.
// Rules: rules/platform/ffi.md — § 5; rules/types/types.md — § 11.
func wideFloatType(types *TypeTable, id TypeID) (uint16, bool) {
	typ, ok := floatScalarType(types, id)
	return typ.BitWidth, ok && typ.Kind == TypeFloat && wideFloatFormat(typ.BitWidth)
}

// validFloatPayload checks that a constant's bits fit its format.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 74, 76.
func validFloatPayload(float FloatConstant) bool {
	switch float.Format {
	case 32:
		return float.Bits>>32 == 0 && float.High == 0
	case 64:
		return float.High == 0
	case 80:
		return float.High>>16 == 0
	}
	return float.Format == 128
}

// buildFloatConstant interns a float literal with its canonical bits.
func (fb *functionBuilder) buildFloatConstant(lexeme string, typeID TypeID, loc Location) (builtValue, error) {
	format, ok := fb.owner.floatFormat(typeID)
	if bits, wide := wideFloatType(fb.owner.module.Types, typeID); !ok && wide {
		high, low, err := constant.WideFloatLiteralBits(lexeme, bits)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpConstFloat, FloatLexeme: lexeme, Float: &FloatConstant{Bits: low, High: high, Format: bits, Canonical: true}, Location: loc}, typeID), nil
	}
	if !ok {
		return fb.result(Operation{Kind: OpConstFloat, FloatLexeme: lexeme, Location: loc}, typeID), nil
	}
	bits, err := floatLiteralBits(lexeme, format)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpConstFloat, FloatLexeme: lexeme, Float: &FloatConstant{Bits: bits, Format: format, Canonical: true}, Location: loc}, typeID), nil
}

func verifyFloatOperation(module *Module, op Operation, values map[ValueID]Value) error {
	isFloat := func(id TypeID) bool { return typeHasKind(module.Types, id, TypeFloat) }
	switch op.Kind {
	case OpFloatNeg:
		if len(op.Operands) != 1 || len(op.Results) != 1 || !isFloat(values[op.Operands[0]].Type) || op.Results[0].Type != values[op.Operands[0]].Type {
			return fmt.Errorf("invalid float.neg")
		}
	case OpFloatBinary:
		if !validFloatBinaryKind(op.FloatBinary) || len(op.Operands) != 2 || len(op.Results) != 1 ||
			!isFloat(values[op.Operands[0]].Type) || values[op.Operands[0]].Type != values[op.Operands[1]].Type ||
			op.Results[0].Type != values[op.Operands[0]].Type {
			return fmt.Errorf("invalid float.binary")
		}
	case OpFloatCompare:
		if !validIntegerComparePredicate(op.IntegerCompare) || len(op.Operands) != 2 || len(op.Results) != 1 ||
			!isFloat(values[op.Operands[0]].Type) || values[op.Operands[0]].Type != values[op.Operands[1]].Type ||
			!typeHasKind(module.Types, op.Results[0].Type, TypeBool) {
			return fmt.Errorf("invalid float.compare (operand types %d and %d)", values[op.Operands[0]].Type, values[op.Operands[1]].Type)
		}
	}
	return nil
}

// buildShapedFloatSign lowers `-literal` / `+literal` whose untyped operand
// the float context shaped (package20.md § 17: `-0.0g` is positive-zero
// literal shaping followed by floating negation, giving negative zero).
func (fb *functionBuilder) buildShapedFloatSign(expr ast.Expression) (builtValue, bool, error) {
	prefix, ok := expr.(*ast.PrefixExpression)
	if !ok || (prefix.Operator != "-" && prefix.Operator != "+") {
		return builtValue{}, false, nil
	}
	resolved, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok || resolved.Kind != sema.FloatType {
		return builtValue{}, false, nil
	}
	typeID, err := fb.owner.internType(resolved)
	if err != nil {
		return builtValue{}, true, err
	}
	// A contract-bearing type admits the signed value but not necessarily
	// the unsigned operand (-80.0 of `range -100..50`): the sign is applied
	// in the carrier and only the Sema-proven result becomes T.
	operandType := typeID
	if named, _ := fb.owner.module.Types.Lookup(typeID); named.Kind == TypeNamed && len(named.Contracts) > 0 {
		operandType = integerCarrierOf(fb.owner.module.Types, typeID)
	}
	operand, err := fb.buildExpr(prefix.Right, operandType)
	if err != nil {
		return builtValue{}, true, err
	}
	if operand.typ != operandType {
		return builtValue{}, true, fmt.Errorf("shaped float sign operand type mismatch")
	}
	signed := operand
	if prefix.Operator == "-" {
		signed = fb.result(Operation{Kind: OpFloatNeg, Operands: []ValueID{operand.id}, Location: location(prefix.Token)}, operandType)
	}
	if operandType != typeID {
		signed = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{signed.id}, Location: location(prefix.Token)}, typeID)
	}
	return signed, true, nil
}

// P20 core floating operations (package20.md §§ 28–36, 63, 66–68): total,
// allocation-free and without a failure edge. float.minimum/maximum
// propagate NaN; float.property has no operand.
const (
	OpFloatAbs      OpKind = "float.abs"
	OpFloatMinimum  OpKind = "float.minimum"
	OpFloatMaximum  OpKind = "float.maximum"
	OpFloatClassify OpKind = "float.classify"
	OpFloatRound    OpKind = "float.round"
	OpFloatProperty OpKind = "float.property"
	// OpFloatClampChecked is FloatClampCheckedOp (§ 69): the clamped value
	// and a failed flag for invalid bounds (a NaN bound or minimum > maximum).
	OpFloatClampChecked OpKind = "float.clamp-checked"
)

var (
	floatClassifyKinds = map[string]bool{"finite": true, "infinite": true, "nan": true, "normal": true, "subnormal": true}
	floatRoundKinds    = map[string]bool{"floor": true, "ceiling": true, "truncate": true, "nearest-even": true, "nearest-away": true, "away-from-zero": true}
	floatPropertyKinds = map[string]bool{"min": true, "max": true, "epsilon": true, "infinity": true, "negative-infinity": true, "nan": true}
)

// floatCoreMethodOperations maps a compiler-known float method to its
// operation and kind; Clamp is absent (it needs Result/try lowering).
var floatCoreMethodOperations = map[string]struct {
	kind OpKind
	core string
}{
	"CKM-FLOAT-ABS": {OpFloatAbs, ""}, "CKM-FLOAT-MIN": {OpFloatMinimum, ""}, "CKM-FLOAT-MAX": {OpFloatMaximum, ""},
	"CKM-FLOAT-ISFINITE": {OpFloatClassify, "finite"}, "CKM-FLOAT-ISINFINITE": {OpFloatClassify, "infinite"},
	"CKM-FLOAT-ISNAN": {OpFloatClassify, "nan"}, "CKM-FLOAT-ISNORMAL": {OpFloatClassify, "normal"},
	"CKM-FLOAT-ISSUBNORMAL": {OpFloatClassify, "subnormal"},
	"CKM-FLOAT-ISPOSITIVE":  {OpFloatCompare, string(IntegerCompareGT)}, "CKM-FLOAT-ISNEGATIVE": {OpFloatCompare, string(IntegerCompareLT)},
	"CKM-FLOAT-FLOOR": {OpFloatRound, "floor"}, "CKM-FLOAT-CEILING": {OpFloatRound, "ceiling"},
	"CKM-FLOAT-TRUNCATE": {OpFloatRound, "truncate"}, "CKM-FLOAT-ROUND": {OpFloatRound, "nearest-even"},
}

// floatPropertyKind maps a compiler-known float associated property ID to
// its float.property kind.
var floatPropertyKind = map[string]string{
	"CKM-FLOAT-MIN": "min", "CKM-FLOAT-MAX": "max", "CKM-FLOAT-EPSILON": "epsilon",
	"CKM-FLOAT-INFINITY": "infinity", "CKM-FLOAT-NEGATIVEINFINITY": "negative-infinity", "CKM-FLOAT-NAN": "nan",
}

// buildNumericTypeProperty lowers a resolved numeric associated property:
// integer Min/Max/Bits are exact constants of the property's type and float
// properties are float.property of the receiver type (core-library.md
// §§ 7.1, 8.1, 9.1); a constrained float's Min/Max is Sema's contract-derived
// constant (§ 9.4(6)).
func (fb *functionBuilder) buildNumericTypeProperty(expr *ast.MemberExpression, member sema.CompilerKnownMember, typeID TypeID) (builtValue, bool, error) {
	loc := location(expr.Property.Token)
	resolved, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok {
		return builtValue{}, false, nil
	}
	switch member.ID {
	case "CKM-NUMERIC-UNIT":
		value, err := fb.buildNumericUnitProperty(expr, typeID)
		return value, true, err
	case "CKM-NUMERIC-MIN", "CKM-NUMERIC-MAX", "CKM-NUMERIC-BITS":
		resultType, err := fb.owner.internType(resolved)
		if err != nil {
			return builtValue{}, true, err
		}
		owner, typed := fb.owner.analyzer.StaticMemberOwnerOf(expr)
		if !typed {
			return builtValue{}, true, fb.unsupported(member.Name+" of an unresolved integer type", expr.Property.Token)
		}
		value, known := integerTypeProperty(owner, member.ID)
		if !known {
			return builtValue{}, true, fb.unsupported(member.Name+" of a target-sized integer without a CompilationPlan", expr.Property.Token)
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: loc}, resultType), true, nil
	}
	kind, isFloat := floatPropertyKind[member.ID]
	if !isFloat || resolved.Kind != sema.FloatType {
		return builtValue{}, false, nil
	}
	resultType, err := fb.owner.internType(resolved)
	if err != nil {
		return builtValue{}, true, err
	}
	// MD-150 § 7(2): Min/Max of a constrained float are the contract-derived
	// extrema Sema resolved, never the carrier constant.
	if lexeme, derived := fb.owner.analyzer.FloatAssociatedConstantOf(expr); derived {
		value, err := fb.buildFloatConstant(lexeme, resultType, loc)
		return value, true, err
	}
	return fb.result(Operation{Kind: OpFloatProperty, FloatCore: kind, Location: loc}, resultType), true, nil
}

// integerTypeProperty is the exact Min, Max or Bits of an integer type with a
// resolved value domain.
func integerTypeProperty(typ sema.Type, id string) (*big.Int, bool) {
	if typ.MinInteger == nil || typ.MaxInteger == nil {
		return nil, false
	}
	switch id {
	case "CKM-NUMERIC-MIN":
		return new(big.Int).Set(typ.MinInteger), true
	case "CKM-NUMERIC-MAX":
		return new(big.Int).Set(typ.MaxInteger), true
	}
	bits := typ.MaxInteger.BitLen()
	if typ.MinInteger.Sign() < 0 {
		bits++
	}
	return big.NewInt(int64(bits)), true
}

// buildFloatCoreCall lowers a total float core method call on its receiver
// and same-type arguments, evaluated left to right.
func (fb *functionBuilder) buildFloatCoreCall(call *ast.CallExpression, member *ast.MemberExpression, known sema.CompilerKnownMember) (builtValue, bool, error) {
	if known.ID == "CKM-FLOAT-CLAMP" {
		value, err := fb.buildFloatClamp(call, member)
		return value, true, err
	}
	return fb.buildFloatCoreMember(call, member, known, call.Arguments)
}

// buildFloatCoreProperty lowers the MD-150 property form (value.Abs,
// value.IsNaN, value.Floor, ...) to the same float operation as the former
// method, keeping the receiver's exact type as the value result.
// Rules: rules/library/core-library.md — §§ 9.3–9.4; rules/mlir/packages/sec-mlir-dialect_package20.md — Amendment MD-150.
func (fb *functionBuilder) buildFloatCoreProperty(member *ast.MemberExpression, known sema.CompilerKnownMember) (builtValue, bool, error) {
	if plan, checked := fb.owner.analyzer.FloatCheckedGetterPlanOf(member); checked {
		value, err := fb.buildFloatCheckedGetter(member, known, plan)
		return value, true, err
	}
	if known.Kind != sema.CompilerKnownProperty || known.Result.Kind == sema.ResultType {
		return builtValue{}, false, nil
	}
	return fb.buildFloatCoreMember(member, member, known, nil)
}

// buildFloatCoreMember lowers one total float core member on its receiver and
// exact-type arguments, evaluated left to right; result is the expression
// whose resolved type is the classification bool.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 29–36.
func (fb *functionBuilder) buildFloatCoreMember(result ast.Expression, member *ast.MemberExpression, known sema.CompilerKnownMember, arguments []ast.Expression) (builtValue, bool, error) {
	operation, ok := floatCoreMethodOperations[known.ID]
	if !ok {
		return builtValue{}, false, nil
	}
	receiverType, typed := fb.observedType(member.Object)
	if !typed || receiverType.Kind != sema.FloatType {
		return builtValue{}, true, fb.unsupported("float core method without a resolved float receiver", member.Property.Token)
	}
	floatType, err := fb.owner.internType(receiverType)
	if err != nil {
		return builtValue{}, true, err
	}
	receiver, err := fb.buildObservedValue(member.Object, floatType)
	if err != nil {
		return builtValue{}, true, err
	}
	operands := []ValueID{receiver.id}
	for _, argument := range arguments {
		value, err := fb.buildExpr(argument, floatType)
		if err != nil {
			return builtValue{}, true, err
		}
		operands = append(operands, value.id)
	}
	resultType := floatType
	if operation.kind == OpFloatClassify || operation.kind == OpFloatCompare {
		boolean, typed := fb.owner.analyzer.ResolvedTypeOf(result)
		if !typed {
			return builtValue{}, true, fb.unsupported("untyped float classification", member.Property.Token)
		}
		if resultType, err = fb.owner.internType(boolean); err != nil {
			return builtValue{}, true, err
		}
	}
	op := Operation{Kind: operation.kind, Operands: operands, FloatCore: operation.core, Location: location(member.Property.Token)}
	if operation.kind == OpFloatCompare {
		// The sign tests are ordinary comparisons with zero, so both signed
		// zeros and NaN are neither positive nor negative (§ 9.3.1).
		zero, err := fb.buildFloatConstant("0.0", floatType, op.Location)
		if err != nil {
			return builtValue{}, true, err
		}
		op.Operands, op.FloatCore, op.IntegerCompare = append(operands, zero.id), "", IntegerComparePredicate(operation.core)
	}
	op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, floatType, op)
	return fb.result(op, resultType), true, nil
}

func verifyFloatCoreOperation(module *Module, op Operation, values map[ValueID]Value) error {
	isFloat := func(id TypeID) bool { return typeHasKind(module.Types, id, TypeFloat) }
	if len(op.Results) != 1 {
		return fmt.Errorf("%s requires one result", op.Kind)
	}
	result := op.Results[0].Type
	switch op.Kind {
	case OpFloatProperty:
		if len(op.Operands) != 0 || !floatPropertyKinds[op.FloatCore] || !isFloat(result) {
			return fmt.Errorf("invalid float.property %q", op.FloatCore)
		}
		return nil
	case OpFloatMinimum, OpFloatMaximum:
		if len(op.Operands) != 2 || op.FloatCore != "" || values[op.Operands[1]].Type != values[op.Operands[0]].Type {
			return fmt.Errorf("invalid %s", op.Kind)
		}
	case OpFloatAbs:
		if len(op.Operands) != 1 || op.FloatCore != "" {
			return fmt.Errorf("invalid float.abs")
		}
	case OpFloatRound:
		if len(op.Operands) != 1 || !floatRoundKinds[op.FloatCore] {
			return fmt.Errorf("invalid float.round %q", op.FloatCore)
		}
	case OpFloatClassify:
		if len(op.Operands) != 1 || !floatClassifyKinds[op.FloatCore] || !isFloat(values[op.Operands[0]].Type) || !typeHasKind(module.Types, result, TypeBool) {
			return fmt.Errorf("invalid float.classify %q", op.FloatCore)
		}
		return nil
	}
	if !isFloat(values[op.Operands[0]].Type) || result != values[op.Operands[0]].Type {
		return fmt.Errorf("%s must produce its operand's float type", op.Kind)
	}
	return nil
}

// buildFloatClamp lowers `x.Clamp(minimum, maximum)` to float.clamp-checked
// and builds its Result[T, RangeError]: Err(RangeError.InvalidRange) when a
// bound is NaN or minimum > maximum, otherwise Ok of the clamped value, which
// is NaN for a NaN input (package20.md §§ 31, 69).
func (fb *functionBuilder) buildFloatClamp(call *ast.CallExpression, member *ast.MemberExpression) (builtValue, error) {
	receiverType, typed := fb.owner.analyzer.ResolvedTypeOf(member.Object)
	resultSemaType, resultTyped := fb.owner.analyzer.ResolvedTypeOf(call)
	if !typed || !resultTyped || receiverType.Kind != sema.FloatType || len(call.Arguments) != 2 || resultSemaType.Kind != sema.ResultType || len(resultSemaType.TypeArgs) != 2 {
		return builtValue{}, fb.unsupported("float Clamp without resolved float and Result types", member.Property.Token)
	}
	floatType, err := fb.owner.internType(receiverType)
	if err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internType(resultSemaType)
	if err != nil {
		return builtValue{}, err
	}
	errorType, err := fb.owner.internType(resultSemaType.TypeArgs[1])
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.enumDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("RangeError enum definition", member.Property.Token)
	}
	caseID, ok := enumCaseIDByName(definition, "InvalidRange")
	if !ok {
		return builtValue{}, fb.unsupported("RangeError.InvalidRange", member.Property.Token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	operands := []ValueID{}
	for _, expr := range []ast.Expression{member.Object, call.Arguments[0], call.Arguments[1]} {
		value, err := fb.buildExpr(expr, floatType)
		if err != nil {
			return builtValue{}, err
		}
		operands = append(operands, value.id)
	}
	loc := location(member.Property.Token)
	clamped := fb.newValue(floatType, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	op := Operation{Kind: OpFloatClampChecked, Operands: operands, Results: []Value{clamped, failed}, Location: loc}
	op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, floatType, op)
	fb.emit(op)
	errorBlock, successBlock, merge := fb.newBlock(), fb.newBlock(), fb.newBlock()
	parameter := fb.newValue(resultType, OwnershipImmediate, loc)
	merge.Parameters = []Value{parameter}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: loc})
	fb.current = errorBlock
	invalid := fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: loc}, errorType)
	failure := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{invalid.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{failure.id}}}, Location: loc})
	fb.current = successBlock
	success := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{clamped.ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{success.id}}}, Location: loc})
	fb.current = merge
	return builtValue{id: parameter.ID, typ: resultType}, nil
}

func verifyFloatClampOperation(module *Module, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 3 || len(op.Results) != 2 || !typeHasKind(module.Types, values[op.Operands[0]].Type, TypeFloat) ||
		values[op.Operands[1]].Type != values[op.Operands[0]].Type || values[op.Operands[2]].Type != values[op.Operands[0]].Type ||
		op.Results[0].Type != values[op.Operands[0]].Type || !typeHasKind(module.Types, op.Results[1].Type, TypeBool) {
		return fmt.Errorf("invalid float.clamp-checked")
	}
	return nil
}

// buildFloatCheckedGetter lowers a value-producing getter of a constrained
// float whose result can violate its contracts: the receiver's carrier value,
// the P20 candidate operation in the carrier, every effective contract in
// declaration order with a violation constructing
// Err(ContractError.Violation { Kind, DeclarationIndex }), and Ok(T) only on
// the path where every check passed. No unchecked T is materialized.
// Rules: rules/library/core-library.md — § 9.4(4); rules/types/contracts.md — § 13.1.
func (fb *functionBuilder) buildFloatCheckedGetter(member *ast.MemberExpression, known sema.CompilerKnownMember, plan sema.FloatCheckedGetterPlan) (builtValue, error) {
	token := member.Property.Token
	if plan.Unavailable != "" {
		return builtValue{}, fb.unsupported("checked "+plan.ReceiverType.Name+"."+plan.Member+": "+plan.Unavailable, token)
	}
	operation, ok := floatCoreMethodOperations[known.ID]
	if !ok {
		return builtValue{}, fb.unsupported("float getter "+known.ID, token)
	}
	loc := location(token)
	receiverType, err := fb.owner.internType(plan.ReceiverType)
	if err != nil {
		return builtValue{}, err
	}
	carrierType, err := fb.owner.internType(plan.CarrierType)
	if err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internType(plan.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	contractType, err := fb.owner.internType(plan.ResultType.TypeArgs[1])
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	receiver, err := fb.buildExpr(member.Object, receiverType)
	if err != nil {
		return builtValue{}, err
	}
	read := receiver
	if receiverType != carrierType {
		read = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{receiver.id}, Location: loc}, carrierType)
	}
	op := Operation{Kind: operation.kind, Operands: []ValueID{read.id}, FloatCore: operation.core, Location: loc}
	op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, carrierType, op)
	candidate := fb.result(op, carrierType)
	join := fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	checks := map[int]ValueID{}
	for _, predicate := range plan.Predicates {
		rejected := fb.newBlock()
		failIf := func(condition builtValue) {
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: rejected.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		if err := fb.buildFloatContractPredicate(predicate, candidate, carrierType, boolType, failIf, token, loc); err != nil {
			return builtValue{}, err
		}
		// package22.md §§ 18, 23: the expansion meets in contract.check,
		// whose false edge builds this contract's violation.
		check, violation := fb.joinContractCheck(candidate, rejected, fb.contractCheckPlan(receiverType, predicate), boolType, loc)
		checks[predicate.EffectiveIndex] = check.id
		passed := fb.current
		fb.current = violation
		failure, err := fb.contractErrorViolation(contractType, predicate, token, loc)
		if err != nil {
			return builtValue{}, err
		}
		errResult := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{failure.id}, Location: loc}, resultType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{errResult.id}}}, Location: loc})
		fb.current = passed
	}
	sequence, err := namedContractSequence(sema.ResolvedNamedContractConversion{Predicates: plan.Predicates}, checks)
	if err != nil {
		return builtValue{}, fb.unsupported(plan.Member+" on "+plan.ReceiverType.Name+": "+err.Error(), token)
	}
	value := fb.result(Operation{Kind: OpNamedConstructValidated, Operands: []ValueID{candidate.id}, ContractSequence: sequence, Location: loc}, receiverType)
	okResult := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{value.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{okResult.id}}}, Location: loc})
	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}
