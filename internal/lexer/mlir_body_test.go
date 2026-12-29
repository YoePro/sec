package lexer

import (
	"strings"
	"testing"

	compilerdiagnostics "sec/internal/diagnostics"
)

// mlirTokens lexes source and returns its tokens with the lexer.
func mlirTokens(source string) ([]Token, *Lexer) {
	l := New(source)
	var tokens []Token
	for {
		token := l.NextToken()
		if token.Type == EOF {
			return tokens, l
		}
		tokens = append(tokens, token)
	}
}

// Rules: rules/foundations/lexical_structure.md — § 17
func TestMLIRBodyTextIsOneToken(t *testing.T) {
	for name, body := range map[string]string{
		"region":          "\n  scf.if %c {\n    scf.yield\n  }\n  func.return\n",
		"string braces":   ` "a.b"() { t = "}{\"}" } : () -> () `,
		"comment braces":  "\n// } } {\n",
		"tabs and spaces": " \t x \t\n \t",
		"CRLF":            "\r\n  a\r\n\r\n",
		"unicode":         "\n // åäö 漢字\n",
		"no Sec tokens":   " #map ` ' $ \\ @ 0x ",
	} {
		source := "unsafe fn F(a: int) int mlir {" + body + "}\nfn G() void {}\n"
		tokens, l := mlirTokens(source)
		if len(l.Diagnostics()) != 0 {
			t.Errorf("%s: diagnostics %+v", name, l.Diagnostics())
		}
		found := false
		for i, token := range tokens {
			if token.Type != MLIR_BODY {
				continue
			}
			found = true
			if token.Lexeme != body || source[token.ByteStart:token.ByteEnd] != body {
				t.Errorf("%s: text %q, want %q", name, token.Lexeme, body)
			}
			if tokens[i-1].Type != LBRACE || tokens[i-2].Type != MLIR || tokens[i+1].Type != RBRACE || tokens[i+2].Type != FN {
				t.Errorf("%s: neighbours %v %v %v %v", name, tokens[i-2].Type, tokens[i-1].Type, tokens[i+1].Type, tokens[i+2].Type)
			}
			if tokens[i+1].ByteStart != token.ByteEnd || tokens[i+2].Line != strings.Count(source[:tokens[i+2].ByteStart], "\n")+1 {
				t.Errorf("%s: wrong positions after the text", name)
			}
		}
		if !found {
			t.Errorf("%s: no MLIR text", name)
		}
	}
}

// Rules: rules/foundations/grammar.md — § 32(6); rules/foundations/lexical_structure.md — § 17
func TestMLIRMarkerIsContextual(t *testing.T) {
	marked := []string{
		"unsafe fn F() void mlir {}",
		"unsafe fn F() int[] mlir {}",
		"unsafe fn F() int? mlir {}",
		"unsafe fn F() a.B mlir {}",
		"unsafe fn F[T](v: T[3]) Result[T, E] mlir {}",
		"unsafe fn F() fn(int) int mlir {}",
		"unsafe fn F(f: fn(int) int) void require(task, cancellable) mlir {}",
		"unsafe fn F() void\n    mlir\n{}",
		"unsafe fn F() void mlir /* { */ // {\n {}",
		"unsafe fn F() mlir mlir {}",
		"fn G() int\nunsafe fn F() void mlir {}",
		"let f := fn(x: int) int mlir {}",
	}
	for _, source := range marked {
		if tokens, _ := mlirTokens(source); !hasTokenType(tokens, MLIR) {
			t.Errorf("no MLIR body in %q", source)
		}
	}
	ordinary := []string{
		"fn mlir(mlir: mlir) mlir { return mlir }",
		"fn F() ref mlir { }",
		"fn F() a.mlir { }",
		"fn F() int | mlir { }",
		"fn F() fn(int) mlir { }",
		"fn F() fn(fn(int) mlir) mlir { }",
		"let f := fn(x: int) mlir { return x }",
		"let f: fn(int) int := g\nmlir { x: 1 }",
		"let f: fn(int) int\nmlir { x: 1 }",
		"type mlir struct { x: int }",
		"impl mlir { }",
		"fn F() void { if mlir { } }",
		"fn F() void { return mlir { x: 1 } }",
		"fn F() void mlir",
		"mlir import \"a\"",
	}
	for _, source := range ordinary {
		if tokens, _ := mlirTokens(source); hasTokenType(tokens, MLIR) || hasTokenType(tokens, MLIR_BODY) {
			t.Errorf("unexpected MLIR body in %q", source)
		}
	}
}

func hasTokenType(tokens []Token, typ TokenType) bool {
	for _, token := range tokens {
		if token.Type == typ {
			return true
		}
	}
	return false
}

// Rules: rules/foundations/lexical_structure.md — § 17; rules/compiler/parser_recovery.md — § 85
func TestUnterminatedMLIRBodyKeepsWhatFollows(t *testing.T) {
	for name, test := range map[string]struct{ body, rest string }{
		"function":     {"\n  a.b {\n  }", "\n\nfn G() int { return 1 }\n"},
		"unsafe":       {"\n  a", "\n  unsafe fn G() void mlir { b }\n"},
		"type":         {"", "\ntype A struct { x: int }\n"},
		"open region":  {"\n  a {", "\nextern \"C\" fn G() void\n"},
		"end of file":  {"\n  a.b { \n", ""},
		"dotted names": {"\n  type.of %a\n  fn.x %b\n", ""},
	} {
		source := "unsafe fn F() void mlir {" + test.body + test.rest
		tokens, l := mlirTokens(source)
		diagnostics := l.Diagnostics()
		if len(diagnostics) != 1 || diagnostics[0].ID != compilerdiagnostics.LexerUnterminatedMLIRBody || diagnostics[0].Primary.Type != LBRACE {
			t.Errorf("%s: diagnostics %+v", name, diagnostics)
		}
		text := ""
		for _, token := range tokens {
			if token.Type == MLIR_BODY {
				text = token.Lexeme
				break
			}
		}
		if text != test.body {
			t.Errorf("%s: text %q, want %q", name, text, test.body)
		}
		if test.rest != "" && tokens[len(tokens)-1].Type == MLIR_BODY {
			t.Errorf("%s: the following declaration was consumed", name)
		}
	}
}

// A snapshot taken anywhere in a signature or body must give the same tokens.
// Rules: rules/foundations/lexical_structure.md — § 17
func TestMLIRBodySurvivesLookahead(t *testing.T) {
	source := "unsafe fn F[T](f: fn(int) T) T require(task) mlir { a { } }\nlet mlir := 1\n"
	want, _ := mlirTokens(source)
	l := New(source)
	for i, expected := range want {
		state := l.Snapshot()
		for range 4 {
			l.NextToken()
		}
		l.Restore(state)
		if token := l.NextToken(); token != expected {
			t.Fatalf("token %d is %+v, want %+v", i, token, expected)
		}
	}
}
