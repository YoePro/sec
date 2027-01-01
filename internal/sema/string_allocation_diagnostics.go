package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// unqualifiedHeapHelp is the way out when the target's heap is not qualified.
// Rules: rules/platform/target_profiles.md — § 41A(2), (10).
const unqualifiedHeapHelp = "The compiler only uses a heap that was qualified for the target. Use fixed, bounded or caller-provided storage, or select a target with a qualified heap."

// missingHeapDisplay names the target, the variant and the policy that an
// operation without a heap was resolved for.
// Rules: rules/platform/target_profiles.md — § 41(9).
func (a *Analyzer) missingHeapDisplay(missing string) string {
	return fmt.Sprintf("%s %s (allocation policy %s)", a.planSelectionDisplay(), missing, a.AllocationCapabilities().Profile)
}

// reportStringAllocationContext names the source operation and the hidden
// storage acquisition it requires, preserving canonical context uncertainty.
// Repairs never claim that try, unsafe or an unrelated lexical Arena supplies
// an allocation context or removes the operation's allocation effect.
// Rules: rules/memory/allocation.md — §§5,17,22,28(1)–(3),29(4);
// rules/foundations/operators.md — §§29.3–29.4.
func (a *Analyzer) reportStringAllocationContext(token lexer.Token, plan StringConcatPlan) {
	operation := "runtime string materialization"
	switch {
	case plan.Interpolated:
		operation = "string interpolation"
	case token.Lexeme == "+=":
		operation = "string append (+=)"
	case token.Lexeme == "+":
		operation = "string concatenation (+)"
	}
	profile := plan.Allocation.Context.Profile
	reason := fmt.Sprintf("target profile %q provides none", profile)
	repair := "Use compile-time text that folds to static data, build into caller-provided storage, or select a target/profile with a verified allocation context."
	if !a.AllocationCapabilities().ProfileKnown {
		if profile == "" {
			profile = "unresolved"
		}
		reason = fmt.Sprintf("allocation capabilities for target profile %q are unresolved", profile)
		repair = "Resolve the target/profile allocation capabilities and a valid allocation context, or use compile-time text or caller-provided storage."
	}
	if missing := a.AllocationCapabilities().Missing; missing != "" {
		reason, repair = a.missingHeapDisplay(missing), unqualifiedHeapHelp
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.StringMaterializationWithoutAllocationContext,
		repair+" try handles failure; it does not supply storage. unsafe does not enable allocation. Existing @noAlloc and ISR restrictions still apply.",
		"%s requires new storage for the resulting string and needs an allocation context, but %s", operation, reason)
}
