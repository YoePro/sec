package main

import (
	"os"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Real registered targets keep missing wait realizations visible, while a
// synthetic renderer test verifies suspension/blocking presentation without
// installing test evidence into any runtime/registry.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48,55; rules/tooling/cli.md §5.4.
func TestAnalyseWaitExecution(t *testing.T) {
	file := "../../testdata/sema/wait_execution.sec"
	out, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", file)
	if code != 0 || stderr != "" || !strings.Contains(out, "waiting execution:") || !strings.Contains(out, "unproven wait realization in Task") || strings.Contains(out, "without blocking its worker") {
		t.Fatal(code, out, stderr)
	}
	out, stderr, code = runCLIForDiagnostics(t, "analyse", "--verbose", "-f", "Poll", file)
	if code != 0 || stderr != "" || strings.Contains(out, "unproven wait realization") {
		t.Fatal("nonwaiting poll became wait", code, out, stderr)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), file))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	base := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "test", Profile: "test", Allocation: layout.AssumedAllocation("test"), PointerWidthBits: 64, Endianness: layout.LittleEndian}
	plan, err := base.WithSchedulingCapabilities([]layout.SchedulingCapability{{Feature: layout.SchedulingTaskSuspension, Availability: layout.CapabilitySupported, Provenance: "synthetic"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = plan.WithSchedulingWaitContracts([]layout.SchedulingWaitContract{{Operation: "Receiver.Receive", Context: layout.ContextTask, Realization: layout.WaitTaskSuspension, Provenance: "synthetic"}, {Operation: "Receiver.Receive", Context: layout.ContextThread, Realization: layout.WaitPhysicalBlocking, Provenance: "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	a := sema.NewAnalyzerWithScalarPlan(plan)
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	r := analyseReport{}
	r.addSchedulingPoints(a, func(lexer.Token) bool { return true })
	var text string
	for _, section := range r.sections {
		if section.title == "waiting execution" {
			text = strings.Join(section.lines, "\n")
		}
	}
	if !strings.Contains(text, "Receiver.Receive in Task may suspend the logical task without blocking its worker") || !strings.Contains(text, "Receiver.Receive in Thread may physically block") || !strings.Contains(text, "unproven wait realization in Ordinary") {
		t.Fatal(text)
	}
}

// Join's source may-wait effect is mandatory even when a target might suspend
// tasks; check and IR gates preserve S1116, the joining site and repairing help.
// Rules: rules/concurrency/blocking.md §5; rules/foundations/attributes.md — "@noBlock";
// rules/tooling/diagnostics.md §§9,17.
func TestJoinNoBlockDiagnosticsCLI(t *testing.T) {
	for _, command := range []string{"check", "emit-ir"} {
		args := []string{command, "../../testdata/sema/join_no_block_invalid.sec", "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", "-")
		}
		stdout, output, code := runCLIForDiagnostics(t, args...)
		doc := decodeOccurrenceDocument(t, output)
		if code != 3 || stdout != "" || doc.Summary.Errors != 2 || len(doc.Occurrences) != 2 {
			t.Fatal(command, code, stdout, output)
		}
		for _, d := range doc.Occurrences {
			if d.ID == nil || *d.ID != "S1116" || len(d.Help) == 0 || len(d.Related) == 0 {
				t.Fatal(d)
			}
		}
	}
}
