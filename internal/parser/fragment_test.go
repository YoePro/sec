package parser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// parseFragments parses source item by item, each item with the context the
// previous fragments give it.
func parseFragments(source string) ([]Fragment, error) {
	var fragments []Fragment
	context := FragmentContext{AtFileStart: true}
	for {
		fragment, ok := ParseTopLevelFragment(source, "", context)
		if !ok {
			return nil, fmt.Errorf("fragment after %+v refused", context.Previous)
		}
		fragments = append(fragments, fragment)
		if len(fragment.Statements) == 0 {
			return fragments, nil
		}
		if len(fragments) > 10000 {
			return nil, fmt.Errorf("no progress at %d", fragment.Start)
		}
		context.Previous = fragment.Tokens[len(fragment.Tokens)-1]
		context.HasStatements = true
		for _, statement := range fragment.Statements {
			if _, comment := statement.(*ast.CommentStatement); !comment {
				context.AtFileStart = false
			}
		}
		context.FileTarget = fragment.FileTarget
	}
}

// fragmentDifference reports the first difference between the fragments of
// source and its whole-file parse, or "".
func fragmentDifference(source string, fragments []Fragment) string {
	p := New(lexer.NewWithFile(source, ""))
	p.EnableSyntaxRanges()
	whole := p.Parse()
	var statements []ast.Statement
	var documentation []ast.DocumentationAttachment
	var comments []ast.CommentAttachment
	var tokens []lexer.Token
	var syntax []SyntaxRange
	end := 0
	for _, fragment := range fragments {
		if fragment.Start != end {
			return fmt.Sprintf("fragment starts at %d, previous ended at %d", fragment.Start, end)
		}
		end = fragment.End
		statements = append(statements, fragment.Statements...)
		documentation = append(documentation, fragment.Documentation...)
		comments = append(comments, fragment.Comments...)
		tokens = append(tokens, fragment.Tokens...)
		syntax = append(syntax, fragment.Syntax...)
	}
	if !reflect.DeepEqual(statements, whole.Program.Statements) {
		for i := range min(len(statements), len(whole.Program.Statements)) {
			if !reflect.DeepEqual(statements[i], whole.Program.Statements[i]) {
				return fmt.Sprintf("statement %d (%T at %s) differs", i, statements[i], statements[i].TokenLiteral())
			}
		}
		return fmt.Sprintf("%d statements, whole file has %d", len(statements), len(whole.Program.Statements))
	}
	if len(documentation) == 0 && len(whole.Program.Documentation) == 0 {
		documentation = whole.Program.Documentation
	}
	if len(comments) == 0 && len(whole.Program.Comments) == 0 {
		comments = whole.Program.Comments
	}
	if !reflect.DeepEqual(documentation, whole.Program.Documentation) {
		return fmt.Sprintf("documentation: %d attachments, whole file has %d", len(documentation), len(whole.Program.Documentation))
	}
	if !reflect.DeepEqual(comments, whole.Program.Comments) {
		for i := range min(len(comments), len(whole.Program.Comments)) {
			if !reflect.DeepEqual(comments[i], whole.Program.Comments[i]) {
				return fmt.Sprintf("comment attachment %d: %+v, whole file %+v", i, comments[i], whole.Program.Comments[i])
			}
		}
		return fmt.Sprintf("%d comment attachments, whole file has %d", len(comments), len(whole.Program.Comments))
	}
	var wholeTokens []lexer.Token
	for _, token := range p.SyntaxSnapshot(whole.Program).Tokens {
		if token.Type != lexer.EOF {
			wholeTokens = append(wholeTokens, token)
		}
	}
	if !reflect.DeepEqual(tokens, wholeTokens) {
		return fmt.Sprintf("%d tokens, whole file has %d", len(tokens), len(wholeTokens))
	}
	wholeSyntax := p.SyntaxRanges(whole.Program)[1:]
	if len(syntax) != len(wholeSyntax) {
		return fmt.Sprintf("%d syntax ranges, whole file has %d", len(syntax), len(wholeSyntax))
	}
	for i := range syntax {
		x, y := syntax[i], wholeSyntax[i]
		if x.Start != y.Start || x.End != y.End || x.Complete != y.Complete || reflect.TypeOf(x.Node) != reflect.TypeOf(y.Node) {
			return fmt.Sprintf("syntax range %d: %T %d-%d, whole file %T %d-%d", i, x.Node, x.Start, x.End, y.Node, y.Start, y.End)
		}
	}
	return ""
}

// Parsing a file item by item, each top-level item with the context the
// items before it give (previous token, statements before it, file
// target), yields exactly the whole-file parse: statements with every token
// position, documentation and comment attachments, the token tape and every
// node's syntax range. It runs over every formatter, control-flow, LSP and
// Sema fixture that parses without errors, with LF and CRLF line endings.
// Rules: rules/tooling/formatter.md — § 5(1)–(5); rules/foundations/grammar.md — CompilationUnit.
func TestTopLevelFragmentsEqualWholeFileParse(t *testing.T) {
	var files []string
	for _, root := range []string{"../../testdata/formatter", "../../testdata/control_flow", "../../testdata/lsp", "../../testdata/sema"} {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".sec") {
				files = append(files, path)
			}
			return nil
		})
	}
	checked, items := 0, 0
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, newline := range []string{"\n", "\r\n"} {
			source := strings.ReplaceAll(string(raw), "\n", newline)
			if New(lexer.NewWithFile(source, "")).Parse().HasErrors {
				continue
			}
			fragments, err := parseFragments(source)
			if err != nil {
				t.Errorf("%s %q: %v", path, newline, err)
				continue
			}
			if diff := fragmentDifference(source, fragments); diff != "" {
				t.Errorf("%s %q: %s", path, newline, diff)
			}
			checked++
			items += len(fragments)
		}
	}
	for name, source := range map[string]string{
		"byte-order mark":      "\uFEFFmodule main\n\nfn F() void {\n}\n",
		"unicode and comments": "module main // trailing\n\n/** Doc for G. */\nfn G(värde: int) int { return värde } /* tail */\nlet ö := 1 // ö\n\n// detached\n\n// leading\nfn H() void {\n}\n// end one\n// end two\n",
		"import group":         "module main\n\nimport (\n    \"a/b\"\n    c \"c/d\" // alias\n)\nimport \"e/f\"\n\nfn F() void {\n}\n",
		"no final newline":     "module main\n\nfn F() void {\n}",
		"comment-only tail":    "module main\n/* only */",
	} {
		for _, newline := range []string{"\n", "\r\n"} {
			source := strings.ReplaceAll(source, "\n", newline)
			if New(lexer.NewWithFile(source, "")).Parse().HasErrors {
				t.Errorf("%s: fixture has errors", name)
				continue
			}
			fragments, err := parseFragments(source)
			if err != nil {
				t.Errorf("%s %q: %v", name, newline, err)
			} else if diff := fragmentDifference(source, fragments); diff != "" {
				t.Errorf("%s %q: %s", name, newline, diff)
			}
		}
	}
	if checked < 200 {
		t.Errorf("only %d fixtures parse without errors", checked)
	}
	t.Logf("%d fixture versions, %d fragments", checked, items)
}

// The file context reaches a fragment: a `@target` before the module is
// the former file form only at file start, a statement selector that contradicts the file
// target is diagnosed from the carried FileTarget, and a `#target` after a
// statement is misplaced. Each file gives the whole-file parse's statements
// and diagnostics, and dropping the context changes them.
// Rules: rules/foundations/attributes.md — "`#target` file directive", "Conflicting attributes"; rules/tooling/formatter.md — § 5(1)–(5).
func TestTopLevelFragmentsUseFileContext(t *testing.T) {
	diagnostics := func(fragments []Fragment) []string {
		var result []string
		for _, fragment := range fragments {
			for _, diagnostic := range fragment.Diagnostics {
				result = append(result, diagnostic.Message)
			}
		}
		return result
	}
	for name, source := range map[string]string{
		"former @target":          "@target(os: \"linux\")\nmodule main\n\nfn F() void {\n}\n",
		"contradicting selector":  "#target(os: \"linux\", arch: \"amd64\")\nmodule main\n\n@target(os: \"windows\")\nfn F() void {\n}\n",
		"group":                   "#target(os: \"linux\")\nmodule main\n\n@target(arch: \"amd64\") {\n    fn F() void {\n    }\n\n    @target(os: \"windows\") {\n        fn G() void {\n        }\n        // end\n    }\n}\n\nfn H() void {\n}\n",
		"misplaced #target":       "module main\n\n#target(os: \"linux\", arch: \"amd64\")\nfn F() void {\n}\n",
		"canonical file selector": "#target(os: \"linux\")\nmodule main\n\n@target(os: \"macos\")\nfn F() void {\n}\n",
	} {
		fragments, err := parseFragments(source)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if diff := fragmentDifference(source, fragments); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
		var wholeDiagnostics []string
		for _, diagnostic := range New(lexer.NewWithFile(source, "")).Parse().Diagnostics {
			wholeDiagnostics = append(wholeDiagnostics, diagnostic.Message)
		}
		if got := diagnostics(fragments); !reflect.DeepEqual(got, wholeDiagnostics) {
			t.Errorf("%s: diagnostics %q, whole file %q", name, got, wholeDiagnostics)
		}
		// Without context no item is at file start, none follows a
		// statement, and no file target is known.
		var blind []Fragment
		previous := lexer.Token{}
		for range fragments {
			fragment, _ := ParseTopLevelFragment(source, "", FragmentContext{Previous: previous})
			blind = append(blind, fragment)
			if len(fragment.Tokens) > 0 {
				previous = fragment.Tokens[len(fragment.Tokens)-1]
			}
		}
		if fragmentDifference(source, blind) == "" && reflect.DeepEqual(diagnostics(blind), wholeDiagnostics) {
			t.Errorf("%s: the fixture does not depend on the file context", name)
		}
	}
}
