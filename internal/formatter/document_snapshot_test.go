package formatter

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/cst"
)

// A document version that differs from the previously formatted one only in
// indentation, spacing or comment text is formatted from the earlier parse
// carried forward with exact AST positions (Format's first pass included),
// and the result, comment attachments included, equals formatting it from a
// fresh parse. The carried snapshot itself equals a fresh parse, as
// TestRebaseExactEqualsFreshParse checks over the same edits. It runs over
// every formatter fixture, default and compact with indentation 2.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestFormatCarriesDocumentVersionsForward(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/formatter/*.sec")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no formatter fixtures: %v", err)
	}
	var mu sync.Mutex
	carried := map[string]bool{}
	observeDocumentRebase = func(text string, parsed cst.ParsedDocument) {
		mu.Lock()
		carried[text] = true
		mu.Unlock()
		if !reflect.DeepEqual(parsed.Program, cst.Parse(text, "").Program) {
			t.Errorf("carried AST differs from a fresh parse:\n%s", text)
		}
	}
	defer func() { observeDocumentRebase = nil }()
	edits := map[string]func(string) string{
		"indentation":  func(text string) string { return strings.ReplaceAll(text, "\n    ", "\n      ") },
		"spacing":      func(text string) string { return strings.ReplaceAll(text, " := ", "  :=  ") },
		"comment text": func(text string) string { return strings.ReplaceAll(text, "// ", "// edited: ") },
	}
	versions := 0
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for name, edit := range edits {
			for _, options := range []Options{{}, {IndentationWidth: 2, VerticalStyle: VerticalCompact}} {
				// A unique suffix keeps cached snapshots of other runs out.
				previous := string(raw) + "\n// " + path + " " + name + strings.Repeat(" x", options.IndentationWidth) + "\n"
				next := edit(previous)
				if next == previous {
					continue
				}
				Format(Source{Text: previous}, options)
				got := Format(Source{Text: next}, options)
				mu.Lock()
				wasCarried := carried[next]
				mu.Unlock()
				if !wasCarried {
					continue
				}
				versions++
				clearSnapshotCache()
				want := Format(Source{Text: next}, options)
				if got.Text != want.Text || got.Malformed != want.Malformed || !reflect.DeepEqual(got.Comments, want.Comments) {
					t.Errorf("%s, %s: formatting a carried version differs from a fresh parse", path, name)
				}
			}
		}
	}
	t.Logf("%d document versions carried forward over %d fixtures", versions, len(paths))
	if versions < len(paths) {
		t.Fatalf("only %d document versions were carried forward over %d fixtures", versions, len(paths))
	}
}

func clearSnapshotCache() {
	snapshotCache.Lock()
	defer snapshotCache.Unlock()
	snapshotCache.entries = nil
}

// declarationEdits derives versions of text that change tokens inside one
// top-level declaration after the first: a renamed identifier and an
// inserted body statement.
func declarationEdits(text string) []string {
	parsed := cst.Parse(text, "")
	if parsed.Malformed {
		return nil
	}
	var edits []string
	for i, statement := range parsed.Program.Statements {
		if i == 0 || i > 6 {
			continue
		}
		span, ok := parsed.Document.SyntaxSpan(statement)
		if !ok {
			continue
		}
		for _, element := range parsed.Document.Elements {
			if element.Kind == cst.Token && element.Token.Type == "IDENT" && element.Span.Start >= span.Start && element.Span.End <= span.End {
				edits = append(edits, text[:element.Span.End]+"Q"+text[element.Span.End:])
				break
			}
		}
		if open := strings.Index(text[span.Start:span.End], "{\n"); open >= 0 {
			at := span.Start + open + 2
			edits = append(edits, text[:at]+"    let inserted := 1\n"+text[at:])
		}
	}
	return edits
}

// A document version that changes tokens inside one top-level declaration
// is formatted from the previous version's parse with only the touched
// declarations reparsed and spliced in (Format's first pass and range
// formatting included), and the result, comment attachments and
// malformedness included, equals formatting it from a fresh parse. The
// spliced snapshot itself equals a fresh parse, as
// TestReparseEqualsFreshParse checks; here its AST is compared too. It runs
// over every formatter fixture, default and compact with indentation 2.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestFormatReparsesEditedDeclarations(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/formatter/*.sec")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no formatter fixtures: %v", err)
	}
	var mu sync.Mutex
	reparsed := map[string]bool{}
	observeDocumentReparse = func(text string, parsed cst.ParsedDocument) {
		mu.Lock()
		reparsed[text] = true
		mu.Unlock()
		if !reflect.DeepEqual(parsed.Program, cst.Parse(text, "").Program) {
			t.Errorf("reparsed AST differs from a fresh parse:\n%s", text)
		}
	}
	defer func() { observeDocumentReparse = nil }()
	versions := 0
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, options := range []Options{{}, {IndentationWidth: 2, VerticalStyle: VerticalCompact}} {
			// A unique suffix keeps cached snapshots of other runs out.
			previous := string(raw) + "\n// " + path + " reparse" + strings.Repeat(" x", options.IndentationWidth) + "\n"
			for _, next := range declarationEdits(previous) {
				clearSnapshotCache()
				Format(Source{Text: previous}, options)
				got := Format(Source{Text: next}, options)
				mu.Lock()
				wasReparsed := reparsed[next]
				mu.Unlock()
				if !wasReparsed {
					continue
				}
				versions++
				clearSnapshotCache()
				want := Format(Source{Text: next}, options)
				if got.Text != want.Text || got.Malformed != want.Malformed || !reflect.DeepEqual(got.Comments, want.Comments) {
					t.Errorf("%s: formatting a reparsed version differs from a fresh parse", path)
				}
			}
		}
	}
	t.Logf("%d document versions reparsed over %d fixtures", versions, len(paths))
	if versions < len(paths) {
		t.Fatalf("only %d document versions were reparsed over %d fixtures", versions, len(paths))
	}
}
