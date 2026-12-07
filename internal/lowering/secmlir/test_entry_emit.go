package secmlir

import (
	"fmt"

	semantic "sec/internal/ir/semantic"
)

// testEntryAttribute is the explicit test-entry metadata of a test body
// function: its compact TestId and identity, never derived from the symbol
// (testing.md §§ 33.1, 33.3, 36.2).
func testEntryAttribute(entry *semantic.TestEntry) string {
	return fmt.Sprintf("{id = %d : i32, module = %s, name = %s}", entry.ID, mlirString(entry.Module), mlirString(entry.Name))
}

// subtestAttribute names the root test's compact TestId and the subtest's
// compact site of an internal subtest function (testing.md §§ 22.4, 36.2).
func subtestAttribute(subtest *semantic.SubtestEntry) string {
	return fmt.Sprintf("{site = %d : i32, test = %d : i32}", subtest.Site, subtest.Test)
}

// emitTestEvent writes one logical test event with its compact AssertionId;
// an unexpected-error event carries the error value (testing.md §§ 10.3, 36).
func (e *emitter) emitTestEvent(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if operation.TestEvent == nil || len(operation.Results) != 0 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	operands, types := "", ""
	for index, operand := range operation.Operands {
		typeText, err := e.valueTypeText(operand, values)
		if err != nil {
			return err
		}
		if index > 0 {
			operands += ", "
			types += ", "
		}
		operands += valueName(operand)
		types += typeText
	}
	// A subtest event carries the subtest's compact site in the slot.
	slot := operation.TestEvent.Assertion
	if operation.TestEvent.Subtest != 0 {
		slot = operation.TestEvent.Subtest
	}
	fmt.Fprintf(&e.out, "\"sec.test.event\"(%s) <{assertion = %d : i32, kind = %s}> ", operands, slot, mlirString(string(operation.TestEvent.Kind)))
	e.emitOperationAttributes(operation, false)
	fmt.Fprintf(&e.out, ": (%s) -> ()", types)
	return nil
}
