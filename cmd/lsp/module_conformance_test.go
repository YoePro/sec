package main

import (
	"os"
	"strings"
	"testing"

	"sec/internal/testsupport/modulecases"
)

// The editor judges the same projects as the compiler. It publishes the
// diagnostics of the open file, so the file that holds the problem is opened;
// a valid project has no diagnostic in its entry file.
// Rules: rules/projects/modules.md — §§ 3-16, 21, 23-24.
func TestModuleConformance(t *testing.T) {
	manifest, err := os.ReadFile("../../testdata/projects/no_targets/sec.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range modulecases.Cases {
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()
			open := test
			if test.File != "" {
				open.Entry = test.File
			}
			path := open.Write(t, string(manifest))
			reported := analyze(uriFromPath(path), test.Files[open.Entry]+"\n")
			if test.Message == "" {
				if len(reported) != 0 {
					t.Fatalf("valid project rejected: %+v", reported)
				}
				return
			}
			for _, diagnostic := range reported {
				if strings.Contains(diagnostic.Message, test.Message) &&
					(test.Code == "" || test.Code == "parse" || diagnostic.Code == test.Code) {
					return
				}
			}
			t.Fatalf("missing %s %q: %+v", test.Code, test.Message, reported)
		})
	}
}
