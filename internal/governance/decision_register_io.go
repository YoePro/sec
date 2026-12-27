package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func readDecisionRegisters(ctx context.Context, root *os.Root) (*DecisionRegisters, map[string]fileSnapshot, error) {
	snapshots := map[string]fileSnapshot{}
	for _, name := range []string{ActiveDecisionsPath, ArchivedDecisionsPath} {
		snapshot, err := snapshotFile(ctx, root, name)
		if err != nil {
			return nil, nil, err
		}
		snapshots[name] = snapshot
	}
	if !snapshots[ActiveDecisionsPath].exists {
		return nil, nil, &Diagnostic{File: ActiveDecisionsPath, Message: "active decision register is missing"}
	}
	registers, err := parseDecisionRegisters(snapshots[ActiveDecisionsPath].data, snapshots[ArchivedDecisionsPath].data, snapshots[ArchivedDecisionsPath].exists)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return registers, snapshots, nil
}

// ReadDecisionRegisters uses the shared read lease for a coherent active/archive
// pair. It requires the actual active schema, preserves missing archive explicitly,
// and never creates register data. The ledger may still be v1; decision schema
// is independent of point schema. Contract: governance/governance-schema-v2.md §§7,10.
func ReadDecisionRegisters(ctx context.Context, ledgerDir string) (registers *DecisionRegisters, err error) {
	lease, err := AcquireWorkspaceRead(ctx, ledgerDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			registers = nil
			err = errors.Join(err, closeErr)
		}
	}()
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(lease.dir)))
	if err != nil {
		return nil, err
	}
	registers, _, readErr := readDecisionRegisters(ctx, root)
	if err := errors.Join(readErr, root.Close()); err != nil {
		return nil, fmt.Errorf("decision register read: %w", err)
	}
	return registers, nil
}
