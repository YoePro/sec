package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor applies the compiler's module graph: import cycles, internal
// access, modules used without an import and files for another target. A
// changed dependency is seen by the next analysis.
// Rules: rules/projects/modules.md — §§ 3, 9–10, 12–14; rules/tooling/lsp.md — "Snapshots".
func TestEditorAppliesTheModuleGraph(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(".sec/sec.toml", "[project]\nname = \"graph\"\n[version]\nmajor = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = \"[major].[minor].[revision].[build]\"\n")
	files := map[string]string{
		"one/one.sec":                    "module one\n\nimport \"two\"\n\nfn A() int {\n    return two.B()\n}\n",
		"two/two.sec":                    "module two\n\nimport \"one\"\n\nfn B() int {\n    return one.A()\n}\n",
		"owner/internal/store/store.sec": "module store\n\nfn Get() int {\n    return 1\n}\n",
		"owner/user/user.sec":            "module user\n\nimport \"owner/internal/store\"\n\nfn Use() int {\n    return store.Get()\n}\n",
		"other/other.sec":                "module other\n\nimport \"owner/internal/store\"\n\nfn Use() int {\n    return store.Get()\n}\n",
		"low/low.sec":                    "module low\n\nfn L() int {\n    return 1\n}\n",
		"high/high.sec":                  "module high\n\nimport \"low\"\n\nfn H() int {\n    return low.L()\n}\n",
		"indirect/indirect.sec":          "module indirect\n\nimport \"high\"\n\nfn Use() int {\n    return high.H() + low.L()\n}\n",
		"plat/linux.sec":                 "#target linux-amd64\nmodule plat\n\nfn P() int {\n    return 1\n}\n",
		"plat/windows.sec":               "#target windows-amd64\nmodule plat\n\nfn P() int {\n    return 2\n}\n",
		"target/target.sec":              "module target\n\nimport \"plat\"\n\nfn Use() int {\n    return plat.P()\n}\n",
	}
	for name, text := range files {
		write(name, text)
	}
	messages := func(name string) string {
		var found []string
		for _, reported := range analyze(uriFromPath(filepath.Join(dir, name)), files[name]) {
			found = append(found, reported.Message)
		}
		return strings.Join(found, "\n")
	}
	for _, test := range []struct{ name, want string }{
		{"one/one.sec", "cycle"},
		{"two/two.sec", "cycle"},
		{"other/other.sec", `accessible only below "owner"`},
		{"owner/user/user.sec", ""},
		{"indirect/indirect.sec", "low"},
		{"target/target.sec", ""},
	} {
		if text := messages(test.name); test.want == "" && text != "" || !strings.Contains(text, test.want) {
			t.Errorf("%s: diagnostics = %q, want %q", test.name, text, test.want)
		}
	}
	if text := messages("high/high.sec"); text != "" {
		t.Fatalf("valid import reports %q", text)
	}
	write("low/low.sec", "module low\n\nfn Renamed() int {\n    return 1\n}\n")
	if messages("high/high.sec") == "" {
		t.Fatal("the removed function of a changed module is still accepted")
	}
}
