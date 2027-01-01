package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	mlirtoolchain "sec/internal/mlir"
	"sec/internal/testsupport"
)

const seqCstFixtures = "../../testdata/build/native/atomics/seqcst/"

// seqCstCommand bounds external optimization and litmus runs. A configured
// compiler/optimizer failure is a failure, never an unavailable-test success.
func seqCstCommand(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", filepath.Base(name), err, output)
	}
	return output
}

// seqCstBody finds the matrix with a shared pointer parameter and CAS. Numeric
// backend symbols are intentionally not source identities. Unlike main's local
// invocation, this function cannot be specialized to a private known object.
// Rules: rules/concurrency/concurrency_memory_model.md — §§22,47(1–4).
func seqCstBody(t *testing.T, text string) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	var found string
	for index, line := range lines {
		if !strings.HasPrefix(line, "define ") || !strings.Contains(line, "ptr") {
			continue
		}
		for end := index + 1; end < len(lines); end++ {
			if lines[end] == "}" {
				body := strings.Join(lines[index:end+1], "\n")
				if strings.Contains(body, "cmpxchg ") {
					if found != "" {
						t.Fatal("ambiguous shared operation matrix")
					}
					found = body
				}
				break
			}
		}
	}
	if found == "" {
		t.Fatal("missing shared SeqCst operation matrix")
	}
	return found
}

// assertSeqCstOrders checks the global LLVM ordering contract independently of
// generated symbol names, addresses and physical register choice. Both CAS outcomes
// keep their source order; SeqCst is never weakened to per-thread scope.
// Rules: rules/concurrency/concurrency_memory_model.md — §§22,33,47(4);
// rules/concurrency/atomics.md — §§24,25,47.
func assertSeqCstOrders(t *testing.T, text string) {
	t.Helper()
	body := seqCstBody(t, text)
	patterns := map[string]int{
		`(?m)^.*load atomic .*\bseq_cst\b`:                   2,
		`(?m)^.*store atomic .*\bseq_cst\b`:                  2,
		`(?m)^.*cmpxchg .*\bseq_cst seq_cst\b`:               2,
		`(?m)^.*cmpxchg .*\bmonotonic seq_cst\b`:             1,
		`(?m)^.*cmpxchg .*\bseq_cst monotonic\b`:             1,
		`(?m)^\s*fence (?:syncscope\("system"\) )?seq_cst\b`: 1,
	}
	for _, operation := range []string{"xchg", "add", "sub", "and", "or", "xor"} {
		patterns[`(?m)^.*atomicrmw `+operation+` .*\bseq_cst\b`] = 1
	}
	for pattern, want := range patterns {
		if got := len(regexp.MustCompile(pattern).FindAllString(body, -1)); got != want {
			t.Errorf("%q: %d instructions, want %d\n%s", pattern, got, want, body)
		}
	}
	for _, scope := range regexp.MustCompile(`syncscope\("([^"]*)"\)`).FindAllStringSubmatch(body, -1) {
		if scope[1] != "system" {
			t.Errorf("SeqCst narrowed to %q synchronization scope", scope[1])
		}
	}
}

// seqCstOptimizedMLIR subjects the same canonical pipeline to generic memory
// optimization before atomic lowering. The Sec side-effect model must stop CSE,
// canonicalization or LICM from treating atomics/fences as ordinary pure values.
// Rules: rules/concurrency/concurrency_memory_model.md — §§22,33,47;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — §16.
func seqCstOptimizedMLIR(t *testing.T, target string) string {
	t.Helper()
	secOpt := testsupport.RequireSecMLIROptPath(t)
	text, stderr, status := runCLIForDiagnostics(t, "emit-sec-mlir", seqCstFixtures+"orders.sec", "--target", target, "-o", "-")
	if status != 0 {
		t.Fatalf("emit-sec-mlir (%s): %d %s", target, status, stderr)
	}
	dir := t.TempDir()
	source, lowered, translated := filepath.Join(dir, "source.mlir"), filepath.Join(dir, "lowered.mlir"), filepath.Join(dir, "lowered.ll")
	if err := os.WriteFile(source, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	seqCstCommand(t, secOpt, source, "--canonicalize", "--cse", "--loop-invariant-code-motion", "--sec-lower-atomics", "--canonicalize", "--cse", "--loop-invariant-code-motion", "--sec-lower-to-llvm=entry=", "--verify-each", "-o", lowered)
	if err := mlirtoolchain.NewToolchain("").TranslateToLLVMIR(lowered, translated); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(translated)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// SeqCst operations, explicit/default orders, independent CAS orders and the
// system fence survive both MLIR and LLVM optimization on every represented
// native atomic architecture, independently of the compiler host.
// Rules: rules/concurrency/concurrency_memory_model.md — §§22,33,47(4).
func TestSeqCstOrderPreservation(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	for _, target := range []string{"linux-amd64", "linux-arm64", "linux-armv7"} {
		t.Run(target, func(t *testing.T) {
			text, stderr, status := runCLIForDiagnostics(t, "emit-llvm", seqCstFixtures+"orders.sec", "--target", target, "-o", "-")
			if status != 0 {
				t.Fatalf("emit-llvm: %d %s", status, stderr)
			}
			assertSeqCstOrders(t, text)
			text = seqCstOptimizedMLIR(t, target)
			assertSeqCstOrders(t, text)
			definition, ok := parseCompilerTarget(target)
			if !ok {
				t.Fatal("fixture target unavailable")
			}
			registry, ok := findTargetDefinition(definition)
			if !ok {
				t.Fatal("fixture target unregistered")
			}
			dir := t.TempDir()
			source := filepath.Join(dir, "source.ll")
			if err := os.WriteFile(source, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			for _, optimization := range []string{"-O0", "-O2", "-O3"} {
				output := filepath.Join(dir, optimization+".ll")
				seqCstCommand(t, clang, "-target", registry.LLVMTriple, "-S", "-emit-llvm", optimization, source, "-o", output)
				data, err := os.ReadFile(output)
				if err != nil {
					t.Fatal(err)
				}
				assertSeqCstOrders(t, string(data))
			}
		})
	}
}

// Two different objects share one SeqCst order: the store-buffer (0,0) outcome
// is forbidden for both implicit SeqCst and explicit SeqCst with SeqCst fences.
// Structural checks above establish the mapping; repeated litmus execution is
// additional regression evidence, not an exhaustive proof of all schedules.
// Rules: rules/concurrency/concurrency_memory_model.md — §§22,33,47(4).
func TestSeqCstStoreBufferLitmus(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("pthread litmus executes on linux-amd64")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	text, stderr, status := runCLIForDiagnostics(t, "emit-llvm", seqCstFixtures+"store_buffer.sec", "--target", "linux-amd64", "-o", "-")
	if status != 0 {
		t.Fatalf("emit-llvm: %d %s", status, stderr)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.ll")
	if err := os.WriteFile(source, []byte(strings.ReplaceAll(text, "@main()", "@sec_entry()")), 0600); err != nil {
		t.Fatal(err)
	}
	for _, optimization := range []string{"-O0", "-O2", "-O3"} {
		t.Run(optimization, func(t *testing.T) {
			binary := filepath.Join(dir, optimization)
			seqCstCommand(t, clang, "-target", "x86_64-pc-linux-gnu", optimization, source, seqCstFixtures+"store_buffer.c", "-pthread", "-o", binary)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, binary).CombinedOutput()
			var exit *exec.ExitError
			if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 42 {
				t.Fatalf("SeqCst litmus: %v (%v)\n%s", err, ctx.Err(), output)
			}
		})
	}
}
