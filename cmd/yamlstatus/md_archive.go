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

const mdUsage = `Usage:
  yamlstatus md list [-dir governance] [-json] [-archive]
  yamlstatus md check [-dir governance] [-json]
  yamlstatus md show|refs [-dir governance] [-json] [-archive] MD-NNN
  yamlstatus md add [-dir governance] [-json] [-write] -record FILE
  yamlstatus md edit [-dir governance] [-json] [-write] -record FILE MD-NNN
  yamlstatus md init-archive [-dir governance] [-json] [-write]
  yamlstatus md close [-dir governance] [-json] [-write] -resolved -synchronized MD-NNN
Default is preview. -write uses the shared transaction lock. init-archive creates
only a missing empty archive; existing valid archives are preserved.
close requires explicit operator review of normative resolution and synchronized
owning rulebooks/governance. It archives the full record, not compiler completion.
list/show/refs default to active records; -archive explicitly accesses history.
add/edit read one complete schema-1 decision record, preview by default and
validate both registers. add requires an explicit ID above the existing last_id.`

// runMD routes explicit decision commands to shared engine operations.
// It never infers normative resolution or compiler completion. Contract: governance/governance-schema-v2.md §§7,9–10.
func runMD(args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", mdUsage)
	}
	if args[0] == "-help" || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(errOut, mdUsage)
		return err
	}
	switch args[0] {
	case "list", "show", "refs", "check":
		return runMDRead(args[0], args[1:], out, errOut)
	case "add", "edit":
		return runMDChange(args[0], args[1:], out, errOut)
	}
	if args[0] == "close" {
		return runMDClose(args[1:], out, errOut)
	}
	if args[0] != "init-archive" {
		return fmt.Errorf("unsupported md operation %q\n%s", args[0], mdUsage)
	}
	flags := flag.NewFlagSet("yamlstatus md init-archive", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, mdUsage) }
	dir := flags.String("dir", "governance", "Governance directory")
	write := flags.Bool("write", false, "Create the missing archive")
	asJSON := flags.Bool("json", false, "Structured archive initialization preview/result")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("init-archive takes no positional arguments")
	}
	ctx := context.Background()
	if !*write {
		registers, err := governance.ReadDecisionRegisters(ctx, *dir)
		if err != nil {
			return err
		}
		preview, err := registers.DecisionArchiveInitialization()
		if err != nil {
			return err
		}
		return printDecisionArchiveInit(out, preview, true, *asJSON)
	}
	lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "initialize-decision-archive", []string{governance.ArchivedDecisionsPath})
	if err != nil {
		return err
	}
	stage, preview, err := lease.StageDecisionArchiveInitialization(ctx)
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
	return printDecisionArchiveInit(out, preview, false, *asJSON)
}

func printDecisionArchiveInit(out io.Writer, preview governance.DecisionArchivePreview, dryRun, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			SchemaVersion int  `json:"schema_version"`
			Preview       bool `json:"preview"`
			governance.DecisionArchivePreview
		}{1, dryRun, preview})
	}
	if preview.AlreadyExists {
		_, err := fmt.Fprintf(out, "%s already exists; preserved unchanged.\n", preview.File)
		return err
	}
	if dryRun {
		_, err := fmt.Fprintf(out, "Preview: create %s; active decisions unchanged.\n%sUse -write to commit.\n", preview.File, preview.Content)
		return err
	}
	_, err := fmt.Fprintf(out, "Created empty %s; active decisions unchanged; no historical decisions reconstructed.\n", preview.File)
	return err
}
