package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// `sec test` analyzes a module under the same plan as `sec check` and
// `sec build`: the active declarations of `@target` and `@when`, the version of
// the project and its diagnostic policy.
// Rules: rules/tooling/testing.md — §§ 25.1, 26; rules/foundations/attributes.md — § 13;
// rules/compiler/compiler_known_members.md — § 113B; rules/tooling/diagnostics.md — § 18.
func TestSecTestUsesTheProjectPlan(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest := `[project]
name = "sample"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 2
revision = 3
build = 4
format = "[major].[minor].[revision]"

[target.plat]
kind = "library"
source = "plat"
variants = ["linux"]

[variant.linux]
os = "linux"
arch = "amd64"

[build]
profile = "debug"

[parameters]
fast = true
`
	write(".sec/sec.toml", manifest)
	write("plat/plat.sec", `module plat

@target(os: "linux")
fn Name() string { return "linux" }

@target(os: "windows")
fn Name() string { return "windows" }

@when(config.fast)
fn Speed() int { return 2 }

@when(!config.fast)
fn Speed() int { return 1 }
`)
	write("plat/plat_test.sec", `module plat

test "the plan selects declarations" {
    assert Name() == "linux"
    assert Speed() == 2
}

test "the plan has the project version" {
    assert BuildInfo.Current().VersionRevision == 3
}
`)
	module := filepath.Join(root, "plat")
	var out bytes.Buffer
	if status := runTestCommand([]string{"--target", "linux-amd64", "--list", module}, &out); status != testExitSuccess || !strings.Contains(out.String(), "2 tests in 1 modules") {
		t.Fatalf("status = %d\n%s", status, out.String())
	}

	// The tests also run on the selected declarations.
	if _, err := exec.LookPath("clang"); err == nil && os.Getenv("SEC_MLIR_BIN") != "" && hostCompilerTarget().String() == "linux-amd64" {
		out.Reset()
		if status := runTestCommand([]string{module}, &out); status != testExitSuccess || !strings.Contains(out.String(), "2 passed") {
			t.Fatalf("status = %d\n%s", status, out.String())
		}
	}

	// A selection the plan rejects stops the tests as it stops a build.
	write(".sec/sec.toml", strings.Replace(manifest, "arch = \"amd64\"\n", "arch = \"amd64\"\nprofile = \"no-such-profile\"\n", 1))
	out.Reset()
	if status := runTestCommand([]string{"--target", "linux-amd64", "--list", module}, &out); status == testExitSuccess {
		t.Fatalf("a rejected plan ran\n%s", out.String())
	}
}
