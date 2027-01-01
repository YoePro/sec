package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// genericToString resolves a template's universal value.ToString() for the
// specialization being built. A type's own ToString makes it a direct call,
// returned as resolved; otherwise the concrete type's compiler-known
// fallback is built here and handled is true. A concrete receiver reached
// through a reference takes the same path, and an interface value calls the
// ToString slot of its view.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 11(5), 15(3), 58
//   - rules/declarations/generics.md — § 15
//   - rules/compiler/monomorphization.md — §§ 5.4, 8.1
func (fb *functionBuilder) genericToString(call *ast.CallExpression) (resolved *sema.ResolvedCall, value builtValue, handled bool, err error) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || len(call.Arguments) != 0 {
		return nil, builtValue{}, false, nil
	}
	site := member.Property.Token
	known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column)
	receiver, typed := fb.owner.analyzer.TypeOf(member.Object)
	if !ok || known.Name != "ToString" || !typed {
		return nil, builtValue{}, false, nil
	}
	borrowed := receiver.Kind == sema.ReferenceType && receiver.Element != nil && receiver.Element.Kind != sema.SliceType
	if borrowed {
		receiver = *receiver.Element
	}
	if receiver.Kind != sema.GenericType && !borrowed {
		return nil, builtValue{}, false, nil
	}
	concrete := fb.owner.substituteTemplateType(receiver, fb.owner.substitution)
	if concrete.Kind == sema.InterfaceType {
		// The view's table holds the concrete type's text.
		return &sema.ResolvedCall{Kind: sema.ResolvedInterfaceMethodCall, Function: fb.owner.analyzer.InterfaceToString()}, builtValue{}, false, nil
	}
	selected, ok := fb.owner.analyzer.SelectToString(concrete)
	if !ok {
		return nil, builtValue{}, true, fb.unsupported("generic ToString() of "+concrete.Name, site)
	}
	if selected.Method != nil {
		return &sema.ResolvedCall{Kind: sema.ResolvedStaticMethodCall, Function: *selected.Method}, builtValue{}, false, nil
	}
	if selected.CompilerID == "CKM-TOSTRING-STRING" {
		value, err = fb.buildStringToStringIdentity(call, member)
		return nil, value, true, err
	}
	value, built, err := fb.buildScalarToStringOf(call, member.Object, site, selected.CompilerID)
	if err == nil && !built {
		err = fb.unsupported("generic ToString() of "+concrete.Name+" without a canonical text", site)
	}
	return nil, value, true, err
}
