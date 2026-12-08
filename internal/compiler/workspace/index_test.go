package workspace_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/compiler/workspace"
)

func fixture(t *testing.T, name string) (string, string) {
	t.Helper()
	path := filepath.Join("../../../testdata", name)
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(source)
}

// A non-editor compiler consumer gets typed declaration facts without importing
// the server, its protocol, source resolver or editor visibility context.
func TestDeclarationIndexCompilerConsumer(t *testing.T) {
	path, source := fixture(t, "lsp/workspace_symbols/declarations.sec")
	var index workspace.DeclarationIndex
	summary := index.Summarize(path, source)
	if summary.Module != "symbols" || len(summary.Entries) != 7 {
		t.Fatalf("summary: %+v", summary)
	}
	var names []string
	for _, entry := range summary.Entries {
		names = append(names, entry.Name+"@"+entry.Container)
		if entry.Selection.File != path || entry.Selection.Line < 1 {
			t.Fatal(entry)
		}
		if strings.HasPrefix(entry.Name, "__") && entry.Visibility != "__" {
			t.Fatal(entry)
		}
		if entry.Name == "Select" && entry.Container == "Holder" && entry.Kind != workspace.Method {
			t.Fatal(entry)
		}
	}
	want := []string{"Select@symbols", "Select@symbols", "_Internal@symbols", "__Private@symbols", "Holder@symbols", "value@Holder", "Select@Holder"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("entries %v, want %v", names, want)
	}
	if summary.Entries[0].Selection == summary.Entries[1].Selection {
		t.Fatal("overloads merged")
	}
	if summary.Outline[len(summary.Outline)-1].ImplTarget != "Holder" {
		t.Fatal("impl containment lost")
	}
	// Same text in another source has distinct source provenance.
	other := index.Summarize("other.sec", source)
	if other.Entries[0].Selection.File != "other.sec" {
		t.Fatal("source identity leaked across files")
	}
}

func TestDeclarationIndexDetachedConcurrentSnapshots(t *testing.T) {
	path, source := fixture(t, "lsp/workspace_symbols/declarations.sec")
	var index workspace.DeclarationIndex
	want := index.Summarize(path, source)
	mutate := func(summary workspace.Summary) {
		summary.Entries[0].Name = "changed"
		summary.Outline[0].Name = "changed"
		summary.Outline[0].RangeTokens[0].Line = -1
		last := len(summary.Outline) - 1
		summary.Outline[last].Children[0].Name = "changed"
		summary.Outline[last].Children[0].RangeTokens[0].File = "changed"
	}
	mutate(index.Summarize(path, source))
	detached, ok := index.Lookup(path)
	if !ok {
		t.Fatal("summary absent")
	}
	mutate(detached)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				got := index.Summarize(path, source)
				if !reflect.DeepEqual(got, want) {
					t.Error("mutated cached compiler facts")
				}
				mutate(got)
			}
		}()
	}
	wg.Wait()
	got, _ := index.Lookup(path)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("lookup escaped mutable cache storage")
	}
	// Replacing a source invalidates exact entry identities; stale invalidation
	// must not delete its newer replacement.
	changed := strings.ReplaceAll(source, "Select", "Choose")
	newer := index.Summarize(path, changed)
	if newer.Fingerprint == want.Fingerprint || newer.Entries[0].Name != "Choose" {
		t.Fatal(newer)
	}
	index.Forget(path, want.Fingerprint)
	if got, ok := index.Lookup(path); !ok || !reflect.DeepEqual(got, newer) {
		t.Fatal("stale eviction removed newer facts")
	}
	index.Forget(path, newer.Fingerprint)
	if _, ok := index.Lookup(path); ok {
		t.Fatal("source not removed")
	}
}

func TestDeclarationIndexExtensionVisibilityAndEnumBounds(t *testing.T) {
	var index workspace.DeclarationIndex
	path, source := fixture(t, "tooling/workspace_impl_extensions/hidden.sec")
	summary := index.Summarize(path, source)
	found := map[string]string{}
	for _, entry := range summary.Entries {
		if strings.HasPrefix(entry.Name, "impl extends ") {
			found[entry.Name] = entry.Visibility
		}
	}
	for _, prefix := range []string{"_", "__"} {
		seen := false
		for _, visibility := range found {
			seen = seen || visibility == prefix
		}
		if !seen {
			t.Fatalf("missing %q header visibility: %v", prefix, found)
		}
	}
	path, source = fixture(t, "tooling/string_enum_surfaces/valid.sec")
	summary = index.Summarize(path, source)
	for _, declaration := range summary.Outline {
		if declaration.Name != "Status" {
			continue
		}
		if declaration.Kind != workspace.Enum || len(declaration.Children) != 4 {
			t.Fatal(declaration)
		}
		last := declaration.RangeTokens[len(declaration.RangeTokens)-1]
		if last.Lexeme != "}" {
			t.Fatalf("closing boundary lost: %+v", last)
		}
		for _, child := range declaration.Children {
			if child.Name == "Active" {
				end := child.RangeTokens[len(child.RangeTokens)-1]
				if !strings.Contains(end.Lexeme, "å🙂") {
					t.Fatalf("initializer boundary lost: %+v", end)
				}
			}
		}
		return
	}
	t.Fatal("enum missing")
}

// Static and instance categories survive the extraction independently of body
// type checking; workspace inventory must also work on imperfect editor input.
func TestDeclarationIndexStaticOutlineAndRecovery(t *testing.T) {
	var index workspace.DeclarationIndex
	path, source := fixture(t, "lsp/static_members/valid.sec")
	summary := index.Summarize(path, source)
	details := map[string]string{}
	for _, declaration := range summary.Outline {
		if declaration.ImplTarget != "Counter" {
			continue
		}
		for _, member := range declaration.Children {
			details[member.Name] = member.Detail
		}
	}
	for name, want := range map[string]string{"Limit": "static let int", "Total": "static let mut int", "Global": "static property int", "Create": "static fn int", "Read": "fn int"} {
		if details[name] != want {
			t.Errorf("%s detail %q, want %q", name, details[name], want)
		}
	}
	path, source = fixture(t, "parser/declaration_drop_audit_invalid.sec")
	summary = index.Summarize(path, source)
	var names []string
	for _, declaration := range summary.Outline {
		names = append(names, declaration.Name)
	}
	if !reflect.DeepEqual(names, []string{"Requirements", "impl MissingType", "Next"}) {
		t.Fatalf("recovery lost siblings: %v", names)
	}
}
