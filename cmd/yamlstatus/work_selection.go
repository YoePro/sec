package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path"
	"path/filepath"

	"sec/internal/governance"
)

const workSelectionUsage = `Select eligible ready work from a complete v2 workspace:
  yamlstatus select [-sequential] [-scope compiler|library|all]
      [-target VERSION|-through VERSION] [-file FRAGMENT] [-id INTEGRATION] [-json]
  yamlstatus select [filters above] -claim -by NAME [-lease 2h] [-write]
All commands accept -dir governance. Selection defaults to random, compiler scope
and all versions. -sequential orders version, priority, prefix and numeric ID.
Blocked, implemented, filtered or actively claimed work is never a fallback.
An empty eligible pool is an explicit successful result with no reservation.
Selection is read-only. -claim previews; -claim -write chooses and reserves
atomically under the shared writer lock. Preview choices are not reserved.
Reservations coordinate only this checkout; v1 is never migrated implicitly.
See V2_SELECTION.md and V2_CLAIMS.md.`

// runWorkSelection adapts the shared ready-work engine without changing legacy
// checklist selection. Only explicit -claim -write can publish a reservation.
// Contract: governance/governance-schema-v2.md §§6.3–6.4,8–10.
func runWorkSelection(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus select", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, workSelectionUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	scope := flags.String("scope", "compiler", "compiler, library or all")
	target := flags.String("target", "", "Exact effective target version")
	through := flags.String("through", "", "Cumulative effective target version")
	file := flags.String("file", "", "Registered fragment path, relative to -dir")
	id := flags.String("id", "", "Exact integration ID")
	sequential := flags.Bool("sequential", false, "Deterministic version/priority/ID order")
	asJSON := flags.Bool("json", false, "Structured selection or claim preview")
	claim := flags.Bool("claim", false, "Also preview a local reservation for the selected point")
	by := flags.String("by", "", "Explicit claimant identity for -claim")
	duration := flags.Duration("lease", 0, "Claim lease duration (default 2h)")
	write := flags.Bool("write", false, "Choose and reserve atomically (requires -claim)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("select accepts no positional arguments")
	}
	if !*claim && (*write || flagWasSet(flags, "by") || flagWasSet(flags, "lease")) {
		return fmt.Errorf("-write, -by and -lease require -claim")
	}
	if *target != "" && *through != "" {
		return fmt.Errorf("-target and -through are mutually exclusive")
	}
	filter := governance.VersionFilter{}
	if *target != "" || *through != "" {
		text := *target
		filter.Mode = governance.ExactVersion
		if text == "" {
			text = *through
			filter.Mode = governance.CumulativeVersions
		}
		version, err := governance.ParseVersion(text)
		if err != nil {
			return err
		}
		filter.Version = &version
	}
	request := governance.SelectionRequest{Filter: filter, Scope: governance.StatisticsScope(*scope), File: *file, IntegrationID: *id, Sequential: *sequential}
	ctx := context.Background()
	if !*claim {
		report, err := governance.SelectWorkspaceWork(ctx, *dir, request)
		if err != nil {
			return err
		}
		return printWorkSelection(out, report, *asJSON)
	}
	claimRequest := governance.SelectionClaimRequest{Selection: request, Claimant: *by, Lease: *duration}
	var preview governance.SelectionClaimPreview
	if !*write {
		var err error
		preview, err = governance.PreviewWorkspaceSelectionClaim(ctx, *dir, claimRequest)
		if err != nil {
			return err
		}
	} else {
		absolute, err := filepath.Abs(*dir)
		if err != nil {
			return err
		}
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "select-and-claim", []string{path.Join(filepath.Base(absolute), governance.ClaimsRelativePath)})
		if err != nil {
			return err
		}
		stage, result, err := lease.StageSelectionClaim(ctx, claimRequest)
		if err != nil {
			return errors.Join(err, lease.Close())
		}
		preview = result
		if stage != nil {
			published, publishErr := stage.Publish(ctx, governance.PublishOptions{})
			if publishErr != nil {
				if !published.Committed && !published.RolledBack && !published.RecoveryRequired {
					publishErr = errors.Join(publishErr, stage.Abort())
				}
				return errors.Join(publishErr, lease.Close())
			}
		}
		if err := lease.Close(); err != nil {
			return err
		}
	}
	diffs := []decisionClosureDiff{}
	if preview.Claim != nil {
		diffs = decisionDiffs(preview.Claim.Originals, preview.Claim.Changes)
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.SelectionClaimPreview
			Diffs []decisionClosureDiff `json:"diffs"`
		}{1, !*write, preview, diffs})
	}
	if err := printWorkSelection(out, preview.Selection, false); err != nil {
		return err
	}
	for _, diff := range diffs {
		if _, err := io.WriteString(out, diff.Diff); err != nil {
			return err
		}
	}
	if preview.Claim == nil {
		return nil
	}
	mode := "Preview reservation"
	if *write {
		mode = "Committed reservation"
	}
	_, err := fmt.Fprintf(out, "%s by %s until %s. Local checkout only.\n", mode, *by, selectionClaimExpiry(preview))
	return err
}

func printWorkSelection(out io.Writer, report governance.WorkSelection, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(report)
	}
	if report.Empty {
		_, err := fmt.Fprintln(out, "No eligible ready work; nothing selected or reserved.")
		return err
	}
	_, err := fmt.Fprintf(out, "%s (%s): %s\n%s / %s; %s; target %s; priority %s; %d eligible.\n", report.Point.ID, report.Mode, report.Point.Description, report.Point.File, report.Point.Integration, report.Point.State, report.Point.EffectiveTarget, report.Point.Priority, report.Eligible)
	return err
}

func selectionClaimExpiry(preview governance.SelectionClaimPreview) string {
	for _, claim := range preview.Claim.After {
		if claim.PointID == preview.Selection.Point.ID {
			return claim.ExpiresAt
		}
	}
	return ""
}
