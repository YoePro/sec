package parser

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestReviewedDropSites keeps the completed syntax-family audits explicit. Unlike the
// historical four-line text heuristic it examines every nil return in each
// named production and requires an in-code explanation of its recovery owner.
// A new failure path must be reviewed, not silently counted as already audited.
// Rules: rules/compiler/parser_recovery.md §§11,14.7,81–82.
func TestReviewedDropSites(t *testing.T) {
	reviewed := map[string]int{
		"parseTypeDeclStatement":          12,
		"parseUnitDeclStatement":          1,
		"parseInterfaceDeclaration":       4,
		"parseInterfaceEvent":             1,
		"parseInterfaceProperty":          7,
		"parseEnumDeclaration":            3,
		"parseEnumBody":                   5,
		"parseFunctionDeclarationCore":    5,
		"parseExternFunctionDeclaration":  4,
		"parseFunctionSignature":          4,
		"parseParameters":                 11,
		"parseStructStatement":            2,
		"parseImplStatement":              3,
		"parseEventDeclaration":           1,
		"parsePropertyDeclaration":        3,
		"parsePropertySetter":             2,
		"parseUnsafeFunctionDeclaration":  2,
		"parseConsumingInterfaceReceiver": 1,
		"parseGenericParameters":          1,

		"parseLetStatement":                   4,
		"parseLetDeclarator":                  11,
		"parseTypedVariableDeclaration":       7,
		"parseTypedVariableGroupDeclaration":  5,
		"parseAssignmentStatement":            3,
		"parseTryAssignmentStatement":         5,
		"parseTryHandler":                     6,
		"recoverObsoleteTryMatchHandlerBlock": 2,
		"parseIfStatement":                    6,
		"parseStaticStatement":                1,
		"parseUnsafeStatement":                2,
		"parseStatementCore":                  3,
		"parseFunctionBlockStatement":         1,
		"parseImportStatement":                1,
		"parseModuleStatement":                1,
		"parseStructType":                     1,
		"parseMembershipContract":             4,
		"parseRangeContract":                  5,
		"parseValueContract":                  1,
		"parseCurrentContract":                1,
		"parseMatchPatternBinding":            5,
		"parseMatchPattern":                   8,
		"parseMatchFieldPatterns":             4,
		"parseMatchArm":                       5,
		"parseMatchExpression":                3,
		"parseTargetDirective":                9,
		"parseCompilerDirective":              2,
		"parseUnknownAttribute":               1,
		"parseAsmBlock":                       6,
		"parseAsmStatement":                   3,
		"parseCaptureLambdaExpression":        9,
		"parseLambdaExpression":               5,
		"parseStructLiteralWithType":          3,
		"parseStructLiteralExpression":        1,
		"parseRuntimeCallExpression":          4,
		"parseIndexOrSliceExpression":         3,
		"parseSliceExpressionAfterRange":      2,
		"parseNumberLiteral":                  3,
		"parseIntegerLiteral":                 1,
		"parseFloatLiteral":                   1,
		"parseArrayLiteral":                   2,
		"parseGroupedExpression":              2,
		"parseRefExpression":                  2,
		"parseUnitConversionExpression":       4,
		"parseUnitReferenceExpression":        2,
		"parseExpression":                     0,
		"parseExpressionCore":                 2,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := goparser.ParseFile(token.NewFileSet(), path, nil, goparser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*goast.FuncDecl)
			if !ok {
				continue
			}
			want, reviewedFunction := reviewed[fn.Name.Name]
			if !reviewedFunction {
				continue
			}
			if fn.Doc == nil || !strings.Contains(fn.Doc.Text(), "Recovery audit:") {
				t.Errorf("%s has no recovery-owner justification", fn.Name.Name)
			}
			count := 0
			goast.Inspect(fn.Body, func(node goast.Node) bool {
				if ret, ok := node.(*goast.ReturnStmt); ok {
					for _, result := range ret.Results {
						if id, ok := result.(*goast.Ident); ok && id.Name == "nil" {
							count++
							break
						}
					}
				}
				return true
			})
			if count != want {
				t.Errorf("%s: %d nil returns, reviewed %d; audit the changed exits", fn.Name.Name, count, want)
			}
			delete(reviewed, fn.Name.Name)
		}
	}
	for name := range reviewed {
		t.Errorf("reviewed production %s missing; update its recovery-owner mapping", name)
	}
}
