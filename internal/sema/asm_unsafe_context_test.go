package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestAsmExplicitUnsafeBoundary verifies every accepted asm surface uses the
// same explicit lexical authorization, including inside unsafe functions.
// Closing a block restores permission; deferred bodies retain their lexical
// context. Target selection supplies no implicit unsafe permission.
// Rules: rules/platform/inline_assembly.md §12; rules/memory/unsafe.md §§7,11,47,50,52.
func TestAsmExplicitUnsafeBoundary(t *testing.T) {
	forms := []struct{ name, source string }{
		{"string", `asm "nop"`},
		{"parenthesized", `asm("nop")`},
		{"structured", "asm {\n\"nop\"\noutputs: rax\n}"},
	}
	placements := []struct {
		name       string
		body       string
		authorized []bool
	}{
		{"unmarked", "%s", []bool{false}},
		{"explicit", "unsafe {\n%s\n}", []bool{true}},
		{"before", "%s\nunsafe {\n%s\n}", []bool{false, true}},
		// Keep the first block distinct from the existing single-output asm
		// return shorthand; this case tests lexical scope restoration.
		{"after", "unsafe {\n%s\ndiscard 0\n}\n%s", []bool{true, false}},
		{"nested", "unsafe {\nunsafe {\n%s\n}\n}", []bool{true}},
		{"deferred", "unsafe {\ndefer {\n%s\n}\n}", []bool{true}},
	}
	for _, name := range []string{"linux-armv7", "macos-amd64", "baremetal-cortex-m4"} {
		identity, ok := target.Parse(name)
		if !ok {
			t.Fatal(name)
		}
		definition, err := target.ResolveIdentity(identity)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range []string{"fn", "unsafe fn"} {
			for _, form := range forms {
				for _, placement := range placements {
					t.Run(name+"/"+declaration+"/"+form.name+"/"+placement.name, func(t *testing.T) {
						body := strings.ReplaceAll(placement.body, "%s", form.source)
						source := fmt.Sprintf("module main\n\n%s Inspect() void {\n%s\n}\n", declaration, body)
						const file = "asm-unsafe-boundary.sec"
						p := parser.New(lexer.NewWithFile(source, file))
						program := p.ParseProgram()
						if len(p.Errors()) != 0 {
							t.Fatal(p.Errors())
						}
						a := NewAnalyzerWithScalarPlan(plan)
						errs := a.Analyze(program)
						sites := a.UnsafeOperationSites()
						if len(sites) != len(placement.authorized) {
							t.Fatalf("sites = %+v, errors = %+v", sites, errs)
						}
						var denied []UnsafeOperationSite
						for i, site := range sites {
							if site.Kind != UnsafeInlineAssemblyBlock || site.Operation != "asm" || site.Authorized != placement.authorized[i] || site.Token.File != file || len(site.Obligations) == 0 {
								t.Fatalf("site %d = %+v, want authorized=%v", i, site, placement.authorized[i])
							}
							if !site.Authorized {
								denied = append(denied, site)
							}
						}
						if len(errs) != len(denied) {
							t.Fatalf("errors = %+v, want one per denied site %+v", errs, denied)
						}
						for i, err := range errs {
							token := denied[i].Token
							endLine, endColumn := token.EndPosition()
							if err.ID != diagnostics.UnsafeOperationRequiresContext || err.Severity != diagnostics.SeverityError ||
								err.File != file || err.Line != token.Line || err.Column != token.Column ||
								err.EndLine != endLine || err.EndColumn != endColumn ||
								!strings.Contains(err.Help, "unsafe { }") || !strings.Contains(err.Help, "does not make a compiler-proven invalid operation valid") {
								t.Fatalf("missing unsafe diagnostic metadata: %+v", err)
							}
						}
					})
				}
			}
		}
	}
}
