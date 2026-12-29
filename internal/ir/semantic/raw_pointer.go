package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// TypeRawPointer is an unchecked address value, distinct from TypeReference
// and TypePlace. Element preserves the pointee interpretation (including
// void); it establishes no ownership, non-nullness, bounds, lifetime, generation
// or dereferenceability facts. Target representation and access facts are
// separate lowering work, never inferred from this type.
// Rules: rules/memory/raw_pointers.md §§ 2, 4, 23, 32;
// rules/compiler/semantic_ir.md §§ 10(6), 47.
const TypeRawPointer TypeKind = "raw-pointer"

func (b *builder) internRawPointerType(t sema.Type) (TypeID, error) {
	if t.Named || t.Declared {
		return b.internNamedScalar(t)
	}
	if len(t.TypeArgs) != 1 {
		return 0, &UnsupportedFeatureError{Feature: "raw-pointer type without one pointee", Package: b.maxPackage}
	}
	element, err := b.internType(b.analyzer.CompletePointer(t).TypeArgs[0])
	if err != nil {
		return 0, err
	}
	return b.module.Types.Intern(Type{Kind: TypeRawPointer, Element: element}), nil
}

func isRawPointerType(types *TypeTable, id TypeID) bool {
	// Named chains are validated separately; bound traversal also handles
	// malformed cyclic tables passed to the public verifier.
	if types == nil {
		return false
	}
	for remaining := len(types.types); remaining > 0; remaining-- {
		typ, ok := types.Lookup(id)
		if !ok {
			return false
		}
		if typ.Kind != TypeNamed {
			return typ.Kind == TypeRawPointer
		}
		id = typ.Base
	}
	return false
}

func verifyRawPointerType(types *TypeTable, id TypeID, typ Type) error {
	if typ.Kind != TypeRawPointer {
		return nil
	}
	element, ok := types.Lookup(typ.Element)
	if !ok || element.Kind == TypePlace || element.Kind == TypeNever {
		return fmt.Errorf("raw pointer !%d has invalid pointee type !%d", id, typ.Element)
	}
	if typ.Mutable || typ.Base != 0 || typ.Success != 0 || typ.Error != 0 || typ.Underlying != 0 || typ.Length != "" || len(typ.TypeArgs) != 0 || typ.Signed || typ.BitWidth != 0 || typ.TargetSize {
		return fmt.Errorf("raw pointer !%d carries incompatible type facts", id)
	}
	return nil
}

// The raw-pointer operations of the unsafe syscall boundary: the data address
// of a string value (string.Ptr, CKM-PTR-VALUE) and the address of a raw
// pointer as a target-sized uint (raw_pointers.md § 9). Neither reads memory
// nor attaches non-null, bounds, provenance or lifetime facts (§§ 32-33).
const (
	// OpStringDataPointer yields the payload address of a string value as
	// RawPtr[byte]; the address of an empty string is unspecified and never
	// readable (layout.md § 20(6)).
	OpStringDataPointer OpKind = "string.data-ptr"
	// OpRawPointerToUint is uint(ptr): the full target-width address, never
	// truncated (raw_pointers.md § 9(2), (4)).
	OpRawPointerToUint OpKind = "raw-pointer.to-uint"
	// OpRawPointerCompare is == or != (IntegerCompare eq/ne) of two
	// compatible raw pointers: address identity only (§ 16).
	OpRawPointerCompare OpKind = "raw-pointer.compare"
)

// buildRawPointerEquality lowers Sema's raw-pointer equality plan: both
// operands evaluated once, left to right, then one address comparison.
// Rules: rules/memory/raw_pointers.md — §§ 16(1)-(5).
func (fb *functionBuilder) buildRawPointerEquality(expr ast.Expression) (builtValue, bool, error) {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok {
		return builtValue{}, false, nil
	}
	plan, ok := fb.owner.analyzer.ResolvedOperatorOf(infix)
	if !ok || (plan.Kind != sema.ResolvedRawPointerCompareEQ && plan.Kind != sema.ResolvedRawPointerCompareNE) || plan.RightType == nil {
		return builtValue{}, false, nil
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	operands := make([]ValueID, 2)
	for i, side := range []struct {
		expr ast.Expression
		typ  sema.Type
	}{{infix.Left, plan.LeftType}, {infix.Right, *plan.RightType}} {
		id, err := fb.owner.internType(side.typ)
		if err != nil {
			return builtValue{}, true, err
		}
		value, err := fb.buildExpr(side.expr, id)
		if err != nil {
			return builtValue{}, true, err
		}
		operands[i] = fb.pointerCarrier(value, infix.Token).id
	}
	predicate := IntegerCompareEQ
	if plan.Kind == sema.ResolvedRawPointerCompareNE {
		predicate = IntegerCompareNE
	}
	return fb.result(Operation{Kind: OpRawPointerCompare, Operands: operands, IntegerCompare: predicate, Location: location(infix.Token)}, boolType), true, nil
}

// buildStringDataPointer lowers the unsafe string.Ptr property; Sema has
// already authorized the unsafe read and typed it RawPtr[byte].
// Rules: rules/memory/raw_pointers.md — §§ 17(7), 32;
// rules/memory/layout.md — § 20(6).
func (fb *functionBuilder) buildStringDataPointer(receiver ast.Expression, at lexer.Token, typeID TypeID) (builtValue, error) {
	if !isRawPointerType(fb.owner.module.Types, typeID) {
		return builtValue{}, fb.unsupported("string.Ptr without its RawPtr[byte] type", at)
	}
	source, err := fb.buildStringOperand(receiver, at)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpStringDataPointer, Operands: []ValueID{source.id}, Location: location(at)}, typeID), nil
}

// buildRawPointerConversion lowers uint(ptr) and RawPtr[U](ptr) of a RawPtr
// operand and RawPtr[T](address) of a builtin uint; other conversions are not
// handled.
// Rules: rules/memory/raw_pointers.md — §§ 9(2), (4), (7), (9), 10.
func (fb *functionBuilder) buildRawPointerConversion(call *ast.CallExpression) (builtValue, bool, error) {
	if len(call.Arguments) != 1 {
		return builtValue{}, false, nil
	}
	if _, function := fb.owner.analyzer.ResolvedCallTarget(call); function {
		// A callable with these parameter and result types converts nothing.
		return builtValue{}, false, nil
	}
	source, ok := fb.owner.analyzer.ResolvedTypeOf(call.Arguments[0])
	if ok && source.Kind == sema.UintType && source.Name == "uint" && !source.Named && !source.Declared {
		return fb.buildUintToRawPointer(call)
	}
	if !ok || source.Kind != sema.RawPtrType {
		return builtValue{}, false, nil
	}
	result, ok := fb.owner.analyzer.ResolvedTypeOf(call)
	repointed := ok && result.Kind == sema.RawPtrType && !result.Named && !result.Declared
	if !ok || !repointed && (result.Kind != sema.UintType || result.Named || result.Declared || result.Name != "uint") {
		return builtValue{}, false, nil
	}
	argument, err := fb.owner.internType(source)
	if err != nil {
		return builtValue{}, true, err
	}
	pointer, err := fb.buildExpr(call.Arguments[0], argument)
	if err != nil {
		return builtValue{}, true, err
	}
	pointer = fb.pointerCarrier(pointer, call.Token)
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	address := fb.result(Operation{Kind: OpRawPointerToUint, Operands: []ValueID{pointer.id}, Location: location(call.Token)}, uintType)
	if !repointed {
		return address, true, nil
	}
	// The same whole address with another pointee type (§ 10).
	authorizedAt, ok := fb.rawAccessAuthorization(call)
	if !ok {
		return builtValue{}, true, fb.unsupported("RawPtr conversion without retained unsafe authorization", call.Token)
	}
	target, err := fb.owner.internType(result)
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.result(Operation{Kind: OpRawPointerFromUint, Operands: []ValueID{address.id}, UnsafeAuthorization: &authorizedAt, Location: location(call.Token)}, target), true, nil
}

// verifyRawPointerOperation checks the operand and result kinds of the two
// raw-pointer operations.
// Rules: rules/memory/raw_pointers.md — §§ 9, 32.
func verifyRawPointerOperation(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if op.Kind == OpRawPointerCompare {
		return verifyRawPointerCompare(types, op, values)
	}
	if len(op.Operands) != 1 || len(op.Results) != 1 || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires one operand and one result", op.Kind)
	}
	operand, ok := values[op.Operands[0]]
	if !ok {
		return fmt.Errorf("%s uses an undefined value", op.Kind)
	}
	result, _ := types.Lookup(op.Results[0].Type)
	switch op.Kind {
	case OpStringDataPointer:
		source, _ := types.Lookup(operand.Type)
		element, _ := types.Lookup(result.Element)
		if source.Kind != TypeString || result.Kind != TypeRawPointer || element.Kind != TypeByte {
			return fmt.Errorf("string.data-ptr requires a string value and returns RawPtr[byte]")
		}
	case OpRawPointerToUint:
		source, _ := types.Lookup(operand.Type)
		if source.Kind != TypeRawPointer || result.Kind != TypeUint || result.Name != "uint" || !result.TargetSize {
			return fmt.Errorf("raw-pointer.to-uint requires a RawPtr and returns uint")
		}
	}
	return nil
}

// verifyRawPointerCompare checks eq/ne over two raw pointers with the same
// pointee and a bool result.
// Rules: rules/memory/raw_pointers.md — § 16.
func verifyRawPointerCompare(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 2 || len(op.Results) != 1 || len(op.Successors) != 0 {
		return fmt.Errorf("raw-pointer.compare requires two operands and one result")
	}
	if op.IntegerCompare != IntegerCompareEQ && op.IntegerCompare != IntegerCompareNE {
		return fmt.Errorf("raw-pointer.compare admits only eq and ne")
	}
	left, lok := values[op.Operands[0]]
	right, rok := values[op.Operands[1]]
	if !lok || !rok {
		return fmt.Errorf("raw-pointer.compare uses an undefined value")
	}
	lt, _ := types.Lookup(left.Type)
	rt, _ := types.Lookup(right.Type)
	result, _ := types.Lookup(op.Results[0].Type)
	if lt.Kind != TypeRawPointer || rt.Kind != TypeRawPointer || lt.Element != rt.Element || result.Kind != TypeBool {
		return fmt.Errorf("raw-pointer.compare requires two compatible raw pointers and returns bool")
	}
	return nil
}

// buildUintToRawPointer lowers RawPtr[T](address) of a builtin uint: the
// whole target-width address becomes an unchecked raw pointer (§ 9(1), (3)).
// Rules: rules/memory/raw_pointers.md — § 9.
func (fb *functionBuilder) buildUintToRawPointer(call *ast.CallExpression) (builtValue, bool, error) {
	result, ok := fb.owner.analyzer.ResolvedTypeOf(call)
	if !ok || result.Kind != sema.RawPtrType || result.Named || result.Declared {
		return builtValue{}, false, nil
	}
	pointerType, err := fb.owner.internType(result)
	if err != nil {
		return builtValue{}, true, err
	}
	authorizedAt, ok := fb.rawAccessAuthorization(call)
	if !ok {
		return builtValue{}, true, fb.unsupported("uint-to-RawPtr conversion without retained unsafe authorization", call.Token)
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	address, err := fb.buildExpr(call.Arguments[0], uintType)
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.result(Operation{Kind: OpRawPointerFromUint, Operands: []ValueID{address.id}, UnsafeAuthorization: &authorizedAt, Location: location(call.Token)}, pointerType), true, nil
}
