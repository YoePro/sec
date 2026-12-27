package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"sec/internal/governance"
)

// runMDChange accepts a complete record as deliberate authored input, validates
// through the shared engine and previews before explicit transactional write.
// No operation infers normative resolution or edits archived history.
// Contract: governance/governance-schema-v2.md §§7,9–10.
func runMDChange(operation string, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus md "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, mdUsage) }
	dir := flags.String("dir", "governance", "Governance directory")
	asJSON := flags.Bool("json", false, "Structured preview/result")
	write := flags.Bool("write", false, "Commit the revalidated mutation")
	file := flags.String("record", "", "One complete decision record YAML file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	expected := 0
	if operation == "edit" {
		expected = 1
	}
	if *file == "" || flags.NArg() != expected {
		return fmt.Errorf("md %s requires -record FILE and %d positional IDs", operation, expected)
	}
	source, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	record, err := governance.ParseDecisionRecord(filepath.Base(*file), source)
	if err != nil {
		return err
	}
	id := record.ID
	if operation == "edit" {
		id = governance.DecisionID(flags.Arg(0))
	}
	request := governance.DecisionChangeRequest{Operation: operation, ID: id, Record: record}
	ctx := context.Background()
	if !*write {
		registers, err := governance.ReadDecisionRegisters(ctx, *dir)
		if err != nil {
			return err
		}
		preview, err := registers.PreviewDecisionChange(request)
		if err != nil {
			return err
		}
		return printMDChange(out, preview, true, *asJSON)
	}
	lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "md-"+operation, []string{governance.ActiveDecisionsPath})
	if err != nil {
		return err
	}
	stage, preview, err := lease.StageDecisionChange(ctx, request)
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
	return printMDChange(out, preview, false, *asJSON)
}

func printMDChange(out io.Writer, preview governance.DecisionChangePreview, dryRun, asJSON bool) error {
	diffs := decisionDiffs(preview.Originals, preview.Changes)
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.DecisionChangePreview
			Diffs []decisionClosureDiff `json:"diffs"`
		}{1, dryRun, preview, diffs})
	}
	for _, diff := range diffs {
		if _, err := io.WriteString(out, diff.Diff); err != nil {
			return err
		}
	}
	if preview.Unchanged {
		_, err := fmt.Fprintf(out, "%s unchanged; no data written.\n", preview.ID)
		return err
	}
	mode := "Committed"
	if dryRun {
		mode = "Preview"
	}
	_, err := fmt.Fprintf(out, "%s: %s %s; only active register data is affected.\n", mode, preview.Operation, preview.ID)
	return err
}
