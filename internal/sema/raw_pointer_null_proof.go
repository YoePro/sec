package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// recordRawPointerNullBinding snapshots established null or non-null evidence
// copied into an immutable RawPtr[T] binding. Reassigning the original pointer
// cannot change the copied address or its independently recorded nullability.
// Rules: rules/memory/raw_pointers.md §§5.1,7(6–8),32,34(2–4).
func (a *Analyzer) recordRawPointerNullBinding(name string, value ast.Expression) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || symbol.Mutable || symbol.Volatile || !isNullablePointerType(symbol.Type) {
		return
	}
	address, constant := a.rawPointerKnowledgeOf(value)
	constant = constant && address.Address != nil
	proven := a.isNullSentinel(value) || constant && address.Address.Sign() == 0
	if source, identifier := value.(*ast.Identifier); !proven && identifier {
		_, proven = a.provenNullRawPointerBinding(source.Value)
	}
	nonNull := isForeignCallback(value) || constant && address.Address.Sign() != 0
	if source, identifier := value.(*ast.Identifier); identifier {
		_, nonNull = a.provenNonNullRawPointerBinding(source.Value)
	}
	if !proven && !nonNull {
		return
	}
	symbol.RawPointerNull = proven
	symbol.RawPointerNonNull = nonNull && !proven
	a.symbols.set(name, symbol)
}

// provenNullRawPointerBinding requires immutable null initialization or a stable
// binding with a dominating null path fact. Unknown, volatile or reassignable
// path values do not become null proofs merely because their type is RawPtr.
// Rules: rules/memory/raw_pointers.md §§7(6–8),32(2),34(2–4).
func (a *Analyzer) provenNullRawPointerBinding(name string) (Symbol, bool) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || symbol.Volatile || !isNullablePointerType(dereferenceType(symbol.Type)) {
		return Symbol{}, false
	}
	if known := symbol.RawPointer; known != nil && known.Address != nil && known.Address.Sign() == 0 && a.rawPointerBindingKeepsFacts(symbol) {
		return symbol, true
	}
	return symbol, symbol.RawPointerNull && !symbol.Mutable || a.currentStableBindings[name] && a.activeFactsProveNull(name)
}

// rejectProvenNullDereference reports raw access or safe-reference formation
// whose receiver is proven null: an immutable binding initialized with null, or a
// stable binding (never assigned, mutably borrowed, or captured in the
// function; stableBindingsOf) that a dominating `is null` test or the failed
// edge of `is not null` fixes as null on the current path. Parameters are
// assignable, so only stability keeps a path fact valid. Unsafe
// accepts obligations the compiler cannot prove; it does not make a proven
// null dereference valid.
//
// Rules:
//   - rules/memory/raw_pointers.md — § 7(6)-(8), § 34(2)-(4) "null dereference known statically"
//   - rules/memory/unsafe.md — § 8(6), § 21(2), § 50(2) "unsafe.raw-pointer-null"
func (a *Analyzer) rejectProvenNullDereference(member *ast.MemberExpression, operation string) bool {
	cause := expressionToken(member.Object)
	if ident, ok := member.Object.(*ast.Identifier); ok {
		symbol, proven := a.provenNullRawPointerBinding(ident.Value)
		if !proven {
			return false
		}
		cause = symbol.Token
	} else if known, ok := a.rawPointerKnowledgeOf(member.Object); !ok || known.Address == nil || known.Address.Sign() != 0 {
		return false
	}
	access := "read"
	if operation == "Write" || operation == "VolatileWrite" {
		access = "write"
	}
	if operation == "AsRef" || operation == "AsRefMut" {
		access = "reference formation"
	}
	a.reportRawPointerProvenInvalid(member.Property.Token, cause, diagnostics.RawPointerNullDereference, "raw-pointer binding",
		"unsafe can accept obligations that the compiler cannot prove, but it does not make a proven null dereference or reference formation valid. Use valid live storage, or take only a non-null control-flow path before accessing it; a check cannot make an always-null pointer usable.",
		"this raw-pointer %s through %s is known to use a null address (RawPtr.%s)", access, member.Object.String(), operation)
	return true
}

func (a *Analyzer) activeFactsProveNull(subject string) bool {
	for _, active := range a.activeConditionFacts {
		if active.fact.Condition == nil {
			continue
		}
		if conditionProvesNull(active.fact.Condition, subject, active.fact.Kind != ConditionFactLogicalRHSFalse) {
			return true
		}
	}
	return false
}

// conditionProvesNull reports whether condition evaluating to truth proves
// subject null: `subject is null` true, `subject is not null` false, through
// `!`, a true conjunction, and a false disjunction.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §7.
func conditionProvesNull(condition ast.Expression, subject string, truth bool) bool {
	return conditionProvesRawNullability(condition, subject, truth, true)
}

// conditionProvesRawNullability requires affirmative path evidence for the
// requested nullability. A true conjunction/false disjunction may contribute
// a proof; the other boolean directions cannot select one alternative.
// Rules: rules/platform/ffi.md — §11; rules/foundations/operators.md — §§13,15.3.
func conditionProvesRawNullability(condition ast.Expression, subject string, truth, wantNull bool) bool {
	switch expr := condition.(type) {
	case *ast.NullTestExpression:
		ident, ok := expr.Subject.(*ast.Identifier)
		return ok && ident.Value == subject && (expr.Negated != truth) == wantNull
	case *ast.PrefixExpression:
		return expr.Operator == "!" && conditionProvesRawNullability(expr.Right, subject, !truth, wantNull)
	case *ast.InfixExpression:
		if expr.Operator == "&&" && truth || expr.Operator == "||" && !truth {
			return conditionProvesRawNullability(expr.Left, subject, truth, wantNull) || conditionProvesRawNullability(expr.Right, subject, truth, wantNull)
		}
	}
	return false
}

// negatedNullTest preserves the false edge of a pure null-test condition,
// including logical composition. Calls and other effectful operands are
// excluded so a remembered test cannot overlook a change during evaluation.
// Rules: rules/memory/raw_pointers.md §§7(6–8),34(2–4);
// rules/foundations/operators.md §§13,15.3.
func negatedNullTest(condition ast.Expression) (ast.Expression, bool) {
	test, ok := condition.(*ast.NullTestExpression)
	if ok && test != nil {
		if _, ok := test.Subject.(*ast.Identifier); !ok {
			return nil, false
		}
		negated := *test
		negated.Negated = !test.Negated
		return &negated, true
	}
	if !pureNullTestCondition(condition) {
		return nil, false
	}
	return &ast.PrefixExpression{Token: expressionToken(condition), Operator: "!", Right: condition}, true
}

// pureNullTestCondition restricts retained compound null conditions to reads
// of bindings and boolean literals combined with !, && and ||. This does not
// prove pointer stability; provenNullRawPointerBinding checks that separately.
// Rules: rules/memory/raw_pointers.md §§7(8–9a),32(2),34(2–4);
// rules/foundations/operators.md §§13,15.3.
func pureNullTestCondition(condition ast.Expression) bool {
	switch expr := condition.(type) {
	case *ast.NullTestExpression:
		_, ok := expr.Subject.(*ast.Identifier)
		return ok
	case *ast.BooleanLiteral:
		return true
	case *ast.PrefixExpression:
		return expr.Operator == "!" && pureNullTestCondition(expr.Right)
	case *ast.InfixExpression:
		return (expr.Operator == "&&" || expr.Operator == "||") && pureNullTestCondition(expr.Left) && pureNullTestCondition(expr.Right)
	}
	return false
}
