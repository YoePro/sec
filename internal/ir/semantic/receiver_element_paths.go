package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// Places below the receiver of an instance method that pass an array element
// (`self.lines[i]`, `lines[i].points[2]`): the receiver is dereferenced once,
// and each index is evaluated and checked once in source order.
//
// Rules:
//   - rules/declarations/impl.md — § 8 "self"
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44, 47-48, 59
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40-43, 74-79

// receiverElementPath reports a path of stored fields and array elements below
// the receiver with at least one element step.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44, 59.
func (fb *functionBuilder) receiverElementPath(expr ast.Expression) bool {
	rooted, element := fb.receiverStoredPath(expr)
	return rooted && element
}

// receiverStoredPath reports a path of stored fields and array elements below
// the receiver, and whether it passes an element.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44, 59.
func (fb *functionBuilder) receiverStoredPath(expr ast.Expression) (rooted, element bool) {
	if fb.receiver.typ == 0 || fb.initializer != nil {
		return false, false
	}
	analyzer := fb.owner.analyzer
	for {
		switch step := expr.(type) {
		case *ast.MemberExpression:
			if plan, ok := analyzer.ResolvedStructMemberOf(step); !ok || plan.Kind != sema.MemberStoredField {
				return false, false
			}
			expr = step.Object
		case *ast.IndexExpression:
			if _, dynamic := analyzer.ResolvedDynamicArrayIndexPlanOf(step); !dynamic {
				plan, ok := analyzer.ResolvedArrayIndexPlanOf(step)
				if !ok {
					return false, false
				}
				if _, fixed := sema.FixedArrayLength(plan.ArrayType); !fixed {
					return false, false
				}
			}
			element = true
			expr = step.Left
		case *ast.Identifier:
			_, receiver := analyzer.ResolvedImplicitReceiverOf(step)
			return receiver, element
		default:
			return false, false
		}
	}
}

// receiverElementPlace forms the Place receiverElementPath accepted, with the
// receiver's authority.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44, 59;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 74-79.
func (fb *functionBuilder) receiverElementPlace(expr ast.Expression) (builtValue, bool, error) {
	switch step := expr.(type) {
	case *ast.Identifier:
		use, _ := fb.owner.analyzer.ResolvedImplicitReceiverOf(step)
		if use.Self {
			return fb.receiverRootPlace(location(step.Token))
		}
		return fb.receiverPlace([]sema.ResolvedStructMemberPlan{use.Field}, []ast.Expression{step})
	case *ast.MemberExpression:
		base, mutable, err := fb.receiverElementPlace(step.Object)
		if err != nil {
			return builtValue{}, false, err
		}
		field, _ := fb.owner.analyzer.ResolvedStructMemberOf(step)
		fieldType, err := fb.owner.internType(field.MemberType)
		if err != nil {
			return builtValue{}, false, err
		}
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: mutable})
		return fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{base.id}, StructField: StructFieldID(field.FieldID), Location: location(step.Token)}, placeType), mutable, nil
	case *ast.IndexExpression:
		array, mutable, err := fb.receiverElementPlace(step.Left)
		if err != nil {
			return builtValue{}, false, err
		}
		if plan, dynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(step); dynamic {
			place, err := fb.dynamicElementPlaceOf(step, plan, func() (builtValue, error) { return array, nil })
			return place, mutable, err
		}
		plan, _ := fb.owner.analyzer.ResolvedArrayIndexPlanOf(step)
		place, err := fb.guardedArrayElement(step, array, plan, fb.fallibleWriteOf(step))
		return place, mutable, err
	}
	return builtValue{}, false, fb.unsupported("receiver path step", expressionToken(expr))
}
