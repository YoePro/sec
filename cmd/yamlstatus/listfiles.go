package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
)

// fileChecklistCounts retains canonical checklist counts for one parsed YAML
// input, including metadata-only files and library files excluded from compiler
// totals. These are checklist entries, not integration-status counts.
type fileChecklistCounts struct {
	File                            string
	Implemented, Remaining, Partial int
	Library                         bool
}

// printFileChecklists presents each file in path order with percentages of its
// own three checklist counts. It never merges library counts into compiler
// totals or treats empty input as completed work.
func printFileChecklists(out io.Writer, files []fileChecklistCounts) error {
	if len(files) == 0 {
		_, err := fmt.Fprintln(out, "No YAML files found.")
		return err
	}
	ordered := orderedFileChecklists(files)
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)

	written, err := fmt.Fprintln(table, "File\tImplemented\t Remaining\t  Partial")
	if err != nil {
		return err
	}
	if written > 0 {
		if _, err := fmt.Fprintln(table, "----\t-----------\t-----------\t----------"); err != nil {
			return err
		}
	}
	hasLibrary := false
	for _, file := range ordered {
		name := file.File
		if file.Library {
			name += " [library]"
			hasLibrary = true
		}
		if _, err := fmt.Fprintf(table, "%s\t%3d (%.1f%%)\t%3d (%.1f%%)\t%3d (%.1f%%)\n",
			name, file.Implemented, file.percentage(file.Implemented),
			file.Remaining, file.percentage(file.Remaining), file.Partial, file.percentage(file.Partial)); err != nil {
			return err
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if hasLibrary {
		_, err := fmt.Fprintln(out, "\n[library] Files are excluded from compiler implementation totals.")
		return err
	}
	return nil
}

// orderedFileChecklists gives both presentations the same deterministic paths
// without mutating the statistics collector's results.
func orderedFileChecklists(files []fileChecklistCounts) []fileChecklistCounts {
	ordered := append([]fileChecklistCounts(nil), files...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].File < ordered[j].File })
	return ordered
}

// percentage uses the per-file checklist total, including partial entries.
// Empty files report zero rather than NaN; JSON retains full numeric precision.
func (file fileChecklistCounts) percentage(count int) float64 {
	total := file.Implemented + file.Remaining + file.Partial
	if total == 0 {
		return 0
	}
	return float64(count) / float64(total) * 100
}

type fileChecklistMetric struct {
	Count      int     `json:"count"`
	Percentage float64 `json:"percentage"`
}

type fileChecklistJSON struct {
	File                string              `json:"file"`
	ImplementationScope string              `json:"implementation_scope"`
	Implemented         fileChecklistMetric `json:"implemented"`
	Remaining           fileChecklistMetric `json:"remaining"`
	Partial             fileChecklistMetric `json:"partial"`
}

type fileChecklistReport struct {
	SchemaVersion                          int                 `json:"schema_version"`
	LibraryFilesExcludedFromCompilerTotals bool                `json:"library_files_excluded_from_compiler_totals"`
	Files                                  []fileChecklistJSON `json:"files"`
}

// printFileChecklistsJSON serializes the same collected statistics and scope
// policy as the text report. Even empty input is a complete JSON document.
func printFileChecklistsJSON(out io.Writer, files []fileChecklistCounts) error {
	report := fileChecklistPayload(files)
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

func fileChecklistPayload(files []fileChecklistCounts) fileChecklistReport {
	report := fileChecklistReport{SchemaVersion: 1, LibraryFilesExcludedFromCompilerTotals: true, Files: make([]fileChecklistJSON, 0, len(files))}
	for _, file := range orderedFileChecklists(files) {
		scope := "compiler"
		if file.Library {
			scope = "library"
		}
		report.Files = append(report.Files, fileChecklistJSON{
			File: file.File, ImplementationScope: scope,
			Implemented: fileChecklistMetric{Count: file.Implemented, Percentage: file.percentage(file.Implemented)},
			Remaining:   fileChecklistMetric{Count: file.Remaining, Percentage: file.percentage(file.Remaining)},
			Partial:     fileChecklistMetric{Count: file.Partial, Percentage: file.percentage(file.Partial)},
		})
	}
	return report
}
