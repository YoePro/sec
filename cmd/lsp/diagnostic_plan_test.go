package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	lspserver "sec/internal/lsp/server"
)

func diagnosticPlanFixture(t *testing.T) (*server, string, string, []lspserver.Snapshot) {
	t.Helper()
	root := t.TempDir()
	var manifestPath, manifest string
	snapshots := []lspserver.Snapshot{}
	s := &server{out: &bytes.Buffer{}, documentSnapshots: lspserver.NewDocuments(), diagnosticDelay: time.Hour}
	t.Cleanup(s.stopDiagnosticTimers)
	for _, name := range []string{"sec.toml", "production.sec", "z_example_test.sec"} {
		data, err := os.ReadFile("../../testdata/lsp/diagnostic_plans/" + name)
		if err != nil {
			t.Fatal(err)
		}
		relative := filepath.Join("app", name)
		if name == "sec.toml" {
			relative = filepath.Join(".sec", name)
		}
		path := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
		if name == "sec.toml" {
			manifestPath, manifest = path, string(data)
			continue
		}
		snapshot := lspserver.Snapshot{URI: uriFromPath(path), Text: string(data), Version: 1}
		snapshots = append(snapshots, snapshot)
		s.documentSnapshots.Open(snapshot.URI, 1, snapshot.Text)
	}
	s.targetSelections = map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "first"}}
	return s, manifestPath, manifest, snapshots
}

// Same-platform variants remain distinct plans, while genuine siblings in one
// plan still coalesce. Test compilation and unresolved selections cannot share
// production facts. Source parameters, metadata and depth are semantic inputs.
// Rules: rules/tooling/lsp.md — §§5.3,7(2),23; testing.md — §§3.1,25–26.
func TestDiagnosticPlanIdentity(t *testing.T) {
	s, manifestPath, manifest, snapshots := diagnosticPlanFixture(t)
	overlay := s.sourceOverlay()
	snapshot := snapshots[0]
	key := func(uri, text string, overlay sourceOverlay) string {
		t.Helper()
		key, err := diagnosticPlanKey(uri, parseProgramForLSP(uri, text), overlay)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	first := key(snapshot.URI, snapshot.Text, overlay)
	siblingURI := uriFromPath(filepath.Join(filepath.Dir(pathFromURI(snapshot.URI)), "other.sec"))
	if key(siblingURI, snapshot.Text, overlay) != first {
		t.Fatal("same-plan siblings no longer coalesce")
	}
	if key(snapshots[1].URI, snapshots[1].Text, overlay) == first {
		t.Fatal("test view merged with production")
	}
	for _, variant := range []string{"second", "missing"} {
		changed := sourceOverlay{Sources: overlay.Sources, Targets: map[string]lspTargetSelection{filepath.Dir(filepath.Dir(manifestPath)): {LogicalTarget: "app", Variant: variant}}}
		if key(snapshot.URI, snapshot.Text, changed) == first {
			t.Fatalf("variant %s reused previous plan", variant)
		}
	}
	for _, changed := range []string{
		strings.Replace(manifest, "build = 1", "build = 2", 1),
		manifest + "\n[analysis]\nlsp_depth = 'deep'\n",
		manifest + "\n[parameters]\nfeature = true\n",
	} {
		next := sourceOverlay{Sources: map[string]string{}, Targets: overlay.Targets}
		for path, text := range overlay.Sources {
			next.Sources[path] = text
		}
		next.Sources[manifestPath] = changed
		if key(snapshot.URI, snapshot.Text, next) == first {
			t.Fatal("changed manifest inputs reused previous plan")
		}
	}
}

// A production document and a test-only sibling on the same platform must each
// receive the diagnostics of its own compiler view, regardless of batch order.
// Rules: rules/tooling/lsp.md — §§5.3,7(2); rules/tooling/testing.md — §§25–26.
func TestDiagnosticBatchSeparatesCompilationViews(t *testing.T) {
	s, _, _, snapshots := diagnosticPlanFixture(t)
	overlay := s.sourceOverlay()
	want := map[string][]diagnostic{}
	for _, snapshot := range snapshots {
		want[snapshot.URI] = analyzeDiagnosticBatch([]lspserver.Snapshot{snapshot}, overlay)[snapshot.URI]
	}
	found := false
	for _, item := range want[snapshots[1].URI] {
		found = found || strings.Contains(item.Message, "cannot assign to immutable variable value")
	}
	if !found {
		t.Fatal("test view did not produce the fixture's mandatory error", want)
	}
	for _, batch := range [][]lspserver.Snapshot{snapshots, {snapshots[1], snapshots[0]}} {
		got := analyzeDiagnosticBatch(batch, overlay)
		for uri, items := range want {
			if !reflect.DeepEqual(got[uri], items) {
				t.Fatalf("mixed-plan diagnostics differ for %s: got %+v want %+v", filepath.Base(pathFromURI(uri)), got[uri], items)
			}
		}
	}
}

// A completed computation is not publication authority: configuration/plan
// changes between analysis and commit discard both diagnostics and dependencies.
// Real commit/scheduler code is exercised without timing-dependent Sema hooks.
// Rules: rules/tooling/lsp.md — §§5.3(3–5),7(2); incremental_compilation.md — §§11–13.
func TestDiagnosticPublicationRejectsChangedPlans(t *testing.T) {
	for _, change := range []string{"variant", "manifest", "epoch"} {
		t.Run(change, func(t *testing.T) {
			s, manifestPath, manifest, snapshots := diagnosticPlanFixture(t)
			dir := normalizedSourcePath(filepath.Dir(pathFromURI(snapshots[0].URI)))
			overlay := s.sourceOverlay()
			key, err := diagnosticPublicationKey(snapshots, overlay)
			if err != nil {
				t.Fatal(err)
			}
			inputs := diagnosticBatchInputs{snapshots, snapshots, overlay, diagnosticAnalysisEpoch(), key}
			s.diagnosticGeneration = map[string]uint64{dir: 1}
			s.diagnosticDependencies = map[string]map[string]bool{dir: {"previous-plan": true}}
			switch change {
			case "variant":
				for root := range s.targetSelections {
					s.targetSelections[root] = lspTargetSelection{LogicalTarget: "app", Variant: "second"}
				}
			case "manifest":
				if err := os.WriteFile(manifestPath, []byte(strings.Replace(manifest, "build = 1", "build = 2", 1)), 0644); err != nil {
					t.Fatal(err)
				}
			case "epoch":
				advanceAnalysisEpoch()
			}
			results := map[string][]diagnostic{snapshots[0].URI: {{Message: "obsolete"}}}
			dependencies := map[string]map[string]bool{snapshots[0].URI: {"obsolete-plan": true}}
			if err := s.commitDiagnosticBatch(dir, 1, inputs, results, dependencies); err != nil {
				t.Fatal(err)
			}
			if s.out.(*bytes.Buffer).Len() != 0 {
				t.Fatal("obsolete plan diagnostics were published")
			}
			if _, known := s.diagnosticDependencies[dir]; known {
				t.Fatal("obsolete plan dependencies remained authoritative")
			}
			if s.diagnosticGeneration[dir] != 2 || len(s.diagnosticTimers) != 1 {
				t.Fatal("replacement work was not coalesced")
			}
		})
	}
}

// A plan switch invalidates dependency membership immediately, before the next
// analysis: edits to a newly selected dependency must not use the old graph.
// Rules: rules/tooling/lsp.md — §§5.3,7(2); incremental_compilation.md — §§11–13.
func TestDiagnosticPlanSwitchInvalidatesDependencies(t *testing.T) {
	s, _, _, snapshots := diagnosticPlanFixture(t)
	dir := normalizedSourcePath(filepath.Dir(pathFromURI(snapshots[0].URI)))
	s.diagnosticDependencies = map[string]map[string]bool{dir: {"old-variant-only.sec": true}}
	if err := s.republishOpenDiagnostics(); err != nil {
		t.Fatal(err)
	}
	if len(s.diagnosticDependencies) != 0 {
		t.Fatal("previous plan dependency graph survived configuration refresh")
	}
	before := s.diagnosticGeneration[dir]
	s.scheduleSourceDiagnostics(uriFromPath(filepath.Join(t.TempDir(), "new-variant-dependency.sec")))
	if s.diagnosticGeneration[dir] <= before {
		t.Fatal("new plan's unknown dependency universe skipped refresh")
	}
}

// A valid plan commits the union of every represented source closure together
// with versioned diagnostics. One unknown closure must retain conservative
// invalidation rather than publishing an incomplete dependency graph.
// Rules: rules/tooling/lsp.md — §§5.3,7(2); incremental_compilation.md — §§11–13.
func TestDiagnosticPublicationCommitsPlanDependencies(t *testing.T) {
	for _, complete := range []bool{true, false} {
		t.Run(map[bool]string{true: "complete", false: "unknown"}[complete], func(t *testing.T) {
			s, _, _, snapshots := diagnosticPlanFixture(t)
			dir := normalizedSourcePath(filepath.Dir(pathFromURI(snapshots[0].URI)))
			overlay := s.sourceOverlay()
			key, err := diagnosticPublicationKey(snapshots, overlay)
			if err != nil {
				t.Fatal(err)
			}
			inputs := diagnosticBatchInputs{snapshots, snapshots, overlay, diagnosticAnalysisEpoch(), key}
			s.diagnosticGeneration = map[string]uint64{dir: 1}
			s.diagnosticDependencies = map[string]map[string]bool{dir: {"previous-plan": true}}
			results := map[string][]diagnostic{}
			deps := map[string]map[string]bool{snapshots[0].URI: {"production-closure": true}, snapshots[1].URI: {"test-closure": true}}
			if !complete {
				deps[snapshots[1].URI] = nil
			}
			if err := s.commitDiagnosticBatch(dir, 1, inputs, results, deps); err != nil {
				t.Fatal(err)
			}
			output := s.out.(*bytes.Buffer).Bytes()
			if bytes.Count(output, []byte("textDocument/publishDiagnostics")) != 2 || bytes.Count(output, []byte(`"version":1`)) != 2 {
				t.Fatal("valid plan lost versioned publications")
			}
			if complete {
				if !reflect.DeepEqual(s.diagnosticDependencies[dir], map[string]bool{"production-closure": true, "test-closure": true}) {
					t.Fatal("plan dependency union was not replaced atomically", s.diagnosticDependencies)
				}
			} else if _, known := s.diagnosticDependencies[dir]; known {
				t.Fatal("incomplete source closure became authoritative")
			}
			if s.diagnosticGeneration[dir] != 1 {
				t.Fatal("valid plan was spuriously rescheduled")
			}
		})
	}
}
