package sema

import (
	"os"
	"testing"
)

// Arena.FromBuffer borrows mutable byte storage exclusively for the whole Arena
// lifetime: the backing is borrowed implicitly or through ref mut, local moves
// carry the borrow, Release and scope end release it, and any transfer the
// caller could not see (return, consuming call) is rejected. Arena operations
// also work through ref mut Arena, with allocations rooted in the caller.
//
// Rules:
//   - rules/memory/arena.md — § 10 "Borrowed fixed Arena", § 4.2(3), § 43, § 45(2), § 68(3)–(4)
//   - rules/analysis/escape_analysis.md — "Call-boundary semantic classification"
func TestArenaFromBufferBorrowsBackingForArenaLifetime(t *testing.T) {
	valid, err := os.ReadFile("../../testdata/sema/arena_from_buffer_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	assertSemaErrors(t, analyzeSourceRaw(t, string(valid)), nil)

	invalid, err := os.ReadFile("../../testdata/sema/arena_from_buffer_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	assertSemaErrors(t, analyzeSourceRaw(t, string(invalid)), []string{
		"cannot read buffer[0] while it is mutably borrowed at 10:24, borrow origin at 9:27, borrow holder arena keeps authority live at 9:13, arena is used here, so its borrow is still needed at 11:5",
		"cannot read buffer while it is mutably borrowed at 18:40, borrow origin at 17:27, borrow holder first keeps authority live at 17:13, first is used here, so its borrow is still needed at 19:5",
		"cannot read buffer[0] while it is mutably borrowed at 27:24, borrow origin at 25:23, borrow holder owner keeps authority live at 26:13, owner is used here, so its borrow is still needed at 28:5",
		"cannot return arena arena: its backing buffer is borrowed here and must outlive the Arena at 35:12, previous declaration at 34:23",
		"cannot return Arena.FromBuffer(...): its borrowed backing must outlive the Arena at 39:17",
		"cannot move arena arena out of its binding while it controls borrowed backing buffer at 45:15, previous declaration at 44:23",
		"cannot create mutable reference to immutable variable buffer at 50:39, buffer is declared here without mut at 49:9",
		"Arena.FromBuffer requires mutable contiguous byte storage borrowed as ref mut byte[], such as a let mut byte[] or byte[N], got int[2] at 56:39",
		"Arena.Release cannot consume arena arena through a borrowed reference at 61:5",
		"Arena.Reset requires mutable arena arena at 65:5, arena is a shared reference at 64:32",
		"Invalid: cannot use values after arena arena was reset at 71:5, values refers to storage allocated from arena arena in epoch 0 at 69:23, Reset of arena arena ends that epoch here at 70:11",
	})
}
