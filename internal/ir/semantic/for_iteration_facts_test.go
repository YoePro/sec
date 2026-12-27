package semantic

import (
	"regexp"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestForLoopsCarryTheirIterationFacts reads from the built module alone what a
// sequence loop yields and how: the borrow kind of each element with the
// authority and stability of its source, the cursor it advances, and the
// cleanup of its body on every edge that leaves an iteration.
// Rules: rules/compiler/semantic_ir.md — §§ 65(3)-(5), 66(1)-(2);
// rules/control-flow/flowcontrol_for.md — §§ 13-17, 40.
func TestForLoopsCarryTheirIterationFacts(t *testing.T) {
	source := `module main

type Handle struct {
    id: int,
}

impl Handle {
    free {
    }
}

fn Bump(items: ref mut Handle[]) void {
    for i, ref mut x in items {
        if i == 1 {
            continue
        }
        x.id = x.id + 1
    }
}

fn Find(items: ref Handle[], id: int) int {
    for ref h in items {
        let k := Handle { id: h.id }
        if k.id == 0 {
            continue
        }
        if k.id > id {
            break
        }
        if k.id == id {
            return k.id
        }
    }
    return 0
}

fn Sum(numbers: int[4]) int {
    let mut total := 0
    for n in numbers {
        total = total + n
    }
    return total
}
`
	parsed := parser.New(lexer.NewWithFile(source, "for_facts.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"for_facts.sec"}, MaxPackage: 17})
	if err != nil {
		t.Fatal(err)
	}
	dump := Format(module)
	for _, want := range []string{
		`x\.cursor: !\d+ mutable=true`,
		`i\.index: !\d+ mutable=true`,
		`for-slice condition=\^\d+ body=\^\d+ exit=\^\d+ continues=true`,
		`ref\.borrow-mut %\d+ \{.*proof=caller-owned-borrow.*stability=Stable`,
		`ref\.borrow-shared %\d+ \{.*proof=caller-owned-borrow.*stability=Stable`,
		`for-array condition=`,
		`cleanup\.run-scope scopes=\[.*\] exit=continue`,
		`cleanup\.run-scope scopes=\[.*\] exit=break`,
		`cleanup\.run-scope scopes=\[.*\] exit=fallthrough`,
		`cleanup\.run-function exit=return`,
		`edge=continue\]`,
		`edge=break\]`,
		`edge=back\]`,
	} {
		if !regexp.MustCompile(want).MatchString(dump) {
			t.Errorf("the module does not state %s", want)
		}
	}
	if t.Failed() {
		t.Log(dump)
	}
}
