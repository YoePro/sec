package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"sec/internal/governance"
)

const lockUsage = `Usage: yamlstatus lock status|recover|release [-dir governance] [-json] [-write]
  status   Inspect live leases, owner, phase, affected files and recovery action.
  recover  Preview safe recovery; -write executes the rechecked action.
  release  Preview release of a verified untouched owner; -write executes it.
Active leases are never stolen. Ambiguous/corrupt evidence is preserved.
Committed transactions finish cleanup; uncommitted ones roll back.
Flags follow the operation. Status is read-only and rejects -write.`

// runLock exposes only operational lock inspection/recovery; it does not enable
// v2 ledger mutation or perform any migration. Preview never modifies files.
// Contract: governance/governance-schema-v2.md §§9–10.
func runLock(args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", lockUsage)
	}
	if args[0] == "-h" || args[0] == "-help" || args[0] == "--help" {
		_, err := fmt.Fprintln(errOut, lockUsage)
		return err
	}
	operation := args[0]
	if operation != "status" && operation != "recover" && operation != "release" {
		return fmt.Errorf("unknown lock operation %q\n%s", operation, lockUsage)
	}
	flags := flag.NewFlagSet("yamlstatus lock "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, lockUsage); flags.PrintDefaults() }
	dir := flags.String("dir", "governance", "Governance directory")
	jsonOutput := flags.Bool("json", false, "Print structured lock status/result")
	write := flags.Bool("write", false, "Execute recovery/release instead of preview")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || (operation == "status" && *write) {
		return fmt.Errorf("invalid lock arguments\n%s", lockUsage)
	}
	ctx := context.Background()
	if operation == "status" || !*write {
		status, err := governance.InspectWorkspaceLock(ctx, *dir)
		if err != nil {
			return err
		}
		if operation == "release" && status.Action != "none" && status.Action != "release" {
			status.Problems = append(status.Problems, "release refuses incomplete work; use lock recover")
			status.Action = "none"
		}
		if *jsonOutput {
			return json.NewEncoder(out).Encode(struct {
				SchemaVersion int  `json:"schema_version"`
				Preview       bool `json:"preview"`
				governance.WorkspaceLockStatus
			}{1, operation != "status", status})
		}
		var report strings.Builder
		fmt.Fprintf(&report, "Lock: %s; action: %s; active: %t\n", status.State, status.Action, status.Active)
		if status.Owner != nil {
			fmt.Fprintf(&report, "Operation: %s; PID: %d; phase: %s; started: %s\n", status.Owner.Operation, status.Owner.ProcessID, status.Owner.Phase, status.Owner.Started)
			fmt.Fprintf(&report, "Affected files: %v\n", status.Owner.AffectedFiles)
		}
		for _, problem := range status.Problems {
			fmt.Fprintln(&report, "Recovery blocked:", problem)
		}
		if operation != "status" {
			fmt.Fprintln(&report, "Preview only; use -write to execute after a fresh safety check.")
		}
		_, err = io.WriteString(out, report.String())
		return err
	}
	var result governance.WorkspaceRecoveryResult
	var err error
	if operation == "release" {
		result, err = governance.ReleaseWorkspaceLock(ctx, *dir)
	} else {
		result, err = governance.RecoverWorkspace(ctx, *dir)
	}
	if *jsonOutput {
		if encodeErr := json.NewEncoder(out).Encode(struct {
			SchemaVersion int `json:"schema_version"`
			governance.WorkspaceRecoveryResult
		}{1, result}); encodeErr != nil {
			return errors.Join(err, encodeErr)
		}
	} else {
		_, writeErr := fmt.Fprintf(out, "Lock action: %s; committed: %t; rolled back: %t; cleanup pending: %t\n", result.Action, result.Committed, result.RolledBack, result.CleanupPending)
		return errors.Join(err, writeErr)
	}
	return err
}
