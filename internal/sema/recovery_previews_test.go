package sema

import (
	"testing"

	"sec/internal/ast"
	astwalk "sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// recoveryPreviewFixture analyzes one malformed operation beside valid and
// unresolved declarations and returns the analysis with its syntax tree.
func recoveryPreviewFixture(t *testing.T, operation string) (*Analyzer, *ast.Program) {
	t.Helper()
	p := parser.New(lexer.New(`module main
type Inner struct { count: int }
type Holder struct { inner: Inner, }
type Widget struct { value: int }
impl Widget {
    init(value: int) { self.value = value }
    init(first: int, second: int) { self.value = first + second }
}
interface Source { fn Next(limit: int) int }
interface Twice {
    fn Next(limit: int) int
    fn Next(limit: string) int
}
fn Work(holder: Holder, source: ref Source, twice: ref Twice, pointer: RawPtr[byte], absent: Missing) void {
 ` + operation + `
}
`))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 {
		t.Fatal("fixture did not exercise recovery")
	}
	a := NewAnalyzer()
	a.Analyze(program)
	return a, program
}

// Valid places inside a quarantined operation keep their declared types for
// the editor, while the analysis itself still records nothing for them.
// Rules: rules/compiler/parser_recovery.md §§15,76.2(1),76.4;
// rules/tooling/lsp.md — "Recovery nodes".
func TestRecoveredPlaceTypesHaveNoEffects(t *testing.T) {
	a, program := recoveryPreviewFixture(t, "discard Unknown(holder.inner.count, holder.inner, holder.missing, absent, stranger, ref holder, +)")
	want := map[string]string{"holder.inner.count": "int", "holder.inner": "Inner", "holder": "Holder"}
	seen := map[string]bool{}
	_ = astwalk.Inspect(program.Statements[len(program.Statements)-1], func(node any) error {
		expression, ok := node.(ast.Expression)
		if !ok {
			return nil
		}
		typ, previewed := a.RecoveredTypeOf(expression)
		if !previewed {
			return nil
		}
		if _, resolved := a.ResolvedTypeOf(expression); resolved {
			t.Fatalf("preview became an analysis fact: %s", expression)
		}
		if want[expression.String()] != typeDisplayName(typ) {
			t.Fatalf("%s previewed as %s", expression, typeDisplayName(typ))
		}
		seen[expression.String()] = true
		return nil
	})
	if len(seen) != len(want) {
		t.Fatalf("previews %v; want %v", seen, want)
	}
	if len(a.borrows) != 0 || len(a.moveSources) != 0 || len(a.unsafeSites) != 0 || len(a.callGraph.sites) != 0 {
		t.Fatal("a preview published borrow, move, unsafe or call evidence")
	}
}

// An incomplete call previews only the one contract its receiver names, and an
// incomplete construction only the declarations of a known type. Neither
// publishes a selected call or construction.
// Rules: rules/compiler/parser_recovery.md §§76.2(1),76.4;
// rules/declarations/impl.md — §§15.4,15.6; rules/tooling/lsp.md — "Unknown facts".
func TestRecoveredCalleePreviews(t *testing.T) {
	for _, test := range []struct {
		operation, requirement, member string
		constructions                  int
	}{
		{"discard source.Next(+)", "Next", "", 0},
		{"discard twice.Next(+)", "", "", 0},
		{"discard source.Absent(+)", "", "", 0},
		{"discard unsafe pointer.Write(+)", "", "CKM-RAWPTR-WRITE", 0},
		{"discard pointer.Fake(+)", "", "", 0},
		{"discard absent.Next(+)", "", "", 0},
		{"discard new Widget(1, +)", "", "", 3},
		{"discard new Unknown(1, +)", "", "", 0},
		{"discard new Source(1, +)", "", "", 0},
	} {
		t.Run(test.operation, func(t *testing.T) {
			a, program := recoveryPreviewFixture(t, test.operation)
			requirement, member, constructions := "", "", 0
			_ = astwalk.Inspect(program.Statements[len(program.Statements)-1], func(node any) error {
				switch node := node.(type) {
				case *ast.CallExpression:
					if _, selected := a.ResolvedCallTarget(node); selected {
						t.Fatal("incomplete call was selected")
					}
					if preview, ok := a.RecoveredCallPreviewOf(node); ok {
						if preview.Requirement != nil {
							requirement = preview.Requirement.Name
						}
						if preview.Member != nil {
							member = preview.Member.ID
							token := node.Callee.(*ast.MemberExpression).Property.Token
							if _, known := a.CompilerKnownMemberAt(token.File, token.Line, token.Column); known {
								t.Fatal("preview became a compiler-known member fact")
							}
						}
					}
				case *ast.NewExpression:
					if _, selected := a.ResolvedConstructionOf(node); selected {
						t.Fatal("incomplete construction was selected")
					}
					constructions = len(a.ConstructionSignaturesOf(node))
				}
				return nil
			})
			if requirement != test.requirement || member != test.member || constructions != test.constructions {
				t.Fatalf("requirement %q, member %q, constructions %d", requirement, member, constructions)
			}
		})
	}
}
