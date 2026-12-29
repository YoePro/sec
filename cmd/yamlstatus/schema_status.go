package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"sec/internal/governance"
)

type schemaStatusPreview struct {
	Unchanged  bool   `json:"unchanged"`
	SnapshotID string `json:"snapshot_id"`
}

// dispatchSchemaStatus preserves the already-v2 --update no-op after accepted
// converter removal. It has no writer, conversion default or repair fallback.
// Deprecated write flags are harmless only for complete explicit v2 input.
// Contract: governance/yamlstatus-v2-implementation-plan.md — V2-11;
// governance/governance-schema-v2.md §§2.2,9,12.
func dispatchSchemaStatus(flags *flag.FlagSet, dir string, update, write, keepBackups, asJSON bool, out io.Writer) (bool, error) {
	active := false
	var incompatible string
	flags.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "update", "write", "keep-bak":
			active = true
		case "dir", "json":
		default:
			incompatible = option.Name
		}
	})
	if !active {
		return false, nil
	}
	if !update {
		return true, fmt.Errorf("--write and --keep-bak require --update; the one-time converter is retired")
	}
	if incompatible != "" {
		return true, fmt.Errorf("--update cannot be combined with -%s", incompatible)
	}
	if keepBackups && !write {
		return true, fmt.Errorf("--keep-bak requires --update --write; these deprecated options perform no write")
	}
	if _, err := governance.CheckExplicitV2Workspace(context.Background(), dir); err != nil {
		return true, fmt.Errorf("one-time v1-to-v2 converter retired; --update only validates complete explicit v2 data (historical converter retained in the cutover backup): %w", err)
	}
	if asJSON {
		// Keep the successful post-migration no-op envelope for existing readers;
		// a zero publication result explicitly guarantees that no write occurred.
		return true, json.NewEncoder(out).Encode(struct {
			SchemaVersion int                          `json:"schema_version"`
			Kind          string                       `json:"kind"`
			Preview       schemaStatusPreview          `json:"preview"`
			Publication   governance.PublicationResult `json:"publication"`
		}{SchemaVersion: 1, Kind: "governance-migration-update", Preview: schemaStatusPreview{Unchanged: true}})
	}
	_, err := fmt.Fprintln(out, "Already schema v2: complete workspace validated; no changes. The one-time converter has been retired.")
	return true, err
}

const retiredMigrationReportHelp = "The one-time v1-to-v2 converter/report was retired after owner acceptance. Historical reports: governance/yamlstatus-v2-cutover-result.md and the retained bak/ snapshot. Ordinary v1 read compatibility remains available."

func runRetiredMigrationReport(args []string, out, _ io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-help" || args[0] == "-h" || args[0] == "-?") {
		_, err := fmt.Fprintln(out, retiredMigrationReportHelp)
		return err
	}
	return fmt.Errorf("%s", retiredMigrationReportHelp)
}
