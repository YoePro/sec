package sema

import (
	"math/big"
	"reflect"

	"sec/internal/ast"
)

// restoreConstInts leaves a nested scope whose constants were analyzed in a
// copy. An outer binding keeps its known value only when the scope ended with
// the same value: an assignment on any path through the scope (a branch, arm,
// handler or loop body) may reach the join, so the outer constant no longer
// holds there. A binding the scope declared itself shadows the outer one and
// is dropped with the copy.
//
// Rules: rules/types/types.md — int and uint (only definite overflow is a
// compile-time error); rules/control-flow/flowcontrol_if.md — joins.
func (a *Analyzer) restoreConstInts(previous map[string]*big.Int) {
	inner := a.constInts
	a.constInts = previous
	for name, value := range previous {
		if current, ok := inner[name]; !ok || current.Cmp(value) != 0 {
			delete(previous, name)
		}
	}
}

// forgetLoopAssignedConstants removes, at loop body entry, the known values
// of bindings the body assigns: the body runs again with the values a
// previous iteration left, so the pre-loop constant holds only on the first
// entry and cannot prove a definite overflow (for example
// `while n > 0 { n -= 1 }` entered with n == 0, where the body never runs).
//
// The forgotten values are kept in a first-iteration domain used only to warn
// about an overflow certain on the first iteration (S1023 is a warning;
// operators.md "Compile-time overflow"). The returned function ends that
// domain and must run right after the first analysis of the body.
func (a *Analyzer) forgetLoopAssignedConstants(body *ast.BlockStatement, firstIterationReachable bool, condition ast.Expression) func() {
	previousFirst, previousDepth := a.firstIterationConsts, a.firstIterationDepth
	// An enclosing loop's first-iteration values of bindings this loop
	// assigns are no longer exact once this loop may have run.
	restore := func() {
		if len(previousFirst) > 0 && body != nil {
			for _, name := range a.loopAssignedNames(body) {
				delete(previousFirst, name)
			}
		}
		a.firstIterationConsts, a.firstIterationDepth = previousFirst, previousDepth
	}
	if body == nil || len(a.constInts) == 0 {
		a.firstIterationConsts = nil
		return restore
	}
	first := map[string]*big.Int{}
	for _, name := range a.loopAssignedNames(body) {
		if value, known := a.constInts[name]; known && firstIterationReachable && !a.summaryPass {
			first[name] = new(big.Int).Set(value)
		}
		delete(a.constInts, name)
	}
	// The body runs a first time only when the loop condition can hold with
	// these values; an unknown condition over a loop-assigned binding proves
	// nothing (`while n > 0 { n -= 1 }` entered with n == 0 never runs).
	if condition != nil && len(first) > 0 {
		if holds, known := a.firstIterationCondition(condition, first); known && !holds || !known && a.mentionsAny(condition, a.loopAssignedNames(body)) {
			first = map[string]*big.Int{}
		}
	}
	a.firstIterationConsts, a.firstIterationDepth = first, a.scopeDepth+1
	return restore
}

// enterLoopCondition prepares the state in which a loop condition is checked.
// The condition runs before every iteration, so a value or comparison from
// before the loop is no proof for what the body may have changed. The returned
// function brings the entry state back for the questions asked about the first
// test alone; what the condition's own calls ended stays ended.
//
// Rules:
//   - rules/control-flow/flowcontrol_while.md — §§ 28-29
//   - rules/errors/panic.md — § 15.8(1) proof on every path
func (a *Analyzer) enterLoopCondition(body *ast.BlockStatement) func() {
	if body == nil {
		return func() {}
	}
	before := map[string]*big.Int{}
	for _, name := range a.loopAssignedNames(body) {
		if value, known := a.constInts[name]; known {
			before[name] = value
			delete(a.constInts, name)
		}
	}
	a.enterLoopBodyFacts()
	return func() {
		a.arrayIndexMutationEpoch--
		a.conditionProofBarrier--
		a.arenaHeadroomBarrier--
		for name, value := range before {
			a.constInts[name] = value
		}
	}
}

// firstIterationAssignmentValue evaluates an assignment to a loop-assigned
// binding with its first-iteration value, which is still exact while every
// earlier write in the body ran unconditionally at the body's top level.
func (a *Analyzer) firstIterationAssignmentValue(name string, stmt *ast.AssignmentStatement) (*big.Int, bool) {
	value, known := a.firstIterationConsts[name]
	if !known {
		return nil, false
	}
	if _, tracked := a.constInts[name]; tracked {
		return nil, false
	}
	a.constInts[name] = value
	result, ok := a.assignmentIntegerValue(name, stmt)
	delete(a.constInts, name)
	return result, ok
}

// advanceFirstIterationValue follows an assignment through the
// first-iteration domain: a top-level write keeps the exact next value, and a
// write inside a nested branch or loop may not run, so it ends the domain for
// that binding.
func (a *Analyzer) advanceFirstIterationValue(name string, stmt *ast.AssignmentStatement, overflowed bool) {
	if _, known := a.firstIterationConsts[name]; !known {
		return
	}
	if !a.firstIterationWriteExact() || overflowed {
		delete(a.firstIterationConsts, name)
		return
	}
	if next, ok := a.firstIterationAssignmentValue(name, stmt); ok {
		a.firstIterationConsts[name] = next
		return
	}
	delete(a.firstIterationConsts, name)
}

// mergeBranchExitConstants restores constants a join can still prove: every
// continuing branch ended with the same value (restoreConstInts already keeps
// a value no branch changed).
func (a *Analyzer) mergeBranchExitConstants(exits []map[string]*big.Int) {
	if len(exits) == 0 {
		return
	}
	for name, value := range exits[0] {
		if _, known := a.constInts[name]; known {
			continue
		}
		if _, visible := a.symbols.lookup(name); !visible {
			continue
		}
		common := true
		for _, other := range exits[1:] {
			if candidate, ok := other[name]; !ok || candidate.Cmp(value) != 0 {
				common = false
				break
			}
		}
		if common {
			a.constInts[name] = new(big.Int).Set(value)
		}
	}
}

// wantBlockExitConstants asks analyzeBlockStatements to keep the constants a
// block ends with for the join that follows it.
func (a *Analyzer) wantBlockExitConstants(blocks ...*ast.BlockStatement) {
	if a.blockExitConstInts == nil {
		a.blockExitConstInts = map[*ast.BlockStatement]map[string]*big.Int{}
	}
	for _, block := range blocks {
		if block != nil {
			a.blockExitConstInts[block] = nil
		}
	}
}

// loopAssignedNames lists the plain binding names a loop body assigns,
// cached per body because loops are analyzed again for their fixed point.
func (a *Analyzer) loopAssignedNames(body *ast.BlockStatement) []string {
	if names, ok := a.loopAssignments[body]; ok {
		return names
	}
	seen := map[string]bool{}
	var names []string
	walkASTValue(reflect.ValueOf(body), func(node any) {
		assignment, ok := node.(*ast.AssignmentStatement)
		if !ok {
			return
		}
		if target, ok := assignment.Target.(*ast.Identifier); ok && target != nil && !seen[target.Value] {
			seen[target.Value] = true
			names = append(names, target.Value)
		}
	})
	if a.loopAssignments == nil {
		a.loopAssignments = map[*ast.BlockStatement][]string{}
	}
	a.loopAssignments[body] = names
	return names
}

// firstIterationCondition evaluates a loop condition built from `&&`, `||`,
// `!`, boolean literals and integer comparisons whose operands are constants
// or first-iteration values. Anything else is unknown.
func (a *Analyzer) firstIterationCondition(condition ast.Expression, first map[string]*big.Int) (bool, bool) {
	switch condition := condition.(type) {
	case *ast.BooleanLiteral:
		return condition.Value, true
	case *ast.PrefixExpression:
		if condition.Operator == "!" {
			value, known := a.firstIterationCondition(condition.Right, first)
			return !value, known
		}
	case *ast.InfixExpression:
		switch condition.Operator {
		case "&&", "||":
			left, leftKnown := a.firstIterationCondition(condition.Left, first)
			right, rightKnown := a.firstIterationCondition(condition.Right, first)
			if condition.Operator == "&&" {
				if leftKnown && !left || rightKnown && !right {
					return false, true
				}
				return true, leftKnown && rightKnown
			}
			if leftKnown && left || rightKnown && right {
				return true, true
			}
			return false, leftKnown && rightKnown
		case "<", "<=", ">", ">=", "==", "!=":
			left, leftKnown := a.firstIterationOperand(condition.Left, first)
			right, rightKnown := a.firstIterationOperand(condition.Right, first)
			if !leftKnown || !rightKnown {
				return false, false
			}
			comparison := left.Cmp(right)
			switch condition.Operator {
			case "<":
				return comparison < 0, true
			case "<=":
				return comparison <= 0, true
			case ">":
				return comparison > 0, true
			case ">=":
				return comparison >= 0, true
			case "==":
				return comparison == 0, true
			default:
				return comparison != 0, true
			}
		}
	}
	return false, false
}

func (a *Analyzer) firstIterationOperand(expr ast.Expression, first map[string]*big.Int) (*big.Int, bool) {
	if identifier, ok := expr.(*ast.Identifier); ok && identifier != nil {
		if value, known := first[identifier.Value]; known {
			return value, true
		}
	}
	return a.integerConstantValue(expr)
}

// mentionsAny reports an identifier in expr named by one of names.
func (a *Analyzer) mentionsAny(expr ast.Expression, names []string) bool {
	wanted := map[string]bool{}
	for _, name := range names {
		wanted[name] = true
	}
	found := false
	walkASTValue(reflect.ValueOf(expr), func(node any) {
		if identifier, ok := node.(*ast.Identifier); ok && identifier != nil && wanted[identifier.Value] {
			found = true
		}
	})
	return found
}

// constantBranches gives every sibling branch of one join (if/else arms,
// match arms, switch clauses) the constants from before the join, instead of
// the shared map an earlier sibling's restoreConstInts already pruned, and
// leaves the join with the intersection of what each branch preserved.
type constantBranches struct {
	before  map[string]*big.Int
	joined  map[string]*big.Int
	entered bool

	// The first-iteration domain of an enclosing loop joins like the
	// ordinary constants: each sibling starts from the pre-join values and
	// the join keeps what every continuing sibling agrees on, so a write in
	// one branch no longer ends the domain for the binding.
	firstActive  bool
	firstStarted bool
	firstBefore  map[string]*big.Int
	firstJoined  map[string]*big.Int
	firstSeen    bool
	firstDepth   int
}

func (a *Analyzer) startConstantBranches() *constantBranches {
	b := &constantBranches{before: copyConstInts(a.constInts)}
	if a.firstIterationConsts != nil {
		b.firstActive = true
		b.firstBefore = copyConstInts(a.firstIterationConsts)
		b.firstDepth = a.scopeDepth + 1
		if a.firstIterationBranchDepths == nil {
			a.firstIterationBranchDepths = map[int]int{}
		}
		a.firstIterationBranchDepths[b.firstDepth]++
	}
	return b
}

// enter starts the next sibling from the pre-join constants.
func (b *constantBranches) enter(a *Analyzer) {
	b.collect(a)
	a.constInts = copyConstInts(b.before)
	if b.firstActive {
		if b.firstStarted {
			b.collectFirst(a.firstIterationConsts)
		}
		b.firstStarted = true
		a.firstIterationConsts = copyConstInts(b.firstBefore)
	}
}

// keep starts the next sibling from the current constants, for an entry
// (such as a switch fallthrough) whose state differs from the pre-join one.
func (b *constantBranches) keep(a *Analyzer) {
	b.collect(a)
	if b.firstActive {
		if b.firstStarted {
			b.collectFirst(a.firstIterationConsts)
		}
		b.firstStarted = true
		a.firstIterationConsts = intersectConstInts(b.firstBefore, a.firstIterationConsts)
	}
}

func (b *constantBranches) collectFirst(exit map[string]*big.Int) {
	if !b.firstSeen {
		b.firstSeen = true
		b.firstJoined = copyConstInts(exit)
		return
	}
	b.firstJoined = intersectConstInts(b.firstJoined, exit)
}

// finishFirstIteration ends the first-iteration join: the last sibling's
// exit joins the others, and includeBefore adds the implicit path that runs
// no sibling (an if without else, a non-exhaustive switch).
func (b *constantBranches) finishFirstIteration(a *Analyzer, includeBefore bool) {
	if !b.firstActive {
		return
	}
	b.firstActive = false
	if a.firstIterationBranchDepths[b.firstDepth] > 0 {
		a.firstIterationBranchDepths[b.firstDepth]--
	}
	if b.firstStarted {
		b.collectFirst(a.firstIterationConsts)
	}
	if includeBefore || !b.firstSeen {
		b.collectFirst(b.firstBefore)
	}
	if a.firstIterationConsts != nil {
		a.firstIterationConsts = b.firstJoined
	}
}

// firstIterationWriteExact reports that the current write runs exactly when
// the first iteration reaches it on its path: directly in the loop body or
// inside branches whose join merges the first-iteration domain. Writes in any
// other nested scope (an inner loop, a handler, a deferred body) end the
// domain for the written binding.
func (a *Analyzer) firstIterationWriteExact() bool {
	for depth := a.firstIterationDepth + 1; depth <= a.scopeDepth; depth++ {
		if a.firstIterationBranchDepths[depth] == 0 {
			return false
		}
	}
	return a.scopeDepth >= a.firstIterationDepth
}

func (b *constantBranches) collect(a *Analyzer) {
	if !b.entered {
		b.entered = true
		b.joined = copyConstInts(a.constInts)
		return
	}
	for name, value := range b.joined {
		if current, ok := a.constInts[name]; !ok || current.Cmp(value) != 0 {
			delete(b.joined, name)
		}
	}
}

// finish leaves the join with the constants every sibling preserved.
func (b *constantBranches) finish(a *Analyzer) {
	b.collect(a)
	a.constInts = b.joined
}

// intersectConstInts returns the constants two incoming edges agree on. A nil
// edge state is unknown and contributes nothing.
func intersectConstInts(left, right map[string]*big.Int) map[string]*big.Int {
	out := map[string]*big.Int{}
	for name, value := range left {
		if other, ok := right[name]; ok && other.Cmp(value) == 0 {
			out[name] = new(big.Int).Set(value)
		}
	}
	return out
}
