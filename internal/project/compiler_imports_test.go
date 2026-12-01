package project

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Root selection must precede project fallback and remain independent of cwd
// and physical installation location. Missing reserved roots stay owned.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §§8–9.
func TestCompilerImportRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "installation")
	files := []string{"sec/stdlib/net/http/z.sec", "sec/stdlib/net/http/a.sec",
		"sec/stdlib/net/http/hidden_test.sec", "sec/stdlib/single.sec",
		"sec/platform/linux/amd64/raw.sec", "sec/platform/linux/amd64/hidden_test.sec",
		"work/net/http/fake.sec", "work/platform/missing/fake.sec"}
	for _, name := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	// A directory with a source-looking suffix is not a source file.
	if err := os.MkdirAll(filepath.Join(root, "sec/stdlib/net/http/directory.sec"), 0755); err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		resolver := NewSourceModuleResolver(root, filepath.Join(root, "work"))
		for _, tc := range []struct {
			path  string
			owned bool
			names []string
		}{
			{"net/http", true, []string{"sec/stdlib/net/http/a.sec", "sec/stdlib/net/http/z.sec"}},
			{"std/net/http", true, []string{"sec/stdlib/net/http/a.sec", "sec/stdlib/net/http/z.sec"}},
			{"single", true, []string{"sec/stdlib/single.sec"}},
			{"platform/linux/amd64", true, []string{"sec/platform/linux/amd64/raw.sec"}},
			{"platform/linux/amd64/raw", true, []string{"sec/platform/linux/amd64/raw.sec"}},
			{"platform/missing", true, nil},
			{"platform", true, nil},
			{"std/missing", true, nil},
			{"ordinary/module", false, nil},
			{"../escape", true, nil},
		} {
			paths, owned := resolver.CompilerImportSources(tc.path)
			var want []string
			for _, name := range tc.names {
				want = append(want, filepath.Join(root, filepath.FromSlash(name)))
			}
			if owned != tc.owned || !reflect.DeepEqual(paths, want) {
				t.Fatalf("%s: %v %v, want %v %v", tc.path, paths, owned, want, tc.owned)
			}
			for _, path := range paths {
				identity, ok := resolver.ModuleIdentity(path)
				if !ok || (identity.ImportRootIdentity != StdlibImportRoot && identity.ImportRootIdentity != PlatformImportRoot) {
					t.Fatalf("compiler source lost root identity: %v %v", identity, ok)
				}
			}
		}
		if pass == 0 {
			moved := filepath.Join(t.TempDir(), "moved-installation")
			if err := os.Rename(root, moved); err != nil {
				t.Fatal(err)
			}
			root = moved
		}
	}
	for _, path := range []string{"platform/missing", "std/missing", "ordinary/module"} {
		paths, owned := NewSourceModuleResolver("", "").CompilerImportSources(path)
		if len(paths) != 0 || owned != (path != "ordinary/module") {
			t.Fatal(path, paths, owned)
		}
	}
}

// CLI/LSP installation discovery must agree for library-only and platform-only
// installations and use the explicit hint order rather than cwd-relative paths.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §8.
func TestDiscoverCompilerSourceRoot(t *testing.T) {
	for _, name := range []string{"stdlib", "platform"} {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "sec", name), 0755); err != nil {
			t.Fatal(err)
		}
		if got := DiscoverCompilerSourceRoot([]string{filepath.Join(root, "app/nested"), "."}); got != root {
			t.Fatalf("%s: %s, want %s", name, got, root)
		}
	}
}
