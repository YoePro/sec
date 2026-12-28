package main

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyV2EditingCLI(t *testing.T) {
	dir := v2ReadFixture(t)
	before := readFile(t, dir+"/z.yaml")
	index := readFile(t, dir+"/index.yaml")
	out, err := runCommand(t, "set", "-dir", dir, "compiler.example", "summary", "Exact summary")
	if err != nil || !strings.Contains(out, "Preview v2 set") || !strings.Contains(out, "+    summary:") {
		t.Fatal(out, err)
	}
	if readFile(t, dir+"/z.yaml") != before || readFile(t, dir+"/index.yaml") != index {
		t.Fatal("preview wrote files")
	}
	for _, args := range [][]string{
		{"set", "compiler.example", "summary", "Exact summary"},
		{"add", "-at", "1", "compiler.example", "remaining", "Allocated work"},
		{"add", "compiler.example", "tests", "testdata/old.go"},
		{"move", "compiler.example", "tests", "testdata/old.go", "code"},
		{"repath", "testdata/old.go=testdata/new.go"},
		{"remove", "compiler.example", "code", "testdata/new.go"},
		{"verify", "compiler.example", "", "Actual manual check"},
		{"move", "compiler.example", "remaining", "Z-000010", "partial"},
		{"move", "compiler.example", "partial", "Z-000010", "remaining"},
		{"remove", "compiler.example", "remaining", "Z-000010"},
		{"new", "-summary", "New library owner", "a.yaml", "library.new"},
		{"set", "compiler.example", "target_version", "0.5.0"},
	} {
		command := append([]string{args[0], "-dir", dir, "-write"}, args[1:]...)
		if out, err := runCommand(t, command...); err != nil || !strings.Contains(out, "Committed v2") {
			t.Fatal(command, out, err)
		}
	}
	source := readFile(t, dir+"/z.yaml")
	if !strings.Contains(source, "summary: Exact summary") || !strings.Contains(source, "verifications:") || strings.Contains(source, "Allocated work") {
		t.Fatal(source)
	}
	if !strings.Contains(readFile(t, dir+"/index.yaml"), "next_point_id: 11") {
		t.Fatal("counter not persisted / was reused")
	}
}
func TestLegacyV2FormattingCLIScope(t *testing.T) {
	dir := v2ReadFixture(t)
	writeFixture(t, dir, "z.yaml", readFile(t, dir+"/z.yaml")+"\n\n")
	source := readFile(t, dir+"/z.yaml")
	// Canonical v2 formatting is a shared-engine operation, not the v1 formatter.
	for _, args := range [][]string{
		{"fmt", "-dir", dir, "-diff", "z.yaml"},
		{"fmt", "-dir", dir, "-diff", filepath.Join(dir, "z.yaml")},
	} {
		out, err := runCommand(t, args...)
		if err != nil || !strings.Contains(out, "Preview v2 fmt") {
			t.Fatal(out, err)
		}
	}
	if readFile(t, dir+"/z.yaml") != source {
		t.Fatal("fmt preview wrote file")
	}
	if out, err := runCommand(t, "fmt", "-dir", dir, "-check", "z.yaml"); err == nil {
		t.Fatal("uncanonical fixture accepted", out)
	}
	if out, err := runCommand(t, "fmt", "-dir", dir, "-write"); err != nil {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "fmt", "-dir", dir, "-check"); err != nil {
		t.Fatal(out, err)
	}
}
func TestLegacyV2DiagnosticsAndMalformedRegistry(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, args := range [][]string{
		{"set", "compiler.example", "status", "implemented"},
		{"add", "compiler.example", "implemented", "Naked completion"},
		{"move", "compiler.example", "remaining", "1", "implemented"},
		{"new", "-status", "implemented", "-summary", "x", "z.yaml", "x"},
		{"new", "-summary", "x", "../outside.yaml", "x"},
		{"fmt", "../outside.yaml"},
	} {
		command := append([]string{args[0], "-dir", dir, "-write"}, args[1:]...)
		before := readFile(t, dir+"/z.yaml")
		index := readFile(t, dir+"/index.yaml")
		if out, err := runCommand(t, command...); err == nil {
			t.Fatal(command, out)
		}
		if readFile(t, dir+"/z.yaml") != before || readFile(t, dir+"/index.yaml") != index {
			t.Fatal("rejected edit wrote data")
		}
	}
	out, err := runCommand(t, "move", "-dir", dir, "compiler.example", "remaining", "1", "implemented")
	if err == nil || !strings.Contains(err.Error(), "point mark-done") || !strings.Contains(err.Error(), "-success") {
		t.Fatal(out, err)
	}
	for _, command := range []string{"set", "add", "remove", "move", "verify", "repath", "new", "fmt"} {
		bad := v2ReadFixture(t)
		writeFixture(t, bad, "index.yaml", "schema_version: 99\n")
		arguments := map[string][]string{
			"set": {"compiler.example", "summary", "x"}, "add": {"compiler.example", "remaining", "x"}, "remove": {"compiler.example", "remaining", "1"},
			"move": {"compiler.example", "remaining", "1", "partial"}, "verify": {"compiler.example", "cmd", "result"}, "repath": {"a=b"}, "new": {"-summary", "x", "z.yaml", "x"}, "fmt": {},
		}
		args := append([]string{command, "-dir", bad, "-write"}, arguments[command]...)
		source := readFile(t, bad+"/z.yaml")
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
		if readFile(t, bad+"/z.yaml") != source {
			t.Fatal("malformed registry fell back to old writer")
		}
	}
}
func TestLegacyV2OutputErrors(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, args := range [][]string{
		{"set", "-dir", dir, "compiler.example", "summary", "x"},
		{"fmt", "-dir", dir, "-diff"},
		{"fmt", "-dir", dir},
	} {
		if err := runCLI(args, v2BrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(args, err)
		}
	}
}
