package sema

// cloneDeferredEffectSummary detaches nested producer facts and call witnesses.
// This preserves may/unknown domains without equating their order with the
// registration-time LIFO schedule or applying effects to ordinary continuation.
// Rules: rules/control-flow/defer.md — §§24,29–30;
// rules/analysis/effect_analysis.md — "Summary may-effects", "Effect causes";
// rules/compiler/semantic_ir.md — §44(2–3).
func cloneDeferredEffectSummary(summary CallableDomainSummary) CallableDomainSummary {
	summary.Effects = append([]SummaryEffect(nil), summary.Effects...)
	summary.UnknownEffects = append([]SummaryEffect(nil), summary.UnknownEffects...)
	for _, causes := range []*[]EffectDomainCause{&summary.DirectCauses, &summary.Causes} {
		detached := make([]EffectDomainCause, len(*causes))
		for i, cause := range *causes {
			detached[i] = cloneDomainCause(cause)
		}
		if *causes != nil {
			*causes = detached
		}
	}
	return summary
}
