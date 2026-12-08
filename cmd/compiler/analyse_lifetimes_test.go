package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Reports at every depth use exactly the holder descriptions used in hover;
// source selection limits visibility, not mandatory lifetime analysis.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33;
// rules/compiler/compiler_analysis.md — §§60,62.
func TestAnalyseLifetimesAtEveryDepth(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/lifetime_depth.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []sema.AnalysisDepth{sema.AnalysisInteractive, sema.AnalysisStandard, sema.AnalysisDeep} {
		p := parser.New(lexer.NewWithFile(string(data), "lifetime.sec"))
		program := p.Parse().Program
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := sema.NewAnalyzerWithDepth(depth)
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		render := func(file string) string {
			var out bytes.Buffer
			buildAnalyseReport(a, map[string]bool{file: true}, CompilerTarget{}, "", nil).write(&out)
			return out.String()
		}
		output := render("lifetime.sec")
		if strings.Count(output, "\nlifetimes:\n") != 1 {
			t.Fatal("expected one lifetime section")
		}
		if len(a.LifetimeFacts()) != 3 {
			t.Fatalf("holders: %+v", a.LifetimeFacts())
		}
		for _, fact := range a.LifetimeFacts() {
			for _, line := range fact.DisplayLines() {
				if !strings.Contains(output, line) {
					t.Fatalf("%s missing %q", depth, line)
				}
			}
		}
		for i := 0; i < 3; i++ {
			if output != render("lifetime.sec") {
				t.Fatal("unstable report")
			}
		}
		if strings.Contains(render("other.sec"), "returned reference:") {
			t.Fatal("unselected lifetime exposed")
		}
	}
}

// The public CLI presents lifetime inspection in verbose text at every depth;
// its existing JSON report keeps the same mandatory diagnostics and depth.
// unsafe lifetime programs remain mandatory failures even at Interactive.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33;
// rules/tooling/cli.md — §5.5.
func TestAnalyseLifetimeDepthCLI(t *testing.T) {
	for _, depth := range []string{"interactive", "standard", "deep"} {
		for _, invalid := range []bool{false, true} {
			name := "lifetime_depth.sec"
			if invalid {
				name = "lifetime_depth_invalid.sec"
			}
			for _, format := range []string{"--verbose", "--json"} {
				cmd := exec.Command(os.Args[0], "-test.run=^TestAnalyseCLIProcess$", "--", "analyse", "--depth", depth, format, "../../testdata/tooling/"+name)
				cmd.Env = append(os.Environ(), "SEC_ANALYSE_TEST_PROCESS=1")
				out, err := cmd.CombinedOutput()
				if invalid {
					if err == nil || !strings.Contains(string(out), "S1222") || !strings.Contains(string(out), "S1128") {
						t.Fatalf("%s accepted/lost mandatory lifetime errors: %v\n%s", depth, err, out)
					}
				} else {
					if format == "--json" {
						var report struct {
							Format, Depth string
							Summary       struct{ Errors int }
						}
						if parseErr := json.Unmarshal(out, &report); parseErr != nil || report.Format != "sec.analysis-report" || report.Depth != depth || report.Summary.Errors != 0 || err != nil {
							t.Fatalf("invalid JSON depth report: %v %v\n%s", err, parseErr, out)
						}
						continue
					}
					if err != nil || !strings.Contains(string(out), "lifetimes") || !strings.Contains(string(out), "returned reference:") || !strings.Contains(string(out), "epoch 0") {
						t.Fatalf("%s %s: %v\n%s", depth, format, err, out)
					}
				}
			}
		}
	}
}
