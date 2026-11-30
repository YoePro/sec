package main

import "testing"

// TestCompoundWideningCLI keeps the common-type rule and destination errors
// identical at the compiler boundary. Rules: rules/foundations/operators.md § 17(10).
func TestCompoundWideningCLI(t *testing.T) {
	for _, item := range []struct {
		name string
		want int
	}{{"valid", 0}, {"invalid", 3}} {
		_, out, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/compound_widening/"+item.name+".sec", "--diagnostic-format=json")
		if code != item.want {
			t.Fatal(item.name, code, out)
		}
	}
}
