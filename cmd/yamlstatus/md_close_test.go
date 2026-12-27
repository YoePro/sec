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

func TestMDClosePreviewWriteFullPayloadAndRetry(t *testing.T) {
	root, dir := mdArchiveFixture(t)
	before := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath))
	args := []string{"md", "close", "-dir", dir, "-resolved", "-synchronized"}
	out, err := runCommand(t, append(args, "-json", "MD-010")...)
	if err != nil {
		t.Fatal(out, err)
	}
	var report struct {
		SchemaVersion int  `json:"schema_version"`
		Preview       bool `json:"preview"`
		governance.DecisionClosurePreview
		Diffs []decisionClosureDiff `json:"diffs"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.Preview || report.AlreadyArchived || len(report.Diffs) != 2 || report.Record.ID != "MD-010" || !strings.Contains(report.Diffs[0].Diff, "--- missing-decisions.yaml") || !strings.Contains(report.Diffs[1].Diff, "+  - id: MD-010") {
		t.Fatal(out, err)
	}
	if got := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)); got != before {
		t.Fatal("preview changed active data")
	}
	if _, err := os.Stat(filepath.Join(root, governance.ArchivedDecisionsPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview created archive", err)
	}
	out, err = runCommand(t, append(args, "-write", "-json", "MD-010")...)
	if err != nil {
		t.Fatal(out, err)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.Preview || report.AlreadyArchived || len(report.Diffs) != 2 {
		t.Fatal(out, err)
	}
	pair, err := governance.ReadDecisionRegisters(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := pair.Snapshot()
	if len(snapshot.Active.Decisions) != 0 || len(snapshot.Archive.Decisions) != 1 || snapshot.Archive.Decisions[0].Description != "Retain this complete record." || snapshot.Archive.Decisions[0].Classification != "architectural" || snapshot.Archive.Decisions[0].Status != "decided-implementation-pending" || *snapshot.Active.LastID != "MD-900" {
		t.Fatal(snapshot)
	}
	active, archive := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)), readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath))
	out, err = runCommand(t, append(args, "-write", "MD-010")...)
	if err != nil || !strings.Contains(out, "already archived; preserved unchanged") {
		t.Fatal(out, err)
	}
	if active != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) || archive != readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)) {
		t.Fatal("retry changed registers")
	}
}

func TestMDCloseRequiresReviewAndRejectsBadContext(t *testing.T) {
	root, dir := mdArchiveFixture(t)
	before := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath))
	for _, args := range [][]string{
		{"md", "close", "-dir", dir, "MD-010"},
		{"md", "close", "-dir", dir, "-write", "-resolved", "MD-010"},
		{"md", "close", "-dir", dir, "-write", "-synchronized", "MD-010"},
		{"md", "close", "-dir", dir, "-resolved", "-synchronized", "MD-999"},
		{"md", "close", "-dir", dir, "-resolved", "-synchronized", "wrong"},
		{"md", "close", "-dir", dir, "-resolved", "-synchronized", "MD-010", "extra"},
	} {
		if out, err := runCommand(t, args...); err == nil || out != "" {
			t.Fatal("invalid close accepted", args, out, err)
		}
		if before != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) {
			t.Fatal("rejected closure changed active record")
		}
	}
	writeFixture(t, root, governance.ArchivedDecisionsPath, mdArchiveActiveFixture)
	if out, err := runCommand(t, "md", "close", "-dir", dir, "-write", "-resolved", "-synchronized", "MD-010"); err == nil || out != "" {
		t.Fatal("duplicate cross-register identity accepted", out, err)
	}
	if before != readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)) || before != readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)) {
		t.Fatal("duplicate data changed")
	}
	out, err := runCommand(t, "help", "md")
	if err != nil || !strings.Contains(out, "md close") || !strings.Contains(out, "-resolved") || !strings.Contains(out, "-synchronized") {
		t.Fatal(out, err)
	}
	for _, asJSON := range []bool{false, true} {
		err := printDecisionClosure(v2BrokenWriter{}, governance.DecisionClosurePreview{ID: "MD-010", Changes: []governance.WorkspaceChange{{Path: governance.ActiveDecisionsPath, Data: []byte("new")}}}, true, asJSON)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("lost writer error", err)
		}
	}
}
