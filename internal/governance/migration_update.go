package governance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// MigrationUpdatePreview is detached review data, not a publication authority.
// SnapshotID binds the exact sources and bug authority, including absence.
// Originals and Changes use repository-relative paths. Never publish raw diffs
// without applying the same private-root policy as the semantic report.
// Contract: governance/governance-schema-v2.md §§9–12.
type MigrationUpdatePreview struct {
	Unchanged  bool              `json:"unchanged"`
	SnapshotID string            `json:"snapshot_id"`
	Report     *MigrationReport  `json:"report,omitempty"`
	Originals  []WorkspaceChange `json:"-"`
	Changes    []WorkspaceChange `json:"-"`
}

type migrationUpdatePlan struct {
	preview    MigrationUpdatePreview
	inputs     map[string]fileSnapshot
	candidate  *WorkspaceDiscovery
	ledgerDir  string
	ledgerName string
}

// PreviewWorkspaceMigration plans the complete registered v1 upgrade under a
// shared lease. A valid complete v2 workspace is checked and left unchanged;
// mixed/invalid workspaces fail. No candidate files or backups are created.
// Contract: governance/governance-schema-v2.md §§9–12; plan V2-09.
func PreviewWorkspaceMigration(ctx context.Context, dir, reference string) (preview MigrationUpdatePreview, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return preview, err
	}
	defer func() { err = errors.Join(err, lease.Close()) }()
	plan, err := readMigrationUpdatePlan(ctx, lease, reference)
	if plan != nil {
		preview = cloneRecord(plan.preview)
	}
	return preview, err
}

// StageMigration re-reads the complete workspace under exclusive ownership,
// refuses a stale reviewed snapshot, and stages every replacement through the
// common journal/recovery engine. The lease's affected set must be exact.
// A nil stage with Unchanged means a validated v2 no-op, never an implicit repair.
// Contract: governance/governance-schema-v2.md §§9–12; plan V2-09.
func (lease *WorkspaceLease) StageMigration(ctx context.Context, reference, snapshotID string) (*StagedWorkspace, MigrationUpdatePreview, error) {
	lease.mu.Lock()
	if lease.released || lease.owner == nil || lease.owner.Phase != "owned" || lease.staging != nil {
		lease.mu.Unlock()
		return nil, MigrationUpdatePreview{}, fmt.Errorf("migration requires an unused exclusive writer lease")
	}
	err := lease.checkOwner()
	lease.mu.Unlock()
	if err != nil {
		return nil, MigrationUpdatePreview{}, err
	}
	plan, err := readMigrationUpdatePlan(ctx, lease, reference)
	if err != nil {
		return nil, MigrationUpdatePreview{}, err
	}
	if snapshotID == "" || snapshotID != plan.preview.SnapshotID {
		return nil, MigrationUpdatePreview{}, fmt.Errorf("%w: migration preview is stale; review a fresh preview", ErrInputChanged)
	}
	if plan.preview.Unchanged {
		return nil, cloneRecord(plan.preview), nil
	}
	stage, err := lease.stageMigrationPlan(ctx, plan)
	if err != nil {
		return nil, MigrationUpdatePreview{}, err
	}
	return stage, cloneRecord(plan.preview), nil
}

func migrationPrivacyRoots(ledgerDir string) []MigrationReportPrivacyRoot {
	roots := []MigrationReportPrivacyRoot{}
	if checkout := filepath.Dir(ledgerDir); filepath.IsAbs(checkout) && filepath.Clean(checkout) != string(filepath.Separator) {
		roots = append(roots, MigrationReportPrivacyRoot{Name: "SEC_CHECKOUT", Path: checkout})
	}
	return appendMigrationHomeRoot(roots)
}
