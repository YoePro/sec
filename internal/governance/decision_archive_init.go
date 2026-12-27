package governance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

const emptyDecisionArchive = `schema_version: 1
purpose: >-
  Full-record archive of normatively resolved decisions whose owning rulebooks
  and affected governance have been synchronized. Archive membership records
  normative resolution, not compiler implementation completion. Previously
  removed decision history is not reconstructed.
decisions: []
`

type DecisionArchivePreview struct {
	File          string `json:"file"`
	AlreadyExists bool   `json:"already_exists"`
	Content       string `json:"content,omitempty"`
}

// DecisionArchiveInitialization previews the same approved archive shape without
// changing either register. An existing valid archive is a no-op, never cleared.
// Contract: governance/governance-schema-v2.md §7; V2-03 register audit.
func (registers *DecisionRegisters) DecisionArchiveInitialization() (DecisionArchivePreview, error) {
	if registers == nil || registers.active == nil {
		return DecisionArchivePreview{}, fmt.Errorf("validated decision registers are required")
	}
	preview := DecisionArchivePreview{File: ArchivedDecisionsPath, AlreadyExists: registers.archive != nil}
	if !preview.AlreadyExists {
		preview.Content = emptyDecisionArchive
	}
	return preview, nil
}

// StageDecisionArchiveInitialization creates only a missing empty archive under
// an unused exclusive lease affecting exactly that path. Both actual registers
// are inputs. Full schema/identity validation and byte/fingerprint preservation
// run before staging and publication; current active records/high-water marks
// are never rewritten. Abort/Publish/FinishCleanup use the existing transaction
// protocol. An existing archive returns a no-op and nil stage, with the caller
// still responsible for closing its lease. Contract: governance/governance-schema-v2.md §§7,9–10.
func (lease *WorkspaceLease) StageDecisionArchiveInitialization(ctx context.Context) (*StagedWorkspace, DecisionArchivePreview, error) {
	originals, preview, err := lease.planDecisionArchiveInitialization(ctx)
	if err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	if preview.AlreadyExists {
		return nil, preview, nil
	}
	inputs := []string{ArchivedDecisionsPath, ActiveDecisionsPath}
	validate := func(ctx context.Context, candidate CandidateWorkspace) error {
		if !reflect.DeepEqual(candidate.Files(), inputs) {
			return fmt.Errorf("decision archive candidate inventory changed")
		}
		active, err := candidate.ReadFile(ActiveDecisionsPath)
		if err != nil {
			return err
		}
		archive, err := candidate.ReadFile(ArchivedDecisionsPath)
		if err != nil {
			return err
		}
		if !bytes.Equal(active, originals[ActiveDecisionsPath].data) || string(archive) != emptyDecisionArchive {
			return fmt.Errorf("%w: decision archive initialization changed unrelated data", ErrInputChanged)
		}
		if _, err := parseDecisionRegisters(active, archive, true); err != nil {
			return err
		}
		return ctx.Err()
	}
	stage, err := lease.beginStaging(ctx, inputs, []WorkspaceChange{{Path: ArchivedDecisionsPath, Data: []byte(emptyDecisionArchive)}}, validate)
	if err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	for _, name := range inputs {
		original := originals[name]
		if !original.equal(stage.inputs[name]) {
			err = fmt.Errorf("%w: decision register %s", ErrInputChanged, name)
			break
		}
	}
	if err == nil {
		err = stage.prepare(ctx)
	}
	if err != nil {
		return nil, DecisionArchivePreview{}, errors.Join(err, stage.Abort())
	}
	return stage, preview, nil
}

func (lease *WorkspaceLease) planDecisionArchiveInitialization(ctx context.Context) (map[string]fileSnapshot, DecisionArchivePreview, error) {
	if err := ctx.Err(); err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, DecisionArchivePreview{}, fmt.Errorf("archive initialization requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	if !reflect.DeepEqual(lease.owner.AffectedFiles, []string{ArchivedDecisionsPath}) {
		return nil, DecisionArchivePreview{}, fmt.Errorf("archive initialization affects only %s", ArchivedDecisionsPath)
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	registers, snapshots, readErr := readDecisionRegisters(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return nil, DecisionArchivePreview{}, err
	}
	preview, err := registers.DecisionArchiveInitialization()
	return snapshots, preview, err
}
