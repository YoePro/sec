package main

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

const unsafeCompletionSource = `module main

unsafe fn Danger() int {
    return 1
}

fn Fine() int {
    return 2
}

unsafe extern "C" fn ReadForeign() int

type Device struct {}

impl Device {
    unsafe fn Peek() int {
        return 3
    }

    fn Size() int {
        return 4
    }
}

fn Use(device: Device) int {
    let first := |
    let second := device.@
    return 0
}
`

func completionDetailsAt(t *testing.T, source string, marker string, other string) map[string]string {
	t.Helper()
	source = strings.Replace(source, other, "", 1)
	offset := strings.Index(source, marker)
	if offset < 0 {
		t.Fatalf("missing marker %q", marker)
	}
	text := strings.Replace(source, marker, "", 1)
	details := map[string]string{}
	for _, item := range completeSource("", text, offset) {
		details[item.Label] = item.Detail
	}
	return details
}

// Completion stays ordinary and marks callables that need an unsafe
// context: unsafe functions, unsafe extern declarations and unsafe methods
// carry an `unsafe` detail prefix, safe callables do not.
// Rules: rules/memory/unsafe.md — § 52(2).
func TestCompletionMarksUnsafeCallables(t *testing.T) {
	global := completionDetailsAt(t, unsafeCompletionSource, "|", "@")
	for name, want := range map[string]string{"Danger": "unsafe int", "ReadForeign": "unsafe int", "Fine": "int"} {
		if got, ok := global[name]; !ok || got != want {
			t.Fatalf("%s detail = %q (present %v), want %q; items %v", name, got, ok, want, global)
		}
	}
	member := completionDetailsAt(t, unsafeCompletionSource, "@", "|")
	for name, want := range map[string]string{"Peek": "unsafe int", "Size": "int"} {
		if got, ok := member[name]; !ok || got != want {
			t.Fatalf("%s detail = %q (present %v), want %q; items %v", name, got, ok, want, member)
		}
	}
}

// Overload sets report how many of their overloads are unsafe.
// Rules: rules/memory/unsafe.md — § 52(2).
func TestFunctionCompletionDetailCountsUnsafeOverloads(t *testing.T) {
	cases := []struct {
		unsafe []bool
		want   string
	}{
		{[]bool{false, false}, "2 overloads"},
		{[]bool{true, true}, "2 unsafe overloads"},
		{[]bool{true, false, false}, "3 overloads (1 unsafe)"},
	}
	for _, test := range cases {
		functions := []sema.Function{}
		for _, unsafe := range test.unsafe {
			functions = append(functions, sema.Function{Unsafe: unsafe})
		}
		if got := functionCompletionDetail(functions); got != test.want {
			t.Fatalf("detail %v = %q, want %q", test.unsafe, got, test.want)
		}
	}
}
