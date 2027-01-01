package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A diagnostic about an import says, as separate facts, the path as written,
// the module it resolved to, the name it binds, why access was refused and
// which plan it holds for.
// Rules: rules/projects/modules.md — § 21.
func TestImportDiagnosticsCarryImportFacts(t *testing.T) {
	const manifest = "[project]\nname = \"facts\"\nuuid = '550e8400-e29b-41d4-a716-446655440000'\n[target.root]\nkind = 'command'\nsource = '.'\nvariants = ['linux']\n[variant.linux]\nos = 'linux'\narch = 'amd64'\n[version]\nmajor = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = \"[major].[minor].[revision].[build]\"\n"
	module := func(name, imports string) string {
		return "module " + name + "\n\n" + imports + "\nfn Value() int {\n    return 1\n}\n"
	}
	for _, test := range []struct {
		name, main string
		files      map[string]string
		id         string
		want       map[string]string
	}{
		{"unresolved", module("main", "import \"lib/missing\"\n"), nil, "S1051",
			map[string]string{"import_path": "lib/missing", "local_qualifier": "missing"}},
		{"collision", module("main", "import x \"a/util\"\nimport x \"b/util\"\n"),
			map[string]string{"a/util/util.sec": module("util", ""), "b/util/util.sec": module("util", "")}, "S1220",
			map[string]string{"import_path": "b/util", "local_qualifier": "x", "module_identity": ":b/util"}},
		{"internal", module("main", "import \"lib/internal/wire\"\n"),
			map[string]string{"lib/internal/wire/wire.sec": module("wire", ""), "app/app.sec": module("app", "import w \"lib/internal/wire\"\n")}, "S1149",
			map[string]string{"import_path": "lib/internal/wire", "local_qualifier": "w", "access_cause": "internal module"}},
		{"cycle", module("main", "import \"a\"\n"),
			map[string]string{"a/a.sec": module("a", "import \"b\"\n"), "b/b.sec": module("b", "import \"a\"\n")}, "S1312",
			map[string]string{"import_path": "b", "local_qualifier": "b", "module_identity": ":b"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			sources := map[string]string{".sec/sec.toml": manifest, "main.sec": test.main}
			for path, source := range test.files {
				sources[path] = source
			}
			for path, source := range sources {
				full := filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			entry := filepath.Join(dir, "main.sec")
			if test.name == "internal" {
				entry = filepath.Join(dir, "app", "app.sec")
			}
			_, stderr, _ := runCLIForDiagnostics(t, "check", "--diagnostic-format", "json", entry)
			for _, diagnostic := range decodeOccurrenceDocument(t, stderr).Occurrences {
				if diagnostic.ID == nil || *diagnostic.ID != test.id {
					continue
				}
				for name, want := range test.want {
					if got := diagnostic.Arguments[name]; got != want && !(name == "module_identity" && strings.HasSuffix(got, want)) {
						t.Errorf("%s = %q, want %q in %v", name, got, want, diagnostic.Arguments)
					}
				}
				if test.id != "S1149" && diagnostic.Arguments["compilation_plan"] == "" {
					t.Errorf("no compilation plan in %v", diagnostic.Arguments)
				}
				if strings.Contains(diagnostic.Arguments["module_identity"], dir) {
					t.Errorf("the identity holds a machine path: %v", diagnostic.Arguments)
				}
				return
			}
			t.Fatalf("no %s in\n%s", test.id, stderr)
		})
	}
}
