package semantic

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// declareAllocationContext gives a function that requires ambient
// allocation context (Sema's § 77 summary) its compiler-hidden first input,
// from package 19 on. A program or test entry root instead produces the
// target-provided context in its entry block (it returns the profile then);
// a task/thread entry does not inherit its spawner's context and an
// exported/foreign-ABI function cannot gain one, so both stay named
// boundaries. The source signature never changes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 51-64, 107-109.
func (fb *functionBuilder) declareAllocationContext(decl *ast.FunctionDeclaration, resolved sema.Function) (string, error) {
	b := fb.owner
	if decl.Name == nil || !b.takesAllocationContext(resolved) {
		return "", nil
	}
	token := decl.Name.Token
	// The native track's early string admission adds a context only where
	// one exists; elsewhere a function keeps its pre-P19 shape and a runtime
	// materialization in it stops at its own named boundary.
	nativeOnly := b.maxPackage < arenaLoweringPackage
	switch b.analyzer.CallRootKindAt(token) {
	case sema.CallRootProgramEntry, sema.CallRootTestEntry:
		capabilities := b.analyzer.AllocationCapabilities()
		if !capabilities.HasActiveArenaContext() {
			if nativeOnly {
				return "", nil
			}
			return "", fb.unsupported("entry root requiring an allocation context without a target-provided context (profile "+capabilities.Profile+")", token)
		}
		return capabilities.Profile, nil
	case sema.CallRootTaskEntry, sema.CallRootThreadEntry:
		if nativeOnly {
			return "", nil
		}
		return "", fb.unsupported("task/thread entry requiring an allocation context (a spawned execution does not inherit its parent's context, P19 § 63)", token)
	}
	if resolved.ABI != "" {
		if nativeOnly {
			return "", nil
		}
		return "", fb.unsupported("exported function requiring an allocation context (needs a wrapper or Sec-aware ABI contract, P19 § 64)", token)
	}
	fb.receiveAllocationContext(location(token))
	return "", nil
}

// receiveAllocationContext gives the function its hidden context parameter.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56-58.
func (fb *functionBuilder) receiveAllocationContext(loc Location) {
	value := fb.newValue(fb.owner.module.Types.InternAllocationContext(), OwnershipCompilerTemporary, loc)
	fb.fn.Parameters = append(fb.fn.Parameters, Parameter{Name: "$context", Value: value, HiddenAllocationContext: true, Location: loc})
	fb.fn.RequiresAllocationContext = true
	fb.allocationContext = &AllocationContextFacts{Value: value.ID, Origin: ContextPropagated}
}

// takesAllocationContext reports that function has (and its callers pass)
// the hidden allocation context: from package 19 every Sec callable that
// requires ambient context, and below it, on the native track's early string
// admission, only those that require it for runtime string materialization,
// so that other forms keep their earlier shape, with
// BuildOptions.NativeOwnedArena those that create an owned Arena and with
// BuildOptions.NativeDynamicArrays those that grow a dynamic array.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 51-58, 77;
// rules/memory/allocation.md — § 28A(4).
func (b *builder) takesAllocationContext(function sema.Function) bool {
	if !b.lowersAllocationContexts() || function.Extern || !b.analyzer.RequiresAllocationContextOf(function) {
		return false
	}
	return b.maxPackage >= arenaLoweringPackage || b.analyzer.RequiresStringContextOf(function) ||
		b.nativeOwnedArena && b.analyzer.RequiresOwnedArenaContextOf(function) ||
		b.nativeDynamicArrays && b.analyzer.RequiresDynamicArrayContextOf(function)
}

// produceTargetAllocationContext creates the target-provided context of an
// entry root from its resolved profile (§ 60).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 53, 60, 119.
func (fb *functionBuilder) produceTargetAllocationContext(profile string, loc Location) {
	context := fb.owner.module.Types.InternAllocationContext()
	value := fb.newValue(context, OwnershipCompilerTemporary, loc)
	facts := &AllocationContextFacts{Value: value.ID, Origin: ContextTarget, OriginPlan: "target-provided:" + profile}
	fb.emit(Operation{Kind: OpAllocationContextTarget, Results: []Value{value}, AllocationContext: facts, Location: loc})
	fb.allocationContext = facts
}

// callableDeclarationToken is the token Sema's call graph declares the
// callable at: the resolved function's own token, which for a property
// accessor is its accessor body rather than the shared property name.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 77; rules/compiler/semantic_ir.md — § 26.
func callableDeclarationToken(decl *ast.FunctionDeclaration, resolved sema.Function) lexer.Token {
	if resolved.Token.Line != 0 {
		return resolved.Token
	}
	return decl.Name.Token
}

// forwardAllocationContext passes the active context as the first operand
// of a direct call to a function that requires one; other calls get none.
// Method, property-accessor and ordinary calls share it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58, 108.
func (fb *functionBuilder) forwardAllocationContext(op *Operation, callee sema.Function, token lexer.Token) error {
	takes := false
	if slot := fb.owner.interfaceSlotFunction(op.Callee); slot != nil {
		// The slot decides, whatever implementation the view reaches.
		takes = slot.RequiresAllocationContext
	} else if strings.HasPrefix(string(op.Callee), callableSlotPrefix) {
		takes = true
		if fb.allocationContext == nil {
			// Sema gives a context to every function whose call may need one
			// (allocation.md § 6(4a)); no target of this call does.
			fb.passAbsentContext(op, token)
			return nil
		}
	} else {
		takes = fb.owner.takesAllocationContext(callee)
	}
	if op.Kind != OpDirectCall || !takes {
		return nil
	}
	// Before package 19 an exported callee keeps its ABI without a context
	// (declareAllocationContext), so none is passed.
	if fb.owner.maxPackage < arenaLoweringPackage && callee.ABI != "" {
		return nil
	}
	if fb.allocationContext == nil {
		return fb.unsupported("call to a function requiring an allocation context from a caller without one", token)
	}
	fb.passAllocationContext(op)
	return nil
}

// passAllocationContext makes the active context the first operand of a call.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58, 108.
func (fb *functionBuilder) passAllocationContext(op *Operation) {
	facts := *fb.allocationContext
	op.Operands = append([]ValueID{facts.Value}, op.Operands...)
	op.ArgumentActions = append([]ArgumentAction{ArgumentAllocationContext}, op.ArgumentActions...)
	for index := range op.PreservedArenas {
		op.PreservedArenas[index]++
	}
	op.AllocationContext = &facts
}
