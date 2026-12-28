package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover tells a view, a conversion to a parent interface and a call through a
// view apart, and a rejected interface parameter is shown as no generic or
// boxed value. Completion offers the properties of a view.
// Rules: rules/declarations/interfaces.md — §§ 7, 7.1, 7.2; rules/tooling/lsp.md — "Hover", "Completion".
func TestInterfaceViewHover(t *testing.T) {
	const text = `module main

interface Named {
    fn Id() int
}

interface Level implements Named {
    property Value: int { get
        set value }
}

type Tank struct { value: int }

impl Tank implements Level {
    fn Id() int { return 1 }
    property Value: int {
        get { return self.value }
        set value { self.value = value }
    }
}

fn Name(item: ref Named) int { return item.Id() }

fn Read(level: ref Level) int { return level.Value + Name(level) }

fn Static[T: Named](item: ref T) int { return item.Id() }

fn main() int {
    let tank := Tank { value: 2 }
    return Read(tank) + Read(ref tank) + Static(ref tank)
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	hover := func(source, marker string, skip int) string {
		t.Helper()
		at := strings.Index(source, marker)
		if at < 0 {
			t.Fatalf("no %q", marker)
		}
		result, _ := hoverForSource(uri, source, offsetPosition(source, at+skip))
		return result.Contents.Value
	}
	for _, test := range []struct {
		marker string
		skip   int
		want   string
	}{
		{"Read(tank)", 5, "dispatch table of `impl Tank implements Level`"},
		{"Read(ref tank)", 9, "nothing is allocated"},
		{"Name(level)", 5, "a view of the parent interface `Named`"},
		{"item.Id() }\n\nfn Read", 5, "at run time"},
		{"Level implements", 0, "property Value: int (get, set)"},
	} {
		if got := hover(text, test.marker, test.skip); !strings.Contains(got, test.want) {
			t.Errorf("%q: hover lacks %q:\n%s", test.marker, test.want, got)
		}
	}
	for _, test := range []struct {
		marker string
		skip   int
	}{
		{"Static(ref tank)", 11}, // a constraint makes no view
		{"item.Id() }\n\nfn main", 5},
	} {
		got := hover(text, test.marker, test.skip)
		if strings.Contains(got, "view") || strings.Contains(got, "at run time") {
			t.Errorf("%q shows a view:\n%s", test.marker, got)
		}
	}
	rejected := strings.Replace(text, "item: ref Named", "item: Named", 1)
	for _, marker := range []string{"item: Named", "Name(item"} {
		got := hover(rejected, marker, 0)
		for _, wrong := range []string{"[T", "boxed", "dispatch table"} {
			if strings.Contains(got, wrong) {
				t.Errorf("%q: a rejected parameter is shown with %q:\n%s", marker, wrong, got)
			}
		}
	}
	incomplete := strings.Replace(text, "return level.Value + Name(level)", "return level.", 1)
	at := strings.Index(incomplete, "return level.") + len("return level.")
	assertCompletionLabels(t, completeSource("file:///interface-view/main.sec", incomplete, at), []string{"Value", "Id"})
}
