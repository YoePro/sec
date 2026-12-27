package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
	"sec/internal/governance"
)

type mdReadReport struct {
	SchemaVersion     int                                     `json:"schema_version"`
	Coverage          governance.Coverage                     `json:"coverage"`
	View              string                                  `json:"view"`
	ArchivePresent    bool                                    `json:"archive_present"`
	Records           []governance.DecisionLookup             `json:"records"`
	TextReferences    *governance.DecisionTextReferenceReport `json:"text_references,omitempty"`
	ReferenceCoverage string                                  `json:"reference_coverage,omitempty"`
}

// runMDRead shares validated paired models and the exact legacy text scanner.
// Textual occurrences remain distinct from canonical blockers and readiness.
// Contract: governance/governance-schema-v2.md §§7,9.
func runMDRead(operation string, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus md "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, mdUsage) }
	dir := flags.String("dir", "governance", "Governance directory")
	asJSON := flags.Bool("json", false, "Structured report")
	archive := flags.Bool("archive", false, "Explicit archive view")
	if err := flags.Parse(args); err != nil {
		return err
	}
	count := 0
	if operation == "show" || operation == "refs" {
		count = 1
	}
	if flags.NArg() != count {
		return fmt.Errorf("md %s requires %d positional arguments; flags precede IDs", operation, count)
	}
	if operation == "check" {
		bad := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "archive" {
				bad = true
			}
		})
		if bad {
			return fmt.Errorf("md check always validates both registers")
		}
	}
	registers, err := governance.ReadDecisionRegisters(context.Background(), *dir)
	if err != nil {
		return err
	}
	snapshot := registers.Snapshot()
	if operation == "check" {
		archived := 0
		if snapshot.Archive != nil {
			archived = len(snapshot.Archive.Decisions)
		}
		report := struct {
			SchemaVersion  int                 `json:"schema_version"`
			Coverage       governance.Coverage `json:"coverage"`
			Complete       bool                `json:"complete"`
			ArchivePresent bool                `json:"archive_present"`
			Active         int                 `json:"active"`
			Archived       int                 `json:"archived"`
		}{1, registers.Coverage(), snapshot.ArchivePresent, snapshot.ArchivePresent, len(snapshot.Active.Decisions), archived}
		if *asJSON {
			if err := json.NewEncoder(out).Encode(report); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(out, "Decision registers: coverage=%s; active=%d archived=%d archive_present=%t complete=%t\n", report.Coverage, report.Active, report.Archived, report.ArchivePresent, report.Complete); err != nil {
				return err
			}
		}
		if !report.Complete {
			return fmt.Errorf("archive history is unavailable; use md init-archive after review")
		}
		return nil
	}
	report := mdReadReport{SchemaVersion: 1, Coverage: registers.Coverage(), View: "active", ArchivePresent: snapshot.ArchivePresent, Records: []governance.DecisionLookup{}}
	if *archive {
		report.View = "archive"
	}
	if operation == "list" {
		records, err := registers.List(*archive)
		if err != nil {
			return err
		}
		report.Records = records
	} else {
		record, err := registers.Show(governance.DecisionID(flags.Arg(0)), *archive)
		if operation == "refs" {
			record, err = registers.Lookup(governance.DecisionID(flags.Arg(0)))
			if err == nil && record.Membership == governance.DecisionUnknown {
				if *archive && !snapshot.ArchivePresent {
					return fmt.Errorf("archive history is unavailable")
				}
				report.View = "unknown"
			} else if err == nil {
				record, err = registers.Show(record.ID, *archive)
			}
		}
		if err != nil {
			return err
		}
		report.Records = append(report.Records, record)
		if operation == "refs" {
			root, err := referenceRoot(*dir)
			if err != nil {
				return err
			}
			references, err := governance.FindDecisionTextReferences(context.Background(), root, *dir, flags.Arg(0), nil)
			if err != nil {
				return err
			}
			report.TextReferences = &references
			report.ReferenceCoverage = "textual-occurrences-only"
		}
	}
	return printMDRead(out, report, *asJSON)
}

func printMDRead(out io.Writer, report mdReadReport, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	if _, err := fmt.Fprintf(out, "Decision registers: coverage=%s; view=%s; archive_present=%t\n", report.Coverage, report.View, report.ArchivePresent); err != nil {
		return err
	}
	for _, record := range report.Records {
		if record.Record == nil {
			if _, err := fmt.Fprintf(out, "%s is unknown; textual references do not imply active or closed membership.\n", record.ID); err != nil {
				return err
			}
			continue
		}
		data, err := yaml.Marshal(record.Record)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%s (%s) %s:%d\n%s", record.ID, record.Membership, record.File, record.Line, data); err != nil {
			return err
		}
	}
	if report.TextReferences != nil {
		if _, err := fmt.Fprintln(out, "Textual references only; use check -decisions for canonical blockers."); err != nil {
			return err
		}
		return printDecisionReferences(out, *report.TextReferences, false)
	}
	return nil
}
