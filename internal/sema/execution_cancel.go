package sema

import "sec/internal/ast"

// analyzeCancelStatement validates terminal current-execution cancellation and
// checks outgoing owned lifecycles just as an ordinary invocation exit does.
// Rules: rules/concurrency/cancellation.md §§19–22;
// rules/concurrency/tasks.md §7(7)–(11); threads.md §39(3)–(5);
// rules/control-flow/defer.md §§5–6,24–25.
func (a *Analyzer) analyzeCancelStatement(stmt *ast.CancelStatement) {
	if a.inDeferBlock {
		a.reportInvalidDeferredCleanup(stmt.Token, "cancel")
		return
	}
	// Cancellation ends the invocation even without an explicit return.
	// Registered cleanup may discharge the obligation; no implicit join or
	// detach is invented for any remaining owner.
	if a.currentCallable != "" {
		a.checkChildLifecyclesAtReturn()
	}
	if a.cancellableDepth > 0 {
		return
	}
	if a.currentCallable == "" {
		a.addErrorAtToken(stmt.Token, "cancel is not valid outside a task or explicit thread context")
		return
	}
	// cancellation.md §§ 19–22: the callable requires a cancellable
	// execution; roots without one are rejected after the call graph exists.
	a.recordExecutionRequirement(requiresCancellableExecution, "cancel", stmt.Token)
}
