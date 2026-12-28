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
	"time"

	"sec/internal/governance"
)

const claimsUsage = `Local v2 work reservations (flags precede positional IDs):
  yamlstatus claims list [-active] [-dir governance] [-json]
  yamlstatus claims claim [-lease 2h] [-force] -by NAME [-write] ID
  yamlstatus claims renew [-lease 2h] -by NAME [-write] ID
  yamlstatus claims release [-force] -by NAME [-write] ID
  yamlstatus claims recover-expired [-write]
All commands accept -dir and -json. Mutations preview by default.
Times are UTC; expiry is exact and independent of agent credits.
Force is a visible operator override. Claims reserve this checkout only.
Use yamlstatus select for ready-work selection and atomic reservations.
See V2_CLAIMS.md and V2_SELECTION.md.`

func runClaims(args []string, out, errOut io.Writer) error {
	if len(args) == 0 || args[0] == "-help" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, claimsUsage)
		return err
	}
	operation := args[0]
	if operation != "list" && operation != "claim" && operation != "renew" && operation != "release" && operation != "recover-expired" {
		return fmt.Errorf("unknown claims operation %q", operation)
	}
	flags := flag.NewFlagSet("yamlstatus claims "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, claimsUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	asJSON := flags.Bool("json", false, "Structured result")
	var active, write, force bool
	var by string
	var duration time.Duration
	if operation == "list" {
		flags.BoolVar(&active, "active", false, "Only time-live reservations")
	} else {
		flags.BoolVar(&write, "write", false, "Commit the revalidated mutation")
		if operation != "recover-expired" {
			flags.StringVar(&by, "by", "", "Explicit claimant identity")
		}
		if operation == "claim" || operation == "release" {
			flags.BoolVar(&force, "force", false, "Explicit override of another/live reservation")
		}
		if operation == "claim" || operation == "renew" {
			flags.DurationVar(&duration, "lease", 0, "Positive lease duration (default 2h)")
		}
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	expected := 1
	if operation == "list" || operation == "recover-expired" {
		expected = 0
	}
	if flags.NArg() != expected {
		return fmt.Errorf("claims %s requires %d positional IDs", operation, expected)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	if operation == "list" {
		result, err := governance.ListWorkspaceClaims(ctx, *dir, now, active)
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(out).Encode(result)
		}
		if len(result.Claims) == 0 {
			_, err = fmt.Fprintln(out, "No matching local claims.")
			return err
		}
		for _, c := range result.Claims {
			if _, err = fmt.Fprintf(out, "%s by %s claimed %s expires %s active=%t target=%s clock_before_claim=%t\n", c.PointID, c.Claimant, c.ClaimedAt, c.ExpiresAt, c.Active, c.TargetState, c.ClockBeforeClaim); err != nil {
				return err
			}
		}
		return nil
	}
	request := governance.ClaimChangeRequest{Operation: operation, Claimant: by, Now: now, Lease: duration, Force: force}
	if expected == 1 {
		request.PointID = flags.Arg(0)
	}
	var preview governance.ClaimChangePreview
	if !write {
		var err error
		preview, err = governance.PreviewWorkspaceClaim(ctx, *dir, request)
		if err != nil {
			return err
		}
	} else {
		absolute, err := filepath.Abs(*dir)
		if err != nil {
			return err
		}
		name := path.Join(filepath.Base(absolute), governance.ClaimsRelativePath)
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "claims-"+operation, []string{name})
		if err != nil {
			return err
		}
		request.Now = time.Now().UTC()
		stage, result, err := lease.StageClaimChange(ctx, request)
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
	diffs := decisionDiffs(preview.Originals, preview.Changes)
	if *asJSON {
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.ClaimChangePreview
			Diffs []decisionClosureDiff `json:"diffs"`
		}{1, !write, preview, diffs})
	}
	for _, diff := range diffs {
		if _, err := io.WriteString(out, diff.Diff); err != nil {
			return err
		}
	}
	mode := "Preview"
	if write {
		mode = "Committed"
	}
	_, err := fmt.Fprintf(out, "%s %s at %s; unchanged=%t. Local checkout only.\n", mode, operation, preview.ObservedAt, preview.Unchanged)
	return err
}

const readyUsage = `yamlstatus ready [-dir governance] [-scope compiler|library|all] [-target VERSION|-through VERSION] [-json]
Read-only complete-v2 readiness: unfinished work, completed hard dependencies,
archived explicit MD blockers, and no active local claim. All selected points
include explicit blocked reasons. Defaults to compiler scope and all versions.
This command does not select or reserve work; legacy data is not migrated.`

func runReady(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus ready", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, readyUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	scope := flags.String("scope", "compiler", "compiler, library or all")
	target := flags.String("target", "", "Exact effective target version")
	through := flags.String("through", "", "Cumulative effective target version")
	asJSON := flags.Bool("json", false, "Structured readiness report")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("ready accepts no positional arguments")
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
	report, err := governance.ReadWorkspaceReadiness(context.Background(), *dir, filter, governance.StatisticsScope(*scope), time.Now().UTC())
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(report)
	}
	if _, err := fmt.Fprintf(out, "Readiness (%s, %s): %d ready, %d blocked.\n", report.Scope, report.FilterMode, report.Ready, report.Blocked); err != nil {
		return err
	}
	for _, point := range report.Points {
		if _, err := fmt.Fprintf(out, "%s %s target=%s ready=%t", point.ID, point.State, point.EffectiveTarget, point.Ready); err != nil {
			return err
		}
		for _, reason := range point.Reasons {
			if reason.Claim != nil {
				if _, err := fmt.Fprintf(out, " [claim by %s until %s]", reason.Claim.Claimant, reason.Claim.ExpiresAt); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(out, " [%s %s %s]", reason.Kind, reason.Reference, reason.State); err != nil {
				return err
			}
		}
		if len(point.FutureDependencies) > 0 {
			if _, err := fmt.Fprintf(out, " future-target dependencies=%v", point.FutureDependencies); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
	}
	return nil
}
