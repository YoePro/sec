package sema

import "sort"

// deferredOwnershipEnds publishes validated ownership ends belonging to this
// deferred callable, including moves, discard and release. Source keys select
// deterministic diagnostic order; same-site subobjects retain producer order.
// This neither re-walks syntax nor applies the future end to registration flow.
// Nested callable ends remain owned by their own invocation.
// Rules: rules/control-flow/defer.md — §§9–11,24,29–30;
// rules/memory/destruction.md — §6.1(3), §§9–12;
// rules/compiler/semantic_ir.md — §44(2).
func (a *Analyzer) deferredOwnershipEnds(body CallableID) []ResolvedOwnedCleanupCancellation {
	keys := make([]sourceTokenKey, 0, len(a.ownedCleanupCancellations))
	for key := range a.ownedCleanupCancellations {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		l, r := keys[i], keys[j]
		if l.File != r.File {
			return l.File < r.File
		}
		if l.Line != r.Line {
			return l.Line < r.Line
		}
		return l.Column < r.Column
	})
	var ends []ResolvedOwnedCleanupCancellation
	for _, key := range keys {
		for _, end := range a.ResolvedOwnedCleanupCancellationsAt(key.File, key.Line, key.Column) {
			if end.Invocation == body {
				ends = append(ends, end)
			}
		}
	}
	return ends
}

// cloneDeferredOwnershipEnds detaches exact source Places, including projected
// subobjects; an end of one field never becomes cancellation of its whole owner.
// Rules: rules/control-flow/defer.md — §30; rules/memory/destruction.md — §12.
func cloneDeferredOwnershipEnds(ends []ResolvedOwnedCleanupCancellation) []ResolvedOwnedCleanupCancellation {
	if ends == nil {
		return nil
	}
	result := append([]ResolvedOwnedCleanupCancellation(nil), ends...)
	for i := range result {
		result[i].Place = cloneSlicePlanPlace(result[i].Place)
	}
	return result
}
