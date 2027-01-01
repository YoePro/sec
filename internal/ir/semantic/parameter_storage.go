package semantic

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
)

// An owned by-value parameter is a mutable local binding of the callee. One the
// body changes lives in local storage from entry, initialized with the argument
// value; any other stays the immutable SSA value it arrived as.
//
// Rules:
//   - rules/declarations/functions.md — § 6 "Owned by-value parameters are mutable local bindings"

// changedBindings finds, before any code is built, the bindings body assigns,
// borrows mutably or changes through a compiler-known operation, whole or
// through a stored field or element.
// Rules: rules/declarations/functions.md — § 6; rules/memory/borrowing.md — § 7.
func (fb *functionBuilder) changedBindings(body *ast.BlockStatement) map[sema.BindingID]bool {
	changed := map[sema.BindingID]bool{}
	mark := func(expr ast.Expression) {
		if root, ok := fb.elementPathRoot(expr).(*ast.Identifier); ok {
			if fact, known := fb.owner.analyzer.ResolvedBindingOf(root); known {
				changed[fact.ID] = true
			}
		}
	}
	_ = walk.Inspect(body, func(node any) error {
		if assignment, ok := node.(*ast.AssignmentStatement); ok {
			mark(assignment.Target)
			return nil
		}
		if call, ok := node.(*ast.CallExpression); ok {
			if member, isMember := call.Callee.(*ast.MemberExpression); isMember && member.Property != nil {
				site := member.Property.Token
				if known, resolved := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); resolved && known.MutatesReceiver() {
					mark(member.Object)
				}
			}
		}
		if expr, ok := node.(ast.Expression); ok {
			if plan, borrowed := fb.owner.analyzer.ResolvedReferencePlanOf(expr); borrowed && plan.Facts.MutableAuthority {
				if reference, explicit := expr.(*ast.RefExpression); explicit {
					expr = reference.Value
				}
				mark(expr)
			}
		}
		return nil
	})
	return changed
}

// storeChangedParameters gives every owned by-value parameter that is changed
// or addressed its storage. One that needs destruction is marked for the owned storage its
// cleanup registration declares.
// Rules: rules/declarations/functions.md — § 6; rules/memory/destruction.md — § 13.
func (fb *functionBuilder) storeChangedParameters(decl *ast.FunctionDeclaration) {
	if fb.resolved == nil || fb.owner.maxPackage < 3 {
		return
	}
	var changed map[sema.BindingID]bool
	for index, parameter := range fb.resolved.Parameters {
		if index >= len(decl.Parameters) || decl.Parameters[index].Name == nil {
			continue
		}
		switch parameter.Type.Kind {
		case sema.ReferenceType, sema.SliceType, sema.StringViewType, sema.VariadicPackType:
			continue
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(decl.Parameters[index].Name)
		if !ok {
			continue
		}
		bound, ok := fb.bindings[fact.ID]
		if !ok || bound.storage != 0 {
			continue
		}
		if changed == nil {
			changed = fb.changedBindings(decl.Body)
		}
		atomic := holdsAtomicObject(fb.owner.module, bound.typ)
		if !changed[fact.ID] && !fb.addressedBindings[fact.ID] && !atomic {
			continue
		}
		if !fb.owner.triviallyDestructible(parameter.Type) {
			if fb.partialRoots == nil {
				fb.partialRoots = map[sema.BindingID]bool{}
			}
			fb.partialRoots[fact.ID] = true
			continue
		}
		if !fb.storageAllowed(bound.typ) && !atomic {
			continue
		}
		loc := location(parameter.Token)
		id := fb.nextStorage
		fb.nextStorage++
		fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: parameter.Name, Type: bound.typ, Mutable: true, Class: StorageLocalAutomatic, Location: loc})
		fb.bindings[fact.ID] = binding{storage: id, typ: bound.typ, mutable: true}
		fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
		fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{bound.value}, Location: loc})
	}
}
