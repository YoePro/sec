package governance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
)

func qualifyPointPreview(name string, preview PointChangePreview) PointChangePreview {
	for i := range preview.Changes {
		preview.Changes[i].Path = path.Join(name, preview.Changes[i].Path)
	}
	for i := range preview.Originals {
		preview.Originals[i].Path = path.Join(name, preview.Originals[i].Path)
	}
	return preview
}

// PreviewWorkspacePointChange reads complete registered sources under one
// shared lease. Evidence and state mutations never migrate legacy data, create
// point IDs or silently alter operational reservations or decision registers.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,9–10.
func PreviewWorkspacePointChange(ctx context.Context, dir string, request PointChangeRequest) (preview PointChangePreview, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return preview, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			preview = PointChangePreview{}
			err = errors.Join(err, closeErr)
		}
	}()
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return preview, err
	}
	preview, err = previewPointChange(ctx, before, request)
	if err != nil {
		return PointChangePreview{}, err
	}
	if _, err := readPointEditAuthorities(ctx, lease, request, preview); err != nil {
		return PointChangePreview{}, err
	}
	return qualifyPointPreview(filepath.Base(filepath.Dir(lease.dir)), preview), nil
}
func readPointWorkspace(ctx context.Context, lease *WorkspaceLease) (*WorkspaceDiscovery, error) {
	root, err := os.OpenRoot(filepath.Dir(lease.dir))
	if err != nil {
		return nil, err
	}
	before, readErr := discoverV2Root(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return nil, err
	}
	return before, nil
}

// StagePointChange guards the entire workspace while writing only the owning
// fragment. Candidate bytes must match the deliberate typed delta; full global
// integrity and origin transitions run before and after installation through
// the existing journal/rollback/recovery engine. Index counters stay unchanged.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,6.3,9–10.
func (lease *WorkspaceLease) StagePointChange(ctx context.Context, request PointChangeRequest) (*StagedWorkspace, PointChangePreview, error) {
	before, preview, authorities, err := lease.planPointChange(ctx, request)
	if err != nil || preview.Unchanged {
		return nil, preview, err
	}
	stage, err := lease.stagePointWorkspace(ctx, before, preview.Changes, authorities)
	if err != nil {
		return nil, PointChangePreview{}, err
	}
	return stage, cloneRecord(preview), nil
}

// stagePointWorkspace is shared by single-point edits and multi-file planning.
// Every candidate is fixed to a prevalidated intended delta; full input and
// global inventory checks run through the same journal/publication protocol.
// Contract: governance/governance-schema-v2.md §§6.1,9–10.
func (lease *WorkspaceLease) stagePointWorkspace(ctx context.Context, before *WorkspaceDiscovery, changes []WorkspaceChange, authorities map[string]fileSnapshot) (*StagedWorkspace, error) {
	ledgerDir := filepath.Dir(lease.dir)
	ledgerName := filepath.Base(ledgerDir)
	originals := map[string][]byte{path.Join(ledgerName, "index.yaml"): bytes.Clone(before.data.IndexSource)}
	for _, source := range before.data.Fragments {
		originals[path.Join(ledgerName, source.Registration.Path)] = bytes.Clone(source.Source)
	}
	expected := map[string][]byte{}
	inputs := []string{}
	for name, data := range originals {
		expected[name] = bytes.Clone(data)
		inputs = append(inputs, name)
	}
	for name, snapshot := range authorities {
		inputs = append(inputs, name)
		if snapshot.exists {
			originals[name] = bytes.Clone(snapshot.data)
			expected[name] = bytes.Clone(snapshot.data)
		}
	}
	sort.Strings(inputs)
	for _, change := range changes {
		expected[change.Path] = bytes.Clone(change.Data)
	}
	names := []string{}
	for name := range expected {
		names = append(names, name)
	}
	sort.Strings(names)
	validate := func(ctx context.Context, candidate CandidateWorkspace) error {
		if !reflect.DeepEqual(candidate.Files(), names) {
			return fmt.Errorf("point mutation candidate inventory changed")
		}
		for _, name := range names {
			actual, err := candidate.ReadFile(name)
			if err != nil {
				return err
			}
			if !bytes.Equal(actual, expected[name]) {
				return fmt.Errorf("%w: point mutation %s", ErrInputChanged, name)
			}
		}
		after := cloneRecord(before.data)
		after.IndexSource, _ = candidate.ReadFile(path.Join(ledgerName, "index.yaml"))
		index, err := ParseV2Index("index.yaml", after.IndexSource)
		if err != nil {
			return err
		}
		after.Index = index.Snapshot()
		for i := range after.Fragments {
			source := &after.Fragments[i]
			source.Source, _ = candidate.ReadFile(path.Join(ledgerName, source.Registration.Path))
		}
		if _, err := ValidateWorkspaceIntegrity(ctx, &WorkspaceDiscovery{data: after}); err != nil {
			return err
		}
		return checkWorkspaceInventory(ctx, ledgerDir, ledgerName, expected, before)
	}
	stage, err := lease.beginStaging(ctx, inputs, changes, validate)
	if err != nil {
		return nil, err
	}
	for _, name := range inputs {
		if source, isAuthority := authorities[name]; isAuthority {
			if !source.equal(stage.inputs[name]) {
				err = fmt.Errorf("%w: reference authority %s", ErrInputChanged, name)
				break
			}
			continue
		}
		if actual := stage.inputs[name]; !actual.exists || !bytes.Equal(actual.data, originals[name]) {
			err = fmt.Errorf("%w: point mutation snapshot %s", ErrInputChanged, name)
			break
		}
	}
	if err == nil {
		err = stage.prepare(ctx)
	}
	if err != nil {
		return nil, errors.Join(err, stage.Abort())
	}
	return stage, nil
}
func (lease *WorkspaceLease) planPointChange(ctx context.Context, request PointChangeRequest) (*WorkspaceDiscovery, PointChangePreview, map[string]fileSnapshot, error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, PointChangePreview{}, nil, fmt.Errorf("point change requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, PointChangePreview{}, nil, err
	}
	before, err := readPointWorkspace(ctx, lease)
	if err != nil {
		return nil, PointChangePreview{}, nil, err
	}
	preview, err := previewPointChange(ctx, before, request)
	if err != nil {
		return nil, PointChangePreview{}, nil, err
	}
	preview = qualifyPointPreview(filepath.Base(filepath.Dir(lease.dir)), preview)
	name := path.Join(filepath.Base(filepath.Dir(lease.dir)), preview.File)
	if len(lease.owner.AffectedFiles) != 1 || lease.owner.AffectedFiles[0] != name {
		return nil, PointChangePreview{}, nil, fmt.Errorf("point change affected files must be exactly %s; target may have moved since preview", name)
	}
	authorities, err := readPointEditAuthorities(ctx, lease, request, preview)
	if err != nil {
		return nil, PointChangePreview{}, nil, err
	}
	return before, preview, authorities, nil
}
