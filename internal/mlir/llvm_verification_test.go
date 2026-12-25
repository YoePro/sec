package mlir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestTranslatedLLVMVerification covers target/layout mismatches and invalid
// LLVM IR without allowing a verifier from the fallback search path.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§16–18,34,36.
func TestTranslatedLLVMVerification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake tool")
	}
	for _, test := range []struct{ name, triple, layout, script, want string }{
		{"valid", "x86_64-pc-linux-gnu", "e-p:64:64", "exit 0", ""},
		{"triple", "aarch64-unknown-linux-gnu", "e-p:64:64", "exit 0", "target triple differs"},
		{"layout", "x86_64-pc-linux-gnu", "e-p:32:32", "exit 0", "data layout differs"},
		{"bad IR", "x86_64-pc-linux-gnu", "e-p:64:64", "echo invalid-llvm >&2; exit 1", "invalid-llvm"},
		{"target without a backend", "x86_64-pc-linux-gnu", "e-p:64:64", "exit 0", ""},
		{"bad IR without a backend", "x86_64-pc-linux-gnu", "e-p:64:64", "echo invalid-llvm >&2; exit 1", "invalid-llvm"},
		{"missing verifier", "x86_64-pc-linux-gnu", "e-p:64:64", "", "requires llc beside"},
		{"translator failure", "x86_64-pc-linux-gnu", "e-p:64:64", "exit 0", "translation refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			in, out := filepath.Join(dir, "in.mlir"), filepath.Join(dir, "out.ll")
			if err := os.WriteFile(in, []byte(`module attributes {llvm.target_triple = "x86_64-pc-linux-gnu", llvm.data_layout = "e-p:64:64"} {}`), 0600); err != nil {
				t.Fatal(err)
			}
			ir := "target triple = \"" + test.triple + "\"\ntarget datalayout = \"" + test.layout + "\"\n"
			// A fake translator copies its prebuilt result to the requested path.
			if err := os.WriteFile(filepath.Join(dir, "translated"), []byte(ir), 0600); err != nil {
				t.Fatal(err)
			}
			translator := "#!/bin/sh\ncp \"$(dirname \"$0\")/translated\" \"$4\"\n"
			if test.name == "translator failure" {
				translator += "echo 'translation refused' >&2; exit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "mlir-translate"), []byte(translator), 0700); err != nil {
				t.Fatal(err)
			}
			if test.script != "" {
				// A build without the target's backend refuses it; the IR is
				// then verified for x86 of the same width, before code selection.
				noBackend, second := "", "-filetype=null"
				if strings.HasSuffix(test.name, "without a backend") {
					noBackend = "[ \"$1\" = '-mtriple=x86_64-unknown-linux-gnu' ] || { echo \"error: unable to get target for 'x', see --version\" >&2; exit 1; }\nshift\n"
					second = "-stop-after=pre-isel-intrinsic-lowering"
				}
				if err := os.WriteFile(filepath.Join(dir, "llc"), []byte("#!/bin/sh\n"+noBackend+"[ \"$1\" = '-disable-verify=false' ] || exit 2\n[ \"$2\" = '"+second+"' ] || exit 2\n"+test.script+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			for _, existing := range []bool{false, true} {
				const previous = "previous verified LLVM IR"
				if existing {
					if err := os.WriteFile(out, []byte(previous), 0600); err != nil {
						t.Fatal(err)
					}
				}
				err := NewToolchain(dir).TranslateToLLVMIR(in, out)
				data, readErr := os.ReadFile(out)
				if test.want == "" {
					if err != nil || readErr != nil || string(data) != ir {
						t.Fatalf("verified output not published: %q, %v, %v", data, err, readErr)
					}
				} else {
					if err == nil || !strings.Contains(err.Error(), test.want) {
						t.Fatalf("got %v, want %s", err, test.want)
					}
					if existing && (readErr != nil || string(data) != previous) {
						t.Fatalf("previous LLVM output changed: %q, %v", data, readErr)
					}
					if !existing && !os.IsNotExist(readErr) {
						t.Fatalf("failed LLVM output published: %q, %v", data, readErr)
					}
				}
				if leftovers, err := filepath.Glob(filepath.Join(dir, ".sec-llvm-*")); err != nil || len(leftovers) != 0 {
					t.Fatalf("temporary outputs remain: %v, %v", leftovers, err)
				}
			}
		})
	}
}

// TestLLVMHandoffTargetWidths translates and verifies actual 32/64-bit target
// modules without executing cross-target code.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§16–18,36.
func TestLLVMHandoffTargetWidths(t *testing.T) {
	toolchain := NewToolchain("")
	if _, err := toolchain.toolPath("mlir-translate"); err != nil {
		t.Skip("MLIR toolchain unavailable")
	}
	for _, triple := range []string{"x86_64-pc-linux-gnu", "i386-pc-linux-gnu"} {
		t.Run(triple, func(t *testing.T) {
			dir := t.TempDir()
			in, out := filepath.Join(dir, "in.mlir"), filepath.Join(dir, "out.ll")
			source := "module attributes {llvm.target_triple = \"" + triple + "\"} { llvm.func @value() -> i32 { %0 = llvm.mlir.constant(42 : i32) : i32 llvm.return %0 : i32 } }"
			if err := os.WriteFile(in, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			if err := toolchain.TranslateToLLVMIR(in, out); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), `target triple = "`+triple+`"`) || !appliedDataLayoutPattern.Match(data) {
				t.Fatalf("lost target facts: %s", data)
			}
			bad := "target triple = \"" + triple + "\"\ndefine i32 @bad() { ret i64 42 }\n"
			if err := os.WriteFile(out, []byte(bad), 0600); err != nil {
				t.Fatal(err)
			}
			if err := toolchain.verifyTranslatedLLVM(in, out); err == nil || !strings.Contains(err.Error(), "verification failed") {
				t.Fatalf("invalid LLVM IR escaped the real verifier: %v", err)
			}
		})
	}
}
