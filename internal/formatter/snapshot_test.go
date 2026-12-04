package formatter

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"sec/internal/cst"
)

// Concurrent formatting of different documents, as LSP requests do, gives
// exactly the sequential results although the passes share one snapshot
// cache; a pass that adds roles works on private element storage, so the
// cached snapshot keeps exactly the roles of a fresh cst.Parse.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 28(2), § 29.
func TestSharedSnapshotIsolation(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/formatter/*.sec")
	if err != nil || len(paths) < 8 {
		t.Fatalf("fixtures: %v (%d)", err, len(paths))
	}
	var inputs, want []string
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, string(data))
		want = append(want, Format(Source{Text: string(data)}, Options{}).Text)
	}
	var wait sync.WaitGroup
	errors := make(chan string, len(inputs)*4)
	for round := 0; round < 4; round++ {
		for i := range inputs {
			wait.Add(1)
			go func(i int) {
				defer wait.Done()
				if got := Format(Source{Text: inputs[i]}, Options{}).Text; got != want[i] {
					errors <- paths[i]
				}
			}(i)
		}
	}
	wait.Wait()
	close(errors)
	for path := range errors {
		t.Errorf("concurrent formatting differs for %s", path)
	}

	text := "module m\n\nfn F() int { return G(1, 2) }\n"
	formatCSTTokenSpacing(text)
	cached, fresh := parseSnapshot(text).Document, cst.Parse(text, "").Document
	if len(cached.Elements) != len(fresh.Elements) {
		t.Fatal("cached snapshot changed shape")
	}
	for i := range fresh.Elements {
		if len(cached.Elements[i].Roles) != len(fresh.Elements[i].Roles) {
			t.Fatalf("element %d %q: cached roles %v, fresh %v", i, fresh.Elements[i].Text, cached.Elements[i].Roles, fresh.Elements[i].Roles)
		}
	}
}
