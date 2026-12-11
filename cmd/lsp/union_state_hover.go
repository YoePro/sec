package main

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// unionStateHover presents the union state Sema recorded at a binding use:
// a possibly-empty binding (only `is empty` or a match may inspect it), the
// proven active variant with its provenance, or an initialized binding whose
// variant is not proven here. It reads ResolvedUnionStateAt only.
// Rules: rules/declarations/unions.md — §§ 7.1, 8.1, 8.3; rules/tooling/lsp.md — "Hover".
func unionStateHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	state, ok := analyzer.ResolvedUnionStateAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	binding := "`" + state.Binding + "`"
	line := ""
	switch {
	case state.MayBeEmpty:
		line = fmt.Sprintf("- %s may still be empty here (declared at %d:%d without a union value); `empty` is an initialization state, not a variant", binding, state.Declaration.Line, state.Declaration.Column)
	case state.Active != nil:
		line = fmt.Sprintf("- active variant: `%s` (%s)", state.Active.Variant, variantProofText(state.Active))
	default:
		line = fmt.Sprintf("- %s holds a `%s` value; no variant is proven active here", binding, lspTypeName(state.Type))
	}
	return "\n\n**Union state**\n\n" + line
}

// variantProofText names the basis of a proven active variant.
func variantProofText(proof *sema.ResolvedVariantProof) string {
	if proof.Basis == sema.VariantProofStateTest {
		return fmt.Sprintf("from the `is %s` test at %d:%d", proof.Variant, proof.Source.Line, proof.Source.Column)
	}
	return fmt.Sprintf("from its construction at %d:%d", proof.Source.Line, proof.Source.Column)
}

// matchCoverageHover presents the exhaustiveness decision of the match whose
// `match` keyword is under the cursor, from the compiler's match plan: the
// covered declared cases, a catch-all, the reachable empty state and its
// arm, and a reachable-state proof the coverage rests on.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 5, 25A; rules/declarations/unions.md — §§ 10.1–10.4; rules/tooling/lsp.md — "Hover".
func matchCoverageHover(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) string {
	if program == nil || analyzer == nil {
		return ""
	}
	for _, node := range astNodesInProgram(program) {
		match, ok := node.(*ast.MatchExpression)
		if !ok || match.OptionAbsenceTest || !sameSourceToken(match.Token, token) {
			continue
		}
		plan, found := analyzer.ResolvedMatchPlanOf(match)
		if !found {
			return ""
		}
		return matchCoverageText(plan)
	}
	return ""
}

func matchCoverageText(plan sema.ResolvedMatchPlan) string {
	covered := []string{}
	catchAll, emptyArm := false, false
	for _, arm := range plan.Arms {
		if arm.Guarded {
			continue
		}
		switch arm.PatternKind {
		case sema.MatchPatternCatchAll:
			catchAll = true
		case sema.MatchPatternEmptyState:
			emptyArm = true
		case sema.MatchPatternEnumValue:
			covered = append(covered, "`"+arm.EnumCaseName+"`")
		case sema.MatchPatternUnionVariant, sema.MatchPatternResultErrNarrowed, sema.MatchPatternResultErrVariant:
			covered = append(covered, "`"+arm.UnionVariantName+"`")
		case sema.MatchPatternResultOk:
			covered = append(covered, "`Ok`")
		case sema.MatchPatternResultErr:
			covered = append(covered, "`Err`")
		case sema.MatchPatternOptionSome:
			covered = append(covered, "`Some`")
		case sema.MatchPatternOptionNone:
			covered = append(covered, "`None`")
		}
	}
	lines := []string{}
	verdict := "not exhaustive"
	if plan.Exhaustive {
		verdict = "exhaustive"
	}
	subject := fmt.Sprintf("- %s over `%s` (%s subject)", verdict, lspTypeName(plan.SubjectType), plan.SubjectKind)
	lines = append(lines, subject)
	if len(covered) > 0 {
		lines = append(lines, "- unguarded cases: "+strings.Join(covered, ", "))
	}
	if catchAll {
		lines = append(lines, "- an unguarded catch-all covers the remaining cases")
	}
	if plan.EmptyStateReachable {
		if emptyArm {
			lines = append(lines, "- the subject may still be empty; the `empty` arm covers that state")
		} else {
			lines = append(lines, "- the subject may still be empty; no unguarded `empty` arm covers that state")
		}
	}
	if plan.ProvenActive != nil {
		lines = append(lines, fmt.Sprintf("- coverage rests on the proven active variant `%s` of `%s` (%s)", plan.ProvenActive.Variant, plan.ProvenActive.Binding, variantProofText(plan.ProvenActive)))
	}
	return "\n\n**Match coverage**\n\n" + strings.Join(lines, "\n")
}
