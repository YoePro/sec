package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/governance"
)

func TestWorkSelectionCLIReadPreviewAndAtomicClaim(t *testing.T) {
	dir := claimsCLIFixture(t)
	if out, err := runCommand(t, "help", "select"); err != nil || !strings.Contains(out, "-sequential") || !strings.Contains(out, "-claim") {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "-help"); err != nil || !strings.Contains(out, "yamlstatus select") {
		t.Fatal(out, err)
	}
	out, err := runCommand(t, "select", "-dir", dir, "-sequential", "-json")
	var selected governance.WorkSelection
	if err != nil || json.Unmarshal([]byte(out), &selected) != nil || selected.Point.ID != "Z-000003" || selected.Eligible != 5 || selected.Mode != "sequential" {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-claim", "-by", "Codex", "-sequential", "-json")
	var preview struct {
		Preview bool `json:"preview"`
		governance.SelectionClaimPreview
	}
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Preview || preview.Selection.Point.ID != "Z-000003" || preview.Claim == nil {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".yamlstatus")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview created reservation state", err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-claim", "-by", "Claude", "-sequential", "-write", "-json")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || preview.Preview || preview.Selection.Point.ID != "Z-000003" {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-claim", "-by", "Codex", "-sequential", "-write")
	if err != nil || !strings.Contains(out, "Z-000002") || !strings.Contains(out, "Committed reservation by Codex") {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-scope", "library", "-id", "library.example", "-file", "a.yaml", "-json")
	if err != nil || json.Unmarshal([]byte(out), &selected) != nil || selected.Point.ID != "A-000001" {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-through", "0.1.1", "-json")
	if err != nil || json.Unmarshal([]byte(out), &selected) != nil || !selected.Empty || selected.Point != nil || selected.Eligible != 0 {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-claim", "-by", "Codex", "-write", "-target", "99.0.0", "-json")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Selection.Empty || preview.Claim != nil {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "select", "-dir", dir, "-target", "99.0.0")
	if err != nil || !strings.Contains(out, "No eligible ready work") {
		t.Fatal(out, err)
	}
}
func TestWorkSelectionCLIValidationAndOutputFailure(t *testing.T) {
	dir := claimsCLIFixture(t)
	for _, args := range [][]string{
		{"select", "-dir", dir, "-write"}, {"select", "-dir", dir, "-by", "Codex"}, {"select", "-dir", dir, "-lease", "2h"},
		{"select", "-dir", dir, "-claim"}, {"select", "-dir", dir, "-claim", "-by", " "}, {"select", "-dir", dir, "-claim", "-by", "Codex", "-lease", "-1s"},
		{"select", "-dir", dir, "-claim", "-by", "Codex", "-force"}, {"select", "-dir", dir, "extra"},
		{"select", "-dir", dir, "-scope", "invalid"}, {"select", "-dir", dir, "-target", "0.1.1", "-through", "0.2.0"},
		{"select", "-dir", dir, "-target", "bad"}, {"select", "-dir", dir, "-file", "missing.yaml"}, {"select", "-dir", dir, "-id", "missing"},
	} {
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"select", "-dir", dir, "-json"}, {"select", "-dir", dir, "-target", "99.0.0"}, {"select", "-dir", dir, "-claim", "-by", "Codex", "-json"}, {"select", "-dir", dir, "-claim", "-by", "Codex"}} {
		if err := runCLI(args, v2BrokenWriter{}, v2BrokenWriter{}); err == nil {
			t.Fatal("output failure swallowed", args)
		}
	}
	legacy := governanceFixture(t, map[string]string{"core.yaml": messyFragment})
	for _, args := range [][]string{{"select", "-dir", legacy, "-json"}, {"select", "-dir", legacy, "-claim", "-by", "Codex", "-write"}} {
		if out, err := runCommand(t, args...); err == nil || json.Valid([]byte(out)) {
			t.Fatal("v1 selection must not claim validated readiness", out, err)
		}
	}
}
