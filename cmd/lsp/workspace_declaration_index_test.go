package main

import (
	"os"
	"reflect"
	"strings"
	"testing"

	lspserver "sec/internal/lsp/server"
)

// Document and workspace requests consume one compiler index in the real server,
// including unsaved edits; public detached facts cannot poison later responses.
// Rules: rules/tooling/lsp.md — "Shared compiler workspace", §5.3, "Workspace symbols".
func TestDocumentAndWorkspaceSymbolsShareCompilerIndex(t *testing.T) {
	root := t.TempDir()
	path, source := workspaceResolveFixture(t, root, "declarations.sec")
	uri := uriFromPath(path)
	s := &server{documentSnapshots: lspserver.NewDocuments()}
	s.documentSnapshots.Open(uri, 1, source)
	lspTestRequest(t, s, "initialize", map[string]any{"rootUri": uriFromPath(root)})
	documentParams := documentSymbolParams{TextDocument: textDocumentIdentifier{URI: uri}}
	outline := lspTestDecode[[]documentSymbol](t, lspTestRequest(t, s, "textDocument/documentSymbol", documentParams))
	if len(outline) == 0 || s.workspaceSymbols == nil {
		t.Fatal("missing document inventory")
	}
	facts, ok := s.workspaceSymbols.declarations.Lookup(path)
	if !ok || facts.Source != source || facts.Module != "symbols" {
		t.Fatalf("document request did not populate shared index: %+v", facts)
	}
	fingerprint := facts.Fingerprint
	facts.Entries[0].Name = "poisoned"
	facts.Outline[0].RangeTokens[0].Line = -1
	symbols := lspTestDecode[[]symbolInformation](t, lspTestRequest(t, s, "workspace/symbol", workspaceSymbolParams{Query: "Select"}))
	if len(symbols) != 3 {
		t.Fatal(symbols)
	}
	cached, _ := s.workspaceSymbols.declarations.Lookup(path)
	if cached.Fingerprint != fingerprint || cached.Entries[0].Name != "Select" {
		t.Fatal("projection changed compiler facts")
	}
	if again := lspTestDecode[[]documentSymbol](t, lspTestRequest(t, s, "textDocument/documentSymbol", documentParams)); !reflect.DeepEqual(outline, again) {
		t.Fatal("outline changed after workspace query")
	}
	changed := strings.ReplaceAll(source, "Select", "Choose")
	s.documentSnapshots.Change(uri, 2, changed)
	outline = lspTestDecode[[]documentSymbol](t, lspTestRequest(t, s, "textDocument/documentSymbol", documentParams))
	symbols = lspTestDecode[[]symbolInformation](t, lspTestRequest(t, s, "workspace/symbol", workspaceSymbolParams{Query: "Choose"}))
	if len(symbols) != 3 || outline[1].Name != "Choose" {
		t.Fatal("unsaved source views disagree", symbols, outline)
	}
	s.documentSnapshots.Close(uri)
	// The next query returns the disk version, not the previously indexed overlay.
	symbols = lspTestDecode[[]symbolInformation](t, lspTestRequest(t, s, "workspace/symbol", workspaceSymbolParams{Query: "Select"}))
	if len(symbols) != 3 {
		t.Fatal("closed overlay survived in compiler index", symbols)
	}
}

// Query itself must detect content changes hidden by identical filesystem
// metadata, not just reject stale locations later during lazy resolution.
// Rules: rules/tooling/lsp.md — "Workspace symbols", "Document snapshots".
func TestWorkspaceSymbolQueryContentIdentity(t *testing.T) {
	root := t.TempDir()
	path, source := workspaceResolveFixture(t, root, "declarations.sec")
	index := newWorkspaceSymbolIndex()
	old := index.unresolvedSymbols(workspaceSymbolsForQuery(index, []string{root}, "Select", sourceOverlay{}))
	if len(old) != 3 {
		t.Fatal(old)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(source, "Select", "Choose")
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := workspaceSymbolsForQuery(index, []string{root}, "Select", sourceOverlay{}); len(got) != 0 {
		t.Fatal("stale inventory reused", got)
	}
	if got := workspaceSymbolsForQuery(index, []string{root}, "Choose", sourceOverlay{}); len(got) != 3 {
		t.Fatal("new inventory absent", got)
	}
	if _, code, _ := index.resolveWorkspaceSymbol(old[0], []string{root}, sourceOverlay{}); code != -32801 {
		t.Fatalf("stale resolve code %d", code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := index.summary(path, sourceOverlay{}); ok {
		t.Fatal("removed source survived")
	}
	if _, ok := index.declarations.Lookup(path); ok {
		t.Fatal("removed source retained in compiler inventory")
	}
}
