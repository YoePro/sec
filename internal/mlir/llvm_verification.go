package mlir

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var dialectTriple = regexp.MustCompile(`llvm.target_triple\s*=\s*"([^"]+)"`)
var dialectLayout = regexp.MustCompile(`llvm.data_layout\s*=\s*"([^"]+)"`)
var llvmTriple = regexp.MustCompile(`(?m)^target triple = "([^"]+)"`)

// verifyTranslatedLLVM binds the translated module to the dialect's selected
// target and data layout and runs the LLVM verifier from the translator build.
// If the dialect has no explicit layout, llc supplies its target layout.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§16–18,34,36;
// rules/platform/target_profiles.md §40(2).
func (t Toolchain) verifyTranslatedLLVM(dialectPath, llvmPath string) error {
	dialect, err := os.ReadFile(dialectPath)
	if err != nil {
		return err
	}
	translated, err := os.ReadFile(llvmPath)
	if err != nil {
		return err
	}
	expected := dialectTriple.FindSubmatch(dialect)
	actual := llvmTriple.FindSubmatch(translated)
	if expected == nil || actual == nil || string(expected[1]) != string(actual[1]) {
		return fmt.Errorf("LLVM handoff target triple differs from the selected dialect target")
	}
	layout := dialectLayout.FindSubmatch(dialect)
	var required string
	if layout != nil {
		required = string(layout[1])
	} else {
		required, err = t.TargetDataLayout(string(expected[1]))
		if err != nil {
			return err
		}
	}
	found := appliedDataLayoutPattern.FindSubmatch(translated)
	if found != nil && string(found[1]) != required {
		return fmt.Errorf("LLVM handoff data layout differs from the selected target layout")
	}
	if found == nil {
		translated = append([]byte("target datalayout = \""+required+"\"\n"), translated...)
		if err := os.WriteFile(llvmPath, translated, 0o644); err != nil {
			return err
		}
	}
	translator, err := t.toolPath("mlir-translate")
	if err != nil {
		return err
	}
	verifier := filepath.Join(filepath.Dir(translator), "llc")
	if info, err := os.Stat(verifier); err != nil || info.IsDir() {
		return fmt.Errorf("LLVM handoff requires llc beside the selected mlir-translate")
	}
	// Verification needs no optimization, so llc runs at -O0.
	// Use a fully resolved path so normal fallback lookup cannot select a
	// system verifier with a different LLVM textual IR contract.
	err = t.run(verifier, "-disable-verify=false", "-filetype=null", "-O0", llvmPath, "-o", os.DevNull)
	if err != nil && strings.Contains(err.Error(), "unable to get target for") {
		// This LLVM build has no backend for the selected target. Its IR is
		// still verified, for a backend of the same pointer width that the
		// build has. Code selection of a foreign backend proves nothing about
		// the target and can take minutes for wide integers, so llc stops
		// after its first pass; only object generation needs the target.
		err = t.run(verifier, "-mtriple="+verificationTriple(required), "-disable-verify=false", "-stop-after=pre-isel-intrinsic-lowering", "-O0", llvmPath, "-o", os.DevNull)
	}
	if err != nil {
		return fmt.Errorf("LLVM handoff verification failed: %w", err)
	}
	return nil
}

// verificationTriple names the x86 backend that verifies IR of a target the
// LLVM build cannot generate code for.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§16, 36.
func verificationTriple(layout string) string {
	if strings.Contains(layout, "p:32:") {
		return "i686-unknown-linux-gnu"
	}
	return "x86_64-unknown-linux-gnu"
}
