package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// MD-150 tooling: the LSP presents float core members from the shared
// registry with their property or method shape and exact specialized type:
// on a named float, Abs is a property of the named type, Min stays a method,
// and T.Unit is an Option[string] type property.
// Rules: rules/library/core-library.md — § 9.4; MD-150 § 9(4).
func TestFloatCoreMemberToolingShapes(t *testing.T) {
	text := "module main\n\ntype Measurement float64\n\nfn Use(value: Measurement) bool {\n    let absolute := value.Abs\n    let declared := Measurement.Unit\n    discard declared\n    return absolute.IsNaN\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "Abs")+1))
	if !ok || !strings.Contains(hover.Contents.Value, "Abs") || !strings.Contains(hover.Contents.Value, "Measurement") {
		t.Fatalf("Abs hover: %v %+v", ok, hover)
	}
	unit, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "Unit")+1))
	if !ok || !strings.Contains(unit.Contents.Value, "Option[string]") {
		t.Fatalf("Unit hover: %v %+v", ok, unit)
	}
	marker := "value.Abs"
	completion := strings.Replace(text, marker, "value.", 1)
	kinds := map[string]int{}
	details := map[string]string{}
	for _, item := range completeSource("", completion, strings.Index(text, marker)+len("value.")) {
		kinds[item.Label], details[item.Label] = item.Kind, item.Detail
	}
	if kinds["Abs"] != 10 || details["Abs"] != "Measurement" || kinds["IsNaN"] != 10 || kinds["Min"] != 2 {
		t.Fatalf("member completion shapes: kinds %v details %v", kinds, details)
	}
}
