package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/mlir"
	"sec/internal/testsupport"
)

// thirtyTwoBitStart is the freestanding i386 entry of a retargeted program:
// it calls main and exits with its status through the Linux i386 system
// call, so the program needs neither a C runtime nor crt files.
const thirtyTwoBitStart = `	.text
	.globl _start
_start:
	call main
	movl %eax, %ebx
	movl $1, %eax
	int $0x80
`

// thirtyTwoBitToolchain returns the i386 compiler-rt builtins archive used
// to link retargeted programs, or skips the test when this host cannot
// build and execute i386 programs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 21–22.
func thirtyTwoBitToolchain(t *testing.T) string {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("i386 execution needs a linux/amd64 host")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("ld.lld unavailable")
	}
	output, err := exec.Command("clang", "--target=i686-pc-linux-gnu", "--rtlib=compiler-rt", "-print-libgcc-file-name").Output()
	builtins := strings.TrimSpace(string(output))
	if err != nil {
		t.Skip("clang cannot name the i386 compiler-rt builtins")
	}
	if _, err := os.Stat(builtins); err != nil {
		t.Skipf("i386 compiler-rt builtins unavailable: %s", builtins)
	}
	return builtins
}

// runThirtyTwoBitProgram lowers source for the 32-bit linux-armv7 plan and
// executes that LLVM module on i386: its armv7 data layout is dropped and its
// triple replaced; the llc of the MLIR build compiles it (its
// textual IR is version-specific) and the system clang links it
// freestanding with the i386 compiler-rt builtins (64-bit division and
// multiplication libcalls). support names further files to link.
// The program therefore runs the 32-bit plan's decimal code, with its
// wide coefficient arithmetic split into 32-bit registers.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 21–22;
// rules/memory/layout.md — § 19.
func runThirtyTwoBitProgram(t *testing.T, builtins, source string, support ...string) error {
	t.Helper()
	module, diagnosis, code := runCLIWithTestHeap(t, "linux-armv7", "emit-llvm", source, "--target", "linux-armv7", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm %s for linux-armv7: %d %s", source, code, diagnosis)
	}
	if !strings.Contains(module, `target triple = "armv7-unknown-linux-gnueabihf"`) {
		t.Fatalf("%s: the 32-bit plan module must carry the armv7 triple:\n%.2000s", source, module)
	}
	directory := t.TempDir()
	retargeted := strings.Replace(module, `target triple = "armv7-unknown-linux-gnueabihf"`, `target triple = "i686-pc-linux-gnu"`, 1)
	if start := strings.Index(retargeted, "target datalayout"); start >= 0 {
		end := start + strings.IndexByte(retargeted[start:], '\n') + 1
		retargeted = retargeted[:start] + retargeted[end:]
	}
	moduleFile := filepath.Join(directory, "program.ll")
	startFile := filepath.Join(directory, "start.s")
	program := filepath.Join(directory, "program")
	if err := os.WriteFile(moduleFile, []byte(retargeted), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(startFile, []byte(thirtyTwoBitStart), 0o600); err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(directory, "program.o")
	toolchain := mlir.NewToolchain("")
	// Wide (i256/i512) coefficient arithmetic expands into many 32-bit
	// operations, so llc needs longer than its default.
	toolchain.Timeout = 5 * time.Minute
	if err := toolchain.CompileObject(moduleFile, object, "i686-pc-linux-gnu"); err != nil {
		t.Fatalf("llc %s for i386: %v", source, err)
	}
	arguments := append([]string{"--target=i686-pc-linux-gnu", "-fuse-ld=lld", "-nostdlib", "-static", startFile, object, builtins, "-o", program}, support...)
	link := exec.Command("clang", arguments...)
	if output, err := link.CombinedOutput(); err != nil {
		t.Fatalf("link %s for i386: %v\n%s", source, err, output)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, program).Run()
}

// slowThirtyTwoBitFixtures need minutes each in llc, so they have a test of
// their own and the others keep to a normal time limit.
var slowThirtyTwoBitFixtures = map[string]bool{"decimal_values": true, "decimal_operator_matrix": true, "decimal_float_conversions": true}

// runThirtyTwoBitFixture runs one native decimal fixture, which exits 42.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 21–22.
func runThirtyTwoBitFixture(t *testing.T, builtins, fixture string) {
	t.Helper()
	err := runThirtyTwoBitProgram(t, builtins, "../../testdata/build/native/"+fixture+".sec")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("32-bit status = %v, want 42 (another status names the failing case)", err)
	}
}

// The fixtures TestDecimalFixturesRunOnThirtyTwoBitPlan leaves out for time.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 16–17, 21–22.
func TestSlowDecimalFixturesRunOnThirtyTwoBitPlan(t *testing.T) {
	builtins := thirtyTwoBitToolchain(t)
	for fixture := range slowThirtyTwoBitFixtures {
		t.Run(fixture, func(t *testing.T) { runThirtyTwoBitFixture(t, builtins, fixture) })
	}
}

// DEC-22 on a 32-bit plan: every native decimal fixture, lowered for the
// 32-bit linux-armv7 plan and executed on i386, reaches the same values,
// scales and errors as on the 64-bit host (each exits 42), and the decimal
// failures without try reach the panic endpoint there too.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 16–17, 21–22;
// rules/types/types.md — "Decimal scale"; rules/foundations/operators.md — §§ 27-28.
func TestDecimalFixturesRunOnThirtyTwoBitPlan(t *testing.T) {
	builtins := thirtyTwoBitToolchain(t)
	for _, fixture := range decimalNativeFixtures {
		if slowThirtyTwoBitFixtures[fixture] {
			continue
		}
		t.Run(fixture, func(t *testing.T) {
			runThirtyTwoBitFixture(t, builtins, fixture)
		})
	}
	for name, expression := range decimalFailureExpressions {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "failure.sec")
			if err := os.WriteFile(source, []byte(decimalFailureProgram(expression)), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runThirtyTwoBitProgram(t, builtins, source)
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() >= 0 && exit.ExitCode() <= 1 {
				t.Fatalf("32-bit status = %v, want the panic endpoint", err)
			}
		})
	}
}

// The P21 § 38 integer conversion matrix agrees with the big.Rat oracle on
// the 32-bit plan as on the 64-bit host: integers of 8 to 256 bits (int and
// uint at the plan's 32 bits) into decimal and decimal128 and back, exact
// and by each RoundingMode.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 23, 38;
// rules/types/types.md — § 25.3; rules/types/units.md — § 30.
func TestDecimalIntegerConversionsMatchOracleOnThirtyTwoBitPlan(t *testing.T) {
	builtins := thirtyTwoBitToolchain(t)
	for _, width := range []struct {
		bits     int
		typeName string
	}{{64, "decimal"}, {128, "decimal128"}} {
		cases := decimalConversionCases(width.bits, 32, int64(width.bits)*7919)
		for start := 0; start < len(cases); start += 250 {
			chunk := cases[start:min(start+250, len(cases))]
			source := filepath.Join(t.TempDir(), "conversions.sec")
			if err := os.WriteFile(source, []byte(decimalConversionProgram(width.typeName, width.bits, 32, chunk)), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runThirtyTwoBitProgram(t, builtins, source)
			if err == nil {
				continue
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > len(chunk) {
				t.Fatalf("%s: %v", width.typeName, err)
			}
			test := chunk[exit.ExitCode()-1]
			t.Fatalf("%s: %s disagrees with the oracle on the 32-bit plan (want %s, code %d)", width.typeName, test.call, test.want, test.code)
		}
	}
}
