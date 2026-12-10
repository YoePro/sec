package main

import (
	"os"
	"testing"
)

// LSP keeps ordinary final calls undiagnosed without a source rewrite.
// Rules: rules/tooling/diagnostics.md §25(8); spawn.md §3A(8).
func TestSpawnDiscardAdvisoryLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/spawn_blocks/advice.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///spawn-discard/main.sec", string(data))
	if len(items) != 0 {
		t.Fatal("void spawn final call diagnosed", items)
	}
}
