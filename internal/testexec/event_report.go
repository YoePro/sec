package testexec

import (
	"fmt"
	"slices"

	"sec/internal/sema"
)

// Assertion is the host-side metadata of one test event site, by compact
// AssertionId; the event transport itself carries no text (testing.md
// §§ 31.3, 35.4, 36.2).
type Assertion struct {
	ID      uint32
	Kind    string
	Source  sema.TestSourceLocation
	Message string
	// RuntimeMessage: the event carries the message itself.
	RuntimeMessage bool
	// ErrorType names the static error type of an unexpected-error site;
	// ErrorValues renders its integer error identities, when known.
	ErrorType   string
	ErrorValues map[uint32]string
	// ErrorPayloads renders, by error identity, the scalar payload an
	// unexpected union error of that variant carries (testing.md § 10.3).
	ErrorPayloads map[uint32]*ValueFormat
	// Values renders the expected and actual values the failure of an
	// equality site carries; nil when it carries none (§ 19.4 fallback).
	Values *ValueFormat
	// Equality marks an ExpectEqual/RequireEqual site; ComparedType names
	// the compared type its failure reports (testing.md §§ 19.1, 19.4).
	Equality     bool
	ComparedType string
}

// eventKindNames maps assertion event codes to the Semantic IR event kinds
// that Assertion.Kind records.
var eventKindNames = map[EventKind]string{
	EventExpectFailed:    "expect-failed",
	EventRequireFailed:   "require-failed",
	EventFail:            "fail",
	EventSkip:            "skip",
	EventLog:             "log",
	EventUnexpectedError: "unexpected-error",
}

// eventCollector turns one harness event stream into a Report using the
// host-side test metadata. It accepts only the order the static harness
// produces: RunStarted, then per test TestStarted, its assertion events and
// properly nested SubtestStarted/SubtestFinished pairs, TestFinished, then
// RunFinished. Each subtest is its own invocation whose identity extends the
// enclosing one by the subtest name.
//
// Rules:
//   - rules/tooling/testing.md — §§ 6.4, 22, 29.2, 31, 36.1–36.3, 37
type eventCollector struct {
	request  Request
	byID     map[uint32]*Test
	report   Report
	started  bool
	finished bool
	active   *Test
	// frames are the running invocations of the active test: the test body
	// first, then each started, unfinished subtest.
	frames []invocationFrame
	done   map[uint32]bool
	// stopped is set when fail-fast ended the run after a failed test.
	stopped bool
	// pending holds the value records of the next equality failure.
	pending *pendingValues
	// texts holds the runtime texts of the next event.
	texts pendingTexts
}

// invocationFrame is one running invocation and its subtest site (0 for the
// test body).
//
// slot is the frame's position in the report, reserved when it starts so the
// report lists invocations in start order (a parent before its children);
// -1 suppresses a duplicate sibling and its descendants, whose identities
// would not be unique. children are the names of started child subtests and
// hostFailed forces a Failed outcome after a harness failure such as a
// duplicate sibling name.
type invocationFrame struct {
	site       uint32
	invocation Invocation
	slot       int
	children   map[string]bool
	hostFailed bool
}

// DuplicateSubtestFailure is the failure kind of a parent invocation that
// started two sibling subtests with the same name (testing.md § 22.9).
const DuplicateSubtestFailure = "duplicate-subtest"

// InvalidSubtestNameFailure is the failure kind of a parent invocation that
// started a subtest with an empty or untransportable name (§§ 22.10-22.11).
const InvalidSubtestNameFailure = "invalid-subtest-name"

// reserve appends an unfinished invocation and returns its report slot.
// Rules: rules/tooling/testing.md — §§ 6.4, 31.2.
func (c *eventCollector) reserve(invocation Invocation) int {
	c.report.Invocations = append(c.report.Invocations, invocation)
	return len(c.report.Invocations) - 1
}

// finalReport is the report without the invocations a cut run never
// finished; those tests are attributed by the run's fault instead.
// Rules: rules/tooling/testing.md — §§ 37.1–37.4.
func (c *eventCollector) finalReport() Report {
	report := c.report
	report.Invocations = slices.DeleteFunc(slices.Clone(report.Invocations), func(invocation Invocation) bool {
		return invocation.Outcome == ""
	})
	return report
}

func newEventCollector(request Request) *eventCollector {
	collector := &eventCollector{request: request, byID: map[uint32]*Test{}, done: map[uint32]bool{}}
	collector.report = Report{RunID: request.RunID, PlanID: request.Artifact.PlanID}
	for index := range request.Artifact.Tests {
		test := &request.Artifact.Tests[index]
		collector.byID[test.ID] = test
	}
	return collector
}

// accept applies one event. It returns stop when fail-fast ends the run.
func (c *eventCollector) accept(event Event) (stop bool, err error) {
	if c.finished || c.stopped {
		return false, fmt.Errorf("test event %d after the end of the run", event.Kind)
	}
	if !c.started && event.Kind != EventRunStarted {
		return false, fmt.Errorf("test event %d before RunStarted", event.Kind)
	}
	if event.Kind >= EventMessageText && event.Kind <= EventActualTextBytes {
		return false, c.acceptText(event)
	}
	if err := c.texts.belongTo(event); err != nil {
		return false, err
	}
	isValue := event.Kind >= EventExpectedValue && event.Kind <= EventErrorPayloadHigh
	if c.pending != nil && !isValue && event.Kind != EventExpectFailed && event.Kind != EventRequireFailed && event.Kind != EventUnexpectedError {
		return false, fmt.Errorf("value records of AssertionId %d without their failure", c.pending.assertion)
	}
	if isValue {
		return false, c.acceptValue(event)
	}
	switch event.Kind {
	case EventRunStarted:
		if c.started {
			return false, fmt.Errorf("duplicate RunStarted")
		}
		if int(event.Payload) != len(c.request.Artifact.Tests) {
			return false, fmt.Errorf("harness runs %d tests, %d were selected", event.Payload, len(c.request.Artifact.Tests))
		}
		c.started = true
	case EventTestStarted:
		test := c.byID[event.Test]
		if test == nil || c.done[event.Test] || c.active != nil {
			return false, fmt.Errorf("unexpected TestStarted for TestId %d", event.Test)
		}
		c.active = test
		invocation := Invocation{Identity: test.Identity, Source: test.Source}
		c.frames = []invocationFrame{{invocation: invocation, slot: c.reserve(invocation)}}
	case EventTestFinished:
		if c.active == nil || c.active.ID != event.Test || len(c.frames) != 1 {
			return false, fmt.Errorf("TestFinished for TestId %d without its TestStarted or with a running subtest", event.Test)
		}
		outcome, err := c.finishInvocation(event)
		if err != nil {
			return false, err
		}
		c.done[event.Test] = true
		c.active = nil
		if rest := c.unstarted(); outcome == Failed && c.request.FailFast && len(rest) > 0 {
			c.stopped = true
			c.report.NotRun = rest
			return true, nil
		}
	case EventRunFinished:
		if c.active != nil || len(c.done) != len(c.request.Artifact.Tests) || int(event.Payload) != len(c.request.Artifact.Tests) {
			return false, fmt.Errorf("RunFinished before every selected test finished")
		}
		c.finished = true
	case EventSubtestStarted:
		return false, c.startSubtest(event)
	case EventSubtestFinished:
		if c.active == nil || c.active.ID != event.Test || len(c.frames) < 2 || c.frames[len(c.frames)-1].site != event.Assertion {
			return false, fmt.Errorf("SubtestFinished for site %d of TestId %d without its SubtestStarted", event.Assertion, event.Test)
		}
		if _, err := c.finishInvocation(event); err != nil {
			return false, err
		}
	default:
		return false, c.acceptAssertion(event)
	}
	return false, nil
}

// startSubtest opens the invocation of one subtest site of the active test;
// its parent must be the innermost running invocation (testing.md § 22.4).
func (c *eventCollector) startSubtest(event Event) error {
	if c.active == nil || c.active.ID != event.Test {
		return fmt.Errorf("SubtestStarted for TestId %d outside its invocation", event.Test)
	}
	parent := &c.frames[len(c.frames)-1]
	for _, subtest := range c.active.Subtests {
		if subtest.Site != event.Assertion {
			continue
		}
		name, invalid, err := c.subtestName(subtest)
		if err != nil {
			return err
		}
		if subtest.Parent != parent.site {
			return fmt.Errorf("SubtestStarted for site %d of TestId %d outside its parent", event.Assertion, event.Test)
		}
		identity := parent.invocation.Identity
		identity.Path = append(slices.Clone(identity.Path), name)
		invocation := Invocation{Identity: identity, Source: subtest.Source}
		slot := -1
		switch {
		case parent.slot < 0:
			// Below a suppressed duplicate.
		case invalid != "":
			// § 22.10: an empty name, or one too long to keep its identity,
			// fails the invocation that requested the subtest.
			parent.invocation.Failures = append(parent.invocation.Failures, Failure{Source: subtest.Source, Kind: InvalidSubtestNameFailure, Message: invalid})
			parent.hostFailed = true
		case parent.children[name]:
			// § 22.9: a duplicate sibling identity is a harness failure of
			// the parent; the duplicate itself still runs but has no
			// identity of its own to report.
			parent.invocation.Failures = append(parent.invocation.Failures, Failure{Source: subtest.Source, Kind: DuplicateSubtestFailure,
				Message: fmt.Sprintf("duplicate sibling subtest name %q", name)})
			parent.hostFailed = true
		default:
			if parent.children == nil {
				parent.children = map[string]bool{}
			}
			parent.children[name] = true
			slot = c.reserve(invocation)
		}
		c.frames = append(c.frames, invocationFrame{site: subtest.Site, invocation: invocation, slot: slot})
		return nil
	}
	return fmt.Errorf("SubtestStarted names unknown site %d of TestId %d", event.Assertion, event.Test)
}

// finishInvocation completes the innermost running invocation with the
// outcome the harness reports and records it.
func (c *eventCollector) finishInvocation(event Event) (Outcome, error) {
	outcome, ok := map[uint32]Outcome{0: Passed, 1: Failed, 2: Skipped}[event.Payload]
	if !ok {
		return "", fmt.Errorf("unknown outcome %d for TestId %d", event.Payload, event.Test)
	}
	frame := &c.frames[len(c.frames)-1]
	if frame.hostFailed {
		outcome = Failed
	}
	if outcome != Skipped {
		frame.invocation.Message = ""
	}
	frame.invocation.Outcome = outcome
	if frame.slot >= 0 {
		c.report.Invocations[frame.slot] = frame.invocation
	}
	hostFailed := frame.hostFailed
	c.frames = c.frames[:len(c.frames)-1]
	if hostFailed && len(c.frames) > 0 {
		// § 22.7: a failed child marks every enclosing invocation failed.
		c.frames[len(c.frames)-1].hostFailed = true
	}
	return outcome, nil
}

// acceptAssertion attaches an assertion event of the innermost running
// invocation of the active test.
func (c *eventCollector) acceptAssertion(event Event) error {
	kind, known := eventKindNames[event.Kind]
	if !known {
		return fmt.Errorf("unknown test event kind %d", event.Kind)
	}
	if c.active == nil || c.active.ID != event.Test {
		return fmt.Errorf("%s event for TestId %d outside its invocation", kind, event.Test)
	}
	assertion := c.assertion(event)
	if assertion == nil || assertion.Kind != kind {
		return fmt.Errorf("%s event names unknown AssertionId %d of TestId %d", kind, event.Assertion, event.Test)
	}
	current := &c.frames[len(c.frames)-1].invocation
	message, err := c.takeMessage(event, assertion)
	if err != nil {
		return err
	}
	switch event.Kind {
	case EventSkip:
		current.Message = message
	case EventLog:
		current.Logs = append(current.Logs, message)
	case EventUnexpectedError:
		rendered, ok := assertion.ErrorValues[event.Payload]
		if !ok {
			rendered = fmt.Sprintf("%s (error identity %d)", assertion.ErrorType, event.Payload)
		}
		payload, err := c.takeErrorPayload(event, assertion)
		if err != nil {
			return err
		}
		if payload != "" {
			rendered += "(" + payload + ")"
		}
		current.Failures = append(current.Failures, Failure{Source: assertion.Source, Kind: kind, UnexpectedError: rendered})
	default:
		failure := Failure{Source: assertion.Source, Kind: kind, Message: message}
		if assertion.Equality {
			failure.NotEqual, failure.Type = true, assertion.ComparedType
		}
		expected, actual, err := c.takeValues(event, assertion)
		if err != nil {
			return err
		}
		failure.Expected, failure.Actual = expected, actual
		current.Failures = append(current.Failures, failure)
	}
	if len(c.texts.entries) != 0 {
		return fmt.Errorf("%s event AssertionId %d of TestId %d carries values its metadata does not name", kind, event.Assertion, event.Test)
	}
	return nil
}

// assertion finds the host-side metadata of an event's AssertionId in the
// active test.
func (c *eventCollector) assertion(event Event) *Assertion {
	for index := range c.active.Assertions {
		if c.active.Assertions[index].ID == event.Assertion {
			return &c.active.Assertions[index]
		}
	}
	return nil
}

// unstarted lists the selected tests that never started, in selection order.
func (c *eventCollector) unstarted() []sema.TestIdentity {
	var identities []sema.TestIdentity
	for _, test := range c.request.Artifact.Tests {
		if !c.done[test.ID] && (c.active == nil || c.active.ID != test.ID) {
			identities = append(identities, test.Identity)
		}
	}
	return identities
}

// activeIdentity is the attribution of a fault: the started, unfinished test.
func (c *eventCollector) activeIdentity() *sema.TestIdentity {
	if c.active == nil {
		return nil
	}
	identity := c.active.Identity
	return &identity
}

// complete reports whether the stream ended the run as the harness does.
func (c *eventCollector) complete() bool { return c.finished || c.stopped }
