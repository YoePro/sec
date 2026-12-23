package testexec

import (
	"encoding/binary"
	"strings"
	"testing"
)

// textRecords spells one text as the harness writes it.
func textRecords(kind EventKind, assertion uint32, text string) []Event {
	records := []Event{{Kind: kind, Test: 1, Assertion: assertion, Payload: uint32(len(text))}}
	text = text[:min(len(text), MaxTextBytes)]
	for len(text) > 0 {
		var word [4]byte
		text = text[copy(word[:], text):]
		records = append(records, Event{Kind: kind + 1, Test: 1, Assertion: assertion, Payload: binary.LittleEndian.Uint32(word[:])})
	}
	return records
}

// TestEventCollectorAttachesRuntimeTexts joins the bytes of a runtime
// message, of string equality values and of a subtest name, cuts an overlong
// text with its full size and rejects every other record order.
// Rules: rules/tooling/testing.md — §§ 12-19, 22.3, 22.10, 36.1, 36.3.
func TestEventCollectorAttachesRuntimeTexts(t *testing.T) {
	request := subtestRequest(t)
	test := &request.Artifact.Tests[0]
	test.Assertions[0].Equality, test.Assertions[0].ComparedType = true, "string"
	test.Assertions[0].Values, test.Assertions[0].RuntimeMessage = &ValueFormat{Kind: "string"}, true
	test.Subtests[0].Name, test.Subtests[0].RuntimeName = "", true
	run := func(events ...[]Event) (*eventCollector, error) {
		collector := newEventCollector(request)
		stream := []Event{{Kind: EventRunStarted, Payload: uint32(len(request.Artifact.Tests))}, {Kind: EventTestStarted, Test: 1}}
		for _, part := range events {
			stream = append(stream, part...)
		}
		for _, event := range stream {
			if _, err := collector.accept(event); err != nil {
				return collector, err
			}
		}
		return collector, nil
	}
	failed := []Event{{Kind: EventExpectFailed, Test: 1, Assertion: 1}}
	started := []Event{{Kind: EventSubtestStarted, Test: 1, Assertion: 1}}
	finished := []Event{{Kind: EventSubtestFinished, Test: 1, Assertion: 1}}
	expected, actual := textRecords(EventExpectedText, 1, "åäö"), textRecords(EventActualText, 1, "")
	message, name := textRecords(EventMessageText, 1, "five!"), textRecords(EventMessageText, 1, "row 1")

	collector, err := run(expected, actual, message, failed, name, started, finished, textRecords(EventMessageText, 1, ""), started, finished)
	if err != nil {
		t.Fatal(err)
	}
	failures := collector.frames[0].invocation.Failures
	if len(failures) != 2 || failures[0].Expected != `"åäö"` || failures[0].Actual != `""` || failures[0].Message != "five!" || failures[1].Kind != InvalidSubtestNameFailure {
		t.Fatalf("failures = %+v", failures)
	}
	if path := collector.report.Invocations[1].Identity.Path; path[len(path)-1] != "row 1" || len(collector.report.Invocations) != 2 {
		t.Fatalf("invocations = %+v", collector.report.Invocations)
	}
	long := strings.Repeat("x", MaxTextBytes) + "yz"
	collector, err = run(expected, actual, textRecords(EventMessageText, 1, long), failed)
	if err != nil {
		t.Fatal(err)
	}
	if got := collector.frames[0].invocation.Failures[0].Message; got != long[:MaxTextBytes]+"... (4098 bytes)" {
		t.Fatalf("long message ends in %q", got[max(0, len(got)-30):])
	}

	for name, events := range map[string][][]Event{
		"actual first":       {actual},
		"message first":      {message, expected},
		"incomplete":         {expected, actual, message[:2], failed},
		"bytes before size":  {message[1:]},
		"too many bytes":     {message, message[1:2]},
		"missing message":    {expected, actual, failed},
		"missing values":     {message, failed},
		"another event":      {message, {{Kind: EventLog, Test: 1, Assertion: 3}}},
		"another assertion":  {message[:1], {{Kind: EventMessageTextBytes, Test: 1, Assertion: 2}}},
		"static name":        {textRecords(EventMessageText, 3, "n"), {{Kind: EventSubtestStarted, Test: 1, Assertion: 3}}},
		"name without bytes": {started},
		"values on a name":   {expected, actual, textRecords(EventMessageText, 1, "row 1"), started},
	} {
		if _, err := run(events...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
