package mlir

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sec/internal/diagnostics"
)

const defaultBuildBin = "~/mlir/llvm-project/build/bin"

type Toolchain struct {
	BinDir  string
	Timeout time.Duration
}

func NewToolchain(binDir string) Toolchain {
	if binDir == "" {
		binDir = os.Getenv("SEC_MLIR_BIN")
	}
	if binDir == "" {
		binDir = defaultBuildBin
	}
	return Toolchain{
		BinDir:  expandHome(binDir),
		Timeout: 30 * time.Second,
	}
}

// TranslateToLLVMIR translates and verifies the selected target module, then
// atomically publishes it without changing previous output on failure.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§16–18,34,36.
func (t Toolchain) TranslateToLLVMIR(mlirPath string, llvmPath string) error {
	file, err := os.CreateTemp(filepath.Dir(llvmPath), ".sec-llvm-*.ll")
	if err != nil {
		return err
	}
	candidate := file.Name()
	defer os.Remove(candidate)
	if err := file.Close(); err != nil {
		return err
	}
	args := []string{"--mlir-to-llvmir", mlirPath, "-o", candidate}
	if err := t.run("mlir-translate", args...); err != nil {
		return err
	}
	if err := nameLLVMModule(mlirPath, candidate); err != nil {
		return err
	}
	if err := t.verifyTranslatedLLVM(mlirPath, candidate); err != nil {
		return err
	}
	return os.Rename(candidate, llvmPath)
}

// nameLLVMModule gives translated LLVM IR the Sec module identity that the
// lowering left as the LLVM dialect module's symbol name: mlir-translate
// always writes the fixed `LLVMDialectModule`, so every object of a
// multi-module program would otherwise carry the same ModuleID and
// source_filename (compiler_pipeline.md § 86). A module without a plain
// symbol name keeps the translator's spelling.
func nameLLVMModule(mlirPath string, llvmPath string) error {
	mlirText, err := os.ReadFile(mlirPath)
	if err != nil {
		return err
	}
	match := llvmDialectModuleName.FindSubmatch(mlirText)
	if match == nil {
		return nil
	}
	name := string(match[1])
	if len(match[2]) != 0 {
		name = string(match[2])
	}
	if strings.ContainsAny(name, "\"\\'\n") {
		return nil
	}
	llvmText, err := os.ReadFile(llvmPath)
	if err != nil {
		return err
	}
	text := strings.Replace(string(llvmText), "; ModuleID = 'LLVMDialectModule'", "; ModuleID = '"+name+"'", 1)
	text = strings.Replace(text, `source_filename = "LLVMDialectModule"`, `source_filename = "`+name+`"`, 1)
	return os.WriteFile(llvmPath, []byte(text), 0o644)
}

var llvmDialectModuleName = regexp.MustCompile(`(?m)^module @(?:([A-Za-z_][A-Za-z0-9_.$:/-]*)|"([^"\\]*)")`)

// CompileObject compiles LLVM IR to a target object with the llc of the same
// LLVM build as mlir-translate. Textual LLVM IR is version-specific, so it
// never crosses into a differently versioned tool; the system C driver only
// links the object (position-independent, for default PIE links).
// processor holds the plan's options for its CPU (layout.CPUModel.Codegen).
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§17–18,34,36,40;
// rules/platform/platform_model.md § 6.
func (t Toolchain) CompileObject(llvmPath string, objectPath string, triple string, processor ...string) error {
	llc, err := t.matchingLLVMCodegen()
	if err != nil {
		return err
	}
	source, err := os.ReadFile(llvmPath)
	if err != nil {
		return err
	}
	if declared := llvmTriple.FindSubmatch(source); declared == nil || string(declared[1]) != triple {
		return fmt.Errorf("LLVM object target differs from the translated module target")
	}
	// Publish only an inspected object; leave any previous successful output
	// intact on tool failure, malformed output or an incompatible target.
	file, err := os.CreateTemp(filepath.Dir(objectPath), ".sec-object-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return err
	}
	args := append([]string{"-filetype=obj", "-relocation-model=pic", "-mtriple=" + triple}, processor...)
	args = append(args, llvmPath, "-o", file.Name())
	if err := t.run(llc, args...); err != nil {
		if lacksTarget(err) {
			return diagnostics.PlatformErrorf(diagnostics.MissingToolchainSupport, "%s cannot generate code for %s; use an LLVM built with that target", llc, triple)
		}
		return t.locateAssembly(err, llc, llvmPath, processor...)
	}
	if err := verifyTargetObject(file.Name(), triple); err != nil {
		return err
	}
	return os.Rename(file.Name(), objectPath)
}

// VerifySec parses and verifies Sec-dialect MLIR with the Sec-aware driver.
func (t Toolchain) VerifySec(mlirPath string) error {
	args := append([]string{mlirPath}, secVerificationPasses...)
	args = append(args, "-o", os.DevNull)
	return t.run("sec-mlir-opt", args...)
}

// VerifySecInspection runs the Sec dialect checks plus the schema-11 Place,
// reference-guard and borrow-semantics verifiers that the emit-sec-mlir
// inspection boundary requires before it publishes P15 output (MD-086 § 5).
func (t Toolchain) VerifySecInspection(mlirPath string) error {
	args := append([]string{mlirPath}, secVerificationPasses...)
	args = append(args, secReferenceVerificationPasses...)
	args = append(args, "-o", os.DevNull)
	return t.run("sec-mlir-opt", args...)
}

// secReferenceVerificationPasses check Place and direct-reference facts.
var secReferenceVerificationPasses = []string{
	"--sec-verify-slice-guards", "--sec-verify-places",
	"--sec-verify-reference-guards",
	"--sec-verify-borrow-semantics",
	"--sec-verify-cleanups",
	"--sec-verify-destruction-plans",
	"--sec-verify-ownership",
	// P18 §§ 37, 63–67, 128–130: the dynamic-array growth protocol.
	"--sec-verify-dynamic-arrays",
	"--sec-verify-storage-transitions",
}

// secVerificationPasses are the Sec dialect proof checks every emission and
// lowering runs before trusting the module.
var secVerificationPasses = []string{
	"--sec-verify-checked-integer-guards",
	"--sec-verify-result-guards",
	"--sec-verify-try-handlers",
	"--sec-verify-union-guards",
	"--sec-verify-match-cfg",
	// P20 §§ 41, 44–56, 81: exact classification, success-only candidates
	// and ordered ConversionError reasons.
	"--sec-verify-numeric-conversions",
	// P23 § 36: literal UTF-8, string value provenance and byte/rune units;
	// the selected context and try-failure polarity of each materialization.
	"--sec-verify-strings",
	"--sec-verify-string-materialization",
	// P24 §§ 40-41: resolved layout arithmetic and complete, type-exact
	// #sec.layout references (schema 20).
	"--sec-verify-resolved-layouts",
	// P24 §§ 42-43: guarded representation projections and the discharge
	// record of every erased obligation.
	"--sec-verify-representation-lowering",
	"--sec-verify-layout-obligations",
	// P26 §§ 42-46: representation policy, descriptor words and the validity
	// discharge of every reference use.
	"--sec-verify-physical-references",
	"--sec-verify-physical-descriptors",
	"--sec-verify-reference-discharges",
	// P25 §§ 43, 45-46: call plans against layouts, resources and
	// fingerprints; foreign legality; one signature per callable (schema 21).
	"--sec-verify-call-abi-plans",
	"--sec-verify-ffi-boundaries",
	"--sec-verify-abi-compatibility",
	// P21 § 33 and MD-049 § 44(2): no binary-float route or lost decimal
	// kind, fixed-scale values on their grid, success-only decimal
	// candidates and ordered ConversionError reasons.
	"--sec-verify-decimal-values",
	"--sec-verify-decimal-guards",
	"--sec-verify-decimal-conversions",
	// P22 § 26: schema-18 contract plans, check polarity and payloads,
	// ordered success dominance, no unchecked nominal construction.
	"--sec-verify-named-contracts",
}

// LowerSecToLLVM verifies Sec-dialect MLIR and lowers it through standard
// MLIR to the LLVM dialect: the single compilation track. A non-empty entry
// names the Sec function identity of the command entry and generates the
// hosted startup adapter; an empty entry lowers a module without one.
//
// Rules:
//   - rules/compiler/compiler_pipeline.md — §§ 32–34 staged lowering
//   - rules/compiler/initialization.md — §§ 21, 28 command entry adapter
func (t Toolchain) LowerSecToLLVM(secPath string, llvmDialectPath string, entry string) error {
	args := append([]string{secPath}, secVerificationPasses...)
	args = append(args, "--sec-lower-to-llvm=entry="+entry, "-o", llvmDialectPath)
	err := t.run("sec-mlir-opt", args...)
	if err == nil {
		return nil
	}
	if limits := loweringCapabilityErrors(strings.TrimPrefix(err.Error(), "sec-mlir-opt failed: ")); len(limits) > 0 {
		return errors.Join(limits...)
	}
	return err
}

// LowerSecTestHarnessToLLVM lowers a TestCompilationPlan artifact: instead of a
// command entry, sec-lower-test-harness generates the static harness `main`
// and the hosted test-event transport (testing.md §§ 32, 35.4, 36).
func (t Toolchain) LowerSecTestHarnessToLLVM(secPath string, llvmDialectPath string) error {
	return t.LowerSecTestPlanModuleToLLVM(secPath, llvmDialectPath, TestHarnessRole{TestCount: -1})
}

// TestHarnessRole places one module in the single harness of a multi-module
// test plan (testing.md §§ 26.3, 32): a module with Runner lowers its test
// entries to that public runner function; the module without one generates
// main, which reports TestCount tests (-1: its own entries), runs its own
// entries and then calls Runners in plan order.
type TestHarnessRole struct {
	Runner    string
	Runners   []string
	TestCount int
}

// LowerSecTestPlanModuleToLLVM lowers one module of a test plan artifact in
// the given harness role.
func (t Toolchain) LowerSecTestPlanModuleToLLVM(secPath string, llvmDialectPath string, role TestHarnessRole) error {
	args := append([]string{secPath}, secVerificationPasses...)
	pipeline := "--sec-lower-to-llvm=test-harness=true"
	if role.Runner != "" {
		pipeline += " test-runner=" + role.Runner
	}
	if len(role.Runners) > 0 {
		pipeline += " test-runners=" + strings.Join(role.Runners, ",")
	}
	if role.TestCount >= 0 {
		pipeline += fmt.Sprintf(" test-count=%d", role.TestCount)
	}
	args = append(args, pipeline, "-o", llvmDialectPath)
	err := t.run("sec-mlir-opt", args...)
	if err == nil {
		return nil
	}
	if limits := loweringCapabilityErrors(strings.TrimPrefix(err.Error(), "sec-mlir-opt failed: ")); len(limits) > 0 {
		return errors.Join(limits...)
	}
	return err
}

// LoweringCapabilityError is a construct the Sec MLIR -> LLVM track reported
// it does not lower yet: an implementation capability limit, not a source
// error (rules/compiler/compiler_pipeline.md — §32(2–4)).
type LoweringCapabilityError struct {
	Feature      string
	File         string
	Line, Column int
}

func (e *LoweringCapabilityError) Error() string {
	return fmt.Sprintf("the Sec MLIR -> LLVM track does not lower %s yet at %s:%d:%d", e.Feature, e.File, e.Line, e.Column)
}

func (e *LoweringCapabilityError) ImplementationCapability() diagnostics.ImplementationCapability {
	return diagnostics.ImplementationCapability{Feature: e.Feature, Boundary: "Sec MLIR to LLVM lowering", File: e.File, Line: e.Line, Column: e.Column}
}

// loweringCapabilityPattern matches only the fixed capability diagnostics of
// the track's gates (sec-check-lowering-support, sec-finalize-for-llvm),
// accepting both the categorized and historical spellings. Source coordinates
// are retained independently of the optional capability category.
var loweringCapabilityPattern = regexp.MustCompile(`(?m)^(.+?):(\d+):(\d+): error: (?:\[unsupported-lowering\] )?the Sec MLIR -> LLVM track does not lower (.+) yet$`)

func loweringCapabilityErrors(output string) []error {
	limits := []error{}
	for _, match := range loweringCapabilityPattern.FindAllStringSubmatch(output, -1) {
		line, _ := strconv.Atoi(match[2])
		column, _ := strconv.Atoi(match[3])
		limits = append(limits, &LoweringCapabilityError{Feature: match[4], File: match[1], Line: line, Column: column})
	}
	return limits
}

func (t Toolchain) run(tool string, args ...string) error {
	path, err := t.toolPath(tool)
	if err != nil {
		return err
	}
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%s timed out", tool)
		}
		if stderr.Len() > 0 {
			return fmt.Errorf("%s failed: %s", tool, stderr.String())
		}
		return fmt.Errorf("%s failed: %w", tool, err)
	}
	return nil
}

func (t Toolchain) toolPath(name string) (string, error) {
	if filepath.IsAbs(name) {
		return name, nil
	}
	if t.BinDir != "" {
		path := filepath.Join(t.BinDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	// sec-mlir-opt lives in the Sec MLIR build while mlir-translate comes
	// from the LLVM/MLIR build, so the default build directory is a fallback.
	if fallback := expandHome(defaultBuildBin); fallback != t.BinDir {
		path := filepath.Join(fallback, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", diagnostics.PlatformErrorf(diagnostics.MissingToolchainSupport, "%s not found; set SEC_MLIR_BIN or pass --mlir-bin", name)
	}
	return path, nil
}

// lacksTarget reports whether llc failed because it was built without the
// target's code generator.
// Rules: rules/platform/platform_model.md — §§ 15, 24.
func lacksTarget(err error) bool {
	return err != nil && strings.Contains(err.Error(), "unable to get target for")
}

func expandHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if len(path) > 2 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}
