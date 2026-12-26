package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// ResolvedStateTest is the frontend fact for one non-binding `is Variant` or
// `is empty` test. Binding names the tested local union binding when the
// subject is a plain identifier; StaticallyKnown and Value record a proven
// outcome, such as `is empty` on a definitely initialized binding.
//
// Rules:
//   - rules/declarations/unions.md — §8 "`is` tests for union state and active variant"
type ResolvedStateTest struct {
	SubjectType     Type
	Variant         string
	Empty           bool
	Binding         string
	MaybeEmpty      bool
	StaticallyKnown bool
	Value           bool
	// Negated records the direct `is not` form; Value is already the value
	// of the negated test (MD-006).
	Negated bool
}

// ResolvedStateTestOf returns the fact recorded by completed semantic
// analysis without re-resolving the subject or variant.
func (a *Analyzer) ResolvedStateTestOf(expr *ast.StateTestExpression) (ResolvedStateTest, bool) {
	if a == nil || expr == nil {
		return ResolvedStateTest{}, false
	}
	fact, ok := a.resolvedStateTests[expr]
	return fact, ok
}

// inferStateTestExpression resolves `value is Variant` and `value is empty`.
// A local union binding whose initialization state may still be empty is
// inspected without a value read, because both tests observe initialization
// state; every other subject is read normally, so moved-from bindings remain
// ownership errors rather than an observable empty state.
//
// Rules:
//   - rules/declarations/unions.md — §7.1 "Purpose", §7.6 "Moved-from is not empty"
//   - rules/declarations/unions.md — §8.1 "Active variant test", §8.2 "Empty-state test", §8.4 "Impossible state tests"
//   - rules/declarations/unions.md — §12 "Result and Option"
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests with `is`"
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests"
func (a *Analyzer) inferStateTestExpression(expr *ast.StateTestExpression) (Type, expressionValue) {
	invalid := Type{Kind: InvalidType}
	display := expressionValue{Display: expr.String()}
	fact := ResolvedStateTest{Empty: expr.Empty, Negated: expr.Negated}
	if a.rejectChainedStateTestSubject(expr.Subject, expr.Token) {
		return invalid, display
	}

	identifier, isIdentifier := expr.Subject.(*ast.Identifier)
	if expr.Empty && !isIdentifier {
		a.addErrorAtToken(expressionToken(expr.Subject), "is empty requires a local union binding")
		return invalid, display
	}
	var subjectType Type
	if isIdentifier {
		fact.Binding = identifier.Value
		if assigned, tracked := a.assigned[identifier.Value]; tracked && !assigned {
			if symbol, ok := a.symbols.lookup(identifier.Value); ok {
				a.bindDefinition(identifier.Token, symbol.Token)
				subjectType = symbol.Type
				fact.MaybeEmpty = true
				a.expressionTypes[expr.Subject] = subjectType
				a.recordUnionStateUse(identifier.Value, identifier.Token, true)
			}
		}
	}
	if !fact.MaybeEmpty {
		subjectType, _ = a.inferExpression(expr.Subject)
	}
	if subjectType.Kind == InvalidType {
		return invalid, display
	}
	fact.SubjectType = subjectType

	if expr.Empty {
		if subjectType.Kind != UnionType || subjectType.Name == "Option" {
			a.addErrorAtToken(expressionToken(expr.Subject), "is empty requires a local union binding, got %s", typeDisplayName(subjectType))
			return invalid, display
		}
		if !fact.MaybeEmpty {
			fact.StaticallyKnown, fact.Value = true, false
		}
		a.recordStateTest(expr, fact)
		return Type{Name: "bool", Kind: BoolType}, display
	}

	variants, ok := stateTestVariants(subjectType)
	if !ok {
		a.addErrorAtToken(expr.Variant.Token, "is %s requires a union value, got %s", expr.Variant.Value, typeDisplayName(subjectType))
		return invalid, display
	}
	if expr.Owner != nil && !a.stateTestOwnerMatches(expr.Owner.Value, subjectType) {
		a.addErrorAtToken(expr.Owner.Token, "is test qualifier %s does not match subject type %s", expr.Owner.Value, typeDisplayName(subjectType))
		return invalid, display
	}
	variant, found := variants[expr.Variant.Value]
	if !found {
		a.addErrorAtToken(expr.Variant.Token, "%s has no variant %s", typeDisplayName(subjectType), expr.Variant.Value)
		return invalid, display
	}
	if variant.Token.Type != "" {
		a.bindDefinition(expr.Variant.Token, variant.Token)
	}
	fact.Variant = expr.Variant.Value
	if isIdentifier && !fact.MaybeEmpty {
		if value, known := a.knownVariantTest(identifier.Value, fact.Variant); known {
			fact.StaticallyKnown, fact.Value = true, value
		}
	}
	a.recordStateTest(expr, fact)
	return Type{Name: "bool", Kind: BoolType}, display
}

// unionConstructorVariant returns the variant a union variant constructor
// (`Owner.Variant` or `Owner.Variant(payload)`) produces when Owner names the
// binding's union type.
func (a *Analyzer) unionConstructorVariant(value ast.Expression, typ Type) string {
	if typ.Kind != UnionType || typ.Name == "Option" {
		return ""
	}
	if call, ok := value.(*ast.CallExpression); ok && call != nil {
		value = call.Callee
	}
	member, ok := value.(*ast.MemberExpression)
	if !ok || member == nil || member.Property == nil {
		return ""
	}
	owner, ok := member.Object.(*ast.Identifier)
	if !ok || owner == nil || !a.stateTestOwnerMatches(owner.Value, typ) {
		return ""
	}
	variants, _ := stateTestVariants(typ)
	if _, found := variants[member.Property.Value]; !found {
		return ""
	}
	return member.Property.Value
}

// knownVariantTest decides `binding is Variant` for a binding whose active
// variant is proven: by construction from a variant constructor (immutable
// bindings only), or by a dominating `binding is V` (true when V is Variant,
// false otherwise) or `binding is not Variant` fact of the path. For a
// mutable binding, such as an owned by-value parameter, only a
// version-tracked fact counts, and it is invalidated by any assignment to the
// binding, any call that can reach it (a mutable-receiver method, or any call
// once the function borrows it mutably, captures it or takes its address), any
// write through a reference or member path, and loop entry
// (condition_proof_versions.go). A live
// `ref mut` borrow or capture makes reading the binding a borrow conflict.
//
// Rules:
//   - rules/declarations/unions.md — §8.1 "Active variant test", §8.4 "Impossible state tests"
//   - rules/tooling/diagnostics.md — § 21(1), (5), (6) "Proven unreachable and dead code"
func (a *Analyzer) knownVariantTest(binding string, variant string) (value bool, known bool) {
	symbol, exists := a.symbols.lookup(binding)
	if !exists || symbol.Volatile {
		return false, false
	}
	if symbol.ConstructedVariant != "" && !symbol.Mutable {
		return symbol.ConstructedVariant == variant, true
	}
	excluded := map[string]bool{}
	for index, active := range a.activeConditionFacts {
		// A registered cleanup reads future values, so registration-time
		// condition facts cannot prove its active payload. A guard evaluated
		// inside the cleanup contributes a fresh fact after deferFactBase.
		// Rules: rules/control-flow/defer.md — §§9–11.
		if a.inDeferBlock && index < a.deferFactBase {
			continue
		}
		if !a.variantFactUsable(active, symbol) {
			continue
		}
		for _, test := range conjunctStateTests(active.fact.Condition) {
			subject, ok := test.Subject.(*ast.Identifier)
			if !ok || subject == nil || subject.Value != binding || test.Empty || test.Variant == nil {
				continue
			}
			switch {
			case !test.Negated:
				return test.Variant.Value == variant, true
			case test.Variant.Value == variant:
				return false, true
			default:
				excluded[test.Variant.Value] = true
			}
		}
	}
	// `is not` facts that exclude every other variant of a binding that
	// cannot be empty prove the remaining one (unions.md § 8.1).
	if len(excluded) > 0 && !a.bindingMayBeEmpty(binding, symbol) {
		domain := provableMatchVariants(symbol.Type)
		remaining := ""
		for _, candidate := range domain {
			if !excluded[candidate] {
				if remaining != "" {
					return false, false
				}
				remaining = candidate
			}
		}
		if remaining != "" {
			return remaining == variant, true
		}
	}
	return false, false
}

// conjunctStateTests returns the state tests that are conjuncts of a fact.
func conjunctStateTests(condition ast.Expression) []*ast.StateTestExpression {
	switch condition := condition.(type) {
	case *ast.StateTestExpression:
		if condition != nil {
			return []*ast.StateTestExpression{condition}
		}
	case *ast.InfixExpression:
		if condition != nil && condition.Operator == "&&" {
			return append(conjunctStateTests(condition.Left), conjunctStateTests(condition.Right)...)
		}
	case *ast.MatchExpression:
		if test, ok := optionAbsenceStateTest(condition); ok {
			return []*ast.StateTestExpression{test}
		}
	}
	return nil
}

// optionAbsenceStateTest views the parser's `x is None` / `x is not None`
// form (a MatchExpression marked OptionAbsenceTest) as the variant state test
// it means, so Option absence tests refine like union variant tests.
//
// Rules:
//   - rules/foundations/operators.md — "State tests with is"
//   - rules/control-flow/flowcontrol_match.md — § 5 "Reachable-state exhaustiveness (MD-042)"
func optionAbsenceStateTest(condition *ast.MatchExpression) (*ast.StateTestExpression, bool) {
	if condition == nil || !condition.OptionAbsenceTest {
		return nil, false
	}
	if _, ok := condition.Subject.(*ast.Identifier); !ok {
		return nil, false
	}
	none := &ast.Identifier{Token: condition.Token, Value: "None"}
	if len(condition.Arms) > 0 && condition.Arms[0] != nil && condition.Arms[0].Pattern != nil {
		none.Token = condition.Arms[0].Pattern.NameToken
	}
	return &ast.StateTestExpression{Token: condition.Token, Subject: condition.Subject, Variant: none, Negated: condition.OptionAbsenceNegated}, true
}

// negatedVariantStateTest returns the `is not` form of a variant test on a
// binding (and the reverse), which holds exactly when the test is false.
func negatedVariantStateTest(condition ast.Expression) (ast.Expression, bool) {
	if absence, ok := condition.(*ast.MatchExpression); ok {
		if test, viewed := optionAbsenceStateTest(absence); viewed {
			condition = test
		}
	}
	test, ok := condition.(*ast.StateTestExpression)
	if !ok || test == nil || test.Empty || test.Variant == nil {
		return nil, false
	}
	if _, ok := test.Subject.(*ast.Identifier); !ok {
		return nil, false
	}
	negated := *test
	negated.Negated = !test.Negated
	negated.Group = nil
	return &negated, true
}

// diagnoseKnownVariantBlock reports the first statement of a branch that a
// variant test decided by the binding's known active variant excludes.
//
// Rules:
//   - rules/declarations/unions.md — §8.4 "Impossible state tests"
//   - rules/tooling/diagnostics.md — §§ 21(2a), 24(1) S3002
func (a *Analyzer) diagnoseKnownVariantBlock(block *ast.BlockStatement, fact ResolvedStateTest) {
	a.diagnoseUnreachableBlock(block, diagnostics.UnreachableBranch,
		fmt.Sprintf("The active variant of %s is already known here, so the test is always %t and this branch is impossible. Remove the test or the branch.", fact.Binding, fact.Value))
}

// recordStateTest publishes a state-test fact. A loop condition is analyzed
// again at the backedge, where the binding may already be initialized; the
// fact keeps the weakest knowledge so a possibly-empty observation is never
// replaced by a later proof that holds only on some iterations.
func (a *Analyzer) recordStateTest(expr *ast.StateTestExpression, fact ResolvedStateTest) {
	if fact.Negated && fact.StaticallyKnown {
		fact.Value = !fact.Value
	}
	if previous, exists := a.resolvedStateTests[expr]; exists && previous.MaybeEmpty && !fact.MaybeEmpty {
		fact.MaybeEmpty = true
		fact.StaticallyKnown, fact.Value = false, false
	}
	a.resolvedStateTests[expr] = fact
}

// stateTestVariants returns the declared variant set an `is Variant` test may
// name: union variants, including Option, and the Result variants Ok and Err.
func stateTestVariants(typ Type) (map[string]UnionVariant, bool) {
	switch typ.Kind {
	case UnionType:
		variants := make(map[string]UnionVariant, len(typ.UnionVariants))
		for _, variant := range typ.UnionVariants {
			variants[variant.Name] = variant
		}
		return variants, true
	case ResultType:
		return map[string]UnionVariant{"Ok": {Name: "Ok"}, "Err": {Name: "Err"}}, true
	}
	return nil, false
}

func (a *Analyzer) stateTestOwnerMatches(owner string, subjectType Type) bool {
	if owner == subjectType.Name {
		return true
	}
	declared, ok := a.types[owner]
	return ok && declared.Name == subjectType.Name
}

// stateTestRefinement returns the local binding a state test proves
// initialized on the given branch: the true branch of `is Variant` and the
// false branch of `is empty`.
//
// Rules:
//   - rules/declarations/unions.md — §8.3 "Data-flow refinement"
func stateTestRefinement(fact ResolvedStateTest, trueBranch bool) (string, bool) {
	if fact.Binding == "" || !fact.MaybeEmpty {
		return "", false
	}
	if fact.Negated {
		trueBranch = !trueBranch
	}
	if fact.Empty == trueBranch {
		return "", false
	}
	return fact.Binding, true
}

// diagnoseImpossibleStateTestBlock reports the first statement of a branch
// that a proven-false state test can never enter as S3002.
//
// Rules:
//   - rules/declarations/unions.md — §8.4 "Impossible state tests"
//   - rules/tooling/diagnostics.md — §§ 21(2a), 24(1) S3002
func (a *Analyzer) diagnoseImpossibleStateTestBlock(block *ast.BlockStatement, binding string) {
	a.diagnoseUnreachableBlock(block, diagnostics.UnreachableBranch,
		"The binding "+binding+" is always initialized here, so the is empty test is never true. Remove the test.")
}

// analyzeStateTestBranch analyzes one if branch with the initialization
// refinement proven by its state test applied on entry, restoring the incoming
// assignment state after the branch result is captured.
//
// Rules:
//   - rules/declarations/unions.md — §8.3 "Data-flow refinement"
func (a *Analyzer) analyzeStateTestBranch(block *ast.BlockStatement, fact ResolvedStateTest, trueBranch bool, reachable bool) branchAnalysis {
	binding, refined := stateTestRefinement(fact, trueBranch)
	if !refined {
		return a.analyzeBranchBlockWithCallGraphReachability(block, reachable)
	}
	previous := a.assigned
	a.assigned = copyAssigned(previous)
	a.assigned[binding] = true
	branch := a.analyzeBranchBlockWithCallGraphReachability(block, reachable)
	a.assigned = previous
	return branch
}

// inferMatchSubject resolves a match subject. A local union binding whose
// initialization state may still be empty is inspected without a value read
// and its name is returned so the match can require and refine the empty
// state; every other subject is read normally.
//
// Rules:
//   - rules/declarations/unions.md — §7.1 "Purpose", §10.1 "Empty pattern", §10.2 "Exhaustiveness with possible empty state"
func (a *Analyzer) inferMatchSubject(subject ast.Expression) (Type, string) {
	if identifier, ok := subject.(*ast.Identifier); ok {
		if assigned, tracked := a.assigned[identifier.Value]; tracked && !assigned {
			if symbol, ok := a.symbols.lookup(identifier.Value); ok && symbol.Type.Kind == UnionType && symbol.Type.Name != "Option" {
				a.bindDefinition(identifier.Token, symbol.Token)
				a.expressionTypes[subject] = symbol.Type
				a.recordUnionStateUse(identifier.Value, identifier.Token, true)
				return symbol.Type, identifier.Value
			}
		}
	}
	subjectType, _ := a.inferExpression(subject)
	return subjectType, ""
}

// admitEmptyMatchArm validates one `empty` arm: it is reachable only when the
// subject may be empty, it may appear once unguarded, and it is unreachable
// after an unguarded catch-all.
//
// Rules:
//   - rules/declarations/unions.md — §10.1 "Empty pattern", §10.3 "Known initialized subjects", §10.4 "Catch-all"
func (a *Analyzer) admitEmptyMatchArm(expr *ast.MatchExpression, arm *ast.MatchArm, maybeEmptySubject string, catchAll bool, seenEmpty *bool) bool {
	if maybeEmptySubject == "" {
		a.addErrorAtToken(arm.Pattern.Token, "unreachable empty match arm; %s is always initialized here", expr.Subject.String())
		return false
	}
	if catchAll {
		a.addErrorAtToken(arm.Token, "unreachable match arm")
		return false
	}
	if arm.Guard != nil {
		return true
	}
	if *seenEmpty {
		a.addErrorAtToken(arm.Token, "duplicate empty match arm")
		return false
	}
	*seenEmpty = true
	return true
}

// rejectChainedStateTestSubject enforces that `is` shares the non-chainable
// equality level: a comparison or another ungrouped state test as the tested
// subject chains two operators of that level.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.4–7.6
//   - rules/foundations/operators.md — "Non-chainable comparisons"
func (a *Analyzer) rejectChainedStateTestSubject(subject ast.Expression, isToken lexer.Token) bool {
	if infix, ok := subject.(*ast.InfixExpression); ok && isComparisonOperator(infix.Operator) {
		a.addComparisonChainError(isToken, "comparison chaining is not supported; an is state test cannot test the result of %s, parenthesize or split the comparison", infix.Operator)
		return true
	}
	if _, _, group, ok := ast.StateTestOf(subject); ok && group == nil {
		a.addComparisonChainError(isToken, "comparison chaining is not supported; is state tests cannot be chained")
		return true
	}
	return false
}

// ungroupedStateTest reports an `is` state test written without enclosing
// parentheses, which therefore chains with a surrounding comparison.
func ungroupedStateTest(expr ast.Expression) bool {
	_, _, group, ok := ast.StateTestOf(expr)
	return ok && group == nil
}

// inferOptionBindingTestExpression analyzes `value is Some(binding)` outside
// the complete if condition, where it cannot introduce a binding. Negated
// forms were already rejected by the parser.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.17–7.20
func (a *Analyzer) inferOptionBindingTestExpression(expr *ast.OptionBindingTestExpression) (Type, expressionValue) {
	display := expressionValue{Display: expr.String()}
	a.inferExpression(expr.Subject)
	if !expr.Rejected {
		a.addErrorAtTokenWithMetadata(expr.SomeToken, diagnostics.ParserInvalidPattern,
			"Write `is Some` to test without binding, or bind the payload in a complete `if "+expr.Subject.String()+" is Some("+expr.Binding.Value+")` condition or a match.",
			"`is Some(%s)` binds only as the complete if condition; it is not a general bool expression", expr.Binding.Value)
	}
	return Type{Name: "bool", Kind: BoolType}, display
}

// adviseRedundantStateTestComparison reports the bad-practice form
// `(state is Idle) == true`, which is valid but redundant.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.7–7.9
func (a *Analyzer) adviseRedundantStateTestComparison(expr *ast.InfixExpression) {
	if expr.Operator != "==" {
		return
	}
	test, literal := expr.Left, expr.Right
	if _, _, _, isTest := ast.StateTestOf(test); !isTest {
		test, literal = expr.Right, expr.Left
	}
	if _, _, group, isTest := ast.StateTestOf(test); !isTest || group == nil {
		return
	}
	if boolean, ok := literal.(*ast.BooleanLiteral); !ok || !boolean.Value {
		return
	}
	a.addWarningAtTokenWithMetadata(expr.Token, diagnostics.RedundantStateTestComparison,
		"Write `"+stateTestSource(test)+"` directly; an explicit Language Correction can rewrite it.",
		"comparing a state test with true is redundant")
}

// adviseNegatedStateTest reports the bad-practice form `!(state is Idle)`,
// which is valid but has the direct canonical spelling `state is not Idle`.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.13–7.16
func (a *Analyzer) adviseNegatedStateTest(expr *ast.PrefixExpression) {
	if expr.Operator != "!" {
		return
	}
	switch expr.Right.(type) {
	case *ast.NullTestExpression, *ast.OptionBindingTestExpression:
		return
	}
	_, negated, group, isTest := ast.StateTestOf(expr.Right)
	if !isTest || group == nil || negated {
		return
	}
	a.addWarningAtTokenWithMetadata(expr.Token, diagnostics.NegatedStateTest,
		"Write `"+canonicalNegatedStateTest(expr.Right)+"`; an explicit Language Correction can rewrite it.",
		"negating a state test with ! is bad practice; use the direct is not form")
}

// stateTestSource spells a state test for diagnostics, including the
// parser-lowered `is None` test.
func stateTestSource(test ast.Expression) string {
	if match, ok := test.(*ast.MatchExpression); ok && match.OptionAbsenceTest && match.Subject != nil {
		if match.OptionAbsenceNegated {
			return match.Subject.String() + " is not None"
		}
		return match.Subject.String() + " is None"
	}
	return test.String()
}

// canonicalNegatedStateTest spells the direct `is not` form of a state test.
func canonicalNegatedStateTest(test ast.Expression) string {
	text := stateTestSource(test)
	if index := strings.Index(text, " is "); index >= 0 {
		return text[:index] + " is not " + text[index+len(" is "):]
	}
	return text
}

// constructedMatchSubject reports a match subject that builds a new value from
// its operands (a constructor call or an aggregate literal) rather than naming
// a Place. Ordinary calls commit their argument moves at the call itself.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — § 13 "Payload bindings" (fresh temporaries)
//   - rules/memory/copy_move.md — §§ 9–10
func constructedMatchSubject(subject ast.Expression) bool {
	switch subject.(type) {
	case *ast.CallExpression, *ast.StructLiteral, *ast.ArrayLiteral, *ast.OkExpression, *ast.ErrExpression:
		return true
	}
	return false
}

// variantFactUsable reports whether a path fact still holds for a variant
// proof about symbol: the conservative epoch for an immutable binding, and
// the version-tracked proof validity for a mutable one.
func (a *Analyzer) variantFactUsable(active activeConditionFact, symbol Symbol) bool {
	if active.fact.Condition == nil || active.fact.Kind == ConditionFactLogicalRHSFalse {
		return false
	}
	if active.proofTracked && (symbol.Mutable || active.epoch != a.arrayIndexMutationEpoch) {
		return a.assertionFactValid(active)
	}
	if symbol.Mutable {
		return false
	}
	return active.epoch == a.arrayIndexMutationEpoch
}

// bindingMayBeEmpty reports a union binding that may still hold its empty
// initialization state, which an `is not` exclusion never rules out.
func (a *Analyzer) bindingMayBeEmpty(binding string, symbol Symbol) bool {
	assigned, tracked := a.assigned[binding]
	return tracked && !assigned && symbol.Type.Kind == UnionType && symbol.Type.Name != "Option"
}

// isEmptyStateUnion reports a user union type with the union-specific empty
// initialization exception: a NonDefaultable union. Option and Result follow
// their own compiler-known rules and never use `empty` (unions.md § 12).
// Rules: rules/declarations/unions.md — §§ 7.1, 12.
func isEmptyStateUnion(typ Type) bool {
	return typ.Kind == UnionType && typ.Name != "Option" && typ.Name != "Result"
}

// recordEmptyUnionDeclaration publishes that a binding starts in the
// compiler-known empty initialization state.
// Rules: rules/declarations/unions.md — §§ 7.1–7.3.
func (a *Analyzer) recordEmptyUnionDeclaration(token lexer.Token) {
	key := sourceTokenLocation(token)
	if fact, ok := a.bindingFacts[key]; ok {
		fact.EmptyInitialization = true
		a.bindingFacts[key] = fact
	}
}
