package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDocumentRejectsMalformedTrailingYAML protects single-document parsing:
// a decoder error on a second document is not a successful end of input.
// Contract: governance/governance-schema-v2.md §2.1; v1/Y01 strict loading.
func TestDocumentRejectsMalformedTrailingYAML(t *testing.T) {
	for _, tail := range []string{"---\n[", "---\nbroken: ["} {
		if _, err := parseDocument("fragment.yaml", []byte(checkedFragment+tail)); err == nil {
			t.Fatalf("accepted malformed trailing document %q", tail)
		}
	}
}

// TestTrailingDocumentCannotBeFormattedAway prevents an editor/check operation
// from silently losing the invalid tail of an otherwise valid fragment.
// Contract: governance/governance-schema-v2.md §§2.1,9; existing v1 editing.
func TestTrailingDocumentCannotBeFormattedAway(t *testing.T) {
	source := checkedFragment + "---\nbroken: ["
	dir := governanceFixture(t, map[string]string{"core.yaml": source})
	for _, args := range [][]string{
		{"check", "-dir", dir},
		{"fmt", "-write", "-dir", dir},
	} {
		out, err := runCommand(t, args...)
		if err == nil || !strings.Contains(out+err.Error(), "invalid trailing YAML document") {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		data, err := os.ReadFile(filepath.Join(dir, "core.yaml"))
		if err != nil || string(data) != source {
			t.Fatalf("failed operation changed original bytes: %v %s", err, data)
		}
	}
}
