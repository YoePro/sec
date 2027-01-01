package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// deferredFunction is an own function BuildOptions.Demanded left unbuilt.
type deferredFunction struct {
	decl     *ast.FunctionDeclaration
	resolved sema.Function
}

// buildReachedDeferred builds, to a fixpoint, every deferred own function a
// built body calls or references, so a demanded function never calls an
// undefined sibling; functions no link root reaches stay unmaterialized.
// Rules: rules/compiler/linking.md — §§ 13, 35, 40.
func (b *builder) buildReachedDeferred() error {
	for len(b.deferred) != 0 {
		var reached []deferredFunction
		callees := interfaceTargets(b.module)
		for _, adapter := range b.callableAdapters {
			callees = append(callees, adapter.target)
		}
		for _, fn := range b.module.Functions {
			callees = append(callees, calleesOf(fn.Blocks)...)
		}
		for _, id := range callees {
			if pending, ok := b.deferred[id]; ok {
				delete(b.deferred, id)
				reached = append(reached, pending)
			}
		}
		if len(reached) == 0 {
			return nil
		}
		for _, pending := range reached {
			if err := b.buildResolvedFunction(pending.decl, pending.resolved); err != nil {
				return err
			}
		}
	}
	return nil
}

// calleesOf lists the callee identities of blocks, including nested regions.
// Rules: rules/compiler/linking.md — §§ 13, 35 (reachability from link roots).
func calleesOf(blocks []*Block) []FunctionID {
	var ids []FunctionID
	for _, block := range blocks {
		for _, op := range block.Operations {
			if op.Callee != "" {
				ids = append(ids, op.Callee)
			}
			if op.InlineAsm != nil {
				for _, symbol := range op.InlineAsm.Symbols {
					if symbol.Function != "" {
						ids = append(ids, symbol.Function)
					}
				}
			}
			if op.Region != nil {
				ids = append(ids, calleesOf(op.Region.Blocks)...)
			}
		}
	}
	return ids
}
