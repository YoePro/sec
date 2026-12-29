package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/governance"
)

func TestMigrationUpdateCLIExplicitPreviewWriteAndNoOp(t *testing.T) {
	dir := migrationCLIReportFixture(t)
	before := readFile(t, filepath.Join(dir, "core.yaml"))
	type updateOutput struct {
		Kind        string                            `json:"kind"`
		Preview     governance.MigrationUpdatePreview `json:"preview"`
		Publication governance.PublicationResult      `json:"publication"`
	}
	var result updateOutput
	args := []string{"--update", "-dir", dir, "-repo-ref", "fixture", "-json"}
	out, err := runCommand(t, args...)
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Kind != "governance-migration-update" || result.Preview.Report.Status != "ready-for-review" || result.Publication.Committed {
		t.Fatal(out, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != before {
		t.Fatal("preview mutated source")
	}
	out, err = runCommand(t, append(args, "--write", "--keep-bak")...)
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || !result.Publication.Committed || !result.Preview.Report.Coverage.InstalledCheck {
		t.Fatal(out, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml.bak")) != before {
		t.Fatal("lost original backup")
	}
	if output, err := runCommand(t, "check", "-dir", dir); err != nil {
		t.Fatal("installed yamlstatus check failed", output, err)
	}
	installed := readFile(t, filepath.Join(dir, "core.yaml"))
	// Decode into fresh data: omitted JSON fields do not reset existing pointers.
	result = updateOutput{}
	out, err = runCommand(t, append(args, "--write")...)
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || !result.Preview.Unchanged || result.Preview.Report != nil || result.Publication.Committed {
		t.Fatal(out, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != installed {
		t.Fatal("no-op rewrote source")
	}
	out, err = runCommand(t, "--update", "-dir", dir, "-repo-ref", "fixture")
	if err != nil || !strings.Contains(out, "no changes") {
		t.Fatal(out, err)
	}
}
func TestMigrationUpdateCLIRejectsConflictsBlockedAndOutputFailures(t *testing.T) {
	dir := migrationCLIReportFixture(t)
	base := []string{"-dir", dir, "-repo-ref", "fixture"}
	for _, args := range [][]string{{"--write"}, {"--update", "-listfiles"}, {"--update", "-file", "core.yaml"}, {"--update", "-keep-bak"}, {"--update=false"}, {"--update", "-detailed"}, {"--update", "-snapshot", "unused"}} {
		if out, err := runCommand(t, append(append([]string{}, base...), args...)...); err == nil {
			t.Fatal(out, args)
		}
	}
	before := readFile(t, filepath.Join(dir, "core.yaml"))
	args := append(append([]string{}, base...), "--update", "--write")
	if err := runCLI(args, v2BrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != before {
		t.Fatal("wrote despite failed preview output")
	}
	writeFixture(t, dir, "core.yaml", strings.Replace(before, "status: planned", "status: implemented", 1))
	out, err := runCommand(t, append(args, "-json")...)
	if !errors.Is(err, governance.ErrMigrationReportBlocked) || !json.Valid([]byte(out)) || !strings.Contains(out, `"status": "blocked"`) {
		t.Fatal(out, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != strings.Replace(before, "status: planned", "status: implemented", 1) {
		t.Fatal("forced blocked migration")
	}
	help, err := runCommand(t, "--help")
	if err != nil || !strings.Contains(help, "-update") || !strings.Contains(help, "-keep-bak") {
		t.Fatal(help, err)
	}
}
