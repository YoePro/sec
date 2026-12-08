package cst

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
)

// exactRebaseDifference reports the first difference between an exact
// carried-forward parse and a fresh parse of the same text: the concrete
// document, the AST with every token position, the parser result, and the
// syntax range of every AST node.
func exactRebaseDifference(rebased, fresh ParsedDocument) string {
	if diff := rebaseDifference(rebased.Document, fresh.Document); diff != "" {
		return diff
	}
	if rebased.Document.origins != nil {
		return "carried AST positions"
	}
	if diff := valueDifference(reflect.ValueOf(rebased.Program), reflect.ValueOf(fresh.Program), "program", map[[2]uintptr]bool{}); diff != "" {
		return "AST differs at " + diff
	}
	if !reflect.DeepEqual(rebased.Parse, fresh.Parse) || rebased.Parse.Program != rebased.Program {
		return "parser result differs"
	}
	nodes := func(parsed ParsedDocument) []ast.Node {
		var result []ast.Node
		ast.Visit(parsed.Program, func(node any) bool {
			if node, ok := node.(ast.Node); ok {
				result = append(result, node)
			}
			return true
		})
		return result
	}
	got, want := nodes(rebased), nodes(fresh)
	if len(got) != len(want) {
		return "AST node count"
	}
	for i := range got {
		x, xOK := rebased.Document.SyntaxSpan(got[i])
		y, yOK := fresh.Document.SyntaxSpan(want[i])
		if x != y || xOK != yOK {
			return "syntax range of " + got[i].TokenLiteral()
		}
	}
	return ""
}

// exactRebaseEdits derives whitespace, comment-text and trailing-comma
// versions of text that keep its line structure.
func exactRebaseEdits(text string) map[string]string {
	document := Parse(text, "").Document
	edits := map[string]*strings.Builder{"indentation": {}, "spacing": {}, "comment text": {}, "trailing commas": {}}
	lists := listCloses(document)
	previous := -1
	for i, element := range document.Elements {
		for name, out := range edits {
			switch {
			case name == "indentation" && element.Kind == Whitespace && (i == 0 || strings.HasSuffix(document.Elements[i-1].Text, "\n") || strings.ContainsAny(element.Text, "\n")):
				lines := strings.Split(element.Text, "\n")
				if last := lines[len(lines)-1]; last != "" || i == 0 {
					lines[len(lines)-1] = last + "   "
				}
				out.WriteString(strings.Join(lines, "\n"))
			case name == "spacing" && element.Kind == Whitespace && !strings.ContainsAny(element.Text, "\r\n"):
				out.WriteString(element.Text + " \t ")
			case name == "comment text" && element.Kind == Comment && strings.HasPrefix(element.Text, "//"):
				out.WriteString(element.Text + " — edited")
			case name == "trailing commas" && lists[i] && previous >= 0 && element.Kind != Whitespace && whitespaceOnly(document.Elements[previous+1:i]):
				before := document.Elements[previous]
				if before.Text == "," {
					// Remove the trailing comma written before.
					written := out.String()
					cut := strings.LastIndex(written, ",")
					out.Reset()
					out.WriteString(written[:cut] + written[cut+1:])
				} else if !strings.ContainsAny(before.Text, "([{<") {
					written := out.String()
					cut := len(strings.TrimRight(written, " \t\r\n"))
					out.Reset()
					out.WriteString(written[:cut] + "," + written[cut:])
				}
				out.WriteString(element.Text)
			default:
				out.WriteString(element.Text)
			}
		}
		if element.Kind != Whitespace && element.Kind != Comment {
			previous = i
		}
	}
	result := map[string]string{}
	for name, out := range edits {
		if out.String() != text {
			result[name] = out.String()
		}
	}
	return result
}

// An exact rebase of a parse through indentation, spacing and comment-text
// edits equals a fresh parse of the new text, AST positions,
// parser result and syntax ranges included, over every formatter,
// control-flow and LSP fixture, with LF and CRLF line endings; a
// trailing-comma edit is always refused, since the AST records list commas.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestRebaseExactEqualsFreshParse(t *testing.T) {
	files := rebaseFixtures(t)
	accepted := map[string]int{}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, newline := range []string{"\n", "\r\n"} {
			source := strings.ReplaceAll(string(raw), "\n", newline)
			parsed := Parse(source, "")
			if parsed.Malformed {
				continue
			}
			for name, text := range exactRebaseEdits(source) {
				fresh := Parse(text, "")
				rebased, ok := parsed.RebaseExact(Build(text, ""))
				if !ok {
					if !fresh.Malformed && len(fresh.Parse.Diagnostics) == 0 && len(fresh.Parse.Warnings) == 0 && name != "trailing commas" {
						t.Errorf("%s %q: %s refused", path, newline, name)
					}
					continue
				}
				accepted[name]++
				if diff := exactRebaseDifference(rebased, fresh); diff != "" {
					t.Errorf("%s %q: %s: %s", path, newline, name, diff)
				}
			}
		}
	}
	if accepted["trailing commas"] > 0 {
		t.Errorf("%d trailing-comma edits rebased exactly", accepted["trailing commas"])
	}
	for _, name := range []string{"indentation", "spacing", "comment text"} {
		if accepted[name] < 20 {
			t.Errorf("%s: only %d exact rebases over %d fixtures", name, accepted[name], len(files))
		}
	}
	t.Logf("exact rebases: %v over %d fixtures", accepted, len(files))
}

// An exact rebase refuses edits that change line structure or adjacency,
// which the shared parser reads, and a parse carried forward without exact
// positions.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func TestRebaseExactRefusesLineStructureChanges(t *testing.T) {
	source := "fn F(a: int, b: int) int {\n    let total := a +\n        b\n    // note\n    return total\n}\n"
	parsed := Parse(source, "")
	for name, text := range map[string]string{
		"joined continuation": "fn F(a: int, b: int) int {\n    let total := a + b\n    // note\n    return total\n}\n",
		"blank line":          "fn F(a: int, b: int) int {\n    let total := a +\n        b\n\n    // note\n    return total\n}\n",
		"removed space":       "fn F(a:int, b: int) int {\n    let total := a +\n        b\n    // note\n    return total\n}\n",
		"inserted space":      "fn F( a: int, b: int) int {\n    let total := a +\n        b\n    // note\n    return total\n}\n",
		"comment class":       "fn F(a: int, b: int) int {\n    let total := a +\n        b\n    /* note */\n    return total\n}\n",
	} {
		if _, ok := parsed.RebaseExact(Build(text, "")); ok {
			t.Errorf("%s: exact rebase accepted", name)
		}
	}
	carried, ok := parsed.Rebase("fn F(a: int, b: int) int {\n  let total := a +\n    b\n  // note\n  return total\n}\n")
	if !ok {
		t.Fatal("rebase refused")
	}
	if _, ok := carried.RebaseExact(Build(source, "")); ok {
		t.Error("a snapshot with carried AST positions was rebased exactly")
	}
	if rebased, ok := parsed.RebaseExact(Build(strings.ReplaceAll(source, "    ", "  "), "")); !ok {
		t.Error("reindentation refused")
	} else if rebased.Program == parsed.Program || len(rebased.Program.Comments) != 1 || rebased.Program.Comments[0].Comments[0].Column != 3 {
		t.Error("exact rebase did not move the comment attachment")
	}
}

func whitespaceOnly(elements []Element) bool {
	for _, element := range elements {
		if element.Kind != Whitespace {
			return false
		}
	}
	return true
}

// valueDifference names the first path at which two values differ.
func valueDifference(x, y reflect.Value, path string, seen map[[2]uintptr]bool) string {
	if x.IsValid() != y.IsValid() || x.IsValid() && x.Type() != y.Type() {
		return path
	}
	if !x.IsValid() {
		return ""
	}
	switch x.Kind() {
	case reflect.Pointer, reflect.Interface:
		if x.IsNil() != y.IsNil() {
			return path
		}
		if x.IsNil() {
			return ""
		}
		if x.Kind() == reflect.Pointer {
			key := [2]uintptr{x.Pointer(), y.Pointer()}
			if seen[key] {
				return ""
			}
			seen[key] = true
		}
		return valueDifference(x.Elem(), y.Elem(), path, seen)
	case reflect.Struct:
		for i := 0; i < x.NumField(); i++ {
			if x.Type().Field(i).IsExported() {
				if diff := valueDifference(x.Field(i), y.Field(i), path+"."+x.Type().Field(i).Name, seen); diff != "" {
					return diff
				}
			}
		}
		if x.CanInterface() && x.Type() == tokenType && !reflect.DeepEqual(x.Interface(), y.Interface()) {
			return fmt.Sprintf("%s: %+v, fresh parse %+v", path, x.Interface(), y.Interface())
		}
		return ""
	case reflect.Slice, reflect.Array:
		if x.Len() != y.Len() {
			return fmt.Sprintf("%s: length %d, fresh parse %d", path, x.Len(), y.Len())
		}
		for i := 0; i < x.Len(); i++ {
			if diff := valueDifference(x.Index(i), y.Index(i), fmt.Sprintf("%s[%d]", path, i), seen); diff != "" {
				return diff
			}
		}
		return ""
	case reflect.Map:
		if x.Len() != y.Len() {
			return path + ": map length"
		}
		for _, key := range x.MapKeys() {
			if diff := valueDifference(x.MapIndex(key), y.MapIndex(key), fmt.Sprintf("%s[%v]", path, key), seen); diff != "" {
				return diff
			}
		}
		return ""
	}
	if x.CanInterface() && !reflect.DeepEqual(x.Interface(), y.Interface()) {
		return fmt.Sprintf("%s: %v, fresh parse %v", path, x.Interface(), y.Interface())
	}
	return ""
}

// rebaseFixtures lists every formatter, control-flow and LSP fixture.
func rebaseFixtures(t *testing.T) []string {
	var files []string
	for _, root := range []string{"../../testdata/formatter", "../../testdata/control_flow", "../../testdata/lsp"} {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".sec") {
				files = append(files, path)
			}
			return nil
		})
	}
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	return files
}

// Rebase carries a parse through trailing commas inserted or removed in
// every list the parser marked as permitting one, and the result equals a
// fresh parse of the new text; a comma in a statement block, type arguments
// or a switch case label never makes a group such a list.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1).
func TestRebaseTrailingCommasEqualFreshParse(t *testing.T) {
	accepted := 0
	for _, path := range rebaseFixtures(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parsed := Parse(string(raw), "")
		text, edited := exactRebaseEdits(string(raw))["trailing commas"]
		if parsed.Malformed || !edited {
			continue
		}
		rebased, ok := parsed.Rebase(text)
		if !ok {
			continue
		}
		accepted++
		if diff := rebaseDifference(rebased.Document, Parse(text, "").Document); diff != "" {
			t.Errorf("%s: %s", path, diff)
		}
	}
	if accepted < 100 {
		t.Errorf("only %d trailing-comma rebases", accepted)
	}
	alignment, err := os.ReadFile("../../testdata/formatter/binding_alignment.sec")
	if err != nil {
		t.Fatal(err)
	}
	members, err := os.ReadFile("../../testdata/lsp/static_members/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := os.ReadFile("../../testdata/control_flow/subjectless_switch/evaluation.sec")
	if err != nil {
		t.Fatal(err)
	}
	multiBinding := strings.Replace(string(alignment), "second := 2\n}", "second := 2,\n}", 1)
	for name, pair := range map[string][2]string{
		"multi-binding statement": {string(alignment), multiBinding},
		"type arguments":          {string(members), strings.Replace(string(members), "[int, 4]", "[int, 4,]", 1)},
		"switch case label":       {string(cases), strings.Replace(string(cases), "chosen = 30\n", "chosen = 30,\n", 1)},
	} {
		parsed := Parse(pair[0], "")
		if parsed.Malformed {
			t.Fatalf("%s: fixture is malformed", name)
		}
		if _, ok := parsed.Rebase(pair[1]); ok {
			t.Errorf("%s: comma accepted as a trailing comma", name)
		}
	}
}
