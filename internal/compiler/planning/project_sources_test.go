package planning

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/project/selection"
)

// sourceRegistryFixture copies the shared selector fixture into its governing
// project and supplies a source-free project discovery request, not a fake file.
// Rules: rules/tooling/cli.md §12; rules/projects/projects.md §4.
func sourceRegistryFixture(t *testing.T) (Request, string) {
	t.Helper()
	const fixture = "../../../testdata/projects/test_selectors"
	files := map[string]string{}
	if err := filepath.WalkDir(fixture, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(fixture, path)
		if err != nil {
			return err
		}
		if relative == "manifest.toml" {
			relative = filepath.Join(".sec", "sec.toml")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[relative] = string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root := writeProject(t, files)
	return Request{Platform: linux, Manifest: files[filepath.Join(".sec", "sec.toml")], ManifestPath: filepath.Join(root, ".sec", "sec.toml")}, root
}

// Rules: rules/tooling/cli.md §§12.2-12.5; rules/projects/modules.md §§2,3,7-9.
func TestProjectSourceRegistryOwnsCanonicalScope(t *testing.T) {
	request, root := sourceRegistryFixture(t)
	registry, err := request.ProjectSourceRegistry()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := registry.Select(selection.Request{Modules: []string{"calc/...", "tests/calc"}, TestsOnly: true})
	if err != nil || len(scopes) != 3 {
		t.Fatal(scopes, err)
	}
	count := 0
	for _, scope := range scopes {
		if scope.Instance.CompilationPlanID == "" || !strings.HasPrefix(scope.Instance.Identity.ImportRootIdentity, "project:") {
			t.Fatal(scope)
		}
		count += len(scope.SelectedSources)
		for _, source := range scope.SelectedSources {
			if filepath.Base(source) == "windows_test.sec" {
				t.Fatal("ignored target selection", scope)
			}
		}
	}
	if count != 4 {
		t.Fatal(scopes)
	}
	// Unknown platform and stale/absent snapshots never get host defaults.
	invalid := request
	invalid.Platform.OS = "no-such-platform"
	if _, err := invalid.ProjectSourceRegistry(); err == nil {
		t.Fatal("unknown platform accepted")
	}
	invalid = request
	invalid.Manifest += "\n# changed\n"
	if _, err := invalid.ProjectSourceRegistry(); err == nil {
		t.Fatal("stale snapshot accepted")
	}
	if _, err := (Request{Platform: linux}).ProjectSourceRegistry(); err == nil {
		t.Fatal("standalone guessed as project")
	}
	if request.BuildInfo() != nil {
		t.Fatal("invented source-specific BuildInfo for discovery")
	}
	if root != request.Root() {
		t.Fatal(root, request.Root())
	}
}

// Rules: rules/tooling/cli.md §§12.2.3,12.3.5; rules/projects/projects.md §§4,13-15.
func TestProjectSourceRegistryExcludesReservedAndForeignSources(t *testing.T) {
	request, root := sourceRegistryFixture(t)
	for _, name := range []string{"bin/output_test.sec", ".hidden/private_test.sec", "nested/foreign_test.sec", "cmd/direct_test.sec"} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "nested", ".sec"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", ".sec", "sec.toml"), []byte(request.Manifest), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside_test.sec")
	if err := os.WriteFile(outside, nil, 0600); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(outside, filepath.Join(root, "escape_test.sec")) == nil
	registry, err := request.ProjectSourceRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bin/output_test.sec", ".hidden/private_test.sec", "nested/foreign_test.sec", "cmd/direct_test.sec"} {
		if _, err := registry.Select(selection.Request{Files: []string{name}, TestsOnly: true}); err == nil {
			t.Fatal("selected foreign/reserved source", name)
		}
	}
	if linked {
		if _, err := registry.Select(selection.Request{Files: []string{"escape_test.sec"}, TestsOnly: true}); err == nil {
			t.Fatal("selected external alias")
		}
	}
}
