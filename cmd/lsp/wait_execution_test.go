package main

import (
	"os"
	"strings"
	"testing"
)

// Editor diagnostics share the mandatory join may-wait producer and retain
// the registered no-block error plus the joining source witness.
// Rules: rules/concurrency/blocking.md §5; rules/foundations/attributes.md — "@noBlock";
// rules/tooling/lsp.md — Diagnostics.
func TestJoinNoBlockDiagnosticsLSP(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/join_no_block_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, d := range analyze("file:///join-no-block/main.sec", string(source)) {
		if d.Severity != 1 {
			continue
		}
		count++
		if d.Code != "S1116" || !strings.Contains(d.Message, "noBlock") || len(d.RelatedInformation) == 0 {
			t.Fatal(d)
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
}
