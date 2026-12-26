package main

import (
	"os"
	"strings"
	"testing"
)

// TestUnitConversionHover shows transform, Reference, rounding, constant and
// failures of explicit conversions exactly as Sema resolved them.
//
// Rules: rules/types/units.md — §§ 37(6), 38; rules/tooling/lsp.md — "Hover".
func TestUnitConversionHover(t *testing.T) {
	data, err := os.ReadFile("../../testdata/lsp/unit_conversion_hover.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, diagnostic := range analyze("", source) {
		if diagnostic.Severity == 1 {
			t.Fatalf("invalid fixture: %+v", diagnostic)
		}
	}
	for _, test := range []struct {
		marker, selected string
		want             []string
		absent           string
	}{
		{"decimal<dBwatt>(level)", "decimal", []string{"Conversion: `decimal<dBmw> to decimal<dBwatt>`", "Transform: `x - 30`", "Reference 0.001<watt>", "Kind UnitKind.Power", "Rounding: `none, the result is exact`"}, "May fail"},
		{"return <dBwatt>(level)", "dBwatt", []string{"Transform: `x - 30`"}, "May fail"},
		{"float64<dBmw>(power)", "float64", []string{"10 * log base 10 of (x / 0.001)", "NonFinite", "InvalidDomain", "PrecisionLoss", "requires try"}, "Source quantity"},
		{"int32<watt>(level, RoundingMode.Ceil)", "int32", []string{"Transform: `10^(x / 10)`", "RoundingMode.Ceil, once", "OutOfRange"}, "PrecisionLoss"},
		{"decimal<watt>(30<dBmw>)", "decimal", []string{"Value: `1 (known at compile time)`"}, "May fail"},
	} {
		t.Run(test.marker, func(t *testing.T) {
			offset := strings.LastIndex(source, test.marker) + strings.Index(test.marker, test.selected)
			hover, ok := hoverForSource("", source, offsetPosition(source, offset))
			if !ok {
				t.Fatal("no hover")
			}
			for _, want := range test.want {
				if !strings.Contains(hover.Contents.Value, want) {
					t.Errorf("missing %q in %s", want, hover.Contents.Value)
				}
			}
			if strings.Contains(hover.Contents.Value, test.absent) {
				t.Errorf("unexpected %q in %s", test.absent, hover.Contents.Value)
			}
		})
	}
}
