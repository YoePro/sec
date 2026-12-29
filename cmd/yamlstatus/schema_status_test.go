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

// Retired update options must never reopen a writer, allocate IDs or manufacture
// backups. The successful no-op JSON shape remains available to existing users.
func TestSchemaStatusAfterConverterRetirementReadOnly(t *testing.T) {
	dir := v2ReadFixture(t)
	before := map[string]string{}
	for _, name := range []string{"index.yaml", "z.yaml", "a.yaml"} {
		before[name] = readFile(t, filepath.Join(dir, name))
	}
	for _, options := range [][]string{{"--update"}, {"--update", "--write"}, {"--update", "--write", "--keep-bak"}} {
		args := append(append([]string{}, options...), "-dir", dir, "-json")
		out, err := runCommand(t, args...)
		var result struct {
			Kind    string `json:"kind"`
			Preview struct {
				Unchanged bool `json:"unchanged"`
			} `json:"preview"`
			Publication governance.PublicationResult `json:"publication"`
		}
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Kind != "governance-migration-update" || !result.Preview.Unchanged || result.Publication != (governance.PublicationResult{}) {
			t.Fatal(out, err)
		}
		for name, source := range before {
			if readFile(t, filepath.Join(dir, name)) != source {
				t.Fatal("status wrote source", name)
			}
			if _, err := os.Stat(filepath.Join(dir, name+".bak")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("status created a backup", name, err)
			}
		}
	}
	out, err := runCommand(t, "--update", filepath.Dir(dir))
	if err != nil || !strings.Contains(out, "no changes") || !strings.Contains(out, "retired") {
		t.Fatal(out, err)
	}
	if err := runCLI([]string{"--update", "-dir", dir, "-json"}, v2BrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("output failure swallowed", err)
	}
}

func TestSchemaStatusStrictGlobalAndExplicitVersions(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*testing.T, string)
	}{
		{"inherited", func(t *testing.T, d string) {
			s := readFile(t, filepath.Join(d, "a.yaml"))
			writeFixture(t, d, "a.yaml", strings.Replace(s, "schema_version: 2\n", "", 1))
		}},
		{"mixed", func(t *testing.T, d string) {
			s := readFile(t, filepath.Join(d, "a.yaml"))
			writeFixture(t, d, "a.yaml", strings.Replace(s, "schema_version: 2", "schema_version: 1", 1))
		}},
		{"unsupported", func(t *testing.T, d string) {
			s := readFile(t, filepath.Join(d, "a.yaml"))
			writeFixture(t, d, "a.yaml", strings.Replace(s, "schema_version: 2", "schema_version: 99", 1))
		}},
		{"counter", func(t *testing.T, d string) {
			s := readFile(t, filepath.Join(d, "index.yaml"))
			next := strings.Replace(s, "next_point_id: 10", "next_point_id: 1", 1)
			if s == next {
				t.Fatal("fixture counter missing")
			}
			writeFixture(t, d, "index.yaml", next)
		}},
		{"dangling", func(t *testing.T, d string) {
			s := readFile(t, filepath.Join(d, "a.yaml"))
			writeFixture(t, d, "a.yaml", strings.Replace(s, "description: Library work", "description: Library work\n        depends_on: [Z-999999]", 1))
		}},
		{"missing", func(t *testing.T, d string) {
			if err := os.Remove(filepath.Join(d, "a.yaml")); err != nil {
				t.Fatal(err)
			}
		}},
		{"unregistered", func(t *testing.T, d string) {
			writeFixture(t, d, "extra.yaml", "schema_version: 2\narea: extra\npurpose: Unexpected\nintegrations: []\n")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := v2ReadFixture(t)
			test.edit(t, dir)
			before := readFile(t, filepath.Join(dir, "index.yaml"))
			out, err := runCommand(t, "--update", "--write", "--keep-bak", "-dir", dir, "-json")
			if err == nil || out != "" || !strings.Contains(err.Error(), "retired") {
				t.Fatal("invalid data became success/conversion", out, err)
			}
			if readFile(t, filepath.Join(dir, "index.yaml")) != before {
				t.Fatal("status repaired invalid input")
			}
		})
	}
}

func TestRetiredConverterKeepsV1ReadCompatibility(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "governance")
	writeFixture(t, dir, "index.yaml", "schema_version: 1\nfragments: [{path: core.yaml, owns: Core}]\n")
	source := "schema_version: 1\narea: core\npurpose: Legacy reads\nintegrations: [{id: legacy.example, status: planned, remaining: [Historical task]}]\n"
	writeFixture(t, dir, "core.yaml", source)
	for _, options := range [][]string{{"--update"}, {"--update", "--write", "--keep-bak"}} {
		out, err := runCommand(t, append(options, "-dir", dir)...)
		if err == nil || out != "" || !strings.Contains(err.Error(), "converter retired") {
			t.Fatal(out, err)
		}
	}
	if out, err := runCommand(t, "--listfiles", "-json", "-dir", dir); err != nil || !json.Valid([]byte(out)) {
		t.Fatal("lost v1 reads", out, err)
	}
	if readFile(t, filepath.Join(dir, "core.yaml")) != source {
		t.Fatal("legacy data converted")
	}
	for _, args := range [][]string{{"--write"}, {"--keep-bak"}, {"--update=false"}, {"--update", "--keep-bak"}, {"--update", "-random"}, {"--update", "-file", "core.yaml"}} {
		if out, err := runCommand(t, append(args, "-dir", dir)...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"migration-report"}, {"migration-report", "-write"}} {
		if _, err := runCommand(t, args...); err == nil || !strings.Contains(err.Error(), "retired") {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{{"migration-report", "--help"}, {"help", "migration-report"}} {
		if out, err := runCommand(t, args...); err != nil || !strings.Contains(out, "retired") {
			t.Fatal(out, err)
		}
	}
}
