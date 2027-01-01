package formatter

import "testing"

// Formatting lays a declaration group out like any braced declaration body
// and changes neither its members, its comments nor the written selection.
// Rules: rules/tooling/formatter.md — §§ 5, 7, 27; rules/foundations/attributes.md — § 16.1; MD-163 T08.
func TestFormatTargetGroup(t *testing.T) {
	source := `#target( os:"linux" , arch:"any" )

module main

@target(os:"linux"){
// first
import "fmt"

@noAlloc
fn Open() void {
}
@target( arch : "amd64" )   {
type Handle struct { value: int, }
// last
}
fn Close() void {}
}
@target(arch: "arm64") { fn Other() void {} }
fn After() void {
}
`
	want := `#target(os: "linux", arch: "any")

module main

@target(os: "linux") {
    // first
    import "fmt"

    @noAlloc
    fn Open() void {
    }

    @target(arch: "amd64") {
        type Handle struct {
            value: int,
        }
        // last
    }

    fn Close() void {
    }
}

@target(arch: "arm64") {
    fn Other() void {
    }
}

fn After() void {
}
`
	for _, options := range []Options{{}, {Fix: true}} {
		got := Format(Source{Text: source}, options).Text
		if got != want {
			t.Errorf("%+v formatted as\n%s", options, got)
		}
		if again := Format(Source{Text: got}, options).Text; again != got {
			t.Errorf("%+v second pass gives\n%s", options, again)
		}
	}
}
