package formatter

import "testing"

// Trailing comments align once, against the final structural columns: the
// struct field type column only exists after the CST role pass, and the
// single comment-column plan that runs after it already yields the fixed
// point, so no second alignment pass is needed.
// Rules: rules/tooling/formatter.md — §§9(8–10a),12(4–6a),29.
func TestTrailingCommentsAlignAfterStructuralColumns(t *testing.T) {
	input := "module m\n\ntype Packet struct {\n    Id: int, // id\n    LongerName: string, // name\n    X: bool, // flag\n}\n"
	want := "module m\n\ntype Packet struct {\n    Id:         int,    // id\n    LongerName: string, // name\n    X:          bool,   // flag\n}\n"
	for _, options := range []Options{{}, {VerticalStyle: VerticalCompact}, {IndentationWidth: 6}} {
		got := Format(Source{Text: input}, options).Text
		if options.IndentationWidth == 6 {
			want = "module m\n\ntype Packet struct {\n      Id:         int,    // id\n      LongerName: string, // name\n      X:          bool,   // flag\n}\n"
		}
		if got != want {
			t.Fatalf("%+v:\n%s\nwant:\n%s", options, got, want)
		}
		if again := Format(Source{Text: got}, options).Text; again != got {
			t.Fatalf("%+v: not a fixed point:\n%s", options, again)
		}
	}
}
