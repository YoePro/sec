package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport/modulecases"
)

// The command-line compiler applies every import and module rule to a real
// project on disk: assembly, file-local bindings, resolution, the graph and
// the public surface.
// Rules: rules/projects/modules.md — §§ 3-16, 21, 24.
func TestModuleConformance(t *testing.T) {
	manifest, err := os.ReadFile("../../testdata/projects/no_targets/sec.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range modulecases.Cases {
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()
			entry := test.Write(t, string(manifest))
			_, stderr, code := runCLIForDiagnostics(t, "check", entry)
			if test.Message == "" {
				if code != 0 {
					t.Fatalf("valid project rejected:\n%s", stderr)
				}
				return
			}
			root := strings.TrimSuffix(entry, filepath.FromSlash(test.Entry))
			for _, line := range strings.Split(strings.ReplaceAll(stderr, root, ""), "\n") {
				if strings.Contains(line, test.Message) && strings.Contains(line, test.File) &&
					(test.Code == "" || test.Code == "parse" || strings.Contains(line, "["+test.Code+"]")) {
					if code == 0 {
						t.Fatal("diagnostic reported but the command succeeded")
					}
					return
				}
			}
			t.Fatalf("missing %s %q in %s:\n%s", test.Code, test.Message, test.File, stderr)
		})
	}
}

// The order of the source files on the command line does not change the
// result: not for a valid module whose files use each other, and not for the
// text of a diagnostic.
// Rules: rules/projects/modules.md — §§ 5, 24 "Determinism".
func TestModuleSourceOrderIsIrrelevant(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("module main\n"+text), 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := write("a.sec", "type A struct { b: B }\nfn main() int { return Make().b.X }\n")
	second := write("b.sec", "type B struct { X: int }\nfn Make() A { return A{b: B{X: Start}} }\n")
	third := write("c.sec", "let Start := 3\n")
	broken := write("d.sec", "fn Make() int { return Missing }\n")
	for _, test := range []struct {
		files []string
		code  int
	}{{[]string{first, second, third}, 0}, {[]string{first, second, third, broken}, 3}} {
		want := ""
		for shift := range test.files {
			files := append(append([]string{}, test.files[shift:]...), test.files[:shift]...)
			_, stderr, code := runCLIForDiagnostics(t, append([]string{"check"}, files...)...)
			if code != test.code {
				t.Fatalf("%v: exit %d\n%s", files, code, stderr)
			}
			if want == "" {
				want = stderr
			}
			if stderr != want {
				t.Fatalf("order %v changes the result:\n%s\nwant:\n%s", files, stderr, want)
			}
		}
	}
}
