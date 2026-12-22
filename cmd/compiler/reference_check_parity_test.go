package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestReferenceChecksMatchAnalysis compares, line by line, the validity tests
// `sec analyse` reports with those the build emits. The build adds one that
// cannot fail: Arena.New writes a non-zero default through its new reference.
// Rules: rules/memory/reference_model.md — §§ 45, 79(1), 79(3);
// rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 45–46.
func TestReferenceChecksMatchAnalysis(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	reported := regexp.MustCompile(`(?m)^  \S+: may-panic-invalid-reference at .*?:(\d+):\d+$`)
	emitted := regexp.MustCompile(`"sec\.fail\.reference_generation".*loc\("[^"]*":(\d+):\d+\)`)
	count := func(pattern *regexp.Regexp, text string) map[string]int {
		lines := map[string]int{}
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			lines[match[1]]++
		}
		return lines
	}
	for _, fixture := range []string{"arena_new_values", "arena-new/main", "arena_reference_rebinding", "arena_epoch_limit", "slice_branches"} {
		path := "../../testdata/build/native/" + fixture + ".sec"
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		analysis, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", path)
		if code != 0 {
			t.Fatalf("%s: analyse %d %s", fixture, code, stderr)
		}
		module, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", path)
		if code != 0 {
			t.Fatalf("%s: emit %d %s", fixture, code, stderr)
		}
		fromAnalysis, fromBuild := count(reported, analysis), count(emitted, module)
		if proven := fixture == "slice_branches"; proven != (len(fromBuild) == 0) {
			t.Errorf("%s: %d lines with a validity test", fixture, len(fromBuild))
		}
		for number, line := range strings.Split(string(source), "\n") {
			key := strconv.Itoa(number + 1)
			extra := fromBuild[key] - fromAnalysis[key]
			if extra != 0 && !(extra == 1 && strings.Contains(line, "arena.New[")) {
				t.Errorf("%s:%s: analysis reports %d validity tests, the build has %d: %s", fixture, key, fromAnalysis[key], fromBuild[key], line)
			}
		}
	}
}
