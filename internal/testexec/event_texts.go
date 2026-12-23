package testexec

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// pendingTexts collects the runtime texts that precede one event record, in
// the only order the harness writes them: the expected and actual values of
// a string equality failure, then the message or subtest name.
type pendingTexts struct {
	test, assertion uint32
	entries         []pendingText
}

// pendingText is one text: its full byte length and the transported prefix.
type pendingText struct {
	kind   EventKind
	length uint32
	data   []byte
}

// transported is how many bytes of the text the harness sends.
func (t pendingText) transported() int { return int(min(t.length, MaxTextBytes)) }

// String is the text; a cut one ends in its full size.
func (t pendingText) String() string {
	text := strings.ToValidUTF8(string(t.data), "")
	if t.length > MaxTextBytes {
		return fmt.Sprintf("%s... (%d bytes)", text, t.length)
	}
	return text
}

// acceptText records one length or bytes record of a runtime text.
// Rules: rules/tooling/testing.md — §§ 12-19, 22.3, 36.1, 36.3.
func (c *eventCollector) acceptText(event Event) error {
	if c.active == nil || c.active.ID != event.Test {
		return fmt.Errorf("text record for TestId %d outside its invocation", event.Test)
	}
	texts := &c.texts
	last := len(texts.entries) - 1
	complete := last < 0 || len(texts.entries[last].data) == texts.entries[last].transported()
	switch event.Kind {
	case EventMessageText, EventExpectedText, EventActualText:
		if last < 0 {
			texts.test, texts.assertion = event.Test, event.Assertion
		}
		// Expected comes first, actual only after expected, the message last.
		ordered := event.Kind == EventExpectedText && last < 0 ||
			event.Kind == EventActualText && last == 0 && texts.entries[0].kind == EventExpectedText ||
			event.Kind == EventMessageText && (last < 0 || texts.entries[last].kind == EventActualText)
		if !complete || !ordered || texts.assertion != event.Assertion {
			return fmt.Errorf("text record %d for AssertionId %d of TestId %d out of order", event.Kind, event.Assertion, event.Test)
		}
		texts.entries = append(texts.entries, pendingText{kind: event.Kind, length: event.Payload})
	default:
		if complete || texts.entries[last].kind != event.Kind-1 || texts.assertion != event.Assertion {
			return fmt.Errorf("text record %d for AssertionId %d of TestId %d out of order", event.Kind, event.Assertion, event.Test)
		}
		text := &texts.entries[last]
		bytes := binary.LittleEndian.AppendUint32(nil, event.Payload)
		text.data = append(text.data, bytes[:min(4, text.transported()-len(text.data))]...)
	}
	return nil
}

// belongTo checks that collected texts are complete and precede an event of
// the same site that can carry them.
// Rules: rules/tooling/testing.md — §§ 36.1, 36.3.
func (t *pendingTexts) belongTo(event Event) error {
	if len(t.entries) == 0 {
		return nil
	}
	last := t.entries[len(t.entries)-1]
	carries := event.Kind == EventSubtestStarted || event.Kind >= EventExpectFailed && event.Kind <= EventLog
	if !carries || t.test != event.Test || t.assertion != event.Assertion || len(last.data) != last.transported() {
		return fmt.Errorf("text records of AssertionId %d of TestId %d without their event", t.assertion, t.test)
	}
	return nil
}

// take removes and returns the pending text of one kind.
func (t *pendingTexts) take(kind EventKind) (pendingText, bool) {
	for index, text := range t.entries {
		if text.kind == kind {
			t.entries = append(t.entries[:index:index], t.entries[index+1:]...)
			return text, true
		}
	}
	return pendingText{}, false
}

// takeMessage returns the message of an assertion event: its host-side
// literal, or the runtime text the event must then carry.
// Rules: rules/tooling/testing.md — §§ 13-18, 35.4.
func (c *eventCollector) takeMessage(event Event, assertion *Assertion) (string, error) {
	text, carried := c.texts.take(EventMessageText)
	if carried != assertion.RuntimeMessage {
		return "", fmt.Errorf("AssertionId %d of TestId %d disagrees with its metadata about a runtime message", event.Assertion, event.Test)
	}
	if carried {
		return text.String(), nil
	}
	return assertion.Message, nil
}

// takeTextValues returns the quoted expected and actual values of a string
// equality failure.
// Rules: rules/tooling/testing.md — §§ 18.6, 19.1-19.3.
func (c *eventCollector) takeTextValues(event Event, scalars *pendingValues) (expected, actual string, err error) {
	left, hasLeft := c.texts.take(EventExpectedText)
	right, hasRight := c.texts.take(EventActualText)
	if scalars != nil || !hasLeft || !hasRight {
		return "", "", fmt.Errorf("equality failure AssertionId %d of TestId %d without its string values", event.Assertion, event.Test)
	}
	return strconv.Quote(left.String()), strconv.Quote(right.String()), nil
}

// subtestName returns the name of a started subtest; invalid explains a
// runtime name that cannot identify it.
// Rules: rules/tooling/testing.md — §§ 22.3, 22.10-22.11.
func (c *eventCollector) subtestName(subtest Subtest) (name, invalid string, err error) {
	text, carried := c.texts.take(EventMessageText)
	switch {
	case carried != subtest.RuntimeName || len(c.texts.entries) != 0 || !carried && subtest.Name == "":
		return "", "", fmt.Errorf("SubtestStarted for site %d disagrees with its metadata about a runtime name", subtest.Site)
	case !carried:
		return subtest.Name, "", nil
	case text.length == 0:
		return "", "a subtest name must not be empty", nil
	case text.length > MaxTextBytes:
		return text.String(), fmt.Sprintf("subtest name of %d bytes exceeds the limit of %d bytes", text.length, MaxTextBytes), nil
	}
	return text.String(), "", nil
}
