package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/sema"
)

// The CLI's retained frontend entry runs the canonical Sema producer graph at
// every depth, including recursive reference and parameter-demand solvers.
// Rules: rules/compiler/compiler_pipeline.md §27;
// rules/compiler/compiler_analysis.md §§9–10,14,60–62.
func TestCompilerAnalysisGraphIntegration(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/analysis_schedule_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(file, source, 0o600); err != nil {
		t.Fatal(err)
	}
	analyzed := parseAndAnalyzeSourceForTargetWithAnalyzerMode(string(source), file, hostCompilerTarget(), false)
	for _, depth := range []sema.AnalysisDepth{sema.AnalysisInteractive, sema.AnalysisStandard, sema.AnalysisDeep} {
		analyzer := analyzed.Analyzer
		if depth != sema.AnalysisStandard {
			analyzer = analyzeProgramWithSourcesAtDepth(analyzed.Program, hostCompilerTarget(), []string{file}, diagnosticSummary{}, false, depth)
		}
		seen := map[string]bool{"declaration-facts": true}
		for _, record := range analyzer.AnalysisSchedule() {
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
				t.Fatalf("CLI bypassed %s at %s", stage, depth)
			}
		}
		resolved := 0
		for _, summary := range analyzer.ParameterUsageAnalysis().Summaries() {
			if summary.Name == "Alpha" || summary.Name == "Beta" {
				if len(summary.Parameters) == 0 || summary.Parameters[0].Demand.MinimumExtent != 7 || summary.Parameters[0].Demand.Precision != sema.ParameterDemandExact {
					t.Fatal("CLI lost recursive demand facts", depth, summary)
				}
				resolved++
			}
		}
		if resolved != 2 {
			t.Fatal("missing recursive callable summaries", depth, resolved)
		}
	}
}

// Completing the analysis graph does not authorize rejected source to emit IR.
// Rules: rules/compiler/compiler_pipeline.md §27;
// rules/compiler/compiler_analysis.md §§7,10(5).
func TestCompilerAnalysisGraphRejectsInvalidSource(t *testing.T) {
	directory := t.TempDir()
	file, artifact := filepath.Join(directory, "main.sec"), filepath.Join(directory, "invalid.ir")
	if err := os.WriteFile(file, []byte("module main\nfn Invalid(value: bool) int { return value }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "emit-ir"} {
		args := []string{command, file, "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", artifact)
		}
		_, output, code := runCLIForDiagnostics(t, args...)
		if code == 0 || !strings.Contains(output, "must return int, got bool") {
			t.Fatal(command, code, output)
		}
		if _, err := os.Stat(artifact); !os.IsNotExist(err) {
			t.Fatal("rejected source emitted IR", err)
		}
	}
}
