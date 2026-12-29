package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/governance"
)

func migrationCLIReportFixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "governance")
	writeFixture(t, dir, "index.yaml", "schema_version: 1\nfragments: [{path: core.yaml, owns: Core}]\n")
	writeFixture(t, dir, "core.yaml", "schema_version: 1\narea: core\npurpose: CLI report\nintegrations: [{id: core.example, status: planned, remaining: [Task], verification: [{command: actual, result: Historical result}]}]\n")
	return dir
}
func TestMigrationReportCLIReadyBlockedAndReadOnly(t *testing.T) {
	dir := migrationCLIReportFixture(t)
	before := readFile(t, filepath.Join(dir, "core.yaml"))
	index := readFile(t, filepath.Join(dir, "index.yaml"))
	out, err := runCommand(t, "migration-report", "-dir", dir, "-repo-ref", "fixture", "-json")
	var report governance.MigrationReport
	if err != nil || json.Unmarshal([]byte(out), &report) != nil || report.Status != "ready-for-review" || report.Totals.All.Before.Points != 1 || !report.Coverage.PhysicalInventoryChecked || report.Coverage.InstalledCheck {
		t.Fatal(out, err)
	}
	text, err := runCommand(t, "migration-report", "-dir", dir, "-repo-ref", "fixture")
	if err != nil || !strings.Contains(text, "All before:") || !strings.Contains(text, "core.example:") || !strings.Contains(text, "CORE-000001") {
		t.Fatal(text, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != before || readFile(t, filepath.Join(dir, "index.yaml")) != index {
		t.Fatal("report wrote ledger data")
	}
	writeFixture(t, dir, "core.yaml", strings.Replace(before, "status: planned", "status: implemented", 1))
	out, err = runCommand(t, "migration-report", "-dir", dir, "-repo-ref", "fixture", "-json")
	if !errors.Is(err, governance.ErrMigrationReportBlocked) || json.Unmarshal([]byte(out), &report) != nil || report.Status != "blocked" || report.Totals.All.After != nil || len(report.Diagnostics) != 1 {
		t.Fatal("blocked migration did not produce non-success structured report", out, err)
	}
}
func TestMigrationReportCLIHelpArgumentsAndOutputErrors(t *testing.T) {
	for _, args := range [][]string{{"help", "migration-report"}, {"migration-report", "--help"}, {"migration-report", "-?"}} {
		out, err := runCommand(t, args...)
		if err != nil || !strings.Contains(out, "Read-only v1-to-v2") {
			t.Fatal(out, err)
		}
	}
	out, err := runCommand(t, "--help")
	if err != nil || !strings.Contains(out, "migration-report") {
		t.Fatal("missing main help", out, err)
	}
	dir := migrationCLIReportFixture(t)
	for _, args := range [][]string{{"migration-report", "-dir", dir, "-write"}, {"migration-report", "-dir", dir, "-repo-ref", "fixture", "extra"}, {"migration-report", "-dir", dir, "-repo-ref", "/private/root"}} {
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, extra := range [][]string{nil, {"-json"}} {
		args := append([]string{"migration-report", "-dir", dir, "-repo-ref", "fixture"}, extra...)
		if err := runCLI(args, v2BrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("output failure swallowed", err)
		}
	}
}
func TestMigrationReportCLIRepositoryReferenceAndCheckoutSelection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	dir := migrationCLIReportFixture(t)
	root := filepath.Dir(dir)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(string(data), err)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "-q")
	git("add", "governance/index.yaml", "governance/core.yaml")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	head := git("rev-parse", "--verify", "HEAD")
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"migration-report", "-dir", root, "-json"}, &out, &errOut); err != nil {
		t.Fatal(out.String(), errOut.String(), err)
	}
	var report governance.MigrationReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.RepositoryReference != head {
		t.Fatal(out.String(), err)
	}
	if strings.Contains(out.String(), root) {
		t.Fatal("private checkout root leaked into report")
	}
}
