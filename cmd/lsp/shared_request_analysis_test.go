package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// A rename query must observe the compiler snapshot already used by completion
// and hover. An unopened file changes here before its watcher notification:
// private reanalysis would incorrectly reject the formerly resolved member.
// Rules: rules/tooling/lsp.md — §§5.3,7,15.
func TestRenameSharesDocumentSnapshot(t *testing.T) {
	uri, source, declarations, declarationPath := sharedCompletionProject(t)
	pos := offsetPosition(source, strings.Index(source, "item.Value")+len("item."))
	if _, ok := hoverForSource(uri, source, pos); !ok {
		t.Fatal("warm hover unavailable")
	}
	entry := completionCacheEntry(t, uri)
	before, err := json.Marshal(entry.program)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(declarations, "Value: int", "Version: int", 1)
	if err := os.WriteFile(declarationPath, []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			if result, err := prepareRenameForSource(uri, source, pos, sourceOverlay{}); err != nil || result.Placeholder != "Value" {
				t.Errorf("prepare rename departed from shared snapshot: %+v, %v", result, err)
			}
			if _, ok := hoverForSource(uri, source, pos); !ok {
				t.Error("rename invalidated hover")
			}
		}()
	}
	readers.Wait()
	after, err := json.Marshal(entry.program)
	if err != nil || string(before) != string(after) || completionCacheEntry(t, uri) != entry {
		t.Fatal("rename replaced or mutated its read-only snapshot", err)
	}
	advanceAnalysisEpoch()
	if _, err := prepareRenameForSource(uri, source, pos, sourceOverlay{}); err == nil {
		t.Fatal("rename retained a removed declaration after dependency invalidation")
	}
	// An unsaved overlay restores the field without changing the epoch.
	overlay := sourceOverlay{Sources: map[string]string{normalizedSourcePath(declarationPath): declarations}}
	if _, err := prepareRenameForSource(uri, source, pos, overlay); err != nil {
		t.Fatal("rename ignored changed overlay identity", err)
	}
}

// Safety reanalysis must use a distinct hypothetical content identity, release
// the original analyzer first, and preserve both semantic edits and collision
// rejection when the request cache is enabled as in the actual server.
// Rules: rules/tooling/lsp.md — §§5.3,15.
func TestRenameSafetyWithSharedAnalysis(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	t.Run("semantic", TestRenameIsSemantic)
	t.Run("unsafe-requests", TestRenameRejectsUnsafeRequests)
	t.Run("module-files", TestRenameSpansModuleFiles)
	t.Run("namespace-rules", TestRenameConsumesSemaNamespaceRules)
}

// The active target's lens consumes the ordinary document snapshot; other
// targets still have independent detached plan facts. A changed sibling cannot
// silently replace the active snapshot, and returned nested facts are detached.
// Rules: rules/tooling/lsp.md — §§5.3,7,18,23.1(1–2).
func TestCodeLensSharesActiveDocumentSnapshot(t *testing.T) {
	if host := platformtarget.Host(); host.Arch != "amd64" || (host.OS != "linux" && host.OS != "windows") {
		t.Skip("fixture has Linux and Windows AMD64 target implementations")
	}
	path := writeLensModule(t, "")
	uri, text := uriFromPath(path), lensInterfaceSource
	enableAnalysisCache()
	defer disableAnalysisCache()
	pos := offsetPosition(text, strings.Index(text, "Native"))
	if _, ok := hoverForSource(uri, text, pos); !ok {
		t.Fatal("warm hover unavailable")
	}
	entry := completionCacheEntry(t, uri)
	target := platformtarget.Host()
	first, err := analysisForTarget(uri, text, sourceOverlay{}, target)
	if err != nil || len(first.Conformances) == 0 {
		t.Fatalf("missing active conformance: %+v, %v", first, err)
	}
	first.Conformances[0].TypeName = "corrupted"
	if again, err := analysisForTarget(uri, text, sourceOverlay{}, target); err != nil || again.Conformances[0].TypeName == "corrupted" {
		t.Fatal("lens mutated shared compiler facts", err)
	}
	before := targetAnalysisCount()
	assertLens := func(want string) {
		t.Helper()
		lenses := interfaceConformanceCodeLenses(uri, text, sourceOverlay{})
		if len(lenses) != 1 || lenses[0].Command == nil || !strings.Contains(lenses[0].Command.Title, want) {
			t.Fatalf("lens = %+v, want %q", lenses, want)
		}
	}
	assertLens("conforms on 2 targets")
	if delta := targetAnalysisCount() - before; delta != 1 {
		t.Fatalf("ran %d additional target analyses; want only the non-active plan", delta)
	}
	implementation := filepath.Join(filepath.Dir(path), "native."+target.OS+".amd64.sec")
	original, err := os.ReadFile(implementation)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(original), "fn Size() int", "fn Size(unexpected: int) int", 1)
	if err := os.WriteFile(implementation, []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}
	assertLens("conforms on 2 targets")
	if completionCacheEntry(t, uri) != entry {
		t.Fatal("lens replaced the captured document analysis")
	}
	advanceAnalysisEpoch()
	assertLens("conforms on 1 of 2 targets")
	if completionCacheEntry(t, uri) == entry {
		t.Fatal("lens retained stale active-plan facts after watched-file invalidation")
	}
}
