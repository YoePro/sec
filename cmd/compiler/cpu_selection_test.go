package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const cpuProject = `[project]
name = "demo"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 0
revision = 0
build = 1
format = "[major].[minor].[revision]"

[variant.desktop]
os = "linux"
arch = "amd64"
cpu = "x86-64-v2"

[target.demo]
kind = "command"
source = "cmd/demo"
variants = ["desktop"]
`

const cpuSource = `module main

@target(cpu: "generic-amd64")
fn Level() int { return 1 }

@target(cpu: "x86-64-v2")
fn Level() int { return 2 }

@target(cpu: "x86-64-v3")
fn Level() int { return 3 }

fn main() int { return Level() }
`

// A build, a check and a plain source file take the CPU from the manifest,
// from --cpu before it, and otherwise the target's generic one.
// Rules: rules/platform/platform_model.md — §§ 6, 20; rules/projects/projects.md — § 19(7);
// rules/foundations/attributes.md — § 17.
func TestCPUSelectionBuildsAndRuns(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{".sec/sec.toml": cpuProject, "cmd/demo/main.sec": cpuSource, "../plain.sec": cpuSource} {
		path := filepath.Join(root, "demo", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plain := filepath.Join(root, "plain.sec")
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"check", "--target=linux-amd64", "--cpu", "cortex-m4", plain}, `"cortex-m4" (--cpu) is not a CPU of target linux-amd64`},
		{[]string{"check", "--target=linux-amd64", "--cpu=x86-64-v4", plain}, "x86-64-v4"},
		{[]string{"check", "--cpu", plain, "--cpu"}, "--cpu requires a CPU name"},
		{[]string{"check", "--cpu=a", "--cpu=b", plain}, "once"},
	} {
		if _, stderr, code := runCLIForDiagnostics(t, test.args...); code == 0 || !strings.Contains(stderr, test.want) {
			t.Errorf("%v: exit %d, %s", test.args, code, stderr)
		}
	}
	if _, stderr, code := runCLIForDiagnostics(t, "check", "--target=linux-amd64", "--cpu=x86-64-v3", plain); code != 0 {
		t.Errorf("exit %d, %s", code, stderr)
	}
	if os.Getenv("SEC_MLIR_BIN") == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	project := filepath.Join(root, "demo")
	for _, test := range []struct {
		name, directory string
		args            []string
		code            int
	}{
		{"plain", root, []string{"plain.sec", "--target", "linux-amd64"}, 1},
		{"manifest", project, []string{"demo"}, 2},
		{"invocation", project, []string{"demo", "--cpu", "x86-64-v3"}, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			program := filepath.Join(t.TempDir(), "program")
			if output, err := runBuildCLIInDirectory(t, test.directory, append(test.args, "-o", program)...); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			command := exec.Command(program)
			_ = command.Run()
			if code := command.ProcessState.ExitCode(); code != test.code {
				t.Errorf("exit %d, want %d", code, test.code)
			}
		})
	}
}
