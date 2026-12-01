package sema

import (
	"strings"
	"testing"
)

const customFreeEscapePrelude = `module main

type Registry struct {
    r: ref int,
    f: fn() int,
}

fn Zero() int {
    return 0
}

type Res struct {
    v: int,
    own: ref int,
    reg: ref mut Registry,
}

`

func customFreeEscapeErrors(t *testing.T, free string) []string {
	t.Helper()
	var messages []string
	for _, err := range analyzeSourceRaw(t, customFreeEscapePrelude+"impl Res {\n    free {\n"+free+"    }\n}\n\nfn main() int {\n    return 0\n}\n") {
		messages = append(messages, err.Message)
	}
	return messages
}

// destruction.md § 15.3(2): no reference to self or its storage escapes the
// free body. Storing one through a reference field (storage self only
// borrows, which outlives it), directly, through a holder or captured in a
// closure is rejected; storing it in self's own storage or a local of free
// stays valid.
func TestCustomFreeSelfReferenceEscape(t *testing.T) {
	for name, body := range map[string]string{
		"copy of a field":                "        self.reg.r = self.own\n",
		"direct through reference field": "        self.reg.r = ref self.v\n",
		"through a local holder":         "        let v := ref self.v\n        self.reg.r = v\n",
		"captured by a closure":          "        let v := ref self.v\n        self.reg.f = capture(v) fn() int { return *v }\n",
	} {
		t.Run(name, func(t *testing.T) {
			errors := customFreeEscapeErrors(t, body)
			expected := "free cannot store a reference to self into self.reg"
			if name == "copy of a field" {
				expected = "cannot prove that reference stored in self.reg"
			}
			if len(errors) != 1 || !strings.Contains(errors[0], expected) {
				t.Fatalf("errors %v", errors)
			}
		})
	}
	for name, body := range map[string]string{
		"self's own storage": "        self.own = ref self.v\n",
		"local of free":      "        let mut local := Registry { r: ref self.v, f: Zero }\n        discard local\n",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := customFreeEscapeErrors(t, body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}
