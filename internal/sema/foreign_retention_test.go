package sema

import "testing"

const foreignRetentionPrelude = `module main
extern "C" fn look(p: ref int32) void
extern "C" fn edit(p: ref mut int32) void
extern "C" fn both(a: ref mut int32, b: ref mut int32) void
extern "C" fn keep(p: RawPtr[int32]) void
extern "C" fn give() RawPtr[int32]
`

// TestForeignBorrowsEndWithTheCall applies the only retention contract a
// foreign signature can state. A ref or ref mut parameter is borrowed for the
// call and no longer; a raw pointer borrows nothing, and what foreign code does
// with it stays with the unsafe caller.
// Rules: rules/memory/borrowing.md — § 24; rules/memory/lifetime_analysis.md —
// §§ 13.3, 23.
func TestForeignBorrowsEndWithTheCall(t *testing.T) {
	for _, test := range []struct{ name, code, body string }{
		{"free after the call", "", "let mut n: int32 := 1\n look(ref n)\n edit(ref mut n)\n n = 3\n discard n"},
		{"one place lent twice", "S1160", "let mut n: int32 := 1\n both(ref mut n, ref mut n)"},
		{"immutable source", "S1165", "let n: int32 := 1\n edit(ref mut n)"},
		{"lent while borrowed", "S1160", "let mut n: int32 := 1\n let held := ref n\n edit(ref mut n)\n discard *held"},
		{"raw pointer borrows nothing", "", "let mut n: int32 := 1\n unsafe { keep(n.Ptr) }\n n = 3\n discard n"},
		{"reference from foreign storage", "", "let from := give()\n unsafe { let held := from.AsRef\n look(held) }"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, errors := analyzeSourceWithAnalyzerRaw(t, foreignRetentionPrelude+"fn X() void {\n "+test.body+" }\n")
			if test.code == "" && len(errors) != 0 || test.code != "" && (len(errors) != 1 || errors[0].ID != test.code) {
				t.Fatalf("errors = %v, want %q", errors, test.code)
			}
		})
	}
	for _, signature := range []string{"fetch(p: ref int32) ref int32", "fetch() ref mut int32", "store(p: Option[ref int32]) void"} {
		_, errors := analyzeSourceWithAnalyzerRaw(t, "module main\nextern \"C\" fn "+signature+"\n")
		if len(errors) == 0 || errors[0].ID != "S1079" {
			t.Errorf("%s: errors = %v, want S1079", signature, errors)
		}
	}
}

// TestForeignRetentionStaysUnknown publishes what other analyses may assume
// after a foreign call: nothing kept for a borrow, unknown for an address.
// Rules: rules/memory/borrowing.md — §§ 24(2)-(4), 28(4); rules/memory/lifetime_analysis.md — § 23.2(3).
func TestForeignRetentionStaysUnknown(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, foreignRetentionPrelude+`fn Lend(n: ref int32) void { look(n) }
fn Hand(p: RawPtr[int32]) void { keep(p) }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	retained := map[string]bool{}
	for _, fact := range analyzer.escapeAnalysis.Facts() {
		if fact.Mode == EscapeModeForeignRetention {
			if !fact.Unknown || fact.Destination != EscapeDestinationForeignCode {
				t.Errorf("foreign retention is a guess: %+v", fact)
			}
			retained[string(fact.Callable)] = true
		}
	}
	if len(retained) != 1 {
		t.Fatalf("callables with foreign retention = %v, want only Hand", retained)
	}
}
