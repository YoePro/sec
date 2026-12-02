package formatter

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"sec/internal/cst"
)

// TestOwnershipPreservationGate exercises semantic changes that must be refused
// even if both source texts parse, and trivia changes that remain legitimate.
// Rules: rules/memory/ownership.md §34; rules/tooling/formatter.md §21(7–9).
func TestOwnershipPreservationGate(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		want                bool
	}{
		{"move declaration becomes copy", "let a :<- b", "let a := b", false},
		{"assignment becomes move", "a = b", "a <- b", false},
		{"call loses move", "Use(<-a)", "Use(a)", false},
		{"capture loses move", "capture(<-a) fn() int { return a }", "capture(a) fn() int { return a }", false},
		{"return gains move", "return a", "return <-a", false},
		{"parameter loses consume", "fn Use(->a: int) void {}", "fn Use(a: int) void {}", false},
		{"markers change order", "let a :<- b\na <- c", "a <- c\nlet a :<- b", false},
		{"spacing and comments", "Use( <- /* source */ a )", "Use(<- /* source */ a)", true},
		{"literal is not a marker", "Use(\"<-\")", "Use(\"->\")", true},
		{"comment is not a marker", "// <-\nUse(a)", "// ->\nUse(a)", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := sameOwnershipMarkers(cst.Build(test.before, ""), cst.Build(test.after, "")); got != test.want {
				t.Fatalf("ownership preservation = %t, want %t", got, test.want)
			}
		})
	}
}

// TestOwnershipV2FormatterConformance covers declaration and replacement moves,
// consuming parameters, projected arguments, ordinary values, captures, return
// forwarding and availability tests without semantic normalization. Existing
// golden tests independently check canonical attached marker spacing.
// Rules: rules/memory/ownership.md §34; rules/tooling/formatter.md §§21,25,29.
func TestOwnershipV2FormatterConformance(t *testing.T) {
	source := `module formatting

fn Use( -> value:int, plain:int ) int {
let mut target :<- value
target <- plain
let projected :<- object.Field
let f := capture( <- projected,plain ) fn()int {
return <- projected
}
let g := capture(ref plain) fn()int {
return *plain
}
Consume( <- object.Field, Create(), plain )
if target is not available {
target <- Create()
}
// <- and -> in this comment are not ownership operations.
let text := "return <-target; capture(<-target)"
return plain
}
`
	before := ownershipSyntax(t, source)
	for _, width := range []int{2, 4, 6} {
		for _, style := range []VerticalStyle{VerticalCompact, VerticalStructured} {
			for _, fix := range []bool{false, true} {
				t.Run(fmt.Sprintf("width%d/style%s/fix%t", width, style, fix), func(t *testing.T) {
					options := Options{IndentationWidth: width, VerticalStyle: style, Fix: fix}
					input := strings.ReplaceAll(source, "\n", "\r\n")
					got := Format(Source{Text: input}, options)
					if got.Malformed || got.Text == input {
						t.Fatalf("valid source was not formatted: %+v", got)
					}
					if after := ownershipSyntax(t, got.Text); !reflect.DeepEqual(before, after) {
						t.Fatalf("changed ownership syntax: before %v, after %v", before, after)
					}
					for _, required := range []string{"target :<- value", "target <- plain", "Consume(<-object.Field, Create(), plain)", "return <-projected", "return plain", "if target is not available {", "// <- and -> in this comment", `"return <-target; capture(<-target)"`} {
						if !strings.Contains(got.Text, required) {
							t.Fatalf("lost %q:\n%s", required, got.Text)
						}
					}
					if again := Format(Source{Text: got.Text}, options); again.Malformed || again.Text != got.Text {
						t.Fatalf("non-idempotent formatting:\n%s", again.Text)
					}
				})
			}
		}
	}
}
