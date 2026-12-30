package diagnostics

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestExtendedExplanationFamilyCoverage closes whole governance families, including
// their registered retired identities. New IDs in a completed family must acquire
// real documentation rather than silently reverting to an empty detail page.
// Rules: rules/tooling/diagnostics.md §§12(7),13(6),17.
func TestExtendedExplanationFamilyCoverage(t *testing.T) {
	groups := map[string][]string{
		"control-flow-errors": {"data-flow", "control-flow", "flow-control", "for", "errors", "error-handling", "panic", "suspicious", "performance"},
		"types-values":        {"types", "units", "literal", "operators", "bounds", "compile-time", "temporal", "collections"},
		"platform-toolchain":  {"ffi", "unsafe", "asm", "linking", "backend", "pipeline", "embedded-mlir", "compiler-capability", "compiler-resource", "testing"},
		"ownership-memory":    {"ownership", "borrowing", "escape", "destruction", "cleanup", "variables", "initialization", "stack", "arena", "allocation"},
		"declarations-names":  {"names", "modules", "projects", "declarations", "struct", "union", "interfaces", "members", "properties", "functions", "calls", "generics", "static", "attribute", "lambdas"},
		"lexer-parser":        {"lexer", "parser"},
		"concurrency":         {"concurrency", "task", "atomic", "blocking", "thread", "thread-local"},
	}
	references := regexp.MustCompile(`rules/[A-Za-z0-9_./-]+\.md`)
	for group, families := range groups {
		t.Run(group, func(t *testing.T) {
			count := 0
			for _, definition := range All() {
				if !slices.Contains(families, definition.Family) {
					continue
				}
				count++
				entry, ok := Explain(definition.ID)
				if !ok {
					t.Errorf("%s (%s) lacks its required explanation", definition.ID, definition.Name)
					continue
				}
				for field, value := range map[string]string{"description": entry.Description, "details": entry.Details, "example": entry.Example, "since": entry.Since} {
					if strings.TrimSpace(value) == "" {
						t.Errorf("%s lacks %s", definition.ID, field)
					}
				}
				if len(entry.Causes) == 0 || len(entry.Alternatives) == 0 || len(entry.Related) == 0 {
					t.Errorf("%s lacks causes, alternatives or related IDs", definition.ID)
				}
				for _, items := range [][]string{entry.Causes, entry.Alternatives, entry.Related} {
					seen := map[string]bool{}
					for _, item := range items {
						if strings.TrimSpace(item) == "" || seen[item] {
							t.Errorf("%s has empty/duplicate documentation item", definition.ID)
						}
						seen[item] = true
					}
				}
				if definition.Retired && !strings.Contains(strings.ToLower(entry.Description), "retired") {
					t.Errorf("%s hides its retired status", definition.ID)
				}
				paths := references.FindAllString(entry.Details, -1)
				if len(paths) == 0 {
					t.Errorf("%s lacks rulebook traceability", definition.ID)
				}
				for _, path := range paths {
					if _, err := os.Stat(filepath.Join("../..", path)); err != nil {
						t.Errorf("%s references missing rulebook %s", definition.ID, path)
					}
				}
			}
			if count == 0 {
				t.Fatal("coverage selected no registered definitions")
			}
			t.Logf("%s: %d complete registered explanations", group, count)
		})
	}
}

// TestExtendedExplanationSnapshots protects every mutable documentation slice,
// including entries loaded from embedded family catalogs and retired ID detail.
// Rules: rules/tooling/diagnostics.md §§7,13.
func TestExtendedExplanationSnapshots(t *testing.T) {
	ids := ExplainedIDs()
	if !slices.IsSorted(ids) {
		t.Fatal("non-deterministic explained ID order")
	}
	for _, id := range ids {
		original, ok := Explain(id)
		if !ok {
			t.Fatal(id)
		}
		snapshot, _ := Explain(id)
		for _, items := range [][]string{snapshot.Causes, snapshot.Alternatives, snapshot.Related} {
			if len(items) > 0 {
				items[0] = "mutated"
			}
		}
		again, _ := Explain(id)
		if !reflect.DeepEqual(original, again) {
			t.Fatal("shared explanation slices", id)
		}
	}
	if _, ok := Explain("S999999"); ok {
		t.Fatal("unknown ID acquired a fabricated explanation")
	}
}

// TestExtendedExplanationCatalogReadConcurrency exercises registry snapshots and
// explanation lookup together so the lazy catalog cannot recurse through Lookup.
// Rules: rules/tooling/diagnostics.md §§12–13,17.
func TestExtendedExplanationCatalogReadConcurrency(t *testing.T) {
	var workers sync.WaitGroup
	for n := 0; n < 8; n++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for _, d := range All() {
				if _, ok := Lookup(d.ID); !ok {
					t.Error("registered ID disappeared", d.ID)
				}
				_, _ = Explain(d.ID)
			}
		}()
	}
	workers.Wait()
}

// TestEmbeddedExplanationAdmission rejects duplicate IDs and unknown fields. The
// shipped assets are also independently decoded to exercise exact JSON field tags.
// Rules: rules/tooling/diagnostics.md §§12(7),13(6).
func TestEmbeddedExplanationAdmission(t *testing.T) {
	for _, input := range []string{`null`, `[]`, `{"S1":{},"S1":{}}`, `{"S1":{"unknown":true}}`, `{} {}`, `{"S1":`} {
		if _, err := decodeExplanationEntries([]byte(input)); err == nil {
			t.Fatal("invalid explanation data admitted", input)
		}
	}
	files, err := explanationFiles.ReadDir("explanationdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := explanationFiles.ReadFile("explanationdata/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
			t.Fatal(file.Name(), err)
		}
	}
}

// TestExplanationColdStartProcessFixture enters through All on a fresh process:
// definition snapshots request explanation keys before any catalog warm-up.
// Rules: rules/tooling/diagnostics.md §§7,13.
func TestExplanationColdStartProcessFixture(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "explanation-cold-start" {
		return
	}
	for _, definition := range All() {
		if _, ok := Explain(definition.ID); ok && definition.ExplanationKey == "" {
			os.Exit(2)
		}
	}
}

// TestExplanationColdStartDoesNotReenterLookup bounds cold-start initialization
// so a registry/documentation dependency cycle cannot hang a diagnostic command.
// Rules: rules/tooling/diagnostics.md §§7,13.
func TestExplanationColdStartDoesNotReenterLookup(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, executable, "-test.run=^TestExplanationColdStartProcessFixture$", "--", "explanation-cold-start").CombinedOutput()
	if err != nil || ctx.Err() != nil {
		t.Fatalf("cold diagnostic lookup did not complete: %v (%s)", err, output)
	}
}
