package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-109 restores static core materializers, while MD-091 byte ToString
// remains a summary. Instance calls, casts, implicit decoding and direct access
// to the private materializer stay rejected, including spoofed module names.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§1–2,8,10.2,11.3.4; core-library.md — §5.2.
func TestStringMaterializationAuthority(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/byte_string_decoding_invalid.sec")
	if code != 3 {
		t.Fatalf("invalid byte decoding accepted: %d %s", code, stderr)
	}
	for _, want := range []string{
		"string.FromByteArray is static and cannot be called through an instance",
		"string.FromRuneArray is static and cannot be called through an instance",
		"help: Call string.FromByteArray(data) using the type name; the input is borrowed.",
		"_stringFromUtf8 is a compiler-internal operation available only to privileged core source",
		"cannot convert byte[] to string",
		"cannot initialize string with byte[]",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
	if count := strings.Count(stderr, "sema error"); count != 5 {
		t.Errorf("want exactly 5 diagnostics (ToString summary stays valid), got %d:\n%s", count, stderr)
	}

	// Neither the stdlib's spelling nor a spoofed core module grants trust.
	for _, module := range []string{"str", "core"} {
		impostor := filepath.Join(t.TempDir(), module+".sec")
		if err := os.WriteFile(impostor, []byte("module "+module+"\n\nfn Sneak(bytes: ref byte[]) Result[string, StringError] {\n    return _stringFromUtf8(bytes)\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, stderr, code := runCLIForDiagnostics(t, "check", impostor); code != 3 || !strings.Contains(stderr, "_stringFromUtf8 is a compiler-internal operation") {
			t.Fatalf("user module named %s reached the internal capability: %d %s", module, code, stderr)
		}
	}

	if stdout, stderr, code := runCLIForDiagnostics(t, "check", "../../sec/core/byte.sec"); code != 0 {
		t.Errorf("core byte formatters rejected: %d %s %s", code, stdout, stderr)
	}
}

// TestStringMaterializationStdlibMigration compiles the str materialization
// sources and their tests against public core while preserving lossy decoding
// and preventing a second strict str decoder or compatibility alias.
// Listing proves compilation/discovery only, not runtime decoding conformance.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §9.5; sec/stdlib/str/stdlib_str.md — §10.6.
func TestStringMaterializationStdlibMigration(t *testing.T) {
	path := "../../sec/stdlib/str/collect.sec"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), path))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	lossy := false
	for _, statement := range program.Statements {
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok || fn.Name == nil {
			continue
		}
		if fn.Name.Value == "FromByteArray" {
			t.Fatal("str must not redeclare the strict core decoder, including as a forwarding alias")
		}
		lossy = lossy || fn.Name.Value == "FromByteArrayLossy"
	}
	if !lossy {
		t.Fatal("the distinct lossy stdlib decoder is missing")
	}
	// Other str files still contain removed string.Slice calls (MD-126).
	// Compile the original materialization sources without rewriting their
	// APIs or bodies, rather than treating that independent migration as done.
	dir := filepath.Join(t.TempDir(), "str")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"collect.sec", "builder.sec", "collect_test.sec"} {
		content, err := os.ReadFile(filepath.Join("../../sec/stdlib/str", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if code := runTestCommand([]string{"--list", dir}, &out); code != testExitSuccess {
		t.Fatalf("str materialization compilation failed: %d\n%s", code, out.String())
	}
	for _, name := range []string{
		"ToRuneArray decodes a four-byte rune",
		"FromByteArrayLossy high surrogate sequence",
		"FromByteArrayLossy result is independent of input array",
	} {
		if !strings.Contains(out.String(), name) {
			t.Fatalf("str conformance test not discovered: %s\n%s", name, out.String())
		}
	}
}
