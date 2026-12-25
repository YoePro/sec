package testsupport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMutationFailureProcess supplies a real normally unsuccessful process for
// protocol self-tests, without depending on a compiler or ambient failure.
// Rules: rules/compiler/compiler_testing.md sections 53-54,58.
func TestMutationFailureProcess(t *testing.T) {
	if os.Getenv("SEC_MUTATION_FAILURE_HELPER") == "1" {
		os.Exit(1)
	}
}

// TestImplementationMutationClassification rejects misleading output, skipped
// tests, unrelated failures, crashes and absent/contradictory execution evidence.
// Rules: rules/compiler/compiler_testing.md sections 53-54,56-58.
func TestImplementationMutationClassification(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMutationFailureProcess$")
	cmd.Env = append(os.Environ(), "SEC_MUTATION_FAILURE_HELPER=1")
	failed := cmd.Run()
	if failed == nil {
		t.Fatal("failure control did not fail")
	}
	m := GoImplementationMutation{Package: "./internal/probe", Test: "TestProbe", Assertion: "semantic assertion"}
	for _, test := range []struct {
		name, action, output string
		runErr               error
		want                 MutationOutcome
	}{
		{"killed", "fail", "semantic assertion", failed, MutationKilled},
		{"survived", "pass", "--- FAIL: TestProbe semantic assertion", nil, MutationSurvived},
		{"skip", "skip", "semantic assertion", nil, MutationInfrastructureFailure},
		{"unrelated assertion", "fail", "different assertion", failed, MutationInfrastructureFailure},
		{"false failure", "fail", "semantic assertion", nil, MutationInfrastructureFailure},
		{"bad exit", "pass", "semantic assertion", failed, MutationInfrastructureFailure},
		{"panic", "fail", "panic: semantic assertion", failed, MutationInfrastructureFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stream strings.Builder
			encoder := json.NewEncoder(&stream)
			for _, event := range []map[string]string{{"Action": "run", "Package": m.Package, "Test": m.Test}, {"Action": "output", "Package": m.Package, "Test": m.Test, "Output": test.output}, {"Action": test.action, "Package": m.Package, "Test": m.Test}} {
				if err := encoder.Encode(event); err != nil {
					t.Fatal(err)
				}
			}
			packageAction := "pass"
			if test.runErr != nil {
				packageAction = "fail"
			}
			if err := encoder.Encode(map[string]string{"Action": packageAction, "Package": m.Package}); err != nil {
				t.Fatal(err)
			}
			if got := classifyMutationTest([]byte(stream.String()), test.runErr, m); got.outcome != test.want {
				t.Fatal(got)
			}
		})
	}
	for _, data := range []string{"", "semantic assertion", `{"Action":"fail","Package":"foreign","Test":"TestProbe"}`, `{"Action":"output","Package":"./internal/probe","Test":"Other","Output":"semantic assertion"}`} {
		if got := classifyMutationTest([]byte(data), failed, m); got.outcome != MutationInfrastructureFailure {
			t.Fatal("bad evidence certified", got)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := runMutationTest(ctx, t.TempDir(), t.TempDir(), os.Args[0], time.Second, m, ""); got.outcome != MutationTimedOut {
		t.Fatal("cancelled execution became detection evidence", got)
	}
}

// TestGoImplementationMutationRunner executes real compile/overlay/test stages
// against an independently authored tiny module. Optional native Go work is
// explicit; a skipped integration never counts as campaign conformance.
// Rules: rules/compiler/compiler_testing.md sections 37-38,53-54,56-58,61.
func TestGoImplementationMutationRunner(t *testing.T) {
	if os.Getenv("SEC_GO_MUTATION_SELFTEST") != "1" || !mutationProcessIsolationAvailable() {
		t.Skip("set SEC_GO_MUTATION_SELFTEST=1 on a supported host for real Go-overlay self-tests")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for file, data := range map[string]string{
		"go.mod":                  "module mutationfixture\n\ngo 1.25\n",
		"internal/probe/value.go": "package probe\nfunc Value() int { return 7 }\n",
		"internal/empty/value.go": "package empty\nfunc Value() int { return 7 }\n",
		"internal/probe/value_test.go": `package probe
import "testing"
func TestProbe(t *testing.T) {
 if Value() != 7 { t.Fatalf("semantic assertion: expected seven, got %d", Value()) }
}
func TestSkip(t *testing.T) { t.Skip("not evidence") }
`,
	} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	base := GoImplementationMutation{ID: "detect", Contract: "independent seven oracle", File: "internal/probe/value.go", Before: "return 7", After: "return 8", Package: "./internal/probe", Test: "TestProbe", Assertion: "semantic assertion: expected seven"}
	survivor, invalid, skipped, unrelated, noTests := base, base, base, base, base
	survivor.ID, survivor.After = "survive", "return (7)"
	invalid.ID, invalid.After = "unbuildable", "return undefinedValue"
	skipped.ID, skipped.Test = "skip", "TestSkip"
	unrelated.ID, unrelated.Assertion = "unrelated", "unrelated assertion"
	noTests.ID, noTests.File, noTests.Package = "no-tests", "internal/empty/value.go", "./internal/empty"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	results, err := RunGoImplementationMutations(ctx, root, goTool, time.Minute, []GoImplementationMutation{base, survivor, invalid, skipped, unrelated, noTests})
	if err != nil {
		t.Fatal(err)
	}
	want := []MutationOutcome{MutationKilled, MutationSurvived, MutationUnbuildable, MutationInfrastructureFailure, MutationInfrastructureFailure, MutationInfrastructureFailure}
	for index, result := range results {
		if result.Outcome != want[index] || result.RunIdentity == "" || result.Evidence == "" {
			t.Fatalf("%d: %+v", index, result)
		}
		if result.BaselinePassed != (index != 3 && index != 5) {
			t.Fatalf("%d: baseline evidence is wrong: %+v", index, result)
		}
	}
	report, err := AuditMutationResults(results)
	if err != nil || len(report.NeedsReview) != 1 || report.NeedsReview[0] != "survive" || len(report.Inconclusive) != 4 {
		t.Fatal(report, err)
	}
	actual, err := os.ReadFile(filepath.Join(root, "internal/probe/value.go"))
	if err != nil || string(actual) != "package probe\nfunc Value() int { return 7 }\n" {
		t.Fatal("shared source changed", string(actual), err)
	}
	stale := base
	stale.Before = "missing site"
	if results, err := RunGoImplementationMutations(ctx, root, goTool, time.Minute, []GoImplementationMutation{stale}); err == nil || results != nil {
		t.Fatal("stale mutation exposed partial evidence", results, err)
	}
}

// TestImplementationMutationCampaign is the separately scheduled production
// implementation campaign, not a mutation of invalid input IR or test oracles.
// Rules: rules/compiler/compiler_testing.md sections 53-54,56-58.
func TestImplementationMutationCampaign(t *testing.T) {
	if os.Getenv("SEC_MUTATION_CAMPAIGN") != "1" || !mutationProcessIsolationAvailable() {
		t.Skip("set SEC_MUTATION_CAMPAIGN=1 on a supported host to run implementation mutations")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cases := []GoImplementationMutation{
		{ID: "layout.omit-padding", Contract: "rules/memory/layout.md sections 7-9", File: "internal/layout/size_arithmetic.go", Before: `new(big.Int).Add(offset, padding)`, After: `new(big.Int).Sub(offset, padding)`, Package: "./internal/layout", Test: "TestSizeArithmeticExactResults/padding", Assertion: `want 24`},
		{ID: "link.accept-empty-artifact", Contract: "rules/compiler/linking.md sections 50-51,64", File: "internal/linking/driver.go", Before: `!info.Mode().IsRegular() || info.Size() == 0`, After: `!info.Mode().IsRegular()`, Package: "./internal/linking", Test: "TestLinkFailureClassesAndPublication/empty", Assertion: `driver_test.go:.*<nil>`},
		{ID: "verifier.bypass-admission", Contract: "rules/compiler/semantic_ir.md sections 96-97", File: "internal/ir/semantic/verifier.go", Before: `return VerifyGenericClosure(module)`, After: `return nil`, Package: "./internal/ir/semantic", Test: "TestNegativeVerifierContract/operand-type", Assertion: `expected controlled.*branch condition is not bool.*rejection`},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	results, err := RunGoImplementationMutations(ctx, root, goTool, 3*time.Minute, cases)
	if err != nil {
		t.Fatal(err)
	}
	report, err := AuditMutationResults(results)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range report.Results {
		t.Logf("%s: %s (%s)", result.ID, result.Outcome, result.Evidence)
		if result.Outcome != MutationKilled {
			t.Error(fmt.Sprintf("implementation fault %s not proven detected: %+v", result.ID, result))
		}
	}
}
