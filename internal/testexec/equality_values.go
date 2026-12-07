package testexec

import (
	"fmt"
	"math"
	"strconv"
)

// ValueFormat tells the host how to render the expected and actual values an
// equality failure carries (testing.md §§ 19.1-19.3). Kind is bool, signed,
// unsigned, float, char, rune or enum; Bits is the value width; EnumNames
// renders an enum value by its semantic case (Method.GET) and TypeName names
// a value without a case.
type ValueFormat struct {
	Kind      string
	Bits      uint16
	TypeName  string
	EnumNames map[uint64]string
}

// pendingValues collects the value records that precede one equality
// failure record: expected low/high, then actual low/high.
type pendingValues struct {
	test, assertion uint32
	halves          []uint32
}

// valueRecordOrder is the only order the harness writes value records in.
var valueRecordOrder = []EventKind{EventExpectedValue, EventExpectedValueHigh, EventActualValue, EventActualValueHigh}

// acceptValue records one value half of the next equality failure of the
// innermost running invocation.
// Rules: rules/tooling/testing.md — §§ 18.6, 19.1, 36.1.
func (c *eventCollector) acceptValue(event Event) error {
	if c.active == nil || c.active.ID != event.Test {
		return fmt.Errorf("value record for TestId %d outside its invocation", event.Test)
	}
	if c.pending == nil {
		c.pending = &pendingValues{test: event.Test, assertion: event.Assertion}
	}
	next := len(c.pending.halves)
	if c.pending.test != event.Test || c.pending.assertion != event.Assertion || next >= len(valueRecordOrder) || valueRecordOrder[next] != event.Kind {
		return fmt.Errorf("value record %d for AssertionId %d of TestId %d out of order", event.Kind, event.Assertion, event.Test)
	}
	if assertion := c.assertion(event); assertion == nil || assertion.Values == nil {
		return fmt.Errorf("value record for AssertionId %d of TestId %d, which carries no values", event.Assertion, event.Test)
	}
	c.pending.halves = append(c.pending.halves, event.Payload)
	return nil
}

// takeValues returns the rendered expected and actual values of an equality
// failure, which must be complete when its assertion carries values.
func (c *eventCollector) takeValues(event Event, assertion *Assertion) (expected, actual string, err error) {
	pending := c.pending
	c.pending = nil
	if assertion.Values == nil {
		if pending != nil {
			return "", "", fmt.Errorf("value records before AssertionId %d of TestId %d, which carries no values", event.Assertion, event.Test)
		}
		return "", "", nil
	}
	if pending == nil || pending.assertion != event.Assertion || len(pending.halves) != len(valueRecordOrder) {
		return "", "", fmt.Errorf("equality failure AssertionId %d of TestId %d without its values", event.Assertion, event.Test)
	}
	expectedBits := uint64(pending.halves[1])<<32 | uint64(pending.halves[0])
	actualBits := uint64(pending.halves[3])<<32 | uint64(pending.halves[2])
	return assertion.Values.Render(expectedBits), assertion.Values.Render(actualBits), nil
}

// Render formats one transported value: bits is its zero-extended pattern.
// Rules: rules/tooling/testing.md — §§ 19.2-19.4.
func (format ValueFormat) Render(bits uint64) string {
	width := uint(format.Bits)
	if width > 0 && width < 64 {
		bits &= 1<<width - 1
	}
	switch format.Kind {
	case "bool":
		return strconv.FormatBool(bits&1 == 1)
	case "signed":
		value := int64(bits)
		if width > 0 && width < 64 {
			value = int64(bits<<(64-width)) >> (64 - width)
		}
		return strconv.FormatInt(value, 10)
	case "unsigned":
		return strconv.FormatUint(bits, 10)
	case "float":
		if width == 32 {
			return strconv.FormatFloat(float64(math.Float32frombits(uint32(bits))), 'g', -1, 32)
		}
		return strconv.FormatFloat(math.Float64frombits(bits), 'g', -1, 64)
	case "char", "rune":
		return strconv.QuoteRune(rune(bits))
	case "enum":
		if name, ok := format.EnumNames[bits]; ok {
			return name
		}
		return fmt.Sprintf("%s(%d)", format.TypeName, bits)
	}
	return fmt.Sprintf("0x%x", bits)
}
