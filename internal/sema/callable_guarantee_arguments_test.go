package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestCallableGuaranteeArgumentValues covers MD-045 T01-T08 with exact CTE,
// duplicate evaluated levels, finite zero and no host-width truncation.
// Valid claims remain capability-gated until their proofs are implemented.
// Rules: rules/foundations/attributes.md — §§72(6),96(3-4),97(1).
func TestCallableGuaranteeArgumentValues(t *testing.T) {
	for _, tc := range []struct {
		name, preamble, attributes, message string
	}{
		{name: "default_machine", attributes: "@stackBound(bytes: 1024)"},
		{name: "independent_levels", attributes: "@stackBound(bytes: 64, measurement: \"semantic\")\n@stackBound(bytes: 128)"},
		{name: "finite_zero", attributes: "@stackBound(bytes: 0)"},
		{name: "wide_integer", attributes: "@stackBound(bytes: 340282366920938463463374607431768211456)"},
		{name: "exact_expression", attributes: "@stackBound(bytes: 1 << 100)"},
		{name: "string_expression", attributes: "@stackBound(bytes: 1, measurement: \"sem\" + \"antic\")"},
		{name: "named_constants", preamble: "let Size := 4 * 256\nlet Level := \"semantic\"\n", attributes: "@stackBound(bytes: Size, measurement: Level)"},
		{name: "no_reentry", attributes: "@noReentry"},
		{name: "negative", attributes: "@stackBound(bytes: -1)", message: "exact nonnegative integer"},
		{name: "float", attributes: "@stackBound(bytes: 1.0)", message: "exact nonnegative integer"},
		{name: "decimal_suffix", attributes: "@stackBound(bytes: 1m)", message: "exact nonnegative integer"},
		{name: "float_suffix", attributes: "@stackBound(bytes: 1g)", message: "exact nonnegative integer"},
		{name: "rune_suffix", attributes: "@stackBound(bytes: 1r)", message: "exact nonnegative integer"},
		{name: "char_suffix", attributes: "@stackBound(bytes: 1t)", message: "exact nonnegative integer"},
		{name: "boolean", attributes: "@stackBound(bytes: true)", message: "exact nonnegative integer"},
		{name: "unknown", attributes: "@stackBound(bytes: Missing)", message: "exact nonnegative integer"},
		{name: "bad_measurement", attributes: "@stackBound(bytes: 1, measurement: \"physical\")", message: "machine or semantic"},
		{name: "nonstring_measurement", attributes: "@stackBound(bytes: 1, measurement: 0)", message: "machine or semantic"},
		{name: "duplicate_default", attributes: "@stackBound(bytes: 1)\n@stackBound(bytes: 2, measurement: \"machine\")", message: "duplicate @stackBound"},
		{name: "duplicate_evaluated", preamble: "let Level := \"semantic\"\n", attributes: "@stackBound(bytes: 1, measurement: Level)\n@stackBound(bytes: 2, measurement: \"semantic\")", message: "duplicate @stackBound"},
		{name: "runtime_call", attributes: "@stackBound(bytes: Size())", message: "known while the compilation is planned"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n"+tc.preamble+tc.attributes+"\nfn Probe() void {}\n")
			if tc.message == "" {
				if len(errors) == 0 {
					t.Fatal("accepted an unproved callable guarantee")
				}
				for _, issue := range errors {
					if issue.ID != diagnostics.CompilerCapabilityUnavailable {
						t.Fatalf("valid argument rejected: %+v", errors)
					}
				}
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.message) || errors[0].ID == diagnostics.CompilerCapabilityUnavailable || errors[0].Help == "" {
				t.Fatalf("missing focused argument diagnostic: %+v", errors)
			}
			if strings.Contains(tc.message, "duplicate") && errors[0].PreviousLine == 0 {
				t.Fatal("duplicate measurement lost the first claim")
			}
		})
	}
}

// TestCallableGuaranteePlanTimeEnvironment reuses the selected plan's typed
// parameters and excludes calls hidden behind otherwise immutable bindings.
// Rules: rules/foundations/attributes.md — §§8(1),96(3);
// rules/compiler/compile_time_evaluation.md — §§4(5),5(2-4).
func TestCallableGuaranteePlanTimeEnvironment(t *testing.T) {
	a := NewAnalyzer()
	a.SetSourceSelection(SourceSelection{Parameters: map[string]CompileTimeParameter{
		"bytes": {Kind: "integer", Text: "340282366920938463463374607431768211456"},
		"level": {Kind: "string", Text: "semantic"},
	}})
	p := parser.New(lexer.New("module main\n@stackBound(bytes: config.bytes, measurement: config.level)\nfn Probe() void {}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	errors := a.Analyze(program)
	if len(errors) != 1 || errors[0].ID != diagnostics.CompilerCapabilityUnavailable {
		t.Fatalf("valid plan parameters rejected: %+v", errors)
	}
	p = parser.New(lexer.New("module main\nlet Bytes := Count()\n@stackBound(bytes: Bytes)\nfn Probe() void {}\nfn Count() int { return 64 }\n"))
	program = p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a = NewAnalyzer()
	errors = a.Analyze(program)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "a function call") {
		t.Fatalf("ordinary CTE call leaked into plan-time evaluation: %+v", errors)
	}
}

// TestCallableGuaranteeArgumentOwners checks every legal callable attachment
// reaches the same value validator, including interface requirements.
// Rules: rules/foundations/attributes.md — §68(9), §96(3).
func TestCallableGuaranteeArgumentOwners(t *testing.T) {
	for _, declaration := range []string{
		"@stackBound(bytes: -1)\nfn F() void {}",
		"@stackBound(bytes: -1)\nextern \"C\" fn F() void",
		"@stackBound(bytes: -1)\ntype C fn() void",
		"interface I { @stackBound(bytes: -1) fn F() void }",
		"type S struct {}\nimpl S { @stackBound(bytes: -1) fn F() void {} }",
	} {
		t.Run(declaration, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n"+declaration+"\n")
			found := false
			for _, issue := range errors {
				found = found || issue.ID == diagnostics.AttributeInvalidArgument && strings.Contains(issue.Message, "exact nonnegative integer")
			}
			if !found {
				t.Fatalf("callable owner bypassed argument validation: %+v", errors)
			}
		})
	}
}
