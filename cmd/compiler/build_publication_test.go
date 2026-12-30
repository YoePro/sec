package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestBuildPublicationBoundaries exercises actual source builds through the
// translation, tool-selection and linker failure boundaries. Rejected stages
// may not publish new executables or overwrite previous successful output.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§17–18,34,40;
// rules/compiler/linking.md §§50–51,64.
func TestBuildPublicationBoundaries(t *testing.T) {
	opt := testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS == "windows" {
		t.Skip("POSIX injected tool fixtures")
	}
	definition, ok := findTargetDefinition(hostCompilerTarget())
	if !ok {
		t.Fatal("missing host test target")
	}
	layout, ok := definition.Definition.DataLayout()
	if !ok {
		t.Fatal("missing host data layout")
	}
	for _, mode := range []string{"translation", "mixed LLVM", "partial link", "no link output"} {
		for _, existing := range []bool{false, true} {
			name := "new"
			if existing {
				name = "existing"
			}
			t.Run(mode+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				program, marker := filepath.Join(dir, "program"), filepath.Join(dir, "link-called")
				llvm := program + ".ll"
				const previous = "previous successful artifact"
				if existing {
					for _, path := range []string{program, llvm} {
						if err := os.WriteFile(path, []byte(previous), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				driver := filepath.Join(dir, "clang")
				script := "#!/bin/sh\nfor argument do\n  case \"$argument\" in --version|-print-*) exec clang \"$@\" ;; esac\ndone\necho called > '" + marker + "'\n"
				if mode == "partial link" {
					script += "for argument do output=\"$argument\"; done\necho partial > \"$output\"\necho 'test link refused' >&2\nexit 7\n"
				}
				if err := os.WriteFile(driver, []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
				args := []string{"build", "../../testdata/build/native/add.sec", "--clang", driver, "-o", program}
				wantCode, want := 5, "LinkResolutionFailure"
				if mode == "no link output" {
					want = "ArtifactVerificationFailure"
				}
				if mode == "translation" || mode == "mixed LLVM" {
					tools := filepath.Join(dir, "tools")
					if err := os.Mkdir(tools, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(opt, filepath.Join(tools, "sec-mlir-opt")); err != nil {
						t.Fatal(err)
					}
					tool, action := "mlir-translate", "#!/bin/sh\necho partial > \"$4\"\necho 'test translation refused' >&2\nexit 1\n"
					wantCode, want = 4, "test translation refused"
					if mode == "mixed LLVM" {
						tool, want = "llc", "incompatible LLVM toolchain"
						// The layout probe may succeed, but it does not prove that
						// this selected foreign executable belongs to the build.
						t.Setenv("SEC_TEST_BACKEND_LAYOUT", layout)
						action = "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'LLVM version 0.0.0'; exit; fi\necho \"target datalayout = \\\"$SEC_TEST_BACKEND_LAYOUT\\\"\" >&2\n"
					}
					if err := os.WriteFile(filepath.Join(tools, tool), []byte(action), 0700); err != nil {
						t.Fatal(err)
					}
					args = append(args, "--mlir-bin", tools)
					if mode == "translation" {
						args = append(args, "--keep-llvm")
					}
				}
				stdout, stderr, code := runCLIForDiagnostics(t, args...)
				if code != wantCode || stdout != "" || !strings.Contains(stderr, want) {
					t.Fatalf("got exit=%d stdout=%q stderr=%s; want exit=%d, %s", code, stdout, stderr, wantCode, want)
				}
				paths := []string{program}
				if mode == "translation" {
					paths = append(paths, llvm)
				}
				for _, path := range paths {
					data, err := os.ReadFile(path)
					if existing && (err != nil || string(data) != previous) {
						t.Fatalf("previous artifact changed: %q, %v", data, err)
					}
					if !existing && !os.IsNotExist(err) {
						t.Fatalf("rejected artifact published: %q, %v", data, err)
					}
				}
				_, err := os.Stat(marker)
				if called := err == nil; called != (wantCode == 5) {
					t.Fatalf("linker called=%v after %s", called, mode)
				}
				for _, pattern := range []string{".sec-llvm-*", ".sec-object-*", ".sec-link-*"} {
					if paths, err := filepath.Glob(filepath.Join(dir, pattern)); err != nil || len(paths) != 0 {
						t.Fatalf("staging files remain: %v, %v", paths, err)
					}
				}
			})
		}
	}
}
