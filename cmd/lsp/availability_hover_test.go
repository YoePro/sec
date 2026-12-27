package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover on `is available` says whether the test is decided at compile time, and
// hover on a discard, a replacement and a return says when it has to look at
// run time and where the value may have ended.
// Rules: rules/memory/ownership.md — §§ 21.3, 34; rules/tooling/lsp.md — "Hover".
func TestAvailabilityHover(t *testing.T) {
	text := `module main

type Res struct {
    id: int,
}

impl Res {
    free {
    }
}

fn Take(-> r: Res) int {
    return r.id
}

fn Known() int {
    let a := Res { id: 1 }
    if a is available {
        return Take(<-a)
    }
    return 0
}

fn Tested(c: bool) int {
    let b := Res { id: 1 }
    if c {
        discard Take(<-b)
    }
    if b is not available {
        return 0
    }
    return Take(<-b)
}

fn Ends(c: bool) int {
    let d := Res { id: 1 }
    let mut e := Res { id: 2 }
    let f := Res { id: 3 }
    if c {
        discard Take(<-d)
        discard Take(<-e)
        discard Take(<-f)
    }
    discard d
    e = Res { id: 4 }
    return 5
}

fn Main() int {
    return Known() + Tested(true) + Ends(false)
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	line := func(marker string) string {
		return " " + string(rune('0'+(strings.Count(text[:strings.Index(text, marker)], "\n")+1)/10)) +
			string(rune('0'+(strings.Count(text[:strings.Index(text, marker)], "\n")+1)%10))
	}
	for _, test := range []struct {
		before, at string
		want       string
	}{
		{"if a ", "is available", "`a is available`: always true here; decided at compile time"},
		{"if b ", "is not", "`b`: tested at run time; the value may have ended on line" + line("Take(<-b)")},
		{"", "discard d", "`d`: destroys at run time only what is still held; the value may have ended on line" + line("Take(<-d)")},
		{"", "e = Res { id: 4", "`e`: destroys the old value at run time only if one is still held; the value may have ended on line" + line("Take(<-e)")},
		{"", "return 5", "`f`: destroyed at run time on this exit (return) only if still held; the value may have ended on line" + line("Take(<-f)")},
	} {
		index := strings.Index(text, test.before+test.at)
		if index < 0 {
			t.Fatalf("marker %q missing", test.at)
		}
		hover, _ := hoverForSource(uri, text, offsetPosition(text, index+len(test.before)))
		if !strings.Contains(hover.Contents.Value, "**Availability**") || !strings.Contains(hover.Contents.Value, test.want) {
			t.Errorf("%q: hover lacks %q:\n%s", test.at, test.want, hover.Contents.Value)
		}
	}
	// A return that ends its owners on every path says nothing.
	if hover, _ := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "return Take(<-a)"))); strings.Contains(hover.Contents.Value, "**Availability**") {
		t.Errorf("decided exit got an availability section: %s", hover.Contents.Value)
	}
}
