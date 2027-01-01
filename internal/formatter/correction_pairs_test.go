package formatter

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// correctionPair is one catalogue correction with a positive input it must
// change and a nearby negative input it must leave unchanged.
type correctionPair struct {
	fix                func(string) string
	positive, negative string
}

// fnBody wraps statements in a function of module main.
func fnBody(statements string) string {
	return "module main\n\nfn F(a: int, b: int, state: State, option: Option[int], values: Values) void {\n" + statements + "}\n"
}

// correctionPairs holds one pair per correction of the catalogue in format().
var correctionPairs = map[string]correctionPair{
	"fixMissingListSeparators": {fixMissingListSeparators,
		"module main\n\ntype Point struct {\n    x: int // first\n    y: int\n}\n",
		"module main\n\ntype Color enum {\n    Red\n    Green\n}\n"},
	"fixRedundantNestedParentheses": {fixRedundantNestedParentheses,
		fnBody("    Call((a))\n"),
		fnBody("    Call((a + b) * a)\n")},
	"fixRedundantControlConditionParentheses": {fixRedundantControlConditionParentheses,
		fnBody("    if (a > b) {\n        A()\n    }\n"),
		fnBody("    if (a > 0) && (b > 0) {\n        A()\n    }\n")},
	"fixStateTestBadPractice": {fixStateTestBadPractice,
		fnBody("    let x := (state is Idle) == true\n"),
		fnBody("    let x := !(option is Some(value))\n")},
	"fixLegacyAssignedNamedType": {fixLegacyAssignedNamedType,
		"module main\n\ntype Meters = int\n",
		"module main\n\ntype Kind = First Second\n"},
	"fixFormerFileTarget": {fixFormerFileTarget,
		"@target(os: \"linux\", arch: \"amd64\")\nmodule main\n",
		"#target(os: \"linux\", arch: \"amd64\")\nmodule main\n"},
	"fixForeignFunctionKeyword": {fixForeignFunctionKeyword,
		"module main\n\nfunc G() void {\n}\n",
		fnBody("    let func := 1\n")},
	"fixForeignAggregateKeyword": {fixForeignAggregateKeyword,
		"module main\n\nstruct Point {\n    x: int,\n}\n",
		"module main\n\nenum Color {\n    Red,\n}\n"},
	"fixReversedTypeDeclarationOrder": {fixReversedTypeDeclarationOrder,
		"module main\n\ntype struct Point {\n    x: int,\n}\n",
		"module main\n\ntype Point struct {\n    x: int,\n}\n"},
	"fixTrailingStatementSemicolons": {fixTrailingStatementSemicolons,
		fnBody("    A();\n"),
		fnBody("    A(); B()\n")},
	"fixForeignLoopForms": {fixForeignLoopForms,
		fnBody("    loop {\n        A()\n    }\n"),
		fnBody("    for item in values {\n        A()\n    }\n")},
	"fixForeignExpressionDefer": {fixForeignExpressionDefer,
		fnBody("    defer Close()\n"),
		fnBody("    defer count\n")},
	"fixForeignBindingKeywords": {fixForeignBindingKeywords,
		fnBody("    var count = 3\n"),
		fnBody("    let count = 3\n")},
	"fixForeignQualifiedNames": {fixForeignQualifiedNames,
		"module main\n\nenum Status {\n    Ready,\n}\n\nfn F() Status {\n    return Status::Ready\n}\n",
		fnBody("    let v := std::vector::New()\n")},
	"fixHistoricalConsumingParameter": {fixHistoricalConsumingParameter,
		"module main\n\nfn Fire(buffer: <- Buffer) void {\n}\n",
		"module main\n\nfn Fire(buffer: Buffer) void {\n}\n"},
	"fixForeignInequality": {fixForeignInequality,
		fnBody("    let x := a <> b\n"),
		fnBody("    let x := Make<>()\n")},
	"fixForeignDeclarationForms": {fixForeignDeclarationForms,
		"module main\n\nfn Parse() -> int {\n    return 1\n}\n",
		fnBody("    G(a b)\n")},
	"fixForeignTypeSyntax": {fixForeignTypeSyntax,
		"module main\n\nfn F(data: []byte) void {\n}\n",
		fnBody("    let m := Make<int>(1)\n")},
}

// Every Language Correction in the catalogue has a positive case it changes
// and a nearby negative case it leaves unchanged, and the audit lists exactly
// the corrections format() runs, so a new correction cannot be added without
// its pair.
// Rules: rules/tooling/formatter.md — § 30(12), § 26(13)–(14), § 32(11).
func TestEveryCorrectionHasPositiveAndNegativeCase(t *testing.T) {
	source, err := os.ReadFile("formatter.go")
	if err != nil {
		t.Fatal(err)
	}
	catalogue := []string{}
	for _, match := range regexp.MustCompile(`normal = (fix\w+)\(normal\)`).FindAllStringSubmatch(string(source), -1) {
		catalogue = append(catalogue, match[1])
	}
	audited := make([]string, 0, len(correctionPairs))
	for name := range correctionPairs {
		audited = append(audited, name)
	}
	sorted := append([]string(nil), catalogue...)
	sort.Strings(sorted)
	sort.Strings(audited)
	if strings.Join(sorted, " ") != strings.Join(audited, " ") {
		t.Fatalf("catalogue %v\naudited   %v", sorted, audited)
	}
	for _, name := range catalogue {
		pair := correctionPairs[name]
		if got := pair.fix(pair.positive); got == pair.positive {
			t.Errorf("%s: positive case unchanged:\n%s", name, pair.positive)
		}
		if got := pair.fix(pair.negative); got != pair.negative {
			t.Errorf("%s: negative case changed:\n%s", name, got)
		}
	}
}
