package selection

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/modules"
)

const projectOwner = "project:550e8400-e29b-41d4-a716-446655440000"
const projectManifest = `[project]
name = "selection"
uuid = "550e8400-e29b-41d4-a716-446655440000"
[version]
major = 0
minor = 1
revision = 1
build = 0
format = "[major].[minor].[revision]"
`

// TestSelectorsProductionScope preserves production/test plan boundaries and
// validates aliases against the registered source, not their apparent suffix.
// Rules: rules/tooling/cli.md §12.6; rules/tooling/testing.md §§26,28.
func TestSelectorsProductionScope(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := registry.Select(Request{Modules: []string{"compiler/..."}, Files: []string{"compiler/parser/parser.sec"}, ProductionOnly: true})
	if err != nil || len(scopes) != 2 || len(scopes[0].SelectedSources) != 0 || len(scopes[1].SelectedSources) != 1 || len(scopes[1].ModuleSources) != 3 {
		t.Fatal(scopes, err)
	}
	for _, request := range []Request{
		{Modules: []string{"compiler/parser"}, TestsOnly: true, ProductionOnly: true},
		{Files: []string{"compiler/parser/first_test.sec"}, ProductionOnly: true},
	} {
		if _, err := registry.Select(request); err == nil {
			t.Fatal("accepted incompatible source mode", request)
		}
	}
	if err := os.Symlink(filepath.Join(root, "compiler/parser/first_test.sec"), filepath.Join(root, "test_alias.sec")); err == nil {
		if _, err := registry.Select(Request{Files: []string{"test_alias.sec"}, ProductionOnly: true}); err == nil {
			t.Fatal("alias bypassed production source mode")
		}
	}
}

// sourceFile creates only filesystem membership, not fake executed Sec tests.
// Rules: rules/tooling/cli.md §12.2.3.
func sourceFile(t *testing.T, root, name string) string {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

// fixture supplies explicit canonical module facts, including an organizational
// prefix and a dependency with a colliding path. No directory-to-module scan is
// performed by the resolver under test.
// Rules: rules/tooling/cli.md §§12.2-12.5.
func fixture(t *testing.T) (string, []Module) {
	t.Helper()
	root := t.TempDir()
	manifest := sourceFile(t, root, ".sec/sec.toml")
	if err := os.WriteFile(manifest, []byte(projectManifest), 0600); err != nil {
		t.Fatal(err)
	}
	var entries []Module
	for _, entry := range []struct {
		path    string
		sources []string
	}{
		{"tests/parser", []string{"tests/parser/check_test.sec"}},
		{"compiler/parser", []string{"compiler/parser/parser.sec", "compiler/parser/first_test.sec", "compiler/parser/second_test.sec"}},
		{"compilerOther/extra", []string{"compilerOther/extra/extra_test.sec"}},
		{"compiler/lexer", []string{"compiler/lexer/lexer_test.sec"}},
		{"empty", []string{"empty/production.sec"}},
	} {
		module := Module{Instance: modules.ModuleInstance{Identity: modules.ModuleIdentity{ImportRootIdentity: projectOwner, CanonicalImportPath: entry.path}, CompilationPlanID: "plan-a"}}
		for _, source := range entry.sources {
			module.Sources = append(module.Sources, sourceFile(t, root, source))
		}
		entries = append(entries, module)
	}
	entries = append(entries, Module{Instance: modules.ModuleInstance{Identity: modules.ModuleIdentity{ImportRootIdentity: "std", CanonicalImportPath: "compiler/parser"}, CompilationPlanID: "plan-a"}, Sources: []string{"external_dependency_test.sec"}})
	return root, entries
}

// Rules: rules/tooling/cli.md §§12.2-12.4; rules/tooling/testing.md §§28.3-28.7.
func TestSelectorsUnionCanonicalScope(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Modules: []string{"compiler/...", "compiler/parser"}, Files: []string{"compiler/parser/first_test.sec", "compiler/parser/first_test.sec"}, TestsOnly: true}
	got, err := registry.Select(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Instance.Identity.CanonicalImportPath != "compiler/lexer" || got[1].Instance.Identity.CanonicalImportPath != "compiler/parser" ||
		len(got[0].SelectedSources) != 1 || len(got[1].SelectedSources) != 2 || len(got[1].ModuleSources) != 3 || got[1].Instance.CompilationPlanID != "plan-a" {
		t.Fatal(got)
	}
	// Inputs/results are detached; input order and selector order cannot affect scope.
	entries[1].Sources[0] = "changed"
	got[1].ModuleSources[0] = "changed"
	got[1].SelectedSources[0] = "changed"
	again, err := registry.Select(Request{Modules: []string{"compiler/parser", "compiler/..."}, TestsOnly: true})
	if err != nil || len(again[1].ModuleSources) != 3 || filepath.Base(again[1].SelectedSources[0]) != "first_test.sec" {
		t.Fatal(again, err)
	}
	file, err := registry.Select(Request{Files: []string{"compiler/parser/second_test.sec"}, TestsOnly: true})
	if err != nil || len(file) != 1 || len(file[0].SelectedSources) != 1 || len(file[0].ModuleSources) != 3 {
		t.Fatal(file, err)
	}
	integration, err := registry.Select(Request{Modules: []string{"tests/parser"}, TestsOnly: true})
	if err != nil || len(integration) != 1 || integration[0].Instance.Identity.CanonicalImportPath != "tests/parser" {
		t.Fatal(integration, err)
	}
	empty, err := registry.Select(Request{Modules: []string{"empty"}, TestsOnly: true})
	if err != nil || len(empty) != 1 || len(empty[0].SelectedSources) != 0 {
		t.Fatal(empty, err)
	}
}

// Rules: rules/tooling/cli.md §§12.2.2-12.2.3,12.3.5,12.4.
func TestSelectorsRejectNoncanonicalOrMissingScope(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, selector := range []string{"", ".", "..", "compiler/../compiler/parser", "/compiler/parser", "C:/compiler/parser", "C:parser", `compiler\parser`, "compiler//parser", "compiler/*", "compiler/.../parser", "compiler/parser/", "Compiler/parser", "parser", "compiler"} {
		if result, err := registry.Select(Request{Modules: []string{selector}, TestsOnly: true}); err == nil {
			t.Errorf("module %q: accepted %v", selector, result)
		}
	}
	for _, selector := range []string{"", ".", "../outside_test.sec", "/outside_test.sec", `C:\outside_test.sec`, "C:outside_test.sec", "compiler/./parser/first_test.sec", "compiler/parser/missing_test.sec", "compiler/parser/parser.sec", "compiler/parser/First_test.sec"} {
		if result, err := registry.Select(Request{Files: []string{selector}, TestsOnly: true}); err == nil {
			t.Errorf("file %q: accepted %v", selector, result)
		}
	}
	if _, err := registry.Select(Request{}); err == nil {
		t.Fatal("guessed a default scope")
	}
	// The shared grammar admits production source for check/analyse consumers.
	if result, err := registry.Select(Request{Files: []string{"compiler/parser/parser.sec"}}); err != nil || len(result[0].SelectedSources) != 1 {
		t.Fatal(result, err)
	}
	outside := sourceFile(t, root, "unregistered_test.sec")
	if _, err := registry.Select(Request{Files: []string{filepath.Base(outside)}, TestsOnly: true}); err == nil {
		t.Fatal("filesystem existence substituted for registry membership")
	}
}

// Rules: rules/tooling/cli.md §12.2.3; rules/projects/projects.md §§4,13-15.
func TestSelectorsProjectContainmentAndAliases(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	out := sourceFile(t, t.TempDir(), "outside_test.sec")
	alias := filepath.Join(root, "escape_test.sec")
	if err := os.Symlink(out, alias); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := registry.Select(Request{Files: []string{"escape_test.sec"}, TestsOnly: true}); err == nil {
		t.Fatal("symlink escaped the project")
	}
	inside := filepath.Join(root, "alias_test.sec")
	if err := os.Symlink(entries[1].Sources[1], inside); err != nil {
		t.Fatal(err)
	}
	got, err := registry.Select(Request{Files: []string{"alias_test.sec", "compiler/parser/first_test.sec"}, TestsOnly: true})
	if err != nil || len(got) != 1 || len(got[0].SelectedSources) != 1 || got[0].Instance.Identity.CanonicalImportPath != "compiler/parser" {
		t.Fatal(got, err)
	}
	nested := sourceFile(t, root, "nested/.sec/sec.toml")
	if err := os.WriteFile(nested, []byte(projectManifest), 0600); err != nil {
		t.Fatal(err)
	}
	sourceFile(t, root, "nested/foreign_test.sec")
	if _, err := registry.Select(Request{Files: []string{"nested/foreign_test.sec"}, TestsOnly: true}); err == nil {
		t.Fatal("nested project selected")
	}
	// Module support files are revalidated even when only one test file is selected.
	if err := os.Remove(entries[1].Sources[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, entries[1].Sources[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Select(Request{Files: []string{"compiler/parser/first_test.sec"}, TestsOnly: true}); err == nil {
		t.Fatal("stale support-file ownership accepted")
	}
}

// Rules: rules/tooling/cli.md §§12.2.3,12.5.
func TestSelectorsAreProjectRelativeAndPlanBound(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(root, "compiler", "parser"))
	got, err := registry.Select(Request{Files: []string{"compiler/lexer/lexer_test.sec"}, TestsOnly: true})
	if err != nil || len(got) != 1 || got[0].Instance.Identity.CanonicalImportPath != "compiler/lexer" {
		t.Fatal(got, err)
	}
	if _, err := New(root, "", entries); err == nil {
		t.Fatal("missing plan accepted")
	}
	if _, err := New(root, "plan-b", entries); err == nil {
		t.Fatal("mixed plan accepted")
	}
	if _, err := New(root, "plan-a", append(entries, entries[0])); err == nil {
		t.Fatal("duplicate module accepted")
	}
	for i := range entries {
		entries[i].Instance.CompilationPlanID = "plan-b"
	}
	second, err := New(root, "plan-b", entries)
	if err != nil {
		t.Fatal(err)
	}
	other, err := second.Select(Request{Files: []string{"compiler/lexer/lexer_test.sec"}, TestsOnly: true})
	if err != nil || other[0].Instance.CompilationPlanID != "plan-b" || reflect.DeepEqual(got, other) {
		t.Fatal(other, err)
	}
}

// Rules: rules/tooling/cli.md §§12.3.5,12.5; rules/projects/projects.md §13.
func TestSelectorsRejectChangedProjectIdentity(t *testing.T) {
	root, entries := fixture(t)
	registry, err := New(root, "plan-a", entries)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(projectManifest, "550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440001", 1)
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Select(Request{Modules: []string{"compiler/parser"}, TestsOnly: true}); err == nil {
		t.Fatal("old plan/module ownership reused after project identity changed")
	}
}
