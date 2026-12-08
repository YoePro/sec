package cst

import (
	"os"
	"strings"
	"testing"
)

// reparseEdits derives versions of source that edit one top-level item
// (after the first): a renamed identifier, an inserted body statement, a
// deleted item, an item inserted after it, and an edited trailing comment
// together with a token.
func reparseEdits(source string) map[string]string {
	parsed := Parse(source, "")
	items, ok := topLevelItems(parsed.Document, parsed.Program)
	if !ok {
		return nil
	}
	edits := map[string]string{}
	for k := 1; k < len(items) && k <= 8; k++ {
		start, end := items[k-1].end, items[k].end
		region := source[start:end]
		name := func(kind string) string {
			return kind + " " + strings.TrimSpace(strings.SplitN(strings.TrimSpace(region), "\n", 2)[0])
		}
		for i := range parsed.Document.Elements {
			element := parsed.Document.Elements[i]
			if element.Span.Start >= start && element.Span.End <= end && element.Kind == Token && element.Token.Type == "IDENT" {
				edits[name("rename")] = source[:element.Span.End] + "Q" + source[element.Span.End:]
				break
			}
		}
		if open := strings.Index(region, "{\n"); open >= 0 {
			at := start + open + 2
			edits[name("insert statement")] = source[:at] + "    let inserted := 1\n" + source[at:]
		}
		edits[name("delete")] = source[:start] + source[end:]
		edits[name("insert item")] = source[:end] + "\n\nfn InsertedItem() int {\n    return 1 // one\n}" + source[end:]
		if comment := strings.Index(region, "//"); comment >= 0 {
			at := start + comment + 2
			edits[name("comment")] = source[:at] + " edited" + source[at:]
		}
	}
	return edits
}

// Reparsing only the top-level items an edit touches and splicing them into
// the previous parse equals a fresh parse of the new text: the concrete
// document (elements and roles, groups, syntax, trivia, owners,
// continuations, EOF), the AST with every token position, the parser result
// and every node's syntax range. Edits rename an identifier, insert a body
// statement, delete an item, insert an item, and edit a comment, in every
// item after the first of every formatter, control-flow and LSP fixture,
// with LF and CRLF line endings.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func TestReparseEqualsFreshParse(t *testing.T) {
	spliced, refused := map[string]int{}, map[string]int{}
	for _, path := range rebaseFixtures(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, newline := range []string{"\n", "\r\n"} {
			source := strings.ReplaceAll(string(raw), "\n", newline)
			parsed := Parse(source, "")
			if parsed.Malformed || len(parsed.Parse.Diagnostics) > 0 || len(parsed.Parse.Warnings) > 0 {
				continue
			}
			for name, text := range reparseEdits(source) {
				kind := strings.SplitN(name, " ", 2)[0]
				fresh := Parse(text, "")
				if fresh.Malformed || len(fresh.Parse.Diagnostics) > 0 || len(fresh.Parse.Warnings) > 0 {
					continue
				}
				reparsed, ok := parsed.Reparse(text)
				if !ok {
					refused[kind]++
					continue
				}
				spliced[kind]++
				if diff := exactRebaseDifference(reparsed, fresh); diff != "" {
					t.Errorf("%s %q: %s: %s", path, newline, name, diff)
				}
			}
			// The previous parse, whose prefix the spliced ones share, is
			// unchanged.
			if diff := exactRebaseDifference(parsed, Parse(source, "")); diff != "" {
				t.Errorf("%s %q: splicing changed the previous parse: %s", path, newline, diff)
			}
		}
	}
	t.Logf("spliced %v, refused %v", spliced, refused)
	for _, kind := range []string{"rename", "insert", "delete", "comment"} {
		if spliced[kind] < 50 {
			t.Errorf("%s: only %d edits spliced", kind, spliced[kind])
		}
	}
}

// Reparse refuses an edit of the file context (the first item, the module
// header, an import, a target directive), an edit that makes the source
// malformed, and a previous parse that is not exact; the caller parses.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func TestReparseRefusesFileContextEdits(t *testing.T) {
	source := "module main\n\nimport \"a/b\"\n\nfn F() int {\n    return 1\n}\n\nfn G() int {\n    return 2\n}\n"
	parsed := Parse(source, "")
	if parsed.Malformed {
		t.Fatal("fixture is malformed")
	}
	for name, text := range map[string]string{
		"module header": strings.Replace(source, "module main", "module other", 1),
		"import":        strings.Replace(source, "\"a/b\"", "\"a/c\"", 1),
		"new import":    strings.Replace(source, "fn G", "import \"c/d\"\n\nfn G", 1),
		"malformed":     strings.Replace(source, "return 2", "return (2", 1),
		"target":        strings.Replace(source, "fn G", "#target(os: \"linux\", arch: \"amd64\")\nfn G", 1),
	} {
		if _, ok := parsed.Reparse(text); ok {
			t.Errorf("%s: reparse accepted", name)
		}
	}
	if reparsed, ok := parsed.Reparse(strings.Replace(source, "return 2", "return 22", 1)); !ok {
		t.Error("an edit inside G was refused")
	} else if diff := exactRebaseDifference(reparsed, Parse(strings.Replace(source, "return 2", "return 22", 1), "")); diff != "" {
		t.Error(diff)
	}
	carried, ok := parsed.Rebase(strings.ReplaceAll(source, "    ", "  "))
	if !ok {
		t.Fatal("rebase refused")
	}
	if _, ok := carried.Reparse(strings.Replace(carried.Document.Text(), "return 2", "return 22", 1)); ok {
		t.Error("a parse with carried AST positions was reparsed")
	}
}
