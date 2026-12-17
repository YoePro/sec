package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

// Real native strings check scalar/UTF-8 byte lengths in order without
// reevaluating the source; exact nested core failure payloads survive lowering.
// Rules: rules/types/contracts.md — §§ 9(4)–(7),13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–15,25,30.
func TestNamedStringLengthContracts(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	fixture := "../../testdata/build/native/named_string_length_contracts.sec"
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "-o", "-")
	if code != 0 {
		t.Fatalf("IR: %d %s", code, stderr)
	}
	for _, want := range []string{"string.rune-len", "string.byte-len", "contract.check", "named.construct-validated"} {
		if !strings.Contains(ir, want) {
			t.Fatalf("missing %s", want)
		}
	}

	for _, target := range []string{"linux-amd64", "linux-armv7"} {
		encoded, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "--target", target, "--json", "-o", "-")
		if code != 0 {
			t.Fatalf("%s IR: %d %s", target, code, stderr)
		}
		module, err := semantic.Deserialize([]byte(encoded))
		if err != nil {
			t.Fatal(err)
		}
		if err = semantic.Verify(module); err != nil {
			t.Fatal(err)
		}
		roundtrip, err := semantic.Serialize(module)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = semantic.Deserialize(roundtrip); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, fn := range module.Functions {
			if fn.Name != "Convert" {
				continue
			}
			found = true
			calls, scalar, bytes := 0, 0, 0
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Kind == semantic.OpDirectCall {
						calls++
					}
					if op.Kind == semantic.OpStringRuneLength {
						scalar++
					}
					if op.Kind == semantic.OpStringByteLength {
						bytes++
					}
				}
			}
			if calls != 1 || scalar != 2 || bytes != 2 {
				t.Fatalf("%s: calls %d, scalar %d, bytes %d", target, calls, scalar, bytes)
			}
		}
		if !found {
			t.Fatal("missing Convert")
		}
	}

	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("native: %v; want 42", err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", fixture, "--target", "linux-armv7", "-o", "-"); code != 0 {
		t.Fatalf("32-bit emission: %d %s", code, stderr)
	}
}
