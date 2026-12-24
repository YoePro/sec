package mlir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestObjectToolchainQualification rejects mixed tools before generation and
// never publishes failed or malformed output over an existing good artifact.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§17–18,34,40.
func TestObjectToolchainQualification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake tools")
	}
	for _, test := range []struct{ name, version, action, want string }{
		{"wrong version", "LLVM version 23.0.0git", "exit 0", "incompatible LLVM toolchain"},
		{"wrong revision", "LLVM version 24.0.0git (revision-b)", "exit 0", "incompatible LLVM toolchain"},
		{"unidentified", "unknown", "exit 0", "did not report its LLVM version"},
		{"failed", "LLVM version 24.0.0git (revision-a)", "echo partial > \"$6\"; exit 1", "failed"},
		{"corrupt", "LLVM version 24.0.0git (revision-a)", "echo corrupt > \"$6\"", "invalid ELF object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			version := "LLVM version 24.0.0git (revision-a)"
			tools := map[string]string{
				"mlir-translate": "#!/bin/sh\necho '" + version + "'\n",
				"llc": "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '" + test.version + "'; exit; fi\n" +
					"[ \"$1\" = -filetype=obj ] || exit 2\n[ \"$2\" = -relocation-model=pic ] || exit 2\n" + test.action + "\n",
			}
			for name, script := range tools {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}
			input, output := filepath.Join(dir, "in.ll"), filepath.Join(dir, "out.o")
			if err := os.WriteFile(input, []byte("target triple = \"x86_64-pc-linux-gnu\"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, existing := range []bool{false, true} {
				if existing {
					if err := os.WriteFile(output, []byte("previous successful object"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				err := NewToolchain(dir).CompileObject(input, output, "x86_64-pc-linux-gnu")
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("got %v, want %s", err, test.want)
				}
				data, err := os.ReadFile(output)
				if existing && (err != nil || string(data) != "previous successful object") {
					t.Fatalf("previous object changed: %q, %v", data, err)
				}
				if !existing && !os.IsNotExist(err) {
					t.Fatalf("failed object published: %q, %v", data, err)
				}
				leftovers, err := filepath.Glob(filepath.Join(dir, ".sec-object-*"))
				if err != nil || len(leftovers) != 0 {
					t.Fatalf("temporary outputs remain: %v, %v", leftovers, err)
				}
			}
		})
	}
}

// TestObjectToolchainDirectory rejects equal-version executables that resolve
// to different build directories, including an escaped sibling symlink.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §17.
func TestObjectToolchainDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake tools")
	}
	dir, other := t.TempDir(), t.TempDir()
	script := []byte("#!/bin/sh\necho 'LLVM version 24.0.0git'\n")
	if err := os.WriteFile(filepath.Join(dir, "mlir-translate"), script, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(other, "llc")
	if err := os.WriteFile(foreign, script, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, filepath.Join(dir, "llc")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewToolchain(dir).matchingLLVMCodegen(); err == nil || !strings.Contains(err.Error(), "different build directories") {
		t.Fatalf("foreign tool accepted: %v", err)
	}
}

// TestTargetObjects generates real ELF-32, ELF-64, Mach-O and COFF objects
// without executing foreign code; it rejects cross-format and cross-width
// substitutions and prevents the command-line triple overriding LLVM IR.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§18,34,36,40.
func TestTargetObjects(t *testing.T) {
	toolchain := NewToolchain("")
	if _, err := toolchain.toolPath("mlir-translate"); err != nil {
		t.Skip("MLIR toolchain unavailable")
	}
	if _, err := toolchain.toolPath("llc"); err != nil {
		t.Skip("llc unavailable")
	}
	for _, triple := range []string{"x86_64-pc-linux-gnu", "i386-pc-linux-gnu", "x86_64-apple-darwin", "x86_64-pc-windows-msvc"} {
		t.Run(triple, func(t *testing.T) {
			dir := t.TempDir()
			input, output := filepath.Join(dir, "in.ll"), filepath.Join(dir, "out.o")
			source := "target triple = \"" + triple + "\"\ndefine i32 @answer() { ret i32 42 }\n"
			if err := os.WriteFile(input, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			if err := toolchain.CompileObject(input, output, triple); err != nil {
				t.Fatal(err)
			}
			for _, other := range []string{"i386-pc-linux-gnu", "aarch64-unknown-linux-gnu", "aarch64-apple-darwin", "aarch64-pc-windows-msvc", "wasm32-unknown-unknown"} {
				if other != triple {
					if err := verifyTargetObject(output, other); err == nil {
						t.Fatalf("%s object accepted for %s", triple, other)
					}
				}
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if err := toolchain.CompileObject(input, output, "aarch64-unknown-linux-gnu"); err == nil || !strings.Contains(err.Error(), "differs from the translated module") {
				t.Fatalf("target override accepted: %v", err)
			}
			after, err := os.ReadFile(output)
			if err != nil || string(after) != string(data) {
				t.Fatalf("target override replaced the good object: %v", err)
			}
			if triple == "x86_64-pc-linux-gnu" {
				// An executable can have the correct machine and width and is
				// still not a relocatable input for this pipeline boundary.
				data[16], data[17] = 2, 0 // ELF ET_EXEC, little-endian.
				if err := os.WriteFile(output, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := verifyTargetObject(output, triple); err == nil {
					t.Fatal("executable accepted as a relocatable object")
				}
			}
		})
	}
}
