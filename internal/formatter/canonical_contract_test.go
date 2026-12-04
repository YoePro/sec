package formatter

import (
	"strings"
	"testing"

	"sec/internal/lexer"
)

// canonicalCase is one focused canonical-layout example: input formats to
// want under options, and want is a fixed point.
type canonicalCase struct {
	rule, input, want string
	options           Options
}

func checkCanonicalCases(t *testing.T, cases []canonicalCase) {
	t.Helper()
	for _, c := range cases {
		got := Format(Source{Text: c.input}, c.options)
		if got.Malformed || got.Text != c.want {
			t.Errorf("§ %s (malformed=%v):\n%s\nwant:\n%s", c.rule, got.Malformed, got.Text, c.want)
			continue
		}
		if again := Format(Source{Text: got.Text}, c.options).Text; again != got.Text {
			t.Errorf("§ %s is not idempotent:\n%s", c.rule, again)
		}
	}
}

// Formatting is canonical for one configuration: sources that differ only in
// horizontal spacing, tabs, brace placement and half-broken (not clean
// multiline) lists give the same output, and that output is a
// fixed point; the token sequence (apart from trailing commas) never changes.
// Rules: rules/tooling/formatter.md — § 3(1), § 3(3).
func TestCanonicalOutputIsLayoutIndependent(t *testing.T) {
	layouts := []string{
		"module main\n\nfn Add(a: int, b: int) int {\n    let total := Sum(a, b)\n    return total\n}\n",
		"module main\n\nfn Add( a :int,b:int )int{\n\tlet total:=Sum(a,\n b,)\n    return total }\n",
		"module main\n\nfn Add(a: int,\n  b: int) int\n{\n  let total := Sum(a, b)\n  return total\n}\n",
	}
	for _, options := range []Options{{}, {VerticalStyle: VerticalCompact, IndentationWidth: 2}} {
		first := Format(Source{Text: layouts[0]}, options).Text
		for _, layout := range layouts {
			got := Format(Source{Text: layout}, options)
			if got.Malformed || got.Text != first {
				t.Errorf("options %+v: layout\n%s\nformats to\n%s\nwant\n%s", options, layout, got.Text, first)
			}
			if tokens(got.Text) != tokens(layout) {
				t.Errorf("token sequence changed:\n%s\n%s", tokens(layout), tokens(got.Text))
			}
		}
	}
}

// tokens joins the lexemes of text, leaving out commas before a closing
// delimiter, which formatting may add or remove (§ 11).
func tokens(text string) string {
	var lexemes []string
	l := lexer.New(text)
	for token := l.NextToken(); token.Type != lexer.EOF; token = l.NextToken() {
		if token.Type == lexer.RPAREN || token.Type == lexer.RBRACKET || token.Type == lexer.RBRACE {
			if count := len(lexemes); count > 0 && lexemes[count-1] == "," {
				lexemes = lexemes[:count-1]
			}
		}
		lexemes = append(lexemes, token.Lexeme)
	}
	return strings.Join(lexemes, " ")
}

// Focused examples for the § 3 and § 6–§ 12 paragraphs that the wider
// suites exercise only indirectly.
// Rules: rules/tooling/formatter.md — § 3(8), § 3(11), § 3(12), § 6(1),
// § 6(2), § 8(8), § 9(8a), § 9(11), § 9(12), § 10(8), § 10(9), § 11(5), § 11(6),
// § 11(8), § 12(2), § 12(3), § 12(13), § 12(16).
func TestCanonicalLayoutParagraphs(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "3(8) structure forces multiline", input: "fn F() void { A() }\n", want: "fn F() void {\n    A()\n}\n"},
		{rule: "3(11) data is not broken", input: "fn F() void {\n    let s := \"a very long string literal that by itself is already far wider than the preferred width\"\n}\n", want: "fn F() void {\n    let s := \"a very long string literal that by itself is already far wider than the preferred width\"\n}\n", options: Options{LineWidth: 60}},
		{rule: "3(12) no semantic cleanup", input: "fn F(a: int) int {\n    if (a > 0x00FF) {\n        return ((a)) + 1_000\n    }\n    return a\n}\n", want: "fn F(a: int) int {\n    if (a > 0x00FF) {\n        return ((a)) + 1_000\n    }\n    return a\n}\n"},
		{rule: "6(1) spaces only", input: "fn F() void {\n\tif true {\n\t\tA()\n\t}\n}\n", want: "fn F() void {\n    if true {\n        A()\n    }\n}\n"},
		{rule: "6(2) one width per level (2)", input: "fn F() void {\nif true {\nA()\n}\n}\n", want: "fn F() void {\n  if true {\n    A()\n  }\n}\n", options: Options{IndentationWidth: 2}},
		{rule: "6(2) one width per level (6)", input: "fn F() void {\nif true {\nA()\n}\n}\n", want: "fn F() void {\n      if true {\n            A()\n      }\n}\n", options: Options{IndentationWidth: 6}},
		{rule: "8(8) empty executable blocks", input: "fn F(a: bool) void {}\nfn G(a: bool) void {\n    if a {}\n}\n", want: "fn F(a: bool) void {\n}\nfn G(a: bool) void {\n    if a {\n    }\n}\n"},
		{rule: "9(8a) colon stays on the name", input: "type S struct {\n    A : int,\n    LongName  :  int, // c\n    Y: int,   // longer\n}\n", want: "type S struct {\n    A:        int,\n    LongName: int, // c\n    Y:        int, // longer\n}\n"},
		{rule: "9(11) properties are not aligned", input: "impl S {\n    property A: int {\n        get {\n            return 1\n        }\n    }\n    property LongerName: int {\n        get {\n            return 2\n        }\n    }\n}\n", want: "impl S {\n    property A: int {\n        get {\n            return 1\n        }\n    }\n    property LongerName: int {\n        get {\n            return 2\n        }\n    }\n}\n"},
		{rule: "9(12) functions are not aligned", input: "fn A() void {\n}\nfn LongName(value: int) void {\n}\n", want: "fn A() void {\n}\nfn LongName(value: int) void {\n}\n"},
		{rule: "10(8) clean multiline kept, broken mixture joined", input: "fn F() void {\n    let xs := [\n        1,\n        2,\n    ]\n    Call(a,\n        b)\n}\n", want: "fn F() void {\n    let xs := [\n        1,\n        2,\n    ]\n    Call(a, b)\n}\n"},
		{rule: "10(9) a long type is not broken inside", input: "fn F() void {\n    let table: Map[string, Option[Result[List[int], CollectionError]]] := Make()\n}\n", want: "fn F() void {\n    let table: Map[string, Option[Result[List[int], CollectionError]]] := Make()\n}\n", options: Options{LineWidth: 60}},
		{rule: "11(5) single-line drops the trailing comma", input: "fn F() void {\n    Call(a, b,)\n    let xs := [1, 2,]\n}\n", want: "fn F() void {\n    Call(a, b)\n    let xs := [1, 2]\n}\n"},
		{rule: "11(6) multiline keeps the trailing comma rule", input: "fn F() void {\n    Call(\n        a,\n        b\n    )\n}\n", want: "fn F() void {\n    Call(\n        a,\n        b,\n    )\n}\n"},
		{rule: "11(8) named values keep their own grammar", input: "type Color enum {\n    Red\n    Green\n}\n", want: "type Color enum {\n    Red\n    Green\n}\n"},
		{rule: "12(2) empty line comment", input: "fn F() void {\n    // one\n    //   \n    // two\n}\n", want: "fn F() void {\n    // one\n    //\n    // two\n}\n"},
		{rule: "12(3) an empty line separates comment blocks", input: "fn F() void {\n    // one\n    // two\n\n    // three\n    A()\n}\n", want: "fn F() void {\n    // one\n    // two\n\n    // three\n    A()\n}\n"},
		{rule: "12(13) block comment prose is kept", input: "fn F() void {\n    /* A block comment whose prose is long enough that a reflowing formatter might wrap it. */\n    A()\n}\n", want: "fn F() void {\n    /* A block comment whose prose is long enough that a reflowing formatter might wrap it. */\n    A()\n}\n", options: Options{LineWidth: 60}},
		{rule: "12(16) member comments stay before the member", input: "type Color enum {\n    // The red one.\n    Red\n    /** Green. */\n    Green\n}\n", want: "type Color enum {\n    // The red one.\n    Red\n    /** Green. */\n    Green\n}\n"},
	})
}

// Structured vertical spacing separates aggregate types and documented major
// declarations, keeps documentation attached to its declaration, and leaves
// simple declarations, statements around control flow and consecutive defer
// blocks together.
// Rules: rules/tooling/formatter.md — § 7(5), § 7(7), § 7(8), § 7(10),
// § 7(11), § 7(12), § 12(15).
func TestStructuredVerticalParagraphs(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "7(5) aggregate types are separated", input: "let a := 1\ntype P struct {\n    X: int,\n}\nlet b := 2\n", want: "let a := 1\n\ntype P struct {\n    X: int,\n}\n\nlet b := 2\n"},
		{rule: "7(7) 7(8) 12(15) documented declarations", input: "/** First. */\nfn A() void {\n}\nlet b := 2\n/** Adds. */\nfn Add(a: int) int {\n    return a\n}\n", want: "/** First. */\nfn A() void {\n}\nlet b := 2\n\n/** Adds. */\nfn Add(a: int) int {\n    return a\n}\n"},
		{rule: "7(11) simple declarations stay together", input: "type B int\ntype C int\nlet q := 1\nlet r := 2\n", want: "type B int\ntype C int\nlet q := 1\nlet r := 2\n"},
		{rule: "7(10) 7(12) statements and defers", input: "fn F(a: int) void {\n    let b := 1\n    if a > b {\n        A()\n    }\n    let c := 3\n    defer {\n        A()\n    }\n    defer {\n        B()\n    }\n    // between\n    defer {\n        C()\n    }\n}\n", want: "fn F(a: int) void {\n    let b := 1\n    if a > b {\n        A()\n    }\n    let c := 3\n    defer {\n        A()\n    }\n    defer {\n        B()\n    }\n    // between\n    defer {\n        C()\n    }\n}\n"},
	})
}
