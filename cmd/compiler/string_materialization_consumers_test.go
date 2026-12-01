package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStringMaterializationConsumers checks original consumer sources against
// core's public borrowed materializer without depending on unrelated sibling
// module migrations. Listing compiles Sec tests; it does not execute them.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §9.6; sec/stdlib/net/url/std-net-url.md — §§7.3,9.2.
func TestStringMaterializationConsumers(t *testing.T) {
	for _, test := range []struct {
		name  string
		files []string
		list  bool
	}{
		{"url", []string{"net/url/percent.sec", "net/url/errors.sec", "net/url/percent_test.sec"}, true},
		{"io", []string{"io/file.linux.amd64.sec", "io/interfaces.sec"}, false},
		{"str", []string{"str/builder.sec", "str/collect.sec", "str/collect_test.sec", "str/builder_test.sec"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), test.name)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for _, source := range test.files {
				data, err := os.ReadFile(filepath.Join("../../sec/stdlib", source))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, filepath.Base(source)), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if test.list {
				var out bytes.Buffer
				if code := runTestCommand([]string{"--list", "--target", "linux-amd64", dir}, &out); code != testExitSuccess {
					t.Fatalf("%d\n%s", code, out.String())
				}
				if !strings.Contains(out.String(), "tests in 1 modules") {
					t.Fatal(out.String())
				}
				name := "PercentEncode materializes text rather than a byte array summary"
				if test.name == "str" {
					name = "Builder preserves multibyte UTF-8 strings"
				}
				if !strings.Contains(out.String(), name) {
					t.Fatalf("consumer test not discovered: %s\n%s", name, out.String())
				}
			} else {
				if _, stderr, code := runCLIForDiagnostics(t, "check", dir, "--target", "linux-amd64"); code != 0 {
					t.Fatal(code, stderr)
				}
			}
		})
	}
}
