package main

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// indexYAML builds a schema-valid index.yaml registering fragments in
// sorted order; "name=library" registers name with implementation_scope:
// library.
func indexYAML(fragments ...string) string {
	sorted := append([]string(nil), fragments...)
	sort.Strings(sorted)
	var text strings.Builder
	text.WriteString("schema_version: 1\npurpose: Test registry.\nstatus_values:\n  implemented: done\n  partial: some\n  planned: none\nfragments:\n")
	for _, fragment := range sorted {
		path, scope, library := strings.Cut(fragment, "=")
		text.WriteString("  - path: " + path + "\n    owns: " + strings.TrimSuffix(path, ".yaml") + "\n")
		if library {
			text.WriteString("    implementation_scope: " + scope + "\n")
		}
	}
	return text.String()
}

// indexHeader is a valid index prefix; tests append fragments entries.
const indexHeader = "schema_version: 1\npurpose: Test registry.\nstatus_values:\n  implemented: done\n  partial: some\n  planned: none\n"

const validFragment = "schema_version: 1\narea: core\npurpose: Core.\nintegrations: []\n"

// Every index defect is reported by check with the index file, the field and
// the reason, and statistics refuse an index they cannot trust instead of
// silently ignoring it.
func TestInvalidIndexIsReportedWithFieldAndReason(t *testing.T) {
	cases := []struct {
		name  string
		index string
		want  []string
	}{
		{"does not load", "schema_version: 1\nschema_version: 1\n",
			[]string{`index.yaml: (fragment): does not load: :2: duplicate key "schema_version" (first defined at line 1)`}},
		{"not a mapping", "- path: core.yaml\n",
			[]string{"index.yaml:1: (fragment): index.yaml must be a mapping, not a list"}},
		{"missing required fields", "legacy_migration:\n  completed: \"2026-10-10\"\n",
			[]string{"index.yaml:1: schema_version: required field is missing"}},
		{"missing fragments", "schema_version: 1\n",
			[]string{"index.yaml:1: fragments: required field is missing"}},
		{"version type", "schema_version: \"1\"\nfragments: []\n",
			[]string{`index.yaml:1: schema_version: must be an integer, got the text "1"`}},
		{"field types", "schema_version: 1\npurpose: [a]\nstatus_values: [implemented]\nlegacy_migration: done\nfragments:\n  path: core.yaml\n",
			[]string{"index.yaml:2: purpose: must be non-empty text, got a list",
				"index.yaml:3: status_values: must be a mapping from status to its meaning, not a list",
				"index.yaml:4: legacy_migration: must be a mapping, not a scalar",
				"index.yaml:6: fragments: must be a list of fragment registrations, not a mapping"}},
		{"unsupported version", strings.Replace(indexHeader, "schema_version: 1", "schema_version: 99", 1) + "fragments:\n  - path: core.yaml\n    owns: core\n",
			[]string{"index.yaml:1: schema_version: version 99 is not supported; supported: 1"}},
		{"unknown fields", indexHeader + "fragment:\n  - path: core.yaml\nfragments:\n  - path: core.yaml\n    owns: core\n    scope: library\n",
			[]string{"index.yaml:7: fragment: unknown index field for schema_version 1", "index.yaml:12: fragments[1].scope: unknown fragment field; expected path, owns, implementation_scope"}},
		{"entries", indexHeader + "fragments:\n  - core.yaml\n  - owns: nothing\n  - path: core.yaml\n  - path: core.yaml\n    owns: \"\"\n",
			[]string{`index.yaml:8: fragments[1]: must be a mapping with path and owns, not the text "core.yaml"`,
				"index.yaml:9: fragments[2].path: required field is missing", "index.yaml:10: fragments[3].owns: required field is missing",
				"index.yaml:12: fragments[4].owns: must be non-empty text"}},
		{"duplicate registration", indexHeader + "fragments:\n  - path: core.yaml\n    owns: core\n  - path: core.yaml\n    owns: again\n",
			[]string{"index.yaml:10: fragments[2].path: fragment core.yaml is already registered at line 8"}},
		{"implementation scope", indexHeader + "fragments:\n  - path: core.yaml\n    owns: core\n    implementation_scope: Library\n",
			[]string{`index.yaml:10: fragments[1].implementation_scope: the text "Library" is not a valid implementation scope; use compiler or library`}},
		{"paths", indexHeader + "fragments:\n" +
			"  - path: core.yaml\n    owns: core\n" +
			"  - path: ../outside.yaml\n    owns: outside\n" +
			"  - path: sub/../../escape.yaml\n    owns: escape\n" +
			"  - path: /etc/absolute.yaml\n    owns: absolute\n" +
			"  - path: ./core.yaml\n    owns: dotted\n" +
			"  - path: notes.md\n    owns: notes\n" +
			"  - path: index.yaml\n    owns: itself\n" +
			"  - path: licensing/register.yaml\n    owns: legal\n",
			[]string{`fragments[2].path: "../outside.yaml" escapes the governance directory`,
				`fragments[3].path: "sub/../../escape.yaml" escapes the governance directory`,
				`fragments[4].path: "/etc/absolute.yaml" is absolute; register a path relative to the governance directory`,
				`fragments[5].path: "./core.yaml" is not canonical; write "core.yaml"`,
				`fragments[6].path: "notes.md" is not a YAML fragment`,
				"fragments[7].path: index.yaml cannot register itself as a fragment",
				`fragments[8].path: "licensing/register.yaml" lies in a non-ledger register directory`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFixture(t, dir, "core.yaml", validFragment)
			writeFixture(t, dir, "index.yaml", tc.index)
			out, err := runCommand(t, "check", "-dir", dir)
			if err == nil {
				t.Fatalf("check accepted an invalid index\n%s", out)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q", want)
				}
			}
			if t.Failed() {
				t.Log(out)
			}
			if _, err := collectStats(dir); err == nil || !strings.Contains(err.Error(), "invalid governance index") {
				t.Fatalf("statistics used an invalid index: %v", err)
			}
		})
	}
}

// Missing and unregistered fragments are registry problems of check; an
// unregistered fragment is reported even when it does not load.
func TestRegistryReportsMissingAndUnregisteredFragments(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "core.yaml", validFragment)
	writeFixture(t, dir, "nested/extra.yaml", validFragment)
	writeFixture(t, dir, "broken.yaml", "a: 1\na: 2\n")
	writeFixture(t, dir, "licensing/register.yaml", "not: ledger\n")
	writeFixture(t, dir, "index.yaml", indexYAML("core.yaml", "gone.yaml", "nested/gone.yml"))
	out, _ := runCommand(t, "check", "-dir", dir)
	for _, want := range []string{
		"nested/extra.yaml: (fragment): fragment is not listed in index.yaml",
		"broken.yaml: (fragment): fragment is not listed in index.yaml",
		"index.yaml: fragments: listed fragment gone.yaml does not exist",
		"index.yaml: fragments: listed fragment nested/gone.yml does not exist",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "licensing") {
		t.Errorf("non-ledger register was checked\n%s", out)
	}
}

// A fragment's schema_version uses the same supported-version rule.
func TestFragmentSchemaVersionIsValidated(t *testing.T) {
	dir := governanceFixture(t, map[string]string{
		"core.yaml":  strings.Replace(validFragment, "schema_version: 1", "schema_version: 2", 1),
		"other.yaml": strings.Replace(validFragment, "schema_version: 1", "schema_version: one", 1),
	})
	out, err := runCommand(t, "check", "-dir", dir)
	if err == nil {
		t.Fatalf("check accepted unsupported fragment versions\n%s", out)
	}
	for _, want := range []string{
		"core.yaml:1: (fragment): schema_version version 2 is not supported; supported: 1",
		`other.yaml:1: (fragment): schema_version must be an integer, got the text "one"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
}

// Library scope from an invalid index used to be dropped silently, counting
// library work as compiler implementation; now the statistics stop.
func TestInvalidScopeStopsStatisticsInsteadOfMiscounting(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "core.yaml", "integrations:\n  - id: core.one\n    status: partial\n    remaining: [a]\n")
	writeFixture(t, dir, "stdlib.yaml", "integrations:\n  - id: stdlib.one\n    status: planned\n    remaining: [b, c]\n")
	writeFixture(t, dir, "index.yaml", strings.Replace(indexYAML("core.yaml", "stdlib.yaml=library"), "implementation_scope: library", "implementation_scope: libary", 1))
	out, err := runCommand(t, "-dir", dir)
	if err == nil || !strings.Contains(err.Error(), `fragments[2].implementation_scope: the text "libary" is not a valid implementation scope`) {
		t.Fatalf("statistics ran with an invalid scope: %v\n%s", err, out)
	}
	if _, err := runCommand(t, "-dir", dir, "--listfiles"); err == nil {
		t.Fatal("listfiles ran with an invalid scope")
	}
}

// Editing validates statuses against a trusted index only.
func TestEditRejectsInvalidIndexInsteadOfSkippingStatusCheck(t *testing.T) {
	dir := governanceFixture(t, map[string]string{"core.yaml": validFragment})
	writeFixture(t, dir, "index.yaml", "schema_version: 1\nstatus_values: [implemented]\n")
	if _, err := runCommand(t, "new", "-dir", dir, "-summary", "S.", "core.yaml", "core.new"); err == nil || !strings.Contains(err.Error(), "status_values: must be a mapping") {
		t.Fatalf("new skipped an invalid index: %v", err)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "core.yaml")), "integrations: []") {
		t.Fatal("new changed a fragment despite the invalid index")
	}
}

// Standalone YAML analysis needs no index: a single file and a directory
// without index.yaml are analyzed as before.
func TestStandaloneAnalysisNeedsNoIndex(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "core.yaml", "integrations:\n  - id: core.one\n    status: partial\n    implemented: [a]\n    remaining: [b]\n")
	for _, input := range []string{dir, filepath.Join(dir, "core.yaml")} {
		stats, err := collectStats(input)
		if err != nil || stats.TotalObjects != 1 || stats.TotalRemaining != 1 {
			t.Fatalf("collectStats(%s) = %+v, %v", input, stats, err)
		}
	}
	headerOnly := t.TempDir()
	writeFixture(t, headerOnly, "core.yaml", validFragment)
	if out, err := runCommand(t, "check", "-dir", headerOnly); err != nil {
		t.Fatalf("check without index: %v\n%s", err, out)
	}
	// -file names one fragment of an indexed directory and keeps working.
	writeFixture(t, dir, "index.yaml", indexYAML("core.yaml"))
	if out, err := runCommand(t, "-dir", dir, "-file", "core.yaml", "-random"); err != nil {
		t.Fatalf("-file with a valid index: %v\n%s", err, out)
	}
}
