package main

import (
	"maps"
	"slices"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/project"
	"sec/internal/sema"
)

// lspAnalysisChecks are the two editor settings of [analysis] that leave out
// optional bounds or overflow analysis. They change what the editor shows and
// never reach the compiler, whose mandatory checks always apply.
// Rules: rules/projects/projects.md — § 23(5); rules/tooling/lsp.md — § 33(4b).
type lspAnalysisChecks struct {
	Bounds, Overflow bool
}

// analysisChecksForSource reads the settings from the nearest manifest, open
// and unsaved text first. A missing, wrongly typed or unreadable setting
// keeps the analysis on; manifest diagnostics report the wrong type.
// Rules: rules/projects/projects.md — § 23(5); rules/tooling/lsp.md — §§ 33(4b), 33(5).
func analysisChecksForSource(sourcePath string, overlay sourceOverlay) lspAnalysisChecks {
	checks := lspAnalysisChecks{Bounds: true, Overflow: true}
	if sourcePath == "" {
		return checks
	}
	_, text, found := lspProjectManifest(sourcePath, overlay)
	if !found {
		return checks
	}
	document, err := project.ParseManifestDocument(text)
	if err != nil {
		return checks
	}
	analysis, _ := document.Values["analysis"].(map[string]any)
	if value, ok := analysis["bounds_checks"].(bool); ok {
		checks.Bounds = value
	}
	if value, ok := analysis["overflow_checks"].(bool); ok {
		checks.Overflow = value
	}
	return checks
}

// diagnosticRules leaves out the optional overflow warning when overflow
// analysis is off. Mandatory diagnostics ignore the policy.
// Rules: rules/projects/projects.md — § 23(5); rules/tooling/diagnostics.md — § 18.
func (checks lspAnalysisChecks) diagnosticRules(rules diagnostics.RulePolicy) diagnostics.RulePolicy {
	if checks.Overflow {
		return rules
	}
	result := maps.Clone(rules)
	if result == nil {
		result = diagnostics.RulePolicy{}
	}
	result[diagnostics.OperatorIntegerOverflow] = "off"
	return result
}

// shownReasons removes the panic reasons of an analysis that is off. shown is
// false when nothing else can make the operation panic.
// Rules: rules/tooling/lsp.md — § 33(4b).
func (checks lspAnalysisChecks) shownReasons(reasons []diagnostics.PanicReasonID) (rest []diagnostics.PanicReasonID, shown bool) {
	rest = slices.DeleteFunc(slices.Clone(reasons), func(reason diagnostics.PanicReasonID) bool {
		return !checks.Bounds && reason == diagnostics.PanicReasonBoundsFailure ||
			!checks.Overflow && reason == diagnostics.PanicReasonArithmeticOverflow
	})
	return rest, len(rest) > 0 || len(reasons) == 0
}

// effectSummary is the callable's panic summary without the sources of an
// analysis that is off. The compiler's own summary is unchanged.
// Rules: rules/tooling/lsp.md — § 33(4b); rules/errors/panic.md — § 28.
func (checks lspAnalysisChecks) effectSummary(graph *sema.CallGraph, id sema.CallableID) sema.CallableEffectSummary {
	summary := graph.EffectSummary(id)
	if checks.Bounds && checks.Overflow || !summary.MayPanic {
		return summary
	}
	summary.DirectEffects = slices.DeleteFunc(summary.DirectEffects, func(effect sema.EffectSite) bool {
		_, shown := checks.shownReasons(effect.PanicReasonIDs)
		return !shown
	})
	for index := range summary.DirectEffects {
		summary.DirectEffects[index].PanicReasonIDs, _ = checks.shownReasons(summary.DirectEffects[index].PanicReasonIDs)
	}
	causes := []sema.EffectDomainCause{}
	for _, cause := range summary.PanicCauses {
		reasons, shown := checks.shownReasons(cause.Effect.PanicReasonIDs)
		if !shown {
			continue
		}
		effect := *cause.Effect
		effect.PanicReasonIDs = reasons
		cause.Effect = &effect
		causes = append(causes, cause)
	}
	if len(causes) != len(summary.PanicCauses) {
		// The shortest path may lead to a source that is not shown.
		summary.PanicPath = nil
	}
	summary.PanicCauses, summary.MayPanic = causes, len(causes) > 0
	return summary
}

// offLine names the analysis that was left out, or is empty.
// Rules: rules/tooling/lsp.md — § 33(4b).
func (checks lspAnalysisChecks) offLine() string {
	var names []string
	if !checks.Bounds {
		names = append(names, "bounds")
	}
	if !checks.Overflow {
		names = append(names, "overflow")
	}
	if len(names) == 0 {
		return ""
	}
	return "Not shown: " + strings.Join(names, " and ") + " panics, because that analysis is off in `[analysis]`; the compiled program still checks"
}

// noPanicLine is the answer for a callable without a shown panic source. With
// an analysis off it is no proof and says so.
// Rules: rules/tooling/lsp.md — § 33(4b); rules/errors/panic.md — § 28.
func (checks lspAnalysisChecks) noPanicLine(proven string) string {
	if off := checks.offLine(); off != "" {
		return "May panic: `not determined`. " + off
	}
	return proven
}
