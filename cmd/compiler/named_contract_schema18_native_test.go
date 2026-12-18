package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// P22-21/22 (package22 §§ 23-24; dialect v18 §§ 1-4): schema 18 emits the
// verified Semantic IR contract plans as sec.contract.check and
// sec.contract.validated_named with the module table sec.named_contracts;
// schema 17 keeps the block-argument form without any schema-18 spelling.
// The schema-18 module passes --sec-verify-named-contracts, and the same
// module with a misattributed check, or a runtime nominal conversion in
// place of the validated construction, is rejected.
func TestNamedContractsEmitAtSchema18Only(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := filepath.Join(t.TempDir(), "percent.sec")
	program := `module main

type Percent int range 0..100 even

fn Convert(x: int) Result[Percent, ConversionError] {
    let p := try Percent(x)
    return Ok(p)
}

fn main() int {
    match Convert(42) {
        Ok(_) => return 0
        Err(_) => return 1
    }
}
`
	if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	emit := func(schema string) string {
		t.Setenv("SEC_TEST_DIALECT_SCHEMA", schema)
		text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
		if code != 0 {
			t.Fatalf("emit-sec-mlir at schema %s: %d %s", schema, code, stderr)
		}
		return text
	}
	if text := emit("17"); strings.Contains(text, "sec.contract.") || strings.Contains(text, "sec.named_contracts") || !strings.Contains(text, "^contract_check_") {
		t.Fatalf("schema 17 must keep the block-argument form:\n%s", text)
	}
	text := emit("18")
	for _, want := range []string{
		`sec.named_contracts = {"main::Percent" = [{declaration_index = 0 : i64, kind = "Range", origin = "main::Percent"}, {declaration_index = 1 : i64, kind = "Even", origin = "main::Percent"}]}`,
		`contract_kind = "Range", contract_origin_type = "main::Percent", contract_predicate_plan_id = 0 : i64, contract_proof = "runtime-check"`,
		`contract_kind = "Even", contract_origin_type = "main::Percent", contract_predicate_plan_id = 1 : i64`,
		`<{contract_sequence = [{index = 0 : i64, kind = "Range", proof = "runtime-check"}, {index = 1 : i64, kind = "Even", proof = "runtime-check"}]}>`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	verify := func(module string) (string, error) {
		command := exec.Command(tool, "-", "--sec-verify-named-contracts", "-o", os.DevNull)
		command.Stdin = strings.NewReader(module)
		result, err := command.CombinedOutput()
		return string(result), err
	}
	if result, err := verify(text); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
	misattributed := strings.Replace(text, `contract_declaration_index = 1 : i64, contract_kind = "Even"`, `contract_declaration_index = 0 : i64, contract_kind = "Even"`, 1)
	if result, err := verify(misattributed); err == nil || !strings.Contains(result, "does not match predicate plan 1") {
		t.Fatalf("misattributed check was accepted: %v\n%s", err, result)
	}
	start := strings.Index(text, `"sec.contract.validated_named"(`)
	end := start + strings.Index(text[start:], ") -> ")
	operand := strings.SplitN(text[start+len(`"sec.contract.validated_named"(`):], ",", 2)[0]
	unchecked := text[:start] + `"sec.named.convert"(` + operand + `) : (!sec.int` + text[end:]
	if result, err := verify(unchecked); err == nil || !strings.Contains(result, "unchecked nominal construction") {
		t.Fatalf("unchecked nominal construction was accepted: %v\n%s", err, result)
	}
}

// namedContractSchema18Fixtures are the native named-contract programs; each
// exits 42 when every conversion, check, violation payload, default and
// proof behaves, another status names the failing case.
var namedContractSchema18Fixtures = []string{
	"named_contract_conversion", "named_contract_float", "named_contract_panic",
	"named_contract_array", "named_string_length_contracts", "named_contract_defaults",
	"named_contract_proofs", "named_contract_origins", "named_collection_contract_matrix",
	"named_contract_noalloc", "decimal_fixed_scale", "decimal_fixed_scale_members",
	"named_contract_decimal_membership", "decimal_fixed_scale_origins",
}

// P22-21..23: at the explicit schema 18 every native named-contract program
// emits sec.contract.check / sec.contract.validated_named with the module
// table sec.named_contracts, passes --sec-verify-named-contracts and the
// other verifiers, lowers through --sec-lower-named-contract-predicates and
// runs with the same results as the default schema; a violation without try
// still reaches the ContractFailure panic endpoint.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18-19, 24-26;
// rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 1-8.
func TestNamedContractsRunAtSchema18(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	t.Setenv("SEC_TEST_DIALECT_SCHEMA", "18")
	checked := false
	for _, fixture := range namedContractSchema18Fixtures {
		source := "../../testdata/build/native/" + fixture + ".sec"
		text, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
		if code != 0 || !strings.Contains(text, "sec.dialect_version = 18 : i32") {
			t.Fatalf("%s: emit-sec-mlir at schema 18: %d %s", fixture, code, stderr)
		}
		if strings.Contains(text, `"sec.contract.check"`) {
			checked = true
			for _, want := range []string{"sec.named_contracts = {", `"sec.contract.validated_named"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("%s: schema 18 output lacks %s", fixture, want)
				}
			}
		}
		var exit *exec.ExitError
		if err := runNativeProgram(t, source); !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("%s: schema-18 status = %v, want 42 (another status names the failing case)", fixture, err)
		}
	}
	if !checked {
		t.Fatal("no fixture emitted sec.contract.check")
	}
	data, err := os.ReadFile("../../testdata/build/native/named_contract_panic.sec")
	if err != nil {
		t.Fatal(err)
	}
	violating := filepath.Join(t.TempDir(), "named_contract_panic.sec")
	if err := os.WriteFile(violating, []byte(strings.Replace(string(data), "Convert(42)", "Convert(420)", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, violating); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("violation at schema 18: status = %v, want the ContractFailure trap", err)
	}
}
