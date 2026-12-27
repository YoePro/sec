package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// CheckV2WorkspaceDecisionBlockers captures registry, all fragments and both MD
// registers under one compatible reader lease. It cannot combine half-published
// workspace/decision changes from a cooperating writer. The pure snapshot checker
// remains reusable by mutation/readiness consumers. No missing/invalid workspace
// or decision authority becomes a success fallback.
// Contract: governance/governance-schema-v2.md §§6.3,7,9–10.
func CheckV2WorkspaceDecisionBlockers(ctx context.Context, ledgerDir string) (report DecisionBlockerReport, err error) {
	lease, err := AcquireWorkspaceRead(ctx, ledgerDir)
	if err != nil {
		return DecisionBlockerReport{}, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			report = DecisionBlockerReport{}
			err = errors.Join(err, closeErr)
		}
	}()
	ledger, err := os.OpenRoot(filepath.Dir(lease.dir))
	if err != nil {
		return DecisionBlockerReport{}, err
	}
	discovery, readErr := discoverV2Root(ctx, ledger)
	if err := errors.Join(readErr, ledger.Close()); err != nil {
		return DecisionBlockerReport{}, err
	}
	// Validate before touching external registers. The final checker reuses the
	// same complete immutable snapshot; no independent validator is introduced.
	if _, err := ValidateWorkspaceIntegrity(ctx, discovery); err != nil {
		return DecisionBlockerReport{}, err
	}
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return DecisionBlockerReport{}, err
	}
	registers, _, readErr := readDecisionRegisters(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return DecisionBlockerReport{}, err
	}
	return CheckWorkspaceDecisionBlockers(ctx, discovery, registers)
}
