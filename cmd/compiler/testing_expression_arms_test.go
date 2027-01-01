package main

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"runtime"
	"testing"

	"sec/internal/testsupport"
)

// TestSecTestExpressionArms runs direct and value-producing match arms through
// the native harness. Invocation outcomes, monotonic failure and exactly-once
// deferred records must match block calls, including a nested child boundary.
// Rules: rules/tooling/testing.md — §§ 9.5–9.6, 12–14, 21–22, 31–33;
// rules/control-flow/flowcontrol_match.md — §§ 18–21.
func TestSecTestExpressionArms(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux/amd64 native execution")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	stdout, stderr, status := runCLIForDiagnostics(t, "test", "--json", "../../testdata/tooling/testing_expression_arms/expression_test.sec")
	if status != testExitTestFailure {
		t.Fatalf("status %d, want controlled test failure\n%s\n%s", status, stdout, stderr)
	}
	var report testRunReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	want := testRunSummary{Selected: 11, Passed: 4, Failed: 5, Skipped: 2}
	if report.Summary != want || len(report.Modules) != 1 || !report.Modules[0].Compiled {
		t.Fatalf("wrong native outcomes: %+v\n%s", report.Summary, stdout)
	}
	results := map[string]testResult{}
	for _, result := range report.Modules[0].Tests {
		if _, duplicate := results[result.Name]; duplicate {
			t.Fatal("duplicate native test", result.Name)
		}
		results[result.Name] = result
	}
	for name, wantStatus := range map[string]testStatus{
		"terminal pass arm":                testPassed,
		"terminal fail arm":                testFailed,
		"terminal skip arm":                testSkipped,
		"value match pass arm":             testPassed,
		"value match fail arm":             testFailed,
		"value match skip arm":             testSkipped,
		"nonterminal expression arm":       testPassed,
		"failure survives expression pass": testFailed,
		"failure survives expression skip": testFailed,
		"subtest arm ends only child":      testFailed,
		"ordinary value arm still merges":  testPassed,
	} {
		result, found := results[name]
		if !found || result.Status != wantStatus {
			t.Errorf("%s: %+v, want %s", name, result, wantStatus)
		}
		logs := []string{"arm cleanup"}
		switch name {
		case "nonterminal expression arm":
			logs = []string{"continued"}
		case "subtest arm ends only child":
			logs = []string{"parent continued"}
		}
		if !reflect.DeepEqual(result.Logs, logs) {
			t.Errorf("%s cleanup/continuation: %v, want %v", name, result.Logs, logs)
		}
		if wantStatus == testFailed && name != "subtest arm ends only child" && len(result.Failures) != 1 {
			t.Errorf("%s failure recorded %d times", name, len(result.Failures))
		}
	}
	parent := results["subtest arm ends only child"]
	if len(parent.Subtests) != 1 || len(parent.Failures) != 0 {
		t.Fatalf("lost child invocation: %+v", parent)
	}
	child := parent.Subtests[0]
	if child.Status != testFailed || len(child.Failures) != 1 || !reflect.DeepEqual(child.Logs, []string{"child cleanup"}) {
		t.Fatalf("child outcome/cleanup escaped its boundary: %+v", child)
	}
	for name, message := range map[string]string{
		"terminal fail arm":                "expected expression-arm failure",
		"value match fail arm":             "expected value-arm failure",
		"failure survives expression pass": "earlier failure",
		"failure survives expression skip": "earlier failure",
	} {
		result := results[name]
		if len(result.Failures) != 1 || result.Failures[0].Message != message {
			t.Errorf("%s lost failure message: %+v", name, result)
		}
	}
}
