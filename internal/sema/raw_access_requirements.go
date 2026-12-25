package sema

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// rawAccessRequirement defers the concrete pointee and implicit-copy contract of
// ordinary raw access in a template, without assuming every T can be copied.
// Rules: rules/memory/raw_pointers.md — §§11(3–5),12(2–4).
type rawAccessRequirement struct {
	method  string
	element Type
	source  lexer.Token
	copy    bool
}

// rawAccessElementFailure forbids owner duplication and overwriting destruction
// obligations through ordinary raw operations. Specialized ownership operations
// must supply their own replacement contract.
// Rules: rules/memory/raw_pointers.md — §§11(3–5),12(2–4);
// rules/memory/copy_move.md — §§3–5.
func rawAccessElementFailure(method string, element Type, copy bool) string {
	if !compilerKnownSizedType(element) {
		return fmt.Sprintf("RawPtr.%s requires a sized concrete pointee, got %s", method, typeDisplayName(element))
	}
	if method == "Write" && !TriviallyDestructible(element) {
		return fmt.Sprintf("RawPtr.Write cannot overwrite %s because it requires destruction; use a specialized initialization or replacement operation", typeDisplayName(element))
	}
	if copy && requiresOwnershipTransfer(element) {
		return fmt.Sprintf("RawPtr.%s cannot copy %s because it is not copyable; use an explicit ownership operation", method, typeDisplayName(element))
	}
	return ""
}

// validateRawAccessElement checks the ordinary raw access contract before memory
// effects are published, deferring generic obligations to demanded specializations.
// Rules: rules/memory/raw_pointers.md — §§11(3–5),12(2–4),31;
// rules/declarations/generics.md — specialization validity.
func (a *Analyzer) validateRawAccessElement(call *ast.CallExpression, element Type, method string, copy bool) bool {
	member := call.Callee.(*ast.MemberExpression)
	if typeMentionsGenericParameter(element) {
		if method == "Write" {
			_, explicit := explicitMoveArgument(call.Arguments[0])
			_, reusable := a.resolvePlace(explicitMoveSource(call.Arguments[0]))
			copy = reusable && !explicit
		}
		if !a.summaryPass && validDefinitionToken(a.currentFunctionMetadata.Token) {
			key := sourceTokenLocation(a.currentFunctionMetadata.Token)
			requirement := rawAccessRequirement{method, element, member.Property.Token, copy}
			for _, old := range a.rawAccessRequirements[key] {
				if sameSourceToken(old.source, requirement.source) {
					return true
				}
			}
			a.rawAccessRequirements[key] = append(a.rawAccessRequirements[key], requirement)
		}
		return true
	}
	if message := rawAccessElementFailure(method, element, copy); message != "" {
		a.reportInvalidRawPointerOperation(member.Property.Token, "Raw memory access does not grant ownership or bypass required destruction.", "%s", message)
		return false
	}
	return true
}

// validateRawAccessGenericRequirements checks deferred pointee contracts at every
// demanded concrete specialization, including forwarded/recursive templates.
// Rules: rules/memory/raw_pointers.md — §§11(3–5),12(2–4);
// rules/compiler/monomorphization.md — §§6–7.
func (a *Analyzer) validateRawAccessGenericRequirements() {
	reported := map[string]bool{}
	a.walkConcreteGenericRequirements(func(demand concreteGenericRequirement) {
		template, substitution, call := demand.template, demand.substitution, demand.call
		for _, requirement := range a.rawAccessRequirements[template] {
			element := substituteGenericType(requirement.element, substitution)
			if typeMentionsGenericParameter(element) {
				continue
			}
			message := rawAccessElementFailure(requirement.method, element, requirement.copy)
			if message == "" {
				continue
			}
			key := fmt.Sprintf("%v|%v|%s", sourceTokenLocation(call), sourceTokenLocation(requirement.source), typeDisplayName(element))
			if reported[key] {
				continue
			}
			reported[key] = true
			before := len(a.errors)
			a.addErrorAtTokenWithMetadataAndPrevious(call, requirement.source, diagnostics.RawPointerInvalidOperation,
				"Use a copy-readable pointee for Read, and a trivially destructible pointee with legal argument transfer for Write; unsafe cannot override ownership.", "%s in this specialization of a generic template", message)
			a.attachInstantiationTrace(before, demand.trace)
		}
	})
}
