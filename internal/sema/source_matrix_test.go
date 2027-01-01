package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/testsupport"
)

// TestLambdaMatrix checks the parser, ownership, borrow and escape answer for
// every program of the lambda matrix: a valid one has no error, an invalid one
// has exactly the error it names, and a second analysis says the same.
// Rules: rules/declarations/lambda-functions.md — §§ 2–36, 48.
func TestLambdaMatrix(t *testing.T) {
	checkSourceMatrix(t, "lambda_matrix")
}

// TestGenericMatrix checks the same of generic declarations, their inference,
// constraints, ownership and instances.
// Rules: rules/declarations/generics.md — §§ 2–35, 39.
func TestGenericMatrix(t *testing.T) {
	checkSourceMatrix(t, "generic_matrix")
}

// checkSourceMatrix analyzes the syntax tree of every program of one matrix
// twice and compares its errors with the one it names.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
func checkSourceMatrix(t *testing.T, matrix string) {
	t.Helper()
	cases, err := testsupport.LoadSourceMatrix("../../testdata/" + matrix)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			parsed := parser.New(lexer.NewWithFile(test.Source, test.Name+".sec")).Parse()
			for range 2 {
				var messages []string
				for _, reported := range parsed.Diagnostics {
					messages = append(messages, reported.Message)
				}
				for _, reported := range NewAnalyzer().Analyze(parsed.Program) {
					if reported.Severity == "" || reported.Severity == diagnostics.SeverityError {
						messages = append(messages, reported.Error())
					}
				}
				if test.Want == "" && len(messages) != 0 || test.Want != "" && (len(messages) != 1 || !strings.Contains(messages[0], test.Want)) {
					t.Fatalf("errors %q, want %q", messages, test.Want)
				}
			}
		})
	}
}
