package main

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestLambdaMatrixDiagnosticsInEditor checks that the editor reports the errors
// the compiler does. Both read one Sema, which checks the whole matrix itself,
// so the editor takes one program for each part that can reject a lambda.
// Rules: rules/declarations/lambda-functions.md — § 45; rules/tooling/lsp.md — Diagnostics.
func TestLambdaMatrixDiagnosticsInEditor(t *testing.T) {
	checkMatrixInEditor(t, "lambda_matrix", map[string]string{
		"03_return_type_required_invalid":              "parser",
		"08_mutable_call_needs_mutable_access_invalid": "capability",
		"13_implicit_capture_invalid":                  "captures",
		"17_consuming_capture_invalid":                 "ownership",
		"20_outer_read_while_held_invalid":             "borrows",
		"24_borrow_escapes_invalid":                    "escape",
		"24_owned_capture_escapes_valid":               "nothing",
	})
}

// TestGenericMatrixDiagnosticsInEditor does the same for generic programs.
// Rules: rules/declarations/generics.md — § 35; rules/tooling/lsp.md — Diagnostics.
func TestGenericMatrixDiagnosticsInEditor(t *testing.T) {
	checkMatrixInEditor(t, "generic_matrix", map[string]string{
		"12_one_constraint_missing_invalid": "constraints",
		"15_unguaranteed_member_invalid":    "capabilities",
		"18_result_only_invalid":            "inference",
		"20_hole_invalid":                   "parser",
		"24_does_not_converge_invalid":      "specialization",
		"23_variant_as_receiver_valid":      "nothing",
	})
}

// checkMatrixInEditor compares the editor's errors with those the chosen
// programs of a matrix name.
// Rules: rules/tooling/lsp.md — Diagnostics.
func checkMatrixInEditor(t *testing.T, matrix string, chosen map[string]string) {
	t.Helper()
	cases, err := testsupport.LoadSourceMatrix("../../testdata/" + matrix)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		if chosen[test.Name] == "" {
			continue
		}
		delete(chosen, test.Name)
		var messages []string
		for _, reported := range analyze("file:///"+matrix+"/"+test.Name+".sec", test.Source) {
			if reported.Severity == 1 {
				messages = append(messages, reported.Message)
			}
		}
		if test.Want == "" && len(messages) != 0 || test.Want != "" && (len(messages) != 1 || !strings.Contains(messages[0], test.Want)) {
			t.Errorf("%s: errors %q, want %q", test.Name, messages, test.Want)
		}
	}
	if len(chosen) != 0 {
		t.Errorf("the matrix has no %v", chosen)
	}
}
