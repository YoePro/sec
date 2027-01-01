package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// assignThroughPlace writes a stored field or fixed-array element through
// its Place when rebuilding and storing the whole root would be wrong: a
// compound operator reads and writes one Place, and a right side that can
// change the root (`table[i] = Next()`) must not see its change overwritten
// by an older copy of it. Each index is evaluated and checked once, before
// the right side. It reports false for a target it does not own; plain
// writes of a side-effect-free value keep the whole-root rebuild.
//
// Rules:
//   - rules/collections/collections.md — §§ 8.3-8.4
//   - rules/foundations/operators.md — "Assignment evaluation order", "Compound assignment"
//   - rules/declarations/static.md — §§ 15-16
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 34-41, 64
func (fb *functionBuilder) assignThroughPlace(stmt *ast.AssignmentStatement, fallible *fallibleElementWrite) (bool, error) {
	compound := stmt.Operator != "=" && stmt.Operator != "<-"
	if !compound && !fb.pathThroughConstrained(stmt.Target) && (stmt.Operator != "=" || !fb.aggregatePathContainsIndex(stmt.Target) || !fb.mayWriteStorage(stmt.Value)) {
		return false, nil
	}
	leaf, owned := fb.trivialPathLeaf(stmt.Target)
	if !owned {
		return false, nil
	}
	if fb.owner.maxPackage < referenceLoweringPackage {
		// Without Places only a static can change under the right side; a
		// local has no reference and no capture at these packages.
		if root, ok := fb.elementPathRoot(stmt.Target).(*ast.Identifier); ok && !compound {
			if _, isStatic, err := fb.staticOfIdentifier(root); isStatic {
				if err != nil {
					return true, err
				}
				return true, fb.unsupported("element assignment whose value may change its static root", stmt.Token)
			}
		}
		return false, nil
	}
	place, _, err := fb.elementPathPlace(stmt.Target, fallible)
	if err != nil {
		return true, err
	}
	if err := fb.writeElementPlace(stmt, place, leaf); err != nil {
		return true, err
	}
	fb.finishFallibleElementWrite(fallible)
	return true, nil
}

// trivialPathLeaf is the type of the last step of a path of stored struct
// fields and fixed-array elements whose every step and leaf is trivially
// stored, rooted at a mutable binding, a static or the receiver.
// Rules: rules/collections/collections.md — § 8.3; rules/declarations/functions.md — § 22.
func (fb *functionBuilder) trivialPathLeaf(target ast.Expression) (sema.Type, bool) {
	var leaf sema.Type
	switch step := target.(type) {
	case *ast.Identifier:
		// A bare field name inside a method is that field of the receiver.
		if !fb.implicitReceiverField(step) {
			return sema.Type{}, false
		}
		use, _ := fb.owner.analyzer.ResolvedImplicitReceiverOf(step)
		leaf = use.Field.MemberType
	case *ast.MemberExpression:
		field, ok := fb.owner.analyzer.ResolvedStructMemberOf(step)
		if !ok || field.Kind != sema.MemberStoredField {
			return sema.Type{}, false
		}
		leaf = field.MemberType
	case *ast.IndexExpression:
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(step)
		if !ok {
			return sema.Type{}, false
		}
		if _, fixed := sema.FixedArrayLength(plan.ArrayType); !fixed {
			return sema.Type{}, false
		}
		leaf = plan.ElementType
	default:
		return sema.Type{}, false
	}
	if fb.throughDynamicElement(target) || !fb.storedPath(target) {
		return sema.Type{}, false
	}
	return leaf, fb.owner.triviallyDestructible(leaf) && fb.owner.copyClassificationOf(leaf) == sema.CopyTrivial
}

// implicitReceiverField reports an identifier naming a stored field of the
// enclosing method's receiver (`n` for `self.n`).
// Rules: rules/declarations/functions.md — § 22; rules/declarations/impl.md — implicit `self`.
func (fb *functionBuilder) implicitReceiverField(id *ast.Identifier) bool {
	if fb.receiver.typ == 0 && fb.initializer == nil {
		return false
	}
	use, ok := fb.owner.analyzer.ResolvedImplicitReceiverOf(id)
	return ok && !use.Self && use.Field.Kind == sema.MemberStoredField
}

// storedPath reports a path made only of stored fields and fixed-array
// indexes down to an identifier or `self`.
// Rules: rules/collections/collections.md — § 8.3.
func (fb *functionBuilder) storedPath(expr ast.Expression) bool {
	for {
		if _, _, rooted, ok := fb.receiverFieldPath(expr); rooted {
			return ok
		}
		switch step := fb.pathStep(expr).(type) {
		case *ast.Identifier:
			return true
		case *ast.MemberExpression:
			if field, ok := fb.owner.analyzer.ResolvedStructMemberOf(step); !ok || field.Kind != sema.MemberStoredField {
				return false
			}
			expr = step.Object
		case *ast.IndexExpression:
			if _, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(step); !ok {
				return false
			}
			expr = step.Left
		default:
			return false
		}
	}
}

// mayWriteStorage reports whether evaluating expr can run code that writes
// storage. Only forms known to read or compute are excluded, so an
// unfamiliar expression counts as writing.
// Rules: rules/foundations/operators.md — "Assignment evaluation order".
func (fb *functionBuilder) mayWriteStorage(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.Identifier, *ast.IntegerLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.StringLiteral, *ast.CharLiteral:
		return false
	case *ast.PrefixExpression:
		return expr.Operator == "++" || expr.Operator == "--" || fb.mayWriteStorage(expr.Right)
	case *ast.InfixExpression:
		return fb.mayWriteStorage(expr.Left) || fb.mayWriteStorage(expr.Right)
	case *ast.ConversionExpression:
		return fb.mayWriteStorage(expr.Value)
	case *ast.BitExtractionExpression:
		return fb.mayWriteStorage(expr.Value)
	case *ast.IndexExpression:
		return fb.mayWriteStorage(expr.Left) || fb.mayWriteStorage(expr.Index)
	case *ast.MemberExpression:
		if field, ok := fb.owner.analyzer.ResolvedStructMemberOf(expr); ok && field.Kind == sema.MemberStoredField {
			return fb.mayWriteStorage(expr.Object)
		}
	}
	return true
}

// storedRootPlace is the mutable Place of a stored root: a static, whose owned
// parts are replaced in place, or a trivially stored mutable local or defer
// capture.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 34, 64.
func (fb *functionBuilder) storedRootPlace(root *ast.Identifier) (builtValue, error) {
	if static, isStatic, err := fb.staticOfIdentifier(root); isStatic {
		if err != nil {
			return builtValue{}, err
		}
		if !static.Mutable || !fb.storageAllowed(static.Type) && !fb.owner.lowersOwnership() {
			return builtValue{}, fb.unsupported("element write to an immutable or non-trivial static", root.Token)
		}
		return fb.staticPlaceOf(root)
	}
	place, mutable, err := fb.bindingRootPlace(root)
	if err != nil {
		return builtValue{}, err
	}
	if !mutable {
		return builtValue{}, fb.unsupported("element path without owned storage or a receiver root", root.Token)
	}
	return place, nil
}

// staticPlaceOf is the root Place of the static a name denotes, with the
// authority of its declaration.
// Rules: rules/declarations/static.md — §§ 2, 15-16.
func (fb *functionBuilder) staticPlaceOf(root *ast.Identifier) (builtValue, error) {
	static, isStatic, err := fb.staticOfIdentifier(root)
	if err != nil {
		return builtValue{}, err
	}
	resolved, ok := fb.owner.analyzer.ResolvedPlaceOf(root)
	if !isStatic || !ok {
		return builtValue{}, fmt.Errorf("static root %s has no resolved Place", root.Value)
	}
	return fb.staticRootPlace(static, resolved, location(root.Token)), nil
}
