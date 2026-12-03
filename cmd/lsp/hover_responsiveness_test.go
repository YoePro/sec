package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
)

// Position conversion uses a cached physical-line index instead of
// re-splitting the document for every token: LF, CRLF and bare CR end lines
// exactly as the lexer counts them, UTF-16 columns are unchanged, and several
// documents keep independent indexes.
// Rules: rules/tooling/lsp.md — "Position encoding", "Responsiveness model".
func TestPhysicalLineIndex(t *testing.T) {
	text := "a\r\nb\rc\néx"
	for line, want := range []string{"a", "b", "c", "éx"} {
		got, ok := physicalLine(text, line)
		if !ok || got != want {
			t.Fatalf("line %d = %q, %t; want %q", line, got, ok, want)
		}
	}
	if _, ok := physicalLine(text, 4); ok {
		t.Fatal("line past the end reported")
	}
	if got := diagnosticTokenStart(text, lexer.Token{Line: 4, Column: 2}); got != (position{Line: 3, Character: 1}) {
		t.Fatalf("UTF-16 position = %+v", got)
	}
	other := "first\nsecond\n"
	if got, _ := physicalLine(other, 1); got != "second" {
		t.Fatalf("second document line = %q", got)
	}
	if got, _ := physicalLine(text, 3); got != "éx" {
		t.Fatalf("first document index was replaced: %q", got)
	}
}

// Saving an open document whose disk text equals its snapshot does not drop
// the analysis cache or reanalyze every open document; a changed file that is
// not open, a different disk text, a created or deleted file and the project
// manifest still do.
// Rules: rules/tooling/lsp.md — "Snapshots", § 33(5).
func TestWatchedFilesAffectAnalysis(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "main.sec")
	text := "module main\n\nfn main() int {\n    return 0\n}\n"
	if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := &server{out: &out, documentSnapshots: lspserver.NewDocuments(), diagnosticDelay: time.Hour}
	uri := "file://" + source
	s.documentSnapshots.Open(uri, 1, text)
	event := func(uri string, kind int) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"changes": []map[string]any{{"uri": uri, "type": kind}}})
		return raw
	}
	if s.watchedFilesAffectAnalysis(event(uri, 2)) {
		t.Fatal("saving an unchanged open document invalidated the analysis")
	}
	for name, raw := range map[string]json.RawMessage{
		"closed file":  event("file://"+filepath.Join(dir, "other.sec"), 2),
		"created file": event(uri, 1),
		"deleted file": event(uri, 3),
		"manifest":     event("file://"+filepath.Join(dir, ".sec", "sec.toml"), 2),
		"malformed":    json.RawMessage(`{`),
	} {
		if !s.watchedFilesAffectAnalysis(raw) {
			t.Errorf("%s did not invalidate the analysis", name)
		}
	}
	s.documentSnapshots.Change(uri, 2, text+"// edited\n")
	if !s.watchedFilesAffectAnalysis(event(uri, 2)) {
		t.Fatal("a disk text that differs from the open snapshot did not invalidate the analysis")
	}
}
