package sema

import (
	"fmt"
	"reflect"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// pureIntegerCondition reports a condition built only from integer
// comparisons between immutable bindings and integer constants, combined with
// && and ||. Only such conditions
// have a sound negation (`a < b` is false exactly when `a >= b`), which the
// relational reachability proof relies on.
func (a *Analyzer) pureIntegerCondition(condition ast.Expression) bool {
	infix, ok := condition.(*ast.InfixExpression)
	if !ok || infix == nil {
		return false
	}
	switch infix.Operator {
	case "&&", "||":
		return a.pureIntegerCondition(infix.Left) && a.pureIntegerCondition(infix.Right)
	case "<", "<=", ">", ">=", "==", "!=":
		return a.pureIntegerOperand(infix.Left) && a.pureIntegerOperand(infix.Right)
	case "in", "not in":
		// Membership in a constant integer range negates exactly into the
		// opposite membership (rules/foundations/operators.md — "Range membership").
		bounds, isRange := infix.Right.(*ast.RangeExpression)
		if !isRange || bounds.Start == nil || bounds.End == nil || !a.pureIntegerOperand(infix.Left) {
			return false
		}
		_, startConstant := a.constantConditionIntegerValue(bounds.Start)
		_, endConstant := a.constantConditionIntegerValue(bounds.End)
		return startConstant && endConstant
	}
	return false
}

func (a *Analyzer) pureIntegerOperand(operand ast.Expression) bool {
	// Character and rune literals (`48r`, `'0'`) are code-point constants:
	// comparisons on char and rune values are totally ordered by code point,
	// so their negation is as sound as an integer one and the resulting path
	// fact bounds later integer conversions (rules/types/types.md —
	// "Explicit conversions").
	if _, constant := a.scalarBoundConstant(operand); constant {
		return true
	}
	if !a.relationalPlace(operand) {
		return false
	}
	if typ, typed := a.expressionTypes[operand]; typed && (typ.Kind == CharType || typ.Kind == RuneType) {
		return true
	}
	_, _, integer := a.integerInterval(operand)
	return integer
}

// relationalPlace accepts a value whose comparison facts stay exact until a
// write the proof versions observe: an immutable binding, a mutable binding
// changed only by direct assignment (never mutably borrowed or captured, so
// each write bumps its proof version), or a stored struct field read through
// such a binding by value. Field writes and every non-conversion call are
// full proof barriers, so no setter, alias or method can change the field
// unseen; computed property getters and reads through references are not
// stable places.
func (a *Analyzer) relationalPlace(operand ast.Expression) bool {
	switch operand := operand.(type) {
	case *ast.Identifier:
		if operand == nil {
			return false
		}
		symbol, exists := a.symbols.lookup(operand.Value)
		return exists && !symbol.TransientConstant && !symbol.Volatile && symbol.Type.Kind != ReferenceType &&
			(!symbol.Mutable || a.currentStableBindings[operand.Value] || a.currentVersionTrackedBindings[operand.Value])
	case *ast.MemberExpression:
		if operand == nil || operand.Property == nil {
			return false
		}
		plan, ok := a.resolvedStructMemberPlans[operand]
		if !ok || plan.Kind != MemberStoredField || plan.OwnerType.Kind != StructType {
			return false
		}
		return a.relationalPlace(operand.Object)
	}
	return false
}

// negatedIntegerCondition returns the condition that holds exactly when a
// pure integer condition is false, by De Morgan over && and || and the
// complementary comparison.
func negatedIntegerCondition(condition ast.Expression) ast.Expression {
	infix := condition.(*ast.InfixExpression)
	switch infix.Operator {
	case "&&":
		return &ast.InfixExpression{Token: infix.Token, Left: negatedIntegerCondition(infix.Left), Operator: "||", Right: negatedIntegerCondition(infix.Right)}
	case "||":
		return &ast.InfixExpression{Token: infix.Token, Left: negatedIntegerCondition(infix.Left), Operator: "&&", Right: negatedIntegerCondition(infix.Right)}
	}
	complement := map[string]string{"<": ">=", "<=": ">", ">": "<=", ">=": "<", "==": "!=", "!=": "==", "in": "not in", "not in": "in"}[infix.Operator]
	return &ast.InfixExpression{Token: infix.Token, Left: infix.Left, Operator: complement, Right: infix.Right}
}

// relationalConditionValue proves a pure integer condition always true or
// always false from the dominating, unmutated condition facts of the path
// (enclosing branches, else branches, earlier exits, and assertions).
//
// Rules:
//   - rules/analysis/call_graph.md — "Unreachable code" (proven unreachable code is an error)
//   - rules/tooling/diagnostics.md — § 21(1), (3)–(6) "Proven unreachable and dead code"
//   - rules/control-flow/flowcontrol_if.md — § 20 unreachable-code policy
func (a *Analyzer) relationalConditionValue(condition ast.Expression) (value bool, known bool) {
	if condition == nil || !a.pureIntegerCondition(condition) || len(a.activeComparisonFacts()) == 0 {
		return false, false
	}
	value, known = a.decidePureIntegerCondition(condition)
	if !known {
		return false, false
	}
	// A condition that type ranges and contracts decide without any path
	// fact is a meaningless comparison (pitfall.range.meaningless-comparison),
	// not a path-proven unreachable branch; deciding it here only when some
	// unrelated fact happens to be active would be inconsistent.
	facts := a.activeConditionFacts
	a.activeConditionFacts = nil
	_, typeDecided := a.decidePureIntegerCondition(condition)
	a.activeConditionFacts = facts
	if typeDecided {
		return false, false
	}
	return value, true
}

func (a *Analyzer) decidePureIntegerCondition(condition ast.Expression) (bool, bool) {
	if a.proveCondition(condition) {
		return true, true
	}
	if a.proveCondition(negatedIntegerCondition(condition)) {
		return false, true
	}
	return false, false
}

// recordPathConditionFact activates a condition, or the negation of a pure
// integer condition, as a fact that holds on the current path: an else
// branch, the code after an if whose only continuing branch fixes the
// condition's value, or a loop body entry.
func (a *Analyzer) recordPathConditionFact(condition ast.Expression, holds bool) {
	if condition == nil {
		return
	}
	if !holds {
		// Retain only pure integer, variant or null-test conditions whose
		// negation cannot overlook effects during condition evaluation.
		if negated, ok := negatedVariantStateTest(condition); ok {
			condition = negated
		} else if negated, ok := negatedNullTest(condition); ok {
			condition = negated
		} else if negated, ok := a.negatedArenaHeadroomCondition(condition); ok {
			condition = negated
		} else if negated, ok := a.negatedStringCondition(condition); ok {
			condition = negated
		} else if a.pureIntegerCondition(condition) {
			condition = negatedIntegerCondition(condition)
		} else {
			return
		}
	}
	a.activeConditionFacts = append(a.activeConditionFacts, a.activeProofFact(ResolvedConditionFact{Kind: ConditionFactBranchTrue, Condition: condition}))
}

// diagnoseRelationallyUnreachableBlock reports a branch or loop body (S3002)
// or a switch case (S3003) whose condition earlier conditions on the path
// decide.
//
// Rules:
//   - rules/tooling/diagnostics.md — §§ 21(2a), 21(6), 24(1)
func (a *Analyzer) diagnoseRelationallyUnreachableBlock(block *ast.BlockStatement, conditionValue bool, region string) {
	code := diagnostics.UnreachableBranch
	if region == "case" {
		code = diagnostics.UnreachableArm
	}
	a.diagnoseUnreachableBlock(block, code,
		fmt.Sprintf("Earlier conditions on this path prove the condition always %t, so this %s is impossible. Remove it or change the condition.", conditionValue, region))
}

// enterLoopBodyFacts invalidates every comparison fact established before a
// loop body: the body is analyzed once, but its later iterations see values
// that the body itself has changed, so a fact from before the loop is not a
// fact at the start of every iteration.
func (a *Analyzer) enterLoopBodyFacts() {
	a.arrayIndexMutationEpoch++
	a.conditionProofBarrier++
	a.arenaHeadroomBarrier++
}

// stableBindingsOf names the parameters and locals of a function whose value
// no statement of the function can change: the name is never an assignment
// target root, never mutably borrowed (`ref mut name`), and never mentioned
// inside a lambda or spawn, whose captures may interleave with the enclosing
// path, and never the place of a `.Ptr` raw address. Local shadowing is not permitted, so a name identifies one binding of
// the function.
// A binding a call can write through an unmarked `ref mut` argument is not
// stable either.
// Rules: rules/compiler/compiler_analysis.md — §§ 14, 18(2).
func (a *Analyzer) stableBindingsOf(function *ast.FunctionDeclaration) map[string]bool {
	stable := bindingStabilityOf(function, true)
	if len(stable) != 0 {
		for name := range a.implicitlyBorrowedNames(function) {
			delete(stable, name)
		}
	}
	return stable
}

// versionTrackedBindingsOf names the parameters and locals whose every write
// is a direct assignment: never mutably borrowed and never mentioned inside a
// lambda or spawn. Each direct assignment bumps the binding's proof version,
// so a comparison fact on such a binding stays valid exactly until its next
// write, and relational reachability may use it per binding rather than only
// for bindings the whole function never changes.
// Rules: rules/tooling/diagnostics.md — § 21 "Proven unreachable and dead code";
// rules/errors/panic.md — § 15.8(1) proof facts and invalidation.
func versionTrackedBindingsOf(function *ast.FunctionDeclaration) map[string]bool {
	return bindingStabilityOf(function, false)
}

func bindingStabilityOf(function *ast.FunctionDeclaration, assignmentsChange bool) map[string]bool {
	stable := map[string]bool{}
	if function == nil || function.Body == nil {
		return stable
	}
	changed := map[string]bool{}
	declared := map[string]bool{}
	for _, parameter := range function.Parameters {
		if parameter != nil && parameter.Name != nil {
			declared[parameter.Name.Value] = true
		}
	}
	markAll := func(value reflect.Value) {
		walkASTValue(value, func(node any) {
			if identifier, ok := node.(*ast.Identifier); ok && identifier != nil {
				changed[identifier.Value] = true
			}
		})
	}
	walkASTValue(reflect.ValueOf(function.Body), func(node any) {
		switch node := node.(type) {
		case *ast.LetStatement:
			if node != nil && node.Name != nil {
				declared[node.Name.Value] = true
			}
		case *ast.AssignmentStatement:
			if node != nil && assignmentsChange {
				if root, ok := expressionRootName(node.Target); ok {
					changed[root] = true
				}
			}
		case *ast.RefExpression:
			if node != nil && node.Mutable {
				if root, ok := expressionRootName(node.Value); ok {
					changed[root] = true
				}
			}
		case *ast.MemberExpression:
			// `.Ptr` lets a raw-pointer Write change the place behind the
			// binding's back (raw_pointers.md § 12, § 17(7)).
			if node != nil && node.Property != nil && node.Property.Value == "Ptr" {
				if root, ok := expressionRootName(node.Object); ok {
					changed[root] = true
				}
			}
		case *ast.LambdaExpression:
			markAll(reflect.ValueOf(node))
		case *ast.SpawnExpression:
			markAll(reflect.ValueOf(node))
		}
	})
	for name := range declared {
		if !changed[name] {
			stable[name] = true
		}
	}
	return stable
}

// expressionRootName returns the binding at the root of a place expression.
func expressionRootName(expression ast.Expression) (string, bool) {
	switch expression := expression.(type) {
	case *ast.Identifier:
		if expression != nil {
			return expression.Value, true
		}
	case *ast.MemberExpression:
		if expression != nil {
			return expressionRootName(expression.Object)
		}
	case *ast.IndexExpression:
		if expression != nil {
			return expressionRootName(expression.Left)
		}
	case *ast.PrefixExpression:
		if expression != nil {
			return expressionRootName(expression.Right)
		}
	}
	return "", false
}

// walkASTValue visits every AST node pointer reachable from value.
func walkASTValue(value reflect.Value, visit func(any)) {
	seen := map[uintptr]bool{}
	var walk func(reflect.Value)
	walk = func(value reflect.Value) {
		if !value.IsValid() {
			return
		}
		switch value.Kind() {
		case reflect.Interface:
			if !value.IsNil() {
				walk(value.Elem())
			}
		case reflect.Pointer:
			if value.IsNil() || seen[value.Pointer()] {
				return
			}
			seen[value.Pointer()] = true
			if value.CanInterface() {
				visit(value.Interface())
			}
			walk(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				if value.Type().Field(index).IsExported() {
					walk(value.Field(index))
				}
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				walk(value.Index(index))
			}
		}
	}
	walk(value)
}
