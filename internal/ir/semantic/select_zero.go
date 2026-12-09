package semantic

// OpSelectZeroTimeoutCommit commits a sole timeout whose pure operand Sema
// proved to be zero. There is no timer, registration, ownership action, wait,
// synchronization edge or cancellation point. Ordinary CFG carries its body.
// Rules: rules/concurrency/select.md — §§7,30–32,35,38,44,55–56;
// rules/compiler/semantic_ir.md — §80(11–13).
const OpSelectZeroTimeoutCommit OpKind = "select.zero-timeout-commit"

// VerifySelectZeroTimeoutCommit rejects runtime/effect payloads on the reduced
// constant-zero form; dynamic or positive timeout preparation cannot be erased.
// Rules: rules/concurrency/select.md — §§7–9,30–32,35,55;
// rules/compiler/semantic_ir.md — §80(11–13).
func VerifySelectZeroTimeoutCommit(op Operation) error {
	return verifySelectImmediateCommit(op, OpSelectZeroTimeoutCommit)
}
