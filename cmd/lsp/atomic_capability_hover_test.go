package main

import (
	"strings"
	"testing"
)

// TestAtomicCapabilityHover: hover on an atomic operation lists its target
// capability per execution context: the selected plan's implementation, or
// unproven on a target without the fact, never as executable validity or a
// proven unsupported capability (MD-095 T51, T53).
// Rules: rules/concurrency/atomics.md — §§ 37A(12), 48(4).
func TestAtomicCapabilityHover(t *testing.T) {
	source := "module main\n\nfn Publish() void {\n    atomic.Fence(MemoryOrder.Release)\n}\n\nfn main() int {\n    Publish()\n    return 0\n}\n"
	offset := strings.Index(source, "Fence(") + 1
	hover, ok := hoverForSource("file:///tmp/atomic_capability_hover.sec", source, offsetPosition(source, offset))
	if !ok {
		t.Fatal("no hover")
	}
	if text := hover.Contents.Value; !strings.Contains(text, "**Target capability**") || !strings.Contains(text, "- Ordinary: supported by the selected plan (") {
		t.Fatalf("supported fence:\n%s", text)
	}
	// No root reaches this fence, so its context and capability stay open.
	source = strings.Replace(source, "    Publish()\n", "", 1)
	hover, ok = hoverForSource("file:///tmp/atomic_capability_hover_open.sec", source, offsetPosition(source, offset))
	if text := hover.Contents.Value; !ok || !strings.Contains(text, "unproven, ") || strings.Contains(text, "not supported") || strings.Contains(text, "supported by") {
		t.Fatalf("open fence:\n%s", text)
	}
}
