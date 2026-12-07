package testexec

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

// subtestRequest gives the first selected test two subtest sites, the second
// nested in the first, and an expectation site reached inside the inner one.
func subtestRequest(t *testing.T) Request {
	t.Helper()
	request := nativeRequest(t)
	test := &request.Artifact.Tests[0]
	test.Subtests = []Subtest{
		{Site: 1, Name: "outer", Source: sema.TestSourceLocation{File: "a_test.sec", Line: 5, Column: 5}},
		{Site: 2, Parent: 1, Name: "inner", Source: sema.TestSourceLocation{File: "a_test.sec", Line: 6, Column: 9}},
		{Site: 3, Name: "later", Source: sema.TestSourceLocation{File: "a_test.sec", Line: 9, Column: 5}},
		{Site: 4, Name: "later", Source: sema.TestSourceLocation{File: "a_test.sec", Line: 12, Column: 5}},
		{Site: 5, Parent: 4, Name: "deep"},
	}
	return request
}

// TestEventCollectorNestsSubtestInvocations reports each subtest as its own
// invocation whose identity extends its parent's, attributes events to the
// innermost running invocation and keeps the stream strictly nested.
// Rules: rules/tooling/testing.md — §§ 6.4, 22.4, 22.7–22.8, 22.11, 36.
func TestEventCollectorNestsSubtestInvocations(t *testing.T) {
	request := subtestRequest(t)
	first := request.Artifact.Tests[0]
	count := uint32(len(request.Artifact.Tests))
	stream := []Event{
		{Kind: EventRunStarted, Payload: count},
		{Kind: EventTestStarted, Test: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 2},
		{Kind: EventExpectFailed, Test: 1, Assertion: 1},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 2, Payload: 1},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 1, Payload: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 3},
		{Kind: EventSkip, Test: 1, Assertion: 2},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 3, Payload: 2},
		{Kind: EventLog, Test: 1, Assertion: 3},
		{Kind: EventTestFinished, Test: 1, Payload: 1},
	}
	for id := uint32(2); id <= count; id++ {
		stream = append(stream, Event{Kind: EventTestStarted, Test: id}, Event{Kind: EventTestFinished, Test: id})
	}
	stream = append(stream, Event{Kind: EventRunFinished, Payload: count})
	collector := newEventCollector(request)
	for index, event := range stream {
		if _, err := collector.accept(event); err != nil {
			t.Fatalf("event %d %+v: %v", index, event, err)
		}
	}
	if !collector.complete() {
		t.Fatal("run not complete")
	}
	report := collector.finalReport()
	if err := validateReport(request, report); err != nil {
		t.Fatalf("report rejected: %v\n%+v", err, report)
	}
	paths := []string{}
	for _, invocation := range report.Invocations[:4] {
		if invocation.Source.File == "" {
			t.Fatalf("invocation without source: %+v", invocation)
		}
		paths = append(paths, strings.Join(invocation.Identity.Path, "/")+":"+string(invocation.Outcome))
	}
	root := first.Identity.Path[0]
	// Start order: a parent before its children.
	want := []string{root + ":failed", root + "/outer:failed", root + "/outer/inner:failed", root + "/later:skipped"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("invocations = %v, want %v", paths, want)
	}
	if inner := report.Invocations[2]; len(inner.Failures) != 1 || inner.Failures[0].Message != "first" || inner.Source.Line != 6 {
		t.Fatalf("inner = %+v", inner)
	}
	if outer := report.Invocations[1]; len(outer.Failures) != 0 {
		t.Fatalf("child failure attributed to its parent: %+v", outer.Failures)
	}
	if later, body := report.Invocations[3], report.Invocations[0]; later.Message != "later" || len(body.Logs) != 1 || body.Message != "" || body.Source != first.Source {
		t.Fatalf("skip/log attribution: later=%+v body=%+v", later, body)
	}

	for name, bad := range map[string][]Event{
		"unknown site":         {{Kind: EventSubtestStarted, Test: 1, Assertion: 9}},
		"nested under wrong":   {{Kind: EventSubtestStarted, Test: 1, Assertion: 2}},
		"finish without start": {{Kind: EventSubtestFinished, Test: 1, Assertion: 1}},
		"test ends inside":     {{Kind: EventSubtestStarted, Test: 1, Assertion: 1}, {Kind: EventTestFinished, Test: 1}},
		"crossed finish":       {{Kind: EventSubtestStarted, Test: 1, Assertion: 1}, {Kind: EventSubtestStarted, Test: 1, Assertion: 2}, {Kind: EventSubtestFinished, Test: 1, Assertion: 1}},
		"bad outcome":          {{Kind: EventSubtestStarted, Test: 1, Assertion: 3}, {Kind: EventSubtestFinished, Test: 1, Assertion: 3, Payload: 7}},
		"other test":           {{Kind: EventSubtestStarted, Test: 2, Assertion: 1}},
	} {
		collector := newEventCollector(request)
		events := append([]Event{{Kind: EventRunStarted, Payload: count}, {Kind: EventTestStarted, Test: 1}}, bad...)
		var err error
		for _, event := range events {
			if _, err = collector.accept(event); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatalf("%s: stream accepted", name)
		}
	}
}

// TestEventCollectorReportsDuplicateSiblings fails the parent of a duplicate
// sibling name as a harness failure, reports the first sibling only, keeps
// the duplicate's descendants out of the report, propagates the failure to
// every enclosing invocation and drops the unfinished invocations of a cut
// run. Rules: rules/tooling/testing.md — §§ 22.7, 22.9, 31.3, 37.
func TestEventCollectorReportsDuplicateSiblings(t *testing.T) {
	request := subtestRequest(t)
	count := uint32(len(request.Artifact.Tests))
	stream := []Event{
		{Kind: EventRunStarted, Payload: count},
		{Kind: EventTestStarted, Test: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 2},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 2},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 2},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 2},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 1},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 3},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 3},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 4},
		{Kind: EventSubtestStarted, Test: 1, Assertion: 5},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 5},
		{Kind: EventSubtestFinished, Test: 1, Assertion: 4},
		{Kind: EventTestFinished, Test: 1},
	}
	for id := uint32(2); id <= count; id++ {
		stream = append(stream, Event{Kind: EventTestStarted, Test: id}, Event{Kind: EventTestFinished, Test: id})
	}
	stream = append(stream, Event{Kind: EventRunFinished, Payload: count})
	collector := newEventCollector(request)
	for index, event := range stream {
		if _, err := collector.accept(event); err != nil {
			t.Fatalf("event %d %+v: %v", index, event, err)
		}
	}
	report := collector.finalReport()
	if err := validateReport(request, report); err != nil {
		t.Fatalf("report rejected: %v\n%+v", err, report)
	}
	root := request.Artifact.Tests[0].Identity.Path[0]
	got := []string{}
	for _, invocation := range report.Invocations {
		if invocation.Identity.Path[0] == root {
			got = append(got, strings.Join(invocation.Identity.Path, "/")+":"+string(invocation.Outcome))
		}
	}
	want := []string{root + ":failed", root + "/outer:failed", root + "/outer/inner:passed", root + "/later:passed"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("invocations = %v, want %v", got, want)
	}
	outer, body := report.Invocations[1], report.Invocations[0]
	if len(outer.Failures) != 1 || outer.Failures[0].Kind != DuplicateSubtestFailure || outer.Failures[0].Source.Line != 6 ||
		len(body.Failures) != 1 || body.Failures[0].Kind != DuplicateSubtestFailure || body.Failures[0].Source.Line != 12 {
		t.Fatalf("duplicate failures: outer=%+v body=%+v", outer.Failures, body.Failures)
	}

	cut := newEventCollector(request)
	for _, event := range stream[:4] {
		if _, err := cut.accept(event); err != nil {
			t.Fatal(err)
		}
	}
	if partial := cut.finalReport(); len(partial.Invocations) != 0 || cut.activeIdentity() == nil {
		t.Fatalf("cut run reports unfinished invocations: %+v", partial.Invocations)
	}
}
