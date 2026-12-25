package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// P23 phase A string value operations (sec-mlir-dialect_package23.md §§ 5,
// 10, 12, 33, 38): read-only observations of an immutable string value that
// need no P15-P19 Place, ownership or allocation facts. The physical string
// descriptor is the plan's (layout.md § 20(6)); Semantic IR never fixes it.
const (
	// OpStringByteLength is value.SizeOf of a string (MD-058): the UTF-8
	// payload byte count as uint, never the descriptor size.
	OpStringByteLength OpKind = "string.byte-len"
	// OpStringEquals is ordinal content equality of two string values; it
	// does not compare descriptors and does not allocate.
	OpStringEquals OpKind = "string.equals"
	// OpStringCompare is ordinal order: a negative, zero or positive int
	// (package23.md § 12; operators.md § 61).
	OpStringCompare OpKind = "string.compare"
	// The core byte-content tests (package23.md § 13): StartsWith and
	// EndsWith reject an empty needle, Contains accepts it.
	OpStringStartsWith OpKind = "string.starts-with"
	OpStringEndsWith   OpKind = "string.ends-with"
	OpStringContains   OpKind = "string.contains"
	// The core rune-position searches (package23.md §§ 13-14; types.md
	// § 9.5(10)): string.index-of takes (source, needle, start rune) and
	// string.last-index-of (source, needle); both yield the matched rune
	// index as uint and a found flag. An empty needle matches at start (at
	// .Len for LastIndexOf); a start beyond .Len is not found.
	OpStringIndexOf     OpKind = "string.index-of"
	OpStringLastIndexOf OpKind = "string.last-index-of"
	// The sequential payload reads of the core string-to-array
	// materializations (core-library.md § 5.3; package23.md §§ 5, 10-11):
	// both take (source, uint byte offset) and yield (bool has, element,
	// uint next byte offset). string.byte-at reads one encoded UTF-8 byte as
	// byte or char (same numeric value); string.decode-next decodes the
	// Unicode scalar starting at the offset as rune. The offset is a hidden
	// cursor owned by the materialization, never a source-visible index; at
	// or past the byte count has is false and the other results are zero.
	OpStringByteAt     OpKind = "string.byte-at"
	OpStringDecodeNext OpKind = "string.decode-next"
	// OpStringSubrangeUnchecked is the core-private slice of Trim and Split
	// (schema 19 § 8): (source, uint start byte, uint end byte) yields a
	// string sharing the backing of its source. Core proves start <= end
	// <= source.SizeOf and scalar alignment; nothing is checked or allocated.
	OpStringSubrangeUnchecked OpKind = "string.subrange-unchecked"
)

// stringValuePackage is the first package level with string value
// parameters, results and phase-A observations. They need no P15 Place, so
// they share the native track's level (P23 § 38, phase A).
const stringValuePackage = 14

// receiverIsStringValue reports a builtin or named string receiver (not a
// view and not a reference).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10.
func (fb *functionBuilder) receiverIsStringValue(receiver ast.Expression) bool {
	typ, ok := fb.observedType(receiver)
	return ok && sema.IsStringValueType(typ)
}

// isStringValueType reports the builtin string value type at a package level
// that passes and returns it by allocation-free copy (P23 § 7).
func (fb *functionBuilder) isStringValueType(id TypeID) bool {
	typ, ok := fb.owner.module.Types.Lookup(integerCarrierOf(fb.owner.module.Types, id))
	return ok && typ.Kind == TypeString && typ.Name == "string" && fb.owner.maxPackage >= stringValuePackage
}

// buildStringOperand evaluates a string operand once with its own type (a
// named string keeps its identity until read) and returns the builtin string
// value; a shared receiver borrow is returned for the caller to read.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 6, 10, 12.
func (fb *functionBuilder) buildStringOperand(expr ast.Expression, at lexer.Token) (builtValue, error) {
	expected := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	if typ, ok := fb.observedType(expr); ok && typ.Named && sema.IsStringValueType(typ) {
		named, err := fb.owner.internType(typ)
		if err != nil {
			return builtValue{}, err
		}
		expected = named
	}
	value, err := fb.buildObservedValue(expr, expected)
	if err != nil {
		return builtValue{}, err
	}
	return fb.readStringValue(value, at), nil
}

// readStringValue reads a named string value as its builtin string carrier
// with one named.convert; nominal identity has no bits (layout.md § 18). A
// builtin string or any other value is returned unchanged.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 6, 12;
// rules/types/types.md — §§ 22.1, 26.
func (fb *functionBuilder) readStringValue(value builtValue, at lexer.Token) builtValue {
	typ, ok := fb.owner.module.Types.Lookup(value.typ)
	if !ok || typ.Kind != TypeNamed || !fb.isStringValueType(value.typ) {
		return value
	}
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(at)}, stringType)
}

// buildStringValueLength lowers string.Len (Unicode scalar count) and
// value.SizeOf (UTF-8 byte count) of a string value, and len(text) as the
// scalar count. The receiver is evaluated once.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10.
func (fb *functionBuilder) buildStringValueLength(receiver ast.Expression, at lexer.Token, bytes bool) (builtValue, error) {
	source, err := fb.buildStringOperand(receiver, at)
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	kind := OpStringRuneLength
	if bytes {
		kind = OpStringByteLength
	}
	return fb.result(Operation{Kind: kind, Operands: []ValueID{source.id}, Location: location(at)}, uintType), nil
}

// stringToStringIdentityCall selects the Sema-resolved compiler-known
// CKM-TOSTRING-STRING on a builtin string value, whether or not core also
// spells it as `Ok(self)`.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 26.
func (fb *functionBuilder) stringToStringIdentityCall(call *ast.CallExpression) (*ast.MemberExpression, bool) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || !fb.receiverIsStringValue(member.Object) {
		return nil, false
	}
	site := member.Property.Token
	known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column)
	return member, ok && known.ID == "CKM-TOSTRING-STRING"
}

// buildStringToStringIdentity lowers the compiler-known string.ToString() to
// Ok(self) of its canonical Result[string, StringError]: the receiver is
// evaluated once and copied into result.ok, with no allocation,
// byte copy or failure branch. The Result type stays even though Err is
// unreachable.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 26, 30.
func (fb *functionBuilder) buildStringToStringIdentity(call *ast.CallExpression, member *ast.MemberExpression) (builtValue, error) {
	if len(call.Arguments) != 0 {
		return builtValue{}, fb.unsupported("string.ToString() with arguments", call.Token)
	}
	resultSema, typed := fb.owner.analyzer.TypeOf(call)
	if !typed {
		return builtValue{}, fb.unsupported("string.ToString() without a resolved Result type", call.Token)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	result, ok := fb.owner.module.Types.Lookup(resultType)
	if !ok || result.Kind != TypeResult || result.Success != stringType {
		return builtValue{}, fb.unsupported("string.ToString() result is not Result[string, E]", call.Token)
	}
	source, err := fb.buildExpr(member.Object, stringType)
	if err != nil {
		return builtValue{}, err
	}
	if source.typ != stringType {
		// From package 15 Sema borrows the receiver; the identity reads the
		// string value through that shared reference once.
		source, err = fb.readStringThroughReceiver(source, stringType, call.Token)
		if err != nil {
			return builtValue{}, err
		}
	}
	return fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{source.id}, Location: location(call.Token)}, resultType), nil
}

// readStringThroughReceiver reads the builtin or named string referent of a shared
// receiver borrow. A string value is copy-trivial (P23 § 7); a named one is
// read with its identity, then as its base.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 7, 26;
// rules/mlir/packages/sec-mlir-dialect_package15.md — § 60.
func (fb *functionBuilder) readStringThroughReceiver(reference builtValue, stringType TypeID, at lexer.Token) (builtValue, error) {
	refType, ok := referenceType(fb.owner.module.Types, reference.typ)
	if !ok || !fb.isStringValueType(refType.Element) {
		return builtValue{}, fb.unsupported("string receiver without lowered reference facts", at)
	}
	place, err := fb.receiverReferentPlace(reference, at)
	if err != nil {
		return builtValue{}, err
	}
	return fb.readStringValue(fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(at)}, refType.Element), at), nil
}

// receiverReferentPlace is the Place a receiver reference lends, validated
// once with the reference's recorded facts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44, 60.
func (fb *functionBuilder) receiverReferentPlace(reference builtValue, at lexer.Token) (builtValue, error) {
	refType, ok := referenceType(fb.owner.module.Types, reference.typ)
	metadata, known := fb.references[reference.id]
	if !ok || !known {
		return builtValue{}, fb.unsupported("receiver without lowered reference facts", at)
	}
	loc := location(at)
	guard, err := fb.validateReference(reference, metadata, loc)
	if err != nil {
		return builtValue{}, err
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: refType.Element, Mutable: refType.Mutable})
	return fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{reference.id}, Reference: metadata, ReferenceGuard: guard, Location: loc}, placeType), nil
}

// buildStringOperationCall lowers a Sema-selected core string method to its
// P23 operation: the receiver, then the argument, each evaluated once; no
// call, allocation or failure branch (package23.md §§ 12-13, 30).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 12-13, 30.
func (fb *functionBuilder) buildStringOperationCall(call *ast.CallExpression, operation sema.ResolvedStringOperation) (builtValue, error) {
	arguments := 1
	if operation == sema.ResolvedStringOperationIndexOfFrom {
		arguments = 2
	}
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || len(call.Arguments) != arguments {
		return builtValue{}, fb.unsupported("core string operation without a receiver and its arguments", call.Token)
	}
	kinds := map[sema.ResolvedStringOperation]OpKind{
		sema.ResolvedStringOperationCompare:    OpStringCompare,
		sema.ResolvedStringOperationStartsWith: OpStringStartsWith,
		sema.ResolvedStringOperationEndsWith:   OpStringEndsWith,
		sema.ResolvedStringOperationContains:   OpStringContains,
	}
	resultSema, typed := fb.owner.analyzer.TypeOf(call)
	if !typed {
		return builtValue{}, fb.unsupported("core string operation without a resolved result type", call.Token)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	source, err := fb.buildStringOperand(member.Object, call.Token)
	if err != nil {
		return builtValue{}, err
	}
	if source.typ != stringType {
		if source, err = fb.readStringThroughReceiver(source, stringType, call.Token); err != nil {
			return builtValue{}, err
		}
	}
	argument, err := fb.buildStringOperand(call.Arguments[0], call.Token)
	if err != nil {
		return builtValue{}, err
	}
	switch operation {
	case sema.ResolvedStringOperationIndexOf, sema.ResolvedStringOperationIndexOfFrom, sema.ResolvedStringOperationLastIndexOf:
		return fb.buildStringSearch(call, operation, source, argument, resultType)
	}
	return fb.result(Operation{Kind: kinds[operation], Operands: []ValueID{source.id, argument.id}, Location: location(call.Token)}, resultType), nil
}

// buildStringSearch emits one string.index-of or string.last-index-of after
// the receiver and needle (and an explicit start, evaluated last; IndexOf
// without one searches from rune 0), then selects Some(index) or None of the
// call's Option[uint] on the found flag.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 13-14;
// rules/types/types.md — § 9.5(10).
func (fb *functionBuilder) buildStringSearch(call *ast.CallExpression, operation sema.ResolvedStringOperation, source, needle builtValue, optionType TypeID) (builtValue, error) {
	some, none, ok := fb.optionVariants(optionType)
	if !ok {
		return builtValue{}, fb.unsupported("core string search without an Option result", call.Token)
	}
	loc := location(call.Token)
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	kind, operands := OpStringLastIndexOf, []ValueID{source.id, needle.id}
	if operation != sema.ResolvedStringOperationLastIndexOf {
		kind = OpStringIndexOf
		var start builtValue
		if operation == sema.ResolvedStringOperationIndexOfFrom {
			if start, err = fb.buildExpr(call.Arguments[1], uintType); err != nil {
				return builtValue{}, err
			}
		} else {
			start = fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
		}
		operands = append(operands, start.id)
	}
	index := fb.newValue(uintType, OwnershipImmediate, loc)
	found := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: kind, Operands: operands, Results: []Value{index, found}, Location: loc})
	present, absent, merge := fb.newBlock(), fb.newBlock(), fb.newBlock()
	result := fb.newValue(optionType, OwnershipImmediate, loc)
	merge.Parameters = []Value{result}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{found.ID}, Successors: []BranchTarget{{Block: present.ID}, {Block: absent.ID}}, Location: loc})
	fb.current = present
	someValue := fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: some, Operands: []ValueID{index.ID}, PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}, Location: loc}, optionType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{someValue.id}}}, Location: loc})
	fb.current = absent
	noneValue := fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: none, Location: loc}, optionType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{noneValue.id}}}, Location: loc})
	fb.current = merge
	return builtValue{id: result.ID, typ: optionType}, nil
}

// stringOrderPredicates maps the Sema-resolved string orders to the int
// comparison of the ordinal sign against zero.
var stringOrderPredicates = map[sema.ResolvedOperatorKind]IntegerComparePredicate{
	sema.ResolvedStringCompareLT: IntegerCompareLT,
	sema.ResolvedStringCompareLE: IntegerCompareLE,
	sema.ResolvedStringCompareGT: IntegerCompareGT,
	sema.ResolvedStringCompareGE: IntegerCompareGE,
}

// buildBuiltinStringEquality dispatches only Sema-resolved builtin string
// equality and order: both operands evaluated once, left to right, then one
// string.equals (`!=` is its boolean complement) or one string.compare
// whose sign is compared with zero.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12;
// rules/foundations/operators.md — "Evaluation order".
func (fb *functionBuilder) buildBuiltinStringEquality(expr ast.Expression) (builtValue, bool, error) {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok || fb.owner.maxPackage < stringValuePackage {
		return builtValue{}, false, nil
	}
	plan, ok := fb.owner.analyzer.ResolvedOperatorOf(infix)
	order, ordered := stringOrderPredicates[plan.Kind]
	if !ok || (plan.Kind != sema.ResolvedStringCompareEQ && plan.Kind != sema.ResolvedStringCompareNE && !ordered) {
		return builtValue{}, false, nil
	}
	left, err := fb.buildStringOperand(infix.Left, infix.Token)
	if err != nil {
		return builtValue{}, true, err
	}
	right, err := fb.buildStringOperand(infix.Right, infix.Token)
	if err != nil {
		return builtValue{}, true, err
	}
	fb.captureEqualityOperands(infix, left, right)
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	loc := location(infix.Token)
	if ordered {
		value, err := fb.stringOrder(order, left, right, boolType, loc)
		return value, true, err
	}
	equal := fb.result(Operation{Kind: OpStringEquals, Operands: []ValueID{left.id, right.id}, Location: loc}, boolType)
	if plan.Kind == sema.ResolvedStringCompareEQ {
		return equal, true, nil
	}
	return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{equal.id}, Location: loc}, boolType), true, nil
}

// stringOrder emits an ordered text comparison: a < b is Compare(a, b) < 0,
// and likewise for the other orders.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12.
func (fb *functionBuilder) stringOrder(order IntegerComparePredicate, left, right builtValue, boolType TypeID, loc Location) (builtValue, error) {
	intType, err := fb.owner.internType(sema.Type{Kind: sema.IntType, Name: "int"})
	if err != nil {
		return builtValue{}, err
	}
	sign := fb.result(Operation{Kind: OpStringCompare, Operands: []ValueID{left.id, right.id}, Location: loc}, intType)
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, intType)
	return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: order, Operands: []ValueID{sign.id, zero.id}, Location: loc}, boolType), nil
}

// verifyStringValueOperation checks the phase-A operand and result types.
// Rules: rules/compiler/semantic_ir.md — § 17; package23.md — § 36.
func verifyStringValueOperation(types *TypeTable, op Operation, values map[ValueID]Value) error {
	isString := func(id ValueID) bool {
		typ, ok := types.Lookup(values[id].Type)
		return ok && typ.Kind == TypeString
	}
	if op.Kind == OpStringIndexOf || op.Kind == OpStringLastIndexOf {
		return verifyStringSearchOperation(types, op, values, isString)
	}
	if op.Kind == OpStringByteAt || op.Kind == OpStringDecodeNext {
		return verifyStringPayloadRead(types, op, values, isString)
	}
	if op.Kind == OpStringSubrangeUnchecked {
		return verifyStringSubrange(types, op, values, isString)
	}
	if len(op.Results) != 1 || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires exactly one result", op.Kind)
	}
	result, _ := types.Lookup(op.Results[0].Type)
	switch op.Kind {
	case OpStringByteLength, OpStringRuneLength:
		if len(op.Operands) != 1 || !isString(op.Operands[0]) {
			return fmt.Errorf("%s requires one string value", op.Kind)
		}
		if result.Kind != TypeUint || result.Name != "uint" || !result.TargetSize {
			return fmt.Errorf("%s must return uint", op.Kind)
		}
	case OpStringEquals, OpStringStartsWith, OpStringEndsWith, OpStringContains:
		if len(op.Operands) != 2 || !isString(op.Operands[0]) || !isString(op.Operands[1]) {
			return fmt.Errorf("%s requires two string values", op.Kind)
		}
		if result.Kind != TypeBool {
			return fmt.Errorf("%s must return bool", op.Kind)
		}
	case OpStringCompare:
		if len(op.Operands) != 2 || !isString(op.Operands[0]) || !isString(op.Operands[1]) {
			return fmt.Errorf("string.compare requires two string values")
		}
		if result.Kind != TypeInt || result.Name != "int" {
			return fmt.Errorf("string.compare must return int")
		}
	}
	return nil
}

// verifyStringSearchOperation checks string.index-of (source, needle, uint
// start) and string.last-index-of (source, needle): results uint index and
// bool found.
// Rules: rules/compiler/semantic_ir.md — § 17; package23.md — §§ 13-14.
func verifyStringSearchOperation(types *TypeTable, op Operation, values map[ValueID]Value, isString func(ValueID) bool) error {
	isUint := func(id TypeID) bool {
		typ, ok := types.Lookup(id)
		return ok && typ.Kind == TypeUint && typ.Name == "uint" && typ.TargetSize
	}
	operands := 2
	if op.Kind == OpStringIndexOf {
		operands = 3
	}
	if len(op.Operands) != operands || !isString(op.Operands[0]) || !isString(op.Operands[1]) ||
		(operands == 3 && !isUint(values[op.Operands[2]].Type)) {
		return fmt.Errorf("%s requires two string values and a uint start for index-of", op.Kind)
	}
	if len(op.Results) != 2 || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires an index and a found result", op.Kind)
	}
	if found, ok := types.Lookup(op.Results[1].Type); !isUint(op.Results[0].Type) || !ok || found.Kind != TypeBool {
		return fmt.Errorf("%s must yield uint index and bool found", op.Kind)
	}
	return nil
}

// buildStringSubrange lowers the core-private __StringSliceUnchecked(value,
// start, end): the three operands once, in source order, then one
// allocation-free subrange that shares the source's backing.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v19.md — § 8;
// rules/mlir/packages/sec-mlir-dialect_package23.md — § 15.
func (fb *functionBuilder) buildStringSubrange(call *ast.CallExpression) (builtValue, error) {
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	source, err := fb.buildStringOperand(call.Arguments[0], call.Token)
	if err != nil {
		return builtValue{}, err
	}
	if source.typ != stringType {
		if source, err = fb.readStringThroughReceiver(source, stringType, call.Token); err != nil {
			return builtValue{}, err
		}
	}
	operands := []ValueID{source.id}
	for _, argument := range call.Arguments[1:] {
		bound, err := fb.buildExpr(argument, uintType)
		if err != nil {
			return builtValue{}, err
		}
		operands = append(operands, bound.id)
	}
	return fb.result(Operation{Kind: OpStringSubrangeUnchecked, Operands: operands, Location: location(call.Token)}, stringType), nil
}

// verifyStringSubrange checks string.subrange-unchecked: a string value and
// two uint byte offsets yield one string.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v19.md — § 8.
func verifyStringSubrange(types *TypeTable, op Operation, values map[ValueID]Value, isString func(ValueID) bool) error {
	isUint := func(id ValueID) bool {
		typ, ok := types.Lookup(values[id].Type)
		return ok && typ.Kind == TypeUint && typ.Name == "uint" && typ.TargetSize
	}
	if len(op.Operands) != 3 || !isString(op.Operands[0]) || !isUint(op.Operands[1]) || !isUint(op.Operands[2]) {
		return fmt.Errorf("%s requires a string value and two uint byte offsets", op.Kind)
	}
	if len(op.Results) != 1 || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires exactly one result", op.Kind)
	}
	if result, ok := types.Lookup(op.Results[0].Type); !ok || result.Kind != TypeString {
		return fmt.Errorf("%s must return string", op.Kind)
	}
	return nil
}

// verifyStringPayloadRead checks string.byte-at and string.decode-next:
// operands (string value, uint byte offset), results (bool has, element,
// uint next offset) where the element is byte or char for byte-at and rune
// for decode-next.
// Rules: rules/compiler/semantic_ir.md — § 17;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
func verifyStringPayloadRead(types *TypeTable, op Operation, values map[ValueID]Value, isString func(ValueID) bool) error {
	isUint := func(id TypeID) bool {
		typ, ok := types.Lookup(id)
		return ok && typ.Kind == TypeUint && typ.Name == "uint" && typ.TargetSize
	}
	if len(op.Operands) != 2 || !isString(op.Operands[0]) || !isUint(values[op.Operands[1]].Type) {
		return fmt.Errorf("%s requires a string value and a uint byte offset", op.Kind)
	}
	if len(op.Results) != 3 || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires has, element and next results", op.Kind)
	}
	has, _ := types.Lookup(op.Results[0].Type)
	element, _ := types.Lookup(op.Results[1].Type)
	if has.Kind != TypeBool || !isUint(op.Results[2].Type) {
		return fmt.Errorf("%s must yield bool has and a uint next offset", op.Kind)
	}
	if op.Kind == OpStringByteAt && element.Kind != TypeByte && element.Kind != TypeChar {
		return fmt.Errorf("string.byte-at must yield a byte or char element")
	}
	if op.Kind == OpStringDecodeNext && element.Kind != TypeRune {
		return fmt.Errorf("string.decode-next must yield a rune element")
	}
	return nil
}

// stringValueOperand reports whether a string.rune-len counts a string value
// rather than observing an MD-126 string Place.
func stringValueOperand(types *TypeTable, op Operation, values map[ValueID]Value) bool {
	if len(op.Operands) != 1 {
		return false
	}
	typ, ok := types.Lookup(values[op.Operands[0]].Type)
	return ok && typ.Kind == TypeString
}
