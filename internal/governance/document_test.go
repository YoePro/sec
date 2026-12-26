package governance

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestDocumentVersions exercises explicit dispatch and registered inheritance,
// including standalone and supported mixed-version contexts. No schema is
// inferred from record content, and malformed index context is not ignored.
// Contract: governance/governance-schema-v2.md §§2.2,3.1,3.3,9.
func TestDocumentVersions(t *testing.T) {
	for _, tc := range []struct {
		name, source     string
		kind             DocumentKind
		context, version SchemaVersion
		inherited        bool
	}{
		{"v1 index", "schema_version: 1\nfragments: []", IndexDocument, 0, SchemaV1, false},
		{"v2 index", "schema_version: 2\nfragments: []", IndexDocument, 0, SchemaV2, false},
		{"v1 standalone", "schema_version: 1\narea: example\nintegrations: []", FragmentDocument, 0, SchemaV1, false},
		{"v2 standalone", "schema_version: 2\narea: example\npurpose: Example\nintegrations: []", FragmentDocument, 0, SchemaV2, false},
		{"inherit v1", "area: example\nintegrations: []", FragmentDocument, SchemaV1, SchemaV1, true},
		{"inherit v2", "area: example\nintegrations: []", FragmentDocument, SchemaV2, SchemaV2, true},
		{"v1 in v2 workspace", "schema_version: 1", FragmentDocument, SchemaV2, SchemaV1, false},
		{"v2 in v1 workspace", "schema_version: 2", FragmentDocument, SchemaV1, SchemaV2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := LoadDocument("example.yaml", []byte(tc.source), tc.kind, tc.context)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Kind != tc.kind || doc.Version != tc.version || doc.InheritedVersion != tc.inherited || doc.Coverage() != SyntaxAndVersionOnly {
				t.Fatalf("unexpected dispatch or overstated validation: %+v", doc)
			}
			if doc.Syntax.Root.Kind != yaml.MappingNode || string(doc.Syntax.Source) != tc.source {
				t.Fatal("syntax/source changed")
			}
		})
	}
}

// TestDocumentVersionFailures requires actionable structured header errors.
// Contract: governance/governance-schema-v2.md §§2.1–2.2,3.1,3.3.
func TestDocumentVersionFailures(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		kind         DocumentKind
		context      SchemaVersion
		field        string
	}{
		{"missing standalone version", "area: example", FragmentDocument, 0, "schema_version"},
		{"index cannot inherit", "fragments: []", IndexDocument, SchemaV2, "schema_version"},
		{"text version", "schema_version: \"2\"", FragmentDocument, 0, "schema_version"},
		{"null version", "schema_version: null", FragmentDocument, SchemaV2, "schema_version"},
		{"bool version", "schema_version: true", FragmentDocument, 0, "schema_version"},
		{"float version", "schema_version: 2.0", FragmentDocument, 0, "schema_version"},
		{"list version", "schema_version: [2]", FragmentDocument, 0, "schema_version"},
		{"unsupported version", "schema_version: 3", FragmentDocument, SchemaV2, "schema_version"},
		{"overflow version", "schema_version: !!int 999999999999999999999999999999999", FragmentDocument, 0, "schema_version"},
		{"malformed context with explicit version", "schema_version: 1", FragmentDocument, 99, "index.schema_version"},
		{"invalid kind", "schema_version: 2", "other", 0, "document_kind"},
		{"sequence root", "[1, 2]", FragmentDocument, SchemaV2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := LoadDocument("example.yaml", []byte(tc.source), tc.kind, tc.context)
			var diagnostic *Diagnostic
			if doc != nil || !errors.As(err, &diagnostic) || diagnostic.File != "example.yaml" || diagnostic.Field != tc.field || diagnostic.Message == "" {
				t.Fatalf("doc=%+v err=%v", doc, err)
			}
			if tc.field == "schema_version" && diagnostic.Line != 1 {
				t.Fatalf("missing source line: %+v", diagnostic)
			}
		})
	}
}

// TestStrictYAMLSyntax checks every rejected syntax family before domain
// decoding; trailing decoder failures must never masquerade as EOF.
// Contract: governance/governance-schema-v2.md §2.1; v1/Y01 strict loading.
func TestStrictYAMLSyntax(t *testing.T) {
	for _, tc := range []struct{ name, source, message string }{
		{"empty", "", "EOF"},
		{"malformed", "[", "yaml:"},
		{"duplicate", "a: 1\na: 2", "duplicate key \"a\""},
		{"nested duplicate", "a:\n  - b: 1\n    b: 2", "duplicate key \"b\""},
		{"alias", "a: &a [1]\nb: *a", "anchors and aliases"},
		{"complex key", "? [a, b]\n: value", "only scalar mapping keys"},
		{"second document", "a: 1\n---\nb: 2", "multiple YAML documents"},
		{"empty second document", "a: 1\n---\n", "multiple YAML documents"},
		{"malformed trailing document", "a: 1\n---\n[", "invalid trailing YAML document"},
		{"malformed after explicit end", "a: 1\n...\n---\na: [", "invalid trailing YAML document"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := ParseYAML("syntax.yaml", []byte(tc.source))
			if doc != nil || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("doc=%+v err=%v", doc, err)
			}
		})
	}
}

// TestSyntaxIsolation retains legacy standalone root forms and source spelling
// while keeping separate parsing requests detached for concurrent consumers.
// Contract: governance/governance-schema-v2.md §§2,9; existing v1 inspection.
func TestSyntaxIsolation(t *testing.T) {
	source := []byte("# preserve source\n- id: legacy.example\n  description: |\n    first line\n    second line\n")
	doc, err := ParseYAML("legacy.yaml", source)
	if err != nil {
		t.Fatal(err)
	}
	source[0] = '!'
	if doc.Source[0] != '#' || doc.Root.Kind != yaml.SequenceNode {
		t.Fatal("source aliased or legacy root lost")
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			parsed, err := ParseYAML("copy.yaml", doc.Source)
			if err != nil {
				t.Error(err)
				return
			}
			parsed.Root.Content[0].Content[1].Value = "changed"
			parsed.Source[0] = '!'
		}()
	}
	workers.Wait()
	if doc.Source[0] != '#' || doc.Root.Content[0].Content[1].Value != "legacy.example" {
		t.Fatal("documents shared mutable data")
	}
	if _, err := ParseYAML("ended.yaml", []byte("a: 1\n...\n# trailing comment\n")); err != nil {
		t.Fatal(err)
	}
}
