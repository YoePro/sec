package formatter

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// goldenCase is one golden pair: input formats to expected under options.
// An empty input marks a canonical-only golden.
type goldenCase struct {
	input, expected string
	options         Options
}

// goldenOtherSurfaces are goldens of another formatting surface, run by their
// own tests: range formatting (range_test.go).
var goldenOtherSurfaces = map[string]bool{"range_selection.expected.sec": true}

// goldenCanonicalOnly are canonical goldens without a messy input.
var goldenCanonicalOnly = map[string]bool{"interpolation_alignment.expected.sec": true}

// goldenCases reads the golden pairs and their project settings from the
// shared CLI/LSP corpus (adaptive-width lines need an editor viewport and are
// run by the CLI/LSP tests), adds the attribute golden, and the
// canonical-only goldens.
func goldenCases(t *testing.T) []goldenCase {
	t.Helper()
	data, err := os.ReadFile("../../testdata/formatter/cli_lsp_equivalence.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := []goldenCase{{input: "attributes/general.sec", expected: "attributes/general.expected.sec"}}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.Contains(line, "adaptive") {
			continue
		}
		fields := strings.SplitN(line, " ", 3)
		options := Options{}
		if len(fields) == 3 {
			for _, setting := range strings.Split(fields[2], ";") {
				key, value, _ := strings.Cut(setting, "=")
				key, value = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), `"`)
				number, _ := strconv.Atoi(value)
				switch key {
				case "vertical_style":
					options.VerticalStyle = VerticalStyle(value)
				case "indentation_width":
					options.IndentationWidth = number
				case "max_alignment_padding":
					options.MaxAlignmentPadding = number
				case "line_width":
					options.LineWidth = uint64(number)
				case "language_corrections":
					options.Fix = value == "true"
				default:
					t.Fatalf("golden runner does not know setting %q", key)
				}
			}
		}
		cases = append(cases, goldenCase{input: fields[0], expected: fields[1], options: options})
	}
	for name := range goldenCanonicalOnly {
		cases = append(cases, goldenCase{expected: name})
	}
	return cases
}

// Every golden follows the § 30(2) structure: its messy input formats to the
// canonical output, the canonical output formats to itself (the automatic
// second pass of § 30(3)), and every *.expected.sec under testdata/formatter
// belongs to a golden case, so a new golden cannot be left unchecked.
// Boundary goldens are TestWidthBoundaries, TestMalformedRegionsKeepExactBytes
// and the clean-multiline lines of the corpus.
// Rules: rules/tooling/formatter.md — § 30(1), § 30(2), § 30(3).
func TestGoldenStructure(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("../../testdata/formatter", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	covered := map[string]bool{}
	for _, test := range goldenCases(t) {
		covered[test.expected] = true
		want := read(test.expected)
		if test.input != "" {
			if got := Format(Source{Text: read(test.input)}, test.options); got.Text != want {
				t.Errorf("%s %+v: messy input does not give %s:\n%s", test.input, test.options, test.expected, got.Text)
			}
		}
		if got := Format(Source{Text: want}, test.options); got.Malformed || got.Text != want {
			t.Errorf("%s %+v: canonical output changes on a second pass:\n%s", test.expected, test.options, got.Text)
		}
	}
	if err := filepath.Walk("../../testdata/formatter", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".expected.sec") {
			return err
		}
		name, _ := filepath.Rel("../../testdata/formatter", path)
		if !covered[filepath.ToSlash(name)] && !goldenOtherSurfaces[name] {
			t.Errorf("golden %s belongs to no golden case", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
