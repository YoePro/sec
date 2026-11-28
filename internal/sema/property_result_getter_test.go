package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-150 § 4(6): an ordinary getter may have a Result property type and is
// read with ordinary try; the unsupported `try get` accessor form stays a
// parse error.
// Rules: rules/declarations/properties.md — § 6; rules/errors/errorhandling.md — § 24.2.
func TestResultValuedGetterAndNoTryGet(t *testing.T) {
	valid, err := os.ReadFile("../../testdata/sema/property_getters/result_getter_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	if errors := analyzeSourceRaw(t, string(valid)); len(errors) != 0 {
		t.Fatalf("Result-valued getter rejected: %v", errors)
	}
	invalid, err := os.ReadFile("../../testdata/sema/property_getters/try_get_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.New(string(invalid)))
	p.ParseProgram()
	if len(p.Errors()) == 0 || !strings.Contains(strings.Join(p.Errors(), "\n"), "expected 'set', got \"get\"") {
		t.Fatalf("try get must stay a parse error: %v", p.Errors())
	}
}
