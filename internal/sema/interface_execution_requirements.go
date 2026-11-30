package sema

import (
	"strings"

	"sec/internal/diagnostics"
)

// interfaceImplementationRequirements resolves the implementation's effective
// contract after the execution fixed point, preserving a stronger declaration.
// A missing summary after that point is unknown, never a proven empty contract.
// Rules: rules/concurrency/cancellation.md — §24A(4–5),(7),(9).
func (a *Analyzer) interfaceImplementationRequirements(method Function) ([]string, bool) {
	if method.ExecutionRequirements != nil {
		return method.ExecutionRequirements, true
	}
	contract, known := a.executionContracts[callableID(method)]
	if known {
		return contract.Inferred, true
	}
	// Bodyless foreign declarations have a fixed context-free contract; require
	// clauses on them remain an explicit unsupported frontend capability.
	if method.Extern {
		return nil, true
	}
	return nil, false
}

// interfaceExecutionRequirementsCompatible checks D implies S independently
// of receiver, ownership and effect guarantees. Initial structural validation
// defers inferred contracts until their mandatory fixed point has completed.
// Rules: rules/declarations/interfaces.md — §6 MD-138 amendment;
// rules/concurrency/cancellation.md — §24A(7),(9).
func (a *Analyzer) interfaceExecutionRequirementsCompatible(method, required Function) bool {
	if a.executionContracts == nil && method.ExecutionRequirements == nil {
		return true
	}
	entries, known := a.interfaceImplementationRequirements(method)
	return known && requirementsImply(required.ExecutionRequirements, entries)
}

// validateInterfaceExecutionRequirements completes provisional structural
// conformance after inference. Only structurally matched members are revisited,
// so unrelated declaration errors do not cascade or repeat. Invalid contracts
// update the same compiler-owned conformance facts consumed by tooling.
// Rules: rules/declarations/interfaces.md — §§6,12;
// rules/concurrency/cancellation.md — §24A(5),(7),(9).
func (a *Analyzer) validateInterfaceExecutionRequirements() {
	for index := range a.interfaceConformanceFacts {
		fact := &a.interfaceConformanceFacts[index]
		if fact.State != diagnostics.ProofValid {
			continue
		}
		typ, exists := a.types[fact.TypeName]
		if !exists || typ.Module != fact.TypeModule {
			continue
		}
		for _, iface := range typ.Implements {
			if typeDisplayName(iface) != fact.Interface {
				continue
			}
			for _, required := range iface.InterfaceMethods {
				methods := a.functions[typ.Name+"."+required.Name]
				if a.hasCompatibleInterfaceMethod(typ, iface, methods, required) {
					continue
				}
				expected := substituteInterfaceSelf(required, typ)
				for _, method := range methods {
					method = a.instantiateGenericImplMethod(method, methodReceiverInfo{Type: typ})
					if !compatibleInterfaceMethodSignature(method, expected) ||
						method.Static != expected.Static ||
						(!expected.ReceiverMutable && method.ReceiverMutable) ||
						!sameConcreteType(method.ReturnType, expected.ReturnType) {
						continue
					}
					entries, known := a.interfaceImplementationRequirements(method)
					actual := "an unresolved execution contract"
					if known {
						actual = "no execution requirements"
						if len(entries) > 0 {
							actual = "require(" + strings.Join(entries, ", ") + ")"
						}
					}
					diagnostic := a.addInterfaceConformanceError(method.Token, required.Token,
						diagnostics.InterfaceMemberIncompatible,
						"The interface's declared contract must imply the implementation's effective requirements. Use a compatible implementation or change the interface contract and its callers; invocation context cannot repair conformance.",
						"type %s method %s has %s, which is not satisfied by interface %s contract %s",
						typ.Name, required.Name, actual, iface.Name, interfaceRequirementDisplay(expected))
					fact.State = diagnostics.ProofInvalid
					fact.Failures = append(fact.Failures, InterfaceConformanceFailure{Member: required.Name, Diagnostic: diagnostic})
					break
				}
			}
		}
	}
}
