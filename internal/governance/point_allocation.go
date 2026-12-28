package governance

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// PointAllocationRequest creates a new remaining point with optional priority
// and an explicit expectation. Its identity,
// origin counter and actual UTC creation date are generated here, not supplied.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,9.
type PointAllocationRequest struct {
	Fragment, IntegrationID, Description string
	Position                             int // Zero appends; otherwise a 1-based insertion position.
	Priority                             *Priority
	Expectation                          *string
	Clock                                func() time.Time
}

type PointAllocationPreview struct {
	ID                           PointID
	Created                      Date
	PreviousCounter, NextCounter PositiveInteger
	Changes                      []WorkspaceChange
	Originals                    []WorkspaceChange
}

type pointAllocationPlan struct {
	ledgerDir, ledgerName string
	request               PointAllocationRequest
	before                *WorkspaceDiscovery
	origins               *WorkspaceOriginIndex
	preview               PointAllocationPreview
	inputs                []string
	expected              map[string][]byte
}

// StagePointAllocation requires an existing unused exclusive writer lease whose
// affected files are exactly the repository-relative index and target fragment.
// It reads complete discovery under that lease, then reuses shared staging and
// publication. Neither original changes during preparation. Preview IDs remain
// tentative until Publish durably commits. Use the returned stage's existing
// Abort/Publish/FinishCleanup protocol, then Close the caller-owned lease.
// Errors leave lease/recovery ownership with the caller, as StageWorkspace does.
// Contract: governance/governance-schema-v2.md §§3.1,4.2–4.3,9–10; plan V2-04.
func (lease *WorkspaceLease) StagePointAllocation(ctx context.Context, request PointAllocationRequest) (*StagedWorkspace, PointAllocationPreview, error) {
	plan, err := lease.planPointAllocation(ctx, request)
	if err != nil {
		return nil, PointAllocationPreview{}, err
	}
	stage, err := lease.beginStaging(ctx, plan.inputs, plan.preview.Changes, plan.validate)
	if err != nil {
		return nil, PointAllocationPreview{}, err
	}
	// Staging snapshots must still match discovery, including the files being
	// replaced: their candidate bytes alone cannot detect an intervening edit.
	err = plan.checkOriginalSnapshots(stage)
	if err == nil {
		err = stage.prepare(ctx)
	}
	if err != nil {
		return nil, PointAllocationPreview{}, errors.Join(err, stage.Abort())
	}
	return stage, cloneRecord(plan.preview), nil
}

func (lease *WorkspaceLease) planPointAllocation(ctx context.Context, request PointAllocationRequest) (*pointAllocationPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		return nil, fmt.Errorf("allocation requires an unused exclusive writer lease")
	}
	if err := lease.checkOwner(); err != nil {
		return nil, err
	}
	plan, err := planPointAllocationSnapshot(ctx, filepath.Dir(lease.dir), request)
	if err != nil {
		return nil, err
	}
	indexPath, fragmentPath := path.Join(plan.ledgerName, "index.yaml"), path.Join(plan.ledgerName, request.Fragment)
	if len(lease.owner.AffectedFiles) != 2 || !slices.Contains(lease.owner.AffectedFiles, indexPath) || !slices.Contains(lease.owner.AffectedFiles, fragmentPath) {
		return nil, fmt.Errorf("allocation affected files must be exactly %s and %s", indexPath, fragmentPath)
	}
	return plan, nil
}

// planPointAllocationSnapshot supplies the same ID/counter/candidate plan to
// read-only previews and writer-owned creation, without consuming preview IDs.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,9–10.
func planPointAllocationSnapshot(ctx context.Context, ledgerDir string, request PointAllocationRequest) (*pointAllocationPlan, error) {
	if problem := v2FragmentPathProblem(request.Fragment); problem != "" {
		return nil, fmt.Errorf("allocation fragment: %s", problem)
	}
	if strings.TrimSpace(request.IntegrationID) == "" || strings.TrimSpace(request.Description) == "" {
		return nil, fmt.Errorf("allocation requires nonempty integration ID and description")
	}
	ledgerName := filepath.Base(ledgerDir)
	indexPath := path.Join(ledgerName, "index.yaml")
	root, err := os.OpenRoot(ledgerDir)
	if err != nil {
		return nil, err
	}
	before, readErr := discoverV2Root(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return nil, err
	}
	integrity, err := ValidateWorkspaceIntegrity(ctx, before)
	if err != nil {
		return nil, err
	}
	origins := integrity.origins
	var registration *FragmentRegistration
	for i := range before.data.Index.Fragments {
		current := &before.data.Index.Fragments[i]
		if current.Path == request.Fragment {
			registration = current
			break
		}
	}
	if registration == nil {
		return nil, fmt.Errorf("allocation fragment is not registered: %s", request.Fragment)
	}
	location, exists := origins.identities.Integration(request.IntegrationID)
	if !exists || location.File != request.Fragment {
		return nil, fmt.Errorf("allocation integration %s is not owned by %s", request.IntegrationID, request.Fragment)
	}
	number := registration.NextPointID.String()
	padded := number
	if len(padded) < 6 {
		padded = strings.Repeat("0", 6-len(padded)) + padded
	}
	id, err := ParsePointID(registration.PointPrefix + "-" + padded)
	if err != nil {
		return nil, err
	}
	if _, exists := origins.identities.Point(id); exists {
		return nil, fmt.Errorf("allocation ID %s is already issued; no automatic renumbering", id)
	}
	if _, legacy, exists := origins.identities.Legacy(id.String()); exists {
		return nil, originError(legacy, fmt.Sprintf("allocation ID %s conflicts with a permanent legacy alias; no automatic skipping or renumbering", id))
	}
	next, _ := new(big.Int).SetString(number, 10)
	next.Add(next, big.NewInt(1))
	now := time.Now()
	if request.Clock != nil {
		now = request.Clock()
	}
	if now.IsZero() || now.UTC().Year() < 1 || now.UTC().Year() > 9999 {
		return nil, fmt.Errorf("actual creation clock is required")
	}
	request = cloneRecord(request)
	plan := &pointAllocationPlan{ledgerDir: ledgerDir, ledgerName: ledgerName, request: request, before: before, origins: origins, expected: map[string][]byte{},
		preview: PointAllocationPreview{ID: id, Created: Date{text: now.UTC().Format("2006-01-02")}, PreviousCounter: registration.NextPointID, NextCounter: PositiveInteger{decimal: next.String()}}}
	changes, err := plan.editDocuments()
	if err != nil {
		return nil, err
	}
	plan.preview.Changes = changes
	plan.preview.Originals = []WorkspaceChange{{Path: indexPath, Data: append([]byte{}, before.data.IndexSource...)}}
	for _, source := range before.data.Fragments {
		if source.Registration.Path == request.Fragment {
			plan.preview.Originals = append(plan.preview.Originals, WorkspaceChange{Path: path.Join(ledgerName, request.Fragment), Data: append([]byte{}, source.Source...)})
		}
	}

	plan.expected[indexPath] = before.data.IndexSource
	for _, source := range before.data.Fragments {
		plan.expected[path.Join(ledgerName, source.Registration.Path)] = source.Source
	}
	for _, change := range changes {
		plan.expected[change.Path] = change.Data
	}
	for name := range plan.expected {
		plan.inputs = append(plan.inputs, name)
	}
	sort.Strings(plan.inputs)
	return plan, nil
}

// PreviewWorkspacePointAllocation validates a complete read-only candidate.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,9–10.
func PreviewWorkspacePointAllocation(ctx context.Context, dir string, request PointAllocationRequest) (preview PointAllocationPreview, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return preview, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			preview = PointAllocationPreview{}
			err = errors.Join(err, closeErr)
		}
	}()
	plan, err := planPointAllocationSnapshot(ctx, filepath.Dir(lease.dir), request)
	if err != nil {
		return preview, err
	}
	if err := plan.validate(ctx, CandidateWorkspace{files: plan.expected}); err != nil {
		return preview, err
	}
	return cloneRecord(plan.preview), nil
}
func (plan *pointAllocationPlan) allocatedPoint() WorkPoint {
	return WorkPoint{ID: plan.preview.ID, Description: plan.request.Description, Created: &plan.preview.Created, Priority: clonePointer(plan.request.Priority), Expectation: clonePointer(plan.request.Expectation)}
}
