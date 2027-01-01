package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// analyzeTryAssignmentStatement validates a fallible assignment and resolves
// either its local handler plan or its enclosing Result propagation edge.
// Keeping this statement-specific flow outside analyzer.go also prevents later
// lowering from having to infer propagation from an empty handler list.
//
// Rules:
//   - rules/errors/errorhandling.md — §8 "try and error compatibility"
//   - rules/errors/errorhandling.md — §23 "Fallible assignment"
//   - rules/foundations/grammar.md — TryAssignmentStatement
//   - rules/control-flow/defer.md — §15 local handling, no cleanup propagation
func (a *Analyzer) analyzeTryAssignmentStatement(stmt *ast.TryAssignmentStatement) {
	if stmt == nil || stmt.Assignment == nil {
		return
	}
	var protectedFailures []TryFailurePoint
	// Ownership follows the callable being analyzed, including accessor and
	// nested callable bodies; consumers never infer it from source ranges.
	defer func() {
		if fact, resolved := a.resolvedTryAssignments[stmt]; resolved {
			fact.Callable = a.currentCallable
			fact.Failures = append([]TryFailurePoint(nil), protectedFailures...)
			a.resolvedTryAssignments[stmt] = fact
		}
	}()

	errorsBefore := len(a.errors)
	before := a.currentBranchAnalysisState()
	a.tryAppendValue = stmt.Assignment.Value
	a.analyzeAssignmentStatement(stmt.Assignment, true)
	a.tryAppendValue = nil
	if len(a.errors) != errorsBefore {
		return
	}
	// `try s += x` protects the append and the plans of its right operand, so
	// one StringError channel covers the statement (MD-039 §§ 2(1),3(2)).
	if _, appended := a.stringAppends[stmt.Assignment.Value]; appended {
		a.protectedStringAppends[stmt.Assignment.Value] = true
		protectedFailures = a.collectTryFailurePoints(stmt.Assignment.Value)
	}

	errorType, ok := a.tryAssignmentErrorType(stmt.Assignment)
	if !ok {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.TryAssignmentWithoutFallibleTarget,
			"try assignment is for targets that can reject a value: a property with a `try set` error contract, or a variable, field, property, element or referent of a constrained named type. Remove try for an ordinary assignment.",
			"try assignment requires a fallible assignment target with a known error type")
		return
	}
	// In `try p = Percent(raw)` the checked conversion is the fallible step:
	// its intrinsic and contract failures are the ConversionError points of
	// the right-hand side, protected like those of an ordinary try
	// (errorhandling.md § 23; contracts.md §§ 12(2), 13). Only the
	// conversion's own points are protected: checks inside its argument keep
	// their own behavior, so the statement has the single ConversionError
	// channel.
	if a.isContractConversionAssignment(stmt.Assignment) {
		call := stmt.Assignment.Value.(*ast.CallExpression)
		protectedFailures = a.appendCheckedConversionPoint(nil, call, true)
		protectedFailures = append(protectedFailures, TryFailurePoint{Kind: TryFailureContract, ErrorType: a.types["ConversionError"], Expression: call, Token: call.Token})
		a.commitTryFailurePoints(protectedFailures)
	}
	if _, compound := a.resolvedCompoundAssignments[stmt.Assignment]; compound && errorType.Name == "ContractError" && !a.summaryPass {
		// The failure of the operator is ContractError.Arithmetic and that of
		// a contract ContractError.Violation, so neither panics
		// (contracts.md § 12(3), operators.md § 87(4)).
		a.callGraph.removeEffect(a.currentCallable, EffectMayPanicArithmetic, stmt.Assignment.Token)
		a.callGraph.removeEffect(a.currentCallable, EffectMayPanicContract, stmt.Assignment.Token)
	}
	sequenceElement := false
	if target, indexed := stmt.Assignment.Target.(*ast.IndexExpression); indexed && errorType.Name == "IndexError" && a.sequenceElementTarget(target) {
		// MD-124: the converted spatial check is a fallible error edge, not
		// a bounds panic (runtime_checks.md § 24(4)).
		sequenceElement = true
		if !a.summaryPass {
			a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, expressionToken(target))
		}
		// The write's index plan carries the typed failure edge, like a
		// protected read (semantic_ir.md § 126.17). Every index of the
		// destination path converts too (owner decision 2026-12-03,
		// collections.md § 8.3), so `try grid[i][j] = v` never panics on
		// grid[i].
		a.commitFallibleIndexPlans(target, errorType)
		for path := target.Left; path != nil; {
			switch step := path.(type) {
			case *ast.IndexExpression:
				if !a.summaryPass {
					a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, expressionToken(step))
				}
				a.commitFallibleIndexPlans(step, errorType)
				path = step.Left
			case *ast.MemberExpression:
				path = step.Object
			default:
				path = nil
			}
		}
	}
	if len(stmt.Handlers) > 0 {
		// The success edge stores the value; each handler is a branch of the
		// failure edge, where the target keeps its previous state. Only the
		// success continuation and normally completing handlers reach the
		// statement join.
		success := a.currentBranchAnalysisState()
		entry := a.tryAssignmentFailureEntry(stmt.Assignment.Target, before, success)
		if sequenceElement {
			entry = a.sequenceElementFailureEntry(stmt.Assignment, before, entry)
		} else if _, partial := a.partialWrites[stmt.Assignment]; partial {
			// The contracts of the enclosing values are checked before the
			// commit, so a reserved source stays with its owner
			// (contracts.md § 17.1(5)).
			entry = a.mapUpsertFailureEntry(stmt.Assignment, before, entry)
		} else if index, indexed := stmt.Assignment.Target.(*ast.IndexExpression); indexed {
			if plan, mapped := a.resolvedMapIndexPlans[index]; mapped && plan.Upsert {
				entry = a.mapUpsertFailureEntry(stmt.Assignment, before, entry)
			}
		}
		capture := &tryAssignmentHandlerBranches{entry: entry}
		previous := a.tryAssignmentHandlers
		a.tryAssignmentHandlers = capture
		a.analyzeTryAssignmentHandlers(stmt, errorType)
		a.tryAssignmentHandlers = previous
		a.joinTryAssignmentEdges(before, append([]branchAnalysis{success}, capture.branches...)...)
		return
	}

	if !a.deferTryToBlockChannel(func() { a.propagateTryAssignment(stmt, errorType) }) {
		a.propagateTryAssignment(stmt, errorType)
	}
}

// propagateTryAssignment validates a naked fallible assignment against the
// current propagation channel (the function return or the block expression
// result) and records its failure edge, which leaves every scope up to that
// boundary.
//
// Rules:
//   - rules/errors/errorhandling.md — § 23, § 12 amendment (block expressions)
//   - rules/memory/destruction.md — § 6.2
func (a *Analyzer) propagateTryAssignment(stmt *ast.TryAssignmentStatement, errorType Type) {
	if a.tryPropagationLeavesDefer() {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.TryPropagationIncompatible, deferredPropagationHelp(), "naked try assignment cannot propagate from inside defer; add a local try handler")
		return
	}
	if !a.inFunctionBody {
		a.addErrorAtToken(stmt.Token, "naked try assignment cannot propagate outside a function; add a local try handler")
		return
	}
	if a.tryPropagatesToTestBoundary() {
		a.resolvedTryAssignments[stmt] = ResolvedTryAssignment{
			Kind: ResolvedTryAssignmentPropagation, ErrorType: errorType, TestBoundary: true,
		}
		// testing.md §§ 10.2, 21.1: the failure leaves the test invocation
		// through ordinary cleanup.
		a.recordCleanupExit(CleanupExitErrorPropagation, stmt.Token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, 0), true, nil, "")
		return
	}
	if a.insideBlockExpressionBody() && (a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2 || !a.canInitialize(a.currentFunctionReturn.TypeArgs[1], errorType, stmt.Assignment.Value)) {
		a.addBodylessTryError(stmt.Token, "naked try assignment propagates %s with return Err, but this function returns %s; add a local try handler or change the function return type to Result[void, %s]", typeDisplayName(errorType), typeDisplayName(a.currentFunctionReturn), typeDisplayName(errorType))
		return
	}
	if a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2 {
		a.addErrorAtToken(stmt.Token, "naked try assignment propagates %s with return Err, but this function returns %s; add a local try handler or change the function return type to Result[void, %s]", typeDisplayName(errorType), typeDisplayName(a.currentFunctionReturn), typeDisplayName(errorType))
		return
	}
	functionErrorType := a.currentFunctionReturn.TypeArgs[1]
	if !a.canInitialize(functionErrorType, errorType, stmt.Assignment.Value) {
		a.addErrorAtToken(stmt.Token, "naked try assignment propagates %s with return Err, but this function returns %s; add a local try handler or map %s to %s", typeDisplayName(errorType), typeDisplayName(a.currentFunctionReturn), typeDisplayName(errorType), typeDisplayName(functionErrorType))
		return
	}
	a.resolvedTryAssignments[stmt] = ResolvedTryAssignment{
		Kind:                ResolvedTryAssignmentPropagation,
		ErrorType:           errorType,
		EnclosingResultType: a.currentFunctionReturn,
	}
	// The failure edge leaves the function like a propagating try, running
	// every enclosing scope's cleanup (destruction.md § 6.2; P17 § 40);
	// inside a block expression it leaves only the block's scopes
	// (grammar.md § 67A(5)–(6)).
	if entry, inBlock := a.blockExpressionCleanupEntry(); inBlock {
		a.recordCleanupExit(CleanupExitErrorPropagation, stmt.Token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, entry), false, nil, "")
		return
	}
	a.recordCleanupExit(CleanupExitErrorPropagation, stmt.Token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, 0), true, nil, "")
}

func (a *Analyzer) analyzeTryAssignmentHandlers(stmt *ast.TryAssignmentStatement, errorType Type) {
	resultType := Type{
		Name:     "Result",
		Kind:     ResultType,
		TypeArgs: []Type{{Name: "void", Kind: VoidType}, errorType},
	}
	expr := &ast.TryExpression{
		Token:      stmt.Token,
		Expression: &ast.Identifier{Token: stmt.Token, Value: "__try_assignment"},
		Handlers:   stmt.Handlers,
	}
	plan, valid := a.analyzeTryHandlers(expr, resultType)
	if valid {
		a.resolvedTryAssignments[stmt] = ResolvedTryAssignment{
			Kind:        ResolvedTryAssignmentHandled,
			ErrorType:   errorType,
			HandlerPlan: plan,
		}
		if plan.ResidualPropagates && plan.EnclosingResultType.Kind == InvalidType {
			// The residual channel is the block result its later returns
			// establish (grammar.md § 67A(4)–(5)); record it once known.
			a.deferTryToBlockChannel(func() {
				if assignment, ok := a.resolvedTryAssignments[stmt]; ok {
					assignment.HandlerPlan.EnclosingResultType = a.currentFunctionReturn
					a.resolvedTryAssignments[stmt] = assignment
				}
			})
		}
	}
}

func (a *Analyzer) tryAssignmentErrorType(stmt *ast.AssignmentStatement) (Type, bool) {
	if _, appended := a.stringAppends[stmt.Value]; appended {
		return a.types["StringError"], true
	}
	// A checked conversion on the right-hand side fails through its own
	// ConversionError channel; other value checks of a constrained target
	// use ContractError (owner decision 2026-12-18).
	if a.isContractConversionAssignment(stmt) {
		return a.types["ConversionError"], true
	}
	switch target := stmt.Target.(type) {
	case *ast.IndexExpression:
		// collections.md § 14.5: a map upsert grows with CollectionError.
		if plan, ok := a.resolvedMapIndexPlans[target]; ok && plan.Upsert {
			return plan.UpsertErrorType, true
		}
		// A constrained element checks the stored value (MD-131).
		if a.contractedMemberTryTargets[stmt] {
			return a.types["ContractError"], true
		}
		// MD-124: a writable sequence element fails its spatial check with
		// IndexError.OutOfBounds, symmetric with the fallible read. Compound
		// assignment keeps its own rules (MD-124 § 8(2)).
		if (stmt.Operator == "=" || stmt.Operator == "<-") && a.sequenceElementTarget(target) {
			return a.indexErrorType(), true
		}
	case *ast.PrefixExpression:
		// `try *r = value` / `try *r op= value` on a constrained referent.
		if a.contractedMemberTryTargets[stmt] {
			return a.types["ContractError"], true
		}
	case *ast.MemberExpression:
		// The decimal Scale setter fails with PrecisionError (core-library.md § 10.1).
		if a.decimalScaleWrites[stmt] {
			return a.types["PrecisionError"], true
		}
		property, ok := a.lookupPropertyOnMember(target)
		if ok && property.Error != nil {
			return *property.Error, true
		}
		// A constrained field or infallible property target checks the
		// stored value against its contracts (contracts.md § 12).
		if a.contractedMemberTryTargets[stmt] {
			return a.types["ContractError"], true
		}
		return Type{}, false
	case *ast.Identifier:
		property, ok := a.lookupCurrentImplProperty(target.Value)
		if ok {
			if property.Error != nil {
				return *property.Error, true
			}
			if hasContracts(property.Type) {
				return a.types["ContractError"], true
			}
			return Type{}, false
		}
		symbol, ok := a.symbols.lookup(target.Value)
		if ok && hasContracts(symbol.Type) {
			return a.types["ContractError"], true
		}
	}
	return Type{}, false
}

// isContractConversionAssignment reports whether a plain `=` assignment
// stores a runtime-checked conversion into a constrained named type:
// `try p = Percent(raw)`. Its try uses the conversion's ConversionError
// channel, intrinsic failures included; a compound update or another value
// keeps the target's ContractError channel (owner decision 2026-12-18).
//
// Rules:
//   - rules/errors/errorhandling.md — § 23 "Fallible assignment"
//   - rules/types/contracts.md — §§ 12(2), 13, 13.1
func (a *Analyzer) isContractConversionAssignment(stmt *ast.AssignmentStatement) bool {
	if stmt == nil || stmt.Operator != "=" {
		return false
	}
	call, isCall := stmt.Value.(*ast.CallExpression)
	return isCall && a.runtimeContractConversion(call)
}
