package formatter

import (
	"os"
	"path/filepath"
	"testing"
)

// The rewrite phase computes module-static removal, the import region and the
// CST token rewrites on one snapshot and gives the same text as running them
// one after another, each on its own snapshot.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 13, § 29(1).
func TestRewritePhaseMatchesSequentialRewrites(t *testing.T) {
	sources := []string{"module m\n\nimport \"zeta\"\n\nstatic let mut counter: int := 0\n\nimport \"alpha\"\n\nfn F() void {\n    counter++\n}\n"}
	paths, _ := filepath.Glob("../../testdata/formatter/*.sec")
	for _, path := range paths {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, string(source))
	}
	for _, source := range sources {
		for _, compact := range []bool{false, true} {
			sequential := formatCSTTokenRewrites(formatImportRegion(formatModuleStatic(source), compact))
			if got := formatRewritePhase(source, compact); got != sequential {
				t.Errorf("rewrite phase differs from sequential rewrites:\n%s\nwant:\n%s", got, sequential)
			}
		}
	}
	got := Format(Source{Text: sources[0]}, Options{}).Text
	want := "module m\n\nimport (\n    \"alpha\"\n    \"zeta\"\n)\n\nlet mut counter: int := 0\n\nfn F() void {\n    counter += 1\n}\n"
	if got != want {
		t.Errorf("combined rewrites:\n%s\nwant:\n%s", got, want)
	}
}
