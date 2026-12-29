package formatter

import (
	"errors"
	"strings"
	"testing"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// mlirTexts returns the text of every MLIR body in source.
func mlirTexts(source string) []string {
	var texts []string
	for _, element := range cst.Build(source, "").Elements {
		if element.Kind == cst.Token && element.Token.Type == lexer.MLIR_BODY {
			texts = append(texts, element.Text)
		}
	}
	return texts
}

// Rules: rules/tooling/formatter.md — § 33; rules/foundations/lexical_structure.md — § 17
func TestFormatKeepsMLIRBodies(t *testing.T) {
	source := "module main\nimport \"math\"\nmlir   import   \"vendor/accelerator\"\n\n" +
		"unsafe fn Add( a: int32,b: int32 ) int32    mlir   {   \n      %s = \"a.b\"() { t = \"}{\" } : () -> ()\t  \r\n  // } not a brace\n\n\n\n    scf.if %c {\n %z = a.b { x = 1 }\n    }\n\t  func.return %r : i32\n  }\n" +
		"type Box struct { x: int }\nimpl Box {\nunsafe fn M[U](v: U) fn(int) int\n require( task )\n mlir\n{ func.return } // done\n  unsafe fn N() void mlir {}\n}\n" +
		"fn main() void {\nlet mlir:=1\n}\n"
	want := "module main\n\nimport \"math\"\n\nmlir import \"vendor/accelerator\"\n\n" +
		"unsafe fn Add(a: int32, b: int32) int32 mlir {   \n      %s = \"a.b\"() { t = \"}{\" } : () -> ()\t  \r\n  // } not a brace\n\n\n\n    scf.if %c {\n %z = a.b { x = 1 }\n    }\n\t  func.return %r : i32\n  }\n\n" +
		"type Box struct {\n    x: int,\n}\n\nimpl Box {\n    unsafe fn M[U](v: U) fn(int) int\n    require(task) mlir { func.return } // done\n    unsafe fn N() void mlir {}\n}\n\n" +
		"fn main() void {\n    let mlir := 1\n}\n"
	for _, options := range []Options{{}, {Fix: true}} {
		result := Format(Source{Text: source}, options)
		if result.Malformed || result.Text != want {
			t.Fatalf("fix=%v formatted:\n%q\nwant:\n%q", options.Fix, result.Text, want)
		}
		if again := Format(Source{Text: result.Text}, options).Text; again != result.Text {
			t.Fatalf("second pass changed:\n%s", again)
		}
	}
}

// Every option and body shape keeps the text and reaches a fixed point.
// Rules: rules/tooling/formatter.md — §§ 29(1), 33
func TestFormatMLIRBodyShapes(t *testing.T) {
	texts := []string{"", " ", "\n", "\n\n", "a", " a ", "\n\ta\n\n\n  b\n", "\r\n a\r\n", "\n // x }\n", "\n  a {\n}\n", " \"}\" ", "\n#m = 1\n@x\n", "\n    let  x:=1\n    if(a){b}\n"}
	for _, text := range texts {
		for _, frame := range []string{
			"unsafe  fn F( ) void  mlir {%}\n",
			"unsafe fn F() void mlir // c\n{%}\nlet  x:=1\n",
			"/// Doc.\n@noAlloc\nunsafe fn F() int[] require( task ) mlir {%} // tail\nunsafe fn G() void mlir {%}\n",
			"type B struct { x: int }\nimpl B {\nunsafe fn F() void mlir {%}\nfn G() void { }\n}\n",
			"unsafe fn F() void mlir\n\n{%}",
		} {
			source := "module main\n" + strings.ReplaceAll(frame, "%", text)
			for _, options := range []Options{{}, {VerticalStyle: VerticalCompact, IndentationWidth: 2}, {Fix: true, LineWidth: 20}} {
				result := Format(Source{Text: source}, options)
				if result.Malformed {
					t.Errorf("%q was called malformed", source)
				}
				if before, after := strings.Join(mlirTexts(source), "|"), strings.Join(mlirTexts(result.Text), "|"); before != after {
					t.Errorf("%q changed its text to %q", source, result.Text)
				}
				if again := Format(Source{Text: result.Text}, options).Text; again != result.Text {
					t.Errorf("%q is no fixed point: %q", result.Text, again)
				}
			}
		}
	}
}

// Rules: rules/tooling/formatter.md — §§ 25, 33; rules/compiler/parser_recovery.md — § 85
func TestFormatKeepsMalformedMLIRBodies(t *testing.T) {
	for _, source := range []string{
		"module main\nunsafe fn F( ) void mlir {\n   a {\n\n\nfn  G( ) void { }\n",
		"module main\nfn F( ) void   mlir {\n   a\n }\n",
		"module main\nunsafe fn F() void mlir {  \"}\n",
	} {
		result := Format(Source{Text: source}, Options{})
		if !result.Malformed || result.Text != source || cst.Build(source, "").Text() != source {
			t.Errorf("malformed source changed: %q", result.Text)
		}
	}
}

// Rules: rules/tooling/formatter.md — § 33
func TestFormatMLIRBodiesUsesTheNamedTool(t *testing.T) {
	source := "module main\nunsafe fn F() void mlir { a }\nunsafe fn G() void mlir {}\nunsafe fn H() void mlir { b }\nlet x: string := \" a \"\n"
	calls := 0
	text, err := FormatMLIRBodies(source, func(body string) (string, error) {
		calls++
		return "\n    " + strings.TrimSpace(body) + " {}\n", nil
	})
	if want := "module main\nunsafe fn F() void mlir {\n    a {}\n}\nunsafe fn G() void mlir {}\nunsafe fn H() void mlir {\n    b {}\n}\nlet x: string := \" a \"\n"; err != nil || calls != 2 || text != want {
		t.Fatalf("%d calls, %v:\n%s", calls, err, text)
	}
	for _, bad := range []string{"", "a }", "{", "}{", " a } fn X() void {", "\"", " } unsafe fn X() void mlir { a "} {
		if text, err := FormatMLIRBodies(source, func(string) (string, error) { return bad, nil }); err == nil {
			t.Errorf("accepted %q: %s", bad, text)
		}
	}
	failure := errors.New("no such dialect")
	if _, err := FormatMLIRBodies(source, func(string) (string, error) { return "", failure }); !errors.Is(err, failure) || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("error %v", err)
	}
	if _, err := FormatMLIRBodies("module main\nfn F( void", nil); err == nil {
		t.Error("malformed source was handed to the tool")
	}
}
