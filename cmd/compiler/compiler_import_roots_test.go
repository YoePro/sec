package main

import (
	"os"
	"path/filepath"
	"strings"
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
		paths, ok := sourceIncludePathsWithSources(tc.path, CompilerTarget{OS: "linux", Arch: "amd64"}, []string{source})
		if tc.want == "" {
			if ok || len(paths) != 0 {
				t.Fatalf("%s fell through or fabricated a source: %v", tc.path, paths)
			}
		} else if !ok || len(paths) != 1 || paths[0] != filepath.Join(root, filepath.FromSlash(tc.want)) {
			t.Fatalf("%s: %v %v, want %s", tc.path, paths, ok, tc.want)
		}
	}
}

// Import failures from compiler-owned roots use the canonical S1051 diagnostic;
// canonical library declarations still reach semantic checking before local
// files with the same logical path, even outside the checkout.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §§8–9,21.
func TestCompilerImportRootDiagnostics(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"sec/stdlib/net/http/http.sec": "module http\nfn Answer() int { return 1 }\n",
		"sec/platform/marker.sec":      "module platform\n",
		"net/http/http.sec":            "THIS LOCAL SHADOW MUST NEVER BE PARSED",
		"platform/missing/fake.sec":    "module missing\n",
		"app/main.sec":                 "module main\nimport \"net/http\"\nfn Value() int { return http.Answer() }\n",
	}
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "app/main.sec")
	if _, stderr, code := runCLIForDiagnostics(t, "check", source); code != 0 {
		t.Fatal(code, stderr)
	}
	if err := os.WriteFile(source, []byte("module main\nimport \"platform/missing\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", source, "--diagnostic-format=json")
	if code != 3 || !strings.Contains(stderr, "S1051") || !strings.Contains(stderr, "unresolved import") {
		t.Fatal(code, stderr)
	}
}
