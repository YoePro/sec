package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// testingTerminatesInvocation reports the compiler-known testing operations
// that always end the current test invocation (Pass, Fail, Skip).
//
// Rules:
//   - rules/tooling/testing.md — §12.2 "Terminal control flow", §§13.2, 14.2
func testingTerminatesInvocation(kind TestingOperationKind) bool {
	return kind == TestingOperationPass || kind == TestingOperationFail || kind == TestingOperationSkip
}

// testingMayTerminateInvocation adds the fatal checks (Require,
// RequireEqual), whose failure path ends the invocation.
//
// Rules:
//   - rules/tooling/testing.md — §§17.1, 18.3, 21.1
func testingMayTerminateInvocation(kind TestingOperationKind) bool {
	return testingTerminatesInvocation(kind) || kind == TestingOperationRequire || kind == TestingOperationRequireEqual
}

// isTerminalTestingStatement recognizes a statement that is a resolved
// unconditional testing termination, so following code on the same path is
// unreachable under the canonical terminating-control-flow rules.
//
// Rules:
//   - rules/tooling/testing.md — §12.2 "Terminal control flow", §§13.2, 14.2
func (a *Analyzer) isTerminalTestingStatement(stmt *ast.ExpressionStatement) bool {
	if stmt == nil {
		return false
	}
	call, ok := stmt.Expression.(*ast.CallExpression)
	if !ok || call == nil {
		return false
	}
	operation, ok := a.resolvedTestingOperations[call]
	return ok && testingTerminatesInvocation(operation.Kind)
}

// recordTestTermination records the controlled exit of a terminating or fatal
// testing operation as a return of the test invocation: it leaves every scope
// of the invocation and runs ordinary cleanup, protecting no value (the
// outcome is compiler-owned, never a source value).
//
// Rules:
//   - rules/tooling/testing.md — §21.1 "Cleanup applies", §§21.2–21.3
func (a *Analyzer) recordTestTermination(kind TestingOperationKind, token lexer.Token) {
	if a.currentTest == nil || a.inDeferBlock || !testingMayTerminateInvocation(kind) {
		return
	}
	a.recordCleanupExit(CleanupExitReturn, token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, 0), true, nil, "")
}

// ResolvedTestCleanupPlanOf returns the cleanup plan of a valid test body's
// invocation, keyed by its test identity rather than a Function.
//
// Rules:
//   - rules/tooling/testing.md — §21 "Cleanup and controlled termination", §33.1
func (a *Analyzer) ResolvedTestCleanupPlanOf(declaration *ast.TestDeclaration) (ResolvedCleanupPlan, bool) {
	if a == nil || declaration == nil {
		return ResolvedCleanupPlan{}, false
	}
	metadata, ok := a.resolvedTestMetadata[declaration]
	if !ok {
		return ResolvedCleanupPlan{}, false
	}
	return a.resolvedCleanupPlanOfInvocation(testCallableID(metadata.Identity))
}
