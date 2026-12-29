package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Rules: rules/tooling/formatter.md — §§ 28(13), 33
func TestFmtMLIRFormatter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test program is a shell script")
	}
	directory := t.TempDir()
	write := func(name, text string, mode os.FileMode) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	source := "module main\n\nunsafe fn F() void mlir { a }\n"
	path := write("a.sec", source, 0o644)
	upper := write("upper", "#!/bin/sh\ntr a-z A-Z\n", 0o755)
	failing := write("failing", "#!/bin/sh\necho 'unknown dialect' >&2\nexit 1\n", 0o755)
	read := func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := runFmtCommand([]string{path}); err != nil || read() != source {
		t.Fatalf("ordinary formatting: %v\n%s", err, read())
	}
	if err := runFmtCommand([]string{"--mlir-formatter", failing, path}); err == nil || !strings.Contains(err.Error(), "unknown dialect") || read() != source {
		t.Fatalf("failing program: %v\n%s", err, read())
	}
	if err := runFmtCommand([]string{"--check", "--mlir-formatter=" + upper, path}); err == nil || read() != source {
		t.Fatalf("check: %v\n%s", err, read())
	}
	if err := runFmtCommand([]string{"--mlir-formatter", upper, path}); err != nil || read() != strings.Replace(source, "{ a }", "{ A }", 1) {
		t.Fatalf("named program: %v\n%s", err, read())
	}
	for _, arguments := range [][]string{{"--mlir-formatter"}, {"--mlir-formatter=", path}} {
		if err := runFmtCommand(arguments); err == nil {
			t.Errorf("%v was accepted", arguments)
		}
	}
	var output strings.Builder
	if err := formatStdin(strings.NewReader("module main\r\n\r\nunsafe fn F() void mlir {\r\n a\r\n}\r\n"), &output); err != nil || output.String() != "module main\n\nunsafe fn F() void mlir {\r\n a\r\n}\n" {
		t.Errorf("stdin: %v %q", err, output.String())
	}
}
