package testsupport

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func compilerSuiteForTest() CompilerSuite {
	return CompilerSuite{Schema: CompilerSuiteSchema, Cases: []CompilerTestCase{{ID: "case-1", Fixture: "input.txt", Contract: "independent-test-oracle", Expect: CompilerExpectation{Mode: FactsExactly, Required: []CompilerFact{{Kind: "value", Value: "expected"}}}, Matrix: MatrixSpec{Requirements: []MatrixRequirement{{ID: "obligation-1", Intent: "execute"}}}}}}
}

func TestCompilerMetadataStrictSchema(t *testing.T) {
	original := compilerSuiteForTest()
	encoded, err := EncodeCompilerSuite(original)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCompilerSuite(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	again, err := EncodeCompilerSuite(decoded)
	if err != nil || !bytes.Equal(encoded, again) {
		t.Fatal("unstable round trip", err)
	}
	if original.Cases[0].Expect.Forbidden != nil {
		t.Fatal("encoding mutated caller")
	}
	for name, bad := range map[string][]byte{
		"version":            bytes.Replace(encoded, []byte(CompilerSuiteSchema), []byte("sec.compiler-tests/v2"), 1),
		"unknown-root":       append([]byte(`{"unexpected":true,`), encoded[1:]...),
		"case-alias":         bytes.Replace(encoded, []byte(`"id"`), []byte(`"ID"`), 1),
		"unknown-nested":     bytes.Replace(encoded, []byte(`"intent": "execute"`), []byte(`"intent": "execute", "ignore_errors": true`), 1),
		"duplicate-key":      append([]byte(`{"schema":"sec.compiler-tests/v1",`), encoded[1:]...),
		"duplicate-escaped":  append([]byte(`{"\u0073chema":"sec.compiler-tests/v1",`), encoded[1:]...),
		"missing-oracle":     bytes.Replace(encoded, []byte(`"expect"`), []byte(`"EXPECT"`), 1),
		"unknown-mode":       bytes.Replace(encoded, []byte(`"exactly"`), []byte(`"optional"`), 1),
		"unknown-kind":       bytes.Replace(encoded, []byte(`"value"`), []byte(`"diagnositc"`), 1),
		"unknown-diagnostic": bytes.Replace(bytes.Replace(encoded, []byte(`"kind": "value"`), []byte(`"kind": "diagnostic"`), 1), []byte(`"expected"`), []byte(`"S999999"`), 1),
		"traversal":          bytes.Replace(encoded, []byte(`"input.txt"`), []byte(`"../input.txt"`), 1),
		"missing-required":   bytes.Replace(encoded, []byte(`"required"`), []byte(`"unknown_required"`), 1),
		"null-root":          []byte("null"), "null-cases": []byte(`{"schema":"sec.compiler-tests/v1","cases":null}`),
		"trailing": append(bytes.Clone(encoded), []byte(" {}")...), "truncated": encoded[:len(encoded)-1],
		"invalid-utf8": append(bytes.Clone(encoded), 0xff), "large": []byte(strings.Repeat(" ", 1<<20+1)),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := DecodeCompilerSuite(bytes.NewReader(bad))
			if err == nil || got.Schema != "" || len(got.Cases) != 0 {
				t.Fatal("malformed metadata installed", got, err)
			}
		})
	}
	var raw map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	first := raw["cases"].([]any)[0].(map[string]any)
	delete(first["expect"].(map[string]any), "required")
	missing, _ := json.Marshal(raw)
	if _, err := DecodeCompilerSuite(bytes.NewReader(missing)); err == nil {
		t.Fatal("omitted required assertion silently became an empty oracle")
	}
	// A real persistent adopter is decoded by the same strict format service.
	file, err := os.Open("../../testdata/compiler_testing/reference_stores.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	real, err := DecodeCompilerSuite(file)
	if err != nil || len(real.Cases) != 2 {
		t.Fatal(real, err)
	}
}

func TestCompilerMetadataRejectsWeakOracles(t *testing.T) {
	for _, mutate := range []func(*CompilerTestCase){
		func(c *CompilerTestCase) { c.ID = "" }, func(c *CompilerTestCase) { c.Contract = "" }, func(c *CompilerTestCase) { c.Expect.Mode = FactsContain; c.Expect.Required = nil }, func(c *CompilerTestCase) { c.Expect.Forbidden = c.Expect.Required }, func(c *CompilerTestCase) { c.Fixture = "." }, func(c *CompilerTestCase) { c.Fixture = `dir\input.txt` }, func(c *CompilerTestCase) { c.Matrix.Requirements = nil }, func(c *CompilerTestCase) { c.Artifacts = []string{"../outside"} },
	} {
		s := compilerSuiteForTest()
		mutate(&s.Cases[0])
		if _, err := EncodeCompilerSuite(s); err == nil {
			t.Fatal("weak or malformed metadata accepted", s)
		}
	}
	s := compilerSuiteForTest()
	s.Cases = append(s.Cases, s.Cases[0])
	if ValidateCompilerSuite(s) == nil {
		t.Fatal("duplicate identities")
	}
	if _, err := DecodeCompilerSuite(nil); err == nil {
		t.Fatal("nil metadata reader")
	}
}
