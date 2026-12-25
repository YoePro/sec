package semantic

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// Forms and transfers of a checked named assignment commit.
const (
	// AssignmentCommitTry is `try p = NamedType(x)`: every failure of the
	// conversion leaves through its ConversionError channel.
	AssignmentCommitTry = "try"
	// AssignmentCommitPanic is `p = NamedType(x)`: a failure panics.
	AssignmentCommitPanic = "panic"
	// AssignmentCommitCopy stores a trivially copyable value.
	AssignmentCommitCopy = "copy"
	// AssignmentCommitReplaceOwned replaces an owned destination through the
	// P17 replacement/reinitialization fact of the assignment.
	AssignmentCommitReplaceOwned = "replace-owned"
)

// CheckedNamedAssignmentCommitPlan marks the named.construct-validated whose
// result is stored by a constrained assignment. The destination is written
// only after the whole conversion, intrinsic check and every effective
// contract succeeded; on failure the destination keeps its previous value,
// no old destructor runs and no cleanup registration changes. The store is
// the ordinary assignment lowering of the target, and an owned replacement
// follows the assignment's P17 fact. Channel is the ConversionError type of
// the try form.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 20, 23
//   - rules/types/contracts.md — §§ 12(2), 13
//   - rules/errors/errorhandling.md — § 23 "Fallible assignment"
type CheckedNamedAssignmentCommitPlan struct {
	Form     string
	Transfer string
	Channel  TypeID `json:",omitempty"`
}

// checkedNamedConversionOf returns the checked conversion stored by a plain
// `=` assignment into a constrained named target.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 20.
func (fb *functionBuilder) checkedNamedConversionOf(stmt *ast.AssignmentStatement) (*ast.CallExpression, sema.ResolvedNamedContractConversion, bool) {
	if stmt == nil || stmt.Operator != "=" {
		return nil, sema.ResolvedNamedContractConversion{}, false
	}
	call, isCall := stmt.Value.(*ast.CallExpression)
	if !isCall {
		return nil, sema.ResolvedNamedContractConversion{}, false
	}
	if _, built := fb.prebuilt[stmt.Value]; built {
		return nil, sema.ResolvedNamedContractConversion{}, false
	}
	plan, ok := fb.owner.analyzer.ResolvedNamedContractConversionOf(call)
	return call, plan, ok
}

// sideEffectFreePlace reports a destination place whose evaluation has no
// observable effect and cannot fail: a local or receiver, a field chain of
// one, a referent of one, or a statically proven constant element of one.
// Building the conversion before such a place keeps the conceptual order of
// operators.md § 12(3) (target place, then value, then checks, then write).
// Rules: rules/foundations/operators.md — § 12; rules/foundations/grammar.md — § 42(5).
func (fb *functionBuilder) sideEffectFreePlace(target ast.Expression) bool {
	switch place := target.(type) {
	case *ast.Identifier:
		return true
	case *ast.MemberExpression:
		return fb.sideEffectFreePlace(place.Object)
	case *ast.PrefixExpression:
		return place.Operator == "*" && fb.sideEffectFreePlace(place.Right)
	case *ast.IndexExpression:
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(place)
		return ok && plan.ConstantIndex != nil && plan.CheckKind == sema.ArrayIndexProvenSafe && fb.sideEffectFreePlace(place.Left)
	}
	return false
}

// assignmentCommitTransfer selects the commit transfer from the
// assignment's P17 replacement fact.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 20; rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 31–33.
func (fb *functionBuilder) assignmentCommitTransfer(stmt *ast.AssignmentStatement) string {
	if _, owned := fb.owner.analyzer.ResolvedOwnedCleanupAssignmentOf(stmt); owned {
		return AssignmentCommitReplaceOwned
	}
	return AssignmentCommitCopy
}

// markAssignmentCommit attaches plan to the named.construct-validated that
// produced value. A conversion without one (all contracts discharged into a
// nominal constant) has nothing to mark.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 20, 23.
func (fb *functionBuilder) markAssignmentCommit(value ValueID, plan CheckedNamedAssignmentCommitPlan) {
	for _, block := range fb.fn.Blocks {
		for index := range block.Operations {
			op := &block.Operations[index]
			if op.Kind == OpNamedConstructValidated && len(op.Results) == 1 && op.Results[0].ID == value {
				commit := plan
				op.AssignmentCommit = &commit
				return
			}
		}
	}
}

// commitCheckedNamedValue stores the validated value through the ordinary
// assignment lowering of the target.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 20.
func (fb *functionBuilder) commitCheckedNamedValue(stmt *ast.AssignmentStatement, value builtValue) error {
	if fb.prebuilt == nil {
		fb.prebuilt = map[ast.Expression]builtValue{}
	}
	fb.prebuilt[stmt.Value] = value
	err := fb.buildAssignment(stmt)
	delete(fb.prebuilt, stmt.Value)
	return err
}

// buildCheckedNamedAssignment lowers `p = NamedType(x)`: the conversion and
// its contract checks run first and panic on failure, and only the validated
// value reaches the store.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — § 20
//   - rules/types/contracts.md — § 12(2)
func (fb *functionBuilder) buildCheckedNamedAssignment(stmt *ast.AssignmentStatement) (bool, error) {
	call, _, ok := fb.checkedNamedConversionOf(stmt)
	if !ok || fb.failures != nil {
		return false, nil
	}
	if !fb.sideEffectFreePlace(stmt.Target) {
		return true, fb.unsupported("checked named assignment into a place whose evaluation must precede the conversion (operators.md § 12(3))", stmt.Token)
	}
	value, err := fb.buildExpr(call, 0)
	if err != nil {
		return true, err
	}
	fb.markAssignmentCommit(value.id, CheckedNamedAssignmentCommitPlan{Form: AssignmentCommitPanic, Transfer: fb.assignmentCommitTransfer(stmt)})
	return true, fb.commitCheckedNamedValue(stmt, value)
}

// lowerCheckedNamedAssignment lowers `try p = NamedType(x)`. The conversion
// is built once with its intrinsic and contract points routed to the
// ConversionError failure edge; the success edge commits the validated value
// and the failure edge, where the destination is unchanged, propagates,
// fails the test invocation or enters the local handlers.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — § 20
//   - rules/errors/errorhandling.md — §§ 15, 23
//   - rules/types/contracts.md — §§ 12(2), 13
func (fb *functionBuilder) lowerCheckedNamedAssignment(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment) (bool, error) {
	call, _, ok := fb.checkedNamedConversionOf(stmt.Assignment)
	if !ok || fact.ErrorType.Name != "ConversionError" {
		return false, nil
	}
	if fact.Kind == sema.ResolvedTryAssignmentHandled && !lowerableTryPlan(fact.HandlerPlan) {
		return true, fb.unsupported("non-exhaustive checked named assignment handler plan", stmt.Token)
	}
	if !fb.sideEffectFreePlace(stmt.Assignment.Target) {
		return true, fb.unsupported("checked named try assignment into a place whose evaluation must precede the conversion (operators.md § 12(3))", stmt.Token)
	}
	router := &failureRouter{points: map[ast.Expression]sema.TryFailurePoint{}, routed: map[ast.Expression]bool{},
		contracts: map[ast.Expression]sema.TryFailurePoint{}, routedContracts: map[ast.Expression]bool{}, temporaryBase: len(fb.temporaries)}
	for _, point := range fact.Failures {
		if point.Expression != ast.Expression(call) || (point.Kind != sema.TryFailureConversion && point.Kind != sema.TryFailureContract) {
			return true, fb.unsupported("checked named try assignment with a "+string(point.Kind)+" failure outside its conversion", point.Token)
		}
		router.points[point.Expression] = point
	}
	previous := fb.failures
	fb.failures = router
	value, err := fb.buildExpr(call, 0)
	fb.failures = previous
	if err != nil {
		return true, err
	}
	for point := range router.points {
		if !router.routed[point] {
			return true, fb.unsupported("checked named try assignment point that the conversion lowering does not route", expressionToken(point))
		}
	}
	if fb.current == nil {
		return true, fb.unsupported("checked named try assignment without a success continuation", stmt.Token)
	}
	if len(router.targets) > 1 {
		return true, fb.unsupported("checked named try assignment with more than one error channel", stmt.Token)
	}
	plan := CheckedNamedAssignmentCommitPlan{Form: AssignmentCommitTry, Transfer: fb.assignmentCommitTransfer(stmt.Assignment)}
	if plan.Channel, err = fb.owner.internType(fact.ErrorType); err != nil {
		return true, err
	}
	fb.markAssignmentCommit(value.id, plan)
	if err := fb.commitCheckedNamedValue(stmt.Assignment, value); err != nil {
		return true, err
	}
	if len(router.targets) == 0 {
		// Every check was discharged statically: no failure edge exists.
		return true, nil
	}
	return true, fb.finishRoutedAssignment(stmt, fact, router, plan.Channel)
}

// finishRoutedAssignment lowers the single failure edge of a try assignment
// whose store already completed on the success path: the unchanged destination
// is left, and the error propagates, fails the test invocation or enters the
// local handlers.
// Rules: rules/errors/errorhandling.md — §§ 15, 23.
func (fb *functionBuilder) finishRoutedAssignment(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment, router *failureRouter, channel TypeID) error {
	target := router.targets[0]
	if target.errorType != channel {
		return fb.unsupported("checked named try assignment failure of another error type", stmt.Token)
	}
	failureValue := builtValue{id: target.value, typ: target.errorType}
	loc := location(stmt.Token)
	after := fb.current
	// The failure edges already ended the conversion's own temporaries.
	temporaries := fb.temporaries
	fb.temporaries = temporaries[:min(router.temporaryBase, len(temporaries))]
	defer func() { fb.temporaries = temporaries }()
	fb.current = target.block
	if fact.Kind == sema.ResolvedTryAssignmentHandled {
		voidType, err := fb.owner.internType(sema.Type{Name: "void", Kind: sema.VoidType})
		if err != nil {
			return err
		}
		join := fb.newBlock()
		if after != nil {
			fb.current = after
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID}}, Location: loc})
			fb.current = target.block
		}
		handlers := &ast.TryExpression{Token: stmt.Token, Handlers: stmt.Handlers}
		_, err = fb.buildLocalTryHandlers(handlers, fact.HandlerPlan, join, builtValue{typ: voidType}, target.block, failureValue)
		return err
	}
	if fact.TestBoundary {
		if err := fb.failAtTestBoundary(failureValue, Operation{Location: loc}); err != nil {
			return err
		}
		fb.current = after
		return nil
	}
	enclosing, err := fb.enclosingResult(fact.EnclosingResultType)
	if err != nil {
		return err
	}
	propagated, err := fb.propagatedErr(failureValue, enclosing, stmt.Token)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: loc})
	fb.current = after
	return nil
}

// lowerConstrainedValueAssignment lowers a try assignment into a constrained
// target whose value is not a conversion: `try p op= value` checks the updated
// value and leaves through the ContractError edge on a violation or on a
// failure of the operator itself (ContractError.Arithmetic), and
// `try p = q` stores a value of the same type, which already satisfies every
// contract, so its failure edge does not exist.
//
// Rules:
//   - rules/types/contracts.md — § 12(2)–(3)
//   - rules/errors/errorhandling.md — §§ 15, 23
func (fb *functionBuilder) lowerConstrainedValueAssignment(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment) (bool, error) {
	if fact.ErrorType.Name != "ContractError" {
		return false, nil
	}
	if fact.Kind == sema.ResolvedTryAssignmentHandled && !lowerableTryPlan(fact.HandlerPlan) {
		return true, fb.unsupported("non-exhaustive constrained assignment handler plan", stmt.Token)
	}
	_, compound := fb.owner.analyzer.ResolvedConstrainedUpdateOf(stmt.Assignment)
	resolved, operated := fb.owner.analyzer.ResolvedCompoundAssignmentOf(stmt.Assignment)
	fixedScale := operated && resolved.Decimal != nil && resolved.Decimal.FixedScale != nil
	if !compound && !fixedScale {
		// Sema admits only a value of the target's own type here; a constrained
		// one was validated when it was made.
		value, valued := fb.owner.analyzer.ResolvedTypeOf(stmt.Assignment.Value)
		if stmt.Assignment.Operator != "=" && stmt.Assignment.Operator != "<-" || !valued || len(value.Contracts) == 0 {
			return false, nil
		}
		return true, fb.buildAssignment(stmt.Assignment)
	}
	check := &ast.CallExpression{Token: stmt.Assignment.Token}
	point := sema.TryFailurePoint{Kind: sema.TryFailureContract, ErrorType: fact.ErrorType, Expression: check, Token: stmt.Token}
	router := &failureRouter{update: stmt.Assignment, points: map[ast.Expression]sema.TryFailurePoint{check: point}, routed: map[ast.Expression]bool{},
		contracts: map[ast.Expression]sema.TryFailurePoint{check: point}, routedContracts: map[ast.Expression]bool{}, temporaryBase: len(fb.temporaries)}
	previous := fb.failures
	fb.failures = router
	err := fb.buildAssignment(stmt.Assignment)
	fb.failures = previous
	if err != nil {
		return true, err
	}
	if !router.routed[check] && !router.routedContracts[check] {
		return true, fb.unsupported("constrained compound assignment whose store does not check the updated value", stmt.Token)
	}
	if len(router.targets) == 0 {
		return true, nil
	}
	channel, err := fb.owner.internType(fact.ErrorType)
	if err != nil {
		return true, err
	}
	return true, fb.finishRoutedAssignment(stmt, fact, router, channel)
}

// formatAssignmentCommit prints the commit plan of a validated construction.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 11.
func formatAssignmentCommit(out *strings.Builder, plan *CheckedNamedAssignmentCommitPlan) {
	if plan == nil {
		return
	}
	fmt.Fprintf(out, " {commit=%s:%s", plan.Form, plan.Transfer)
	if plan.Channel != 0 {
		fmt.Fprintf(out, ":!%d", plan.Channel)
	}
	out.WriteString("}")
}

// verifyAssignmentCommit checks the vocabulary of a commit plan: a known form
// and transfer, and a ConversionError channel exactly for the try form.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 20, 26.
func verifyAssignmentCommit(types *TypeTable, plan *CheckedNamedAssignmentCommitPlan) error {
	if plan == nil {
		return nil
	}
	if plan.Transfer != AssignmentCommitCopy && plan.Transfer != AssignmentCommitReplaceOwned {
		return fmt.Errorf("named.construct-validated commit has transfer %q", plan.Transfer)
	}
	switch plan.Form {
	case AssignmentCommitPanic:
		if plan.Channel != 0 {
			return fmt.Errorf("named.construct-validated panic commit has an error channel")
		}
	case AssignmentCommitTry:
		channel, ok := types.Lookup(plan.Channel)
		if !ok || channel.Name != "ConversionError" {
			return fmt.Errorf("named.construct-validated try commit needs the ConversionError channel")
		}
	default:
		return fmt.Errorf("named.construct-validated commit has form %q", plan.Form)
	}
	return nil
}
