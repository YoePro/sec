package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"sec/internal/governance"
)

// runPointPlanning exposes explicit planning changes; source identity, target
// and reference preservation remain shared engine rules rather than CLI logic.
// Contract: governance/governance-schema-v2.md §§4.3,6.1,9–10.
func runPointPlanning(operation string, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus point "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, pointChangeUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	asJSON := flags.Bool("json", false, "Structured planning preview/result")
	write := flags.Bool("write", false, "Publish the recomputed planning transaction")
	var legacy, inherit bool
	var version, scope, destination string
	if operation == "move" {
		flags.StringVar(&destination, "to", "", "Existing destination integration")
	} else {
		flags.StringVar(&version, "version", "", "Explicit SemVer target/default")
		flags.BoolVar(&inherit, "inherit", false, "Remove authored point/default target and inherit explicitly")
	}
	if operation == "default" {
		flags.StringVar(&scope, "scope", "", "index, fragment or integration")
	} else {
		flags.BoolVar(&legacy, "legacy", false, "Explicit legacy point lookup")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	expected := 1
	if operation == "default" && scope == "index" {
		expected = 0
	}
	if flags.NArg() != expected {
		return fmt.Errorf("point %s requires %d positional targets", operation, expected)
	}
	request := governance.PointPlanningRequest{Operation: operation, Legacy: legacy, Inherit: inherit, Scope: scope, Destination: destination}
	if expected == 1 {
		request.Target = flags.Arg(0)
	}
	if flagWasSet(flags, "version") {
		parsed, err := governance.ParseVersion(version)
		if err != nil {
			return err
		}
		request.Version = &parsed
	}
	ctx := context.Background()
	preview, err := governance.PreviewWorkspacePointPlanning(ctx, *dir, request)
	if err != nil {
		return err
	}
	if *write {
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "point-"+operation, preview.AffectedFiles)
		if err != nil {
			return err
		}
		stage, actual, err := lease.StagePointPlanning(ctx, request)
		if err != nil {
			return errors.Join(err, lease.Close())
		}
		preview = actual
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
			governance.PointPlanningPreview
			Diffs []decisionClosureDiff `json:"diffs"`
		}{1, !*write, preview, diffs})
	}
	for _, diff := range diffs {
		if _, err := io.WriteString(out, diff.Diff); err != nil {
			return err
		}
	}
	mode := "Preview"
	if *write {
		mode = "Committed"
	}
	_, err = fmt.Fprintf(out, "%s %s; %d file(s), %d preserved target pin(s), unchanged=%t.\n", mode, operation, len(preview.Changes), len(preview.PinnedIDs), preview.Unchanged)
	return err
}
