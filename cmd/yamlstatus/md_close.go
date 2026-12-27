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

// runMDClose previews/executes a full-record transfer only after explicit human
// review confirmations. Those confirmations do not claim automated semantic
// proof or compiler completion; no real source rule is inferred by this tool.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func runMDClose(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus md close", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, mdUsage) }
	dir := flags.String("dir", "governance", "Governance directory")
	write := flags.Bool("write", false, "Commit the revalidated complete-record transfer")
	asJSON := flags.Bool("json", false, "Structured preview/result including diffs")
	resolved := flags.Bool("resolved", false, "Confirm review of the owning normative resolution")
	synchronized := flags.Bool("synchronized", false, "Confirm owning rulebooks and affected governance are synchronized")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("md close requires exactly one MD-NNN ID; flags precede it")
	}
	request := governance.DecisionClosureRequest{ID: governance.DecisionID(flags.Arg(0)), NormativeResolutionReviewed: *resolved, DocumentationSynchronized: *synchronized}
	ctx := context.Background()
	if !*write {
		registers, err := governance.ReadDecisionRegisters(ctx, *dir)
		if err != nil {
			return err
		}
		preview, err := registers.PreviewDecisionClosure(request)
		if err != nil {
			return err
		}
		return printDecisionClosure(out, preview, true, *asJSON)
	}
	lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "close-decision", []string{governance.ActiveDecisionsPath, governance.ArchivedDecisionsPath})
	if err != nil {
		return err
	}
	stage, preview, err := lease.StageDecisionClosure(ctx, request)
	if err != nil {
		return errors.Join(err, lease.Close())
	}
	if stage != nil {
		result, publishErr := stage.Publish(ctx, governance.PublishOptions{})
		if publishErr != nil {
			if !result.Committed && !result.RolledBack && !result.RecoveryRequired {
				publishErr = errors.Join(publishErr, stage.Abort())
			}
			return errors.Join(publishErr, lease.Close())
		}
	}
	if err := lease.Close(); err != nil {
		return err
	}
	return printDecisionClosure(out, preview, false, *asJSON)
}

type decisionClosureDiff struct {
	File string `json:"file"`
	Diff string `json:"diff"`
}

func printDecisionClosure(out io.Writer, preview governance.DecisionClosurePreview, dryRun, asJSON bool) error {
	diffs := decisionDiffs(preview.Originals, preview.Changes)
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.DecisionClosurePreview
			Diffs []decisionClosureDiff `json:"diffs"`
		}{1, dryRun, preview, diffs})
	}
	if preview.AlreadyArchived {
		_, err := fmt.Fprintf(out, "%s is already archived; preserved unchanged.\n", preview.ID)
		return err
	}
	for _, change := range diffs {
		if _, err := io.WriteString(out, change.Diff); err != nil {
			return err
		}
	}
	action := "Archived"
	if dryRun {
		action = "Preview: archive"
	}
	if _, err := fmt.Fprintf(out, "%s %s as a full record; compiler implementation completion is not asserted.\n", action, preview.ID); err != nil {
		return err
	}
	if dryRun {
		_, err := fmt.Fprintln(out, "No register data written. Use -write after reviewing the diff.")
		return err
	}
	return nil
}

func decisionDiffs(originals, changes []governance.WorkspaceChange) []decisionClosureDiff {
	diffs := []decisionClosureDiff{}
	for _, change := range changes {
		var original []byte
		for _, before := range originals {
			if before.Path == change.Path {
				original = before.Data
				break
			}
		}
		diffs = append(diffs, decisionClosureDiff{File: change.Path, Diff: unifiedDiff(change.Path, original, change.Data)})
	}
	return diffs
}
