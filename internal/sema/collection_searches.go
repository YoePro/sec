package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// ResolvedCollectionSearch is the linear search of `items.Contains(value)`,
// `items.IndexOf(value)` or `items.Remove(value)` on a list. Membership is the
// equivalent `value in items` over the same operand nodes; its element equality
// is published by ResolvedMembershipEqualityOf. The receiver is evaluated first.
// Rules: rules/collections/collections.md — §§ 13.7–13.9;
// rules/foundations/operators.md — "Array and slice membership", § 51(5).
type ResolvedCollectionSearch struct {
	Method     string
	Membership *ast.InfixExpression
	ListType   Type
}

// checkListSearch requires the element equality a list search uses and
// publishes the search. Map and set searches use the key contract instead.
// Rules: rules/collections/collections.md — §§ 13.7–13.9.
func (a *Analyzer) checkListSearch(call *ast.CallExpression, receiver Type, member CompilerKnownMember) bool {
	receiver = dereferenceType(receiver)
	if receiver.Name != "list" || len(receiver.TypeArgs) == 0 {
		return true
	}
	callee, ok := call.Callee.(*ast.MemberExpression)
	if !ok || callee.Property == nil {
		return true
	}
	element := receiver.TypeArgs[0]
	if !EqualityComparable(element) {
		a.addErrorAtTokenWithMetadata(callee.Property.Token, diagnostics.OperatorInvalidMembership,
			"Use a collection whose element type supports equality, or perform an explicit content or identity search.",
			"%s", fmt.Sprintf("cannot search %s with %s because element type %s is not equality-comparable", typeDisplayName(receiver), member.Name, typeDisplayName(element)))
		return false
	}
	if a.summaryPass {
		return true
	}
	search := ResolvedCollectionSearch{Method: member.Name, ListType: receiver,
		Membership: &ast.InfixExpression{Token: callee.Property.Token, Left: call.Arguments[0], Operator: "in", Right: callee.Object}}
	a.recordMembershipEquality(search.Membership, Type{Kind: ArrayType, Element: &element})
	a.recordTemporaryArrayOwner(callee.Object)
	if a.collectionSearches == nil {
		a.collectionSearches = map[*ast.CallExpression]ResolvedCollectionSearch{}
	}
	a.collectionSearches[call] = search
	return true
}

// ResolvedCollectionSearchOf returns the search a list call performs.
// Rules: rules/collections/collections.md — §§ 13.7–13.9.
func (a *Analyzer) ResolvedCollectionSearchOf(call *ast.CallExpression) (ResolvedCollectionSearch, bool) {
	if a == nil || call == nil {
		return ResolvedCollectionSearch{}, false
	}
	search, ok := a.collectionSearches[call]
	return search, ok
}
