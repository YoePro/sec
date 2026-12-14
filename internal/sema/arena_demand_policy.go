package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// UpperBoundExceedsBacking compares the represented reservation upper bound
// and known backing extent without asserting a minimum demand or a guarantee.
// Rules: rules/memory/arena.md §114A(2)-(3); P19 §§79–82.
func (s ArenaDemandSummary) UpperBoundExceedsBacking() bool {
	return s.Bytes != nil && s.CapacityBytes != nil && s.Bytes.Cmp(s.CapacityBytes) > 0
}

// reportArenaDemandPolicy reports obstacles already established by the demand
// and backing facts. A finite bound within the extent still needs a complete
// capacity proof, including metadata and any shared-pool obligations.
// Rules: rules/memory/arena.md §114A(1)-(8), (10)-(11); P19 §82.
func (a *Analyzer) reportArenaDemandPolicy(callable string, summary ArenaDemandSummary) {
	facts := a.BoundedMemoryFacts().WithDefault()
	strict := facts.Policy == layout.BoundedMemoryStrict
	if summary.Exceedance != nil {
		a.reportProvenArenaCapacityExceedance(callable, summary)
		return
	}

	var id, reason string
	if strict {
		id = diagnostics.ArenaDemandProofUnavailable
		switch {
		case summary.Kind == "unbounded":
			reason = "the analysis classifies demand as unbounded"
		case summary.Bytes == nil:
			reason = "the analysis has no finite demand bound"
		case summary.CapacityBytes == nil:
			reason = "the analysis has no known backing extent"
		case summary.UpperBoundExceedsBacking():
			reason = "the upper bound exceeds the backing extent, so fit is unproven"
		default:
			return
		}
	} else {
		switch {
		case summary.Kind == "unbounded" && summary.CapacityBytes != nil:
			id = diagnostics.ArenaDemandUnbounded
			reason = "the analysis classifies demand as unbounded for this limited backing"
		case summary.Kind == "unknown" && a.AnalysisDepth() == AnalysisDeep:
			id = diagnostics.ArenaDemandUnknown
			reason = "the analysis has no finite demand bound"
		default:
			return
		}
	}
	details := fmt.Sprintf("Arena domain #%d in %s under %s policy from %s on %s: %s (%s)",
		summary.Domain, callable, facts.Policy, facts.Provenance, a.planSelectionDisplay(), reason, summary.Expression)
	if summary.Bytes != nil {
		details += fmt.Sprintf(". Reservation upper bound including alignment padding: %s bytes", summary.Bytes)
	}
	if summary.CapacityBytes != nil {
		details += fmt.Sprintf(". Known backing extent: %s bytes", summary.CapacityBytes)
	}
	token := summary.Creation
	endLine, endColumn := token.EndPosition()
	diagnostic := Error{
		ID: id, Severity: diagnostics.DefaultSeverity(id), ProofState: diagnostics.ProofUnproven,
		Message: details, File: token.File, Line: token.Line, Column: token.Column,
		EndLine: endLine, EndColumn: endColumn,
	}
	if strict {
		diagnostic.Help = "Establish a finite demand bound and guaranteed capacity for the Arena, including applicable overhead."
		a.appendError(diagnostic)
	} else {
		a.appendWarning(diagnostic)
	}
}

// reportProvenArenaCapacityExceedance projects the independently proven payload
// floor with policy, capacity and source witnesses. Strict errors cannot be
// disabled; the permissive warning uses ordinary advisory configuration.
// Rules: rules/memory/arena.md — §114A(3)–(5),(8); rules/tooling/diagnostics.md — §§8–9,18.
func (a *Analyzer) reportProvenArenaCapacityExceedance(callable string, summary ArenaDemandSummary) {
	facts := a.BoundedMemoryFacts().WithDefault()
	id := diagnostics.ArenaCapacityExceededAdvisory
	if facts.Policy == layout.BoundedMemoryStrict {
		id = diagnostics.ArenaCapacityExceeded
	}
	token := summary.Creation
	endLine, endColumn := token.EndPosition()
	proof := summary.Exceedance
	diagnostic := Error{ID: id, Severity: diagnostics.DefaultSeverity(id), ProofState: diagnostics.ProofInvalid,
		File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn,
		Message: fmt.Sprintf("Arena domain #%d in %s under %s policy from %s on %s: proven capacity exceedance; the allocation success continuation requires at least %s bytes of payload in one epoch, exceeding the %s-byte backing. Alignment and metadata cannot reduce this payload requirement",
			summary.Domain, callable, facts.Policy, facts.Provenance, a.planSelectionDisplay(), proof.PayloadBytes, summary.CapacityBytes),
		Help: "Use larger backing, reduce allocations in the same epoch, or Reset after all dependent references have ended.",
	}
	for _, site := range proof.AllocationSites {
		line, column := site.EndPosition()
		diagnostic.Related = append(diagnostic.Related, RelatedLocation{File: site.File, Line: site.Line, Column: site.Column,
			EndLine: line, EndColumn: column, Label: "allocation contributing to the proven payload requirement"})
	}
	if facts.Policy == layout.BoundedMemoryStrict {
		a.appendError(diagnostic)
	} else {
		a.appendWarning(diagnostic)
	}
}
