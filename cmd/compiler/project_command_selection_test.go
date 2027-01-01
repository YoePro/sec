package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestProjectFrontendSelectors exercises the real dispatcher without backend
// tools. A selected file needs its sibling Add; unrelated invalid modules must
// not enter the selected semantic program.
// Rules: rules/tooling/cli.md §§12.2-12.6; compiler_pipeline.md §56.
func TestProjectFrontendSelectors(t *testing.T) {
	root := selectorProject(t)
	t.Chdir(filepath.Join(root, "calc"))
	for _, command := range []string{"check", "analyse"} {
		for _, scope := range [][]string{
			{"--file", "calc/consumer.sec"},
			{"--module", "calc"},
			{"--module", "calc", "--module", "calc", "--file", "calc/consumer.sec"},
			{"--module", "empty"},
		} {
			args := append([]string{command, "--target", "linux-amd64"}, scope...)
			stdout, stderr, status := runCheckWithoutTools(t, args...)
			if status != 0 {
				t.Fatalf("%v: status %d; %s%s", args, status, stdout, stderr)
			}
		}
	}
	stdout, stderr, status := runCheckWithoutTools(t, "analyse", "parameter-usage", "--file", "calc/consumer.sec", "--function", "Sum", "--depth", "standard", "--target", "linux-amd64", "--json")
	var report analysisReportDocument
	if err := json.Unmarshal([]byte(stdout), &report); err != nil || status != 0 {
		t.Fatalf("focus: %v, status %d; %s%s", err, status, stdout, stderr)
	}
	if report.Depth != "standard" || report.Focus == nil || report.Focus.Selector != "Sum" || len(report.Analyses) != 1 || report.Analyses[0].Name != "parameter-usage" {
		t.Fatalf("scope lost analysis options: %+v", report)
	}
	// An explicitly selected source is not an independent module: an invalid
	// unselected sibling still blocks the ordinary mandatory frontend checks.
	broken, err := os.ReadFile(filepath.Join(root, "unselected", "broken_invalid.sec"))
	if err != nil {
		t.Fatal(err)
	}
	broken = []byte(strings.Replace(string(broken), "module unselected", "module calc", 1))
	if err := os.WriteFile(filepath.Join(root, "calc", "broken_invalid.sec"), broken, 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "analyse"} {
		stdout, stderr, status := runCheckWithoutTools(t, command, "--file", "calc/consumer.sec", "--target", "linux-amd64")
		if status != 3 || !strings.Contains(stderr, "broken_invalid.sec") {
			t.Fatalf("%s omitted mandatory sibling: %d; %s%s", command, status, stdout, stderr)
		}
	}
}

// Rules: rules/tooling/cli.md §§12.2-12.6.
func TestProjectFrontendSelectorRejection(t *testing.T) {
	root := selectorProject(t)
	t.Chdir(root)
	for _, command := range []string{"check", "analyse"} {
		for _, scope := range [][]string{
			{"--module"}, {"--file", "--target", "linux-amd64"},
			{"--module", "Calc"}, {"--module", "calc*"},
			{"--file", "../outside.sec"}, {"--file", "calc/missing.sec"},
			{"--file", "calc/cases_test.sec"},
			{"--module", "calc", "calc/consumer.sec"},
		} {
			stdout, stderr, status := runCheckWithoutTools(t, append([]string{command}, scope...)...)
			if status != 1 || strings.Contains(stdout, "OK") {
				t.Fatalf("%s %v accepted/incorrect status: %d; %s%s", command, scope, status, stdout, stderr)
			}
		}
	}
	// Source mode is shared: frontend commands accept production files that
	// test selection rejects, and preserve canonical union/deduplication.
	files, err := selectFrontendCommandInputs(nil, []string{"calc", "calc"}, []string{"calc/consumer.sec"}, hostCompilerTarget())
	if err != nil {
		t.Fatal(err)
	}
	again, err := selectFrontendCommandInputs(nil, []string{"calc"}, nil, hostCompilerTarget())
	if err != nil || !reflect.DeepEqual(files, again) {
		t.Fatal("non-deterministic/duplicate scope", files, again, err)
	}
}

// Rules: rules/tooling/cli.md §§6,12.5-12.6; rules/platform/platform_model.md §6.
func TestProjectFrontendSelectorsConformanceTargets(t *testing.T) {
	if hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("fixture starts with a linux-amd64 default plan")
	}
	root := selectorProject(t)
	t.Chdir(root)
	// Each platform has a different applicable source providing Platform.
	// Reusing the first plan's selected paths on the second plan would fail.
	stdout, stderr, status := runCheckWithoutTools(t, "analyse", "--module", "platforms", "--json")
	var report analysisReportDocument
	if err := json.Unmarshal([]byte(stdout), &report); err != nil || status != 0 {
		t.Fatalf("conformance matrix: %v, status %d; %s%s", err, status, stdout, stderr)
	}
	for _, target := range []string{"linux-amd64", "windows-amd64"} {
		stdout, stderr, status := runCheckWithoutTools(t, "check", "--module", "platforms", "--target", target)
		if status != 0 {
			t.Fatalf("lost selected platform %s: %d; %s%s", target, status, stdout, stderr)
		}
	}
}
