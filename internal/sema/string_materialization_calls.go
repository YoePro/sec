package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// stringConstructorElement names the element type of the borrowed sequence a
// static string materializer takes.
// Rules: rules/library/core-library.md — §§ 5.2, 5.2A.
func stringConstructorElement(member CompilerKnownMember) string {
	switch member.ID {
	case "CKM-STRING-FROMBYTEARRAY":
		return "byte"
	case "CKM-STRING-CONCAT":
		return "string"
	}
	return "rune"
}

// inferCompilerKnownStringConstructor validates the borrowed byte/rune/string
// sequence of a static string materializer and retains Result[StringError].
// No input ownership is transferred and no byte ToString decoder is implied.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§1.2–1.7,2.1–2.6,8.1–8.4; rules/memory/borrowing.md — §15.2.
func (a *Analyzer) inferCompilerKnownStringConstructor(expr *ast.CallExpression, member CompilerKnownMember) (Type, expressionValue, bool) {
	if !a.checkCompilerKnownCallArity(expr, "string."+member.Name, 1, 1) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if move, explicit := explicitMoveArgument(expr.Arguments[0]); explicit {
		element := a.types[stringConstructorElement(member)]
		sequence := Type{Name: element.Name + "[]", Kind: SliceType, Element: &element}
		parameter := FunctionParameter{Name: "data", Type: Type{Name: "ref " + sequence.Name, Kind: ReferenceType, Element: &sequence}}
		function := Function{Name: "string." + member.Name}
		// Prefer the real trusted-core declaration when it is loaded; a
		// compiler-only analysis must not fabricate a source location.
		for _, declared := range a.functions[function.Name] {
			if len(declared.Parameters) == 1 && a.isTrustedCoreSourceToken(declared.Token) {
				parameter.Token = declared.Parameters[0].Token
				parameter.Name = declared.Parameters[0].Name
				function.Token = declared.Token
				break
			}
		}
		a.reportMoveIntoBorrowedParameter(move, parameter, function, expr)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	argumentType, _ := a.inferExpression(expr.Arguments[0])
	sequence := dereferenceType(argumentType)
	want := stringConstructorElement(member)
	if (sequence.Kind != ArrayType && sequence.Kind != SliceType) || sequence.Element == nil || sequence.Element.Name != want {
		a.addErrorAtToken(expressionToken(expr.Arguments[0]), "string.%s requires a %s array or slice, got %s", member.Name, want, typeDisplayName(argumentType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	a.recordStringMaterializer(expr, true)
	return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
}

// stringMaterializerSite is a resolved compiler-known operation that
// materializes a string (string.FromByteArray / FromRuneArray, a
// materializing compiler-known ToString, StringView.ToString, string fill) and
// the allocation context active where it was analyzed.
type stringMaterializerSite struct {
	site    stringMaterializationSite
	context AllocationContext
	// p23Boundary marks an operation Semantic IR always stops at its named
	// P23 string-lowering boundary, so the allocation-readiness gate leaves
	// its report to that boundary.
	p23Boundary bool
}

// recordStringMaterializer remembers a resolved compiler-known string
// materializer, located at its member name or, for a call without one (fill),
// at the call. Its result storage is a string materialization in the ambient
// allocation context, published once all plans are final by
// reportStringMaterializations; failure is the operation's Result.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§ 2.6, 4.6; rules/compiler/compiler_known_members.md — §§ 50(2), 62, 88;
// rules/memory/allocation.md — §§ 3(1), 17, 24.
func (a *Analyzer) recordStringMaterializer(expr *ast.CallExpression, p23Boundary bool) {
	token := expr.Token
	if member, ok := expr.Callee.(*ast.MemberExpression); ok && member.Property != nil {
		token = member.Property.Token
	}
	if a.stringMaterializerSites == nil {
		a.stringMaterializerSites = map[*ast.CallExpression]stringMaterializerSite{}
	}
	a.stringMaterializerSites[expr] = stringMaterializerSite{
		site:        stringMaterializationSite{callable: a.currentCallable, reachable: a.callGraphPathReachable && !a.summaryPass, token: token},
		context:     a.activeAllocationContext(),
		p23Boundary: p23Boundary,
	}
}

// isP23StringMaterializerSite reports that source is a recorded string
// materializer that Semantic IR stops at its named P23 boundary.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 35–37.
func (a *Analyzer) isP23StringMaterializerSite(source lexer.Token) bool {
	key := sourceTokenLocation(source)
	for _, materializer := range a.stringMaterializerSites {
		if materializer.p23Boundary && sourceTokenLocation(materializer.site.token) == key {
			return true
		}
	}
	for _, calls := range a.genericConstraintCalls {
		for _, call := range calls {
			if call.fallback && sourceTokenLocation(call.token) == key {
				return true
			}
		}
	}
	return false
}
