package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"sec/internal/governance"
)

func mdAdminFixture(t *testing.T) (string, string) {
	t.Helper()
	root, dir := mdArchiveFixture(t)
	writeFixture(t, root, governance.ArchivedDecisionsPath, strings.Replace(mdArchiveActiveFixture, "MD-010", "MD-020", 1))
	writeFixture(t, root, "rules/book.md", "å MD-010 then MD-020 and MD-999; not MD-0100\n")
	return root, dir
}
func mdAdminRun(t *testing.T, dir, operation string, args ...string) string {
	t.Helper()
	all := []string{"md", operation, "-dir", dir}
	all = append(all, args...)
	out, err := runCommand(t, all...)
	if err != nil {
		t.Fatal(all, out, err)
	}
	return out
}
func authoredMD(id governance.DecisionID) governance.DecisionRecord {
	return governance.DecisionRecord{ID: id, Area: "example", Rulebooks: []string{"rules/book.md"}, Description: "A deliberately authored gap\n", Classification: "architectural", Status: "open"}
}
func writeMDRecord(t *testing.T, root string, record governance.DecisionRecord) string {
	t.Helper()
	data, err := yaml.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "record.yaml", string(data))
	return filepath.Join(root, "record.yaml")
}

func TestMDListShowRefsAndCheckNamespace(t *testing.T) {
	root, dir := mdAdminFixture(t)
	beforeActive, beforeArchive := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)), readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath))
	for _, archive := range []bool{false, true} {
		args := []string{"-json"}
		expected := governance.DecisionID("MD-010")
		membership := governance.DecisionActive
		if archive {
			args = append(args, "-archive")
			expected = "MD-020"
			membership = governance.DecisionArchived
		}
		out := mdAdminRun(t, dir, "list", args...)
		var report mdReadReport
		if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Records) != 1 || report.Records[0].ID != expected || report.Records[0].Membership != membership || !report.ArchivePresent {
			t.Fatal(out, err)
		}
		out = mdAdminRun(t, dir, "show", append(args, string(expected))...)
		if !strings.Contains(out, `"description": "Retain this complete record."`) {
			t.Fatal(out)
		}
		out = mdAdminRun(t, dir, "refs", append(args, string(expected))...)
		if err := json.Unmarshal([]byte(out), &report); err != nil || report.TextReferences == nil || len(report.TextReferences.Files) == 0 || report.ReferenceCoverage != "textual-occurrences-only" {
			t.Fatal(out, err)
		}
	}
	out := mdAdminRun(t, dir, "refs", "-json", "MD-999")
	var report mdReadReport
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.View != "unknown" || report.Records[0].Membership != governance.DecisionUnknown || report.Records[0].Record != nil || len(report.TextReferences.Files) != 1 {
		t.Fatal(out, err)
	}
	if out := mdAdminRun(t, dir, "refs", "MD-999"); !strings.Contains(out, "unknown") || !strings.Contains(out, "Textual references only") {
		t.Fatal(out)
	}
	mdAdminRun(t, dir, "list")
	mdAdminRun(t, dir, "show", "MD-010")
	mdAdminRun(t, dir, "check")
	out = mdAdminRun(t, dir, "check", "-json")
	var check struct {
		Complete bool `json:"complete"`
		Active   int  `json:"active"`
		Archived int  `json:"archived"`
	}
	if err := json.Unmarshal([]byte(out), &check); err != nil || !check.Complete || check.Active != 1 || check.Archived != 1 {
		t.Fatal(out, err)
	}
	for _, args := range [][]string{{"show", "MD-020"}, {"show", "-archive", "MD-010"}, {"show", "MD-999"}, {"refs", "MD-12"}, {"check", "-archive"}, {"list", "-write"}} {
		if out, err := runCommand(t, append([]string{"md", args[0], "-dir", dir}, args[1:]...)...); err == nil || strings.Contains(out, `"schema_version"`) {
			t.Fatal("invalid read mode accepted", args, out, err)
		}
	}
	if beforeActive != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) || beforeArchive != readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)) {
		t.Fatal("read commands changed registers")
	}
}

func TestMDAddEditPreviewCommitAndNoIdentityOrArchiveChanges(t *testing.T) {
	root, dir := mdAdminFixture(t)
	active := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath))
	archive := readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath))
	record := authoredMD("MD-901")
	file := writeMDRecord(t, root, record)
	out := mdAdminRun(t, dir, "add", "-record", file, "-json")
	var report struct {
		Preview bool `json:"preview"`
		governance.DecisionChangePreview
		Diffs []decisionClosureDiff `json:"diffs"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.Preview || len(report.Diffs) != 1 || report.Record.ID != "MD-901" {
		t.Fatal(out, err)
	}
	if active != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) {
		t.Fatal("preview added decision")
	}
	mdAdminRun(t, dir, "add", "-write", "-record", file)
	pair, err := governance.ReadDecisionRegisters(t.Context(), dir)
	if err != nil || *pair.Snapshot().Active.LastID != "MD-901" {
		t.Fatal(pair, err)
	}
	record.Description = "Explicitly edited description\n"
	record.Status = "closed"
	writeMDRecord(t, root, record)
	active = readFile(t, filepath.Join(root, governance.ActiveDecisionsPath))
	mdAdminRun(t, dir, "edit", "-record", file, "MD-901")
	if active != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) {
		t.Fatal("preview edited decision")
	}
	mdAdminRun(t, dir, "edit", "-write", "-record", file, "MD-901")
	pair, err = governance.ReadDecisionRegisters(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pair.Show("MD-901", false)
	if err != nil || found.Membership != governance.DecisionActive || found.Record.Status != "closed" || found.Record.Description != record.Description {
		t.Fatal(found, err)
	}
	active = readFile(t, filepath.Join(root, governance.ActiveDecisionsPath))
	out = mdAdminRun(t, dir, "edit", "-write", "-record", file, "-json", "MD-901")
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.Unchanged || len(report.Diffs) != 0 {
		t.Fatal(out, err)
	}
	if active != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) || archive != readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)) {
		t.Fatal("unchanged edit or active mutation changed history")
	}
	for _, id := range []governance.DecisionID{"MD-010", "MD-050", "MD-0901"} {
		writeMDRecord(t, root, authoredMD(id))
		if out, err := runCommand(t, "md", "add", "-dir", dir, "-write", "-record", file); err == nil || out != "" {
			t.Fatal("reused existing ID or historical gap", id, out, err)
		}
	}
	writeMDRecord(t, root, authoredMD("MD-902"))
	if _, err := runCommand(t, "md", "edit", "-dir", dir, "-write", "-record", file, "MD-901"); err == nil {
		t.Fatal("ID renamed")
	}
	writeMDRecord(t, root, authoredMD("MD-020"))
	if _, err := runCommand(t, "md", "edit", "-dir", dir, "-write", "-record", file, "MD-020"); err == nil {
		t.Fatal("archive edited")
	}
	writeFixture(t, root, "record.yaml", "id: MD-902\nunknown: must not disappear\n")
	if _, err := runCommand(t, "md", "add", "-dir", dir, "-write", "-record", file); err == nil {
		t.Fatal("unknown/incomplete authoring record accepted")
	}
	if archive != readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)) {
		t.Fatal("rejected writes changed archive")
	}
}

func TestMDMissingOrInvalidHistoryAndHelp(t *testing.T) {
	root, dir := mdArchiveFixture(t)
	out, err := runCommand(t, "md", "check", "-dir", dir, "-json")
	if err == nil || !strings.Contains(out, `"complete":false`) {
		t.Fatal(out, err)
	}
	mdAdminRun(t, dir, "list")
	if _, err := runCommand(t, "md", "list", "-dir", dir, "-archive"); err == nil {
		t.Fatal("missing archive became empty")
	}
	for _, source := range []string{"", mdArchiveActiveFixture} {
		writeFixture(t, root, governance.ArchivedDecisionsPath, source)
		for _, operation := range []string{"list", "check"} {
			if out, err := runCommand(t, "md", operation, "-dir", dir, "-json"); err == nil || out != "" {
				t.Fatal("invalid pair yielded a report", operation, out, err)
			}
		}
	}
	out, err = runCommand(t, "help", "md")
	for _, operation := range []string{"list", "show", "add", "edit", "refs", "check", "close", "init-archive"} {
		if err != nil || !strings.Contains(out, operation) {
			t.Fatal(out, err)
		}
	}
	for _, asJSON := range []bool{false, true} {
		if err := printMDRead(v2BrokenWriter{}, mdReadReport{Records: []governance.DecisionLookup{}}, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
		if err := printMDChange(v2BrokenWriter{}, governance.DecisionChangePreview{ID: "MD-901", Operation: "add"}, true, asJSON); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	}
}
