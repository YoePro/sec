package sema

import (
	"reflect"
	"sec/internal/ast"
	"sec/internal/lexer"
)

// activeProofFact captures versions of the canonical condition's local reads.
// Local shadowing is forbidden, so binding names identify these dependencies.
// Versions are monotonic across branch analysis: a write on either branch
// prevents an old fact from surviving the join. Loop entry is a full barrier.
// Rules: rules/errors/panic.md — §§15.6(1),(3),15.8(1);
// rules/foundations/names_scopes_visibility.md — local shadowing;
// rules/control-flow/flowcontrol_if.md — branch joins.
func (a *Analyzer) activeProofFact(fact ResolvedConditionFact) activeConditionFact {
	active := activeConditionFact{fact: fact, epoch: a.arrayIndexMutationEpoch,
		proofTracked: true, proofBarrier: a.conditionProofBarrier, callBarrier: a.conditionCallBarrier, bindingVersions: map[string]uint64{}}
	walkASTValue(reflect.ValueOf(fact.Condition), func(node any) {
		if id, ok := node.(*ast.Identifier); ok {
			if _, exists := a.symbols.lookup(id.Value); exists {
				active.bindingVersions[id.Value] = a.conditionBindingVersions[id.Value]
			}
		}
	})
	return active
}

// assertionFactValid checks only the bindings read by an assertion/refinement.
// Legacy non-condition state facts still obey their conservative epoch.
// Rules: rules/errors/panic.md — §§15.6,15.8(1).
func (a *Analyzer) assertionFactValid(active activeConditionFact) bool {
	if !active.proofTracked {
		return active.epoch == a.arrayIndexMutationEpoch
	}
	if active.proofBarrier != a.conditionProofBarrier {
		// Only calls ran since the fact was recorded, and none of them can
		// write a binding the fact reads.
		onlyCalls := a.conditionProofBarrier-active.proofBarrier == a.conditionCallBarrier-active.callBarrier
		if !onlyCalls || !a.callIndependentCondition(active.fact.Condition) {
			return false
		}
	}
	for name, version := range active.bindingVersions {
		if a.conditionBindingVersions[name] != version {
			return false
		}
		if symbol, ok := a.symbols.lookup(name); !ok || symbol.Volatile {
			return false
		}
	}
	return true
}

// boundsFactValid reports whether a comparison still bounds an index or an
// arithmetic operand: no assignment or length change came after it, and no call
// that may have written what it reads.
// Rules: rules/errors/panic.md — §15.8(1);
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40-41.
func (a *Analyzer) boundsFactValid(active activeConditionFact) bool {
	return active.epoch == a.arrayIndexMutationEpoch && (!active.proofTracked || a.assertionFactValid(active))
}

// invalidateAssignmentProofFacts invalidates the written scalar binding.
// Reference/member/index writes and effectful RHS calls remain full barriers:
// a setter or alias can affect other reads, so no independence is guessed.
// Rules: rules/errors/panic.md — §15.8(1) proof on every path;
// rules/memory/borrowing.md — mutable references and exclusive access.
func (a *Analyzer) invalidateAssignmentProofFacts(stmt *ast.AssignmentStatement) {
	id, direct := stmt.Target.(*ast.Identifier)
	symbol, known := Symbol{}, false
	if direct {
		symbol, known = a.symbols.lookup(id.Value)
	}
	uncertain := !direct || !known || symbol.Type.Kind == ReferenceType
	if direct {
		_, property := a.lookupCurrentImplProperty(id.Value)
		uncertain = uncertain || property
	}
	walkASTValue(reflect.ValueOf(stmt.Value), func(node any) {
		if call, ok := node.(*ast.CallExpression); ok && !a.isExplicitConversionExpression(call) {
			uncertain = true
		}
	})
	if uncertain {
		a.conditionProofBarrier++
		a.arenaHeadroomBarrier++
		return
	}
	a.advanceBindingProofVersion(id.Value)
}

// advanceBindingProofVersion ends every proof fact that reads the binding.
// Rules: rules/errors/panic.md — §15.8(1).
func (a *Analyzer) advanceBindingProofVersion(name string) {
	if a.conditionBindingVersions == nil {
		a.conditionBindingVersions = map[string]uint64{}
	}
	a.conditionBindingVersions[name]++
}

// invalidateCallProofFacts prevents a comparison surviving a call that may
// mutate a read through aliases or globals. Scalar conversions have no such
// writes; a trusted noPanic contract alone does not establish mutation freedom.
// Rules: rules/errors/panic.md — §15.8(1); rules/memory/borrowing.md — mutation authority.
func (a *Analyzer) invalidateCallProofFacts(call *ast.CallExpression) {
	if call != nil && !a.isExplicitConversionExpression(call) {
		a.conditionProofBarrier++
		a.conditionCallBarrier++
		if member, ok := call.Callee.(*ast.MemberExpression); ok && member != nil {
			resolved, known := a.resolvedCalls[call]
			if !known || resolved.Function.ReceiverMutable {
				if root, ok := expressionRootName(member.Object); ok {
					a.advanceBindingProofVersion(root)
				}
			}
		}
		a.advanceImplicitlyBorrowedArguments(call)
		if !a.isArenaEpochPreservingCall(call) {
			a.arenaHeadroomBarrier++
		}
	}
}

// advanceImplicitlyBorrowedArguments ends the facts of every binding the call
// can write through a `ref mut` parameter. The borrow needs no marker at the
// call, so the selected parameter decides; an argument with no known single
// parameter counts as borrowed.
// Rules: rules/memory/borrowing.md — § 15.2(3); rules/errors/panic.md — §15.8(1).
func (a *Analyzer) advanceImplicitlyBorrowedArguments(call *ast.CallExpression) {
	resolved, known := a.resolvedCalls[call]
	parameters := resolved.Function.Parameters
	positional := known && resolved.Function.GenericTypePack == "" && len(parameters) == len(call.Arguments)
	for index, argument := range call.Arguments {
		if positional {
			parameter := parameters[index]
			if !parameter.MutableRef && !(parameter.Type.Kind == ReferenceType && parameter.Type.ReferenceMutable) && !parameter.Variadic {
				continue
			}
		}
		if root, ok := expressionRootName(argument); ok {
			a.advanceBindingProofVersion(root)
		}
	}
}

// callIndependentCondition reports a condition no call can change without
// naming one of its bindings: every read is a local or parameter whose only
// writes are direct assignments and mutable receiver calls, both of which
// advance its version. The binding holds the tested variant or scalar itself,
// never a reference to it.
//
// Rules:
//   - rules/declarations/unions.md — §§8.1, 8.3
//   - rules/errors/panic.md — §15.8(1)
//   - rules/memory/borrowing.md — mutation authority
func (a *Analyzer) callIndependentCondition(condition ast.Expression) bool {
	switch condition := condition.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.CharLiteral, *ast.StringLiteral:
		return true
	case *ast.Identifier:
		symbol, private := a.callPrivateBinding(condition)
		if !private {
			return false
		}
		switch symbol.Type.Kind {
		case IntType, UintType, FloatType, DecimalType, BoolType, CharType, RuneType, EnumType, StringType:
			return true
		}
		return false
	case *ast.MemberExpression:
		// The length of an array, slice or string the body holds itself.
		if condition == nil || condition.Property == nil || condition.Property.Value != "Len" {
			return false
		}
		symbol, private := a.callPrivateBinding(condition.Object)
		return private && (symbol.Type.Kind == ArrayType || symbol.Type.Kind == SliceType || symbol.Type.Kind == StringType)
	case *ast.PrefixExpression:
		return condition != nil && condition.Operator != "&" && condition.Operator != "*" && a.callIndependentCondition(condition.Right)
	case *ast.InfixExpression:
		return condition != nil && a.callIndependentCondition(condition.Left) && a.callIndependentCondition(condition.Right)
	case *ast.StateTestExpression:
		if condition == nil {
			return false
		}
		_, private := a.callPrivateBinding(condition.Subject)
		return private
	case *ast.MatchExpression:
		test, absence := optionAbsenceStateTest(condition)
		return absence && a.callIndependentCondition(test)
	}
	return false
}

// callPrivateBinding resolves an identifier to a local or parameter that no
// call can write unless the call names it (versionTrackedBindingsOf).
// Rules: rules/compiler/compiler_analysis.md — §§ 14, 18(2).
func (a *Analyzer) callPrivateBinding(expression ast.Expression) (Symbol, bool) {
	identifier, ok := expression.(*ast.Identifier)
	if !ok || identifier == nil || !a.currentVersionTrackedBindings[identifier.Value] {
		return Symbol{}, false
	}
	symbol, exists := a.symbols.lookup(identifier.Value)
	if !exists || symbol.Volatile || symbol.Addressed || symbol.ImplicitMember || symbol.Module != "" ||
		!symbol.Local && !symbol.Parameter || symbol.Type.Kind == ReferenceType ||
		symbol.Storage == StorageOriginStatic || symbol.Storage == StorageOriginThreadLocal {
		return Symbol{}, false
	}
	return symbol, true
}

// activeConditionFact adds mutation-generation validity to the public
// condition fact while it dominates the current analysis point.
type activeConditionFact struct {
	fact            ResolvedConditionFact
	epoch           uint64
	proofTracked    bool
	proofBarrier    uint64
	callBarrier     uint64
	bindingVersions map[string]uint64
	// resultBinding and resultState carry a Result state fact ("Ok" or
	// "Err") of an immutable binding that a path has proven without a
	// condition of its own: an else branch, an early exit, an Option
	// binding, or a match arm on a borrowed projection.
	resultBinding string
	resultState   string
	resultSource  lexer.Token
}

// recordConditionFact records and activates the common truth fact used by
// successful assertions and if true branches. Mutation generation is kept
// internal while the source-level provenance remains queryable and immutable.
//
// Rules:
//   - rules/errors/panic.md — § 15.6 "Assertion refinement"
//   - rules/control-flow/flowcontrol_if.md — § 27 "Sema and flow-analysis requirements"
func (a *Analyzer) recordConditionFact(condition ast.Expression, kind ResolvedConditionFactKind, source lexer.Token) ResolvedConditionFact {
	fact := ResolvedConditionFact{Kind: kind, Condition: condition, Source: source}
	a.resolvedConditionFacts[condition] = fact
	a.activeConditionFacts = append(a.activeConditionFacts, a.activeProofFact(fact))
	return fact
}
