package sema

import (
	"math/big"
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// Switch statement analysis: clause structure, case-item validation, per-case
// scopes, fallthrough, state merging, and termination.

// analyzeSwitchStatement validates clause structure, the once-evaluated
// subject, every case item, fallthrough placement, and per-case scopes, then
// merges the continuing ownership, assignment, borrow, reference, and Arena
// states of all reachable clauses plus the unmatched path.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §4 "Subject evaluation", §5 "Case evaluation order", §14 "`default`"
//   - rules/control-flow/flowcontrol_switch.md — §18 "Case scopes", §32 "Switch termination", §33 "Definite assignment"
//   - rules/control-flow/flowcontrol_switch.md — §36 "Sema requirements for subject switch", §37 "Sema requirements for subjectless switch"
//   - rules/corrections/applied/correction24-20260823.md — "Architectural correction"
func (a *Analyzer) analyzeSwitchStatement(stmt *ast.SwitchStatement) {
	errorsBefore := len(a.errors)
	before := copyAssigned(a.assigned)
	beforeMoved := copyMoved(a.moved)
	beforeMoveReasons := copyAvailabilityStates(a.availabilityStates)
	beforeClosedResources := copyResourceLifecycleStates(a.closedResources)
	beforeBorrows := copyBorrows(a.borrows)
	beforeLocalRefContainers := copyLocalRefContainers(a.localRefContainers)
	beforeArenaGenerations := copyArenaGenerations(a.arenaGenerations)
	if stmt.DefaultNotFinalToken.Type != "" {
		a.addErrorAtToken(stmt.DefaultNotFinalToken, "default must be the final switch clause")
	}
	for _, token := range stmt.DuplicateDefaultTokens {
		a.addErrorAtToken(token, "switch may contain only one default clause")
	}

	var subjectType Type
	hasSubject := stmt.Subject != nil
	if hasSubject {
		subjectType, _ = a.inferExpression(stmt.Subject)
		if subjectType.Kind == VoidType {
			a.addErrorAtToken(expressionToken(stmt.Subject), "switch subject cannot be void")
		}
	}

	tracker := newSwitchCoverageTracker()
	tracker.subjectType = subjectType
	clauses := append([]*ast.SwitchCase{}, stmt.Cases...)
	if stmt.Default != nil {
		clauses = append(clauses, stmt.Default)
	}

	branches := make([]branchAnalysis, 0, len(clauses)+1)
	clauseFlows := make([]ResolvedSwitchClauseFlow, 0, len(clauses))
	// Constants and variant proofs every continuing clause ends with hold
	// after the switch. A fallthrough-entered body starts from the constants
	// both of its entry edges agree on; variant proofs across a fallthrough
	// edge are not modelled, so any fallthrough disables their merge.
	joinConstants := []map[string]*big.Int{}
	joinVariants := []knownVariantSet{}
	anyFallthrough := false
	clauseConstants := a.startConstantBranches()
	defer func() {
		clauseConstants.finishFirstIteration(a, stmt.Default == nil && !tracker.isExhaustive())
	}()
	for _, clause := range clauses {
		if clause != nil {
			a.wantBlockExitConstants(clause.Body)
		}
	}
	defer func() {
		for _, clause := range clauses {
			if clause != nil {
				delete(a.blockExitConstInts, clause.Body)
			}
		}
	}()
	var fallthroughEntry *branchAnalysis
	// Call-graph reachability of the unmatched path: after an alternative
	// that always matches, later case tests never run, and a body is reached
	// only through its own reachable test or a reachable fallthrough edge.
	previousReachable := a.callGraphPathReachable
	unmatchedReachable := true
	fallthroughReachable := false
	defer func() { a.callGraphPathReachable = previousReachable }()
	// Facts of the unmatched path: every earlier clause's pure alternatives
	// were false before a later test runs or a later body is entered
	// directly. A fallthrough edge may come from a matched clause, so a body
	// entered that way sees none of them.
	factsBefore := len(a.activeConditionFacts)
	var unmatchedFacts []activeConditionFact
	defer func() {
		if len(a.activeConditionFacts) > factsBefore {
			a.activeConditionFacts = a.activeConditionFacts[:factsBefore]
		}
	}()
	var fallthroughConstants map[string]*big.Int
	for i, clause := range clauses {
		if clause == nil {
			continue
		}
		a.callGraphPathReachable = previousReachable && unmatchedReachable
		a.activeConditionFacts = append(a.activeConditionFacts[:factsBefore], unmatchedFacts...)
		testsReachable := a.callGraphPathReachable
		itemErrors := len(a.errors)
		itemMatches, alwaysMatches, tests := a.analyzeSwitchCaseItems(clause, hasSubject, subjectType, tracker)
		// A clause whose alternatives already carry a coverage or type
		// diagnostic is not reported a second time as path-impossible.
		itemsDiagnosed := len(a.errors) > itemErrors
		if alwaysMatches {
			unmatchedReachable = false
		}
		impossible := fallthroughEntry == nil && !itemsDiagnosed && a.switchClauseProvenImpossible(stmt.Subject, clause)
		if impossible {
			a.diagnoseRelationallyUnreachableBlock(clause.Body, false, "case")
		}
		bodyReachable := !impossible && (testsReachable || fallthroughEntry != nil && fallthroughReachable)
		clauseUnmatched := a.recordSwitchUnmatchedFacts(stmt.Subject, clause)
		if fallthroughEntry != nil {
			a.activeConditionFacts = a.activeConditionFacts[:factsBefore]
		}
		a.callGraphPathReachable = previousReachable && bodyReachable
		a.analyzeSwitchFallthrough(clause, i == len(clauses)-1)
		// rules/control-flow/flowcontrol_switch.md; correction24.md: the
		// direct case-test path and a preceding fallthrough edge meet at the
		// destination body. Fallthrough bypasses this clause's test expressions.
		// The unmatched continuation keeps the state after every alternative.
		directEntry := a.currentBranchAnalysisState()
		bodyEntry := directEntry
		if len(itemMatches) > 1 {
			// Comma alternatives short-circuit: the body is entered right
			// after whichever alternative matched first, so later
			// alternatives' effects hold only on some entry paths.
			a.applySwitchEntryMerge(itemMatches[0], itemMatches[1:]...)
			bodyEntry = a.currentBranchAnalysisState()
		}
		condition := subjectlessCaseCondition(stmt, clause)
		if a.refineConditionAvailability(condition, true) {
			bodyEntry = a.currentBranchAnalysisState()
		}
		if fallthroughEntry != nil {
			a.applySwitchEntryMerge(bodyEntry, *fallthroughEntry)
		}
		if fallthroughEntry != nil {
			// The direct case-test entry carries the pre-switch constants and
			// the fallthrough edge the previous body's exit constants; the
			// body starts with the values both agree on.
			clauseConstants.keep(a)
			a.constInts = intersectConstInts(clauseConstants.before, fallthroughConstants)
		} else {
			clauseConstants.enter(a)
		}
		if condition, ok := a.switchMatchedStringCondition(stmt.Subject, clause); ok && fallthroughEntry == nil {
			a.recordPathConditionFact(condition, true)
		}
		branch := a.analyzeSwitchCaseBody(clause.Body)
		fallthroughReachable = bodyReachable && branch.fallsThrough
		unmatchedFacts = append(unmatchedFacts, clauseUnmatched...)
		branches = append(branches, branch)
		anyFallthrough = anyFallthrough || branch.fallsThrough
		if branch.continues {
			joinConstants = append(joinConstants, a.blockExitConstInts[clause.Body])
			joinVariants = append(joinVariants, a.blockExitKnownVariants[clause.Body])
		}
		clauseFlows = append(clauseFlows, ResolvedSwitchClauseFlow{
			SourceIndex:  i,
			Source:       clause.Token,
			Tests:        tests,
			Default:      clause.Default,
			ItemCount:    len(clause.Items),
			FallsThrough: branch.fallsThrough,
			Continues:    branch.continues,
		})
		a.applyBranchAnalysisState(directEntry)
		a.refineConditionAvailability(condition, false)
		if branch.fallsThrough {
			copy := branch
			copy.continues = true
			fallthroughEntry = &copy
			fallthroughConstants = a.blockExitConstInts[clause.Body]
		} else {
			fallthroughEntry = nil
			fallthroughConstants = nil
		}
	}
	if clauseConstants.entered {
		clauseConstants.finish(a)
	}
	if stmt.Default == nil {
		a.warnIncompleteEnumSwitch(stmt, tracker)
	}

	exhaustive := stmt.Default != nil || tracker.isExhaustive() || !unmatchedReachable
	a.recordResolvedSwitchFlow(stmt, subjectType, hasSubject, exhaustive, clauseFlows, len(a.errors) == errorsBefore)
	if !exhaustive {
		joinConstants = append(joinConstants, copyConstInts(a.constInts))
		joinVariants = append(joinVariants, a.currentKnownVariants())
		branches = append(branches, branchAnalysis{assigned: before, moved: beforeMoved, availabilityStates: beforeMoveReasons, closedResources: beforeClosedResources, borrows: beforeBorrows, localRefContainers: beforeLocalRefContainers, arenaGenerations: beforeArenaGenerations, continues: true})
	}
	branches = a.relateBranchEpochs(beforeArenaGenerations, branches...)
	a.assigned = mergeContinuingAssigned(before, branches...)
	a.moved, a.availabilityStates = mergeContinuingMoveState(beforeMoved, beforeMoveReasons, branches...)
	a.closedResources = mergeContinuingClosedResources(beforeClosedResources, branches...)
	a.borrows = mergeContinuingBorrows(beforeBorrows, branches...)
	a.localRefContainers = mergeContinuingLocalRefContainers(beforeLocalRefContainers, branches...)
	defer a.mergeBranchExitConstants(joinConstants)
	if !anyFallthrough {
		defer a.assertKnownVariants(intersectKnownVariants(joinVariants))
	}
	a.arenaGenerations = mergeContinuingArenaGenerations(beforeArenaGenerations, branches...)
	a.mergeContinuingReferenceOrigins(branches...)
}

// applySwitchEntryMerge joins the entry edges of a case body: the direct
// case-test entry with the preceding clause's fallthrough edge, or the match
// edges of short-circuiting comma alternatives.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §16 "Explicit `fallthrough`", §19 "Fallthrough and scope"
//   - rules/corrections/applied/correction24-20260823.md — "Architectural correction"
func (a *Analyzer) applySwitchEntryMerge(direct branchAnalysis, others ...branchAnalysis) {
	branches := append([]branchAnalysis{direct}, others...)
	for i := range branches {
		branches[i].continues = true
	}
	branches = a.relateBranchEpochs(direct.arenaGenerations, branches...)
	a.assigned = mergeContinuingAssigned(direct.assigned, branches...)
	a.moved, a.availabilityStates = mergeContinuingMoveState(direct.moved, direct.availabilityStates, branches...)
	a.closedResources = mergeContinuingClosedResources(direct.closedResources, branches...)
	a.borrows = mergeContinuingBorrows(direct.borrows, branches...)
	a.localRefContainers = mergeContinuingLocalRefContainers(direct.localRefContainers, branches...)
	a.arenaGenerations = mergeContinuingArenaGenerations(direct.arenaGenerations, branches...)
	a.mergeContinuingReferenceOrigins(branches...)
}

// analyzeSwitchCaseItems validates every comma-separated case alternative
// independently against the subject (or as a bool condition for subjectless
// switches) and feeds compile-time coverage tracking. Variant payload and
// wildcard patterns are rejected before inference so they do not cascade into
// undefined-name diagnostics.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §6 "Value cases", §8 "Range cases", §10 "Relational cases"
//   - rules/control-flow/flowcontrol_switch.md — §12 "Subjectless switch", §28 "No pattern matching"
//   - rules/control-flow/flowcontrol_switch.md — §36 "Sema requirements for subject switch", §37 "Sema requirements for subjectless switch", §40 "Required diagnostics"
func (a *Analyzer) analyzeSwitchCaseItems(clause *ast.SwitchCase, hasSubject bool, subjectType Type, tracker *switchCoverageTracker) ([]branchAnalysis, bool, []ResolvedSwitchTest) {
	if clause.Default {
		return nil, false, nil
	}
	always := false

	// matches holds the analysis state right after each alternative: the
	// state in which the body is entered when that alternative matches.
	var matches []branchAnalysis
	var tests []ResolvedSwitchTest
	for _, item := range clause.Items {
		a.analyzeSwitchCaseItem(item, hasSubject, subjectType, tracker)
		tests = append(tests, a.resolvedSwitchTest(item, hasSubject))
		if len(clause.Items) > 1 {
			matches = append(matches, a.currentBranchAnalysisState())
		}
		// A subjectless alternative proven true always matches, so later
		// alternatives and later case tests never run.
		if value, ok := item.(*ast.SwitchValueCase); ok && !hasSubject && !always {
			if holds, known := a.constantBooleanValue(value.Value); known && holds {
				always = true
				a.callGraphPathReachable = false
			}
		}
	}
	return matches, always, tests
}

// analyzeSwitchCaseItem validates one case alternative.
func (a *Analyzer) analyzeSwitchCaseItem(item ast.SwitchCaseItem, hasSubject bool, subjectType Type, tracker *switchCoverageTracker) {
	switch item := item.(type) {
	case *ast.SwitchValueCase:
		if a.rejectSwitchPattern(item.Value, subjectType) {
			return
		}
		valueType, _ := a.inferExpressionWithExpected(item.Value, subjectType)
		if valueType.Kind == InvalidType {
			return
		}
		if hasSubject {
			valueType = a.shapedCaseValueType(item.Value, valueType, subjectType)
			if !canCompareEquality(subjectType, valueType) {
				a.addErrorAtToken(expressionToken(item.Value), "switch case must be compatible with subject type %s, got %s", typeDisplayName(subjectType), typeDisplayName(valueType))
			}
			a.checkSwitchValueCoverage(item.Value, tracker)
		} else if valueType.Kind != BoolType {
			a.addErrorAtToken(expressionToken(item.Value), "subjectless switch case must be bool, got %s", typeDisplayName(valueType))
		}
	case *ast.SwitchRangeCase:
		if !hasSubject {
			a.addErrorAtToken(item.Token, "subjectless switch case must be bool, got range")
			return
		}
		a.analyzeSwitchRangeCase(item, subjectType)
		a.checkSwitchRangeCoverage(item.Range, tracker)
	case *ast.SwitchRelationalCase:
		if !hasSubject {
			a.addErrorAtToken(item.Token, "subjectless switch case must be bool, got relational case")
			return
		}
		if !isOrderedSwitchType(subjectType) {
			a.addErrorAtToken(item.Token, "relational switch case requires ordered subject type")
			return
		}
		valueType, _ := a.inferExpressionWithExpected(item.Value, subjectType)
		valueType = a.shapedCaseValueType(item.Value, valueType, subjectType)
		if valueType.Kind != InvalidType && !canCompareEquality(subjectType, valueType) {
			a.addErrorAtToken(expressionToken(item.Value), "switch case must be compatible with subject type %s, got %s", typeDisplayName(subjectType), typeDisplayName(valueType))
		}
		a.checkSwitchRelationalCoverage(item, tracker)
	}
}

// analyzeSwitchFallthrough validates that fallthrough is the final statement
// of a non-final, non-default case body.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §16 "Explicit `fallthrough`", §38 "`fallthrough` validation"
func (a *Analyzer) analyzeSwitchFallthrough(clause *ast.SwitchCase, isFinal bool) {
	if clause == nil || clause.Body == nil {
		return
	}
	fallthroughIndex := -1
	for i, stmt := range clause.Body.Statements {
		if _, ok := stmt.(*ast.FallthroughStatement); ok {
			fallthroughIndex = i
		}
	}
	if fallthroughIndex == -1 {
		return
	}
	if clause.Default || isFinal {
		a.addErrorAtToken(clause.Body.Statements[fallthroughIndex].(*ast.FallthroughStatement).Token, "fallthrough is not allowed in the final switch case")
	}
	for i := fallthroughIndex + 1; i < len(clause.Body.Statements); i++ {
		if _, ok := clause.Body.Statements[i].(*ast.CommentStatement); ok {
			continue
		}
		a.addErrorAtToken(clause.Body.Statements[fallthroughIndex].(*ast.FallthroughStatement).Token, "fallthrough must be the final statement in a switch case")
		return
	}
}

// analyzeSwitchCaseBody analyzes one case body in its own lexical scope and
// returns its exit state, distinguishing ordinary continuation from an explicit
// fallthrough edge.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §15 "No implicit fallthrough", §18 "Case scopes", §19 "Fallthrough and scope"
func (a *Analyzer) analyzeSwitchCaseBody(block *ast.BlockStatement) branchAnalysis {
	if block == nil {
		return branchAnalysis{assigned: copyAssigned(a.assigned), moved: copyMoved(a.moved), availabilityStates: copyAvailabilityStates(a.availabilityStates), closedResources: copyResourceLifecycleStates(a.closedResources), borrows: copyBorrows(a.borrows), localRefContainers: copyLocalRefContainers(a.localRefContainers), arenaGenerations: copyArenaGenerations(a.arenaGenerations), referenceOrigins: captureReferenceOrigins(a.symbols), continues: true}
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoved := a.moved
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	previousSwitchCaseBody := a.switchCaseBody
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.moved = copyMoved(previousMoved)
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	a.closedResources = copyResourceLifecycleStates(previousClosedResources)
	a.borrows = copyBorrows(previousBorrows)
	a.localRefContainers = copyLocalRefContainers(previousLocalRefContainers)
	a.arenaGenerations = copyArenaGenerations(previousArenaGenerations)
	a.switchCaseBody = block
	defer func() {
		a.symbols = previousSymbols
		a.restoreConstInts(previousConstInts)
		a.assigned = previousAssigned
		a.moved = previousMoved
		a.availabilityStates = previousMoveReasons
		a.closedResources = previousClosedResources
		a.borrows = previousBorrows
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
		a.switchCaseBody = previousSwitchCaseBody
	}()

	hasFallthrough := blockEndsWithFallthrough(block)
	a.analyzeBlockStatements(block)
	return branchAnalysis{
		assigned:           copyAssigned(a.assigned),
		moved:              copyMoved(a.moved),
		availabilityStates: copyAvailabilityStates(a.availabilityStates),
		closedResources:    copyResourceLifecycleStates(a.closedResources),
		borrows:            copyBorrows(a.borrows),
		localRefContainers: copyLocalRefContainers(a.localRefContainers),
		arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
		referenceOrigins:   captureReferenceOrigins(a.symbols),
		continues:          a.blockCanFallThrough(block) && !hasFallthrough,
		fallsThrough:       hasFallthrough,
	}
}

// switchStatementDefinitelyReturns reports whether every reachable path through
// an exhaustive switch terminates, following fallthrough chains to the next
// body.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §32 "Switch termination"
func (a *Analyzer) switchStatementDefinitelyReturns(stmt *ast.SwitchStatement) bool {
	if stmt == nil {
		return false
	}
	flow, resolved := a.resolvedSwitchFlows[stmt]
	exhaustive := resolved && flow.Exhaustive
	if !resolved {
		exhaustive = stmt.Default != nil || switchCoversBoolLiterals(stmt)
	}
	if !exhaustive {
		return false
	}

	nextTerminates := stmt.Default == nil
	if stmt.Default != nil {
		nextTerminates = a.blockDefinitelyReturns(stmt.Default.Body)
		if !nextTerminates {
			return false
		}
	}
	for index := len(stmt.Cases) - 1; index >= 0; index-- {
		clause := stmt.Cases[index]
		if clause == nil {
			return false
		}
		terminates := a.blockDefinitelyReturns(clause.Body) || blockEndsWithFallthrough(clause.Body) && nextTerminates
		if !terminates {
			return false
		}
		nextTerminates = true
	}
	return true
}

// rejectSwitchPattern reports a case item written as a match-style pattern: a
// wildcard `_`, or a variant constructor whose payload position names an
// unbound identifier. Such items attempt binding or destructuring, which only
// match supports. Ordinary constructed values with resolvable arguments remain
// value cases and are validated by equality compatibility.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §28 "No pattern matching"
//   - rules/control-flow/flowcontrol_switch.md — §40 "Required diagnostics": "switch does not support pattern binding; use match"
//   - rules/tooling/diagnostics.md — § 5(8) central registry allocation
func (a *Analyzer) rejectSwitchPattern(expr ast.Expression, subjectType Type) bool {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if expr.Value != "_" {
			return false
		}
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.SwitchPatternBinding,
			"Use default for the remaining values, or match for pattern matching.",
			"switch does not support wildcard patterns; use default or match")
		return true
	case *ast.OkExpression:
		return a.rejectSwitchPayloadPattern(expr.Token, "Ok", expr.Arguments)
	case *ast.ErrExpression:
		return a.rejectSwitchPayloadPattern(expr.Token, "Err", expr.Arguments)
	case *ast.CallExpression:
		variant, ok := a.switchVariantCallee(expr, subjectType)
		if !ok {
			return false
		}
		return a.rejectSwitchPayloadPattern(expressionToken(expr), variant, expr.Arguments)
	}
	return false
}

func (a *Analyzer) rejectSwitchPayloadPattern(token lexer.Token, variant string, arguments []ast.Expression) bool {
	for _, argument := range arguments {
		if a.isUnboundSwitchPatternName(argument) {
			a.addErrorAtTokenWithMetadata(token, diagnostics.SwitchPatternBinding,
				"Use match to bind or destructure the "+variant+" payload.",
				"switch does not support pattern binding; use match")
			return true
		}
	}
	return false
}

// switchVariantCallee recognizes a call whose callee names a Result, Option,
// or union variant rather than a function, returning the variant name.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §28 "No pattern matching"
func (a *Analyzer) switchVariantCallee(call *ast.CallExpression, subjectType Type) (string, bool) {
	callee := call.Callee
	if callee == nil && call.Function != nil {
		callee = call.Function
	}
	switch callee := callee.(type) {
	case *ast.Identifier:
		name := callee.Value
		if _, shadowed := a.symbols.lookup(name); shadowed {
			return "", false
		}
		if len(a.accessibleFunctions(a.functions[name])) > 0 {
			return "", false
		}
		if name == "Some" {
			return name, true
		}
		if unionHasVariant(subjectType, name) {
			return name, true
		}
	case *ast.MemberExpression:
		owner, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Property == nil {
			return "", false
		}
		if _, shadowed := a.symbols.lookup(owner.Value); shadowed {
			return "", false
		}
		if typ, ok := a.types[owner.Value]; ok && unionHasVariant(typ, callee.Property.Value) {
			return owner.Value + "." + callee.Property.Value, true
		}
	}
	return "", false
}

func unionHasVariant(typ Type, name string) bool {
	if typ.Kind != UnionType {
		return false
	}
	for _, variant := range typ.UnionVariants {
		if variant.Name == name {
			return true
		}
	}
	return false
}

// isUnboundSwitchPatternName reports a payload argument that can only be a
// binding attempt: `_` or a plain name that resolves to no value, function,
// compiler-known value, or type in the current scope.
func (a *Analyzer) isUnboundSwitchPatternName(expr ast.Expression) bool {
	identifier, ok := expr.(*ast.Identifier)
	if !ok {
		return false
	}
	name := identifier.Value
	if name == "_" {
		return true
	}
	if _, ok := a.symbols.lookup(name); ok {
		return false
	}
	if len(a.accessibleFunctions(a.functions[name])) > 0 {
		return false
	}
	if _, ok := compilerKnownValue(name); ok {
		return false
	}
	if _, ok := a.types[name]; ok {
		return false
	}
	return true
}

// isDirectSwitchFallthrough admits only a transfer belonging directly to the
// current case body. Nested blocks and callable bodies cannot inherit the
// enclosing case's transfer authority; nested switches install their own body.
// Rules: rules/control-flow/flowcontrol_switch.md §§16, 38.
func (a *Analyzer) isDirectSwitchFallthrough(stmt *ast.FallthroughStatement) bool {
	if a.switchCaseBody == nil {
		return false
	}
	for _, direct := range a.switchCaseBody.Statements {
		if direct == stmt {
			return true
		}
	}
	return false
}

// switchClauseProvenImpossible reports a non-default clause whose every
// alternative is proven false by the dominating path facts, using the same
// relational proof as if conditions: `subject == value`, `subject in range`
// and `subject <op> value` for a subject switch, and the boolean alternative
// itself for a subjectless switch.
//
// Rules:
//   - rules/tooling/diagnostics.md — § 21(1), (3)–(6) "Proven unreachable and dead code"
//   - rules/control-flow/flowcontrol_switch.md — § 23 "Dynamic overlap"
func (a *Analyzer) switchClauseProvenImpossible(subject ast.Expression, clause *ast.SwitchCase) bool {
	if clause == nil || clause.Default || len(clause.Items) == 0 || clause.Body == nil {
		return false
	}
	for _, item := range clause.Items {
		condition, ok := a.switchItemCondition(subject, item)
		if !ok {
			return false
		}
		value, known := a.relationalConditionValue(condition)
		if !known || value {
			return false
		}
	}
	return true
}

// switchItemCondition is the boolean condition under which one case
// alternative matches: `subject == value`, the bound conjunction of a range,
// `subject <op> value`, or the subjectless alternative itself. A descending
// constant range is normalized as switch coverage does; a descending
// exclusive range has no condition here.
func (a *Analyzer) switchItemCondition(subject ast.Expression, item ast.SwitchCaseItem) (ast.Expression, bool) {
	switch item := item.(type) {
	case *ast.SwitchValueCase:
		if subject == nil {
			return item.Value, item.Value != nil
		}
		return &ast.InfixExpression{Token: expressionToken(item.Value), Left: subject, Operator: "==", Right: item.Value}, true
	case *ast.SwitchRangeCase:
		if subject == nil || item.Range == nil {
			return nil, false
		}
		start, end := item.Range.Start, item.Range.End
		if start != nil && end != nil {
			low, lowKnown := a.integerConstantValue(start)
			high, highKnown := a.integerConstantValue(end)
			if lowKnown && highKnown && low.Cmp(high) > 0 {
				if item.Range.Exclusive {
					return nil, false
				}
				start, end = end, start
			}
		}
		var parts []ast.Expression
		if start != nil {
			parts = append(parts, &ast.InfixExpression{Token: item.Token, Left: subject, Operator: ">=", Right: start})
		}
		if end != nil {
			operator := "<="
			if item.Range.Exclusive {
				operator = "<"
			}
			parts = append(parts, &ast.InfixExpression{Token: item.Token, Left: subject, Operator: operator, Right: end})
		}
		switch len(parts) {
		case 0:
			return nil, false
		case 1:
			return parts[0], true
		}
		return &ast.InfixExpression{Token: item.Token, Left: parts[0], Operator: "&&", Right: parts[1]}, true
	case *ast.SwitchRelationalCase:
		if subject == nil {
			return nil, false
		}
		return &ast.InfixExpression{Token: item.Token, Left: subject, Operator: item.Operator, Right: item.Value}, true
	}
	return nil, false
}

// subjectlessCaseCondition returns the condition that alone decides a case of a
// switch without a subject, or nil.
// Rules: rules/control-flow/flowcontrol_switch.md — §12 "Subjectless switch".
func subjectlessCaseCondition(stmt *ast.SwitchStatement, clause *ast.SwitchCase) ast.Expression {
	if stmt.Subject != nil || clause.Default || len(clause.Items) != 1 {
		return nil
	}
	if value, ok := clause.Items[0].(*ast.SwitchValueCase); ok {
		return value.Value
	}
	return nil
}

// recordSwitchUnmatchedFacts records, for the path on which no alternative of
// clause matched, the negation of every pure alternative condition, and
// returns the recorded facts. Impure alternatives contribute nothing.
// Rules: rules/control-flow/flowcontrol_switch.md — §§ 22–23 relational and dynamic coverage.
func (a *Analyzer) recordSwitchUnmatchedFacts(subject ast.Expression, clause *ast.SwitchCase) []activeConditionFact {
	if clause == nil || clause.Default {
		return nil
	}
	before := len(a.activeConditionFacts)
	for _, item := range clause.Items {
		if condition, ok := a.switchItemCondition(subject, item); ok && a.pureIntegerCondition(condition) {
			a.recordPathConditionFact(condition, false)
		}
	}
	recorded := append([]activeConditionFact(nil), a.activeConditionFacts[before:]...)
	a.activeConditionFacts = a.activeConditionFacts[:before]
	return recorded
}

// shapedCaseValueType gives an untyped numeric case value the subject's type
// when the value fits it, as in a comparison with the subject.
// Rules: rules/control-flow/flowcontrol_switch.md — value cases;
// rules/foundations/operators.md — §§ 17(2)–(4), 97.
func (a *Analyzer) shapedCaseValueType(value ast.Expression, typ, subject Type) Type {
	if isUntypedNumericExpression(value) && isNumericType(typ) && isNumericType(subject) && a.canInitializeUnrecorded(subject, typ, value) {
		return subject
	}
	return typ
}
