package governance

import "context"

const WorkspaceVersionSelectionOnly Coverage = "workspace-version-selection-only"

// VersionFragmentSelection keeps both views using the existing canonical typed
// models. Selected retains every integration and its metadata/header but filters
// all three point lists before consumers derive status/progress. An originally
// empty integration is therefore distinguishable from a filtered-out one.
// Registration retains actual compiler/library scope; no filename inference.
// Contract: governance/governance-schema-v2.md §§6.1–6.2,9.
type VersionFragmentSelection struct {
	Registration FragmentRegistration
	Unfiltered   FragmentSnapshot
	Selected     FragmentSnapshot
}

type VersionQuerySnapshot struct {
	Filter    VersionFilter
	Fragments []VersionFragmentSelection
}

// WorkspaceVersionQuery is immutable derived data, not another persisted state
// model. It certifies workspace integrity, effective targets and version-list
// selection only; status derivation, aggregation, readiness and external
// register checks are separate operations.
type WorkspaceVersionQuery struct {
	integrity  *WorkspaceIntegrity
	data       VersionQuerySnapshot
	targets    map[PointID]EffectiveTarget
	references map[PointID]EffectiveReferences
}

func (query *WorkspaceVersionQuery) Coverage() Coverage {
	if query == nil || query.integrity == nil {
		return ""
	}
	return WorkspaceVersionSelectionOnly
}

func (query *WorkspaceVersionQuery) Snapshot() VersionQuerySnapshot { return cloneRecord(query.data) }

// EffectiveTargetOf can describe any source point, including one excluded by
// the filter, so later reports can explain a future-version dependency. This
// lookup does not imply filter membership, readiness or historical inclusion.
func (query *WorkspaceVersionQuery) EffectiveTargetOf(id PointID) (EffectiveTarget, bool) {
	target, known := query.targets[id]
	return target, known
}

// EffectiveReferencesOf describes additive references for any source point,
// including excluded points. Views are detached and do not imply file existence.
func (query *WorkspaceVersionQuery) EffectiveReferencesOf(id PointID) (EffectiveReferences, bool) {
	refs, known := query.references[id]
	return cloneRecord(refs), known
}

// FilterWorkspaceVersions validates the whole immutable workspace before any
// selection, so filtered-out collisions, cycles, unsupported/mixed data and bad
// counters never become success. It resolves every target through the shared
// resolver and selects only on target, without consulting historical versions.
// No counts/status are derived from the unfiltered set during this operation.
// Contract: governance/governance-schema-v2.md §§2.2,6.1–6.2,9.
func FilterWorkspaceVersions(ctx context.Context, discovery *WorkspaceDiscovery, filter VersionFilter) (*WorkspaceVersionQuery, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normalized, err := filter.normalized()
	if err != nil {
		return nil, err
	}
	integrity, err := ValidateWorkspaceIntegrity(ctx, discovery)
	if err != nil {
		return nil, err
	}
	query := &WorkspaceVersionQuery{integrity: integrity, targets: map[PointID]EffectiveTarget{}, references: map[PointID]EffectiveReferences{}, data: VersionQuerySnapshot{Filter: normalized, Fragments: []VersionFragmentSelection{}}}
	index := &Index{data: discovery.data.Index}
	for _, source := range discovery.data.Fragments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fragment, err := ParseV2Fragment(source.Registration.Path, source.Source, index)
		if err != nil {
			return nil, err
		}
		view := VersionFragmentSelection{Registration: source.Registration, Unfiltered: fragment.Snapshot(), Selected: fragment.Snapshot()}
		for i := range view.Selected.Integrations {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			original := view.Unfiltered.Integrations[i]
			selected := &view.Selected.Integrations[i]
			for _, group := range []struct {
				source   []WorkPoint
				selected *[]WorkPoint
			}{
				{original.Implemented, &selected.Implemented}, {original.Partial, &selected.Partial}, {original.Remaining, &selected.Remaining},
			} {
				*group.selected = []WorkPoint{}
				for _, point := range group.source {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					target, err := ResolveEffectiveTarget(point, original, view.Unfiltered.Header, index)
					if err != nil {
						return nil, err
					}
					query.targets[point.ID] = target
					refs, err := ResolveEffectiveReferences(point, original)
					if err != nil {
						return nil, err
					}
					query.references[point.ID] = refs
					if normalized.matchesKnownTarget(target.Version) {
						*group.selected = append(*group.selected, point)
					}
				}
			}
		}
		query.data.Fragments = append(query.data.Fragments, view)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return query, nil
}
