package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// enterUnsafeScope opens one lexical unsafe region for the operations built
// next. The caller restores the previous scopes when the body ends.
// Rules: rules/memory/unsafe.md — § 4; rules/compiler/semantic_ir.md — § 47(3).
func (fb *functionBuilder) enterUnsafeScope(marker lexer.Token, body *ast.BlockStatement) {
	at := location(marker)
	fb.unsafeScopes = append(append([]Location(nil), fb.unsafeScopes...), at)
	scope := UnsafeScope{Marker: at, End: location(body.EndToken)}
	for _, known := range fb.fn.UnsafeScopes {
		if known == scope {
			// One source scope lowered again, as in a repeated defer body.
			return
		}
	}
	fb.fn.UnsafeScopes = append(fb.fn.UnsafeScopes, scope)
}

// contains reports a source position inside the scope.
// Rules: rules/memory/unsafe.md — lexical unsafe authorization.
func (scope UnsafeScope) contains(at Location) bool {
	before := func(a, b Location) bool { return a.Line < b.Line || a.Line == b.Line && a.Column <= b.Column }
	return at.File == scope.Marker.File && before(scope.Marker, at) && before(at, scope.End)
}

// verifyUnsafeProvenance checks that every unsafe operation still names the
// lexical authorization that covers it: an operation inside an unsafe region is
// not authorized from outside it, a region authorizes nothing beyond its
// closing brace, and a call of an unsafe function has some authorization.
//
// Rules:
//   - rules/memory/unsafe.md — §§ 4, 5
//   - rules/compiler/semantic_ir.md — § 47(3), "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — §§ 7(1), 8(4), B59
func verifyUnsafeProvenance(module *Module, fn *Function) error {
	unsafe := map[FunctionID]bool{}
	for _, callee := range module.Functions {
		unsafe[callee.ID] = callee.Unsafe
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			covered := false
			var named *UnsafeScope
			for index := range fn.UnsafeScopes {
				scope := &fn.UnsafeScopes[index]
				covered = covered || scope.contains(op.Location)
				if op.UnsafeAuthorization != nil && *op.UnsafeAuthorization == scope.Marker {
					named = scope
				}
			}
			switch {
			case named != nil && !named.contains(op.Location):
				return fmt.Errorf("^%d %s is authorized by an unsafe scope that ends before it", block.ID, op.Kind)
			case named == nil && covered && op.UnsafeAuthorization != nil && *op.UnsafeAuthorization == fn.Location:
				return fmt.Errorf("^%d %s lost the authorization of its unsafe scope", block.ID, op.Kind)
			case (op.Kind == OpDirectCall || op.Kind == OpForeignCall) && unsafe[op.Callee] && op.UnsafeAuthorization == nil && !covered && !fn.Unsafe:
				return fmt.Errorf("^%d call of unsafe %s has no unsafe authorization", block.ID, op.Callee)
			}
		}
	}
	return nil
}
