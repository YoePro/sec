package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/governance"
)

func decisionBlockerCLIFixture(t *testing.T, includeUnknown bool) (string, string) {
	t.Helper()
	ledger := v2ReadFixture(t)
	root := filepath.Dir(ledger)
	source := readFile(t, filepath.Join(ledger, "z.yaml"))
	source = strings.Replace(source, "  - id: compiler.example\n", `  - id: compiler.example
    design_decisions:
      references:
        - id: MD-888
          recorded_status: decided-implementation-pending
`, 1)
	blockers := "MD-010"
	if includeUnknown {
		blockers += ", MD-999"
	}
	source = strings.Replace(source, "        description: Current work\n", "        description: Current work\n        blocked_by_decisions: ["+blockers+"]\n", 1)
	writeFixture(t, ledger, "z.yaml", source)
	source = readFile(t, filepath.Join(ledger, "a.yaml"))
	source = strings.Replace(source, "        description: Library work\n", "        description: Library work\n        blocked_by_decisions: [MD-020]\n", 1)
	writeFixture(t, ledger, "a.yaml", source)
	writeFixture(t, root, governance.ActiveDecisionsPath, mdArchiveActiveFixture)
	archive := strings.Replace(mdArchiveActiveFixture, "MD-010", "MD-020", 1)
	writeFixture(t, root, governance.ArchivedDecisionsPath, archive)
	return ledger, root
}

func TestCheckDecisionsKnownActiveAndArchivedStayDistinct(t *testing.T) {
	ledger, root := decisionBlockerCLIFixture(t, false)
	before := map[string]string{}
	for _, file := range []string{governance.ActiveDecisionsPath, governance.ArchivedDecisionsPath, "governance/index.yaml", "governance/z.yaml", "governance/a.yaml"} {
		before[file] = readFile(t, filepath.Join(root, file))
	}
	out, err := runCommand(t, "check", "-dir", ledger, "-decisions", "-json")
	if err != nil {
		t.Fatal(out, err)
	}
	var report governance.DecisionBlockerReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err, out)
	}
	if report.Coverage != governance.WorkspaceDecisionBlockersOnly || !report.ReferencesValid || report.AllBlockersResolved || report.ReadinessEvaluated || !report.ArchivePresent || report.ActiveReferences != 1 || report.ArchivedReferences != 1 || report.UnknownReferences != 0 || report.UnresolvedReferences != 1 || report.PointsWithUnresolvedReferences != 1 || len(report.HistoricalReferences) != 1 {
		t.Fatal(report)
	}
	if *report.HistoricalReferences[0].RecordedStatus != "decided-implementation-pending" || report.HistoricalReferences[0].ID != "MD-888" {
		t.Fatal(report)
	}
	out, err = runCommand(t, "check", "-dir", ledger, "-decisions")
	if err != nil || !strings.Contains(out, "MD-010 active; unresolved=true") || !strings.Contains(out, "MD-020 archived; unresolved=false") || !strings.Contains(out, "History only:") || !strings.Contains(out, "readiness not evaluated") {
		t.Fatal(out, err)
	}
	for file, want := range before {
		if got := readFile(t, filepath.Join(root, file)); got != want {
			t.Fatal("check changed data", file)
		}
	}
}

func TestCheckDecisionsUnknownAndMissingHistoryFailClosed(t *testing.T) {
	ledger, root := decisionBlockerCLIFixture(t, true)
	out, err := runCommand(t, "check", "-dir", ledger, "-decisions", "-json")
	if err == nil {
		t.Fatal("unknown blocker accepted", out)
	}
	var report governance.DecisionBlockerReport
	if decodeErr := json.Unmarshal([]byte(out), &report); decodeErr != nil {
		t.Fatal(out, decodeErr)
	}
	if report.ReferencesValid || report.AllBlockersResolved || report.UnknownReferences != 1 || report.UnresolvedReferences != 2 || report.PointsWithUnresolvedReferences != 1 {
		t.Fatal(report)
	}
	if err := os.Remove(filepath.Join(root, governance.ArchivedDecisionsPath)); err != nil {
		t.Fatal(err)
	}
	out, err = runCommand(t, "check", "-dir", ledger, "-decisions", "-json")
	if err == nil {
		t.Fatal("missing history treated as resolved", out)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err, out)
	}
	if report.ArchivePresent || report.ArchivedReferences != 0 || report.UnknownReferences != 2 || report.UnresolvedReferences != 3 || report.PointsWithUnresolvedReferences != 2 {
		t.Fatal(report)
	}
}

func TestCheckDecisionsInvalidAuthorityWorkspaceAndOptions(t *testing.T) {
	for _, mode := range []string{"duplicate", "malformed", "missing-active", "mixed-workspace"} {
		t.Run(mode, func(t *testing.T) {
			ledger, root := decisionBlockerCLIFixture(t, false)
			switch mode {
			case "duplicate":
				writeFixture(t, root, governance.ArchivedDecisionsPath, mdArchiveActiveFixture)
			case "malformed":
				writeFixture(t, root, governance.ArchivedDecisionsPath, "schema_version: 99\ndecisions: []\n")
			case "missing-active":
				if err := os.Remove(filepath.Join(root, governance.ActiveDecisionsPath)); err != nil {
					t.Fatal(err)
				}
			case "mixed-workspace":
				writeFixture(t, ledger, "a.yaml", "schema_version: 1\n")
			}
			if out, err := runCommand(t, "check", "-dir", ledger, "-decisions", "-json"); err == nil || out != "" {
				t.Fatal("invalid context yielded a report", out, err)
			}
		})
	}
	ledger, _ := decisionBlockerCLIFixture(t, false)
	if _, err := runCommand(t, "check", "-dir", ledger, "-decisions", "-bugs"); err == nil {
		t.Fatal("combined audit modes accepted")
	}
	v1 := governanceFixture(t, map[string]string{"core.yaml": validFragment})
	if out, err := runCommand(t, "check", "-dir", v1, "-decisions"); err == nil || out != "" {
		t.Fatal("v1 treated as v2", out, err)
	}
	out, err := runCommand(t, "help", "check")
	if err != nil || !strings.Contains(out, "-decisions") || !strings.Contains(out, "-json") {
		t.Fatal(out, err)
	}
	for _, asJSON := range []bool{false, true} {
		if err := printDecisionBlockers(v2BrokenWriter{}, governance.DecisionBlockerReport{}, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("writer error lost", err)
		}
	}
}
