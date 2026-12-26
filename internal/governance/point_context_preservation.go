package governance

import (
	"errors"
	"fmt"
	"reflect"
)

// PointContext supplies existing typed inheritance scopes. It is not a global
// validity certificate, source location or operation intent. Before/after values
// may describe a move, or the same location with changed defaults/references.
type PointContext struct {
	Integration Integration
	Fragment    FragmentHeader
	Index       *Index
}

// PreservePointContext returns a detached point with its old effective target
// and references retained under a new context. Target pinning occurs only when
// necessary; missing inherited refs are appended without removing/reordering
// authored point refs. Destination refs may add context. Other fields, including
// identity, history, evidence, optional absence and dependencies, are preserved.
// This neither edits a source/default nor performs a move/reschedule/transaction.
// V2-06 callers must cover every affected existing point unless explicitly
// rescheduling, validate the full candidate and hold the shared writer lease.
// Contract: governance/governance-schema-v2.md §§4.3–4.4,6.1,9–10.
func PreservePointContext(point WorkPoint, before, after PointContext) (WorkPoint, error) {
	target, err := ResolveEffectiveTarget(point, before.Integration, before.Fragment, before.Index)
	if err != nil {
		return WorkPoint{}, fmt.Errorf("previous target: %w", err)
	}
	references, err := ResolveEffectiveReferences(point, before.Integration)
	if err != nil {
		return WorkPoint{}, fmt.Errorf("previous references: %w", err)
	}
	destinationTarget, targetErr := ResolveEffectiveTarget(point, after.Integration, after.Fragment, after.Index)
	if targetErr != nil && !errors.Is(targetErr, ErrTargetUnavailable) {
		return WorkPoint{}, fmt.Errorf("destination target: %w", targetErr)
	}
	destinationRefs, err := ResolveEffectiveReferences(point, after.Integration)
	if err != nil {
		return WorkPoint{}, fmt.Errorf("destination references: %w", err)
	}
	preserved := cloneRecord(point)
	if targetErr != nil || destinationTarget.Version != target.Version {
		preserved.TargetVersion = clonePointer(&target.Version)
	}
	for _, group := range []struct {
		old, current []string
		explicit     *[]string
	}{
		{references.Rules, destinationRefs.Rules, &preserved.Rules}, {references.Code, destinationRefs.Code, &preserved.Code}, {references.Tests, destinationRefs.Tests, &preserved.Tests},
	} {
		for _, reference := range group.old {
			if !containsReference(group.current, reference) {
				*group.explicit = append(*group.explicit, reference)
			}
		}
	}
	if err := ValidatePointContextPreservation(point, preserved, before, after); err != nil {
		return WorkPoint{}, err
	}
	return preserved, nil
}

// ValidatePointContextPreservation re-resolves before/after values, requiring
// exact target identity (including build metadata), all original effective
// references and unchanged non-context fields. It validates preservation only,
// not global registration, state-list movement, effective-reference file
// existence or a deliberate reschedule operation's authorization.
// Contract: governance/governance-schema-v2.md §§4.3–4.4,6.1,9–10.
func ValidatePointContextPreservation(original, candidate WorkPoint, before, after PointContext) error {
	previous, err := ResolveEffectiveTarget(original, before.Integration, before.Fragment, before.Index)
	if err != nil {
		return fmt.Errorf("previous target: %w", err)
	}
	current, err := ResolveEffectiveTarget(candidate, after.Integration, after.Fragment, after.Index)
	if err != nil {
		return fmt.Errorf("destination target: %w", err)
	}
	if current.Version != previous.Version {
		return &Diagnostic{Field: "point.target_version", Message: "context change would reschedule the point's effective target"}
	}
	oldRefs, err := ResolveEffectiveReferences(original, before.Integration)
	if err != nil {
		return err
	}
	newRefs, err := ResolveEffectiveReferences(candidate, after.Integration)
	if err != nil {
		return err
	}
	for _, group := range []struct {
		name         string
		old, current []string
	}{{"rules", oldRefs.Rules, newRefs.Rules}, {"code", oldRefs.Code, newRefs.Code}, {"tests", oldRefs.Tests, newRefs.Tests}} {
		for _, reference := range group.old {
			if !containsReference(group.current, reference) {
				return &Diagnostic{Field: "point." + group.name, Message: fmt.Sprintf("context change loses effective reference %q", reference)}
			}
		}
	}
	unchanged := cloneRecord(original)
	unchanged.TargetVersion = candidate.TargetVersion
	unchanged.Rules, unchanged.Code, unchanged.Tests = candidate.Rules, candidate.Code, candidate.Tests
	if !reflect.DeepEqual(unchanged, candidate) {
		return &Diagnostic{Field: "point", Message: "context preservation changed identity, historical metadata, evidence or other unrelated point facts"}
	}
	return nil
}
