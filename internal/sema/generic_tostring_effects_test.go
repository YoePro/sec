package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A guarantee on a caller sees the ToString() its specialization selects:
// bool and string text neither allocate nor panic, an int materializes, and
// a user ToString contributes its own effects.
// Rules: rules/compiler/compiler_known_members.md — § 15(3);
// rules/compiler/monomorphization.md — §§ 5.4, 12.5.
func TestGenericToStringSpecializationEffects(t *testing.T) {
	const source = `module main

type Loud struct {
    X: int
}

impl Loud {
    fn ToString() Result[string, StringError] {
        panic "loud"
    }
}

fn Text[T](value: ref T) Result[string, StringError] {
    return value.ToString()
}

fn Each[...T](values: ...T) uint {
    let mut total: uint := 0
    for ref v in values {
        let t := try v.ToString() { Err(_) => "" }
        total += t.Len
    }
    return total
}

@NOTE
fn Check(ok: bool, text: string, n: int, loud: ref Loud) int {
    discard CALL
    return 0
}
`
	for _, test := range []struct {
		note, call string
		accepted   bool
	}{
		{"noAlloc", "Text(ref ok)", true},
		{"noAlloc", "Text(ref text)", true},
		{"noAlloc", "Text(ref n)", false},
		{"noPanic", "Text(ref ok)", true},
		{"noPanic", "Text(ref n)", true},
		{"noPanic", "Text(loud)", false},
		{"noAlloc", "Each(ok, text)", true},
		{"noAlloc", "Each(ok, n)", false},
	} {
		text := strings.NewReplacer("NOTE", test.note, "CALL", test.call).Replace(source)
		violations := 0
		for _, err := range analyzeSourceRaw(t, text) {
			if err.ID == diagnostics.NoAllocViolation || err.ID == diagnostics.NoPanicViolation {
				violations++
			}
		}
		if (violations == 0) != test.accepted {
			t.Errorf("@%s %s: %d guarantee violations, accepted should be %v", test.note, test.call, violations, test.accepted)
		}
	}
}
