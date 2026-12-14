package sema

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// checkImpossibleArenaTrySuccess checks the Result directly unwrapped by
// this try and any Result carriers its protected chain also unwraps. Calls
// whose Result is inspected directly do not have an implicit success path.
// Rules: rules/memory/arena.md §89(3)-(5); rules/errors/errorhandling.md §13;
// rules/mlir/packages/sec-mlir-dialect_package19.md §83.
func (a *Analyzer) checkImpossibleArenaTrySuccess(root ast.Expression, points []TryFailurePoint) {
	if call, ok := root.(*ast.CallExpression); ok {
		a.checkStaticallyImpossibleArenaAllocation(call)
	}
	for _, point := range points {
		if call, ok := point.Expression.(*ast.CallExpression); ok && point.Kind == TryFailureCarrier && call != root {
			a.checkStaticallyImpossibleArenaAllocation(call)
		}
	}
}

// checkStaticallyImpossibleArenaAllocation proves failure from the checked
// payload alone, before alignment. The operation retains its Result type.
// Rules: rules/memory/arena.md §§16(5)-(6),89; rules/memory/allocation.md §23;
// rules/mlir/packages/sec-mlir-dialect_package19.md §83.
func (a *Analyzer) checkStaticallyImpossibleArenaAllocation(call *ast.CallExpression) {
	plan, ok := a.arenaOperationPlans[call]
	if !ok || plan.ElementLayout == nil || plan.Count == nil || plan.Count.Sign() <= 0 ||
		plan.ElementLayout.SizeBytes.Sign() == 0 {
		return
	}
	var method string
	switch plan.Operation {
	case ArenaOperationNew:
		method = "New"
	case ArenaOperationAlloc:
		method = "Alloc"
	default:
		return
	}
	payload := new(big.Int).Mul(plan.Count, plan.ElementLayout.SizeBytes)
	element := typeDisplayName(plan.ElementType)
	alignment := fmt.Sprintf("Element alignment is %s bytes on %s.", plan.ElementLayout.AlignBytes, a.planSelectionDisplay())
	help := "Use a larger buffer or allocate fewer elements. Handle the Result directly to test exhaustion. " + alignment
	if a.targetCapabilityPlan.PointerWidthBits != 0 {
		if maximum := layout.MaximumExtent(a.targetCapabilityPlan); payload.Cmp(maximum) > 0 {
			a.reportImpossibleArenaSuccess(call,
				"The checked element-count times element-size calculation exceeds the target object-size limit; a larger Arena cannot increase that limit. Allocate fewer elements or handle the Result directly. "+alignment,
				"Arena.%s can never succeed: %s elements of %s need %s bytes, more than the target's maximum object size of %s bytes",
				method, plan.Count, element, payload, maximum)
			return
		}
	}
	if plan.BackingKind == "borrowed" && plan.Capacity.BackingBytes != nil && payload.Cmp(plan.Capacity.BackingBytes) > 0 {
		a.reportImpossibleArenaSuccess(call, help,
			"Arena.%s can never succeed: %s bytes of %s exceed the %s-byte buffer backing this Arena (%s elements)",
			method, payload, element, plan.Capacity.BackingBytes, plan.Count)
	}
}

// reportImpossibleArenaSuccess carries the proven classification independently
// of severity, so CLI and LSP can distinguish it from S1305.
// Rules: rules/memory/arena.md §114A(3), §89; rules/tooling/diagnostics.md §4.
func (a *Analyzer) reportImpossibleArenaSuccess(call *ast.CallExpression, help, format string, args ...any) {
	token := call.Token
	endLine, endColumn := token.EndPosition()
	a.appendError(Error{
		ID: diagnostics.ArenaAllocationSuccessImpossible, Severity: diagnostics.SeverityError, ProofState: diagnostics.ProofInvalid,
		Help: help, Message: fmt.Sprintf(format, args...),
		File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn,
	})
}
