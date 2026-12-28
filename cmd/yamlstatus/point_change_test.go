package main

import (
	"encoding/json"
	"strings"
	"testing"

	"sec/internal/governance"
)

func TestPointChangeCLIEvidenceAndTransitions(t *testing.T) {
	dir := v2ReadFixture(t)
	original := readFile(t, dir+"/z.yaml")
	if out, err := runCommand(t, "help", "point"); err != nil || !strings.Contains(out, "-success") {
		t.Fatal(out, err)
	}
	out, err := runCommand(t, "point", "verify", "-dir", dir, "-result", "FAIL: actual check failed", "-json", "Z-000003")
	var preview struct {
		Preview bool `json:"preview"`
		governance.PointChangePreview
	}
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Preview || preview.Verification.Date == "" || preview.Verification.Command != nil {
		t.Fatal(out, err)
	}
	if readFile(t, dir+"/z.yaml") != original {
		t.Fatal("preview changed bytes")
	}
	out, err = runCommand(t, "point", "verify", "-dir", dir, "-result", "FAIL: recorded as history", "-write", "Z-000003")
	if err != nil || !strings.Contains(out, "Committed verify") {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "point", "mark-done", "-dir", dir, "-write", "Z-000003"); err == nil {
		t.Fatal("old evidence completed work", out)
	}
	out, err = runCommand(t, "point", "mark-done", "-dir", dir, "-result", "PASS: fresh actual point check", "-success", "-write", "-json", "Z-000003")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || preview.Preview || preview.To != "implemented" {
		t.Fatal(out, err)
	}
	for _, operation := range []string{"reopen", "mark-partial"} {
		out, err := runCommand(t, "point", operation, "-dir", dir, "-write", "Z-000003")
		if err != nil || !strings.Contains(out, "Committed "+operation) {
			t.Fatal(out, err)
		}
	}
	out, err = runCommand(t, "point", "mark-partial", "-dir", dir, "-write", "-json", "Z-000003")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Unchanged {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "point", "verify", "-dir", dir, "-integration", "-result", "Actual manual integration result", "-write", "-json", "compiler.example")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Integration || preview.Verification.Date == "" {
		t.Fatal(out, err)
	}
	// Historical implemented points are valid without fabricated evidence/dates.
	out, err = runCommand(t, "point", "mark-done", "-dir", dir, "-write", "-json", "Z-000001")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Unchanged {
		t.Fatal(out, err)
	}
}
func TestPointChangeCLIInvalidAndFailedOutput(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, args := range [][]string{
		{"point", "unknown"}, {"point", "verify", "-dir", dir}, {"point", "verify", "-dir", dir, "Z-000003"},
		{"point", "verify", "-dir", dir, "-result", "", "Z-000003"}, {"point", "verify", "-dir", dir, "-command", "command only", "Z-000003"},
		{"point", "mark-done", "-dir", dir, "-result", "Failure", "Z-000003"}, {"point", "mark-done", "-dir", dir, "-success", "Z-000003"},
		{"point", "reopen", "-dir", dir, "-result", "cannot silently discard", "Z-000003"},
		{"point", "verify", "-dir", dir, "-integration", "-legacy", "-result", "Actual result", "compiler.example"},
		{"point", "verify", "-dir", dir, "-result", "Actual result", "Z-999999"},
	} {
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"point", "-help"}, {"point", "reopen", "-dir", dir, "Z-000002"}, {"point", "verify", "-dir", dir, "-result", "Actual result", "-json", "Z-000003"}} {
		if err := runCLI(args, v2BrokenWriter{}, v2BrokenWriter{}); err == nil {
			t.Fatal("output failure swallowed", args)
		}
	}
	legacy := governanceFixture(t, map[string]string{"core.yaml": messyFragment})
	if out, err := runCommand(t, "point", "verify", "-dir", legacy, "-result", "Actual result", "-write", "CORE-000001"); err == nil || out != "" {
		t.Fatal("legacy data must not be migrated", out, err)
	}
}
