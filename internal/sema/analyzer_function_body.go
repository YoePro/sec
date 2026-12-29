package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// analyzeFunctionBodyInScope checks one callable in an isolated body scope,
// restores its caller's analysis state, and records reference summaries.
// Unsafe callable status never makes the body implicitly unsafe.
// Rules: rules/declarations/functions.md — parameter binding and function bodies;
// rules/memory/unsafe.md — §7(1–5);
// rules/memory/raw_pointers.md — §6(2–3).
func (a *Analyzer) analyzeFunctionBodyInScope(fn *ast.FunctionDeclaration, name string) {
	function, ok := a.lookupFunctionByToken(name, fn.Name.Token)
	if !ok || function.ReturnType.Kind == InvalidType {
		return
	}
	if a.summaryPass && !mayHoldBorrow(producedType(function)) && function.ReturnType.Kind != RawPtrType && !hasArenaReferenceParameter(function) && len(a.arenaHolderRoots(function)) == 0 && !retainsClosures(function) && !a.summarizesInitializerDefaults(function) {
		return
	}
	if function.Extern {
		a.validateExternFunction(function, fn)
		a.recordForeignReferenceParameterFacts(function)
		if fn.Body == nil {
			return
		}
		a.addErrorAtToken(fn.Token, "extern function declarations may not have a Sec body")
		return
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousSpawnArena := a.spawnArena
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	previousFunctionName := a.currentFunctionName
	previousCallable := a.currentCallable
	previousFunctionReturn := a.currentFunctionReturn
	previousFunctionToken := a.currentFunctionToken
	previousFunctionMetadata := a.currentFunctionMetadata
	previousFunctionSummary := a.currentFunctionSummary
	previousHasFunctionSummary := a.hasCurrentFunctionSummary
	previousInFunctionBody := a.inFunctionBody
	previousUnsafe := a.inUnsafe
	previousScopeDepth := a.scopeDepth
	a.symbols = previousSymbols.child()
	a.scopeModuleVariables()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.availabilityStates = placeAvailabilityStates{}
	a.closedResources = resourceLifecycleStates{}
	a.spawnArena = &spawnArenaState{bySpawn: map[*ast.SpawnExpression]*spawnArenaRetention{}, completions: map[lexer.Token]bool{}, handles: map[string]bool{}, bound: map[*ast.SpawnExpression]bool{}}
	a.borrows = a.staticHolderBorrows()
	a.localRefContainers = map[string]localReferenceOrigin{}
	a.arenaGenerations = map[string]int{}
	a.scopeDepth = 0
	a.currentFunctionName = fn.Name.Value
	previousStableBindings := a.currentStableBindings
	defer func() { a.currentStableBindings = previousStableBindings }()
	a.currentStableBindings = a.stableBindingsOf(fn)
	previousVersionTracked := a.currentVersionTrackedBindings
	defer func() { a.currentVersionTrackedBindings = previousVersionTracked }()
	a.currentVersionTrackedBindings = versionTrackedBindingsOf(fn)
	defer a.exposeConstantWrites(fn.Parameters, fn.Body)()
	previousLoopWritten := a.loopWrittenNames
	defer func() { a.loopWrittenNames = previousLoopWritten }()
	a.loopWrittenNames = loopAssignedNames(fn)
	previousWrites, previousReceivers, previousReturned, firstCall := a.callableWrites, a.callableReceivers, a.currentReturnedCallables, len(a.pendingFunctionValueCalls)
	a.callableReceivers = a.methodReceivers(fn)
	a.callableWrites, a.currentReturnedCallables = a.newCallableWriteLog(fn), nil
	defer func() {
		a.resolvePendingLocalCalls(firstCall)
		a.callableWrites, a.callableReceivers, a.currentReturnedCallables = previousWrites, previousReceivers, previousReturned
	}()
	a.currentCallable = a.callGraph.addCallable(function)
	a.currentFunctionReturn = function.ReturnType
	a.currentFunctionToken = function.Token
	a.currentFunctionMetadata = function
	a.currentFunctionSummary = localReferenceOrigin{}
	a.hasCurrentFunctionSummary = false
	previousRawAddress := a.currentRawAddress
	a.currentRawAddress = nil
	defer func() { a.currentRawAddress = previousRawAddress }()
	previousArenaParameterResets := a.currentArenaParameterResets
	a.currentArenaParameterResets = map[int]bool{}
	defer func() { a.currentArenaParameterResets = previousArenaParameterResets }()
	previousArenaPlaceResets, previousHeldArenas, previousArenaJoins := a.currentArenaPlaceResets, a.heldArenas, a.arenaDomainJoins
	a.currentArenaPlaceResets, a.heldArenas, a.arenaDomainJoins = map[string]bool{}, nil, nil
	defer func() {
		a.currentArenaPlaceResets, a.heldArenas, a.arenaDomainJoins = previousArenaPlaceResets, previousHeldArenas, previousArenaJoins
	}()
	previousEnvironmentStores := a.currentEnvironmentStores
	a.currentEnvironmentStores = map[environmentStore]bool{}
	defer func() { a.currentEnvironmentStores = previousEnvironmentStores }()
	a.inFunctionBody = true
	// Callable safety constrains callers; it grants no lexical permission
	// inside this body, nor does an enclosing analysis context.
	a.inUnsafe = false
	defer func() {
		a.symbols = previousSymbols
		a.constInts = previousConstInts
		a.assigned = previousAssigned
		a.availabilityStates = previousMoveReasons
		a.borrows = previousBorrows
		a.closedResources = previousClosedResources
		a.spawnArena = previousSpawnArena
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
		a.currentFunctionName = previousFunctionName
		a.currentCallable = previousCallable
		a.currentFunctionReturn = previousFunctionReturn
		a.currentFunctionToken = previousFunctionToken
		a.currentFunctionMetadata = previousFunctionMetadata
		a.currentFunctionSummary = previousFunctionSummary
		a.hasCurrentFunctionSummary = previousHasFunctionSummary
		a.inFunctionBody = previousInFunctionBody
		a.inUnsafe = previousUnsafe
		a.scopeDepth = previousScopeDepth
	}()

	for _, param := range function.Parameters {
		// An owned by-value parameter is the callee's mutable working binding.
		// Reference parameters retain their referent authority in the type, but
		// the reference binding itself is not implicitly rebindable.
		bindingType := param.Type
		mutableBinding := !param.Ref && !param.MutableRef && param.Type.Kind != ReferenceType
		if param.Variadic {
			// rules/declarations/functions.md sections 29-31: the callee sees
			// one ephemeral, structurally read-only pack, never a mutable array.
			bindingType = NewVariadicPackType(param.Type)
			mutableBinding = false
		}
		symbol := Symbol{Name: param.Name, Type: bindingType, Mutable: mutableBinding, Token: param.Token, Storage: StorageOriginAutomatic, Local: true, Parameter: true, ScopeDepth: 0}
		a.symbols.set(param.Name, symbol)
		a.seedParameterReferenceOrigin(function, param)
		symbol = a.symbols.get(param.Name)
		completionSymbol := symbol
		completionSymbol.Local = true
		a.completionSymbols.set(param.Name, completionSymbol)
		delete(a.constInts, param.Name)
		a.assigned[param.Name] = true
		a.recordDefinition(param.Token)
		a.recordBinding(param.Token, BindingParameter, param.Name, symbol.Type, mutableBinding)
		a.recordReferenceParameterFacts(param)
	}
	// rules/declarations/static.md, receiver semantics; correction15.md keeps the
	// owning type on static methods but does not synthesize self or members.
	if !function.Static {
		a.defineImplicitImplInstanceSymbols(fn.Body, function.ReceiverMutable)
		a.recordReceiverFacts(function)
	}

	if fn.MLIRBody != nil {
		a.recordMLIRBodyEffects(fn.MLIRBody)
		a.recordMLIRBodyReturnOrigin(function)
		return
	}

	defer a.enterInitializer(function)()
	a.analyzeBlockStatements(fn.Body)
	if function.Initializer && a.blockCanFallThrough(fn.Body) {
		a.checkInitializerComplete(function.Token)
	}
	a.setFunctionReferenceSummary(function)

	if !function.Initializer && !a.recoveryInvalid(fn.Body, true) && !a.blockDefinitelyReturns(fn.Body) && function.ReturnType.Kind != VoidType && function.ReturnType.Kind != NeverType {
		a.addErrorAtToken(fn.Name.Token, "function %s must return %s", fn.Name.Value, typeDisplayName(function.ReturnType))
	}
}
