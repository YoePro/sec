package formatter

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"sec/internal/cst"
)

func zzDiff(a, b cst.Document) string {
	if len(a.Elements) != len(b.Elements) {
		return "elements len"
	}
	for i := range a.Elements {
		x, y := a.Elements[i], b.Elements[i]
		x.Roles = append([]cst.Role(nil), x.Roles...)
		y.Roles = append([]cst.Role(nil), y.Roles...)
		sort.Slice(x.Roles, func(i, j int) bool { return x.Roles[i] < x.Roles[j] })
		sort.Slice(y.Roles, func(i, j int) bool { return y.Roles[i] < y.Roles[j] })
		if len(x.Roles) == 0 {
			x.Roles = nil
		}
		if len(y.Roles) == 0 {
			y.Roles = nil
		}
		if !reflect.DeepEqual(x, y) {
			return fmt.Sprintf("element %d %q roles %v vs %v; tok %+v vs %+v", i, x.Text, x.Roles, y.Roles, x.Token, y.Token)
		}
	}
	checks := map[string][2]any{
		"groups": {a.Groups, b.Groups}, "syntax": {a.Syntax, b.Syntax}, "trivia": {a.Trivia, b.Trivia},
		"owners": {a.TriviaOwners, b.TriviaOwners}, "cont": {a.ExpressionContinuations, b.ExpressionContinuations},
		"eof": {a.EOF, b.EOF}, "pdiag": {a.ParserDiagnostics, b.ParserDiagnostics}, "ldiag": {a.Diagnostics, b.Diagnostics},
		"recovery": {a.Recovery, b.Recovery}, "protected": {a.Protected, b.Protected},
	}
	for name, pair := range checks {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			if name == "syntax" {
				for i := range a.Syntax {
					if i < len(b.Syntax) && !reflect.DeepEqual(a.Syntax[i], b.Syntax[i]) {
						return fmt.Sprintf("syntax %d %+v vs %+v", i, a.Syntax[i], b.Syntax[i])
					}
				}
			}
			return name
		}
	}
	return ""
}

func TestZZRebaseEquivalence(t *testing.T) {
	o := Options{}
	names := []string{"module", "hardware", "import", "structural", "property", "vertical", "token", "blockc", "execbreaks", "params", "infix", "linec", "roles", "trailing", "emit"}
	ok, fallback, bad := make([]int, len(names)), make([]int, len(names)), make([]int, len(names))
	shown := map[string]int{}
	for _, root := range []string{"../../testdata", "../../sec"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sec") {
				return nil
			}
			b, _ := os.ReadFile(p)
			n := cst.Build(strings.TrimPrefix(string(b), "\uFEFF"), "").NormalizeLineEndings()
			if parseSnapshot(n).Malformed {
				return nil
			}
			passes := []func(string) string{
				formatModuleStatic, formatHardwareDeclarations,
				func(s string) string { return formatImportRegion(s, o.compact()) },
				formatStructuralBlockLayout, formatPropertyAccessorLayout,
				func(s string) string { return formatVerticalSpacing(s, o.compact()) },
				formatCSTTokenSpacing, formatCSTBlockComments, formatExecutableBlockBreaks,
				func(s string) string { return formatCallableParameterListLayout(s, o.lineWidth(), o.indentationWidth()) },
				func(s string) string { return formatMultilineInfixLayout(s, o.indentationWidth()) },
				formatCSTLineComments,
				func(s string) string { return formatPlannedCSTRoles(s, o.indentationWidth(), o.maximumAlignmentPadding()) },
				func(s string) string { return alignDeclarationTrailingComments(s, o.maximumAlignmentPadding()) },
				func(s string) string { return format(s, o) },
			}
			for i, pass := range passes {
				next := pass(n)
				if next != n {
					rebased, can := cst.Parse(n, "").Rebase(next)
					if !can {
						fallback[i]++
					} else if diff := zzDiff(rebased.Document, cst.Parse(next, "").Document); diff != "" {
						bad[i]++
						if shown[names[i]] < 3 {
							shown[names[i]]++
							t.Logf("%s %s: %s", names[i], p, diff)
						}
					} else {
						ok[i]++
					}
				}
				if i < len(passes)-1 {
					n = next
				}
			}
			return nil
		})
	}
	for i, name := range names {
		t.Logf("%-10s ok=%d fallback=%d bad=%d", name, ok[i], fallback[i], bad[i])
	}
}
