package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/governance"
)

func claimsCLIFixture(t *testing.T) string {
	t.Helper()
	dir := v2ReadFixture(t)
	writeFixture(t, filepath.Dir(dir), governance.ActiveDecisionsPath, "schema_version: 1\ndecisions: []\n")
	return dir
}
func TestClaimsCLIHelpPreviewWriteAndLeaseProtection(t *testing.T) {
	dir := claimsCLIFixture(t)
	if out, err := runCommand(t, "-help"); err != nil || !strings.Contains(out, "yamlstatus claims") || !strings.Contains(out, "yamlstatus ready") {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "claims", "-help"); err != nil || !strings.Contains(out, "recover-expired") {
		t.Fatal(out, err)
	}
	out, err := runCommand(t, "claims", "claim", "-dir", dir, "-by", "Codex", "-json", "Z-000003")
	if err != nil {
		t.Fatal(out, err)
	}
	var preview struct {
		Preview bool                  `json:"preview"`
		After   []governance.Claim    `json:"after"`
		Diffs   []decisionClosureDiff `json:"diffs"`
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil || !preview.Preview || len(preview.After) != 1 || len(preview.Diffs) != 1 {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".yamlstatus")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview mutated store", err)
	}
	out, err = runCommand(t, "claims", "claim", "-dir", dir, "-by", "Codex", "-write", "-json", "Z-000003")
	if err != nil || !strings.Contains(out, `"preview":false`) {
		t.Fatal(out, err)
	}
	original := readFile(t, filepath.Join(dir, governance.ClaimsRelativePath))
	if out, err := runCommand(t, "claims", "claim", "-dir", dir, "-by", "Claude", "-write", "Z-000003"); err == nil || !strings.Contains(err.Error(), "reserved by Codex") {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "claims", "renew", "-dir", dir, "-by", "Claude", "-write", "Z-000003"); err == nil {
		t.Fatal(out, err)
	}
	if got := readFile(t, filepath.Join(dir, governance.ClaimsRelativePath)); got != original {
		t.Fatal("failed claim changed state")
	}
	out, err = runCommand(t, "claims", "renew", "-dir", dir, "-by", "Codex", "-lease", "3h", "-write", "-json", "Z-000003")
	if err != nil {
		t.Fatal(out, err)
	}
	var renewed struct {
		After []governance.Claim `json:"after"`
	}
	state, parseErr := governance.ParseClaims("claims.yaml", []byte(original), true)
	if err := json.Unmarshal([]byte(out), &renewed); err != nil || parseErr != nil || len(renewed.After) != 1 || renewed.After[0].ClaimedAt != state.Records()[0].ClaimedAt {
		t.Fatal(out, err, parseErr)
	}

	out, err = runCommand(t, "claims", "list", "-dir", dir, "-active", "-json")
	var list governance.ClaimListing
	if err != nil || json.Unmarshal([]byte(out), &list) != nil || len(list.Claims) != 1 || !list.Claims[0].Active {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "ready", "-dir", dir, "-target", "0.1.1", "-json")
	var report governance.ReadinessReport
	if err != nil || json.Unmarshal([]byte(out), &report) != nil {
		t.Fatal(out, err)
	}
	blocked := false
	for _, p := range report.Points {
		if p.ID == "Z-000003" {
			blocked = !p.Ready && len(p.Reasons) == 1 && p.Reasons[0].Kind == "claim"
		}
	}
	if !blocked {
		t.Fatal(out)
	}
	if out, err := runCommand(t, "claims", "release", "-dir", dir, "-by", "Claude", "-write", "Z-000003"); err == nil {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "claims", "release", "-dir", dir, "-by", "Codex", "-write", "Z-000003")
	if err != nil || !strings.Contains(out, "Committed release") {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "claims", "recover-expired", "-dir", dir, "-write")
	if err != nil || !strings.Contains(out, "unchanged=true") {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "claims", "list", "-dir", dir)
	if err != nil || !strings.Contains(out, "No matching") {
		t.Fatal(out, err)
	}
}
func TestClaimsCLIValidationAndReadinessViews(t *testing.T) {
	dir := claimsCLIFixture(t)
	for _, args := range [][]string{
		{"claims", "unknown"}, {"claims", "list", "-write"}, {"claims", "claim", "-dir", dir, "Z-000003"}, {"claims", "claim", "-dir", dir, "-by", "Codex", "-lease", "-1s", "Z-000003"}, {"claims", "claim", "-dir", dir, "-by", "Codex", "Z-000001"}, {"claims", "recover-expired", "-by", "Codex"}, {"ready", "-dir", dir, "-scope", "bad"}, {"ready", "-dir", dir, "-target", "0.1.1", "-through", "0.2.0"}, {"ready", "-dir", dir, "extra"}, {"ready", "-dir", dir, "-target", "bad"},
	} {
		out, err := runCommand(t, args...)
		if err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"ready", "-dir", dir}, {"ready", "-dir", dir, "-scope", "library", "-through", "0.2.0", "-json"}, {"ready", "-dir", dir, "-target", "99.0.0", "-json"}} {
		out, err := runCommand(t, args...)
		if err != nil {
			t.Fatal(out, err)
		}
		if args[len(args)-1] == "-json" && !json.Valid([]byte(out)) {
			t.Fatal(out)
		}
	}
	for _, command := range []string{"claims", "ready"} {
		args := []string{command, "-dir", dir}
		if command == "claims" {
			args = []string{command, "list", "-dir", dir}
		}
		if err := runCLI(args, v2BrokenWriter{}, v2BrokenWriter{}); err == nil {
			t.Fatal("output failure swallowed", command)
		}
	}
	legacy := governanceFixture(t, map[string]string{"core.yaml": messyFragment})
	if out, err := runCommand(t, "ready", "-dir", legacy, "-json"); err == nil || strings.Contains(out, `"ready"`) {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "claims", "claim", "-dir", legacy, "-by", "Codex", "-write", "CORE-000001"); err == nil {
		t.Fatal(out, err)
	}
}
func TestOperationalClaimsExcludedFromBothStatisticsSchemas(t *testing.T) {
	for _, v2 := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "v2"}[v2], func(t *testing.T) {
			var dir string
			if v2 {
				dir = claimsCLIFixture(t)
			} else {
				dir = governanceFixture(t, map[string]string{"core.yaml": messyFragment})
			}
			before, err := runCommand(t, "-dir", dir, "-listfiles", "-json")
			if err != nil {
				t.Fatal(before, err)
			}
			writeFixture(t, dir, ".yamlstatus/claims.yaml", "malformed operational data deliberately excluded\n")
			after, err := runCommand(t, "-dir", dir, "-listfiles", "-json")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal(before, after, err)
			}
		})
	}
}
