package formatter

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The incremental range path formats only the selected units and their
// alignment cluster, yet returns the same edit as the whole-document oracle
// for every top-level unit of every parseable fixture, with LF and CRLF line
// endings; selections it cannot prove self-contained fall back to the oracle.
// Rules: rules/tooling/formatter.md §§5,9,12,13,25,28,29; rules/tooling/lsp.md Appendix A.8.
func TestIncrementalRangeMatchesWholeDocumentOracle(t *testing.T) {
	files := []string{}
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
	units, incremental := 0, 0
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data := string(raw)
		for _, newline := range []string{"\n", "\r\n"} {
			text := strings.ReplaceAll(data, "\n", newline)
			program, regions := formattingRegions(text)
			if program == nil || len(regions) > 40 {
				continue
			}
			for i, region := range regions {
				for _, selection := range [][2]int{{region.Start, region.Start}, {region.Start, region.End}} {
					options := DefaultOptions()
					want, wantChanged := rangeEditWholeDocument(Source{Text: text}, options, selection[0], selection[1])
					got, gotChanged := RangeEdit(Source{Text: text}, options, selection[0], selection[1])
					if got != want || gotChanged != wantChanged {
						t.Fatalf("%s unit %d %q newline %q:\nincremental %v %+v\noracle      %v %+v", path, i, text[region.Start:region.End], newline, gotChanged, got, wantChanged, want)
					}
					units++
					if _, _, ok := rangeEditIncremental(Source{Text: text}, options, selection[0], selection[1]); ok {
						incremental++
					}
				}
			}
		}
	}
	if incremental == 0 || incremental*2 < units {
		t.Fatalf("incremental path used for %d of %d selections", incremental, units)
	}
	t.Logf("%d files, %d selections, %d incremental", len(files), units, incremental)
}

// Language Corrections, whole-document selections, module headers and import
// groups always use the whole-document path.
// Rules: rules/tooling/formatter.md §§12,13,26.
func TestIncrementalRangeDeclinesContextDependentSelections(t *testing.T) {
	text := "module main\n\nimport \"b\"\nimport \"a\"\n\nfn F() int {\n    return 1+2\n}\n"
	at := strings.Index(text, "return")
	for name, selection := range map[string]struct {
		options    Options
		start, end int
	}{
		"fix":    {Options{Fix: true}, at, at},
		"whole":  {DefaultOptions(), 0, len(text)},
		"module": {DefaultOptions(), 0, 0},
		"import": {DefaultOptions(), strings.Index(text, "import"), strings.Index(text, "import")},
	} {
		if _, _, ok := rangeEditIncremental(Source{Text: text}, selection.options, selection.start, selection.end); ok {
			t.Errorf("%s: incremental path must decline", name)
		}
	}
	edit, changed, ok := rangeEditIncremental(Source{Text: text}, DefaultOptions(), at, at)
	if !ok || !changed || edit.NewText == "" || !strings.Contains(text[:edit.Start]+edit.NewText+text[edit.End:], "return 1 + 2") {
		t.Fatalf("function unit must format incrementally: %v %v %+v", ok, changed, edit)
	}
}

// A selected unit aligns with its blank-line-free neighbours exactly as in the
// whole document, because the standalone document carries the whole cluster.
// Rules: rules/tooling/formatter.md §§7(6),9(8–10),12.
func TestIncrementalRangeKeepsClusterAlignment(t *testing.T) {
	text := "module main\n\ntype Id int\ntype LongerName   string\n\nfn F() void {\n}\n"
	at := strings.Index(text, "type Id")
	edit, changed, ok := rangeEditIncremental(Source{Text: text}, DefaultOptions(), at, at)
	want, wantChanged := rangeEditWholeDocument(Source{Text: text}, DefaultOptions(), at, at)
	if !ok || edit != want || changed != wantChanged {
		t.Fatalf("incremental %v %v %+v, oracle %v %+v", ok, changed, edit, wantChanged, want)
	}
	if got := text[:edit.Start] + edit.NewText + text[edit.End:]; !strings.Contains(got, "type Id         int\n") {
		t.Fatalf("selected unit lost its cluster alignment:\n%s", got)
	}
}
