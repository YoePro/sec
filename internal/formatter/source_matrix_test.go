package formatter

import (
	"testing"

	"sec/internal/testsupport"
)

// TestSourceMatricesAreCanonical checks that the formatter leaves every program
// of the lambda and generic matrices as it is written.
// Rules: rules/declarations/lambda-functions.md — § 2; rules/declarations/generics.md — § 32;
// rules/tooling/formatter.md — § 27.
func TestSourceMatricesAreCanonical(t *testing.T) {
	var cases []testsupport.SourceMatrixCase
	for _, matrix := range []string{"lambda_matrix", "generic_matrix"} {
		loaded, err := testsupport.LoadSourceMatrix("../../testdata/" + matrix)
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, loaded...)
	}
	for _, test := range cases {
		if got := Format(Source{Text: test.Source}, Options{}); got.Text != test.Source || test.Want == "" && got.Malformed {
			t.Errorf("%s: malformed %v, formatted as\n%s", test.Name, got.Malformed, got.Text)
		}
	}
}
