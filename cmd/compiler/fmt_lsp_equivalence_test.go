package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fmtEquivalenceCase is one line of the shared CLI/LSP equivalence corpus.
type fmtEquivalenceCase struct {
	input, expected, manifest string
}

// loadFmtEquivalenceCorpus reads testdata/formatter/cli_lsp_equivalence.txt,
// which cmd/lsp reads as well, so both surfaces are held to the same bytes.
// Rules: rules/tooling/formatter.md — § 28(1)–(4).
func loadFmtEquivalenceCorpus(t *testing.T) []fmtEquivalenceCase {
	t.Helper()
	data, err := os.ReadFile("../../testdata/formatter/cli_lsp_equivalence.txt")
	if err != nil {
		t.Fatal(err)
	}
	var cases []fmtEquivalenceCase
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, " ", 3)
		if len(fields) < 2 {
			t.Fatalf("malformed corpus line %q", line)
		}
		manifest := "[format]\n"
		if len(fields) == 3 {
			manifest += strings.ReplaceAll(fields[2], ";", "\n") + "\n"
		}
		cases = append(cases, fmtEquivalenceCase{input: fields[0], expected: fields[1], manifest: manifest})
	}
	return cases
}

// The CLI formats every corpus input, in LF and CRLF form, to exactly the
// expected bytes that cmd/lsp's TestLSPFormattingMatchesCLICorpus also
// requires; a second run is a no-op. A clean multiline form that would fit on
// one line stays multiline at every width (format-on-save intent).
// Rules: rules/tooling/formatter.md — § 3(6), § 3(9), § 28(1)–(4).
func TestFmtMatchesLSPCorpus(t *testing.T) {
	for _, test := range loadFmtEquivalenceCorpus(t) {
		input := readFile(t, filepath.Join("../../testdata/formatter", test.input))
		want := readFile(t, filepath.Join("../../testdata/formatter", test.expected))
		for _, crlf := range fmtEquivalenceLineEndings(input) {
			source := input
			if crlf {
				source = strings.ReplaceAll(input, "\n", "\r\n")
			}
			_, file := writeFmtProject(t, test.manifest, source)
			if err := runFmtCommand([]string{file}); err != nil {
				t.Fatalf("%s (%q, crlf %v): %v", test.input, test.manifest, crlf, err)
			}
			if got := readFile(t, file); got != want {
				t.Fatalf("%s (%q, crlf %v):\n%s\nwant %s:\n%s", test.input, test.manifest, crlf, got, test.expected, want)
			}
			if err := runFmtCommand([]string{"--check", file}); err != nil {
				t.Fatalf("%s: second pass not canonical: %v", test.input, err)
			}
		}
	}
}

// fmtEquivalenceLineEndings selects LF, plus CRLF when the input has no raw
// string literal and no MLIR body: a multiline raw literal keeps its own line
// endings as data, and an MLIR body is kept byte for byte, so their CRLF form
// has a different canonical result than the LF golden.
// Rules: rules/tooling/formatter.md — §§ 3(10), 33; rules/foundations/lexical_structure.md — § 2.
func fmtEquivalenceLineEndings(input string) []bool {
	if strings.Contains(input, "`") || strings.Contains(input, " mlir {") {
		return []bool{false}
	}
	return []bool{false, true}
}
