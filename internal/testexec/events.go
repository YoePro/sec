package testexec

import (
	"encoding/binary"
	"fmt"
)

// EventKind is the code of one hosted test-event record. The codes match
// sec-lower-test-harness (mlir/lib/Conversion/SecToLLVM/TestHarness.cpp).
//
// Rules:
//   - rules/tooling/testing.md — §§ 35.4 "Result transport", 36 "Embedded result model"
type EventKind uint32

const (
	EventRunStarted   EventKind = 1
	EventTestStarted  EventKind = 2
	EventTestFinished EventKind = 3
	EventRunFinished  EventKind = 4
	// Subtest events name the subtest's compact site in the AssertionId
	// slot; SubtestFinished carries the child's outcome (testing.md § 22).
	EventSubtestStarted  EventKind = 5
	EventSubtestFinished EventKind = 6
	EventExpectFailed    EventKind = 16
	EventRequireFailed   EventKind = 17
	EventFail            EventKind = 18
	EventSkip            EventKind = 19
	EventLog             EventKind = 20
	EventUnexpectedError EventKind = 21
	// The expected and actual values of an equality failure precede its
	// ExpectFailed/RequireFailed record as the low and high halves of their
	// zero-extended 64-bit patterns (testing.md §§ 18.6, 19.1).
	EventExpectedValue     EventKind = 22
	EventExpectedValueHigh EventKind = 23
	EventActualValue       EventKind = 24
	EventActualValueHigh   EventKind = 25
	// The scalar payload of an unexpected union error precedes its
	// UnexpectedError record the same way (testing.md § 10.3).
	EventErrorPayload     EventKind = 26
	EventErrorPayloadHigh EventKind = 27
	// A runtime text precedes its record: one record with its byte length,
	// then its bytes, four per record, up to MaxTextBytes. It is the message
	// of an assertion event or the name of a started subtest, or the expected
	// and actual values of a string equality failure.
	EventMessageText       EventKind = 28
	EventMessageTextBytes  EventKind = 29
	EventExpectedText      EventKind = 30
	EventExpectedTextBytes EventKind = 31
	EventActualText        EventKind = 32
	EventActualTextBytes   EventKind = 33
)

// MaxTextBytes is the longest transported prefix of one runtime text.
const MaxTextBytes = 4096

// EventRecordSize is the fixed size of one hosted record: four
// little-endian u32 fields {kind, TestId, AssertionId, payload}.
const EventRecordSize = 16

// Event is one decoded logical test event with compact identities; the host
// maps TestId/AssertionId back to source metadata (testing.md § 36.2).
// Payload is the test count of run events, the outcome of TestFinished and
// SubtestFinished (0 passed, 1 failed, 2 skipped) and the integer error identity of an
// unexpected error when it has one.
type Event struct {
	Kind      EventKind
	Test      uint32
	Assertion uint32
	Payload   uint32
}

// DecodeEvents decodes a complete hosted event stream. A trailing partial
// record means the channel was cut, for example by a crash.
//
// Rules:
//   - rules/tooling/testing.md — §§ 35.4, 36.1–36.2
func DecodeEvents(data []byte) ([]Event, error) {
	events := make([]Event, 0, len(data)/EventRecordSize)
	for offset := 0; offset+EventRecordSize <= len(data); offset += EventRecordSize {
		record := data[offset : offset+EventRecordSize]
		event := Event{
			Kind:      EventKind(binary.LittleEndian.Uint32(record[0:])),
			Test:      binary.LittleEndian.Uint32(record[4:]),
			Assertion: binary.LittleEndian.Uint32(record[8:]),
			Payload:   binary.LittleEndian.Uint32(record[12:]),
		}
		if !validEventKind(event.Kind) {
			return events, fmt.Errorf("unknown test event kind %d at byte %d", event.Kind, offset)
		}
		events = append(events, event)
	}
	if len(data)%EventRecordSize != 0 {
		return events, fmt.Errorf("truncated test event record after %d complete events", len(events))
	}
	return events, nil
}

// validEventKind accepts the event codes of the hosted transport.
// Rules: rules/tooling/testing.md — § 36.1 "Logical events".
func validEventKind(kind EventKind) bool {
	switch kind {
	case EventRunStarted, EventTestStarted, EventTestFinished, EventRunFinished,
		EventSubtestStarted, EventSubtestFinished,
		EventExpectFailed, EventRequireFailed, EventFail, EventSkip, EventLog, EventUnexpectedError,
		EventExpectedValue, EventExpectedValueHigh, EventActualValue, EventActualValueHigh,
		EventErrorPayload, EventErrorPayloadHigh,
		EventMessageText, EventMessageTextBytes, EventExpectedText, EventExpectedTextBytes, EventActualText, EventActualTextBytes:
		return true
	}
	return false
}
