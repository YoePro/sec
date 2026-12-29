package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// lowerSliceLength consumes the resolved core operation and evaluates its
// source once. Length observes the reference's validity without copying its
// holder, reading elements or converting its unsigned count to a signed type.
// Rules: rules/compiler/semantic_ir.md — §126.14;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§45,47–49.
func (fb *functionBuilder) lowerSliceLength(expr ast.Expression, plan sema.ResolvedSliceLengthPlan) (builtValue, error) {
	var source ast.Expression
	switch node := expr.(type) {
	case *ast.MemberExpression:
		if plan.CompilerKnownID != "CKM-LEN-SLICE" {
			return builtValue{}, fmt.Errorf("slice length property has incompatible core identity")
		}
		source = node.Object
	case *ast.CallExpression:
		if plan.CompilerKnownID != "CKF-LEN" || len(node.Arguments) != 1 {
			return builtValue{}, fmt.Errorf("slice length call has incompatible core identity or arity")
		}
		source = node.Arguments[0]
	default:
		return builtValue{}, fmt.Errorf("slice length plan has incompatible source syntax")
	}
	typ, err := fb.owner.internType(plan.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	return fb.observeSliceLength(source, typ, expr)
}

// observeSliceLength reads the element count of a slice expression once.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§45,47–49,63.
func (fb *functionBuilder) observeSliceLength(source ast.Expression, typ TypeID, expr ast.Expression) (builtValue, error) {
	return fb.observeSlice(OpSliceLength, source, typ, expr)
}

// observeSlice reads one fact of a slice holder, its length or the address of
// its first element, from one evaluation of the slice expression.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§45,47–49,63;
// rules/collections/collections.md — § 3.3.
func (fb *functionBuilder) observeSlice(kind OpKind, source ast.Expression, typ TypeID, expr ast.Expression) (builtValue, error) {
	value, facts, err := fb.sliceSourceValue(source)
	if err != nil {
		return builtValue{}, err
	}
	guard, err := fb.validateReference(value, facts, location(expressionToken(expr)))
	if err != nil {
		return builtValue{}, err
	}
	result := fb.result(Operation{Kind: kind, Operands: []ValueID{value.id}, ReferenceGuard: guard, Location: location(expressionToken(expr))}, typ)
	// An explicit inline borrow has no named holder to end later. End that
	// temporary after the observation, retaining the independent uint result.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§47–49,63.
	if _, temporary := source.(*ast.RefExpression); temporary {
		if _, err := fb.discardSliceHolder(value, DiscardCompilerTemporary, expressionToken(source)); err != nil {
			return builtValue{}, err
		}
	}
	return result, nil
}

// buildSliceExtentMember lowers `values.IsEmpty` (no elements) and
// `values.SizeOf` (element count times element stride) of a slice from one
// observation of its length.
// Rules: rules/collections/collections.md — §§ 3.1, 3.2;
// rules/compiler/compiler_known_members.md — "IsEmpty", § 15(4).
func (fb *functionBuilder) buildSliceExtentMember(expr *ast.MemberExpression, source sema.Type, size bool) (builtValue, error) {
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	loc := location(expr.Property.Token)
	length, err := fb.observeSliceLength(expr.Object, uintType, expr)
	if err != nil {
		return builtValue{}, err
	}
	if !size {
		boolean, err := fb.boolType()
		if err != nil {
			return builtValue{}, err
		}
		zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
		return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{length.id, zero.id}, Location: loc}, boolean), nil
	}
	if source.Kind == sema.ReferenceType && source.Element != nil {
		source = *source.Element
	}
	if source.Element == nil {
		return builtValue{}, fb.unsupported("SizeOf of a slice without an element type", expr.Property.Token)
	}
	stride, ok := fb.owner.analyzer.ResolvedElementStrideOf(*source.Element)
	if !ok {
		return builtValue{}, fb.unsupported("slice SizeOf of an element without complete layout (P24)", expr.Property.Token)
	}
	scale := fb.result(Operation{Kind: OpConstInt, Integer: stride, Location: loc}, uintType)
	// Existing storage never exceeds the address space, so the product fits.
	product := Operation{Kind: OpIntBinaryChecked, IntegerBinary: IntegerCheckedMultiply, Operator: "*", Operands: []ValueID{length.id, scale.id}, Location: loc}
	return fb.emitCheckedOperator(product, uintType, nil, nil, nil)
}
