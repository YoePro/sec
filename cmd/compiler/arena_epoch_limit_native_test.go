package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	secmlir "sec/internal/mlir"
	"sec/internal/testsupport"
)

const arenaEpochLimitFixture = "../../testdata/build/native/arena_epoch_limit.sec"

// emitArenaEpochLimit returns the LLVM IR of the fixture for target.
func emitArenaEpochLimit(t *testing.T, target string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "limit.ll")
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", arenaEpochLimitFixture, "--target", target, "-o", path); code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// llvmFunction returns the definition of one function in LLVM IR.
func llvmFunction(t *testing.T, text, name string) string {
	t.Helper()
	body := regexp.MustCompile(`(?ms)^define [^\n]*@` + name + `\(.*?^}`).FindString(text)
	if body == "" {
		t.Fatalf("no definition of %s", name)
	}
	return body
}

// TestArenaEpochLimitRuns executes the end of the epoch range. The start
// epoch of the emitted program is lowered to one below the maximum: one Reset
// then succeeds, allocation at the maximum works, HasResetHeadroom is false,
// and the next Reset is the panic endpoint, for a fixed and a growable Arena.
// Rules: rules/memory/arena.md — §§ 38(8), 39-40, 42(5), 132(4);
// rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 11, 19.
func TestArenaEpochLimitRuns(t *testing.T) {
	bin := filepath.Dir(testsupport.RequireSecMLIROptPath(t))
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, arenaEpochLimitFixture); !errors.As(err, &exit) || exit.ExitCode() != 4 {
		t.Fatalf("ordinary start epoch: %v, want status 4", err)
	}
	text := emitArenaEpochLimit(t, "linux-amd64")
	started := 0
	for _, name := range []string{"__sec_arena_owned_create", "__sec_arena_owned_new"} {
		body := llvmFunction(t, text, name)
		started += strings.Count(body, "store i64 0, ptr")
		text = strings.Replace(text, body, strings.ReplaceAll(body, "store i64 0, ptr", "store i64 -2, ptr"), 1)
	}
	if started != 2 {
		t.Fatalf("found %d start epochs, want 2", started)
	}
	base := filepath.Join(t.TempDir(), "limit")
	if err := os.WriteFile(base+".ll", []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := secmlir.NewToolchain(bin).CompileObject(base+".ll", base+".o", "x86_64-pc-linux-gnu"); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("clang", base+".o", "-o", base, "-lm").CombinedOutput(); err != nil {
		t.Fatalf("link: %v\n%s", err, output)
	}
	if err := exec.Command(base).Run(); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("Reset at the maximal epoch: %v, want the panic endpoint", err)
	}
}

// TestArenaEpochAdvanceIsFullWidth checks the lowered Reset on a 32-bit and a
// 64-bit target: the epoch is tested and advanced as 64 bits, and the test
// precedes every write of the transition.
// Rules: rules/memory/arena.md — §§ 38(8), 39-40; rules/memory/reference_model.md — § 33;
// rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 11, 19.
func TestArenaEpochAdvanceIsFullWidth(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, target := range []string{"linux-amd64", "linux-armv7"} {
		body := llvmFunction(t, emitArenaEpochLimit(t, target), "__sec_arena_owned_reset")
		at := func(pattern string) int {
			found := regexp.MustCompile(pattern).FindStringIndex(body)
			if found == nil {
				t.Fatalf("%s: no %q in\n%s", target, pattern, body)
			}
			return found[0]
		}
		test, trap, advance, write := at(`icmp eq i64 %\d+, -1`), at(`call void @llvm.trap`), at(`add i64 %\d+, 1`), at(`\n  store `)
		if !(test < trap && trap < advance && advance < write) {
			t.Errorf("%s: the exhaustion test does not precede the transition\n%s", target, body)
		}
		if regexp.MustCompile(`(?s)@llvm.trap\(\)\s+br `).MatchString(body) {
			t.Errorf("%s: the exhausted edge continues", target)
		}
	}
}
