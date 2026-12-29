package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	lspserver "sec/internal/lsp/server"
)

// The LSP formats every input of the shared corpus
// testdata/formatter/cli_lsp_equivalence.txt to exactly the expected bytes
// that cmd/compiler's TestFmtMatchesLSPCorpus requires from `sec fmt`, so both
// surfaces agree byte for byte. The request is shaped like an editor
// format-on-save: client tab/space preferences are ignored, a fixed project
// width ignores the observed viewport, a missing viewport uses the CLI's
// adaptive fallback, and formatting the result again yields no edit. The
// corpus includes a clean multiline form that fits on one line and stays
// multiline (§ 3(6)).
// Rules: rules/tooling/formatter.md — § 3(6), § 3(9), § 4(22), § 28(1)–(4);
// rules/tooling/lsp.md — "Shared formatter".
func TestLSPFormattingMatchesCLICorpus(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/cli_lsp_equivalence.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, " ", 3)
		if len(fields) < 2 {
			t.Fatalf("malformed corpus line %q", line)
		}
		manifest := "[format]\n"
		if len(fields) == 3 {
			manifest += strings.ReplaceAll(fields[2], ";", "\n") + "\n"
		}
		input := readEquivalenceFixture(t, fields[0])
		want := readEquivalenceFixture(t, fields[1])
		endings := []bool{false}
		// An MLIR body and a raw string keep their own line endings (formatter.md §§ 3(10), 33).
		if !strings.Contains(input, "`") && !strings.Contains(input, " mlir {") {
			endings = append(endings, true)
		}
		viewports := []any{nil}
		if !strings.Contains(manifest, "adaptive") {
			viewports = append(viewports, 200)
		}
		for _, crlf := range endings {
			source := input
			if crlf {
				source = strings.ReplaceAll(input, "\n", "\r\n")
			}
			for _, viewport := range viewports {
				got := lspFormatInProject(t, manifest, source, viewport)
				if got != want {
					t.Fatalf("%s (%q, crlf %v, viewport %v):\n%s\nwant %s:\n%s", fields[0], manifest, crlf, viewport, got, fields[1], want)
				}
				cases++
			}
		}
	}
	if cases == 0 {
		t.Fatal("empty equivalence corpus")
	}
}

func readEquivalenceFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../testdata/formatter", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// lspFormatInProject sends one textDocument/formatting request for a document
// in a fresh project, applies the returned edits and checks that a second
// request on the result returns none.
func lspFormatInProject(t *testing.T, manifest, source string, viewport any) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(filepath.Join(root, "main.sec"))
	s := &server{documentSnapshots: lspserver.NewDocuments()}
	s.documentSnapshots.Open(uri, 1, source)
	options := map[string]any{"tabSize": 9, "insertSpaces": false}
	if viewport != nil {
		options["secPresentationWidth"] = viewport
	}
	params := map[string]any{"textDocument": map[string]any{"uri": uri}, "options": options}
	got := source
	for _, edit := range lspTestDecode[[]textEdit](t, lspTestRequest(t, s, "textDocument/formatting", params)) {
		start := lineCharToOffset(got, edit.Range.Start.Line, edit.Range.Start.Character)
		end := lineCharToOffset(got, edit.Range.End.Line, edit.Range.End.Character)
		got = got[:start] + edit.NewText + got[end:]
	}
	s.documentSnapshots.Open(uri, 2, got)
	if edits := lspTestDecode[[]textEdit](t, lspTestRequest(t, s, "textDocument/formatting", params)); len(edits) != 0 {
		t.Fatalf("second formatting pass returned edits: %v", edits)
	}
	return got
}
