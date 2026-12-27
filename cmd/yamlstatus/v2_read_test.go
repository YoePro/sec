package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/governance"
)

func v2ReadFixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "governance")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "index.yaml", `schema_version: 2
purpose: Read adapter tests
default_target_version: "0.1.1"
fragments:
  - path: z.yaml
    owns: Compiler
    point_prefix: Z
    next_point_id: 10
  - path: a.yaml
    owns: Library
    point_prefix: A
    next_point_id: 10
    implementation_scope: library
`)
	writeFixture(t, dir, "z.yaml", `schema_version: 2
area: compiler
purpose: Compiler read adapter
integrations:
  - id: compiler.example
    rules: [rules/example.md]
    implemented:
      - id: Z-000001
        description: Complete
        implemented_in: "0.1.0"
    partial:
      - id: Z-000002
        description: Prerelease work
        target_version: "0.2.0-rc.1+one"
    remaining:
      - id: Z-000003
        description: Current work
        code: [internal/example.go]
      - id: Z-000004
        description: Future work
        target_version: "0.2.0"
      - id: Z-000005
        description: Build work
        target_version: "0.2.0+build"
  - id: compiler.empty
    implemented: []
    partial: []
    remaining: []
  - id: compiler.future
    implemented: []
    partial: []
    remaining:
      - id: Z-000006
        description: Much later
        target_version: "1.0.0"
`)
	writeFixture(t, dir, "a.yaml", `schema_version: 2
area: library
purpose: Explicit library read adapter
integrations:
  - id: library.example
    implemented: []
    partial: []
    remaining:
      - id: A-000001
        description: Library work
`)
	return dir
}

func v2Run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runCommand(t, append([]string{"-dir", dir}, args...)...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

type v2TestEnvelope struct {
	SchemaVersion int             `json:"schema_version"`
	Kind          string          `json:"kind"`
	Context       v2ReadContext   `json:"context"`
	Data          json.RawMessage `json:"data"`
}

func v2Envelope(t *testing.T, out string) v2TestEnvelope {
	t.Helper()
	var report v2TestEnvelope
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err, out)
	}
	if report.SchemaVersion != 2 || report.Context.ReadinessValidated {
		t.Fatal(out)
	}
	if err := validateV2ReadContext(&report.Context); err != nil {
		t.Fatal(err, out)
	}
	return report
}

func TestV2ReadListfilesAndDetailed(t *testing.T) {
	dir := v2ReadFixture(t)
	before := map[string]string{}
	for _, file := range []string{"index.yaml", "z.yaml", "a.yaml"} {
		before[file] = readFile(t, filepath.Join(dir, file))
	}
	envelope := v2Envelope(t, v2Run(t, dir, "-listfiles", "-json"))
	var listing fileChecklistReport
	if err := json.Unmarshal(envelope.Data, &listing); err != nil {
		t.Fatal(err)
	}
	if envelope.Context.Scope != governance.AllStatistics || len(listing.Files) != 2 || listing.Files[0].File != "a.yaml" || listing.Files[0].ImplementationScope != "library" || listing.Files[1].Remaining.Count != 4 || listing.Files[1].Remaining.Percentage != float64(4)/6*100 {
		t.Fatal(listing, envelope)
	}
	plain := v2Run(t, dir, "-listfiles")
	if !strings.Contains(plain, "readiness not evaluated") || !strings.Contains(plain, "[library]") || strings.Index(plain, "a.yaml") > strings.Index(plain, "z.yaml") {
		t.Fatal(plain)
	}
	for _, tc := range []struct {
		args                            []string
		implemented, partial, remaining int
		scope                           governance.StatisticsScope
	}{
		{nil, 1, 1, 4, governance.CompilerStatistics},
		{[]string{"-scope", "all"}, 1, 1, 5, governance.AllStatistics},
		{[]string{"-scope", "library"}, 0, 0, 1, governance.LibraryStatistics},
		{[]string{"-target", "0.1.1"}, 1, 0, 1, governance.CompilerStatistics},
		{[]string{"-target", "0.2.0"}, 0, 0, 1, governance.CompilerStatistics},
		{[]string{"-target", "0.2.0+build"}, 0, 0, 1, governance.CompilerStatistics},
		{[]string{"-through", "0.2.0"}, 1, 1, 3, governance.CompilerStatistics},
		{[]string{"-through", "0.2.0-rc.1"}, 1, 1, 1, governance.CompilerStatistics},
	} {
		out := v2Run(t, dir, append([]string{"-detailed", "-json"}, tc.args...)...)
		var report governance.DetailedStatisticsReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		points := report.Totals.Selected.Points
		if report.GovernanceSchemaVersion != 2 || report.Scope != tc.scope || points.Implemented.Count != tc.implemented || points.Partial.Count != tc.partial || points.Remaining.Count != tc.remaining || report.Totals.Compiler.Points.Total+report.Totals.Library.Points.Total == 0 {
			t.Fatal(tc, out)
		}
	}
	for _, args := range [][]string{{}, {"-verbose"}, {"-html"}, {"-itemonly"}, {"-detailed"}, {"-json"}} {
		v2Run(t, dir, args...)
	}
	for file, want := range before {
		if got := readFile(t, filepath.Join(dir, file)); got != want {
			t.Fatal("read modified source", file)
		}
	}
	out, err := runCommand(t, "check", "-dir", dir)
	if err != nil || !strings.Contains(out, "workspace-integrity-only") {
		t.Fatal(out, err)
	}
}

func TestV2ReadSelectionSearchAndReferences(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, file := range []string{"z.yaml", filepath.Join(dir, "z.yaml")} {
		report := v2Envelope(t, v2Run(t, dir, "-file", file, "-target", "0.1.1", "-json"))
		var point SelectedPoint
		if err := json.Unmarshal(report.Data, &point); err != nil {
			t.Fatal(err)
		}
		if point.Line != 16 || point.ID != "compiler.example" {
			t.Fatal(point)
		}
		if !strings.Contains(string(report.Data), "Z-000003") || !strings.Contains(string(report.Data), "z.yaml") {
			t.Fatal(string(report.Data))
		}
	}
	for _, args := range [][]string{{"-id", "compiler.example", "-point", "1"}, {"-random", "-target", "0.1.1", "-exclude", "Library"}, {"-id", "library.example"}, {"-grep", "current", "-target", "0.1.1"}, {"-grep", "absent"}} {
		v2Envelope(t, v2Run(t, dir, append(args, "-json")...))
	}
	report := v2Envelope(t, v2Run(t, dir, "-uses", "internal/example.go", "-target", "0.1.1", "-json"))
	if !strings.Contains(string(report.Data), "compiler.example") || !strings.Contains(string(report.Data), "remaining[0].code") {
		t.Fatal(string(report.Data))
	}
	report = v2Envelope(t, v2Run(t, dir, "-uses", "internal/example.go", "-target", "0.2.0", "-json"))
	if strings.Contains(string(report.Data), "compiler.example") {
		t.Fatal("excluded point leaked", string(report.Data))
	}
	out, err := runCommand(t, "-dir", dir, "-paths", "-target", "0.1.1", "-json")
	if err == nil {
		t.Fatal("missing paths accepted")
	}
	v2Envelope(t, out)
	for _, name := range []string{"rules/example.md", "internal/example.go"} {
		path := filepath.Join(filepath.Dir(dir), name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	v2Run(t, dir, "-paths", "-go")
	v2Run(t, dir, "-paths", "-json")
	for _, args := range [][]string{{"-target", "0.1.1", "-through", "0.2.0"}, {"-scope", "other"}, {"-file", "../outside.yaml"}, {"-file", "z.txt"}, {"-grep", "work", "-file", "missing.yaml"}, {"-id", "unknown"}, {"-id", "compiler.example", "-point", "-1"}, {"-listfiles", "-grep", "work"}, {"-snapshot", "x", "-json"}, {"-grep", ""}, {"-target", "invalid"}, {"-diagnostics"}} {
		if out, err := runCommand(t, append([]string{"-dir", dir}, args...)...); err == nil {
			t.Fatal("invalid options accepted", args, out)
		}
	}
}

func TestV2ReadSnapshotsAndDiff(t *testing.T) {
	dir := v2ReadFixture(t)
	baseline := filepath.Join(t.TempDir(), "counts.json")
	v2Run(t, dir, "-snapshot", baseline, "-target", "0.1.1")
	snapshot, err := readCountSnapshot(baseline)
	if err != nil || snapshot.SchemaVersion != 2 || snapshot.Context.Scope != governance.AllStatistics {
		t.Fatal(snapshot, err)
	}
	if snapshot.Entries[2].Status != "out-of-scope" {
		t.Fatal(snapshot)
	}
	v2Envelope(t, v2Run(t, dir, "-diff", baseline, "-target", "0.1.1", "-json"))
	for _, args := range [][]string{{"-snapshot", baseline, "-target", "0.1.1"}, {"-diff", baseline}, {"-diff", baseline, "-target", "0.1.1", "-scope", "compiler"}} {
		if _, err := runCommand(t, append([]string{"-dir", dir}, args...)...); err == nil {
			t.Fatal("incompatible snapshot accepted", args)
		}
	}
	old := countSnapshot{SchemaVersion: 1, Entries: []countEntry{}}
	legacy := filepath.Join(t.TempDir(), "v1.json")
	if err := writeCountSnapshot(legacy, old); err != nil {
		t.Fatal(err)
	}
	if _, err := runCommand(t, "-dir", dir, "-diff", legacy); err == nil {
		t.Fatal("mixed schema comparison accepted")
	}
	v1dir := governanceFixture(t, map[string]string{"core.yaml": validFragment})
	if _, err := runCommand(t, "-dir", v1dir, "-diff", baseline); err == nil {
		t.Fatal("reverse mixed schema comparison accepted")
	}
}

func TestV2ReadHEADAndWholeWorkspaceValidation(t *testing.T) {
	dir := v2ReadFixture(t)
	root := filepath.Dir(dir)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	git("init", "-q")
	git("add", "governance/index.yaml", "governance/a.yaml", "governance/z.yaml")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	v2Run(t, dir, "-listfiles") // Initialize the documented operational lock before comparing Git state.
	before := exec.Command("git", "-C", root, "status", "--porcelain")
	want, err := before.Output()
	if err != nil {
		t.Fatal(err)
	}
	v2Envelope(t, v2Run(t, dir, "-diff", "HEAD", "-target", "0.1.1", "-json"))
	after, err := exec.Command("git", "-C", root, "status", "--porcelain").Output()
	if err != nil || !reflect.DeepEqual(want, after) {
		t.Fatal("HEAD diff changed checkout", string(want), string(after), err)
	}
	source := readFile(t, filepath.Join(dir, "a.yaml"))
	for _, invalid := range []string{strings.Replace(source, "schema_version: 2", "schema_version: 1", 1), strings.Replace(source, "A-000001", "Z-000003", 1), strings.Replace(source, "A-000001", "A-000011", 1)} {
		writeFixture(t, dir, "a.yaml", invalid)
		for _, args := range [][]string{{"-listfiles"}, {"-detailed", "-scope", "compiler"}, {"-id", "compiler.example", "-target", "0.1.1"}, {"-grep", "current", "-file", "z.yaml"}, {"-diff", "HEAD"}} {
			out, err := runCommand(t, append([]string{"-dir", dir}, args...)...)
			if err == nil || out != "" {
				t.Fatal("invalid global source reported as complete", args, err, out)
			}
		}
	}
}

func TestV2ReadFlagsNeverMigrateV1(t *testing.T) {
	dir := governanceFixture(t, map[string]string{"core.yaml": validFragment})
	before := readFile(t, filepath.Join(dir, "index.yaml"))
	for _, args := range [][]string{{"-detailed"}, {"-target", "0.1.1"}, {"-scope", "all"}} {
		if _, err := runCommand(t, append([]string{"-dir", dir}, args...)...); err == nil {
			t.Fatal("v1 treated as v2", args)
		}
	}
	if before != readFile(t, filepath.Join(dir, "index.yaml")) {
		t.Fatal("v1 migrated")
	}
	out, err := runCommand(t, "-help")
	if err != nil || !strings.Contains(out, "-through") || !strings.Contains(out, "Registered v2") {
		t.Fatal(out, err)
	}
}

func TestV2ReadEmptyFilteredStatesAndSnapshotContext(t *testing.T) {
	dir := v2ReadFixture(t)
	view, err := collectV2Read(dir, v2ReadOptions{target: "9.0.0"}, governance.AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := view.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Entries) != 4 {
		t.Fatal(snapshot)
	}
	for _, entry := range snapshot.Entries {
		want := "out-of-scope"
		if entry.ID == "compiler.empty" {
			want = "planned"
		}
		if entry.Status != want || entry.Counts != (checklistCounts{}) {
			t.Fatal(entry)
		}
	}
	envelope := v2Envelope(t, v2Run(t, dir, "-listfiles", "-target", "9.0.0", "-json"))
	var listing fileChecklistReport
	if err := json.Unmarshal(envelope.Data, &listing); err != nil {
		t.Fatal(err)
	}
	for _, file := range listing.Files {
		if file.Implemented.Count != 0 || file.Remaining.Percentage != 0 || file.Partial.Percentage != 0 {
			t.Fatal(file)
		}
	}
	if _, err := runCommand(t, "-dir", dir, "-id", "compiler.example", "-target", "9.0.0"); err == nil {
		t.Fatal("selected excluded work")
	}
	for _, change := range []func(*v2ReadContext){
		func(c *v2ReadContext) { c.Filter.Mode = "" },
		func(c *v2ReadContext) { c.ReadinessValidated = true },
		func(c *v2ReadContext) { c.Coverage = governance.WorkspaceIntegrityOnly },
		func(c *v2ReadContext) { c.Filter.Version = nil },
	} {
		bad := *snapshot.Context
		change(&bad)
		if err := validateV2ReadContext(&bad); err == nil {
			t.Fatal("invalid snapshot context", bad)
		}
	}
	writeFixture(t, dir, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	if err := os.Remove(filepath.Join(dir, "a.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "z.yaml")); err != nil {
		t.Fatal(err)
	}
	envelope = v2Envelope(t, v2Run(t, dir, "-listfiles", "-json"))
	if err := json.Unmarshal(envelope.Data, &listing); err != nil || listing.Files == nil || len(listing.Files) != 0 {
		t.Fatal(listing, err)
	}
	for _, source := range []string{"schema_version: 99\nfragments: []\n", "schema_version: 2\ninvalid: [\n"} {
		writeFixture(t, dir, "index.yaml", source)
		if out, err := runCommand(t, "-dir", dir, "-listfiles", "-json"); err == nil || out != "" {
			t.Fatal("invalid registry reported as complete", err, out)
		}
	}
}

func TestV2ReadChangedCountsAndWriterErrors(t *testing.T) {
	dir := v2ReadFixture(t)
	baseline := filepath.Join(t.TempDir(), "counts.json")
	v2Run(t, dir, "-snapshot", baseline)
	path := filepath.Join(dir, "a.yaml")
	source := readFile(t, path)
	source = strings.Replace(source, "    remaining:\n", "    remaining:\n      - id: A-000002\n        description: Additional work\n", 1)
	writeFixture(t, dir, "a.yaml", source)
	envelope := v2Envelope(t, v2Run(t, dir, "-diff", baseline, "-json"))
	var report countDiff
	if err := json.Unmarshal(envelope.Data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Integrations) != 1 || report.Integrations[0].ID != "library.example" || report.Integrations[0].Delta.Remaining != 1 {
		t.Fatal(report)
	}
	view, err := collectV2Read(dir, v2ReadOptions{}, governance.AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	for _, jsonOutput := range []bool{false, true} {
		err := printV2Read(v2BrokenWriter{}, "listfiles", view.context, jsonOutput, fileChecklistPayload(view.stats.FileChecklists), func(out io.Writer) error { return printFileChecklists(out, view.stats.FileChecklists) })
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("lost writer error", err)
		}
	}
}

type v2BrokenWriter struct{}

func (v2BrokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
