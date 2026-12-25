package secmlir

import (
	"testing"

	"sec/internal/ir/semantic"
)

// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 19.
func TestSpecializationAttribute(t *testing.T) {
	at := semantic.Location{File: "a \"b\".sec", Line: 3, Column: 4}
	got := specializationAttribute(&semantic.SpecializationOrigin{
		Name:        "Outer[Packet]",
		Declaration: at,
		Constraints: []semantic.SpecializationConstraint{{Parameter: "T", Interface: "main::Sized"}},
		Requests:    []semantic.SpecializationRequest{{Requester: "main::main()", Location: at}, {Location: at}},
	})
	want := `{name = "Outer[Packet]", declared = "a \22b\22.sec:3:4", constraints = ["T: main::Sized"], requests = [{by = "main::main()", at = "a \22b\22.sec:3:4"}, {by = "", at = "a \22b\22.sec:3:4"}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
