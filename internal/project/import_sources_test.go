package project

import (
	"os"
	"path/filepath"
	"testing"

	platformtarget "sec/internal/platform/target"
)

func writeSources(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// One resolver serves the commands and the editor: compiler-owned roots first,
// then the project of the source, then its directory.
// Rules: rules/projects/projects.md — § 16; rules/projects/modules.md — §§ 8–9.
func TestImportSourcesOrdersRoots(t *testing.T) {
	root := t.TempDir()
	writeSources(t, root, "sec/stdlib/io/io.sec", "sec/platform/linux/file.sec",
		"app/.sec/sec.toml", "app/io/local.sec", "app/lexer/a.sec", "app/lexer/b.sec", "app/lexer/a_test.sec", "app/cmd/main.sec", "app/cmd/near/near.sec")
	source := filepath.Join(root, "app", "cmd", "main.sec")
	for _, test := range []struct {
		path  string
		owned bool
		files []string
	}{
		{"io", true, []string{"sec/stdlib/io/io.sec"}},
		{"std/io", true, []string{"sec/stdlib/io/io.sec"}},
		{"platform/linux", true, []string{"sec/platform/linux/file.sec"}},
		{"platform/lexer", true, nil},
		{"lexer", false, []string{"app/lexer/a.sec", "app/lexer/b.sec"}},
		{"near", false, []string{"app/cmd/near/near.sec"}},
		{"absent", false, nil},
	} {
		files, owned := ImportSources(test.path, source)
		if owned != test.owned || len(files) != len(test.files) {
			t.Fatalf("%s = %v, %t", test.path, files, owned)
		}
		for index, file := range test.files {
			if files[index] != filepath.Join(root, filepath.FromSlash(file)) {
				t.Errorf("%s = %v", test.path, files)
			}
		}
	}
	if got := RootOf(source); got != filepath.Join(root, "app") {
		t.Errorf("project root = %s", got)
	}
	if got := RootOf(filepath.Join(root, "sec", "stdlib", "io", "io.sec")); got != filepath.Join(root, "sec", "stdlib", "io") {
		t.Errorf("root without a project = %s", got)
	}
}

// Only the compiler's platform tree is routed by directory, and only by names
// of the target registry. A project directory of the same name selects nothing.
// Rules: rules/platform/platform_model.md — §§ 3.3, 22.
func TestPlatformSourceMatchesOnlyTheCompilersTree(t *testing.T) {
	root := t.TempDir()
	writeSources(t, root, "sec/platform/linux/file.sec", "app/.sec/sec.toml", "app/platform/windows/file.sec")
	resolver := NewSourceModuleResolver(root, "")
	linux := platformtarget.Target{OS: "linux", Arch: "amd64"}
	for file, want := range map[string]bool{
		"sec/platform/linux/file.sec":         true,
		"sec/platform/linux/amd64/raw.sec":    true,
		"sec/platform/linux/arm64/raw.sec":    false,
		"sec/platform/linux/shared/raw.sec":   true,
		"sec/platform/windows/file.sec":       false,
		"sec/platform/common/file.sec":        true,
		"sec/stdlib/platform/windows/f.sec":   true,
		"app/platform/windows/file.sec":       true,
		"app/platform/linux/arm64/driver.sec": true,
	} {
		if got := resolver.PlatformSourceMatches(filepath.Join(root, filepath.FromSlash(file)), linux); got != want {
			t.Errorf("%s = %t, want %t", file, got, want)
		}
	}
}
