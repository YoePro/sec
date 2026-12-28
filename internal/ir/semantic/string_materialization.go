package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// OpStringMaterialize prepares one maximal concatenation using the explicit
// allocation capability. It either produces an ordinary string (panicking on
// materialization failure), or Result[string, StringError] for a protecting try.
// No intermediate concatenation strings or implicit operand conversions exist.
// Rules: rules/compiler/semantic_ir.md — §17(2),(4),(6);
// rules/foundations/operators.md — §§29.3,29.6; MD-039 §§2–5.
const OpStringMaterialize OpKind = "string.materialize"

// StringMaterializationFacts preserves segment interpretation and failure policy
// so consumers need neither source syntax nor repeated overload resolution.
// ErrorType is the canonical StringError selected by Sema in both modes.
// Rules: rules/compiler/semantic_ir.md — §17(6); rules/memory/allocation.md — §17.
type StringMaterializationFacts struct {
	// A fallible-text operand is already the successful string extracted by
	// preceding guarded CFG; materialization never receives or unwraps a Result.
	Segments []sema.StringConcatSegmentKind
	// Formatters is parallel to Segments when a segment is builtin-formatted:
	// the Sema-selected compiler-known ToString identity of that interpolation
	// hole, empty for every other segment. The formatted value is the operand;
	// its text is written into the one materialization (MD-004), never into an
	// intermediate string.
	Formatters    []string `json:",omitempty"`
	Failure       sema.StringMaterializationFailureMode
	ErrorType     TypeID
	PanicReasonID uint16
}

// buildRuntimeStringConcat consumes a maximal concatenation or interpolation plan. Operand
// evaluation precedes the single materialization in source order. Fallible text
// segments route their StringError before evaluating later segments; the same
// protecting try handles their error and the final materialization failure.
// Rules: rules/foundations/operators.md — §§29.3,29.6;
// rules/compiler/semantic_ir.md — §17(6); MD-039 §§2–5.
func (fb *functionBuilder) buildRuntimeStringConcat(expr ast.Expression, resultType TypeID) (builtValue, bool, error) {
	plan, known := fb.owner.analyzer.StringConcatPlanOf(expr)
	if !known || !plan.Runtime || !fb.owner.lowersAllocationContexts() {
		return builtValue{}, false, nil
	}
	value, err := fb.buildPlannedStringMaterialization(expr, resultType, plan, nil, locationFromExpression(expr))
	return value, true, err
}

// buildPlannedStringMaterialization prepares the canonical text plan after an
// optional already-read append destination. All failures precede any caller
// commit; segment order and failure policy come from Sema.
// Rules: rules/foundations/operators.md — §§29.3,29.6,29.9;
// rules/compiler/semantic_ir.md — §17(6); MD-039 §§3–4.
func (fb *functionBuilder) buildPlannedStringMaterialization(expr ast.Expression, resultType TypeID, plan sema.StringConcatPlan, prefix []builtValue, loc Location) (builtValue, error) {
	if fb.allocationContext == nil || !plan.Allocation.Context.Available {
		return builtValue{}, fb.unsupported("runtime string materialization without a resolved allocation capability", expressionToken(expr))
	}
	if plan.Failure != sema.StringMaterializationPanic && plan.Failure != sema.StringMaterializationTry {
		return builtValue{}, fmt.Errorf("runtime string materialization lacks its source-selected failure mode")
	}
	errorType, err := fb.owner.internType(plan.Allocation.FailureType)
	if err != nil {
		return builtValue{}, err
	}
	facts := &StringMaterializationFacts{Failure: plan.Failure, ErrorType: errorType}
	context := *fb.allocationContext
	operands := []ValueID{context.Value}
	for _, value := range prefix {
		operands = append(operands, value.id)
		facts.Segments = append(facts.Segments, sema.StringConcatString)
	}
	for _, segment := range plan.Segments {
		var value builtValue
		switch segment.Kind {
		case sema.StringConcatConstantString:
			value = fb.result(Operation{Kind: OpConstString, String: segment.Text, Location: loc}, resultType)
		case sema.StringConcatString, sema.StringConcatChar, sema.StringConcatRune:
			typ, typeErr := fb.owner.internType(segment.ValueType)
			if typeErr != nil {
				return builtValue{}, typeErr
			}
			value, err = fb.buildExpr(segment.Expression, typ)
			if err != nil {
				return builtValue{}, err
			}
		case sema.StringConcatFallibleText:
			value, err = fb.buildFallibleTextSegment(expr, segment, plan, resultType, errorType)
			if err != nil {
				return builtValue{}, err
			}
		case sema.StringConcatBuiltinFormatted:
			value, err = fb.buildFormattedSegment(segment)
			if err != nil {
				return builtValue{}, err
			}
			if facts.Formatters == nil {
				facts.Formatters = make([]string, len(facts.Segments))
			}
			facts.Formatters = append(facts.Formatters, segment.CompilerKnownID)
			operands = append(operands, value.id)
			facts.Segments = append(facts.Segments, segment.Kind)
			continue
		case sema.StringConcatMaterialized:
			value, err = fb.buildUserToStringSegment(expr, segment, plan, resultType, errorType)
			if err != nil {
				return builtValue{}, err
			}
		default:
			return builtValue{}, fb.unsupported("runtime string materialization segment "+string(segment.Kind)+" (formatting)", expressionToken(expr))
		}
		operands = append(operands, value.id)
		facts.Segments = append(facts.Segments, segment.Kind)
		if facts.Formatters != nil {
			facts.Formatters = append(facts.Formatters, "")
		}
	}
	producedType := resultType
	if plan.Failure == sema.StringMaterializationTry {
		producedType = fb.owner.module.Types.Intern(Type{Kind: TypeResult, Name: "Result", Success: resultType, Error: errorType})
	} else {
		facts.PanicReasonID = uint16(diagnostics.PanicReasonStringMaterializationFailure)
	}
	materialized := fb.result(Operation{Kind: OpStringMaterialize, Operands: operands, StringMaterialization: facts, AllocationContext: &context, Location: loc}, producedType)
	if plan.Failure == sema.StringMaterializationPanic {
		return materialized, nil
	}
	point, protected := fb.failurePoint(expr)
	if !protected || point.Kind != sema.TryFailureAllocation {
		return builtValue{}, fmt.Errorf("fallible string materialization has no protecting failure route")
	}
	value, err := fb.routeCarrierValue(materialized, point, expressionToken(expr))
	return value, err
}

// verifyStringMaterialization validates one explicit maximal materialization,
// including exact segment types, canonical error identity and failure policy.
// Context capability origin and dominance are checked by the context verifier.
// Rules: rules/compiler/semantic_ir.md — §17(2),(4),(6);
// rules/foundations/operators.md — §§29.3,29.6; rules/errors/panic.md — §13.
func verifyStringMaterialization(types *TypeTable, op Operation, values map[ValueID]Value) error {
	facts := op.StringMaterialization
	if facts == nil || len(facts.Segments) == 0 || len(op.Operands) != len(facts.Segments)+1 || len(op.Results) != 1 || len(op.Successors) != 0 || op.AllocationContext == nil {
		return fmt.Errorf("invalid string.materialize shape or allocation context")
	}
	if op.AllocationContext.Value != op.Operands[0] || !typeHasKind(types, values[op.Operands[0]].Type, TypeAllocationContext) {
		return fmt.Errorf("string.materialize requires its selected context as the first operand")
	}
	failure, found := types.Lookup(facts.ErrorType)
	if !found || failure.Name != "StringError" || failure.Identity != "core::StringError" {
		return fmt.Errorf("string.materialize requires canonical StringError")
	}
	result, found := types.Lookup(op.Results[0].Type)
	if !found {
		return fmt.Errorf("missing string.materialize result type")
	}
	switch facts.Failure {
	case sema.StringMaterializationPanic:
		if result.Kind != TypeString || facts.PanicReasonID != uint16(diagnostics.PanicReasonStringMaterializationFailure) {
			return fmt.Errorf("ordinary string.materialize requires string and StringMaterializationFailure")
		}
	case sema.StringMaterializationTry:
		if result.Kind != TypeResult || result.Error != facts.ErrorType || !typeHasKind(types, result.Success, TypeString) || facts.PanicReasonID != 0 {
			return fmt.Errorf("fallible string.materialize requires Result[string, StringError] without a panic")
		}
	default:
		return fmt.Errorf("invalid string.materialize failure mode")
	}
	if facts.Formatters != nil && len(facts.Formatters) != len(facts.Segments) {
		return fmt.Errorf("string.materialize formatters do not match its segments")
	}
	for index, kind := range facts.Segments {
		formatter := ""
		if facts.Formatters != nil {
			formatter = facts.Formatters[index]
		}
		if (kind == sema.StringConcatBuiltinFormatted) != (formatter != "") {
			return fmt.Errorf("string.materialize segment %d has a formatter only when builtin-formatted", index)
		}
		if kind == sema.StringConcatRepeatCount && (index != 1 || len(facts.Segments) != 2 || facts.Failure != sema.StringMaterializationTry || facts.Segments[0] == sema.StringConcatBuiltinFormatted) {
			return fmt.Errorf("string.materialize repeat-count must follow the one text segment of a fallible fill")
		}
		expected := []TypeKind{TypeString}
		switch kind {
		case sema.StringConcatConstantString, sema.StringConcatString, sema.StringConcatFallibleText, sema.StringConcatMaterialized:
		case sema.StringConcatRepeatCount:
			expected = []TypeKind{TypeUint}
		case sema.StringConcatChar:
			expected = []TypeKind{TypeChar}
		case sema.StringConcatRune:
			expected = []TypeKind{TypeRune}
		case sema.StringConcatBuiltinFormatted:
			if formatter == formatterFromByteArray {
				if len(facts.Segments) != 1 || facts.Failure != sema.StringMaterializationTry || !isByteSequence(types, values[op.Operands[index+1]].Type) {
					return fmt.Errorf("string.materialize decodes UTF-8 only from one byte sequence under try")
				}
				continue
			}
			if formatter == formatterConcat {
				if len(facts.Segments) != 1 || facts.Failure != sema.StringMaterializationTry || !isStringSequence(types, values[op.Operands[index+1]].Type) {
					return fmt.Errorf("string.materialize joins only one string sequence under try")
				}
				continue
			}
			if operand := values[op.Operands[index+1]].Type; isFormattedSequence(types, operand) || isBorrowedSequence(types, operand) {
				continue
			}
			expected = formattedSegmentKinds
		default:
			return fmt.Errorf("unsupported string.materialize segment %q", kind)
		}
		if !typeHasKind(types, values[op.Operands[index+1]].Type, expected...) {
			return fmt.Errorf("string.materialize segment %d has incompatible type", index)
		}
	}
	return nil
}

// buildFallibleTextSegment consumes Sema's exact text Result category. It tests
// the carrier once and routes its error through the maximal plan's allocation
// failure point, whose canonical StringError channel covers both operand and
// materialization errors. Only the success block evaluates subsequent segments.
// No new error type, implicit ToString selection or panic conversion is inferred.
// Rules: rules/foundations/operators.md — §29.3(1)–(5);
// rules/errors/errorhandling.md — §§11,13.1;
// rules/corrections/applied/MD-004-MD-039-string-concatenation-try-or-panic-correction-20261031-20261121.md — §3.
func (fb *functionBuilder) buildFallibleTextSegment(root ast.Expression, segment sema.StringConcatSegment, plan sema.StringConcatPlan, stringType, errorType TypeID) (builtValue, error) {
	point, protected := fb.failurePoint(root)
	if plan.Failure != sema.StringMaterializationTry || !protected || point.Kind != sema.TryFailureAllocation {
		return builtValue{}, fmt.Errorf("fallible text operand has no protecting StringError route")
	}
	carrierType, err := fb.owner.internType(segment.ValueType)
	if err != nil {
		return builtValue{}, err
	}
	carrier, known := fb.owner.module.Types.Lookup(carrierType)
	if !known || carrier.Kind != TypeResult || carrier.Success != stringType || carrier.Error != errorType {
		return builtValue{}, fmt.Errorf("fallible text operand must be exactly Result[string, StringError]")
	}
	// Strings and the canonical error family in this subset have no temporary
	// destruction obligation. Keep nontrivial carriers at a named boundary until
	// failure-edge cleanup can represent their obligations.
	if !fb.owner.triviallyDestructible(segment.ValueType) {
		return builtValue{}, fb.unsupported("fallible text operand requiring temporary cleanup", expressionToken(segment.Expression))
	}
	value, err := fb.buildExpr(segment.Expression, carrierType)
	if err != nil {
		return builtValue{}, err
	}
	if value.typ != carrierType {
		return builtValue{}, fmt.Errorf("fallible text operand lost its Result carrier")
	}
	return fb.routeCarrierValue(value, point, expressionToken(segment.Expression))
}

// formattedSegmentKinds are the scalar carriers a compiler-known ToString
// interpolation hole formats directly into the materialization. Char and rune
// sequences are admitted by isFormattedSequence; list, map and set values have
// no Semantic IR representation yet and stop in buildFormattedSegment.
var formattedSegmentKinds = []TypeKind{TypeBool, TypeByte, TypeChar, TypeRune, TypeString, TypeDecimal, TypeDecimal128, TypeInt, TypeUint, TypeFloat}

// buildFormattedSegment evaluates one compiler-known ToString hole exactly
// once as its own value; the formatter identity stays with the segment.
// Rules: rules/foundations/operators.md — §§ 29.4, 29.6(1), (6);
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21.
func (fb *functionBuilder) buildFormattedSegment(segment sema.StringConcatSegment) (builtValue, error) {
	if segment.CompilerKnownID == "" {
		return builtValue{}, fmt.Errorf("formatted interpolation hole lacks its compiler-known ToString")
	}
	typ, err := fb.owner.internType(segment.ValueType)
	if err != nil {
		return builtValue{}, err
	}
	if !typeHasKind(fb.owner.module.Types, typ, formattedSegmentKinds...) && !isFormattedSequence(fb.owner.module.Types, typ) {
		return builtValue{}, fb.unsupported("interpolation hole formatting a "+segment.ValueType.Name+" value", expressionToken(segment.Expression))
	}
	return fb.buildFormattedOperand(segment.Expression, typ)
}

// buildFormattedOperand evaluates the receiver of a compiler-known ToString.
// An owning char or rune array held by a binding or field is borrowed: its
// Place is the operand, so the owner is neither moved nor copied.
// Rules: rules/compiler/compiler_known_members.md — §§ 59-61, 73;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 49-50, 74.
func (fb *functionBuilder) buildFormattedOperand(source ast.Expression, typ TypeID) (builtValue, error) {
	if typeHasKind(fb.owner.module.Types, typ, TypeDynamicArray) {
		switch source.(type) {
		case *ast.Identifier, *ast.MemberExpression:
			return fb.dynamicArrayOwnerPlace(source)
		}
	}
	if holder, named := source.(*ast.Identifier); named && typeHasKind(fb.owner.module.Types, typ, TypeMutableSlice) {
		// A mutable slice is only observed: its holder keeps the exclusive
		// borrow, so the text reads it without a move.
		value, facts, err := fb.sliceSourceValue(holder)
		if err != nil {
			return builtValue{}, err
		}
		if facts == nil || facts.Validity != ReferenceProven {
			return builtValue{}, fb.unsupported("text of a mutable slice without a proven validity", holder.Token)
		}
		return value, nil
	}
	value, err := fb.buildExpr(source, typ)
	if err != nil {
		return builtValue{}, err
	}
	if reference, borrowed := referenceType(fb.owner.module.Types, value.typ); borrowed && reference.Element == typ {
		// A receiver reached through a reference is read once for its text.
		at := expressionToken(source)
		place, err := fb.receiverReferentPlace(value, at)
		if err != nil || typeHasKind(fb.owner.module.Types, typ, TypeDynamicArray) {
			return place, err
		}
		return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(at)}, typ), nil
	}
	return value, nil
}

// isBorrowedSequence reports the Place of an owning char or rune array, the
// operand form buildFormattedOperand produces.
// Rules: rules/compiler/compiler_known_members.md — §§ 59-61, 73.
func isBorrowedSequence(types *TypeTable, id TypeID) bool {
	place, ok := types.Lookup(id)
	return ok && place.Kind == TypePlace && typeHasKind(types, place.Element, TypeDynamicArray) && isFormattedSequence(types, place.Element)
}

// isFormattedSequence admits the char and rune sequences whose compiler-known
// ToString (CKM-TOSTRING-CHAR-SEQUENCE, -RUNE-SEQUENCE) formats them: fixed
// arrays, shared or mutable slices and owning dynamic arrays. Each char is
// the code point U+0000 + c like char.ToString() and each rune its scalar,
// so only the materialization itself can fail (§§ 57(7), 60-61).
// Rules: rules/compiler/compiler_known_members.md — §§ 8(4), 57(7), 59-61;
// rules/foundations/operators.md — §§ 29.4, 29.6(6).
func isFormattedSequence(types *TypeTable, id TypeID) bool {
	typ, ok := types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeArray, TypeSharedSlice, TypeMutableSlice, TypeDynamicArray:
		return typeHasKind(types, typ.Element, TypeChar, TypeRune)
	}
	return false
}

// formatterFromByteArray copies one borrowed byte sequence as text after strict
// UTF-8 validation; its Result alone can report InvalidUtf8(offset).
const formatterFromByteArray = "CKM-STRING-FROMBYTEARRAY"

// formatterConcat joins one borrowed string sequence in order: string.Concat.
// Its result needs one allocation whatever the number of parts.
// Rules: rules/library/core-library.md — § 5.2A; rules/foundations/operators.md — § 29.10.
const formatterConcat = "CKM-STRING-CONCAT"

// isStringSequence admits the borrowed string sequences string.Concat reads:
// fixed arrays, slices, and owning arrays by value or by Place.
// Rules: rules/library/core-library.md — § 5.2A.
func isStringSequence(types *TypeTable, id TypeID) bool {
	return isSequenceOf(types, id, TypeString)
}

// isByteSequence admits the borrowed byte sequences strict UTF-8 decoding
// reads: fixed arrays, slices, and owning arrays by value or by Place.
// Rules: rules/compiler/compiler_known_members.md — "Internal core string materialization" (MD-091);
// rules/library/core-library.md — § 5.2.
func isByteSequence(types *TypeTable, id TypeID) bool {
	return isSequenceOf(types, id, TypeByte)
}

// isSequenceOf reports a fixed array, slice or owning array of element, or the
// Place of an owning one.
// Rules: rules/compiler/compiler_known_members.md — §§ 71-72.
func isSequenceOf(types *TypeTable, id TypeID, element TypeKind) bool {
	typ, ok := types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypePlace:
		return typeHasKind(types, typ.Element, TypeDynamicArray) && isSequenceOf(types, typ.Element, element)
	case TypeArray, TypeSharedSlice, TypeMutableSlice, TypeDynamicArray:
		return typeHasKind(types, typ.Element, element)
	}
	return false
}

// buildUserToStringSegment calls the Sema-selected user ToString of one
// interpolation hole exactly once with the hole as its shared receiver, then
// routes its Result through the materialization's protecting try like a
// fallible-text operand: the error joins the single StringError channel and
// only the success string becomes the segment.
// Rules: rules/foundations/operators.md — §§ 29.4(2), 29.6(6);
// rules/errors/errorhandling.md — §§ 11, 13.1.
func (fb *functionBuilder) buildUserToStringSegment(root ast.Expression, segment sema.StringConcatSegment, plan sema.StringConcatPlan, stringType, errorType TypeID) (builtValue, error) {
	point, protected := fb.failurePoint(root)
	if segment.UserFunction == nil || plan.Failure != sema.StringMaterializationTry || !protected || point.Kind != sema.TryFailureAllocation {
		return builtValue{}, fmt.Errorf("user ToString interpolation hole has no protecting StringError route")
	}
	callee := *segment.UserFunction
	token := expressionToken(segment.Expression)
	if !fb.owner.instanceMethodLowerable(callee) {
		return builtValue{}, fb.unsupported("interpolation hole formatted by a user ToString of a generic or unlowerable implementation", token)
	}
	if err := fb.owner.declareImportedCallee(callee, token); err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internSignatureType(callee.ReturnType)
	if err != nil {
		return builtValue{}, err
	}
	carrier, known := fb.owner.module.Types.Lookup(resultType)
	if !known || carrier.Kind != TypeResult || carrier.Success != stringType || carrier.Error != errorType {
		return builtValue{}, fmt.Errorf("user ToString must return exactly Result[string, StringError]")
	}
	receiver, action, err := fb.buildReceiverObject(segment.Expression, segment.Expression, callee)
	if err != nil {
		return builtValue{}, err
	}
	if err := fb.settleCallReferences(callBoundary{arguments: []ValueID{receiver.id}, returned: resultType}, token); err != nil {
		return builtValue{}, err
	}
	op := Operation{Kind: OpDirectCall, Callee: functionID(callee, fb.owner.module.Types), Operands: []ValueID{receiver.id}, ArgumentActions: []ArgumentAction{action}, Location: location(token)}
	if err := fb.forwardAllocationContext(&op, callee, token); err != nil {
		return builtValue{}, err
	}
	return fb.routeCarrierValue(fb.result(op, resultType), point, token)
}
