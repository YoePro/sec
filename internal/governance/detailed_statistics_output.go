package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// WriteJSON emits versioned structured output from the collected report. IDs
// and versions are strings; counts/percentages are numeric; empty arrays are [].
// Contract: governance/governance-schema-v2.md §§6.2,9.
func (report *DetailedStatistics) WriteJSON(out io.Writer) error {
	if report.Coverage() == "" {
		return ErrVersionQueryRequired
	}
	data, err := json.MarshalIndent(report.data, "", "  ")
	if err != nil {
		return err
	}
	return writeDetailedBytes(out, append(data, '\n'))
}

// WritePlain renders the same report as English text without recomputing counts.
// Free-form source labels/descriptions are quoted so embedded tabs, newlines or
// control characters cannot masquerade as additional report rows.
// Contract: governance/governance-schema-v2.md §§6.2,9.
func (report *DetailedStatistics) WritePlain(out io.Writer) error {
	if report.Coverage() == "" {
		return ErrVersionQueryRequired
	}
	data := report.data
	var text bytes.Buffer
	fmt.Fprintf(&text, "Governance detailed statistics (report schema %d, governance schema %d)\nCoverage: %s\nScope: %s\nVersion filter: %s", data.SchemaVersion, data.GovernanceSchemaVersion, data.Coverage, data.Scope, data.Filter.Mode)
	if data.Filter.Version != nil {
		fmt.Fprintf(&text, " %s", *data.Filter.Version)
	}
	fmt.Fprintln(&text)
	fmt.Fprintf(&text, "Library excluded from compiler totals: %t\n", data.LibraryExcludedFromCompilerTotals)
	for _, group := range []struct {
		name    string
		summary StatisticsSummary
	}{{"Selected totals", data.Totals.Selected}, {"Compiler totals", data.Totals.Compiler}, {"Library totals", data.Totals.Library}} {
		fmt.Fprintf(&text, "\n%s: files=%d\n", group.name, group.summary.Files)
		printDetailedSummary(&text, "  ", group.summary)
	}
	for _, file := range data.Files {
		fmt.Fprintf(&text, "\nFile %q [%s]\n", file.File, file.ImplementationScope)
		printDetailedSummary(&text, "  ", file.Summary)
		for _, integration := range file.Integrations {
			fmt.Fprintf(&text, "  Integration %q: %s (unfiltered=%s, empty=%t, has-in-scope-points=%t, unfinished=%t, in-status-totals=%t)\n", integration.ID, integration.Status, integration.UnfilteredStatus, integration.Empty, integration.HasInScopePoints, integration.HasUnfinishedWork, integration.CountsInStatusTotals)
			printDetailedPoints(&text, "    Selected points", integration.Points)
			printDetailedPoints(&text, "    Unfiltered points", integration.UnfilteredPoints)
			for _, point := range integration.ActivePoints {
				implemented := "<unknown>"
				if point.ImplementedIn != nil {
					implemented = *point.ImplementedIn
				}
				fmt.Fprintf(&text, "    Point %s [%s]: target=%s (%s), implemented_in=%s, description=%q\n", point.ID, point.State, point.EffectiveTargetVersion, point.TargetSource, implemented, point.Description)
			}
		}
	}
	return writeDetailedBytes(out, text.Bytes())
}

func printDetailedSummary(out *bytes.Buffer, indent string, summary StatisticsSummary) {
	printDetailedPoints(out, indent+"Selected points", summary.Points)
	printDetailedPoints(out, indent+"Unfiltered points", summary.UnfilteredPoints)
	for _, group := range []struct {
		name   string
		counts IntegrationStatusTotals
	}{{"Selected integrations", summary.Integrations}, {"Unfiltered integrations", summary.UnfilteredIntegrations}} {
		c := group.counts
		fmt.Fprintf(out, "%s%s: records=%d, total=%d, implemented=%d, partial=%d, planned=%d, out-of-scope=%d, empty=%d, unfinished=%d\n", indent, group.name, c.Records, c.Total, c.Implemented, c.Partial, c.Planned, c.OutOfScope, c.Empty, c.WithUnfinishedWork)
	}
}
func printDetailedPoints(out *bytes.Buffer, label string, counts ChecklistStatistics) {
	fmt.Fprintf(out, "%s: total=%d, implemented=%d (%.1f%%), partial=%d (%.1f%%), remaining=%d (%.1f%%)\n", label, counts.Total, counts.Implemented.Count, counts.Implemented.Percentage, counts.Partial.Count, counts.Partial.Percentage, counts.Remaining.Count, counts.Remaining.Percentage)
}
func writeDetailedBytes(out io.Writer, data []byte) error {
	written, err := out.Write(data)
	if err != nil {
		return err
	}
	if written != len(data) {
		return io.ErrShortWrite
	}
	return nil
}
