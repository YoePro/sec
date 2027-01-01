package sema

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestNamedExecutionHandleOperations checks canonical lifecycle contracts for
// each nominal owner and its underlying carrier on the same operation source.
// Diagnosing the named spelling alone cannot establish carrier parity.
// Rules: rules/types/types.md §22.1(13); tasks.md §§7,16–17,22;
// threads.md §§34,38–39,44–45; applied MD-166 correction §§2(5–6),3(3).
func TestNamedExecutionHandleOperations(t *testing.T) {
	cases, err := testsupport.LoadSourceMatrix("../../testdata/sema/named_execution_handles/operations")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			a, failures := analyzeSourceWithAnalyzer(t, test.Source)
			carrier, ok := executionHandleCarrier(a.types["Job"])
			if !ok {
				t.Fatal("fixture did not resolve a concrete owning carrier")
			}
			check := func(failures []Error) {
				t.Helper()
				if test.Want == "" {
					if len(failures) != 0 {
						t.Fatal(failures)
					}
					return
				}
				if len(failures) != 1 || !strings.Contains(failures[0].Message, test.Want) {
					t.Fatalf("want one %q diagnostic, got %+v", test.Want, failures)
				}
			}
			check(failures)
			// Preserve the fixture's declarations; replace just the parameter's
			// nominal view so canonical execution category and T are identical.
			source := strings.ReplaceAll(test.Source, "work: Job", "work: "+typeDisplayName(carrier))
			source = strings.ReplaceAll(source, "work: ref Job", "work: ref "+typeDisplayName(carrier))
			if source == test.Source {
				t.Fatal("fixture has no comparable owner parameter")
			}
			check(analyzeSource(t, source))
			// Reanalysis must not inherit consumed or discharged capabilities.
			check(analyzeSource(t, test.Source))
		})
	}
}
