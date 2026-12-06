package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPointAccountingRejectsParallelLedgers(t *testing.T) {
	for _, field := range []string{"unimplemented", "semantic_ir_remaining", "lowering_remaining", "tooling_remaining", "incorrect_or_partial", "known_holes", "deferred", "limitations", "todo", "pending", "in_progress", "done", "future_work"} {
		for _, value := range []string{"[]", "[hidden]", "{hidden: task}"} {
			t.Run(field+value, func(t *testing.T) {
				source := checkedFragment + "    " + field + ": " + value + "\n"
				dir := governanceFixture(t, map[string]string{"core.yaml": source})
				out, err := runCommand(t, "check", "-dir", dir)
				if err == nil || !strings.Contains(out, "work items must use implemented, remaining or partial") {
					t.Fatalf("%v\n%s", err, out)
				}
				for _, mode := range [][]string{{"--listfiles"}, {"-id", "core.one"}, {"-snapshot", filepath.Join(dir, "counts.json")}} {
					args := append([]string{"-dir", dir}, mode...)
					if out, err := runCommand(t, args...); err == nil {
						t.Fatalf("%v silently ignored hidden ledger: %s", mode, out)
					}
				}
			})
		}
	}
}

func TestPointAccountingRejectsDuplicateStates(t *testing.T) {
	for _, point := range []string{"plain item", "{id: keyed, description: changed description}"} {
		dir := governanceFixture(t, map[string]string{"core.yaml": checkedFragment + "    partial:\n      - " + point + "\n"})
		out, err := runCommand(t, "check", "-dir", dir)
		if err == nil || !strings.Contains(out, "each point must have exactly one state") {
			t.Fatalf("%v\n%s", err, out)
		}
	}
}

func TestPointAccountingPreservesMetadata(t *testing.T) {
	source := checkedFragment + "    evidence:\n      - current implementation audit\n    cross_references:\n      - owned by another integration\n    excluded:\n      - outside this feature\n    traceability:\n      owner: core\n    notes: metadata text\n"
	dir := governanceFixture(t, map[string]string{"core.yaml": source})
	out, err := runCommand(t, "check", "-dir", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	stats, err := collectStats(dir)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalRemaining != 1 || stats.TotalImplemented != 2 || stats.TotalPartial != 0 {
		t.Fatal("metadata changed counts", stats)
	}
}

func TestPointAccountingEditsFailClosed(t *testing.T) {
	dir := governanceFixture(t, map[string]string{"core.yaml": checkedFragment})
	path := filepath.Join(dir, "core.yaml")
	if _, err := runCommand(t, "fmt", "-dir", dir, "-write", path); err != nil {
		t.Fatal(err)
	}
	original := readFile(t, path)
	for _, args := range [][]string{
		{"add", "core.one", "unimplemented", "hidden"},
		{"move", "core.one", "remaining", "1", "pending"},
		{"set", "core.one", "todo", "hidden"},
		{"add", "core.one", "future_work", "hidden"},
		{"add", "core.one", "remaining", "plain item"},
	} {
		command := append([]string{args[0], "-dir", dir, "-write"}, args[1:]...)
		if out, err := runCommand(t, command...); err == nil {
			t.Fatalf("edit admitted %v\n%s", args, out)
		}
		if readFile(t, path) != original {
			t.Fatal("rejected edit changed file")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "counts.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected output artifact")
	}
}

func TestPointAccountingRejectsNestedLedgers(t *testing.T) {
	for _, field := range []string{"remaining", "implemented", "partial", "unimplemented", "todo"} {
		dir := governanceFixture(t, map[string]string{"core.yaml": checkedFragment + "    evidence:\n      notes:\n        - " + field + ": [hidden]\n"})
		out, err := runCommand(t, "check", "-dir", dir)
		if err == nil || !strings.Contains(out, "parallel bookkeeping") {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := collectStats(dir); err == nil {
			t.Fatal("nested ledger silently ignored by counts")
		}
	}
}
