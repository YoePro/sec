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

const mdArchiveActiveFixture = `schema_version: 1
updated: "2026-12-27"
last_id: MD-900
purpose: Track normative gaps
classification_scale:
  blocking: Cannot proceed
decisions:
  - id: MD-010
    area: example
    rulebooks: [rules/one.md]
    description: Retain this complete record.
    classification: architectural
    status: decided-implementation-pending
`

func mdArchiveFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "governance")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, governance.ActiveDecisionsPath, mdArchiveActiveFixture)
	writeFixture(t, root, "governance/one.yaml", "id: example\nstatus: partial\nremaining: [blocked on MD-020]\n")
	return root, dir
}

func TestMDArchiveCLIHelpPreviewWriteAndNoop(t *testing.T) {
	root, dir := mdArchiveFixture(t)
	out, err := runCommand(t, "help", "md")
	if err != nil || !strings.Contains(out, "init-archive") || !strings.Contains(out, "-write") {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "md", "init-archive", "-dir", dir, "-json")
	if err != nil {
		t.Fatal(out, err)
	}
	var preview struct {
		Preview bool `json:"preview"`
		governance.DecisionArchivePreview
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil || !preview.Preview || preview.AlreadyExists || !strings.Contains(preview.Content, "decisions: []") {
		t.Fatal(out, err)
	}
	archive := filepath.Join(root, governance.ArchivedDecisionsPath)
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview wrote archive", err)
	}
	out, err = runCommand(t, "md", "init-archive", "-dir", dir, "-write")
	if err != nil || !strings.Contains(out, "Created empty") {
		t.Fatal(out, err)
	}
	if got := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)); got != mdArchiveActiveFixture {
		t.Fatal("init changed active decision data", got)
	}
	// An existing archive with a full historical record is never reset.
	historical := strings.Replace(mdArchiveActiveFixture, "MD-010", "MD-020", 1)
	writeFixture(t, root, governance.ArchivedDecisionsPath, historical)
	out, err = runCommand(t, "md", "init-archive", "-dir", dir, "-write", "-json")
	if err != nil {
		t.Fatal(out, err)
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil || preview.Preview || !preview.AlreadyExists {
		t.Fatal(out, err)
	}
	if got := readFile(t, archive); got != historical {
		t.Fatal("archive reset", got)
	}
	for _, args := range [][]string{{"md", "close"}, {"md", "init-archive", "extra"}, {"md"}} {
		if _, err := runCommand(t, args...); err == nil {
			t.Fatal("invalid md command accepted", args)
		}
	}
}

func TestMDArchiveCLIRejectsInvalidOrCollidingRegisters(t *testing.T) {
	for _, source := range []string{"", "schema_version: 99\ndecisions: []\n", mdArchiveActiveFixture} {
		root, dir := mdArchiveFixture(t)
		writeFixture(t, root, governance.ArchivedDecisionsPath, source)
		for _, write := range []bool{false, true} {
			args := []string{"md", "init-archive", "-dir", dir}
			if write {
				args = append(args, "-write")
			}
			if out, err := runCommand(t, args...); err == nil || out != "" {
				t.Fatal("invalid existing archive accepted", out, err)
			}
			if got := readFile(t, filepath.Join(root, governance.ArchivedDecisionsPath)); got != source {
				t.Fatal("invalid existing archive rewritten")
			}
			if got := readFile(t, filepath.Join(root, governance.ActiveDecisionsPath)); got != mdArchiveActiveFixture {
				t.Fatal("active record rewritten")
			}
		}
	}
}

func TestMDArchiveKeepsLegacyWordingAuditAdvisoryAndCompatible(t *testing.T) {
	root, dir := mdArchiveFixture(t)
	before, err := runCommand(t, "-dir", dir, "-md", "closed", "-json")
	if err != nil {
		t.Fatal(err)
	}
	historical := strings.Replace(mdArchiveActiveFixture, "MD-010", "MD-020", 1)
	writeFixture(t, root, governance.ArchivedDecisionsPath, historical)
	after, err := runCommand(t, "-dir", dir, "-md", "closed", "-json")
	if err != nil || before != after || !strings.Contains(after, "MD-020") {
		t.Fatal("legacy wording audit changed or inferred closure", before, after, err)
	}
	ids, err := decisionLedgerIDs(root)
	if err != nil || !ids["MD-010"] || ids["MD-020"] {
		t.Fatal("legacy projection changed membership semantics", ids, err)
	}
	for _, asJSON := range []bool{false, true} {
		err := printDecisionArchiveInit(v2BrokenWriter{}, governance.DecisionArchivePreview{File: governance.ArchivedDecisionsPath, Content: "test"}, true, asJSON)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("writer error lost", err)
		}
	}
}
