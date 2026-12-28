package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// readPointEditAuthorities validates newly authored decision/bug references with
// existing paired/independent authorities. Existing untouched history remains
// readable. Unavailable authority is distinct from a confirmed unknown ID, and
// neither is permission to publish a new unverified reference. All inspected
// files become unchanged inputs to the same point transaction.
// Contract: governance/governance-schema-v2.md §§6.3,7,9–10.
func readPointEditAuthorities(ctx context.Context, lease *WorkspaceLease, request PointChangeRequest, preview PointChangePreview) (inputs map[string]fileSnapshot, err error) {
	inputs = map[string]fileSnapshot{}
	if preview.Unchanged || request.Operation != "edit" || request.Edit.Unset {
		return inputs, nil
	}
	field := request.Edit.Field
	if field != "blocked_by_decisions" && field != "bugs" {
		return inputs, nil
	}
	document, err := ParseYAML("point-field.yaml", request.Edit.Value)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			inputs = nil
			err = errors.Join(err, closeErr)
		}
	}()
	if field == "blocked_by_decisions" {
		ids, err := decodeRecord[[]DecisionID](preview.File, document.Root, field)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return inputs, nil
		}
		registers, originals, err := readDecisionRegisters(ctx, root)
		if err != nil {
			return nil, fmt.Errorf("decision authority unavailable/invalid: %w", err)
		}
		for _, id := range ids {
			lookup, err := registers.Lookup(id)
			if err != nil {
				return nil, err
			}
			if lookup.Membership == DecisionUnknown {
				return nil, fmt.Errorf("unknown decision %s; explicit blockers require a known active or archived identity", id)
			}
		}
		return originals, nil
	}
	ids, err := decodeRecord[[]BugID](preview.File, document.Root, field)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return inputs, nil
	}
	source, err := snapshotFile(ctx, root, BugRegistryPath)
	if err != nil {
		return nil, fmt.Errorf("bug authority unavailable; cannot verify new bug references: %w", err)
	}
	if !source.exists {
		return nil, fmt.Errorf("bug authority unavailable; missing %s", BugRegistryPath)
	}
	registry := parseBugRegistry(source.data)
	if registry.state != BugAuthorityAvailable {
		return nil, fmt.Errorf("bug authority invalid; cannot verify new bug references")
	}
	for _, id := range ids {
		if !registry.ids[id] {
			return nil, fmt.Errorf("broken bug reference %s: identity absent from available tracker", id)
		}
	}
	inputs[BugRegistryPath] = source
	return inputs, nil
}
