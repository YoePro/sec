package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeSelectionSources writes files below a new directory and returns it.
func writeSelectionSources(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// Excluded files and groups are parsed, so their syntax errors remain, but
// what they import is not resolved. An explicitly named file of another
// target is an error, and the wildcard is reported as deprecated.
// Rules: rules/foundations/attributes.md — §§ 13, 15, 16.1, 17(8), 31, 79; MD-163 T01, T04, T07, T10.
func TestCLIExcludedSource(t *testing.T) {
	files := map[string]string{
		"app/main.sec":    "module app\n\n@target(os: \"windows\") {\n    import \"missing/group\"\n}\n\nfn Run() int {\n    return Native()\n}\n",
		"app/linux.sec":   "#target(os: \"linux\", arch: \"any\")\nmodule app\n\nfn Native() int {\n    return 1\n}\n",
		"app/windows.sec": "#target(os: \"windows\")\nmodule app\n\nimport \"missing/file\"\n\nfn Native() int {\n    return 2\n}\n",
	}
	root := writeSelectionSources(t, files)
	check := func(target, file string) (string, int) {
		stdout, stderr, code := runCLIForDiagnostics(t, "check", "--target", target, filepath.Join(root, "app", file))
		return stdout + stderr, code
	}
	if output, code := check("linux-amd64", "main.sec"); code != 0 || strings.Count(output, "is deprecated") != 1 {
		t.Errorf("linux: %d %s", code, output)
	}
	if output, code := check("windows-amd64", "main.sec"); code == 0 || !strings.Contains(output, "missing/") {
		t.Errorf("windows resolves its own imports: %d %s", code, output)
	}
	if output, code := check("linux-amd64", "windows.sec"); code == 0 || !strings.Contains(output, "linux-amd64") {
		t.Errorf("a file of another target: %d %s", code, output)
	}
	broken := strings.Replace(files["app/windows.sec"], "Native() int {", "Native( int {", 1)
	if err := os.WriteFile(filepath.Join(root, "app", "windows.sec"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if output, code := check("linux-amd64", "main.sec"); code == 0 || !strings.Contains(output, "windows.sec") {
		t.Errorf("syntax error in an excluded file: %d %s", code, output)
	}
}

// The built program runs the members of the groups that its plan selects,
// with a type, its impl and an interface in a group.
// Rules: rules/foundations/attributes.md — § 16.1; MD-163 T05, T06, T10.
func TestCLITargetGroupExecution(t *testing.T) {
	if _, err := os.Stat(filepath.Join(os.Getenv("SEC_MLIR_BIN"), "sec-mlir-opt")); err != nil {
		t.Skip("SEC_MLIR_BIN with sec-mlir-opt is required")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is required")
	}
	source := `module main

@target(os: "linux") {
    interface Sized {
        fn Size() int
    }

    type Box struct {
        side: int,
    }

    impl Box implements Sized {
        fn Size() int {
            return self.side * self.side
        }
    }

    @target(arch: "amd64")
    fn Extra() int {
        return 6
    }

    @target(arch: "arm64")
    fn Extra() int {
        return 60
    }
}

@target(os: "windows") {
    type Box struct {
        other: int,
    }

    fn Extra() int {
        return 600
    }
}

fn main() int {
    let box := Box { side: 6 }
    return box.Size() + Extra()
}
`
	root := writeSelectionSources(t, map[string]string{"main.sec": source})
	output := filepath.Join(root, "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "--target", "linux-amd64", filepath.Join(root, "main.sec"), "-o", output); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	err := exec.Command(output).Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 42 {
		t.Fatalf("program exit = %v, want 42", err)
	}
}
