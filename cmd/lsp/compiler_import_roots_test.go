package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// Both frontends must select compiler-owned modules ahead of project modules
// and report missing reserved modules without fabricated filenames or fallback.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §§8–9.
func TestCompilerImportRootSelection(t *testing.T) {
	root := t.TempDir()
	files := []string{"sec/stdlib/net/http/http.sec", "sec/platform/linux/amd64/raw.sec",
		"sec/platform/linux/amd64/hidden_test.sec", "net/http/http.sec", "platform/missing/fake.sec",
		"platform/platform.sec", "ordinary/module.sec", ".sec/sec.toml", "app/main.sec"}
	for _, name := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "app/main.sec")
	for _, tc := range []struct{ path, want string }{
		{"net/http", "sec/stdlib/net/http/http.sec"},
		{"platform/linux/amd64", "sec/platform/linux/amd64/raw.sec"},
		{"platform/linux/amd64/raw", "sec/platform/linux/amd64/raw.sec"},
		{"platform/missing", ""}, {"platform", ""}, {"std/missing", ""},
		{"ordinary/module", "ordinary/module.sec"}, {"../outside", ""},
	} {
		paths := sourceIncludePaths(tc.path, source)
		ok := len(paths) != 0
		if tc.want == "" {
			if ok || len(paths) != 0 {
				t.Fatalf("%s fell through or fabricated a source: %v", tc.path, paths)
			}
		} else if !ok || len(paths) != 1 || paths[0] != filepath.Join(root, filepath.FromSlash(tc.want)) {
			t.Fatalf("%s: %v %v, want %s", tc.path, paths, ok, tc.want)
		}
	}
}

// Missing reserved modules retain the import's registered diagnostic and path
// token instead of silently consuming a project-local replacement.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §§8–9,21.
func TestLSPCompilerImportRootDiagnostics(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"sec/stdlib", "platform/missing", "app"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "platform/missing/fake.sec"), []byte("module missing\n"), 0644); err != nil {
		t.Fatal(err)
	}
	source := "module main\nimport \"platform/missing\"\n"
	issues := analyze(uriFromPath(filepath.Join(root, "app/main.sec")), source)
	if len(issues) != 1 || issues[0].Code != diagnostics.UnresolvedImport || issues[0].Range.Start.Line != 1 || issues[0].Range.Start.Character != 7 {
		t.Fatalf("missing reserved root diagnostic: %+v", issues)
	}
}
