package sema

import "sec/internal/ast"

// interfaceMethodRequirement resolves a finite interface member and its fixed
// execution contract; an omitted clause is context-free, never inferred.
// Rules: rules/declarations/interfaces.md — §§6,9;
// rules/concurrency/cancellation.md — §24A(9).
func (a *Analyzer) interfaceMethodRequirement(interfaceName string, fn *ast.FunctionDeclaration) Function {
	function := Function{
		ExecutionRequirements: normalizedRequirementClause(fn.ExecutionRequirements),
		Name:                  fn.Name.Value,
		Module:                a.currentModule,
		Token:                 fn.Name.Token,
		Static:                fn.Static,
		ReceiverMutable:       fn.ReceiverCapability == ast.ReceiverMutable,
	}
	if function.ExecutionRequirements == nil {
		function.ExecutionRequirements = []string{}
	}
	if !fn.Static {
		function.ImplTarget = interfaceName
	}
	a.withImplTarget(interfaceName, func() {
		for _, param := range fn.Parameters {
			paramType, ok := a.resolveType(param.Type)
			if !ok {
				// Keep the position with an invalid type so conformance does
				// not report a parameter-count cascade of the unresolved type.
				function.Parameters = append(function.Parameters, FunctionParameter{Name: param.Name.Value, Type: Type{Kind: InvalidType}, Token: param.Name.Token, Ref: param.Ref, MutableRef: param.MutableRef, Consuming: param.Consuming, Variadic: param.Variadic})
				continue
			}
			if paramType.Kind == VoidType {
				a.addErrorAtToken(param.Type.Token, "interface method parameter %q cannot have type void", param.Name.Value)
				continue
			}
			if param.Consuming && paramType.Kind == ReferenceType {
				if paramType.ReferenceMutable {
					a.addErrorAtToken(param.Name.Token, "consuming parameter cannot use ref mut type")
				} else {
					a.addErrorAtToken(param.Name.Token, "consuming parameter cannot use ref type")
				}
				continue
			}
			function.Parameters = append(function.Parameters, FunctionParameter{
				Name:       param.Name.Value,
				Type:       paramType,
				Token:      param.Name.Token,
				Ref:        param.Ref,
				MutableRef: param.MutableRef,
				Consuming:  param.Consuming,
				Variadic:   param.Variadic,
			})
		}
		returnType, ok := a.resolveType(fn.ReturnType)
		if ok {
			function.ReturnType = returnType
		} else {
			function.ReturnType = Type{Kind: InvalidType}
		}
		a.checkToStringSignature(fn, function.ReturnType)
	})
	return function
}

// sameInterfaceRequirementSignature compares the full inherited contract;
// normalized execution requirements are not merged or an overload discriminator.
// Rules: rules/declarations/interfaces.md — §§5–6;
// rules/concurrency/cancellation.md — §24A(7),(9).
func sameInterfaceRequirementSignature(left Function, right Function) bool {
	if left.Static != right.Static || left.ReceiverMutable != right.ReceiverMutable ||
		!requirementsImply(left.ExecutionRequirements, right.ExecutionRequirements) ||
		!requirementsImply(right.ExecutionRequirements, left.ExecutionRequirements) {
		return false
	}
	if len(left.Parameters) != len(right.Parameters) {
		return false
	}
	for i := range left.Parameters {
		if left.Parameters[i].Ref != right.Parameters[i].Ref || left.Parameters[i].MutableRef != right.Parameters[i].MutableRef || left.Parameters[i].Consuming != right.Parameters[i].Consuming || left.Parameters[i].Variadic != right.Parameters[i].Variadic {
			return false
		}
		if isSelfParameter(left.Parameters[i]) && isSelfParameter(right.Parameters[i]) {
			if left.Parameters[i].Type.Kind != ReferenceType || right.Parameters[i].Type.Kind != ReferenceType {
				return false
			}
			continue
		}
		if !sameConcreteType(left.Parameters[i].Type, right.Parameters[i].Type) {
			return false
		}
	}
	return true
}

// sameInterfaceOverloadIdentity follows rules/declarations/functions.md and
// rules/declarations/interfaces.md. correction10.md requires parameter-type
// identity to preserve overloads while return/receiver/ownership remain
// callable-contract compatibility checks rather than overload discriminators.
func sameInterfaceOverloadIdentity(left Function, right Function) bool {
	if left.Name != right.Name || len(left.Parameters) != len(right.Parameters) {
		return false
	}
	for i := range left.Parameters {
		if left.Parameters[i].Variadic != right.Parameters[i].Variadic {
			return false
		}
		if !sameConcreteType(left.Parameters[i].Type, right.Parameters[i].Type) {
			return false
		}
	}
	return true
}
