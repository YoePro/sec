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

// StageClaimChange reuses the shared staged transaction/journal and rollback
// protocol. The actual write set is exactly the local claim file. Full workspace,
// MD pair (including absent archive) and claim fingerprints are guarded inputs;
// neither a filtered snapshot nor a stale preview can authorize publication.
// Contract: governance/governance-schema-v2.md §§8–10.
func (lease *WorkspaceLease) StageClaimChange(ctx context.Context, request ClaimChangeRequest) (*StagedWorkspace, ClaimChangePreview, error) {
	snapshot, preview, err := lease.claimWriteSnapshot(ctx, request)
	if err != nil || preview.Unchanged {
		return nil, preview, err
	}
	return lease.stageClaimPreview(ctx, snapshot, preview)
}

// stageClaimPreview serves explicit claims and atomic ready-work selection with
// one candidate validator, write set and publication/recovery protocol.
// Contract: governance/governance-schema-v2.md §§8–10.
func (lease *WorkspaceLease) stageClaimPreview(ctx context.Context, snapshot *operationalSnapshot, preview ClaimChangePreview) (*StagedWorkspace, ClaimChangePreview, error) {
	name := path.Join(snapshot.ledgerName, ClaimsRelativePath)
	// Only committing an actual change provisions the private operational parent.
	root, err := os.OpenRoot(filepath.Dir(snapshot.ledgerDir))
	if err != nil {
		return nil, ClaimChangePreview{}, err
	}
	mkdirErr := root.Mkdir(path.Dir(name), 0700)
	if mkdirErr == nil {
		mkdirErr = syncRootDirectory(root, snapshot.ledgerName)
	} else if errors.Is(mkdirErr, os.ErrExist) {
		mkdirErr = nil
	}
	if err := errors.Join(mkdirErr, root.Close()); err != nil {
		return nil, ClaimChangePreview{}, err
	}
	inputs := []string{}
	expected := map[string][]byte{}
	for file, original := range snapshot.originals {
		inputs = append(inputs, file)
		if original.exists {
			expected[file] = bytes.Clone(original.data)
		}
	}
	sort.Strings(inputs)
	expected[name] = bytes.Clone(preview.Changes[0].Data)
	names := []string{}
	for file := range expected {
		names = append(names, file)
	}
	sort.Strings(names)
	validate := func(ctx context.Context, candidate CandidateWorkspace) error {
		if !reflect.DeepEqual(candidate.Files(), names) {
			return fmt.Errorf("claim candidate inventory changed")
		}
		for _, file := range names {
			actual, err := candidate.ReadFile(file)
			if err != nil {
				return err
			}
			if !bytes.Equal(actual, expected[file]) {
				return fmt.Errorf("%w: claim candidate %s", ErrInputChanged, file)
			}
		}
		data, err := candidate.ReadFile(name)
		if err != nil {
			return err
		}
		after, err := ParseClaims(name, data, true)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(after.Records(), preview.After) {
			return fmt.Errorf("claim candidate changed the intended operation")
		}
		return snapshot.checkInventory(ctx)
	}
	stage, err := lease.beginStaging(ctx, inputs, preview.Changes, validate)
	if err != nil {
		return nil, ClaimChangePreview{}, err
	}
	for _, file := range inputs {
		if !snapshot.originals[file].equal(stage.inputs[file]) {
			err = fmt.Errorf("%w: claim input %s", ErrInputChanged, file)
			break
		}
	}
	if err == nil {
		err = stage.prepare(ctx)
	}
	if err != nil {
		return nil, ClaimChangePreview{}, errors.Join(err, stage.Abort())
	}
	return stage, cloneRecord(preview), nil
}

// checkInventory guards added/unregistered and disappeared sources using the
// same name-only candidate policy as discovery, without reading Sec sources.
// Contract: governance/governance-schema-v2.md §§3.1,10.
func (s *operationalSnapshot) checkInventory(ctx context.Context) error {
	root, err := os.OpenRoot(s.ledgerDir)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	walkErr := walkV2Candidates(ctx, root.FS(), func(name string) error {
		if _, ok := s.originals[path.Join(s.ledgerName, name)]; !ok {
			return fmt.Errorf("%w: unregistered source %s", ErrInputChanged, name)
		}
		seen[name] = true
		return nil
	})
	if err := errors.Join(walkErr, root.Close()); err != nil {
		return err
	}
	for _, source := range s.discovery.data.Fragments {
		if !seen[source.Registration.Path] {
			return fmt.Errorf("%w: missing source %s", ErrInputChanged, source.Registration.Path)
		}
	}
	return ctx.Err()
}

// claimWriteSnapshot holds the writer through the entire authoritative read.
// Contract: governance/governance-schema-v2.md §§8–10.
func (lease *WorkspaceLease) claimWriteSnapshot(ctx context.Context, request ClaimChangeRequest) (*operationalSnapshot, ClaimChangePreview, error) {
	return lease.planOperationalClaim(ctx, VersionFilter{}, func(snapshot *operationalSnapshot) (ClaimChangePreview, error) { return snapshot.preview(request) })
}

// planOperationalClaim keeps the authorizing snapshot and planner under the
// existing writer lease. All claim producers must declare the identical exact
// write set and retain complete fingerprinted inputs for staged publication.
// Contract: governance/governance-schema-v2.md §§6.4,8–10.
func (lease *WorkspaceLease) planOperationalClaim(ctx context.Context, filter VersionFilter, plan func(*operationalSnapshot) (ClaimChangePreview, error)) (*operationalSnapshot, ClaimChangePreview, error) {
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, ClaimChangePreview{}, fmt.Errorf("claim mutation requires an unused exclusive writer lease")
	}
	name := path.Join(filepath.Base(filepath.Dir(lease.dir)), ClaimsRelativePath)
	if len(lease.owner.AffectedFiles) != 1 || lease.owner.AffectedFiles[0] != name {
		return nil, ClaimChangePreview{}, fmt.Errorf("claim mutation affected files must be exactly %s", name)
	}
	err := lease.checkOwner()
	if err != nil {
		return nil, ClaimChangePreview{}, err
	}
	snapshot, err := readOperationalSnapshot(ctx, lease, filter)
	if err != nil {
		return nil, ClaimChangePreview{}, err
	}
	preview, err := plan(snapshot)
	if err != nil || preview.Unchanged {
		return nil, preview, err
	}
	return snapshot, preview, nil
}
