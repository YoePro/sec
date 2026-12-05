package formatter

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// astShape renders the syntax tree of a valid source without trivia and
// source positions: tokens contribute their type and spelling only, the
// import region is compared as a sorted set (§ 13(5) sorting is formatting),
// and comment attachments are left to the comment checks.
func astShape(t *testing.T, source string) string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse: %v\n%s", p.Errors(), source)
	}
	var imports, rest []string
	for _, statement := range program.Statements {
		var out strings.Builder
		writeShape(&out, reflect.ValueOf(statement), map[uintptr]bool{})
		if _, ok := statement.(*ast.ImportStatement); ok {
			imports = append(imports, out.String())
		} else {
			rest = append(rest, out.String())
		}
	}
	sort.Strings(imports)
	return strings.Join(append(imports, rest...), "\n")
}

var tokenType = reflect.TypeOf(lexer.Token{})

// writeShape writes a position-free rendering of value.
func writeShape(out *strings.Builder, value reflect.Value, seen map[uintptr]bool) {
	if !value.IsValid() {
		out.WriteString("nil")
		return
	}
	if value.Type() == tokenType {
		token := value.Interface().(lexer.Token)
		fmt.Fprintf(out, "%s%q", token.Type, token.Lexeme)
		return
	}
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		if value.IsNil() {
			out.WriteString("nil")
			return
		}
		if value.Kind() == reflect.Pointer {
			if seen[value.Pointer()] {
				out.WriteString("^")
				return
			}
			seen[value.Pointer()] = true
			defer delete(seen, value.Pointer())
		}
		writeShape(out, value.Elem(), seen)
	case reflect.Struct:
		out.WriteString(value.Type().Name())
		out.WriteString("{")
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if !field.IsExported() || positionField(field.Name) {
				continue
			}
			out.WriteString(field.Name)
			out.WriteString(":")
			writeShape(out, value.Field(i), seen)
			out.WriteString(" ")
		}
		out.WriteString("}")
	case reflect.Slice, reflect.Array:
		out.WriteString("[")
		for i := 0; i < value.Len(); i++ {
			writeShape(out, value.Index(i), seen)
			out.WriteString(",")
		}
		out.WriteString("]")
	case reflect.Map:
		keys := value.MapKeys()
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			var part strings.Builder
			writeShape(&part, key, seen)
			part.WriteString("=")
			writeShape(&part, value.MapIndex(key), seen)
			parts = append(parts, part.String())
		}
		sort.Strings(parts)
		out.WriteString("map[" + strings.Join(parts, ",") + "]")
	default:
		fmt.Fprintf(out, "%v", value.Interface())
	}
}

// positionField names AST fields that record source positions or raw layout
// rather than syntax.
func positionField(name string) bool {
	switch name {
	case "Line", "Column", "ByteStart", "ByteEnd", "Offset", "EndLine", "EndColumn",
		"Commas": // separator bookkeeping; a trailing comma is layout (§ 11)
		return true
	}
	return false
}

// tokenStructure returns the non-comment token types and spellings of source,
// leaving out a comma directly before a closing delimiter (§ 11 trailing
// commas are layout).
func tokenStructure(source string) []string {
	var tokens []string
	l := lexer.New(source)
	for token := l.NextToken(); token.Type != lexer.EOF; token = l.NextToken() {
		if token.Type == lexer.COMMENT {
			continue
		}
		if token.Type == lexer.RPAREN || token.Type == lexer.RBRACKET || token.Type == lexer.RBRACE {
			if count := len(tokens); count > 0 && tokens[count-1] == string(lexer.COMMA)+`","` {
				tokens = tokens[:count-1]
			}
		}
		tokens = append(tokens, fmt.Sprintf("%s%q", token.Type, token.Lexeme))
	}
	sort.Strings(tokens)
	return tokens
}

// roundTripSources returns every valid .sec file under testdata.
func roundTripSources(t *testing.T) map[string]string {
	t.Helper()
	sources := map[string]string{}
	for _, root := range []string{"../../testdata"} {
		if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.HasSuffix(path, ".sec") {
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					return readErr
				}
				// Valid means what the formatter proves valid: no parser
				// error and no recovery episode (§ 25(1)).
				if !parseSnapshot(string(data)).Malformed {
					sources[path] = string(data)
				}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return sources
}

// Valid source round-trips through ordinary formatting: after the sanctioned
// token rewrites (module-level `static`, statement `++`/`--`, canonical unit
// metadata names and the import region; static.md §§ 3, 25, operators.md,
// units.md, formatter.md § 13), parsing the formatted text gives the same
// syntax tree modulo trivia, source positions and import order, and the
// multiset of meaningful tokens is unchanged apart from trailing commas, over
// every valid testdata file in default style and every formatter
// fixture also in compact/indent 2 style.
// Rules: rules/tooling/formatter.md — § 30(4), § 30(5), § 3(3), § 29.
func TestOrdinaryFormattingRoundTrip(t *testing.T) {
	sources := roundTripSources(t)
	if len(sources) < 100 {
		t.Fatalf("only %d valid sources", len(sources))
	}
	failures := 0
	for name, source := range sources {
		configurations := []Options{{}}
		if strings.Contains(name, "testdata/formatter") {
			configurations = append(configurations, Options{VerticalStyle: VerticalCompact, IndentationWidth: 2})
		}
		for _, options := range configurations {
			got := Format(Source{Text: source}, options)
			if got.Malformed {
				t.Errorf("%s %+v: valid source reported malformed", name, options)
				continue
			}
			// The sanctioned token rewrites (module-level static, statement
			// ++/--, unit metadata names, the import region) are the only
			// structural changes; every later pass preserves structure.
			rewritten := formatRewritePhase(cst.Build(source, "").NormalizeLineEndings(), options.compact())
			if before, after := astShape(t, rewritten), astShape(t, got.Text); before != after {
				failures++
				if failures <= 5 {
					t.Errorf("%s %+v: syntax tree changed\n%s", name, options, firstDifference(before, after))
				}
			}
			if before, after := tokenStructure(rewritten), tokenStructure(got.Text); strings.Join(before, " ") != strings.Join(after, " ") {
				failures++
				if failures <= 5 {
					t.Errorf("%s %+v: token structure changed\n%s", name, options, firstDifference(strings.Join(before, "\n"), strings.Join(after, "\n")))
				}
			}
		}
	}
	if failures > 0 {
		t.Errorf("%d round-trip failures", failures)
	}
}

// firstDifference shows the first differing line of two renderings.
func firstDifference(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			cut := func(s string) string {
				for j := 0; j < len(s) && j < len(b[i]) && j < len(a[i]); j++ {
					if a[i][j] != b[i][j] {
						start := max(0, j-150)
						return s[start:min(len(s), j+150)]
					}
				}
				return s[:min(len(s), 300)]
			}
			return "before: " + cut(a[i]) + "\nafter:  " + cut(b[i])
		}
	}
	return fmt.Sprintf("lengths %d and %d", len(a), len(b))
}
