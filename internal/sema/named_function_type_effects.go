package sema

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// namedFunctionTypeIntroduction is one explicit conversion of a callable value
// into a named function type whose declared effect guarantees are not already
// carried by the source contract. Proof waits for complete effect summaries.
// Rules: rules/declarations/functions.md — § 25; rules/foundations/attributes.md — § 68(8).
type namedFunctionTypeIntroduction struct {
	Source   lexer.Token
	Target   Type
	Value    string
	Missing  []DeclaredEffectGuarantee
	Identity ResolvedCallableIdentity
	Known    bool
}

// recordNamedFunctionTypeIntroduction retains the introduction obligation of
// a conversion into a named function type. Nominal compatibility admits a
// function value only through such a conversion, so this is the single value
// introduction site; a source whose own declared contract already contains a
// guarantee needs no new proof for it (componentwise strength), and a weaker
// target simply forgets guarantees.
// Rules: rules/declarations/functions.md — § 25 "Callable-contract strength";
// rules/analysis/effect_analysis.md — § 12(6).
func (a *Analyzer) recordNamedFunctionTypeIntroduction(expr ast.Expression, source lexer.Token, value ast.Expression, target Type, valueType Type) {
	if a == nil || expr == nil || value == nil || target.Kind != FunctionType || len(target.FunctionEffectGuarantees) == 0 {
		return
	}
	var missing []DeclaredEffectGuarantee
	for _, required := range target.FunctionEffectGuarantees {
		carried := valueType.Kind == FunctionType && slices.ContainsFunc(valueType.FunctionEffectGuarantees, func(have DeclaredEffectGuarantee) bool {
			return have.Guarantee == required.Guarantee
		})
		if !carried {
			missing = append(missing, required)
		}
	}
	if a.namedFunctionTypeIntroductions == nil {
		a.namedFunctionTypeIntroductions = map[ast.Expression]namedFunctionTypeIntroduction{}
	}
	if len(missing) == 0 {
		delete(a.namedFunctionTypeIntroductions, expr)
		return
	}
	identity, known := a.callableIdentityForExpression(value)
	a.namedFunctionTypeIntroductions[expr] = namedFunctionTypeIntroduction{
		Source: source, Target: target, Value: value.String(), Missing: missing, Identity: identity, Known: known,
	}
}

// validateNamedFunctionTypeIntroductions proves every missing guarantee of
// every introduction from the complete transitive summary of each closed
// callable target, exactly as an explicit attribute on that body is proven.
// An open, unknown or unsummarized target fails: a cast, unsafe context,
// inferred name or declaration without proof cannot establish the contract.
// Rules: rules/declarations/functions.md — § 25; rules/foundations/attributes.md — § 68(8);
// rules/analysis/effect_analysis.md — § 12(6).
func (a *Analyzer) validateNamedFunctionTypeIntroductions() {
	introductions := make([]namedFunctionTypeIntroduction, 0, len(a.namedFunctionTypeIntroductions))
	for _, introduction := range a.namedFunctionTypeIntroductions {
		introductions = append(introductions, introduction)
	}
	slices.SortFunc(introductions, func(left, right namedFunctionTypeIntroduction) int {
		return cmp.Or(cmp.Compare(left.Source.File, right.Source.File), cmp.Compare(left.Source.Line, right.Source.Line), cmp.Compare(left.Source.Column, right.Source.Column))
	})
	for _, introduction := range introductions {
		for _, guarantee := range introduction.Missing {
			callable, failure, failed := a.namedFunctionTypeIntroductionFailure(introduction, guarantee.Guarantee)
			if failed {
				a.reportNamedFunctionTypeIntroductionFailure(introduction, guarantee, callable, failure)
			}
		}
	}
}

// namedFunctionTypeIntroductionFailure returns the first target that does not
// prove the guarantee. Only a closed target set without an open contract is
// provable; a capturing closure's body summary includes its invocation and
// environment-access effects, never construction or destruction.
// Rules: rules/declarations/functions.md — § 25; rules/analysis/closure_analysis.md — "Soundness of target sets".
func (a *Analyzer) namedFunctionTypeIntroductionFailure(introduction namedFunctionTypeIntroduction, guarantee Guarantee) (string, interfaceEffectFailure, bool) {
	targets := introduction.Identity.Targets
	if !introduction.Known || !targets.IsClosed || targets.HasOpenContract || len(targets.KnownTargets) == 0 {
		return "", interfaceEffectFailure{kind: "unknown callable target", unknown: true,
			help: "The converted value's callable targets are not known here, so the guarantee cannot be proven. Convert a named function or closure directly, or a value whose own function type already declares @" + string(guarantee) + "."}, true
	}
	for _, body := range targets.KnownTargets {
		id, exists := a.callGraph.bodyNodes[body]
		if !exists {
			return "", interfaceEffectFailure{kind: "unknown effect behavior", unknown: true,
				help: "The compiler has no effect facts for this callable, so it cannot prove the guarantee."}, true
		}
		if failure, failed := a.callableEffectGuaranteeFailure(id, guarantee); failed {
			name := string(id)
			if node, found := a.callGraph.Node(id); found {
				name = node.Name
			}
			return name, failure, true
		}
	}
	return "", interfaceEffectFailure{}, false
}

// reportNamedFunctionTypeIntroductionFailure uses the existing guarantee
// diagnostic class and relates the type's declaring attribute.
// Rules: rules/foundations/attributes.md — § 68(8); rules/declarations/functions.md — § 25.
func (a *Analyzer) reportNamedFunctionTypeIntroductionFailure(introduction namedFunctionTypeIntroduction, guarantee DeclaredEffectGuarantee, callable string, failure interfaceEffectFailure) {
	typeName := typeDisplayName(introduction.Target)
	message := fmt.Sprintf("value %s introduced into function type %s does not satisfy @%s", introduction.Value, typeName, guarantee.Guarantee)
	if callable != "" {
		message += fmt.Sprintf(": %s has reachable %s", callable, failure.kind)
	} else {
		message += ": " + failure.kind
	}
	chain := make([]string, 0, len(failure.path))
	for _, step := range failure.path {
		if node, exists := a.callGraph.Node(step); exists {
			chain = append(chain, node.Name)
		}
	}
	if len(chain) > 0 {
		message += " via " + strings.Join(chain, " -> ")
	}
	if failure.site.Line > 0 && failure.site.Column > 0 {
		message += "; introduced at " + formatLocation(failure.site.File, failure.site.Line, failure.site.Column)
	}
	help := "Function type " + typeName + " promises @" + string(guarantee.Guarantee) + " for every invocation through it, so every value converted into it must prove the guarantee. Remove the effect from the callable, or convert to a function type without this guarantee."
	if failure.help != "" {
		help += " " + failure.help
	}
	id := diagnostics.NoAllocViolation
	switch guarantee.Guarantee {
	case GuaranteeNoPanic:
		id = diagnostics.NoPanicViolation
	case GuaranteeNoBlock:
		id = diagnostics.NoBlockViolation
	}
	state := diagnostics.ProofInvalid
	if failure.unknown {
		state = diagnostics.ProofUnproven
	}
	before := len(a.errors)
	a.addErrorAtTokenWithMetadataAndPrevious(introduction.Source, guarantee.Token, id, help, "%s", message)
	if len(a.errors) > before {
		a.errors[len(a.errors)-1].ProofState = state
		a.errors[len(a.errors)-1].RelatedLabel = "function type guarantee"
	}
}
