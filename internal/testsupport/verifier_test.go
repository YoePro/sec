package testsupport

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestVerifierProcessFixture supplies deliberately misleading verifier outcomes
// to prove the test oracle itself fails closed; it is not a compiler verifier.
// Rules: rules/compiler/compiler_testing.md §§22,53–54.
func TestVerifierProcessFixture(t *testing.T) {
	if len(os.Args) < 2 || !strings.HasPrefix(os.Args[len(os.Args)-1], "verifier-fixture=") {
		return
	}
	mode := strings.TrimPrefix(os.Args[len(os.Args)-1], "verifier-fixture=")
	switch mode {
	case "clean":
		os.Exit(0)
	case "diagnostic":
		fmt.Fprintln(os.Stderr, "fixture:1:1: error: expected invariant")
		os.Exit(1)
	case "success":
		fmt.Fprintln(os.Stderr, "error: expected invariant")
		os.Exit(0)
	case "unrelated":
		fmt.Fprintln(os.Stderr, "error: different invariant")
		os.Exit(1)
	case "stdout":
		fmt.Println("error: expected invariant")
		os.Exit(1)
	case "source-echo":
		fmt.Fprintln(os.Stderr, "error: unrelated\n source text: expected invariant")
		os.Exit(1)
	case "internal-failure":
		fmt.Fprintln(os.Stderr, "error: expected invariant\nLLVM ERROR: verifier invariant failed")
		os.Exit(1)
	case "bad-status":
		fmt.Fprintln(os.Stderr, "error: expected invariant")
		os.Exit(2)
	case "crash":
		fmt.Fprintln(os.Stderr, "error: expected invariant")
		process, _ := os.FindProcess(os.Getpid())
		_ = process.Kill()
	case "timeout":
		fmt.Fprintln(os.Stderr, "error: expected invariant")
		time.Sleep(time.Minute)
	case "overflow":
		fmt.Fprintln(os.Stderr, "error: expected invariant")
		fmt.Fprint(os.Stderr, strings.Repeat("x", 65<<10))
		os.Exit(1)
	}
}

// TestVerifierRejectionOracle rejects every way an invalid-input test could
// accidentally pass without demonstrating the intended controlled diagnostic.
// Rules: rules/compiler/compiler_testing.md §§8,22,43,53–54.
func TestVerifierRejectionOracle(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"diagnostic", "success", "unrelated", "stdout", "source-echo", "bad-status", "internal-failure", "crash", "timeout", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "crash" && runtime.GOOS == "windows" {
				t.Skip("Windows process kill does not expose a distinct Unix signal status")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if mode == "timeout" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
				defer cancel()
			}
			err := CheckVerifierRejection(ctx, executable, []string{"-test.run=^TestVerifierProcessFixture$", "--", "verifier-fixture=" + mode}, "expected invariant")
			if (err == nil) != (mode == "diagnostic") {
				t.Fatalf("mode %s: %v", mode, err)
			}
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := CheckVerifierRejection(ctx, "/nonexistent-sec-verifier", nil, "expected invariant"); err == nil || !strings.Contains(err.Error(), "/nonexistent-sec-verifier") {
		t.Fatal("launch failure counted as rejection")
	}
	if err := CheckVerifierRejection(nil, executable, nil, "expected invariant"); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := CheckVerifierRejection(ctx, executable, nil, ""); err == nil {
		t.Fatal("missing invariant accepted")
	}
}

// TestVerifierRequiresDeadline ensures a broken verifier cannot hang a test
// whose caller forgot to declare a host-side execution bound.
// Rules: rules/compiler/compiler_testing.md §§43,53.
func TestVerifierRequiresDeadline(t *testing.T) {
	if err := CheckVerifierRejection(context.Background(), "unused", nil, "invariant"); err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatal(err)
	}
}

// TestVerifierPositiveOracle checks valid controls through the same bounded
// process gate, including false success with an error or internal-fault marker.
// Rules: rules/compiler/compiler_testing.md §§7,22,53–54.
func TestVerifierPositiveOracle(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"clean", "success", "diagnostic", "internal-failure"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := CheckVerifierAcceptance(ctx, executable, []string{"-test.run=^TestVerifierProcessFixture$", "--", "verifier-fixture=" + mode})
		cancel()
		if (err == nil) != (mode == "clean") {
			t.Fatalf("mode %s: %v", mode, err)
		}
	}
}
