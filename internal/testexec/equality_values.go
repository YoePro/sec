package testexec

import (
	"fmt"
	"math"
	"strconv"
)

// ValueFormat tells the host how to render the expected and actual values an
// equality failure carries (testing.md §§ 19.1-19.3). Kind is bool, signed,
// unsigned, float, char, rune, enum or string (carried as texts); Bits is the value width; EnumNames
// renders an enum value by its semantic case (Method.GET) and TypeName names
// a value without a case.
type ValueFormat struct {
	Kind      string
	Bits      uint16
	TypeName  string
	EnumNames map[uint64]string
}

// pendingValues collects the value records that precede one failure record:
// expected low/high, then actual low/high, of an equality failure, or the
// low/high halves of an unexpected union error's payload.
type pendingValues struct {
	test, assertion uint32
	halves          []uint32
	// kinds is errorPayloadKinds for the records of an error payload.
	kinds string
}

const errorPayloadKinds = "error-payload"

// valueRecordOrder is the only order the harness writes the value records of
// an equality failure in; errorPayloadOrder that of an error payload.
var (
	valueRecordOrder  = []EventKind{EventExpectedValue, EventExpectedValueHigh, EventActualValue, EventActualValueHigh}
	errorPayloadOrder = []EventKind{EventErrorPayload, EventErrorPayloadHigh}
)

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
	order := valueRecordOrder
	if event.Kind >= EventErrorPayload {
		order = errorPayloadOrder
	}
	if c.pending.test != event.Test || c.pending.assertion != event.Assertion || next >= len(order) || order[next] != event.Kind {
		return fmt.Errorf("value record %d for AssertionId %d of TestId %d out of order", event.Kind, event.Assertion, event.Test)
	}
	assertion := c.assertion(event)
	if assertion == nil || order[0] == EventExpectedValue && assertion.Values == nil || order[0] == EventErrorPayload && len(assertion.ErrorPayloads) == 0 {
		return fmt.Errorf("value record for AssertionId %d of TestId %d, which carries no values", event.Assertion, event.Test)
	}
	c.pending.halves = append(c.pending.halves, event.Payload)
	if order[0] == EventErrorPayload {
		c.pending.kinds = errorPayloadKinds
	}
	return nil
}

// takeValues returns the rendered expected and actual values of an equality
// failure, which must be complete when its assertion carries values.
func (c *eventCollector) takeValues(event Event, assertion *Assertion) (expected, actual string, err error) {
	pending := c.pending
	c.pending = nil
	if assertion.Values != nil && assertion.Values.Kind == "string" {
		return c.takeTextValues(event, pending)
	}
	if assertion.Values == nil {
		if pending != nil {
			return "", "", fmt.Errorf("value records before AssertionId %d of TestId %d, which carries no values", event.Assertion, event.Test)
		}
		return "", "", nil
	}
	if pending == nil || pending.assertion != event.Assertion || len(pending.halves) != len(valueRecordOrder) || pending.errorPayload() {
		return "", "", fmt.Errorf("equality failure AssertionId %d of TestId %d without its values", event.Assertion, event.Test)
	}
	expectedBits := uint64(pending.halves[1])<<32 | uint64(pending.halves[0])
	actualBits := uint64(pending.halves[3])<<32 | uint64(pending.halves[2])
	return assertion.Values.Render(expectedBits), assertion.Values.Render(actualBits), nil
}

// errorPayload reports whether the collected halves are an error payload.
func (p *pendingValues) errorPayload() bool {
	return len(p.halves) == len(errorPayloadOrder) && p.kinds == errorPayloadKinds
}

// takeErrorPayload returns the rendered scalar payload of an unexpected
// union error; the variant (by its identity) decides whether one is carried.
// Rules: rules/tooling/testing.md — §§ 10.3, 36.1.
func (c *eventCollector) takeErrorPayload(event Event, assertion *Assertion) (string, error) {
	pending := c.pending
	c.pending = nil
	format := assertion.ErrorPayloads[event.Payload]
	if format == nil {
		if pending != nil {
			return "", fmt.Errorf("payload records before AssertionId %d of TestId %d, whose error carries none", event.Assertion, event.Test)
		}
		return "", nil
	}
	if pending == nil || pending.assertion != event.Assertion || !pending.errorPayload() {
		return "", fmt.Errorf("unexpected-error AssertionId %d of TestId %d without its payload", event.Assertion, event.Test)
	}
	return format.Render(uint64(pending.halves[1])<<32 | uint64(pending.halves[0])), nil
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
