package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

func TestDiagnosticCatalogSchemasContainEveryStructField(t *testing.T) {
	tests := []struct {
		name   string
		typ    reflect.Type
		fields []diagnosticCatalogField
	}{
		{name: "definition", typ: reflect.TypeOf(diagnosticCatalogDefinition{}), fields: diagnosticDefinitionFields},
		{name: "argument definition", typ: reflect.TypeOf(diagnostics.ArgumentDefinition{}), fields: diagnosticArgumentFields},
		{name: "semantic occurrence", typ: reflect.TypeOf(sema.Error{}), fields: semanticOccurrenceFields},
		{name: "parser occurrence", typ: reflect.TypeOf(parser.Diagnostic{}), fields: parserOccurrenceFields},
		{name: "token", typ: reflect.TypeOf(lexer.Token{}), fields: diagnosticTokenFields},
		{name: "emitted occurrence", typ: reflect.TypeOf(emittedOccurrence{}), fields: emittedOccurrenceFields},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if len(test.fields) != test.typ.NumField() {
				t.Fatalf("catalog has %d fields, %s has %d", len(test.fields), test.typ.Name(), test.typ.NumField())
			}
			for index, field := range test.fields {
				if field.Name != test.typ.Field(index).Name {
					t.Fatalf("catalog field %d = %q, want %q", index, field.Name, test.typ.Field(index).Name)
				}
				if field.Type == "" || field.Description == "" {
					t.Fatalf("catalog field %s is missing type or description", field.Name)
				}
			}
		})
	}
}

func TestBuildDiagnosticCatalogContainsEveryRegisteredDefinition(t *testing.T) {
	catalog := buildDiagnosticCatalog()
	definitions := diagnostics.All()
	if len(catalog.Definitions) != len(definitions) {
		t.Fatalf("catalog definitions = %d, registry definitions = %d", len(catalog.Definitions), len(definitions))
	}
	if catalog.Summary.Total != len(definitions) {
		t.Fatalf("catalog total = %d, want %d", catalog.Summary.Total, len(definitions))
	}
	if catalog.Coverage.Complete {
		t.Fatal("catalog must report the current raw-diagnostic migration gap")
	}

	for index, definition := range definitions {
		entry := catalog.Definitions[index]
		if entry.ID != definition.ID ||
			entry.Name != definition.Name ||
			entry.Family != definition.Family ||
			entry.Namespace != definition.Namespace || entry.Category != definition.Category ||
			entry.ShortMessageKey != definition.ShortMessageKey || entry.ExplanationKey != definition.ExplanationKey ||
			!reflect.DeepEqual(entry.Arguments, definition.Arguments) || !reflect.DeepEqual(entry.RelatedIDs, definition.RelatedIDs) ||
			entry.DefaultSeverity != definition.DefaultSeverity ||
			entry.Mandatory != definition.Mandatory ||
			entry.Retired != definition.Retired {
			t.Fatalf("catalog entry %d does not preserve every definition field: %#v != %#v", index, entry, definition)
		}
	}

	if got := catalog.Summary.Errors + catalog.Summary.Warnings + catalog.Summary.Information; got != catalog.Summary.Total {
		t.Fatalf("severity counts sum to %d, want %d", got, catalog.Summary.Total)
	}
	if catalog.Summary.Active+catalog.Summary.Retired != catalog.Summary.Total {
		t.Fatalf("status counts do not cover every definition: active=%d retired=%d total=%d", catalog.Summary.Active, catalog.Summary.Retired, catalog.Summary.Total)
	}
	// S1020 and the associated-static advisory, S1152 retired by MD-029 and
	// S1069 retired by MD-131, and the implicit-discard advisory retired by the
	// owner on 2026-12-10.
	if catalog.Summary.Retired != 5 {
		t.Fatalf("retired definitions = %d, want 5", catalog.Summary.Retired)
	}
}

func TestDiagnosticCatalogTextAndJSONOutput(t *testing.T) {
	var textOutput bytes.Buffer
	if err := runDiagnosticCatalogCommand(nil, &textOutput); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"DEFINITION FIELDS",
		"SEMANTIC OCCURRENCE FIELDS",
		"PARSER OCCURRENCE FIELDS",
		"TOKEN FIELDS",
		"DIAGNOSTIC DEFINITIONS",
		"DEFAULT_SEVERITY",
		"RETIRED",
		diagnostics.ParserSyntaxError,
		diagnostics.OperatorInvalidMembership,
		diagnostics.OperatorInvalidConcatOperand,
		diagnostics.RedundantAssociatedStatic,
		diagnostics.LargeValueParameter,
	} {
		if !strings.Contains(textOutput.String(), required) {
			t.Fatalf("text catalog is missing %q", required)
		}
	}

	var jsonOutput bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{"--json"}, &jsonOutput); err != nil {
		t.Fatal(err)
	}
	var decoded diagnosticCatalog
	if err := json.Unmarshal(jsonOutput.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid catalog JSON: %v", err)
	}
	if !reflect.DeepEqual(decoded, buildDiagnosticCatalog()) {
		t.Fatal("JSON catalog does not preserve the complete catalog")
	}
}

func TestDiagnosticCatalogRejectsUnknownArguments(t *testing.T) {
	if err := runDiagnosticCatalogCommand([]string{"--yaml"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "unknown argument") {
		t.Fatalf("unknown diagnostics argument error = %v", err)
	}
}

// Detail lookup must expose the same registry-owned identity fields as the
// complete catalog without introducing a second diagnostic data source.
//
// Rules:
//   - rules/tooling/diagnostics.md — §13 "Canonical diagnostic commands"
//   - rules/compiler/compiler_testing.md — §11(5)–(8)
func TestDiagnosticCatalogDetailMatchesRegisteredDefinition(t *testing.T) {
	definition, ok := diagnostics.Lookup(diagnostics.UnreachableStatement)
	if !ok {
		t.Fatal("S3001 is not registered")
	}

	var output bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{definition.ID}, &output); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	// The definition fields form the first block; extended explanation
	// sections (§ 13(6)) follow after a blank line.
	header, _, _ := strings.Cut(output.String(), "\n\n")
	for _, line := range strings.Split(strings.TrimSpace(header), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("invalid detail line %q", line)
		}
		got[fields[0]] = fields[1]
	}
	want := map[string]string{
		"DIAGNOSTIC":       definition.ID,
		"NAME":             definition.Name,
		"FAMILY":           definition.Family,
		"CLASS":            string(diagnostics.Classify(definition.ID)),
		"DEFAULT_SEVERITY": string(definition.DefaultSeverity),
		"MANDATORY":        "true",
		"CONFIGURABLE":     "false",
		"STATUS":           "active",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("detail fields = %#v, want %#v", got, want)
	}
}

func TestDiagnosticCatalogDetailRejectsUnknownIDAndExtraArguments(t *testing.T) {
	if err := runDiagnosticCatalogCommand([]string{"S9999"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "unknown diagnostic ID") {
		t.Fatalf("unknown ID error = %v", err)
	}
	if err := runDiagnosticCatalogCommand([]string{diagnostics.UnreachableStatement, "--json"}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected mixed detail and JSON arguments to fail")
	}
}

// `sec diagnostics S3001` renders the registry-owned extended sections and
// the JSON catalog carries the same explanation; a diagnostic without one
// keeps the plain detail and omits the JSON field.
// Rules: rules/tooling/diagnostics.md — §13(4)–(6).
func TestDiagnosticCatalogDetailIncludesExtendedExplanation(t *testing.T) {
	var out bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{diagnostics.UnreachableStatement}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DESCRIPTION\n", "EXPLANATION\n", "COMMON CAUSES\n", "VALID ALTERNATIVES\n", "EXAMPLE\n", "let x := 2   // S3001", "RELATED\nS3002, S3003, S1045, A2008", "SINCE\nSec 0.1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("S3001 detail lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := runDiagnosticCatalogCommand([]string{"--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var catalog diagnosticCatalog
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	for _, definition := range catalog.Definitions {
		_, explained := diagnostics.Explain(definition.ID)
		if explained != (definition.Explanation != nil) {
			t.Errorf("%s: JSON explanation presence %v, registry %v", definition.ID, definition.Explanation != nil, explained)
		}
		if !explained {
			// Check optional rendering without freezing any real ID as forever
			// undocumented. Completing another family must not invalidate this test.
			var detail bytes.Buffer
			if err := runDiagnosticCatalogCommand([]string{definition.ID}, &detail); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(detail.String(), "DESCRIPTION") {
				t.Errorf("%s: unexplained diagnostic rendered extended sections", definition.ID)
			}
		}
		if definition.ID == diagnostics.UnreachableStatement && (definition.Explanation == nil || len(definition.Explanation.Causes) == 0) {
			t.Errorf("S3001 JSON explanation incomplete: %+v", definition.Explanation)
		}
	}
}

// Catalog JSON/detail/text project v2 metadata from the registry rather than
// rebuilding namespace, message keys or argument schemas in CLI tooling.
// Rules: rules/tooling/diagnostics.md — §§7,13-14.
func TestDiagnosticDefinitionV2Export(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {diagnostics.InferredDecimalScale}, {}} {
		var output bytes.Buffer
		if err := runDiagnosticCatalogCommand(args, &output); err != nil {
			t.Fatal(err)
		}
		text := output.String()
		if len(args) > 0 && args[0] == "--json" {
			var catalog diagnosticCatalog
			if err := json.Unmarshal(output.Bytes(), &catalog); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, d := range catalog.Definitions {
				if d.ID == diagnostics.InferredDecimalScale {
					found = true
					if d.Namespace != diagnostics.NamespaceAdvisory || len(d.Arguments) != 6 || d.Arguments[3].Name != "selected_scale" || d.Arguments[3].Kind != diagnostics.ArgumentInteger || d.ShortMessageKey != "types.inferred-decimal-scale.message" {
						t.Fatal(d)
					}
				}
			}
			if !found || catalog.Coverage.Complete {
				t.Fatal("lost definition or overclaimed migration")
			}
		} else {
			for _, want := range []string{"NAMESPACE", "selected_scale", "Integer", "types.inferred-decimal-scale.message"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %s", want)
				}
			}
		}
	}
	definition, _ := diagnostics.Lookup(diagnostics.InferredDecimalScale)
	if newOccurrence(definition.ID, definition.DefaultSeverity, "sema", "test").Message.Key != definition.ShortMessageKey {
		t.Fatal("emitted key differs from catalog")
	}
}

// Configuration diagnostics keep their C identity through the canonical
// catalog: `sec diagnostics --json` exports them with namespace C and their
// symbolic names, and `sec diagnostics C1002` renders the definition detail.
// Rules: rules/tooling/diagnostics.md — §§ 5(14), 13, 33(1).
func TestDiagnosticCatalogConfigurationNamespace(t *testing.T) {
	var out bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{"--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Definitions []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
			Mandatory bool   `json:"mandatory"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, definition := range catalog.Definitions {
		if strings.HasPrefix(definition.ID, "C") {
			if definition.Namespace != "C" || !definition.Mandatory {
				t.Fatalf("configuration definition exported as %+v", definition)
			}
			found[definition.ID] = definition.Name
		}
	}
	for id, name := range map[string]string{
		diagnostics.ConfigurationStackUnknownKey:         "configuration.stack.unknown-key",
		diagnostics.ConfigurationStackInvalidByteCount:   "configuration.stack.invalid-byte-count",
		diagnostics.ConfigurationStackInvalidMeasurement: "configuration.stack.invalid-measurement",
		diagnostics.ConfigurationStackInvalidTable:       "configuration.stack.invalid-table",
	} {
		if found[id] != name {
			t.Errorf("catalog %s = %q, want %q", id, found[id], name)
		}
	}
	out.Reset()
	if err := runDiagnosticCatalogCommand([]string{diagnostics.ConfigurationStackInvalidByteCount}, &out); err != nil {
		t.Fatal(err)
	}
	namespaced := false
	for _, line := range strings.Split(out.String(), "\n") {
		fields := strings.Fields(line)
		namespaced = namespaced || len(fields) == 2 && fields[0] == "NAMESPACE" && fields[1] == "C"
	}
	if !namespaced {
		t.Fatalf("detail does not show namespace C:\n%s", out.String())
	}
}

// TestDiagnosticCatalogCompleteExplanationFamilies checks real CLI renderers for
// every entry in the completed families, including historical IDs. JSON
// and human detail are projections of the same detached canonical documentation.
// Rules: rules/tooling/diagnostics.md §§12(7),13(4)–(6),17.
func TestDiagnosticCatalogCompleteExplanationFamilies(t *testing.T) {
	families := map[string]bool{}
	for _, family := range strings.Fields("control-flow flow-control for errors error-handling panic suspicious performance types units literal operators bounds compile-time temporal collections ffi unsafe asm linking backend pipeline compiler-capability compiler-resource testing ownership borrowing escape destruction cleanup variables initialization stack arena allocation names modules projects declarations struct union interfaces members properties functions calls generics static attribute lexer parser concurrency task atomic blocking thread thread-local") {
		families[family] = true
	}
	var out bytes.Buffer
	if err := runDiagnosticCatalogCommand([]string{"--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var catalog diagnosticCatalog
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range catalog.Definitions {
		if !families[entry.Family] {
			continue
		}
		count++
		expected, ok := diagnostics.Explain(entry.ID)
		if !ok || entry.Explanation == nil || !reflect.DeepEqual(expected, *entry.Explanation) {
			t.Fatalf("%s JSON documentation differs from canonical registry", entry.ID)
		}
		out.Reset()
		if err := runDiagnosticCatalogCommand([]string{entry.ID}, &out); err != nil {
			t.Fatal(err)
		}
		for _, section := range []string{"DESCRIPTION\n", "EXPLANATION\n", "COMMON CAUSES\n", "VALID ALTERNATIVES\n", "EXAMPLE\n", "RELATED\n", "SINCE\n"} {
			if !strings.Contains(out.String(), section) {
				t.Errorf("%s detail lacks %q", entry.ID, section)
			}
		}
		if !strings.Contains(out.String(), expected.Description) {
			t.Errorf("%s detail lost authored description", entry.ID)
		}
		// Human detail indents multiline source examples; JSON above verifies
		// the complete original bytes, while each displayed line must remain.
		for _, line := range strings.Split(expected.Example, "\n") {
			if text := strings.TrimSpace(line); text != "" && !strings.Contains(out.String(), text) {
				t.Errorf("%s detail lost example line %q", entry.ID, line)
			}
		}
	}
	if count == 0 {
		t.Fatal("family conformance selected no entries")
	}
	t.Logf("verified detail and JSON explanations for %d registered IDs", count)
}
