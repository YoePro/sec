package formatter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// boundaryCall returns a function whose call line is exactly columns wide
// and the canonical broken form of that call.
func boundaryCall(t *testing.T, columns int) (single, broken string) {
	t.Helper()
	// "    Configure(" + first + ", " + second + ")"
	fixed := utf8.RuneCountInString("    Configure(, second)")
	first := "first" + strings.Repeat("A", columns-fixed-len("first"))
	line := "    Configure(" + first + ", second)"
	if utf8.RuneCountInString(line) != columns {
		t.Fatalf("boundary line is %d columns", utf8.RuneCountInString(line))
	}
	single = "fn F() void {\n" + line + "\n}\n"
	broken = "fn F() void {\n    Configure(\n        " + first + ",\n        second,\n    )\n}\n"
	return single, broken
}

// Width boundaries: a line exactly as wide as the preferred width stays,
// one column more breaks, at the default 119/120/121 and at the effective
// widths 80 and 200.
// Rules: rules/tooling/formatter.md — § 30(7), § 30(8), § 10(1)–(2), § 4(11).
func TestWidthBoundaries(t *testing.T) {
	for _, width := range []int{80, 119, 120, 121, 200} {
		fits, _ := boundaryCall(t, width)
		over, overBroken := boundaryCall(t, width+1)
		// A half-broken call is not a clean multiline form (§ 3(6)); it
		// joins when the joined line fits.
		mixed := strings.Replace(fits, ", second)", ",\n        second)", 1)
		checkCanonicalCases(t, []canonicalCase{
			{rule: fmt.Sprintf("30(8) %d columns at width %d", width, width), input: mixed, want: fits, options: Options{LineWidth: uint64(width)}},
			{rule: fmt.Sprintf("30(8) %d columns at width %d", width+1, width), input: over, want: overBroken, options: Options{LineWidth: uint64(width)}},
		})
	}
	// The default width is 120.
	fits, _ := boundaryCall(t, 120)
	over, overBroken := boundaryCall(t, 121)
	checkCanonicalCases(t, []canonicalCase{
		{rule: "30(8) default width keeps 120 columns", input: fits, want: fits},
		{rule: "30(8) default width breaks 121 columns", input: over, want: overBroken},
	})
}

// deeplyNested exercises nesting, alignment and continuation in every
// configuration of the matrix.
const deeplyNested = "module main\n\nfn F(a: int) int {\n    if a > 0 {\n        for i in 0..<a {\n            while i > 1 {\n                switch i {\n                    case 2:\n                        let short := Wrap(Wrap(Wrap(i)))\n                        let longerName := [1, 2, 3]\n                    default:\n                        defer {\n                            Done()\n                        }\n                }\n            }\n        }\n    }\n    return a\n}\n"

// Every formatter fixture, plus a deeply nested function, formats to a fixed
// point in both vertical styles, at indentation widths 2, 4 and 6, and at
// effective widths 80, 120 and 200. Valid input stays valid, malformed
// input is returned unchanged, and valid output is indented with spaces only
// (structural levels per width are checked by TestLinePlanOwnsEveryIndentation;
// aligned continuation rows may sit at explicit columns, § 9(13)–(15)).
// Rules: rules/tooling/formatter.md — § 30(6), § 30(7), § 30(9), § 30(10), § 6(1)–(2), § 29.
func TestConfigurationMatrix(t *testing.T) {
	sources := map[string]string{"deeply nested": deeplyNested}
	if err := filepath.Walk("../../testdata/formatter", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".sec") {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			sources[path] = string(data)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for name, source := range sources {
		for _, style := range []VerticalStyle{VerticalStructured, VerticalCompact} {
			for _, indentation := range []int{2, 4, 6} {
				for _, width := range []uint64{80, 120, 200} {
					options := Options{VerticalStyle: style, IndentationWidth: indentation, LineWidth: width}
					first := Format(Source{Text: source}, options)
					if first.Malformed {
						if first.Text != source {
							t.Errorf("%s %+v: malformed source changed", name, options)
						}
						continue
					}
					if again := Format(Source{Text: first.Text}, options); again.Malformed || again.Text != first.Text {
						t.Errorf("%s %+v: not a fixed point", name, options)
						continue
					}
					if line, ok := tabIndentedLine(first.Text); !ok {
						t.Errorf("%s %+v: tab in indentation: %q", name, options, line)
					}
				}
			}
		}
	}
}

// tabIndentedLine reports the first line whose indentation holds a tab,
// skipping lines inside multiline raw strings and MLIR bodies, whose text is
// kept as written (formatter.md § 33).
func tabIndentedLine(text string) (string, bool) {
	for _, element := range cst.Build(text, "").Elements {
		if element.Kind == cst.Token && element.Token.Type == lexer.MLIR_BODY {
			text = strings.Replace(text, element.Text, "", 1)
		}
	}
	inRaw := false
	for _, line := range strings.Split(text, "\n") {
		skip := inRaw
		if strings.Count(line, "`")%2 == 1 {
			inRaw = !inRaw
		}
		if !skip && strings.Contains(line[:len(line)-len(strings.TrimLeft(line, " \t"))], "\t") {
			return line, false
		}
	}
	return "", true
}
