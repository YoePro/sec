package semantic

import (
	"fmt"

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
)

// stringValuePackage is the first package level with string value
// parameters, results and phase-A observations. They need no P15 Place, so
// they share the native track's level (P23 § 38, phase A).
const stringValuePackage = 14

// receiverIsStringValue reports a builtin string receiver (not a view, not a
// named string type and not a reference).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10.
func (fb *functionBuilder) receiverIsStringValue(receiver ast.Expression) bool {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(receiver)
	return ok && typ.Kind == sema.StringType && typ.Name == "string"
}

// isStringValueType reports the builtin string value type at a package level
// that passes and returns it by allocation-free copy (P23 § 7).
func (fb *functionBuilder) isStringValueType(id TypeID) bool {
	typ, ok := fb.owner.module.Types.Lookup(id)
	return ok && typ.Kind == TypeString && typ.Name == "string" && fb.owner.maxPackage >= stringValuePackage
}

// buildStringValueLength lowers string.Len (Unicode scalar count) and
// value.SizeOf (UTF-8 byte count) of a string value, and len(text) as the
// scalar count. The receiver is evaluated once.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10.
func (fb *functionBuilder) buildStringValueLength(receiver ast.Expression, at lexer.Token, bytes bool) (builtValue, error) {
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	source, err := fb.buildExpr(receiver, stringType)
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

// readStringThroughReceiver reads the builtin string referent of a shared
// receiver borrow with its recorded facts: one validation, ref.deref-place
// and place.read. A string value is copy-trivial (P23 § 7).
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 7, 26;
// rules/mlir/packages/sec-mlir-dialect_package15.md — § 60.
func (fb *functionBuilder) readStringThroughReceiver(reference builtValue, stringType TypeID, at lexer.Token) (builtValue, error) {
	loc := location(at)
	refType, ok := fb.owner.module.Types.Lookup(reference.typ)
	metadata, known := fb.references[reference.id]
	if !ok || refType.Kind != TypeReference || refType.Element != stringType || !known {
		return builtValue{}, fb.unsupported("string.ToString() receiver without lowered reference facts", at)
	}
	guard, err := fb.validateReference(reference, metadata, loc)
	if err != nil {
		return builtValue{}, err
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: stringType, Mutable: refType.Mutable})
	place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{reference.id}, Reference: metadata, ReferenceGuard: guard, Location: loc}, placeType)
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, stringType), nil
}

// buildBuiltinStringEquality dispatches only Sema-resolved builtin string
// equality: both operands evaluated once, left to right, then one
// string.equals; `!=` is its boolean complement.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12;
// rules/foundations/operators.md — "Evaluation order".
func (fb *functionBuilder) buildBuiltinStringEquality(expr ast.Expression) (builtValue, bool, error) {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok || fb.owner.maxPackage < stringValuePackage {
		return builtValue{}, false, nil
	}
	plan, ok := fb.owner.analyzer.ResolvedOperatorOf(infix)
	if !ok || (plan.Kind != sema.ResolvedStringCompareEQ && plan.Kind != sema.ResolvedStringCompareNE) {
		return builtValue{}, false, nil
	}
	stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
	left, err := fb.buildExpr(infix.Left, stringType)
	if err != nil {
		return builtValue{}, true, err
	}
	right, err := fb.buildExpr(infix.Right, stringType)
	if err != nil {
		return builtValue{}, true, err
	}
	fb.captureEqualityOperands(infix, left, right)
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	loc := location(infix.Token)
	equal := fb.result(Operation{Kind: OpStringEquals, Operands: []ValueID{left.id, right.id}, Location: loc}, boolType)
	if plan.Kind == sema.ResolvedStringCompareEQ {
		return equal, true, nil
	}
	return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{equal.id}, Location: loc}, boolType), true, nil
}

// verifyStringValueOperation checks the phase-A operand and result types.
// Rules: rules/compiler/semantic_ir.md — § 17; package23.md — § 36.
func verifyStringValueOperation(types *TypeTable, op Operation, values map[ValueID]Value) error {
	isString := func(id ValueID) bool {
		typ, ok := types.Lookup(values[id].Type)
		return ok && typ.Kind == TypeString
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
	case OpStringEquals:
		if len(op.Operands) != 2 || !isString(op.Operands[0]) || !isString(op.Operands[1]) {
			return fmt.Errorf("string.equals requires two string values")
		}
		if result.Kind != TypeBool {
			return fmt.Errorf("string.equals must return bool")
		}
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
