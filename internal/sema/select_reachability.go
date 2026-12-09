package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// diagnoseSelectDefaultReachability checks final-default priority using only
// canonical constant or bounded-domain duration conversions. It neither evaluates operands again
// nor invents a constant for a runtime duration or an ordinary function call.
// Rules: rules/concurrency/select.md — §34(3–5), §§31,33;
// rules/types/temporal.md — §5; rules/tooling/diagnostics.md — §§7–12.
func (a *Analyzer) diagnoseSelectDefaultReachability(plan ResolvedSelectPlan) {
	if plan.DefaultIndex < 0 || plan.DefaultIndex != len(plan.Candidates)-1 {
		return
	}
	fallback := plan.Candidates[plan.DefaultIndex].Branch.Token
	defaultCovered := false
	for _, candidate := range plan.Candidates[:plan.DefaultIndex] {
		if candidate.Kind != SelectAfter {
			continue
		}
		conversion, known := a.DurationConversionPlanOf(candidate.Branch.Value)
		if !known {
			continue
		}
		sign, proven := selectTimeoutSign(conversion)
		if !proven {
			continue
		}
		switch sign {
		case 1:
			a.reportSelectUnreachableBranch(candidate.Branch.Token, fallback, "default branch",
				"timeout branch is unreachable because final default does not wait for a positive duration",
				"Remove the timeout branch, or remove default if select should wait for the timeout.")
		case 0:
			if !defaultCovered {
				a.reportSelectUnreachableBranch(fallback, candidate.Branch.Token, "earlier zero-duration after",
					"default branch is unreachable because an earlier zero-duration after is immediately ready",
					"Remove default, or change the branches so that the fallback can be selected.")
				defaultCovered = true
			}
		}
	}
}

// reportSelectUnreachableBranch retains both the unreachable branch and the
// branch that proves its exclusion, with a role-specific related location.
// Rules: rules/concurrency/select.md — §34(3–5);
// rules/tooling/diagnostics.md — §§8,10,12.
func (a *Analyzer) reportSelectUnreachableBranch(token, previous lexer.Token, label, message, help string) {
	endLine, endColumn := token.EndPosition()
	a.appendError(Error{ID: diagnostics.UnreachableArm, Severity: diagnostics.SeverityError,
		Message: message, Help: help, File: token.File, Line: token.Line, Column: token.Column,
		EndLine: endLine, EndColumn: endColumn, PreviousFile: previous.File,
		PreviousLine: previous.Line, PreviousColumn: previous.Column, RelatedLabel: label})
}

// selectTimeoutSign consumes only canonical conversion evidence for a timeout's
// result sign. A bounded interval must be strictly positive or exactly zero;
// zero-inclusive/mixed domains prove neither outcome. A zero result bound is
// not proof that evaluating the operand is pure, constant or safe to erase.
// Rules: rules/concurrency/select.md — §§30–34;
// rules/types/temporal.md — §5 (MD-015).
func selectTimeoutSign(plan DurationConversionPlan) (int, bool) {
	switch plan.Proof {
	case DurationConversionConstant:
		if plan.Nanoseconds != nil {
			return plan.Nanoseconds.Sign(), true
		}
	case DurationConversionBoundedDomain:
		if plan.Minimum == nil || plan.Maximum == nil || plan.Minimum.Cmp(plan.Maximum) > 0 {
			return 0, false
		}
		if plan.Minimum.Sign() > 0 {
			return 1, true
		}
		if plan.Minimum.Sign() == 0 && plan.Maximum.Sign() == 0 {
			return 0, true
		}
	}
	return 0, false
}
