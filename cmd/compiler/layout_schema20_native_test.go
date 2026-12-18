package main

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// layoutSchema20Fixtures are native programs with layout-sensitive struct,
// array, union and Result values; each exits with its default-schema status.
var layoutSchema20Fixtures = []struct {
	fixture string
	status  int
}{
	{"aggregate_values", 0}, {"tagged_values", 0}, {"string_aggregates", 0},
	{"error_variant_patterns", 0}, {"named_contract_array", 42},
}

// P24-37/39/40/44/45 (package24 §§ 31-32, 35-41; dialect v20 §§ 1-2, 10-12): at the
// explicit schema 20 the module carries its plan key and layout table, every
// layout-sensitive result names a complete record of its own type through
// #sec.layout, the module passes --sec-verify-resolved-layouts within the
// shared verifiers and runs with its default-schema status; the native
// lowering realizes every record exactly. A tampered record or reference is
// rejected, and so is a field offset the native struct does not realize.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31-32, 37-41;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — §§ 1-2, 10-12.
func TestLayoutsEmitAndRunAtSchema20(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "20")
	verify := func(module string) (string, error) {
		command := exec.Command(tool, "-", "--sec-verify-resolved-layouts", "-o", os.DevNull)
		command.Stdin = strings.NewReader(module)
		result, err := command.CombinedOutput()
		return string(result), err
	}
	refs := 0
	var sample, aggregates string
	for _, test := range layoutSchema20Fixtures {
		source := "../../testdata/build/native/" + test.fixture + ".sec"
		text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
		if code != 0 || !strings.Contains(text, "sec.dialect_version = 20 : i32") || !strings.Contains(text, "sec.layout_plan = ") {
			t.Fatalf("%s: emit-sec-mlir at schema 20: %d %s", test.fixture, code, stderr)
		}
		if result, err := verify(text); err != nil {
			t.Fatalf("%s: %v\n%s", test.fixture, err, result)
		}
		if test.fixture == "aggregate_values" {
			aggregates = text
		}
		if count := strings.Count(text, "sec.layout = #sec.layout<"); count > 0 {
			refs += count
			sample = text
		}
		err := runNativeProgram(t, source)
		var exit *exec.ExitError
		switch {
		case test.status == 0 && err != nil:
			t.Fatalf("%s: schema-20 status = %v, want 0", test.fixture, err)
		case test.status != 0 && (!errors.As(err, &exit) || exit.ExitCode() != test.status):
			t.Fatalf("%s: schema-20 status = %v, want %d", test.fixture, err, test.status)
		}
	}
	if refs == 0 {
		t.Fatal("no fixture emitted a #sec.layout reference")
	}
	stride := regexp.MustCompile(`stride = (\d+) : i64`)
	if result, err := verify(stride.ReplaceAllString(sample, "stride = 999 : i64")); err == nil || !strings.Contains(result, "not AlignUp") {
		t.Fatalf("a wrong stride was accepted: %v\n%s", err, result)
	}
	ref := regexp.MustCompile(`#sec.layout<id = \d+, `)
	if result, err := verify(ref.ReplaceAllString(sample, "#sec.layout<id = 4000000, ")); err == nil || !strings.Contains(result, "which is not in sec.layouts") {
		t.Fatalf("a dangling layout reference was accepted: %v\n%s", err, result)
	}
	// P24-44/45: the native lowering realizes the records exactly, so a
	// field offset the native struct does not have is refused.
	offsets := regexp.MustCompile(`field_offsets = \[0 : i64, (\d+) : i64`)
	tampered := offsets.ReplaceAllString(aggregates, "field_offsets = [0 : i64, 3 : i64")
	if tampered == aggregates {
		t.Fatal("aggregate_values has no two-field struct record to tamper")
	}
	lower := exec.Command(tool, "-", "--sec-lower-to-llvm=entry=", "-o", os.DevNull)
	lower.Stdin = strings.NewReader(tampered)
	if result, err := lower.CombinedOutput(); err == nil || !strings.Contains(string(result), "native representation") {
		t.Fatalf("a field offset the native struct does not realize was accepted: %v\n%s", err, result)
	}
}

// layoutLoweringChain resolves layouts, lowers the Place operations to
// representation operations and verifies the result (package24 § 35).
var layoutLoweringChain = []string{
	"--sec-resolve-layouts", "--sec-lower-value-representations", "--sec-verify-resolved-layouts",
	"--sec-verify-representation-lowering", "--sec-verify-layout-obligations",
}

// P24-39/43 (package24 §§ 35-38, 42; lowering v20 §§ 2-3, 5-7, 13): on the
// compiler's own schema-20 output, --sec-resolve-layouts gives storage
// identities and Place roots the canonical layout of the type they denote,
// and --sec-lower-value-representations turns every field, element and
// variant payload Place, read and write into sec.repr operations with their
// discharge records, which the layout verifiers accept; none is deferred.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35-38, 42;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md — §§ 2-3, 5-7, 13.
func TestLayoutPlacesLowerToRepresentationsAtSchema20(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "20")
	lower := func(source string) string {
		text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
		if code != 0 {
			t.Fatalf("%s: emit-sec-mlir at schema 20: %d %s", source, code, stderr)
		}
		command := exec.Command(tool, append([]string{"-"}, layoutLoweringChain...)...)
		command.Stdin = strings.NewReader(text)
		var stdout, stderrText strings.Builder
		command.Stdout, command.Stderr = &stdout, &stderrText
		if err := command.Run(); err != nil {
			t.Fatalf("%s: %v\n%s", source, err, stderrText.String())
		}
		return stdout.String()
	}
	places := lower("../../testdata/codegen/layout_places/places.sec")
	for _, high := range []string{`"sec.place.field"`, `"sec.place.array_element"`, `"sec.place.union_payload"`, `"sec.place.read"`, `"sec.place.write"`, "sec.repr_deferred"} {
		if strings.Contains(places, high) {
			t.Errorf("places.sec keeps %s after representation lowering", high)
		}
	}
	for _, want := range []string{
		`"sec.repr.project_field"`, `"sec.repr.project_element"`, `"sec.repr.project_variant"`,
		`"sec.repr.load_validated"`, `"sec.repr.store_validated"`,
		`<{obligation = "bounds", outcome = "runtime-materialized"}>`,
		`<{obligation = "bounds", outcome = "statically-discharged", proof = "constant"}>`,
		`<{obligation = "active-variant", outcome = "runtime-materialized"}>`,
	} {
		if !strings.Contains(places, want) {
			t.Errorf("places.sec lowered output lacks %s", want)
		}
	}
	if !regexp.MustCompile(`"sec\.storage\.declare"\(\) \{[^}]*sec\.layout = #sec\.layout<`).MatchString(places) {
		t.Error("no storage identity carries its resolved layout")
	}
	reference := lower("../../testdata/build/native/compound_assignment_try_reference.sec")
	if !strings.Contains(reference, `"sec.repr.store_validated"`) || strings.Contains(reference, `"sec.place.write"`) {
		t.Error("a write through a mutable reference is not lowered to sec.repr.store_validated")
	}
	for _, test := range layoutSchema20Fixtures {
		lower("../../testdata/build/native/" + test.fixture + ".sec")
	}
}
