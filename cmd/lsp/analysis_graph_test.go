package main

import (
	"os"
	"path/filepath"
	"testing"

	lspserver "sec/internal/lsp/server"
	"sec/internal/sema"
)

// Unsaved editor source uses the compiler's production dependency graph at
// every analysis depth, rather than maintaining an editor-specific pass list.
// Canonical semantic errors remain errors after a completed schedule.
// Rules: rules/compiler/compiler_analysis.md §§7,9–10,14,60–62;
// rules/tooling/lsp.md — Snapshots, Recovery nodes.
func TestLSPAnalysisGraphIntegration(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/analysis_schedule_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "main.sec")
	uri := uriFromPath(file)
	for _, depth := range []sema.AnalysisDepth{sema.AnalysisInteractive, sema.AnalysisStandard, sema.AnalysisDeep} {
		for _, valid := range []bool{true, false} {
			text := string(source)
			if !valid {
				text += "\nfn Invalid(value: bool) int { return value }\n"
			}
			overlay := sourceOverlay{Sources: lspserver.SourceOverlay{file: text}}
			result := analyzeLSPDocumentResult(uri, parseProgramForLSP(uri, text), overlay, depth)
			if len(result.importErrors) != 0 || (valid && len(result.semanticErrors) != 0) || (!valid && len(result.semanticErrors) != 1) {
				t.Fatal(depth, valid, result.importErrors, result.semanticErrors)
			}
			seen := map[string]bool{"declaration-facts": true}
			for _, record := range result.analyzer.AnalysisSchedule() {
				if seen[record.ID] || (!record.Converged && !record.Widened) {
					t.Fatal("invalid producer publication", record)
				}
				for _, dependency := range record.Dependencies {
					if !seen[dependency] {
						t.Fatalf("%s ran before %s at %s", record.ID, dependency, depth)
					}
				}
				seen[record.ID] = true
			}
			for _, stage := range []string{"reference-summaries", "callable-bodies", "interface-effect-guarantees", "named-function-type-effects", "execution-context", "atomic-capability", "arena-demand-report", "parameter-demand", "parameter-advice", "pitfalls"} {
				if !seen[stage] {
					t.Fatalf("LSP bypassed %s at %s", stage, depth)
				}
			}
			resolved := 0
			for _, summary := range result.analyzer.ParameterUsageAnalysis().Summaries() {
				if summary.Name == "Alpha" || summary.Name == "Beta" {
					if len(summary.Parameters) == 0 || summary.Parameters[0].Demand.MinimumExtent != 7 || summary.Parameters[0].Demand.Precision != sema.ParameterDemandExact {
						t.Fatal("LSP lost recursive demand facts", depth, summary)
					}
					resolved++
				}
			}
			if resolved != 2 {
				t.Fatal("missing recursive callable summaries", depth, resolved)
			}
		}
	}
}
