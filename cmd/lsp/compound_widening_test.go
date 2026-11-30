package main

import (
	"os"
	"testing"
)

// TestCompoundWideningLSP shares compiler operand/store decisions; equal
// widths never erase destination identity. Rules: rules/foundations/operators.md § 17(10).
func TestCompoundWideningLSP(t *testing.T) {
	for _, item := range []struct {
		name string
		want int
	}{{"valid", 0}, {"invalid", 6}} {
		data, err := os.ReadFile("../../testdata/sema/compound_widening/" + item.name + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, d := range analyze("file:///compound-widening/"+item.name+".sec", string(data)) {
			if d.Severity == 1 {
				count++
			}
		}
		if count != item.want {
			t.Fatalf("%s: errors=%d want=%d", item.name, count, item.want)
		}
	}
}
