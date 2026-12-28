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

const pointChangeUsage = `V2 point state and actual verification evidence (flags precede ID):
  yamlstatus point reschedule [-legacy] (-version VERSION|-inherit) ID
  yamlstatus point move [-legacy] -to INTEGRATION ID
  yamlstatus point default -scope index|fragment|integration (-version VERSION|-inherit) [TARGET]
  yamlstatus point show [-legacy] ID
  yamlstatus point new -file FRAGMENT -integration ID -description TEXT [-priority normal] [-expectation TEXT]
  yamlstatus point edit [-legacy] -field FIELD (-value VALUE|-unset) ID
  yamlstatus point comment [-integration|-legacy] -author NAME -text TEXT ID
  yamlstatus point note [-integration|-legacy] -kind general|status|verification -text TEXT ID
  yamlstatus point remove [-legacy] ID
  yamlstatus point verify [-integration|-legacy] [-command TEXT] -result TEXT ID
  yamlstatus point mark-done [-legacy] [-command TEXT] -result TEXT -success ID
  yamlstatus point mark-partial [-legacy] ID
  yamlstatus point reopen [-legacy] ID
All commands accept -dir governance and -json. Mutations preview by default;
add -write to publish. show is read-only and rejects -write.
Verification dates use the actual UTC date; omit -command for manual checks.
-result records an actual check, not a planned command; no command is executed.
-success explicitly attests a fresh successful point-specific completion check;
free-form result text, historical and integration evidence are not inferred proof.
Same-state requests without new evidence are no-ops; use verify to append evidence.
Legacy IDs resolve only with -legacy. No v1 migration or parallel point status.
See V2_POINT_STATE.md.`

// runPointChange delegates all state/evidence rules to the common engine.
// Contract: governance/governance-schema-v2.md §§4.2–4.4,9–10.
func runPointChange(args []string, out, errOut io.Writer) error {
	if len(args) == 0 || args[0] == "-help" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, pointChangeUsage)
		return err
	}
	operation := args[0]
	if operation == "move" || operation == "reschedule" || operation == "default" {
		return runPointPlanning(operation, args[1:], out, errOut)
	}
	if operation == "new" {
		return runPointNew(args[1:], out, errOut)
	}
	if operation == "edit" || operation == "comment" || operation == "note" || operation == "remove" || operation == "show" {
		return runPointAuthoring(operation, args[1:], out, errOut)
	}
	if operation != "verify" && operation != "mark-done" && operation != "mark-partial" && operation != "reopen" {
		return fmt.Errorf("unknown point operation %q", operation)
	}
	flags := flag.NewFlagSet("yamlstatus point "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, pointChangeUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	asJSON := flags.Bool("json", false, "Structured preview/result")
	write := flags.Bool("write", false, "Commit the revalidated mutation")
	legacy := flags.Bool("legacy", false, "Explicit permanent legacy-ID lookup")
	var integration, success bool
	var command, result string
	if operation == "verify" {
		flags.BoolVar(&integration, "integration", false, "Record integration-level evidence")
	}
	if operation == "verify" || operation == "mark-done" {
		flags.StringVar(&command, "command", "", "Command actually run (omit for manual check)")
		flags.StringVar(&result, "result", "", "Actual verification result")
	}
	if operation == "mark-done" {
		flags.BoolVar(&success, "success", false, "Attest fresh successful point verification")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("point %s requires exactly one target ID", operation)
	}
	request := governance.PointChangeRequest{Operation: operation, Target: flags.Arg(0), Legacy: *legacy, Integration: integration, Successful: success, Now: time.Now().UTC()}
	if flagWasSet(flags, "result") || flagWasSet(flags, "command") {
		request.Evidence = &governance.VerificationInput{Result: result}
		if flagWasSet(flags, "command") {
			request.Evidence.Command = &command
		}
	}
	ctx := context.Background()
	preview, err := governance.PreviewWorkspacePointChange(ctx, *dir, request)
	if err != nil {
		return err
	}
	if *write {
		// Re-resolve under the writer lease. A moved target changes the actual write
		// set and is rejected with a fresh-preview diagnostic instead of guessed.
		affected := []string{}
		if len(preview.Changes) > 0 {
			affected = append(affected, preview.Changes[0].Path)
		} else {
			// A no-op still needs its owning fragment in the declared operation scope.
			absolute, err := pointFragmentPath(*dir, preview.File)
			if err != nil {
				return err
			}
			affected = append(affected, absolute)
		}
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "point-"+operation, affected)
		if err != nil {
			return err
		}
		request.Now = time.Now().UTC()
		stage, actual, err := lease.StagePointChange(ctx, request)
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
	return printPointChange(out, preview, *write, *asJSON)
}

func printPointChange(out io.Writer, preview governance.PointChangePreview, write, asJSON bool) error {
	diffs := decisionDiffs(preview.Originals, preview.Changes)
	if asJSON {
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.PointChangePreview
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
	_, err := fmt.Fprintf(out, "%s %s %s; unchanged=%t.\n", mode, preview.Operation, preview.Target, preview.Unchanged)
	return err
}

func pointFragmentPath(dir, file string) (string, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return path.Join(filepath.Base(absolute), file), nil
}
