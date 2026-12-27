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

func bugCheckFixture(t *testing.T) (string, string) {
	t.Helper()
	ledger := v2ReadFixture(t)
	file := filepath.Join(ledger, "z.yaml")
	source := readFile(t, file)
	source = strings.Replace(source, "  - id: compiler.example\n", "  - id: compiler.example\n    bugs: [BUG-000001]\n", 1)
	source = strings.Replace(source, "        description: Current work\n", "        description: Current work\n        bugs: [BUG-000002]\n", 1)
	writeFixture(t, ledger, "z.yaml", source)
	source = readFile(t, filepath.Join(ledger, "a.yaml"))
	source = strings.Replace(source, "        description: Library work\n", "        description: Library work\n        bugs: [BUG-000002]\n", 1)
	writeFixture(t, ledger, "a.yaml", source)
	root := filepath.Dir(ledger)
	if err := os.MkdirAll(filepath.Join(root, "bug-reports"), 0700); err != nil {
		t.Fatal(err)
	}
	tracker := filepath.Join(root, "bug-reports", "index.yaml")
	if err := os.WriteFile(tracker, []byte("schema_version: 1\nreports:\n  - id: BUG-000001\n    status: open\n  - id: BUG-000002\n    status: fixed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return ledger, tracker
}

func TestCheckBugReferencesReportsAndReadOnlyScope(t *testing.T) {
	ledger, tracker := bugCheckFixture(t)
	before := map[string]string{}
	for _, file := range []string{tracker, filepath.Join(ledger, "index.yaml"), filepath.Join(ledger, "a.yaml"), filepath.Join(ledger, "z.yaml")} {
		before[file] = readFile(t, file)
	}
	out, err := runCommand(t, "check", "-dir", ledger, "-bugs", "-json")
	if err != nil {
		t.Fatal(out, err)
	}
	var report governance.BugReferenceReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err, out)
	}
	if !report.Verified || report.Coverage != governance.WorkspaceBugReferencesOnly || len(report.References) != 3 || report.VerifiedReferences != 3 || report.BrokenReferences != 0 {
		t.Fatal(report)
	}
	library := false
	point := false
	for _, ref := range report.References {
		library = library || ref.Scope == governance.LibraryScope
		point = point || ref.PointID == "Z-000003"
	}
	if !library || !point || strings.Contains(out, filepath.Dir(ledger)) {
		t.Fatal(out)
	}
	out, err = runCommand(t, "check", "-dir", ledger, "-bugs")
	if err != nil || !strings.Contains(out, "BUG-000002 verified") || !strings.Contains(out, "[library]") {
		t.Fatal(out, err)
	}
	for file, want := range before {
		if got := readFile(t, file); got != want {
			t.Fatal("check changed data", file)
		}
	}
}

func TestCheckBugReferencesBrokenVersusUnverifiable(t *testing.T) {
	for _, tc := range []struct {
		name, tracker        string
		authority            governance.BugAuthorityState
		broken, unverifiable int
	}{
		{"missing ID", "schema_version: 1\nreports: [{id: BUG-000001}]\n", governance.BugAuthorityAvailable, 2, 0},
		{"duplicate authority", "schema_version: 1\nreports: [{id: BUG-000001}, {id: BUG-000001}]\n", governance.BugAuthorityInvalid, 0, 3},
		{"malformed authority", "schema_version: 1\nreports: [\n", governance.BugAuthorityInvalid, 0, 3},
		{"unsupported authority", "schema_version: 2\nreports: []\n", governance.BugAuthorityInvalid, 0, 3},
		{"missing authority", "", governance.BugAuthorityUnavailable, 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger, tracker := bugCheckFixture(t)
			if tc.tracker == "" {
				if err := os.Remove(tracker); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(tracker, []byte(tc.tracker), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := runCommand(t, "check", "-dir", ledger, "-bugs", "-json")
			if err == nil {
				t.Fatal("unverified references succeeded", out)
			}
			var report governance.BugReferenceReport
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err, out)
			}
			if report.Verified || report.Authority.State != tc.authority || report.BrokenReferences != tc.broken || report.UnverifiableReferences != tc.unverifiable {
				t.Fatal(report)
			}
			// Ordinary integrity-only check remains independent of optional tracker data.
			out, err = runCommand(t, "check", "-dir", ledger)
			if err != nil || !strings.Contains(out, "workspace-integrity-only") {
				t.Fatal(out, err)
			}
		})
	}
}

func TestCheckBugReferencesRejectsInvalidWorkspaceAndV1(t *testing.T) {
	ledger, _ := bugCheckFixture(t)
	writeFixture(t, ledger, "a.yaml", "schema_version: 1\n")
	if out, err := runCommand(t, "check", "-dir", ledger, "-bugs", "-json"); err == nil || out != "" {
		t.Fatal("invalid workspace exposed a reference report", out, err)
	}
	v1 := governanceFixture(t, map[string]string{"core.yaml": validFragment})
	if out, err := runCommand(t, "check", "-dir", v1, "-bugs"); err == nil || out != "" {
		t.Fatal("v1 treated as v2", out, err)
	}
	if _, err := runCommand(t, "check", "-dir", v1, "-json"); err == nil {
		t.Fatal("check accepted -json without -bugs")
	}
	out, err := runCommand(t, "help", "check")
	if err != nil || !strings.Contains(out, "-bugs") || !strings.Contains(out, "-json") {
		t.Fatal(out, err)
	}
	for _, jsonOutput := range []bool{false, true} {
		err := printBugReferenceReport(v2BrokenWriter{}, governance.BugReferenceReport{Authority: governance.BugRegistrySnapshot{State: governance.BugAuthorityUnavailable}}, jsonOutput)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	}
}
