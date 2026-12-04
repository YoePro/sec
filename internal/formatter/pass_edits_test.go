package formatter

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/cst"
)

// The pass driver applies a pass's edits in source order against the text
// the snapshot was taken from: an insertion listed before a removal at the
// same offset lands in front of it, and unordered disjoint edits compose.
// Rules: rules/tooling/formatter.md — §5(1)–(5), §29(1).
func TestRunFormatPassAppliesSnapshotEdits(t *testing.T) {
	text := "module m\nimport \"b\"\n"
	got := runFormatPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		if parsed.Program == nil {
			t.Fatal("pass received no snapshot")
		}
		return []formatterReplacement{
			{start: len(text), end: len(text), text: "// end\n"},
			{start: 9, end: 9, text: "\nimport \"a\"\n"},
			{start: 9, end: len(text)},
			{start: 0, end: 6, text: "module"},
		}
	})
	if want := "module m\n\nimport \"a\"\n// end\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if runFormatPass(text, func(string, cst.ParsedDocument) []formatterReplacement { return nil }) != text {
		t.Fatal("a pass without edits changed the text")
	}
}

// No formatter pass builds its own parser or lexer view of the text: every
// pass reads the shared snapshot through parseSnapshot or the lossless CST.
// Rules: rules/tooling/formatter.md — §5(1)–(5), §25(1)–(2).
func TestFormatterPassesUseSharedSnapshot(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := regexp.MustCompile(`\b(parser\.New|lexer\.New|ApplyProgramRoles|ApplyRecovery|ApplySyntax)\(`)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if match := forbidden.Find(data); match != nil {
			t.Errorf("%s builds its own view with %s", path, match)
		}
	}
}
