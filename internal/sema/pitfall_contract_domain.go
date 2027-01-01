package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// contractTypeMismatch is a rejected use of a value where another type is
// required, kept to explain it with the contracts of the two types.
// Rules: rules/analysis/pitfall_analysis.md — §§ 48, 76(5).
type contractTypeMismatch struct{ target, source Type }

// recordContractTypeMismatch makes the error just reported for root the owner of
// an incompatibility between two contract domains.
// Rules: rules/analysis/pitfall_analysis.md — §§ 48, 76(2), 76(5).
func (a *Analyzer) recordContractTypeMismatch(root ast.Expression, target, source Type, before int) {
	if len(a.errors) <= before || parameterUsageNodeIsNil(root) || !hasContracts(target) || !source.Named {
		return
	}
	if a.contractTypeMismatches == nil {
		a.contractTypeMismatches = map[ast.Expression]contractTypeMismatch{}
	}
	a.contractTypeMismatches[root] = contractTypeMismatch{target: target, source: source}
	a.pitfallDiagnosticOwners[pitfallRootCause{sourceTokenLocation(expressionToken(root)), contractDomainRule}] = len(a.errors) - 1
}

const contractDomainRule = "contract-domain"

// inspectContractDomains reports a checked conversion no source value can pass,
// and explains a rejected assignment whose types have no value in common. It
// reads resolved facts only: every check stays, a handled failure stays legal
// and no edit is offered.
// Rules: rules/analysis/pitfall_analysis.md — § 76.
func (b *pitfallBuilder) inspectContractDomains(expression ast.Expression) {
	if mismatch, rejected := b.analyzer.contractTypeMismatches[expression]; rejected {
		b.reportDisjointDomains(expression, mismatch.source, mismatch.target, PitfallProvenInvalid,
			"so an explicit conversion could not succeed either")
		return
	}
	call, ok := expression.(*ast.CallExpression)
	if !ok {
		return
	}
	plan, ok := b.analyzer.resolvedNamedContractConversions[call]
	if !ok || len(call.Arguments) != 1 {
		return
	}
	// A known value already has its own verdict.
	decided := len(plan.ContractProofs) != 0
	for _, proof := range plan.ContractProofs {
		decided = decided && (proof.Class == ContractProvenTrue || proof.Class == ContractProvenFalse)
	}
	if decided {
		return
	}
	if _, constant := b.analyzer.integerConstantValue(call.Arguments[0]); constant {
		return
	}
	b.reportDisjointDomains(expression, plan.SourceType, plan.TargetType, PitfallLikelyMistake,
		"so this conversion fails for every value")
}

// reportDisjointDomains adds the finding when the two domains are disjoint.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(3), 76(5).
func (b *pitfallBuilder) reportDisjointDomains(expression ast.Expression, source, target Type, class PitfallClassification, consequence string) {
	if b.analyzer.relateContractDomains(source, target) != ContractDomainDisjoint {
		return
	}
	from, _ := b.analyzer.contractDomainOf(source)
	to, _ := b.analyzer.contractDomainOf(target)
	token := expressionToken(expression)
	evidence := func(typ Type, domain contractDomain) PitfallEvidence {
		at := lexer.Token{}
		if len(domain.contracts) != 0 {
			at = contractSource(domain.contracts[0])
		}
		if !validDefinitionToken(at) {
			at = token
		}
		return PitfallEvidence{Strength: PitfallEvidenceProof, Fact: typeDisplayName(typ) + " admits " + domain.describe(), Source: at}
	}
	b.add(PitfallFinding{
		Rule:           PitfallDisjointContractDomains,
		Family:         PitfallContractDomains,
		Classification: class,
		Confidence:     PitfallConfidenceProven,
		Subject:        PitfallSubject{Expression: expression.String(), Source: token},
		EvidenceFor: []PitfallEvidence{
			evidence(source, from), evidence(target, to),
			{Strength: PitfallEvidenceProof, Fact: "no value satisfies both, " + consequence, Source: token},
		},
		OwningRule: contractDomainRule,
	})
}
