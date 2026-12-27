package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"sec/internal/governance"
)

func flagString(flags *flag.FlagSet, name string) string { return flags.Lookup(name).Value.String() }
func flagBool(flags *flag.FlagSet, name string) bool     { return flagString(flags, name) == "true" }
func flagWasSet(flags *flag.FlagSet, name string) bool {
	found := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// dispatchV2Read leaves all established v1 handlers/JSON untouched. A v2 registry
// or explicit v2 feature enters this path, whose full query validation precedes
// file/ID/scope filtering. It never converts the live ledger or enables editors.
// Contract: governance/governance-schema-v2.md §§2.2,6,9.
func dispatchV2Read(flags *flag.FlagSet, dir string, options v2ReadOptions, out io.Writer) (bool, error) {
	requested := false
	for _, name := range []string{"detailed", "target", "through", "scope"} {
		requested = requested || flagWasSet(flags, name)
	}
	version, probeErr := governance.ProbeWorkspaceSchema(context.Background(), dir)
	if version != governance.SchemaV2 && !requested {
		return false, nil
	}
	if probeErr != nil {
		return true, probeErr
	}
	if version != governance.SchemaV2 {
		return true, fmt.Errorf("v2 query options require a registered schema-v2 workspace; no standalone/migration fallback")
	}
	mode := "statistics"
	modes := []string{}
	for _, name := range []string{"listfiles", "detailed", "paths"} {
		if flagBool(flags, name) {
			modes = append(modes, name)
		}
	}
	for _, name := range []string{"grep", "uses", "snapshot", "diff"} {
		if flagWasSet(flags, name) {
			modes = append(modes, name)
		}
	}
	if len(modes) > 1 {
		return true, fmt.Errorf("v2 read modes cannot be combined")
	}
	if len(modes) == 1 {
		mode = modes[0]
	}
	selection := flagString(flags, "file") != "" || flagString(flags, "id") != "" || flagBool(flags, "random") || flagString(flags, "point") != "0"
	if mode == "statistics" && selection {
		mode = "selection"
	}
	allowed := map[string]bool{"dir": true, "json": true, "target": true, "through": true, "scope": true}
	perMode := map[string][]string{
		"statistics": {"verbose", "html", "itemonly"}, "detailed": {"detailed"}, "listfiles": {"listfiles"},
		"selection": {"file", "id", "random", "point", "exclude"}, "grep": {"grep", "file", "id"}, "uses": {"uses", "file", "id"}, "paths": {"paths", "go", "file", "id"}, "snapshot": {"snapshot"}, "diff": {"diff"},
	}
	for _, name := range perMode[mode] {
		allowed[name] = true
	}
	var invalid string
	flags.Visit(func(option *flag.Flag) {
		if !allowed[option.Name] && invalid == "" {
			invalid = option.Name
		}
	})
	if invalid != "" {
		return true, fmt.Errorf("v2 %s cannot be combined with -%s", mode, invalid)
	}
	for _, name := range []string{"target", "through", "scope", "grep", "uses", "snapshot", "diff"} {
		if flagWasSet(flags, name) && strings.TrimSpace(flagString(flags, name)) == "" {
			return true, fmt.Errorf("-%s requires a nonempty value", name)
		}
	}
	if options.target != "" && options.through != "" {
		return true, fmt.Errorf("-target and -through are mutually exclusive")
	}
	scope := governance.AllStatistics
	if mode == "statistics" || mode == "detailed" {
		scope = governance.CompilerStatistics
	}
	if options.scope != "" {
		scope = governance.StatisticsScope(options.scope)
	}
	view, err := collectV2Read(dir, options, scope)
	if err != nil {
		return true, err
	}
	jsonOutput := flagBool(flags, "json")
	if mode == "detailed" {
		if jsonOutput {
			return true, view.report.WriteJSON(out)
		}
		return true, view.report.WritePlain(out)
	}
	if mode == "statistics" {
		if jsonOutput {
			return true, view.report.WriteJSON(out)
		}
		if flagBool(flags, "html") {
			data, _ := json.Marshal(view.context)
			var buffer bytes.Buffer
			fmt.Fprintf(&buffer, "<!-- V2 query context: %s -->\n", data)
			printResults(&buffer, view.stats, flagBool(flags, "verbose"), true, flagBool(flags, "itemonly"))
			_, err := out.Write(buffer.Bytes())
			return true, err
		}
		return true, printV2Read(out, mode, view.context, false, nil, func(out io.Writer) error {
			printResults(out, view.stats, flagBool(flags, "verbose"), false, flagBool(flags, "itemonly"))
			return nil
		})
	}
	if mode == "listfiles" {
		payload := fileChecklistPayload(view.stats.FileChecklists)
		return true, printV2Read(out, mode, view.context, jsonOutput, payload, func(out io.Writer) error { return printFileChecklists(out, view.stats.FileChecklists) })
	}
	if mode == "snapshot" || mode == "diff" {
		return true, runV2CountRead(flags, dir, options, scope, view, out)
	}
	entries, err := filterV2Entries(dir, flagString(flags, "file"), view)
	if err != nil {
		return true, err
	}
	id := flagString(flags, "id")
	switch mode {
	case "grep":
		report, err := searchRemaining(entries, flagString(flags, "grep"), id)
		if err != nil {
			return true, err
		}
		return true, printV2Read(out, mode, view.context, jsonOutput, report, func(out io.Writer) error { return printRemainingSearch(out, report, false) })
	case "uses", "paths":
		root, err := referenceRoot(dir)
		if err != nil {
			return true, err
		}
		if mode == "uses" {
			report, err := findV2PathUses(entries, flagString(flags, "uses"), root, id)
			if err != nil {
				return true, err
			}
			return true, printV2Read(out, mode, view.context, jsonOutput, report, func(out io.Writer) error { return printPathUses(out, report, false) })
		}
		report, err := checkReferencedPaths(entries, root, id, flagBool(flags, "go"))
		if err != nil {
			return true, err
		}
		if err := printV2Read(out, mode, view.context, jsonOutput, report, func(out io.Writer) error { return printMissingPaths(out, report, false) }); err != nil {
			return true, err
		}
		if len(report.Missing) > 0 {
			return true, fmt.Errorf("%d missing path references", len(report.Missing))
		}
		return true, nil
	default:
		point := 0
		if _, err := fmt.Sscan(flagString(flags, "point"), &point); err != nil {
			return true, err
		}
		if point < 0 || (point > 0 && id == "") || point > 0 && flagBool(flags, "random") {
			return true, fmt.Errorf("-point must be positive, requires -id and cannot combine with -random")
		}
		report, err := selectPoint(entries, id, point, flagString(flags, "exclude"), flagBool(flags, "random"))
		if err != nil {
			return true, err
		}
		return true, printV2Read(out, mode, view.context, jsonOutput, report, func(out io.Writer) error { return printPoint(out, report, false) })
	}
}

func runV2CountRead(flags *flag.FlagSet, dir string, options v2ReadOptions, scope governance.StatisticsScope, view v2ReadView, out io.Writer) error {
	current, err := view.snapshot()
	if err != nil {
		return err
	}
	if flagWasSet(flags, "snapshot") {
		if flagBool(flags, "json") {
			return fmt.Errorf("-snapshot cannot combine with -json")
		}
		if err := writeCountSnapshot(flagString(flags, "snapshot"), current); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "Saved v2 checklist counts for %d integrations\n", len(current.Entries))
		return err
	}
	var baseline countSnapshot
	if flagString(flags, "diff") == "HEAD" {
		baseline, err = headCountSnapshotWith(dir, func(temporary string) (countSnapshot, error) {
			old, err := collectV2Read(temporary, options, scope)
			if err != nil {
				return countSnapshot{}, err
			}
			return old.snapshot()
		})
	} else {
		baseline, err = readCountSnapshot(flagString(flags, "diff"))
	}
	if err != nil {
		return err
	}
	if err := compatibleV2Snapshots(baseline, current); err != nil {
		return err
	}
	report := compareCounts(baseline, current)
	return printV2Read(out, "count-diff", view.context, flagBool(flags, "json"), report, func(out io.Writer) error { return printCountDiff(out, report, false) })
}
