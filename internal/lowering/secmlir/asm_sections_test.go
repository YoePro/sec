package secmlir

import (
	"math/big"
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
)

// The contract of an asm is the same in Semantic IR and Sec MLIR, its symbols
// are dependencies of the function, and a contract that its operation does not
// have is no valid module.
// Rules: rules/platform/inline_assembly.md — §§ 107, 158; rules/compiler/linking.md — §§ 39–42.
func TestAsmSectionsEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/platform/asm_sections.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage19TargetSource(t, string(source), "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	data, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`inputs = ["reg"], outputs = ["reg"], clobbers = ["flags"], input_aliases = ["src"], output_aliases = ["dst"], immediates = {"shift" = 3 : i128, "minus" = -2 : i128}`,
		`outputs = ["rax", "edx"], clobbers = ["rcx"]`, `memory = ["read", "write"]`, `symbols = {"pid" = @sec_fn_0}, trusted_claims = ["noPanic", "noAlloc"]`,
		`"counter" = @sec_static_`, `stack = 16 : i64`, `, noreturn}`, `reason = "asm-noreturn"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s", want)
		}
	}
	links := map[string]int{}
	for _, reference := range module.LinkReferences() {
		if reference.Reason == "asm symbol" {
			if (reference.Function == "") == (reference.Static == 0) {
				t.Errorf("unclear reference %+v", reference)
			}
			links[string(reference.From)]++
		}
	}
	if len(links) != 4 || links["main::Statics()"] != 2 {
		t.Errorf("link references %v", links)
	}

	asm := func(function string) (*semantic.Block, int) {
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index, op := range block.Operations {
					if fn.Name == function && op.Kind == semantic.OpInlineAsm {
						return block, index
					}
				}
			}
		}
		t.Fatalf("no asm in %s", function)
		return nil, 0
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		function, message string
		change            func(*semantic.InlineAsmFacts)
	}{
		{"Shift", "declared twice", func(facts *semantic.InlineAsmFacts) { facts.OutputAliases = []string{"src"} }},
		{"Shift", "aliases do not match", func(facts *semantic.InlineAsmFacts) { facts.InputAliases = []string{"a", "b"} }},
		{"Shift", "has no value", func(facts *semantic.InlineAsmFacts) { facts.Immediates = []semantic.InlineAsmImmediate{{Name: "x"}} }},
		{"Shift", "do not belong together", func(facts *semantic.InlineAsmFacts) { facts.NoReturn = true }},
		{"Exit", "do not belong together", func(facts *semantic.InlineAsmFacts) { facts.NoReturn = false }},
		{"Pushes", "negative stack", func(facts *semantic.InlineAsmFacts) { facts.Stack = big.NewInt(-1) }},
		{"Cells", "unknown access", func(facts *semantic.InlineAsmFacts) { facts.Memory = []string{"read", "fence"} }},
		{"Cells", "do not match its operands", func(facts *semantic.InlineAsmFacts) { facts.Memory = []string{"read"} }},
		{"CallsSec", "does not name one function or static", func(facts *semantic.InlineAsmFacts) {
			facts.Symbols = []semantic.InlineAsmSymbol{{Name: "bump", Function: "main::Gone()"}}
		}},
	} {
		block, index := asm(test.function)
		original := block.Operations[index].InlineAsm
		changed := *original
		test.change(&changed)
		block.Operations[index].InlineAsm = &changed
		if err := semantic.Verify(module); err == nil || !strings.Contains(err.Error(), test.message) {
			t.Errorf("%s: %v, want %q", test.function, err, test.message)
		}
		block.Operations[index].InlineAsm = original
	}
}
