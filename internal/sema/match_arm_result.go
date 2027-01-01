package sema

import "sec/internal/ast"

// joinMatchArmResult joins only continuing arms into the common match value
// type. Canonical arm flow, including a testing invocation exit, takes priority
// over a terminal operation's syntactic void type. Unknown flow cannot prove
// termination. No result or conversion is fabricated for a terminated path.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 20(2)–(3), 21, 22;
// rules/tooling/testing.md — §§ 12–14, 33.2.
func (a *Analyzer) joinMatchArmResult(arm *ast.MatchArm, armType Type, resultType *Type, hasResultType *bool) {
	if armType.Kind == InvalidType {
		return
	}
	if flow, known := a.matchArmFlows[arm]; known && flow.Valid() && !flow.CanContinue() {
		return
	}
	body := arm.Body
	if body == nil {
		if final, ok := tryHandlerBlockValue(arm.BlockBody); ok {
			body = final
		}
	}
	if !*hasResultType {
		*resultType = armType
		*hasResultType = true
		return
	}
	if joined, callable := joinedCallableType(*resultType, armType); callable {
		*resultType = joined
		return
	}
	if !a.canInitializeUnrecorded(*resultType, armType, body) && !a.canInitializeUnrecorded(armType, *resultType, body) {
		a.addErrorAtToken(expressionToken(body), "match arms must produce compatible types, got %s and %s", typeDisplayName(*resultType), typeDisplayName(armType))
	}
}
