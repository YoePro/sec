package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// readArrayCarrier reads a value of a named fixed-array type as its base
// array with named.convert; the nominal identity has no bits. Any other
// value is returned unchanged.
// Rules: rules/types/types.md — §§ 22.1, 26; rules/memory/layout.md — § 18.
func (fb *functionBuilder) readArrayCarrier(value builtValue, at lexer.Token) builtValue {
	for {
		named, ok := fb.owner.module.Types.Lookup(value.typ)
		if !ok || named.Kind != TypeNamed {
			return value
		}
		value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(at)}, named.Base)
	}
}

// partWriteAllowed stops a write to, or a mutable borrow of, a part of an array
// whose type has a contract over its elements: the write could break it
// unseen. The length contracts of a fixed array hold for every element value.
// Rules: rules/types/contracts.md — §§ 9(8), 12.
func (fb *functionBuilder) partWriteAllowed(target ast.Expression) error {
	for {
		switch step := fb.pathStep(target).(type) {
		case *ast.RefExpression:
			target = step.Value
		case *ast.MemberExpression:
			target = step.Object
		case *ast.IndexExpression:
			target = step.Left
			array, _ := fb.owner.analyzer.ResolvedTypeOf(target)
			if array.Kind == sema.ReferenceType && array.Element != nil {
				array = *array.Element
			}
			for _, contract := range array.Contracts {
				if marker, ok := contract.(sema.MarkerContract); ok && marker.Name == "unique" {
					return fb.unsupported("element write to the constrained array "+array.Name, step.Token)
				}
			}
		default:
			return nil
		}
	}
}

// replaceArrayElement rebuilds an array with one element replaced. op carries
// the operands over the carrier array; a named array takes its name back. An
// element write can break a contract over the elements, so a constrained array
// stays a named boundary.
// Rules: rules/types/types.md — §§ 22.1, 26; rules/types/contracts.md — § 12;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 43, 46–47.
func (fb *functionBuilder) replaceArrayElement(op Operation, carrier, result TypeID, at lexer.Token) (builtValue, error) {
	if carrier == result {
		return fb.result(op, result), nil
	}
	for id := result; id != carrier; {
		named, ok := fb.owner.module.Types.Lookup(id)
		if !ok || named.Kind != TypeNamed {
			return builtValue{}, fmt.Errorf("element write to a value that is not an array")
		}
		if len(named.Contracts) != 0 {
			return builtValue{}, fb.unsupported("element write to the constrained array "+named.Name, at)
		}
		id = named.Base
	}
	value := fb.result(op, carrier)
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: op.Location}, result), nil
}

// namedArrayLiteral reports an array literal bound to an unconstrained named
// fixed-array type, whose value takes the nominal identity where it is built.
// Rules: rules/types/types.md — §§ 22.1, 26; rules/types/contracts.md — § 12.
func (fb *functionBuilder) namedArrayLiteral(expr ast.Expression, target sema.Type) bool {
	_, literal := expr.(*ast.ArrayLiteral)
	_, fixed := sema.FixedArrayLength(target)
	return literal && fixed && (target.Named || target.Declared) && len(target.Contracts) == 0
}

// buildArrayLiteral consumes the compact compiler-owned plan required by
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 14-23 and 62-63.
// It emits one segment per source entry and never expands a spread by N.
// P17 §§15,65–67 add owning ordinary elements and whole-array responsibility;
// failed construction remains an explicit P17-16 boundary.
func (fb *functionBuilder) buildArrayLiteral(expr *ast.ArrayLiteral, resultType TypeID) (builtValue, error) {
	plan, ok := fb.owner.analyzer.ResolvedArrayLiteralPlanOf(expr)
	if !ok || plan.Length == nil {
		return builtValue{}, fb.unsupported("unresolved array literal", expr.Token)
	}
	nontrivial := fb.owner.copyClassificationOf(plan.ElementType) != sema.CopyTrivial || !fb.owner.triviallyDestructible(plan.ElementType)
	if nontrivial && !fb.owner.lowersOwnership() {
		return builtValue{}, fb.unsupported("non-trivial array literal element", expr.Token)
	}
	// A failing element leaves through the exit cleanup of the elements
	// already evaluated (prepareOperand; destruction.md § 7, P17-16).
	depth := len(fb.prepared)
	defer fb.takePrepared(depth)
	resolvedResult, resultOK := fb.owner.module.Types.Lookup(resultType)
	if resultOK && resolvedResult.Kind == TypeNamed {
		// A literal of a named array is the base array given the name: the
		// identity has no bits (types.md § 22.1; layout.md § 18).
		value, err := fb.buildArrayLiteral(expr, resolvedResult.Base)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(expr.Token)}, resultType), nil
	}
	if !resultOK || resolvedResult.Kind != TypeArray || resolvedResult.Length != plan.Length.String() {
		return builtValue{}, fmt.Errorf("array literal result type disagrees with resolved plan")
	}
	elementType := resolvedResult.Element
	op := Operation{
		Kind: OpArrayConstruct, ArrayElementType: elementType,
		ArrayLength: plan.Length.String(), Location: location(expr.Token),
	}
	for _, entry := range plan.Entries {
		if entry.SourceIndex < 0 || entry.SourceIndex >= len(expr.Elements) || entry.Length == nil {
			return builtValue{}, fmt.Errorf("array literal plan has invalid source entry")
		}
		source := expr.Elements[entry.SourceIndex]
		expected := elementType
		kind := ArraySegmentElement
		action := ArrayActionConstructDirect
		if entry.Kind == sema.ArrayLiteralRange {
			// One compact segment per source range: its operand is the
			// constant lower bound, its length the value count. An empty
			// exclusive segment contributes nothing.
			if entry.Length.Sign() == 0 {
				continue
			}
			if entry.RangeLower == nil {
				return builtValue{}, fmt.Errorf("array literal range segment has no lower bound")
			}
			lower := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(entry.RangeLower), Location: location(expressionToken(source))}, elementType)
			op.Operands = append(op.Operands, lower.id)
			op.ArraySegmentKinds = append(op.ArraySegmentKinds, ArraySegmentRange)
			op.ArraySegmentLengths = append(op.ArraySegmentLengths, entry.Length.String())
			op.ArrayActions = append(op.ArrayActions, ArrayActionConstructDirect)
			continue
		}
		if entry.Kind == sema.ArrayLiteralSpread {
			spread, spreadOK := source.(*ast.SpreadExpression)
			resolvedAction, supported := semanticArraySpreadAction(entry.Action)
			if !spreadOK || !supported {
				return builtValue{}, fb.unsupported("non-trivial array spread action "+string(entry.Action), expressionToken(source))
			}
			source = spread.Value
			var internErr error
			expected, internErr = fb.owner.internType(entry.Type)
			if internErr != nil {
				return builtValue{}, internErr
			}
			kind = ArraySegmentSpread
			action = resolvedAction
		} else {
			if entry.Kind != sema.ArrayLiteralElement {
				return builtValue{}, fmt.Errorf("unknown resolved array element kind %s", entry.Kind)
			}
			switch entry.Action {
			case sema.ArrayTransferConstructDirect:
			case sema.ArrayTransferCopyTrivial:
				action = ArrayActionCopyTrivial
			case sema.ArrayTransferMove:
				if !fb.owner.lowersOwnership() {
					return builtValue{}, fb.unsupported("array element move requires P17", expressionToken(source))
				}
				action = ArrayActionMove
			default:
				return builtValue{}, fb.unsupported("non-trivial array element action "+string(entry.Action), expressionToken(source))
			}
		}
		value, buildErr := fb.buildExpr(source, expected)
		if buildErr != nil {
			return builtValue{}, buildErr
		}
		if kind == ArraySegmentElement {
			fb.prepareOperand(value, plan.ElementType, expressionToken(source))
		}
		op.Operands = append(op.Operands, value.id)
		op.ArraySegmentKinds = append(op.ArraySegmentKinds, kind)
		op.ArraySegmentLengths = append(op.ArraySegmentLengths, entry.Length.String())
		op.ArrayActions = append(op.ArrayActions, action)
	}
	if nontrivial {
		value := fb.newValue(resultType, OwnershipOwned, op.Location)
		op.Results = []Value{value}
		fb.emit(op)
		return builtValue{id: value.ID, typ: resultType}, nil
	}
	return fb.result(op, resultType), nil
}

// semanticArraySpreadAction admits only the transfer represented by Package 14
// and keeps semantic copy, move and borrow actions visible for later packages.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 21, 89, 103
//   - rules/mlir/semantic-ir/sec_semantic_ir_fixed_array_v1.md — "Array construction"
func semanticArraySpreadAction(action sema.ResolvedArrayTransferAction) (ArrayTransferAction, bool) {
	if action == sema.ArrayTransferCopyTrivial {
		return ArrayActionCopyTrivial, true
	}
	return "", false
}

// buildFixedArrayFill lowers contextual `fill(value)` into a fixed array: the
// value is evaluated once and one array.fill copies it into every element.
// Sema admits only infallibly copyable elements; Sec 0.1 has no semantic copy,
// so the element is trivially copyable and destructible.
// Rules: rules/compiler/compiler_known_members.md — "Contextual fill";
// rules/collections/collections.md — § 5.
func (fb *functionBuilder) buildFixedArrayFill(call *ast.CallExpression) (builtValue, error) {
	target, ok := fb.owner.analyzer.TypeOf(call)
	if !ok || len(call.Arguments) != 1 {
		return builtValue{}, fmt.Errorf("fill has no resolved fixed-array target")
	}
	resultType, err := fb.owner.internType(target)
	if err != nil {
		return builtValue{}, err
	}
	array, ok := fb.owner.module.Types.Lookup(resultType)
	if !ok || array.Kind != TypeArray {
		return builtValue{}, fmt.Errorf("fill target is not a fixed array")
	}
	if target.Element == nil || fb.owner.copyClassificationOf(*target.Element) != sema.CopyTrivial || !fb.owner.triviallyDestructible(*target.Element) {
		return builtValue{}, fb.unsupported("fill of a non-trivially copyable element", call.Token)
	}
	value, err := fb.buildExpr(call.Arguments[0], array.Element)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpArrayFill, Operands: []ValueID{value.id}, ArrayElementType: array.Element, ArrayLength: array.Length, Location: location(call.Token)}, resultType), nil
}
