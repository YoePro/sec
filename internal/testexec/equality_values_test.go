package testexec

import (
	"math"
	"testing"
)

// TestValueFormatRender renders transported equality values by their
// compiler-known type: integers of any width and signedness from their
// zero-extended bits, floats from their bits, bool, rune and enum cases.
// Rules: rules/tooling/testing.md — §§ 19.2-19.4.
func TestValueFormatRender(t *testing.T) {
	enum := ValueFormat{Kind: "enum", Bits: 8, TypeName: "Method", EnumNames: map[uint64]string{0: "Method.GET", 0xff: "Method.NEG"}}
	for _, tc := range []struct {
		format ValueFormat
		bits   uint64
		want   string
	}{
		{ValueFormat{Kind: "signed", Bits: 8}, 0xfb, "-5"},
		{ValueFormat{Kind: "signed", Bits: 64}, math.MaxUint64, "-1"},
		{ValueFormat{Kind: "signed", Bits: 32}, 0xfffffffd, "-3"},
		{ValueFormat{Kind: "unsigned", Bits: 8}, 0xff, "255"},
		{ValueFormat{Kind: "unsigned", Bits: 64}, math.MaxUint64, "18446744073709551615"},
		{ValueFormat{Kind: "bool", Bits: 1}, 1, "true"},
		{ValueFormat{Kind: "bool", Bits: 1}, 0, "false"},
		{ValueFormat{Kind: "float", Bits: 64}, math.Float64bits(1.5), "1.5"},
		{ValueFormat{Kind: "float", Bits: 32}, uint64(math.Float32bits(0.1)), "0.1"},
		{ValueFormat{Kind: "rune", Bits: 32}, 'ä', "'ä'"},
		{ValueFormat{Kind: "char", Bits: 8}, 'a', "'a'"},
		{enum, 0, "Method.GET"},
		{enum, 0xff, "Method.NEG"},
		{enum, 7, "Method(7)"},
	} {
		if got := tc.format.Render(tc.bits); got != tc.want {
			t.Errorf("%+v.Render(%#x) = %q, want %q", tc.format, tc.bits, got, tc.want)
		}
	}
}

// TestEventCollectorAttachesEqualityValues attaches the four value records
// preceding an equality failure to that failure and rejects value records
// that are out of order, incomplete, for a site without values, or not
// followed by their failure.
// Rules: rules/tooling/testing.md — §§ 18.6, 19.1, 36.1, 37.
func TestEventCollectorAttachesEqualityValues(t *testing.T) {
	request := nativeRequest(t)
	first := &request.Artifact.Tests[0]
	first.Assertions[0].Equality, first.Assertions[0].ComparedType = true, "int"
	first.Assertions[0].Values = &ValueFormat{Kind: "signed", Bits: 64}
	count := uint32(len(request.Artifact.Tests))
	value := func(kind EventKind, payload uint32) Event {
		return Event{Kind: kind, Test: 1, Assertion: 1, Payload: payload}
	}
	values := []Event{value(EventExpectedValue, 4), value(EventExpectedValueHigh, 0), value(EventActualValue, 0xfffffffd), value(EventActualValueHigh, 0xffffffff)}
	stream := []Event{{Kind: EventRunStarted, Payload: count}, {Kind: EventTestStarted, Test: 1}}
	stream = append(stream, values...)
	stream = append(stream, Event{Kind: EventExpectFailed, Test: 1, Assertion: 1}, Event{Kind: EventTestFinished, Test: 1, Payload: 1})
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
		t.Fatal(err)
	}
	failure := report.Invocations[0].Failures[0]
	if !failure.NotEqual || failure.Type != "int" || failure.Expected != "4" || failure.Actual != "-3" {
		t.Fatalf("failure = %+v", failure)
	}

	failed := Event{Kind: EventExpectFailed, Test: 1, Assertion: 1}
	for name, bad := range map[string][]Event{
		"out of order":       {values[1]},
		"incomplete":         {values[0], values[1], failed},
		"missing values":     {failed},
		"site without":       {{Kind: EventExpectedValue, Test: 1, Assertion: 2}},
		"not followed":       append(append([]Event{}, values...), Event{Kind: EventLog, Test: 1, Assertion: 3}),
		"other test":         {{Kind: EventExpectedValue, Test: 2, Assertion: 1}},
		"repeated half":      {values[0], values[0]},
		"after the complete": append(append([]Event{}, values...), values[0]),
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
	if _, err := DecodeEvents([]byte{22, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 4, 0, 0, 0}); err != nil {
		t.Fatalf("value record not decoded: %v", err)
	}
}

// TestEventCollectorAttachesErrorPayloads attaches the payload halves that
// precede an unexpected union error to that failure as Type.Variant(value),
// keeps a variant without payload to its identity, and rejects payload records
// for a variant without one, an incomplete payload, and a payloaded variant
// whose records are missing.
// Rules: rules/tooling/testing.md — §§ 10.3, 19.1-19.3, 36.1.
func TestEventCollectorAttachesErrorPayloads(t *testing.T) {
	request := nativeRequest(t)
	unexpected := &request.Artifact.Tests[0].Assertions[3]
	unexpected.ErrorType = "ParseError"
	unexpected.ErrorValues = map[uint32]string{0: "ParseError.InvalidHeader", 1: "ParseError.Truncated"}
	unexpected.ErrorPayloads = map[uint32]*ValueFormat{0: {Kind: "signed", Bits: 64}}
	count := uint32(len(request.Artifact.Tests))
	payload := func(kind EventKind, value uint32) Event {
		return Event{Kind: kind, Test: 1, Assertion: 4, Payload: value}
	}
	failure := func(identity uint32) Event {
		return Event{Kind: EventUnexpectedError, Test: 1, Assertion: 4, Payload: identity}
	}
	run := func(events ...Event) (Report, error) {
		stream := append([]Event{{Kind: EventRunStarted, Payload: count}, {Kind: EventTestStarted, Test: 1}}, events...)
		stream = append(stream, Event{Kind: EventTestFinished, Test: 1, Payload: 1})
		for id := uint32(2); id <= count; id++ {
			stream = append(stream, Event{Kind: EventTestStarted, Test: id}, Event{Kind: EventTestFinished, Test: id})
		}
		stream = append(stream, Event{Kind: EventRunFinished, Payload: count})
		collector := newEventCollector(request)
		for _, event := range stream {
			if _, err := collector.accept(event); err != nil {
				return Report{}, err
			}
		}
		return collector.finalReport(), nil
	}
	report, err := run(payload(EventErrorPayload, 0xfffffff9), payload(EventErrorPayloadHigh, 0xffffffff), failure(0))
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Invocations[0].Failures[0].UnexpectedError; got != "ParseError.InvalidHeader(-7)" {
		t.Fatalf("payloaded variant = %q", got)
	}
	if report, err = run(failure(1)); err != nil || report.Invocations[0].Failures[0].UnexpectedError != "ParseError.Truncated" {
		t.Fatalf("unit variant = %+v, %v", report.Invocations, err)
	}
	for name, events := range map[string][]Event{
		"payload for unit variant": {payload(EventErrorPayload, 1), payload(EventErrorPayloadHigh, 0), failure(1)},
		"incomplete payload":       {payload(EventErrorPayload, 1), failure(0)},
		"missing payload":          {failure(0)},
		"high half first":          {payload(EventErrorPayloadHigh, 0)},
		"payload then equality":    {payload(EventErrorPayload, 1), payload(EventErrorPayloadHigh, 0), {Kind: EventExpectFailed, Test: 1, Assertion: 1}},
	} {
		if _, err := run(events...); err == nil {
			t.Fatalf("%s: stream accepted", name)
		}
	}
}
