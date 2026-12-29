package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"sec/internal/governance"
)

// dispatchMigrationUpdate keeps explicit migration separate from statistics,
// repairs and all ordinary edits. Preview is mandatory before writer acquisition.
// Contract: governance/governance-schema-v2.md §§9–12; plan V2-09/V2-10.
func dispatchMigrationUpdate(flags *flag.FlagSet, dir, reference string, update, write, keepBackups, asJSON bool, out io.Writer) (bool, error) {
	active := false
	flags.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "update", "write", "keep-bak", "repo-ref":
			active = true
		}
	})
	if !active {
		return false, nil
	}
	if !update {
		return true, fmt.Errorf("-write, -keep-bak and -repo-ref require --update")
	}
	var incompatible string
	flags.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "update", "write", "keep-bak", "repo-ref", "dir", "json":
		default:
			incompatible = option.Name
		}
	})
	if incompatible != "" {
		return true, fmt.Errorf("--update cannot be combined with -%s", incompatible)
	}
	if keepBackups && !write {
		return true, fmt.Errorf("-keep-bak requires --update --write")
	}
	ctx := context.Background()
	reference, err := resolveMigrationReference(ctx, dir, reference)
	if err != nil {
		return true, err
	}
	preview, err := governance.PreviewWorkspaceMigration(ctx, dir, reference)
	if err != nil {
		if preview.Report != nil {
			return true, errors.Join(err, printMigrationUpdate(out, preview, governance.PublicationResult{}, asJSON))
		}
		return true, err
	}
	// An output failure must never be followed by an unreviewable write.
	if !asJSON {
		if err := printMigrationUpdate(out, preview, governance.PublicationResult{}, false); err != nil {
			return true, err
		}
	}
	if !write || preview.Unchanged {
		if asJSON {
			return true, printMigrationUpdate(out, preview, governance.PublicationResult{}, true)
		}
		return true, nil
	}
	affected := make([]string, 0, len(preview.Changes))
	for _, change := range preview.Changes {
		affected = append(affected, change.Path)
	}
	lease, err := governance.AcquireWorkspaceWrite(ctx, dir, "schema-v1-to-v2", affected)
	if err != nil {
		return true, err
	}
	stage, current, err := lease.StageMigration(ctx, reference, preview.SnapshotID)
	if err != nil {
		return true, errors.Join(err, lease.Close())
	}
	if stage == nil {
		return true, errors.Join(fmt.Errorf("migration changed since preview"), lease.Close())
	}
	result, publishErr := stage.Publish(ctx, governance.PublishOptions{KeepBackups: keepBackups})
	if publishErr != nil && !result.Committed && !result.RolledBack && !result.RecoveryRequired {
		publishErr = errors.Join(publishErr, stage.Abort())
	}
	if result.Committed && current.Report != nil {
		current.Report.Coverage.InstalledCheck = true
	}
	closeErr := lease.Close()
	return true, errors.Join(publishErr, closeErr, printMigrationUpdate(out, current, result, asJSON))
}

func printMigrationUpdate(out io.Writer, preview governance.MigrationUpdatePreview, result governance.PublicationResult, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			SchemaVersion int                               `json:"schema_version"`
			Kind          string                            `json:"kind"`
			Preview       governance.MigrationUpdatePreview `json:"preview"`
			Publication   governance.PublicationResult      `json:"publication"`
		}{1, "governance-migration-update", preview, result})
	}
	if preview.Unchanged {
		_, err := fmt.Fprintln(out, "Already schema v2: complete workspace validated; no changes.")
		return err
	}
	if result.Committed {
		if result.CleanupPending || result.RecoveryRequired {
			_, err := fmt.Fprintln(out, "Migration committed and installed workspace validated; cleanup requires lock inspection/recovery.")
			return err
		}
		_, err := fmt.Fprintln(out, "Migration committed; installed complete workspace validated.")
		return err
	}
	if result.RecoveryRequired || result.CommitUncertain {
		_, err := fmt.Fprintln(out, "Migration requires lock inspection/recovery; do not retry or remove transaction artifacts.")
		return err
	}
	if result.RolledBack {
		_, err := fmt.Fprintln(out, "Migration failed; all original workspace documents restored.")
		return err
	}
	if preview.Report != nil {
		if err := printMigrationReport(out, preview.Report); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "Migration preview: %d replacement documents; no changes committed. Use --update --write only after review and owner cutover authorization.\n", len(preview.Changes))
	return err
}

func resolveMigrationReference(ctx context.Context, dir, reference string) (string, error) {
	if reference != "" {
		return reference, nil
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return migrationGitReference(ctx, filepath.Dir(absolute))
}
