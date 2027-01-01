package semantic

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
	"sec/internal/sema/constant"
)

type BuildOptions struct {
	RequestedModule string
	SourceFiles     []string
	MaxPackage      uint8
	// Exported builds the module as a unit other modules link against: the
	// accessors of its non-generic types are defined even when the module
	// itself never calls them, because importing modules declare them
	// (semantic_ir.md § 5(1); linking.md § 15).
	Exported bool
	// Tests builds the requested module's valid test bodies as test entries
	// (testing.md § 33.1); it requires a TestCompilationPlan analysis.
	Tests bool
	// TestSelection, when non-nil, limits the built test entries to the
	// selected tests (testing.md §§ 28.6-28.7, 34.4). Unselected tests keep
	// their compact TestId position, so a TestId never depends on the
	// selection; they are neither built nor linked.
	TestSelection func(sema.TestIdentity) bool
	// TestIDBase offsets the compact TestIds of this module's test entries,
	// so the modules of one multi-module test plan share a single harness
	// with plan-wide unique TestIds (testing.md §§ 26.3, 32, 36.2).
	TestIDBase uint32
	// SpecializationLimit is a compiler work budget, never a language-validity
	// limit or part of specialization identity. Zero selects the documented
	// implementation default. Rules: rules/compiler/monomorphization.md §18.7.
	SpecializationLimit int
	// Demanded, when non-nil, limits an Exported module to the functions its
	// importers call and everything they reach in this module: a public
	// declaration need not be materialized when no link root requires it
	// (linking.md §§ 13, 35). Nil builds every function.
	Demanded func(FunctionID) bool
	// NativeStringMaterialization admits, below package 19, exactly the
	// hidden allocation context and runtime string materialization (concat,
	// interpolation and string +=) that the native track lowers through the
	// hosted implicit Arena, on targets with a target-provided context; every
	// other Arena/allocation form keeps its package boundary (allocation.md § 28A(4); P19 §§ 51-64; P23 § 21).
	NativeStringMaterialization bool
	// NativeDefer admits, below package 17, defer registration and its
	// cleanup.run-scope/run-function execution points, which the native track
	// lowers to registration flags and inlined bodies. Owned-value tracking
	// keeps its package-17 boundary (defer.md §§ 8-13; P17 §§ 41-44).
	NativeDefer bool
	// NativeOwnedArena admits, below packages 17 and 19, an owned Arena:
	// Arena.WithCapacity/Growable creation on a target with the hosted
	// provider, the empty default Arena{} on every profile (arena.md
	// § 131(3)), HasResetHeadroom, Reset and Release of the local, and its P17
	// cleanup tracking with the implicit destruction at scope or function exit.
	// Every other owned type keeps its package-17 boundary (arena.md §§ 12-13,
	// 35, 43, 46; P17 §§ 38-44; P19 §§ 111-117).
	NativeOwnedArena bool
	// NativeDynamicArrays admits, below package 18, owning dynamic arrays
	// `T[]` of trivially destructible elements (and of such arrays) whose
	// backing the active implicit Arena context owns, in a module that spells
	// one: Append, Clear, RemoveAt, Fill, Len, indexing, moves and returns.
	// It produces the P17 ownership operations as NativeOwnedArena does
	// (layout.md § 21(7); P18 §§ 4-7, 52, 63-67).
	NativeDynamicArrays bool
	// StaticTeardown adds, beside the command entry of the requested module,
	// the function that destroys the program's statics at normal shutdown
	// (static.md § 20; initialization.md § 33).
	StaticTeardown bool
	// StaticInstances, when set, collects the storage of the generic static
	// instances the build uses. The teardown destroys every collected one, so
	// the units of a program share one collection.
	StaticInstances *StaticInstances
}

// Build consumes resolved semantics for the requested module, requiring its
// canonical iterator plans before constructing any representation. Unsupported
// implementation capabilities remain distinct from absent semantic proof.
// Allocation selection must survive the representation boundary unchanged.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/compiler/semantic_ir.md — §§64(2–5), 65.
// rules/memory/allocation.md — §§25(1)–(5),26(1)–(3).
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§4,79,128,135 (capability preflight).
func Build(program *ast.Program, analyzer *sema.Analyzer, options BuildOptions) (*Module, error) {
	if program == nil || analyzer == nil {
		return nil, fmt.Errorf("program and completed analyzer are required")
	}
	if options.SpecializationLimit < 0 {
		return nil, fmt.Errorf("specialization work budget cannot be negative")
	}
	limit := options.SpecializationLimit
	if limit == 0 {
		limit = maxSpecializations
	}
	// The default is the newest completed SEC-MLIR package: P14 fixed arrays
	// (rules/mlir/packages/sec-mlir-dialect_package14-implementation-report.md).
	if options.MaxPackage == 0 {
		options.MaxPackage = 14
	}
	identity := options.RequestedModule
	if identity == "" {
		identity = requestedModule(program, options.SourceFiles)
	}
	if err := analyzer.ValidateLoweringReadiness(program, identity); err != nil {
		return nil, err
	}
	var preserved func(sema.AllocationContextFact) bool
	if options.MaxPackage >= dynamicArrayLoweringPackage {
		// P18 dynamic-array growth carries its context, identity and
		// reclamation authority on dynamic-array.grow-backing.
		preserved = analyzer.IsDynamicArrayAppendGrowth
	}
	if options.NativeStringMaterialization && options.MaxPackage < arenaLoweringPackage && analyzer.AllocationCapabilities().HasActiveArenaContext() {
		// Only runtime string materialization joins the native track early,
		// next to whatever the package level already preserves (P18 growth).
		earlier := preserved
		preserved = func(fact sema.AllocationContextFact) bool {
			return analyzer.IsLowerableStringMaterialization(fact) || earlier != nil && earlier(fact)
		}
	}
	nativeDynamicArrays := options.NativeDynamicArrays && options.MaxPackage < arenaLoweringPackage && analyzer.AllocationCapabilities().HasActiveArenaContext() && moduleMentionsDynamicArray(program, identity)
	if nativeDynamicArrays {
		// Growth of an owning array joins the native track early in the
		// active implicit Arena context; other sites keep their boundary.
		earlier := preserved
		preserved = func(fact sema.AllocationContextFact) bool {
			return analyzer.IsDynamicArrayAppendGrowth(fact) || earlier != nil && earlier(fact)
		}
	}
	if options.NativeOwnedArena && options.MaxPackage < arenaLoweringPackage {
		// An owned Arena's creation joins the native track early, and so
		// does a planned New: Semantic IR lowers it or stops it at a named
		// boundary. Alloc keeps this readiness boundary (MD-167). Its other
		// operations carry no allocation context.
		earlier := preserved
		preserved = func(fact sema.AllocationContextFact) bool {
			return analyzer.IsLowerableArenaCreation(fact) || analyzer.IsLowerableArenaNew(fact) || earlier != nil && earlier(fact)
		}
	}
	if options.MaxPackage >= arenaLoweringPackage {
		// P19-20: a completely planned Arena New/Alloc carries its domain,
		// epoch, layout, default and capacity on arena.new/arena.alloc.
		preserved = func(fact sema.AllocationContextFact) bool {
			return analyzer.IsDynamicArrayAppendGrowth(fact) || analyzer.IsLowerableArenaAllocation(fact) || analyzer.IsLowerableArenaCreation(fact) || analyzer.IsLowerableStringMaterialization(fact) ||
				fact.Kind == sema.ArenaEffectClosureEnvironment
		}
	}
	if options.Demanded == nil {
		if err := analyzer.ValidateAllocationLoweringReadinessPreserving(program, identity, preserved); err != nil {
			return nil, err
		}
	}
	if err := validateOwnershipLoweringCapabilities(program, analyzer, identity, options.MaxPackage); err != nil {
		return nil, err
	}
	if free, ok := firstCustomFreeDeclaration(program); ok && options.MaxPackage < ownershipLoweringPackage {
		// rules/memory/destruction.md §§15.5, 30–31: custom free must run
		// exactly once before field destruction. Semantic IR has no
		// destruction plan yet, so it must not silently drop the destructor.
		return nil, &UnsupportedFeatureError{Feature: "custom free lifecycle destruction", Package: options.MaxPackage, Location: location(free.Token)}
	}
	module := &Module{Version: Version, Identity: identity, Types: NewTypeTable(), SourceFiles: uniqueSorted(options.SourceFiles), PointerWidthBits: analyzer.ScalarPlanWidthBits(), BoundedMemory: analyzer.BoundedMemoryFacts(), Ownership: analyzer.OwnershipBookkeepingFacts()}
	b := &builder{specializations: specializationState{limit: limit}, module: module, analyzer: analyzer, maxPackage: options.MaxPackage, definedEnums: map[TypeID]bool{}, definedUnions: map[TypeID]bool{}, definedStructs: map[TypeID]bool{}, demanded: options.Demanded, nativeStrings: options.NativeStringMaterialization && analyzer.AllocationCapabilities().HasActiveArenaContext(), nativeDefer: options.NativeDefer, exported: options.Exported, nativeOwnedArena: options.NativeOwnedArena && programMentionsArena(program), nativeDynamicArrays: nativeDynamicArrays}
	if b.nativeOwnedArena {
		b.nativeArenaReferents = nativeArenaNewReferents(program, analyzer)
	}
	if err := b.prepareSliceLowering(program); err != nil {
		return nil, err
	}
	b.statics.moduleLets = map[*ast.LetStatement]string{}
	var moduleLets []*ast.LetStatement
	declaringModule := ""
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			declaringModule = declaration.Path
		} else if let, ok := statement.(*ast.LetStatement); ok && let.Name != nil {
			// Every module's module-level bindings are statics; an imported
			// module's one is registered on first use (static.md § 166).
			b.statics.moduleLets[let] = declaringModule
			if declaringModule == identity {
				moduleLets = append(moduleLets, let)
			}
		} else if impl, ok := statement.(*ast.ImplStatement); ok {
			// A `static let` of an impl has module storage under its
			// owner's name and is registered on first use (static.md § 6).
			for _, member := range impl.Members {
				if let, ok := member.(*ast.LetStatement); ok && let.Static && let.Name != nil {
					b.statics.moduleLets[let] = declaringModule
				}
			}
		}
	}
	// Hardware register bindings are register.hw.bind roots, not statics
	// (MD-077 § 12(2)).
	if err := b.buildHardwareBindings(moduleLets); err != nil {
		return nil, err
	}
	// Module-level bindings have static storage duration (static.md § 3);
	// they are declared in source order with their compile-time initializers.
	for _, let := range moduleLets {
		if static, ok := analyzer.ResolvedStaticOf(let.Name); ok {
			if _, err := b.registerStatic(static, ""); err != nil {
				return nil, err
			}
		}
	}
	currentModule := ""
	b.importedDeclarations, b.importedBuilt, b.importedAccessors = map[lexer.Token]*ast.FunctionDeclaration{}, map[FunctionID]bool{}, map[string]*ast.FunctionDeclaration{}
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			currentModule = declaration.Path
			continue
		}
		if currentModule != identity {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn != nil && fn.Name != nil {
				b.importedDeclarations[fn.Name.Token] = fn
				// Another module's generic function specializes here, in
				// the demanding module (monomorphization.md §§ 4, 9).
				if resolved, ok := analyzer.ResolvedFunctionForDeclaration(fn); ok && (len(resolved.GenericParameters) != 0 || resolved.GenericTypePack != "") {
					b.registerGenericTemplate(fn, resolved)
				}
			}
			// Static and instance methods of another module's types.
			if impl, ok := statement.(*ast.ImplStatement); ok && impl != nil {
				for _, member := range impl.Members {
					if fn, ok := member.(*ast.FunctionDeclaration); ok && fn != nil && fn.Name != nil {
						b.importedDeclarations[fn.Name.Token] = fn
						// Methods of a generic owner and method-owned
						// generics are templates the demanding module
						// specializes.
						if impl.Target != nil {
							if resolved, ok := analyzer.ResolvedMethodForDeclaration(impl.Target.Name, fn); ok && (len(impl.Target.TypeArgs) != 0 || len(resolved.GenericParameters) != 0) {
								b.registerGenericTemplate(fn, resolved)
							}
						}
					}
					if free, ok := member.(*ast.FreeDeclaration); ok && impl.Target != nil && b.maxPackage >= ownershipLoweringPackage {
						if _, err := b.registerCustomFree(impl, free); err != nil {
							return nil, err
						}
					}
					if initializer, ok := member.(*ast.InitDeclaration); ok && impl.Target != nil {
						b.registerInitializer(impl.Target.Name, initializer, true)
					}
					if property, ok := member.(*ast.PropertyDeclaration); ok && impl.Target != nil {
						if len(impl.Target.TypeArgs) == 0 {
							b.registerImportedAccessors(impl.Target.Name, property)
						} else {
							b.registerPropertyAccessors(impl.Target.Name, property)
						}
					}
				}
			}
		}
	}
	currentModule = ""
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			currentModule = declaration.Path
		} else if impl, ok := statement.(*ast.ImplStatement); ok && currentModule == identity {
			b.registerImplAccessors(impl)
		}
	}
	currentModule = ""
	b.deferOwn = b.demanded != nil
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			currentModule = declaration.Path
			continue
		}
		if currentModule != identity {
			continue
		}
		if impl, ok := statement.(*ast.ImplStatement); ok {
			if err := b.buildStaticMethods(impl); err != nil {
				return nil, err
			}
			continue
		}
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok {
			continue
		}
		if err := b.buildFunction(fn); err != nil {
			return nil, err
		}
	}
	b.deferOwn = false
	if err := b.buildReachedDeferred(); err != nil {
		return nil, err
	}
	if options.Demanded != nil {
		// The demanded unit is gated on exactly the functions it built.
		built := append([]*ast.FunctionDeclaration{}, b.builtDecls...)
		if err := analyzer.ValidateAllocationLoweringReadinessOf(program, identity, preserved, built); err != nil {
			return nil, err
		}
	}
	if options.Tests {
		if err := b.buildTestEntries(program, options.TestSelection, options.TestIDBase); err != nil {
			return nil, err
		}
	}
	if options.Exported {
		b.demandOwnAccessors()
	}
	// A specialization or accessor body may reach a function the demand left
	// deferred, and that function may demand another specialization.
	if err := b.buildPendingFunctions(); err != nil {
		return nil, err
	}
	if options.StaticInstances == nil {
		options.StaticInstances = &StaticInstances{}
	}
	options.StaticInstances.add(b.statics.instances)
	if options.StaticTeardown {
		if err := b.buildStaticTeardown(options.StaticInstances.list); err != nil {
			return nil, err
		}
	}
	if err := b.buildInterfaceAdapters(); err != nil {
		return nil, err
	}
	if err := b.buildInterfaceTexts(); err != nil {
		return nil, err
	}
	if err := b.buildCallableAdapters(); err != nil {
		return nil, err
	}
	if err := b.completeDestructionPlans(); err != nil {
		return nil, err
	}
	if err := b.bindCustomFrees(); err != nil {
		return nil, err
	}
	if err := b.separateStaticInstances(); err != nil {
		return nil, err
	}
	if err := b.provideTeardownContext(); err != nil {
		return nil, err
	}
	if err := b.lowerBitfields(); err != nil {
		return nil, err
	}
	DeriveStringFacts(module)
	b.attachLayoutRefs()
	if err := b.placeCaptures(); err != nil {
		return nil, err
	}
	if err := b.attachCallABIs(); err != nil {
		return nil, err
	}
	if err := b.checkReturnedHolders(); err != nil {
		return nil, err
	}
	return module, nil
}

// buildPendingFunctions builds every demanded specialization and accessor, and
// the deferred functions their bodies reach.
// Rules: rules/compiler/monomorphization.md — § 9.3; rules/compiler/linking.md — §§ 13, 35.
func (b *builder) buildPendingFunctions() error {
	for {
		if err := b.buildReachedDeferred(); err != nil {
			return err
		}
		if len(b.specializations.pending) == 0 {
			return nil
		}
		if err := b.buildSpecializations(); err != nil {
			return err
		}
	}
}

func firstCustomFreeDeclaration(program *ast.Program) (*ast.FreeDeclaration, bool) {
	for _, statement := range program.Statements {
		impl, ok := statement.(*ast.ImplStatement)
		if !ok || impl == nil {
			continue
		}
		for _, member := range impl.Members {
			if free, ok := member.(*ast.FreeDeclaration); ok && free != nil {
				return free, true
			}
		}
	}
	return nil, false
}

type builder struct {
	// interfaceAdapters lists the methods whose table entries are adapters.
	interfaceAdapters []FunctionID
	// interfaceTexts lists the types whose text a table entry gives.
	interfaceTexts []interfaceText
	// callableAdapters lists the functions whose address a value holds.
	callableAdapters []callableAdapter
	// lambdaBodies holds what a lambda body takes from where it is written.
	lambdaBodies map[FunctionID]lambdaSurroundings
	// frameClosures lists the adapters of closures that stay in the frame
	// that makes them.
	frameClosures map[FunctionID]bool
	// demanded, deferOwn and deferred implement BuildOptions.Demanded: own
	// functions not demanded yet wait in deferred until a built body calls
	// them.
	demanded func(FunctionID) bool
	// nativeStrings is BuildOptions.NativeStringMaterialization.
	nativeStrings bool
	// nativeDefer is BuildOptions.NativeDefer.
	nativeDefer bool
	// nativeOwnedArena is BuildOptions.NativeOwnedArena.
	nativeOwnedArena bool
	// exported is BuildOptions.Exported: other modules link against this one.
	exported bool
	// nativeDynamicArrays is the early owning dynamic-array admission of
	// BuildOptions.NativeDynamicArrays in this module.
	nativeDynamicArrays bool
	// nativeArenaReferents names the element types of the native
	// Arena.New[T] references (nativeArenaNewReferents).
	nativeArenaReferents map[string]bool
	deferOwn             bool
	deferred             map[FunctionID]deferredFunction
	// builtDecls are the declarations whose functions this build defined.
	builtDecls []*ast.FunctionDeclaration
	// allocationKnowledge caches Sema allocation knowledge by declaration.
	allocationKnowledge map[string]string
	// semaTypes maps each interned type to the resolved type it came from.
	semaTypes map[TypeID]sema.Type
	// building is the function whose body is being built, the requester of
	// every specialization that the body demands.
	building        FunctionID
	specializations specializationState
	// substitution is the concrete argument map of the specialization being
	// built; nil while building ordinary functions.
	substitution map[string]sema.Type
	// hardwareVariants are the demanded `T.M[hardware]` impl member variants.
	hardwareVariants map[FunctionID]bool
	module           *Module
	analyzer         *sema.Analyzer
	maxPackage       uint8
	definedEnums     map[TypeID]bool
	definedUnions    map[TypeID]bool
	definedStructs   map[TypeID]bool
	statics          staticRegistry
	slicePlans       *sliceLoweringPlans
	// borrowEnds indexes Sema's last-required-use borrow ends (MD-065).
	borrowEnds map[string][]sema.ReferenceLifetimeEnd
	// staticTeardown builds the function that ends the program's statics.
	staticTeardown *functionBuilder
	// customFrees maps a type to its custom `free` (P17).
	customFrees map[string]*customFree
	// importedDeclarations are the function declarations of other modules in
	// the assembled program, by their name token; importedBuilt records the
	// imported callees already declared in this module.
	importedDeclarations map[lexer.Token]*ast.FunctionDeclaration
	importedBuilt        map[FunctionID]bool
	// importedAccessors are the accessor declarations of properties of
	// another module's non-generic types, by accessor template key.
	importedAccessors map[string]*ast.FunctionDeclaration
}
type functionBuilder struct {
	// unsafeScopes retains lexical authorization provenance for physical effects.
	// Rules: rules/memory/unsafe.md §4; rules/compiler/semantic_ir.md §47(3).
	unsafeScopes []Location
	// body is the source body being built, and frameEnvironments its lambdas
	// whose environment stays in this frame (function_captures.go).
	body              *ast.BlockStatement
	frameEnvironments map[*ast.LambdaExpression]bool
	// emptyStorages are union storages that began in the `empty` state.
	emptyStorages map[StorageID]bool
	// initializer is the instance under construction in an init body.
	initializer *initializerBuild
	// inDeferBody marks building a defer region. bodyCleanupPlan is that
	// body's own cleanup plan: a defer body is its own invocation, so its
	// owned locals register and are destroyed inside the region (P17-41).
	inDeferBody     bool
	bodyCleanupPlan *sema.ResolvedCleanupPlan
	// test is set while building a test entry; invocationPlan is its
	// cleanup plan, keyed by test identity instead of a Function.
	test *testInvocation
	// equality captures the operands of an equality expectation's
	// comparison while it is built (testing.md § 18.6).
	equality       *equalityCapture
	invocationPlan *sema.ResolvedCleanupPlan
	// resolved is the Sema function being built; cleanupOrdinal counts its
	// owned-value cleanup registrations (P17).
	resolved       *sema.Function
	cleanupOrdinal uint32
	// cleanupExitsDone are the scope exits whose cleanup was emitted.
	cleanupExitsDone map[cleanupExitKey]bool
	// trackedActions maps an owned local's binding to its cleanup action.
	trackedActions map[sema.BindingID]uint32
	// pathDependent marks a binding reassigned in a nested scope or loop, whose
	// live cleanup incarnation then depends on the path (P17-19).
	pathDependent map[sema.BindingID]bool
	// partialRoots marks owners a stored field moves out of (P17-27).
	partialRoots map[sema.BindingID]bool
	// testedPaths, availability, builtEnds and fallibleTargets carry the
	// run-time state of `is available` (availability_state.go).
	testedPaths     map[sema.BindingID][][]string
	availability    map[sema.BindingID]*availabilityState
	builtEnds       map[sourceKey]bool
	fallibleTargets []ast.Expression
	// addressedBindings are the locals whose own address `.Ptr` takes; an
	// immutable one then lives in storage instead of being an SSA value.
	addressedBindings map[sema.BindingID]bool
	// deferConsumed marks owners a defer body consumes; they live in storage
	// so the body can move them out of a writable capture Place.
	deferConsumed map[sema.BindingID]bool
	// temporaries are owned temporaries of the current full expression and
	// armTemporaries fresh match subjects the selected arm leaves (P17-40).
	temporaries, armTemporaries []pendingTemporary
	// prepared are owned construction operands already evaluated but not yet
	// taken by their construction; an exit before it destroys them (P17-16).
	prepared          []pendingTemporary
	temporaryError    error
	temporaryExit     bool
	armTemporaryDepth int
	scopesCleaned     map[sema.CleanupScopeID]bool
	// deferCaptured marks owned bindings a registered defer reads, and
	// trackedScopes holds the cleanup scope each tracked binding registered in.
	deferCaptured map[sema.BindingID]bool
	trackedScopes map[sema.BindingID]sema.CleanupScopeID
	// loopStorages holds storage declared inside a loop body: one slot that a
	// later iteration reuses for its own binding instance.
	loopStorages map[StorageID]bool
	// deferReadOwners holds the bindings an executed defer reads; an owner of an
	// inner scope among them registers in the function scope (defer.md § 8).
	deferReadOwners map[sema.BindingID]bool
	// matchSubjectPlace is the Place of the observed subject of the match being built,
	// and materializedSubjects fresh subjects held in compiler storage (P17-37).
	matchSubjectPlace    *matchSubjectPlace
	materializedSubjects map[ast.Expression]ownedStorage
	// pendingArgumentCancels are argument moves and their cancels, emitted
	// when their call commits.
	pendingArgumentCancels []Operation
	// packActions are the cleanup actions of the owned positions of a
	// heterogeneous pack that need destruction, by position.
	packActions map[int]uint32
	// packCopies counts the cleanup actions of copied pack loop bodies.
	packCopies uint32
	// callArgument is the reference argument of a call being built;
	// callReferences are those validated for a call not yet emitted.
	callArgument   ast.Expression
	callReferences []callReference
	callBorrows    uint32
	epochEndings   int
	// ownedStorages are the owned mutable locals held in storage (P17).
	ownedStorages map[sema.BindingID]ownedStorage
	// cleanupScopes is the stack of lexical cleanup scopes being built.
	cleanupScopes []sema.CleanupScopeID
	// propagatingTry is the bodyless arithmetic try being built; its
	// propagation return sits at the operator, so propagationReturns maps
	// that location to the try's Sema exit.
	propagatingTry     lexer.Token
	propagationReturns map[sourceKey]sourceKey
	// specialization is the one being built, nil for any other function.
	specialization *specialization
	// variantGuard is the union.is-variant predicate of the match arm being
	// lowered, consumed by a borrowed payload binding (P15-45).
	variantGuard ValueID
	// errorArm is the unwrapped error value and selected variant of the
	// `Err(E.Variant...)` match arm being lowered (MD-008, MD-029).
	errorArm matchErrorArm
	// temporarySource is the fresh argument or receiver whose owned value is
	// being produced for a call-lifetime borrow (MD-076); its own borrow plan
	// does not apply while the value itself is built.
	temporarySource ast.Expression
	owner           *builder
	fn              *Function
	current         *Block
	nextValue       ValueID
	nextBlock       BlockID
	nextStorage     StorageID
	nextMatch       MatchID
	nextLoop        LoopID
	loops           []*activeLoop
	// fallibleWrite is the fallible element replacement whose element Place
	// is being formed (MD-124): its index takes the typed failure edge.
	fallibleWrite *fallibleElementWrite
	// placeTrace collects the Places of a destination path while a write to a
	// part of a constrained value forms it (contracts.md § 17.1).
	placeTrace map[ast.Expression]tracedPlace
	// prebuilt holds values already built for an expression: a lowering
	// that synthesizes an assignment (the decimal Scale setter's store of
	// its rescaled value) supplies its value through it.
	prebuilt map[ast.Expression]builtValue
	// unitConverting marks an expression whose implicit unit conversion
	// plan is being applied, so its source value is built once without it.
	unitConverting map[ast.Expression]bool
	// blockExpressions are the block expressions whose bodies are being
	// lowered, innermost last.
	blockExpressions []*activeBlockExpression
	// testExit marks the return of a test termination, which leaves the
	// invocation from inside block expression bodies (testing.md § 21.1).
	testExit bool
	// fallthroughTargets is the innermost-last stack of next clause bodies
	// of the switches being built; nil marks a final clause.
	fallthroughTargets []*Block
	bindings           map[sema.BindingID]binding
	// failures routes the fallible points of the failure-set try whose
	// protected expression is being built (failure_set_try.go).
	failures *failureRouter
	// references holds the resolved reference facts of every reference SSA
	// value the builder created, so uses validate and derive from the facts
	// of the exact reference they consume (reference_use.go).
	references map[ValueID]*ReferenceMetadata
	// allocationContext is the active allocation context of the function
	// (its hidden input or the entry root's target context), nil when the
	// function requires none (P19 §§ 56-60).
	allocationContext *AllocationContextFacts
	// arenaBorrows retains the backing borrow of each Arena domain created
	// by FromBuffer in this function (P19 § 110).
	arenaBorrows map[sema.InvalidationDomainID]uint32
	// arenaStates is the current owner state version of each Arena domain
	// created in this function; the builder numbers every mutation in build
	// order (sec_mlir_dialect_v15.md § 9).
	arenaStates map[sema.InvalidationDomainID]uint32
	// arenaStateHigh is the highest state version numbered for each domain,
	// so a defer region and the body after it never reuse a version.
	arenaStateHigh map[sema.InvalidationDomainID]uint32
	// arenaDefaults marks the MD-136 default Arenas created in this
	// function (no backing borrow to retain).
	arenaDefaults map[sema.InvalidationDomainID]bool
	// arenaOwned keeps the growth kind and provider plan of each
	// Arena.WithCapacity/Growable owner created in this function.
	arenaOwned map[sema.InvalidationDomainID]ownedArenaCreation
	// arenaDefaultProviders keeps the frozen provider plan of an MD-136
	// default created here for later read-only observations (MD-153).
	arenaDefaultProviders map[sema.InvalidationDomainID]string
	// okReferences holds the facts of the Ok reference inside an Arena
	// New/Alloc Result, keyed by that Result value (P19 § 35).
	okReferences map[ValueID]*ReferenceMetadata
	// unwrappedReferences are the facts a Result unwrap states for its reference.
	unwrappedReferences map[ValueID]*ReferenceMetadata
	// receiver is the implicit `self` reference parameter of the instance
	// method being built (reference_receiver.go); zero otherwise.
	receiver builtValue
	// MD-065 borrow ends (borrow_ends.go): the statement list each reference
	// holder is declared in, bindings awaiting the next list, and where a
	// holder's borrow has been ended.
	statementLists int
	holderHomes    map[sema.BindingID]int
	pendingHomes   []sema.BindingID
	borrowEnds     map[ValueID]borrowEndMark
	// armPayloadBindings are the payload and named-field bindings of the
	// match arm being built.
	armPayloadBindings []sema.BindingID
}
type binding struct {
	value   ValueID
	storage StorageID
	typ     TypeID
	mutable bool
	// capture is the Place parameter a defer body reads this binding through.
	capture ValueID
	// referent is the referent Place parameter a defer body uses a captured
	// reference holder through: the holder was dereferenced once where the
	// defer registered, and its reference facts are retained for the uses.
	referent         ValueID
	referentType     TypeID
	referentMutable  bool
	referentMetadata *ReferenceMetadata
	// holderCapture is the capture Place of a dynamic-epoch reference holder
	// a defer body reads out when it runs; holderMetadata its facts.
	holderCapture  ValueID
	holderMetadata *ReferenceMetadata
	// holderPlace is the capture Place of a slice or reference holder without
	// facts of its own (an Arena allocation unwrapped by try): each use in the defer
	// body reads it out of the Place with Sema's facts for that use.
	holderPlace ValueID
}

// buildFunction preserves resolved signature identities and emits canonical body
// facts; missing representation is diagnosed at the relevant source signature.
// Rules: rules/compiler/semantic_ir.md — signatures and §90 Source locations;
// rules/compiler/compiler_pipeline.md — Sema facts before lowering.
func (b *builder) buildFunction(decl *ast.FunctionDeclaration) error {
	resolved, ok := b.analyzer.ResolvedFunctionForDeclaration(decl)
	if !ok {
		return fmt.Errorf("missing resolved function %s", decl.Name.Value)
	}
	return b.buildResolvedFunction(decl, resolved)
}

// buildResolvedFunction consumes resolved signatures and bodies; heterogeneous
// pack callables require their own verified expansion before executable IR.
// Rules: rules/compiler/semantic_ir.md §§27A,60,75; rules/declarations/functions.md §38A(9).
func (b *builder) buildResolvedFunction(decl *ast.FunctionDeclaration, resolved sema.Function) error {
	if resolved.GenericTypePack != "" || len(resolved.GenericParameters) != 0 {
		// A template has no executable form; each selected call demands one
		// concrete specialization (generic_specialization.go).
		b.registerGenericTemplate(decl, resolved)
		return nil
	}
	if b.deferOwn {
		if id := functionID(resolved, b.module.Types); !b.demanded(id) {
			if b.deferred == nil {
				b.deferred = map[FunctionID]deferredFunction{}
			}
			b.deferred[id] = deferredFunction{decl: decl, resolved: resolved}
			return nil
		}
	}
	return b.buildConcreteFunction(decl, resolved, nil)
}

// buildConcreteFunction builds one function with concrete signature types: an
// ordinary function, or with spec one type-pack specialization.
func (b *builder) buildConcreteFunction(decl *ast.FunctionDeclaration, resolved sema.Function, spec *specialization) error {
	b.builtDecls = append(b.builtDecls, decl)
	returnType, err := b.internSignatureType(resolved.ReturnType)
	if err != nil {
		token := decl.Token
		if decl.ReturnType != nil {
			token = decl.ReturnType.Token
		}
		return locateUnsupportedType(err, token)
	}
	fn := &Function{ID: functionID(resolved, b.module.Types), Name: resolved.Name, LinkName: resolved.LinkName, ReturnType: returnType, Unsafe: decl.Unsafe, Extern: resolved.Extern, ABI: resolved.ABI, CVariadic: resolved.CVariadic, Location: location(decl.Token)}
	if decl.Name != nil {
		fn.MayAllocate = b.allocationKnowledgeOf(callableDeclarationToken(decl, resolved))
	}
	_, fn.NoAlloc = sema.EffectiveGuaranteeOf(decl.Attributes, sema.GuaranteeNoAlloc)
	// A function of another module is declared here, never defined. A foreign
	// declaration has no Sec definition in any module: it is the same foreign
	// symbol wherever it is written (ffi.md § 2; linking.md § 15).
	fn.Imported = spec == nil && resolved.Lambda == "" && resolved.Module != b.module.Identity && !resolved.Extern
	if fn.Extern {
		// Without a link name the declared name is the symbol, unqualified.
		fn.Name = declarationName(resolved.Module, resolved.Name)
	}
	if fn.Imported {
		fn.DefiningModule = resolved.Module
	}
	fn.NoPanic, fn.NoPanicSource = functionNoPanic(decl)
	if resolved.Lambda != "" {
		fn.ID = b.lambdaID(resolved)
	} else if spec != nil {
		fn.ID, fn.TypePack, fn.Specialization = spec.id, spec.facts, spec.generic
		fn.SpecializationOrigin = spec.origin
	}
	requester := b.building
	b.building = fn.ID
	defer func() { b.building = requester }()
	b.module.Functions = append(b.module.Functions, fn)
	fb := &functionBuilder{owner: b, specialization: spec, fn: fn, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1, resolved: &resolved}
	entryContext, err := fb.declareAllocationContext(decl, resolved)
	if err != nil {
		return err
	}
	if resolved.Initializer {
		// An init has no receiver: it builds and returns the instance.
	} else if !resolved.Static && resolved.ImplTarget != "" && spec != nil && spec.hardware {
		if err := fb.addHardwareReceiverParameter(resolved, decl); err != nil {
			return err
		}
	} else if !resolved.Static && resolved.ImplTarget != "" {
		if err := fb.addReceiverParameter(resolved, decl); err != nil {
			return err
		}
		if spec != nil && spec.facts != nil {
			// Sema's fixed count excludes implicit self. Published IR positions
			// index the explicit signature, while body binding below still uses
			// the source count (rules/compiler/semantic_ir.md §§27A,60(3)).
			facts := *spec.facts
			facts.FixedCount++
			fn.TypePack = &facts
		}
	}
	for i, parameter := range resolved.Parameters {
		var referenceFacts *ReferenceMetadata
		if b.maxPackage >= referenceLoweringPackage || b.nativeOwnedArena && arenaReferenceParameter(parameter) {
			position := -1
			if spec != nil && spec.facts != nil && i >= spec.facts.FixedCount {
				position = i - spec.facts.FixedCount
			}
			facts, err := fb.p15ReferenceParameter(parameter, position)
			if err != nil {
				return err
			}
			referenceFacts = facts
		}
		typeID, ownership, err := b.parameterType(parameter)
		if err != nil {
			return err
		}
		value := fb.newValue(typeID, ownership, location(parameter.Token))
		fn.Parameters = append(fn.Parameters, Parameter{Name: parameter.Name, Value: value, Location: location(parameter.Token), Reference: referenceFacts, Consuming: parameter.Consuming})
		if referenceFacts != nil {
			fb.recordReference(value.ID, referenceFacts)
		}
		// An expanded pack position has no source binding of its own: the pack
		// is compile-time metadata, never one value (functions.md § 38A(9)).
		if i < len(decl.Parameters) && decl.Parameters[i].Name != nil && (spec == nil || spec.facts == nil || i < spec.facts.FixedCount) {
			if fact, ok := b.analyzer.ResolvedBindingOf(decl.Parameters[i].Name); ok {
				fb.bindings[fact.ID] = binding{value: value.ID, typ: typeID}
			}
		}
	}
	fb.declareCaptures(b.lambdaBodies[fn.ID].captures)
	fb.unsafeScopes = b.lambdaBodies[fn.ID].unsafe
	if b.maxPackage >= referenceLoweringPackage && (resolved.ReturnType.Kind == sema.ReferenceType || resolved.ReturnType.Kind == sema.StringViewType && b.maxPackage >= sliceLoweringPackage) && !resolved.Extern {
		origins, err := fb.returnOrigins(resolved, decl)
		if err != nil {
			return err
		}
		fn.ReturnOrigins = origins
	}
	dynamic, mixed := sema.ReturnedArenaReference(resolved)
	if mixed {
		return fb.unsupported("a function that returns both an Arena reference and an ordinary one", decl.Token)
	}
	fn.ReturnsArenaReference = dynamic
	if resolved.Extern || fn.Imported {
		return nil
	}
	// P19 §130: creation-domain demand belongs to the defining body.
	if b.maxPackage >= arenaLoweringPackage {
		fn.ArenaDemand = arenaDemandFactsOf(b.analyzer.ArenaDemandSummariesOf(decl.Body))
	}
	entry := fb.newBlock()
	fn.Entry = entry.ID
	fb.current = entry
	if entryContext != "" {
		fb.produceTargetAllocationContext(entryContext, location(decl.Name.Token))
	}
	if decl.MLIRBody != nil {
		return b.unsupportedMLIRBody(decl)
	}
	if decl.Body == nil {
		return fmt.Errorf("non-extern function %s has no body", fn.ID)
	}
	fb.body = decl.Body
	fb.bindCapturedState(b.lambdaBodies[fn.ID].captures)
	fb.markPathDependentBindings(decl.Body)
	fb.markPartialRoots(decl.Body)
	if err := fb.markTestedOwners(decl.Body); err != nil {
		return err
	}
	fb.markDeferReadOwners(decl.Body)
	fb.markDeferConsumedOwners(decl.Body)
	fb.addressedBindings = fb.findAddressedBindings(decl.Body)
	fb.storeChangedParameters(decl)
	if err := fb.trackOwnedParameters(decl); err != nil {
		return err
	}
	if err := fb.trackOwnedPackPositions(); err != nil {
		return err
	}
	for _, parameter := range decl.Parameters {
		if err := fb.declareAvailability(parameter.Name); err != nil {
			return err
		}
	}
	if resolved.Initializer {
		if err := fb.enterInitializer(decl); err != nil {
			return err
		}
	}
	if err := fb.buildStatements(decl.Body.Statements); err != nil {
		return err
	}
	if fb.current != nil && resolved.Initializer {
		value, err := fb.completeInitializer(decl.Token)
		if err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{value.id}, Location: location(decl.Token)})
		fb.current = nil
	}
	if fb.current != nil && resolved.ReturnType.Kind == sema.VoidType {
		fb.emit(Operation{Kind: OpReturn, Location: location(decl.Token)})
		fb.current = nil
	}
	if err := fb.completeFallibleSetter(decl, resolved); err != nil {
		return err
	}
	if err := fb.checkAvailabilityEnds(); err != nil {
		return err
	}
	if err := fb.normalizeSliceBorrowEnds(); err != nil {
		return err
	}
	if err := fb.runFunctionCleanup(decl); err != nil {
		return err
	}
	// Package 14 sections 88-89 and 103 permit fixed-array type identity but
	// defer owned parameter cleanup for arrays whose elements are not trivially
	// destructible. Reject after the body so a more specific unsupported array
	// operation encountered there remains the primary boundary diagnostic.
	if b.maxPackage >= 14 && !b.lowersOwnership() && !resolved.Extern {
		for _, parameter := range resolved.Parameters {
			if _, fixed := sema.FixedArrayLength(parameter.Type); fixed && !sema.TriviallyDestructible(parameter.Type) {
				return fb.unsupported("non-trivial fixed-array parameter destruction", decl.Token)
			}
		}
	}
	return nil
}

// internType maps resolved source identities into the represented Semantic IR
// families, rejecting erasure of unsupported quantities and nominal wrappers.
// Rules: rules/types/types.md — Type identity; rules/compiler/semantic_ir.md — §20;
// rules/mlir/packages/sec-mlir-dialect_package11.md — §26 Result relationship.
// internType interns a resolved type and remembers its Sema type, so the
// destruction plan of every owned type a module uses can be imported.
func (b *builder) internType(t sema.Type) (TypeID, error) {
	id, err := b.internTypeOnce(t)
	if err == nil && id != 0 {
		if b.semaTypes == nil {
			b.semaTypes = map[TypeID]sema.Type{}
		}
		if _, seen := b.semaTypes[id]; !seen {
			b.semaTypes[id] = t
		}
	}
	return id, err
}

func (b *builder) internTypeOnce(t sema.Type) (TypeID, error) {
	if t.Name == "Arena" && t.Kind == sema.StructType && !t.Named {
		return b.internArenaType(t)
	}
	// MD-126 / semantic_ir.md 17(9-10): views are not owned strings or rune arrays.
	if t.Kind == sema.StringViewType {
		if b.maxPackage < sliceLoweringPackage {
			return 0, &UnsupportedFeatureError{Feature: "StringView borrowed UTF-8 text (native lowering is P23)", Package: b.maxPackage}
		}
		return b.module.Types.stringViewType(), nil
	}
	// A specialization interns its typed template under the concrete
	// substitution (monomorphization.md §§ 8.3, 13.3).
	if len(b.substitution) != 0 {
		t = b.substituteTemplateType(t, b.substitution)
	}
	// Units cannot become ordinary scalars before their resolved quantity facts
	// and operations have a representation (Semantic IR §20, units correction).
	if isQuantitySemaType(t) {
		if t.Named || t.Declared {
			return b.internNamedScalar(t)
		}
		return b.internQuantityType(t)
	}
	if t.Kind == sema.StructType {
		if list, dynamic := sema.ResolveDynamicArrayPlan(t); dynamic {
			// A dynamic list has the representation of an owning `T[]`
			// (collections.md §§ 13.1–13.3).
			return b.internGrowableType(t, list.ElementType)
		}
	}
	if t.Kind == sema.ArrayType {
		if b.maxPackage < 14 {
			return 0, &UnsupportedFeatureError{Feature: "array type " + t.Name, Package: b.maxPackage}
		}
		return b.internArrayType(t)
	}
	if b.maxPackage >= sliceLoweringPackage && sourceSliceType(t) {
		// P16-48: a slice is an ordinary bounded-reference value type that
		// aggregates may contain (package16 §§ 117, 140). Expressions that
		// produce or consume slices are still admitted one by one in
		// p16SliceExpression.
		typeID, _, err := b.internSourceSliceType(t)
		return typeID, err
	}
	if t.Kind == sema.ReferenceType {
		return b.internReferenceType(t)
	}
	if t.Kind == sema.RegisterType {
		return b.internRegisterType(t)
	}
	if t.Kind == sema.HardwareInstanceType {
		return 0, &UnsupportedFeatureError{Feature: "hardware register instance " + t.Name + " (register.hw.bind, MD-077 § 18(3)-(4))", Package: b.maxPackage}
	}
	if t.Kind == sema.InterfaceType && b.maxPackage >= sliceLoweringPackage {
		return b.internInterfaceType(t), nil
	}
	if t.Kind == sema.FunctionType && b.maxPackage >= arenaLoweringPackage {
		return b.internCallable(t)
	}
	if t.Kind == sema.ForeignFunctionType {
		return b.internCFunctionPointer(t)
	}
	if t.Kind == sema.RawPtrType {
		return b.internRawPointerType(t)
	}
	if t.Kind == sema.ResultType && len(t.TypeArgs) == 2 {
		if t.Name != "Result" && (t.Named || t.Declared) {
			return 0, &UnsupportedFeatureError{Feature: "nominal Result wrapper " + t.Name, Package: b.maxPackage}
		}
		success, err := b.internType(t.TypeArgs[0])
		if err != nil {
			return 0, err
		}
		failure, err := b.internType(t.TypeArgs[1])
		if err != nil {
			return 0, err
		}
		return b.module.Types.Intern(Type{Kind: TypeResult, Name: "Result", Success: success, Error: failure}), nil
	}
	if t.Kind == sema.EnumType && b.maxPackage < 11 && t.Name == "ArithmeticError" && t.Intrinsic {
		return b.module.Types.Intern(Type{Kind: TypeCoreError, Name: "ArithmeticError", Identity: "core::ArithmeticError"}), nil
	}
	if t.Kind == sema.EnumType {
		if b.maxPackage < 11 {
			return 0, &UnsupportedFeatureError{Feature: "type " + t.Name, Package: b.maxPackage}
		}
		if constrainedEnum(t) {
			return b.internNamedScalar(t)
		}
		return b.internEnumType(t)
	}
	if t.Kind == sema.UnionType {
		if b.maxPackage < 11 {
			return 0, &UnsupportedFeatureError{Feature: "union type " + t.Name, Package: b.maxPackage}
		}
		return b.internUnionType(t)
	}
	// atomics.md §§ 4, 7: the compiler-owned Atomic[T] object type.
	if element, atomic := sema.AtomicElementType(t); atomic {
		id, err := b.internType(element)
		if err != nil {
			return 0, err
		}
		return b.module.Types.Intern(Type{Kind: TypeAtomic, Name: "Atomic", Identity: "core::Atomic", Element: id}), nil
	}
	// MD-143: core.BuildInfo is an ordinary nominal struct whose value
	// BuildInfo.Current() materializes (compiler_known_members.md § 113B(2)).
	if t.Kind == sema.StructType && (!t.Intrinsic || sema.IsCoreBuildInfoType(t) || sema.IsCoreTemporalType(t) && len(t.Fields) != 0) {
		if b.maxPackage < 13 {
			return 0, &UnsupportedFeatureError{Feature: "struct type " + t.Name, Package: b.maxPackage}
		}
		return b.internStructType(t)
	}
	if t.Kind == sema.ErrorRootType {
		return b.internOpenError()
	}
	kind, signed, width, target, ok := builtinType(t)
	if !ok {
		return 0, &UnsupportedFeatureError{Feature: "type " + t.Name, Package: b.maxPackage}
	}
	// MD-014 / P20 §6: platform float comes from the selected plan,
	// not the legacy builtin type's binary64 placeholder.
	if kind == TypeFloat && target {
		width = b.module.PointerWidthBits
	}
	base := Type{Kind: kind, Name: t.Name, Signed: signed, BitWidth: width, TargetSize: target}
	// The compiler-known opaque UnitDimension has no source base (MD-062 § 7(1)).
	if (t.Named || t.Declared) && kind != TypeUnitDimension {
		return b.internNamedScalar(t)
	}
	return b.module.Types.Intern(base), nil
}

// internGrowableType interns an owning `T[]` or a dynamic `list[T]`, a
// Package 18 type of its own (§ 52).
// Rules: rules/collections/collections.md — §§ 3, 13.1–13.3;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 4, 5, 52.
func (b *builder) internGrowableType(t, element sema.Type) (TypeID, error) {
	if !b.lowersDynamicArrays() {
		return 0, &UnsupportedFeatureError{Feature: "dynamic array type " + t.Name, Package: b.maxPackage}
	}
	if b.maxPackage < dynamicArrayLoweringPackage && !b.nativeDynamicArrayElement(element) {
		return 0, &UnsupportedFeatureError{Feature: "native dynamic array " + t.Name + " whose element needs destruction or is a reference", Package: b.maxPackage}
	}
	id, err := b.internType(element)
	if err != nil {
		return 0, err
	}
	return b.module.Types.InternDynamicArray(id)
}

// internArrayType implements SEC-MLIR Package 14 sections 9-13 and 27-28 for
// the Semantic IR type layer only. Array construction, indexing and storage
// operations remain separate Package 14 work items.
func (b *builder) internArrayType(t sema.Type) (TypeID, error) {
	if t.Named || t.Declared {
		return b.internNamedScalar(t)
	}
	if t.Element == nil {
		return 0, &UnsupportedFeatureError{Feature: "array type with missing element", Package: b.maxPackage}
	}
	length, fixed := sema.FixedArrayLength(t)
	if !fixed {
		return b.internGrowableType(t, *t.Element)
	}
	element, err := b.internType(*t.Element)
	if err != nil {
		return 0, err
	}
	return b.module.Types.Intern(Type{
		Kind:    TypeArray,
		Name:    t.Name,
		Element: element,
		Length:  length.String(),
	}), nil
}

// internStructType implements rules/mlir/semantic-ir/
// sec_semantic_ir_struct_v1.md sections 2-6 while retaining the later
// P14-P18-compatible concrete field types and P17 ownership metadata.
func (b *builder) internStructType(t sema.Type) (TypeID, error) {
	if path := unresolvedConcreteStorage(t, t.Name); path != "" {
		return 0, &UnsupportedFeatureError{Feature: "unresolved storage in " + path, Package: b.maxPackage}
	}
	if len(t.GenericParameters) != 0 {
		return 0, &UnsupportedFeatureError{Feature: "unresolved generic struct " + t.Name, Package: b.maxPackage}
	}
	// Sema names a struct-like union binding as Union.Variant. Sections 18 and
	// 66 of rules/mlir/packages/sec-mlir-dialect_package13.md require that view
	// to reuse the union-index-derived synthetic identity from internUnionType.
	for _, definition := range b.module.Structs {
		if definition.SyntheticOrigin != StructSyntheticUnionPayload || definition.Name != t.Name || len(definition.Fields) != len(t.Fields) {
			continue
		}
		matches := true
		for index, field := range t.Fields {
			if definition.Fields[index].Name != field.Name {
				matches = false
				break
			}
			fieldType, err := b.internType(field.Type)
			if err != nil {
				return 0, err
			}
			if definition.Fields[index].Type != fieldType {
				matches = false
				break
			}
		}
		if matches {
			return definition.TypeID, nil
		}
	}
	module, identity := b.semanticIdentity(t)
	args := make([]TypeID, 0, len(t.TypeArgs))
	for _, arg := range t.TypeArgs {
		id, err := b.internType(arg)
		if err != nil {
			return 0, err
		}
		args = append(args, id)
	}
	typeID := b.module.Types.Intern(Type{Kind: TypeStruct, Name: t.Name, Module: module, Identity: identity, TypeArgs: args})
	if b.definedStructs[typeID] {
		return typeID, nil
	}
	b.definedStructs[typeID] = true
	definition := StructDefinition{TypeID: typeID, SymbolID: SymbolID(identity), Name: t.Name, TypeArguments: args,
		CopyClassification: string(sema.CopyClassificationOf(t)), TriviallyDestructible: sema.TriviallyDestructible(t), Defaultable: sema.IsDefaultable(t), ExplicitDefault: t.ExplicitDefault != nil,
		ForeignABI: t.ForeignABI, Incomplete: t.ForeignIncomplete, Overlapping: t.ForeignUnion}
	// MD-019 modifiers change placement: the struct is marked so every
	// physical consumer takes the resolver's explicit layout record and none
	// falls back to natural placement (MD-019 correction § 11(2); layout.md
	// § 47.5; struct.md § 15A).
	if modifiers, ok := b.analyzer.StructLayoutModifiersOf(t); ok && explicitStructLayout(modifiers) {
		definition.ExplicitLayout = true
	}
	// The C ABI places bitfields; no natural placement describes them.
	for _, field := range t.Fields {
		definition.ExplicitLayout = definition.ExplicitLayout || field.IsBitfield()
	}
	definition.ExplicitLayout = definition.ExplicitLayout || len(t.UnnamedBitfields) != 0
	if token, ok := b.analyzer.ResolvedTypeDeclarationLocation(t); ok {
		definition.Location = location(token)
	}
	for index, field := range t.Fields {
		fieldType, err := b.internType(field.Type)
		if err != nil {
			return 0, err
		}
		resolved := StructFieldDefinition{ID: StructFieldID(index), Name: field.Name, Type: fieldType, Location: location(field.Token), Flexible: field.ForeignFlexible}
		for _, tag := range field.Tags {
			resolved.Tags = append(resolved.Tags, StructTag{Key: tag.Key, Value: tag.Value})
		}
		definition.Fields = append(definition.Fields, resolved)
	}
	b.module.Structs = append(b.module.Structs, definition)
	return typeID, nil
}

func (b *builder) internEnumType(t sema.Type) (TypeID, error) {
	module, identity := b.semanticIdentity(t)
	underlyingSema, ok := b.lookupEnumUnderlying(t)
	if !ok {
		return 0, &UnsupportedFeatureError{Feature: "enum underlying type " + t.Underlying, Package: b.maxPackage}
	}
	underlying, err := b.internType(underlyingSema)
	if err != nil {
		return 0, err
	}
	typeID := b.module.Types.Intern(Type{Kind: TypeEnum, Name: t.Name, Module: module, Identity: identity, Underlying: underlying, BitWidth: uint16(t.BitWidth)})
	if b.definedEnums[typeID] {
		return typeID, nil
	}
	b.definedEnums[typeID] = true
	representation := EnumRepresentationInteger
	if t.BitWidth > 0 {
		representation = EnumRepresentationBitBacked
	} else if underlyingSema.Kind == sema.StringType {
		representation = EnumRepresentationString
	}
	definition := EnumDefinition{TypeID: typeID, SymbolID: SymbolID(identity), Name: t.Name, Underlying: underlying, RepresentationKind: representation, BitWidth: uint16(t.BitWidth), ForeignABI: t.ForeignABI}
	if token, ok := b.analyzer.ResolvedTypeDeclarationLocation(t); ok {
		definition.Location = location(token)
	}
	for ordinal, name := range t.EnumValues {
		value, ok := t.EnumConsts[name]
		if representation == EnumRepresentationString && ok && value.StringValue != nil {
			text := *value.StringValue
			definition.Cases = append(definition.Cases, EnumCase{ID: EnumCaseID(ordinal), Name: name, Text: &text, Location: location(value.Token)})
			continue
		}
		if !ok || value.Value == nil {
			return 0, fmt.Errorf("enum %s case %s has no resolved value", identity, name)
		}
		definition.Cases = append(definition.Cases, EnumCase{ID: EnumCaseID(ordinal), Name: name, Value: new(big.Int).Set(value.Value), Location: location(value.Token)})
	}
	b.module.Enums = append(b.module.Enums, definition)
	return typeID, nil
}

func (b *builder) lookupEnumUnderlying(t sema.Type) (sema.Type, bool) {
	if t.BitWidth > 0 {
		return sema.Type{Name: t.Underlying, Kind: sema.UintType, BitWidth: t.BitWidth}, true
	}
	typ, ok := b.analyzer.Types()[t.Underlying]
	if ok {
		return typ, true
	}
	return sema.Type{}, false
}

func (b *builder) internUnionType(t sema.Type) (TypeID, error) {
	if path := unresolvedConcreteStorage(t, t.Name); path != "" {
		return 0, &UnsupportedFeatureError{Feature: "unresolved storage in " + path, Package: b.maxPackage}
	}
	if len(t.GenericParameters) != 0 {
		return 0, &UnsupportedFeatureError{Feature: "unresolved generic union " + t.Name, Package: b.maxPackage}
	}
	module, identity := b.semanticIdentity(t)
	typeArguments := make([]TypeID, 0, len(t.TypeArgs))
	for _, argument := range t.TypeArgs {
		id, err := b.internType(argument)
		if err != nil {
			return 0, err
		}
		typeArguments = append(typeArguments, id)
	}
	typeID := b.module.Types.Intern(Type{Kind: TypeUnion, Name: t.Name, Module: module, Identity: identity, TypeArgs: typeArguments})
	if b.definedUnions[typeID] {
		return typeID, nil
	}
	b.definedUnions[typeID] = true
	definition := UnionDefinition{
		TypeID: typeID, SymbolID: SymbolID(identity), Name: t.Name,
		TypeArguments: typeArguments, CopyClassification: string(sema.CopyClassificationOf(t)),
		TriviallyDestructible: sema.TriviallyDestructible(t),
	}
	if token, ok := b.analyzer.ResolvedTypeDeclarationLocation(t); ok {
		definition.Location = location(token)
	}
	for index, variant := range t.UnionVariants {
		resolved := UnionVariantDefinition{Index: UnionVariantIndex(index), Name: variant.Name, Location: location(variant.Token)}
		switch {
		case variant.Payload != nil:
			resolved.Kind = UnionVariantSingle
			payload, err := b.internType(*variant.Payload)
			if err != nil {
				return 0, err
			}
			resolved.Payload = payload
		case len(variant.PayloadFields) != 0:
			resolved.Kind = UnionVariantFields
			syntheticIdentity := fmt.Sprintf("%s#%d$payload", identity, index)
			// The view keeps the name Sema gives it, which for a generic
			// owner includes the concrete arguments.
			payloadView := sema.FieldPayloadType(t, variant)
			syntheticType := b.module.Types.Intern(Type{
				Kind: TypeStruct, Name: payloadView.Name,
				Module: module, Identity: syntheticIdentity,
			})
			resolved.SyntheticPayloadStruct = syntheticType
			if b.semaTypes == nil {
				b.semaTypes = map[TypeID]sema.Type{}
			}
			if _, seen := b.semaTypes[syntheticType]; !seen {
				// The payload is placed like the struct it denotes, also when
				// it is reached through a Place of its own.
				b.semaTypes[syntheticType] = payloadView
			}
			syntheticSemaType := sema.Type{Kind: sema.StructType, Fields: variant.PayloadFields}
			syntheticDefinition := StructDefinition{
				TypeID: syntheticType, SymbolID: SymbolID(syntheticIdentity),
				Name:                  payloadView.Name,
				CopyClassification:    string(sema.CopyClassificationOf(syntheticSemaType)),
				TriviallyDestructible: sema.TriviallyDestructible(syntheticSemaType),
				Defaultable:           sema.IsDefaultable(syntheticSemaType),
				SyntheticOrigin:       StructSyntheticUnionPayload, Location: location(variant.Token),
			}
			for fieldIndex, field := range variant.PayloadFields {
				fieldType, err := b.internType(field.Type)
				if err != nil {
					return 0, err
				}
				resolved.PayloadFields = append(resolved.PayloadFields, UnionPayloadField{Name: field.Name, Type: fieldType, Location: location(field.Token)})
				syntheticField := StructFieldDefinition{ID: StructFieldID(fieldIndex), Name: field.Name, Type: fieldType, Location: location(field.Token)}
				for _, tag := range field.Tags {
					syntheticField.Tags = append(syntheticField.Tags, StructTag{Key: tag.Key, Value: tag.Value})
				}
				syntheticDefinition.Fields = append(syntheticDefinition.Fields, syntheticField)
			}
			if !b.definedStructs[syntheticType] {
				b.definedStructs[syntheticType] = true
				b.module.Structs = append(b.module.Structs, syntheticDefinition)
			}
		default:
			resolved.Kind = UnionVariantEmpty
		}
		definition.Variants = append(definition.Variants, resolved)
	}
	b.module.Unions = append(b.module.Unions, definition)
	return typeID, nil
}

func builtinType(t sema.Type) (TypeKind, bool, uint16, bool, bool) {
	name := t.Name
	// A c:: scalar has the width the selected C data model gives it and keeps
	// its own name as identity (ffi.md § 5, abi.md § 19).
	foreign := t.Intrinsic && strings.HasPrefix(name, "c::")
	switch t.Kind {
	case sema.VoidType:
		return TypeVoid, false, 0, false, true
	case sema.NeverType:
		return TypeNever, false, 0, false, true
	case sema.BoolType:
		return TypeBool, false, 1, false, true
	case sema.CharType:
		return TypeChar, false, 8, false, true
	case sema.RuneType:
		return TypeRune, false, 32, false, true
	case sema.StringType:
		return TypeString, false, 0, false, true
	case sema.UnitDimensionType:
		return TypeUnitDimension, false, 0, false, true
	case sema.DecimalType:
		if name == "decimal128" {
			return TypeDecimal128, true, 128, false, true
		}
		return TypeDecimal, true, 0, false, true
	case sema.FloatType:
		w := uint16(0)
		if name == "float32" {
			w = 32
		}
		if name == "float64" {
			w = 64
		}
		// MD-014: plain float carries its platform-resolved width from Sema.
		if name == "float" && (t.FloatBits == 32 || t.FloatBits == 64) {
			w = uint16(t.FloatBits)
		}
		if foreign {
			w = uint16(t.FloatBits)
		}
		return TypeFloat, true, w, name == "float", true
	case sema.IntType:
		if name == "byte" {
			return TypeByte, false, 8, false, true
		}
		w, target := numericWidth(name), name == "int"
		if foreign {
			w = uint16(t.BitWidth)
		}
		return TypeInt, true, w, target, true
	case sema.UintType:
		if name == "uint" {
			return TypeUint, false, 0, true, true
		}
		if name == "byte" {
			return TypeByte, false, 8, false, true
		}
		if t.BitWidth > 0 {
			return TypeUint, false, uint16(t.BitWidth), false, true
		}
		w, target := numericWidth(name), name == "uint"
		return TypeUint, false, w, target, true
	default:
		return "", false, 0, false, false
	}
}
func numericWidth(name string) uint16 {
	switch name {
	case "int8", "uint8":
		return 8
	case "int16", "uint16":
		return 16
	case "int32", "uint32":
		return 32
	case "int64", "uint64":
		return 64
	case "int128", "uint128":
		return 128
	case "int256", "uint256":
		return 256
	}
	return 0
}

func (fb *functionBuilder) buildStatements(statements []ast.Statement) error {
	list := fb.enterStatementList()
	for _, statement := range statements {
		if fb.current == nil {
			return &UnsupportedFeatureError{Feature: "unreachable statement after terminator", Package: fb.owner.maxPackage, Location: statementLocation(statement)}
		}
		fb.endBorrowsBefore(statement, list)
		if err := fb.endFullExpression(); err != nil {
			return err
		}
		switch stmt := statement.(type) {
		case *ast.SelectStatement:
			if err := fb.buildSelectStatement(stmt); err != nil {
				return err
			}
		case *ast.LetStatement:
			if err := fb.buildLet(stmt); err != nil {
				return err
			}
			if err := fb.declareAvailability(stmt.Name); err != nil {
				return err
			}
			if fact, ok := fb.owner.analyzer.ResolvedBindingOf(stmt.Name); ok {
				fb.setHolderHome(fact.ID, list)
			}
		case *ast.LetGroupStatement:
			// A group is its declarations in source order.
			for _, let := range stmt.Lets {
				if err := fb.endFullExpression(); err != nil {
					return err
				}
				if err := fb.buildLet(let); err != nil {
					return err
				}
				if err := fb.declareAvailability(let.Name); err != nil {
					return err
				}
				if fact, ok := fb.owner.analyzer.ResolvedBindingOf(let.Name); ok {
					fb.setHolderHome(fact.ID, list)
				}
			}
		case *ast.AssignmentStatement:
			if err := fb.buildAssignment(stmt); err != nil {
				return err
			}
			fb.noteAvailabilityAssignment(stmt.Target)
		case *ast.DeferStatement:
			if err := fb.buildDefer(stmt); err != nil {
				return err
			}
		case *ast.ReturnStatement:
			if err := fb.buildReturn(stmt); err != nil {
				return err
			}
		case *ast.IfStatement:
			if fb.owner.maxPackage < 3 {
				return fb.unsupported("if control flow", stmt.Token)
			}
			if err := fb.buildIf(stmt); err != nil {
				return err
			}
		case *ast.WhileStatement:
			if fb.owner.maxPackage < 13 {
				return fb.unsupported("while loop", stmt.Token)
			}
			if err := fb.buildWhile(stmt); err != nil {
				return err
			}
		case *ast.SwitchStatement:
			if fb.owner.maxPackage < 13 {
				return fb.unsupported("switch statement", stmt.Token)
			}
			if err := fb.buildSwitch(stmt); err != nil {
				return err
			}
		case *ast.DiscardStatement:
			if err := fb.buildDiscard(stmt); err != nil {
				return err
			}
			fb.noteAvailabilityDiscard(stmt)
		case *ast.FallthroughStatement:
			if err := fb.buildFallthrough(stmt.Token); err != nil {
				return err
			}
		case *ast.ForStatement:
			if fb.owner.maxPackage < 13 {
				return fb.unsupported("for loop", stmt.Token)
			}
			if err := fb.buildFor(stmt); err != nil {
				return err
			}
		case *ast.PanicStatement, *ast.UnreachableStatement, *ast.AssertStatement:
			if fb.owner.maxPackage < 13 {
				return fb.unsupported(fmt.Sprintf("%T", statement), statementToken(statement))
			}
			var err error
			switch stmt := stmt.(type) {
			case *ast.PanicStatement:
				err = fb.buildExplicitPanic(stmt)
			case *ast.UnreachableStatement:
				err = fb.buildCheckedUnreachable(stmt)
			case *ast.AssertStatement:
				err = fb.buildAssertion(stmt)
			}
			if err != nil {
				return err
			}
		case *ast.BreakStatement:
			if err := fb.buildLoopControl(LoopEdgeBreak, stmt.Token); err != nil {
				return err
			}
		case *ast.ContinueStatement:
			if err := fb.buildLoopControl(LoopEdgeContinue, stmt.Token); err != nil {
				return err
			}
		case *ast.MatchStatement:
			if fb.owner.maxPackage < 12 {
				return fb.unsupported("match statement", stmt.Token)
			}
			if err := fb.buildMatchStatement(stmt); err != nil {
				return err
			}
		case *ast.ExpressionStatement:
			// Statement try needs only Result try control flow (P10); a
			// dynamic-array Append keeps its own P18 gate in its operation.
			if try, isTry := stmt.Expression.(*ast.TryExpression); isTry && fb.owner.maxPackage >= 10 {
				// `try values.Append(x)`: a statement try whose success is
				// void yields no value to consume (errorhandling.md § 8). A
				// non-void success value is implicitly discarded like an
				// unused call result: a trivial value is dropped, an owned
				// one destroyed once by its plan (discard.md §§ 5, 7).
				typ, typed := fb.owner.analyzer.TypeOf(try)
				if !typed {
					return fb.unsupported("statement try without a resolved success type", stmt.Token)
				}
				if typ.Kind != sema.VoidType {
					if err := fb.discardExpression(try, DiscardImplicitCallResult, stmt.Token); err != nil {
						return err
					}
					continue
				}
				if _, err := fb.buildExpr(try, 0); err != nil {
					return err
				}
				continue
			}
			call, ok := stmt.Expression.(*ast.CallExpression)
			if !ok {
				return fb.unsupported("expression statement", stmt.Token)
			}
			if operation, testing := fb.owner.analyzer.ResolvedTestingOperationOf(call); testing {
				if err := fb.buildTestingOperation(call, operation); err != nil {
					return err
				}
				continue
			}

			if _, handled, err := fb.buildVolatileCall(call); handled {
				if err != nil {
					return err
				}
				continue
			}
			if _, handled, err := fb.buildRawPointerCall(call); handled {
				if err != nil {
					return err
				}
				continue
			}
			// atomics.md § 26: atomic.Fence lowers from Sema's established
			// order to one atomic.fence operation; it has no call target.
			if order, fence := fb.owner.analyzer.AtomicFenceOrderOf(call); fence {
				evidence, err := fb.atomicEvidence(atomicCallSite(call))
				if err != nil {
					return err
				}
				fb.emit(Operation{Kind: OpAtomicFence, AtomicOrder: order, AtomicEvidence: evidence, Location: location(call.Token)})
				continue
			}
			// P19: Arena Reset (and any other planned Arena operation) as a
			// statement.
			if _, handled, err := fb.buildArenaCall(call); handled {
				if err != nil {
					return err
				}
				continue
			}
			if member, fill := fb.sliceFillCall(call); fill {
				if _, err := fb.buildSliceFill(call, member); err != nil {
					return err
				}
				continue
			}
			if member, id, known := fb.dynamicArrayMutatorCall(call); known {
				if strings.HasSuffix(id, "-REMOVEAT") {
					// discard.md § 10: the unused Option is implicitly
					// consumed at the end of the statement.
					if err := fb.discardExpression(call, DiscardImplicitCallResult, call.Token); err != nil {
						return err
					}
					continue
				}
				if _, err := fb.buildDynamicArrayClear(call, member); err != nil {
					return err
				}
				continue
			}
			// An unused atomic result still performs its operation.
			if _, handled, err := fb.buildAtomicObjectCall(call); handled {
				if err != nil {
					return err
				}
				continue
			}
			resolved, ok := fb.owner.analyzer.ResolvedCallTarget(call)
			if callable, throughValue := fb.functionValueCall(call); throughValue {
				resolved.Function, ok = sema.CallableSignatureOf(callable), true
			}
			if !ok {
				if operation, register := fb.owner.analyzer.ResolvedRegisterOperationOf(call); register {
					// An unused Read() observation stays: it is externally visible.
					if _, err := fb.buildHardwareRegisterOperation(call, operation); err != nil {
						return err
					}
					continue
				}
				if boundary, named := fb.dynamicArrayMemberBoundary(call); named {
					return boundary
				}
				return fb.unsupported("unresolved function call", call.Token)
			}
			if resolved.Function.ReturnType.Kind != sema.VoidType {
				// discard.md § 10: the returned temporary is implicitly
				// consumed at the end of the statement.
				if err := fb.discardExpression(call, DiscardImplicitCallResult, call.Token); err != nil {
					return err
				}
				continue
			}
			if _, err := fb.buildCall(call); err != nil {
				return err
			}
		case *ast.TryAssignmentStatement:
			if err := fb.buildTryAssignment(stmt); err != nil {
				return err
			}
		case *ast.AsmStatement:
			if err := fb.buildInlineAsm(stmt); err != nil {
				return err
			}
		case *ast.UnsafeStatement:
			if stmt.Body == nil {
				return fb.unsupported("empty unsafe block", stmt.Token)
			}
			previous := fb.unsafeScopes
			fb.enterUnsafeScope(stmt.Token, stmt.Body)
			err := fb.buildScope(stmt.Body)
			fb.unsafeScopes = previous
			if err != nil {
				return err
			}
		default:
			return fb.unsupported(fmt.Sprintf("%T", statement), statementToken(statement))
		}
	}
	return fb.endFullExpression()
}

func (fb *functionBuilder) buildLet(stmt *ast.LetStatement) error {
	if stmt.Name != nil {
		// A function-local `static let` is one storage location for every
		// call, initialized once at compile time (static.md § 4); it is a
		// module static, never automatic local storage.
		if _, isStatic, err := fb.staticOfIdentifier(stmt.Name); isStatic {
			return err
		}
	}
	if stmt.Value == nil {
		// `let mut x: U` of a union without a default begins in U's
		// compiler-known empty state (default_values.md § 33(4)–(5)).
		return fb.declareEmptyUnion(stmt)
	}
	// Package 14 sections 44 and 103 defer element move-out until the ownership
	// packages can represent partial array availability and cleanup explicitly.
	if stmt.Ownership == ast.OwnershipMove {
		if index, ok := stmt.Value.(*ast.IndexExpression); ok {
			if plan, resolved := fb.owner.analyzer.ResolvedArrayIndexPlanOf(index); resolved {
				if _, fixed := sema.FixedArrayLength(plan.ArrayType); fixed {
					return fb.unsupported("fixed-array element move-out", index.Token)
				}
			}
		}
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(stmt.Name)
	if !ok {
		return fmt.Errorf("missing resolved binding for %s", stmt.Name.Value)
	}
	var value builtValue
	var err error
	// MD-136: an omitted Arena initialization is the synthesized `Arena {}`
	// with its own default-creation plan, built like the explicit form.
	_, arenaDefault := fb.owner.analyzer.ResolvedArenaOperationPlanOf(stmt.Value)
	// MD-136 T07: a default containing Arena fields is built from the
	// analyzed synthesized literal, whose every Arena {} has its own plan.
	arenaFields := sema.DefaultResolutionHasArena(sema.DefaultValueOf(fact.Type))
	if stmt.SynthesizedDefault && fb.resolvedDefaultSupported(fact.Type) && !arenaDefault && !arenaFields {
		// Preserve the declared scalar identity and width, and compact aggregate
		// defaults, instead of re-inferring the compatibility AST initializer.
		// Rules: default_values.md — Named types, A.5; P13 §26; P14 §§24–26.
		value, err = fb.buildResolvedDefault(fact.Type, sema.DefaultValueOf(fact.Type), location(stmt.Token))
	} else {
		// Integer context shaping must retain the declared carrier at storage
		// boundaries. Other families keep their own prerequisite checks.
		// Rules: rules/types/types.md — "Context shaping"; rules/memory/layout.md — §18.
		// A decimal literal bound to a fixed-scale type T is placed on T's
		// grid as a T constant (MD-049 § 12(3); semantic_ir.md § 128(2)).
		var bindingType TypeID
		// A string or array literal bound to a named string or fixed array
		// keeps the named identity, and a quantity takes the declared unit.
		// A function value takes the authority its declared callable type asks.
		if fact.Type.Kind == sema.FunctionType || fact.Type.Kind == sema.IntType || fact.Type.Kind == sema.UintType || fact.Type.Kind == sema.DecimalType || fact.Type.Kind == sema.ErrorRootType || isQuantitySemaType(fact.Type) ||
			fact.Type.Named && sema.IsStringValueType(fact.Type) || fb.namedArrayLiteral(stmt.Value, fact.Type) || resultLiteral(stmt.Value) {
			bindingType, err = fb.owner.internType(fact.Type)
			if err != nil {
				return err
			}
		}
		if reference, ok := stmt.Value.(*ast.RefExpression); ok && !reference.Mutable && sourceSliceType(fact.Type) {
			if bindingType, _, err = fb.owner.internSourceSliceType(fact.Type); err != nil {
				return err
			}
		}
		value, err = fb.buildExpr(stmt.Value, bindingType)
	}
	if err != nil {
		return err
	}
	// The stored initializer is explicit unless Sema synthesized the
	// declaration default (default_values.md — "Backend lowering", A.5).
	initialization := InitializationExplicit
	if stmt.SynthesizedDefault {
		fb.markDefaultOrigin(value.id, DefaultContextDeclaration, sema.DefaultValueOf(fact.Type).Kind)
		initialization = InitializationDefault
	}
	defer fb.markDeclarationInitialization(value.id, initialization)
	atomic := holdsAtomicObject(fb.owner.module, value.typ)
	if stmt.Mutable || atomic || fb.addressedBindings[fact.ID] && fb.owner.maxPackage >= 3 && rawPointeeAdmitted(fb.owner.module, value.typ) && fb.storageAllowed(value.typ) {
		if fb.owner.maxPackage < 3 {
			return fb.unsupported("mutable local storage", stmt.Token)
		}
		if fb.owner.lowersOwnership() {
			if registration, ok := fb.ownedCleanupInitializationOf(stmt); ok {
				return fb.declareOwnedStorage(stmt, fact.ID, registration, value, fact.Type)
			}
		}
		// A struct that holds a mutable reference or slice only moves, but has
		// nothing to destroy: its storage needs no cleanup registration.
		movesOnly := false
		if definition, ok := fb.owner.structDefinition(value.typ); ok && fb.owner.lowersOwnership() {
			movesOnly = definition.TriviallyDestructible
		}
		if !fb.storageAllowed(value.typ) && !movesOnly && !atomic {
			return fb.unsupported("non-trivial mutable local storage", stmt.Token)
		}
		id := fb.nextStorage
		fb.nextStorage++
		storage := Storage{ID: id, Name: stmt.Name.Value, Type: value.typ, Mutable: stmt.Mutable, Class: StorageLocalAutomatic, Location: location(stmt.Token)}
		fb.fn.Storages = append(fb.fn.Storages, storage)
		fb.bindings[fact.ID] = binding{storage: id, typ: value.typ, mutable: stmt.Mutable}
		fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: location(stmt.Token)})
		fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{value.id}, Location: location(stmt.Token)})
		return nil
	}
	fb.bindings[fact.ID] = binding{value: value.id, typ: value.typ}
	if fb.owner.lowersOwnership() {
		if registration, ok := fb.ownedCleanupInitializationOf(stmt); ok {
			if fb.ownerInStorage(fact.ID) {
				return fb.declareOwnedStorage(stmt, fact.ID, registration, value, fact.Type)
			}
			return fb.trackOwnedLocal(stmt, registration, value, fact.Type)
		}
	}
	return nil
}

func (fb *functionBuilder) buildAssignment(stmt *ast.AssignmentStatement) error {
	if plan, partial := fb.owner.analyzer.ResolvedPartialWriteOf(stmt); partial {
		return fb.buildPartialWrite(stmt, plan, partialWriteChecks{check: &ast.CallExpression{Token: stmt.Token}})
	}
	if _, appended := fb.owner.analyzer.ResolvedStringAppendOf(stmt.Value); appended {
		return fb.buildStringAppend(stmt, nil)
	}
	if handled, err := fb.buildCheckedNamedAssignment(stmt); handled {
		return err
	}
	if handled, err := fb.lowerPropertyAssignment(stmt); handled {
		return err
	}
	if handled, err := fb.assignOwnedStorageTarget(stmt); handled {
		return err
	}
	if handled, err := fb.rebindStoredHolder(stmt); handled {
		return err
	}
	if fb.owner.maxPackage >= sliceLoweringPackage {
		if index, ok := stmt.Target.(*ast.IndexExpression); ok {
			if plan, ok := fb.owner.slicePlans.indexes[index]; ok {
				return fb.lowerSliceIndexWrite(stmt, index, plan)
			}
		}
	}
	if fb.owner.lowersDynamicArrays() {
		if index, ok := stmt.Target.(*ast.IndexExpression); ok {
			if plan, ok := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(index); ok {
				return fb.lowerDynamicArrayIndexWrite(stmt, index, plan)
			}
		}
		if handled, err := fb.assignBelowElement(stmt); handled {
			return err
		}
	}
	if fb.owner.maxPackage < referenceLoweringPackage && fb.nativeArenaNewUse(stmt.Target) {
		if use, ok := fb.owner.referenceUseOf(stmt.Target); ok && use.Kind == sema.ReferenceUseWrite && use.Facts.Checkable() {
			return fb.lowerReferenceWrite(stmt, use)
		}
	}
	if fb.owner.maxPackage >= referenceLoweringPackage {
		if handled, err := fb.lowerReceiverWrite(stmt); handled {
			return err
		}
		if use, ok := fb.owner.referenceUseOf(stmt.Target); ok && use.Kind == sema.ReferenceUseWrite && use.Facts.Checkable() {
			return fb.lowerReferenceWrite(stmt, use)
		}
		if handled, err := fb.writeReferenceValuePlace(stmt); handled {
			return err
		}
		if handled, err := fb.p15ReferenceBoundary(stmt.Target); handled {
			if err == nil {
				// The target lowered as a value, so nothing would be written.
				err = fb.unsupported("assignment to this reference expression", stmt.Token)
			}
			return err
		}
	}
	if fb.owner.maxPackage < 3 {
		return fb.unsupported("assignment", stmt.Token)
	}
	if index, ok := stmt.Target.(*ast.IndexExpression); ok {
		// An element of a local array in owned storage, by `=` or `<-`.
		if handled, err := fb.assignOwnedElement(stmt, index, nil); handled {
			return err
		}
		// An element of a fixed-array field of the method receiver.
		if handled, err := fb.lowerReceiverElementWrite(stmt, index, nil); handled {
			return err
		}
	}
	if member, ok := stmt.Target.(*ast.MemberExpression); ok && stmt.Operator == "<-" {
		// `p.f <- v` on an owner in storage replaces the field in place.
		if handled, err := fb.assignOwnedField(stmt, member); handled {
			return err
		}
	}
	if handled, err := fb.replaceStatic(stmt); handled {
		return err
	}
	if handled, err := fb.assignThroughPlace(stmt, nil); handled {
		return err
	}
	if stmt.Operator != "=" {
		return fb.buildCompoundAssignment(stmt)
	}
	if index, ok := stmt.Target.(*ast.IndexExpression); ok && fb.owner.maxPackage >= 14 {
		if _, simple := fb.pathStep(index.Left).(*ast.Identifier); !simple {
			return fb.buildNestedAggregateAssignment(stmt, nil)
		}
		return fb.buildArrayIndexAssignment(stmt, index, nil)
	}
	if member, ok := stmt.Target.(*ast.MemberExpression); ok && fb.owner.maxPackage >= registerLoweringPackage {
		if _, register := fb.owner.analyzer.ResolvedRegisterFieldOf(member); register {
			return fb.buildRegisterFieldAssignment(stmt, member)
		}
	}
	id, named := fb.staticTargetName(stmt.Target)
	if member, ok := stmt.Target.(*ast.MemberExpression); ok && !named && fb.owner.maxPackage >= 13 {
		if fb.owner.maxPackage >= 14 && fb.aggregatePathContainsIndex(member) {
			return fb.buildNestedAggregateAssignment(stmt, nil)
		}
		return fb.buildStructFieldAssignment(stmt, member)
	}
	if !named {
		return fb.unsupported("non-local assignment", stmt.Token)
	}
	if static, isStatic, err := fb.staticOfIdentifier(id); isStatic {
		if err != nil {
			return err
		}
		value, err := fb.buildExpr(stmt.Value, static.Type)
		if err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpStaticStore, Static: static.ID, Operands: []ValueID{value.id}, Location: location(stmt.Token)})
		return nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(id)
	if !ok {
		return fmt.Errorf("missing resolved assignment binding")
	}
	bind, ok := fb.bindings[fact.ID]
	if ok && bind.capture != 0 && stmt.Operator == "=" {
		// A defer body writes the captured binding through its Place.
		value, err := fb.buildExpr(stmt.Value, bind.typ)
		if err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{bind.capture, value.id}, Location: location(stmt.Token)})
		return nil
	}
	if !ok || bind.storage == 0 {
		return fmt.Errorf("assignment target has no semantic storage")
	}
	value, err := fb.buildExpr(stmt.Value, bind.typ)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpStorageStore, Storage: bind.storage, Operands: []ValueID{value.id}, Location: location(stmt.Token)})
	return nil
}

type aggregateProjectionKind uint8

const (
	aggregateProjectionField aggregateProjectionKind = iota + 1
	aggregateProjectionIndex
)

type aggregateAssignmentProjection struct {
	kind       aggregateProjectionKind
	field      sema.ResolvedStructMemberPlan
	index      sema.ResolvedArrayIndexPlan
	indexExpr  ast.Expression
	parent     builtValue
	array      builtValue
	indexValue builtValue
	checkKind  ArrayIndexCheckKind
	proofKind  ArrayIndexProofKind
	guard      ValueID
}

// aggregatePathContainsIndex reports an element step in a storage path. The
// brackets of `Cache[int].Last` select the instance that owns the static.
// Rules: rules/declarations/static.md — §§ 8, 14.
func (fb *functionBuilder) aggregatePathContainsIndex(expr ast.Expression) bool {
	switch expression := fb.pathStep(expr).(type) {
	case *ast.IndexExpression:
		return true
	case *ast.MemberExpression:
		return fb.aggregatePathContainsIndex(expression.Object)
	default:
		return false
	}
}

// buildNestedAggregateAssignment implements the leaf-to-root rebuild required
// by rules/mlir/packages/sec-mlir-dialect_package14.md section 47. It supports
// stored struct fields and fixed-array indexes rooted in one trivial mutable
// local or static. Each index is evaluated and guarded once before the RHS; reverse
// replacement commits the exact root type through one storage.store.
func (fb *functionBuilder) buildNestedAggregateAssignment(stmt *ast.AssignmentStatement, fallible *fallibleElementWrite) error {
	root, projections, err := fb.resolveAggregateAssignmentPath(stmt.Target)
	if err != nil {
		return err
	}
	if root == nil || len(projections) < 2 {
		return fb.unsupported("non-nested aggregate assignment", statementToken(stmt))
	}
	storage, err := fb.aggregateRootOf(root, "nested assignment")
	if err != nil {
		return err
	}

	current := fb.loadAggregateRoot(storage, location(stmt.Token))
	for index := range projections {
		projection := &projections[index]
		projection.parent = current
		last := index == len(projections)-1
		switch projection.kind {
		case aggregateProjectionField:
			if projection.field.Kind != sema.MemberStoredField || projection.field.Action != sema.StructFieldCopyTrivial {
				return fb.unsupported("non-trivial nested struct field", expressionToken(stmt.Target))
			}
			if !last {
				fieldType, internErr := fb.owner.internType(projection.field.MemberType)
				if internErr != nil {
					return internErr
				}
				current = fb.result(Operation{
					Kind: OpStructExtractField, Operands: []ValueID{current.id},
					StructField:   StructFieldID(projection.field.FieldID),
					StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: location(stmt.Token),
				}, fieldType)
			}
		case aggregateProjectionIndex:
			current = fb.readArrayCarrier(current, expressionToken(projection.indexExpr))
			projection.array = current
			indexType, internErr := fb.owner.internType(projection.index.IndexType)
			if internErr != nil {
				return internErr
			}
			projection.indexValue, internErr = fb.buildExpr(projection.indexExpr, indexType)
			if internErr != nil {
				return internErr
			}
			if projection.index.CheckKind == sema.ArrayIndexRuntimeCheck {
				if (fallible != nil) != (projection.index.FailureMode == sema.ArrayIndexFailureFallible) || fallible == nil && projection.index.FailureMode != sema.ArrayIndexFailureOrdinary {
					return fb.unsupported("nested array index failure mode without its resolved try boundary", expressionToken(projection.indexExpr))
				}
				boolType, boolErr := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
				if boolErr != nil {
					return boolErr
				}
				predicate := fb.result(Operation{
					Kind: OpArrayIndexInBounds, Operands: []ValueID{current.id, projection.indexValue.id},
					ArrayIndexSigned: projection.index.IndexSigned, Location: location(stmt.Token),
				}, boolType)
				success := fb.newBlock()
				failure := fb.newBlock()
				fb.emit(Operation{
					Kind: OpCondBranch, Operands: []ValueID{predicate.id},
					Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: location(stmt.Token),
				})
				fb.current = failure
				if fallible != nil {
					// Every index of the destination path takes the typed
					// failure edge (collections.md § 8.3, MD-124).
					if err := fb.fallibleElementFailure(fallible); err != nil {
						return err
					}
				} else {
					fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: location(stmt.Token)})
				}
				fb.current = success
				projection.checkKind = ArrayIndexRuntimeCheck
				projection.proofKind = ArrayIndexProofGuarded
				projection.guard = predicate.id
			} else {
				proof, proofOK := semanticArrayIndexProof(projection.index.ProofKind)
				if projection.index.CheckKind != sema.ArrayIndexProvenSafe || projection.index.FailureMode != sema.ArrayIndexFailureNone || !proofOK {
					return fmt.Errorf("invalid proven-safe nested array index plan")
				}
				projection.checkKind = ArrayIndexProvenSafe
				projection.proofKind = proof
			}
			if !last {
				if projection.index.Action != sema.ArrayTransferCopyTrivial {
					return fb.unsupported("non-trivial nested array traversal", expressionToken(projection.indexExpr))
				}
				elementType, elementErr := fb.owner.internType(projection.index.ElementType)
				if elementErr != nil {
					return elementErr
				}
				current = fb.result(Operation{
					Kind: OpArrayExtract, Operands: []ValueID{current.id, projection.indexValue.id},
					ArrayCheckKind: projection.checkKind, ArrayProofKind: projection.proofKind, ArrayGuard: projection.guard,
					ArrayActions: []ArrayTransferAction{ArrayActionCopyTrivial}, Location: location(stmt.Token),
				}, elementType)
			}
		default:
			return fmt.Errorf("unknown aggregate assignment projection")
		}
	}

	leaf := projections[len(projections)-1]
	var leafType TypeID
	if leaf.kind == aggregateProjectionField {
		leafType, err = fb.owner.internType(leaf.field.MemberType)
	} else {
		leafType, err = fb.owner.internType(leaf.index.ElementType)
	}
	if err != nil {
		return err
	}
	replacement, err := fb.buildExpr(stmt.Value, leafType)
	if err != nil {
		return err
	}
	for index := len(projections) - 1; index >= 0; index-- {
		projection := projections[index]
		switch projection.kind {
		case aggregateProjectionField:
			replacement = fb.result(Operation{
				Kind: OpStructReplaceField, Operands: []ValueID{projection.parent.id, replacement.id},
				StructField: StructFieldID(projection.field.FieldID), Location: location(stmt.Token),
			}, projection.parent.typ)
		case aggregateProjectionIndex:
			replacement, err = fb.replaceArrayElement(Operation{
				Kind: OpArrayReplace, Operands: []ValueID{projection.array.id, projection.indexValue.id, replacement.id},
				ArrayCheckKind: projection.checkKind, ArrayProofKind: projection.proofKind,
				ArrayGuard: projection.guard, Location: location(stmt.Token),
			}, projection.array.typ, projection.parent.typ, stmt.Token)
			if err != nil {
				return err
			}
		}
	}
	fb.storeAggregateRoot(storage, replacement, location(stmt.Token))
	fb.finishFallibleElementWrite(fallible)
	return nil
}

func (fb *functionBuilder) resolveAggregateAssignmentPath(target ast.Expression) (*ast.Identifier, []aggregateAssignmentProjection, error) {
	projections := []aggregateAssignmentProjection{}
	var walk func(ast.Expression) (*ast.Identifier, error)
	walk = func(expression ast.Expression) (*ast.Identifier, error) {
		switch current := fb.pathStep(expression).(type) {
		case *ast.Identifier:
			return current, nil
		case *ast.MemberExpression:
			root, err := walk(current.Object)
			if err != nil {
				return nil, err
			}
			plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(current)
			if !ok {
				return nil, fb.unsupported("unresolved nested struct member", current.Token)
			}
			projections = append(projections, aggregateAssignmentProjection{kind: aggregateProjectionField, field: plan})
			return root, nil
		case *ast.IndexExpression:
			root, err := walk(current.Left)
			if err != nil {
				return nil, err
			}
			plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(current)
			if !ok {
				return nil, fb.unsupported("unresolved nested array index", current.Token)
			}
			projections = append(projections, aggregateAssignmentProjection{kind: aggregateProjectionIndex, index: plan, indexExpr: current.Index})
			return root, nil
		default:
			return nil, fb.unsupported("non-local nested aggregate assignment", expressionToken(expression))
		}
	}
	root, err := walk(target)
	return root, projections, err
}

// buildArrayIndexAssignment implements the simple-root transactional update in
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 43 and 46. Root
// and index are resolved once, runtime bounds failure precedes RHS evaluation,
// and successful replacement commits through exactly one storage.store.
// Nested aggregate paths remain the separate P14-52 boundary.
func (fb *functionBuilder) buildArrayIndexAssignment(stmt *ast.AssignmentStatement, target *ast.IndexExpression, fallible *fallibleElementWrite) error {
	root, ok := fb.pathStep(target.Left).(*ast.Identifier)
	if !ok {
		return fb.unsupported("nested fixed-array index assignment", target.Token)
	}
	plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(target)
	if !ok || plan.UseKind != sema.ArrayIndexWrite || plan.Action != sema.ArrayTransferConstructDirect {
		return fb.unsupported("unresolved or non-trivial fixed-array index assignment", target.Token)
	}
	storage, err := fb.aggregateRootOf(root, "fixed-array assignment")
	if err != nil {
		return err
	}
	arrayType, err := fb.owner.internType(plan.ArrayType)
	if err != nil {
		return err
	}
	if storage.typ != arrayType {
		return fmt.Errorf("fixed-array assignment root type mismatch")
	}
	indexType, err := fb.owner.internType(plan.IndexType)
	if err != nil {
		return err
	}
	elementType, err := fb.owner.internType(plan.ElementType)
	if err != nil {
		return err
	}
	index, err := fb.buildExpr(target.Index, indexType)
	if err != nil {
		return err
	}
	loc := location(target.Token)

	var current builtValue
	checkKind := ArrayIndexProvenSafe
	proofKind, proofOK := semanticArrayIndexProof(plan.ProofKind)
	guard := ValueID(0)
	if plan.CheckKind == sema.ArrayIndexRuntimeCheck {
		if (fallible != nil) != (plan.FailureMode == sema.ArrayIndexFailureFallible) || fallible == nil && plan.FailureMode != sema.ArrayIndexFailureOrdinary {
			return fb.unsupported("fixed-array assignment failure mode without its resolved try boundary", target.Token)
		}
		current = fb.readArrayCarrier(fb.loadAggregateRoot(storage, loc), target.Token)
		boolType, boolErr := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
		if boolErr != nil {
			return boolErr
		}
		predicate := fb.result(Operation{
			Kind: OpArrayIndexInBounds, Operands: []ValueID{current.id, index.id},
			ArrayIndexSigned: plan.IndexSigned, Location: loc,
		}, boolType)
		success := fb.newBlock()
		failure := fb.newBlock()
		fb.emit(Operation{
			Kind: OpCondBranch, Operands: []ValueID{predicate.id},
			Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: loc,
		})
		fb.current = failure
		if fallible != nil {
			// MD-124: the fallible form takes the typed IndexError edge
			// before the replacement is evaluated.
			if err := fb.fallibleElementFailure(fallible); err != nil {
				return err
			}
		} else {
			fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: loc})
		}
		fb.current = success
		checkKind = ArrayIndexRuntimeCheck
		proofKind = ArrayIndexProofGuarded
		guard = predicate.id
	} else {
		if plan.CheckKind != sema.ArrayIndexProvenSafe || plan.FailureMode != sema.ArrayIndexFailureNone || !proofOK {
			return fmt.Errorf("invalid proven-safe fixed-array assignment plan")
		}
	}

	replacement, err := fb.buildExpr(stmt.Value, elementType)
	if err != nil {
		return err
	}
	if plan.CheckKind == sema.ArrayIndexProvenSafe {
		// With no runtime predicate, defer the whole-array load until the RHS is
		// complete as required by Package 14 section 46.
		current = fb.readArrayCarrier(fb.loadAggregateRoot(storage, loc), target.Token)
	}
	updated, err := fb.replaceArrayElement(Operation{
		Kind: OpArrayReplace, Operands: []ValueID{current.id, index.id, replacement.id},
		ArrayCheckKind: checkKind, ArrayProofKind: proofKind, ArrayGuard: guard, Location: loc,
	}, current.typ, storage.typ, target.Token)
	if err != nil {
		return err
	}
	fb.storeAggregateRoot(storage, updated, location(stmt.Token))
	fb.finishFallibleElementWrite(fallible)
	return nil
}

// buildStructFieldAssignment implements the leaf-to-root aggregate rebuild in
// rules/mlir/lowering-versions/sec_mlir_lowering_v9.md sections 10-11. The RHS
// is evaluated first and the root storage is written exactly once.
func (fb *functionBuilder) buildStructFieldAssignment(stmt *ast.AssignmentStatement, target *ast.MemberExpression) error {
	if handled, err := fb.assignOwnedField(stmt, target); handled {
		return err
	}
	var reversed []sema.ResolvedStructMemberPlan
	var root *ast.Identifier
	for expression := ast.Expression(target); ; {
		switch current := fb.pathStep(expression).(type) {
		case *ast.MemberExpression:
			plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(current)
			if !ok || plan.Kind != sema.MemberStoredField || plan.Action != sema.StructFieldCopyTrivial {
				return fb.unsupported("non-trivial or unresolved struct field assignment", current.Token)
			}
			reversed = append(reversed, plan)
			expression = current.Object
		case *ast.Identifier:
			root = current
		default:
			return fb.unsupported("non-local struct field assignment", target.Token)
		}
		if root != nil {
			break
		}
	}
	plans := make([]sema.ResolvedStructMemberPlan, len(reversed))
	for index := range reversed {
		plans[len(reversed)-1-index] = reversed[index]
	}
	if len(plans) == 0 {
		return fb.unsupported("empty struct field assignment", target.Token)
	}
	storage, err := fb.aggregateRootOf(root, "struct field assignment")
	if err != nil {
		return err
	}
	leafType, err := fb.owner.internType(plans[len(plans)-1].MemberType)
	if err != nil {
		return err
	}
	replacement, err := fb.buildExpr(stmt.Value, leafType)
	if err != nil {
		return err
	}
	rootValue := fb.loadAggregateRoot(storage, location(stmt.Token))
	parents := make([]builtValue, len(plans))
	current := rootValue
	for index := 0; index < len(plans)-1; index++ {
		parents[index] = current
		fieldType, internErr := fb.owner.internType(plans[index].MemberType)
		if internErr != nil {
			return internErr
		}
		current = fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{current.id}, StructField: StructFieldID(plans[index].FieldID), StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: location(stmt.Token)}, fieldType)
	}
	parents[len(plans)-1] = current
	for index := len(plans) - 1; index >= 0; index-- {
		replacement = fb.result(Operation{Kind: OpStructReplaceField, Operands: []ValueID{parents[index].id, replacement.id}, StructField: StructFieldID(plans[index].FieldID), Location: location(stmt.Token)}, parents[index].typ)
	}
	fb.storeAggregateRoot(storage, replacement, location(stmt.Token))
	return nil
}

func (fb *functionBuilder) buildReturn(stmt *ast.ReturnStatement) error {
	if stmt.BlockTarget.Type != "" {
		// grammar.md § 67A(4): completes the block expression, never the
		// callable.
		return fb.buildBlockResultReturn(stmt)
	}
	// Direct `return try result` has two terminal paths. Sema alone decides
	// whether the narrow forwarding rule applies; lowering never infers it from
	// the return syntax or from compatible-looking types.
	//
	// Rules:
	//   - rules/errors/errorhandling.md — §26 "return try expression"
	//   - rules/compiler/semantic_ir.md — "Unsupported lowerings"
	if tryExpr, ok := stmt.Value.(*ast.TryExpression); ok {
		if resolved, found := fb.owner.analyzer.ResolvedTryOf(tryExpr); found && resolved.Kind == sema.ResolvedTryResultReturnForwarding {
			return fb.buildReturnTryResultForwarding(tryExpr, resolved)
		}
	}

	if fb.test != nil && stmt.Value == nil && !fb.inDeferBody {
		// testing.md § 9.3: a bare return ends the invocation normally.
		return fb.finishTest(TestOutcomePassed, stmt.Token)
	}
	op := Operation{Kind: OpReturn, Location: location(stmt.Token)}
	if stmt.Value != nil {
		value, err := fb.buildExpr(stmt.Value, fb.fn.ReturnType)
		if err != nil {
			return err
		}
		op.Operands = []ValueID{value.id}
	} else if fb.initializer != nil && !fb.inDeferBody {
		value, err := fb.completeInitializer(stmt.Token)
		if err != nil {
			return err
		}
		op.Operands = []ValueID{value.id}
	}
	// A return inside a construction (a handler arm's `return`) leaves the
	// operands it already prepared; the continuing success path keeps them
	// (destruction.md § 7; P17-16).
	if err := fb.destroyTemporaries(fb.prepared); err != nil {
		return err
	}
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	if err := fb.leaveArmTemporaries(true, sema.CleanupExitReturn, nil, stmt.Token); err != nil {
		return err
	}
	fb.scopesCleaned = nil
	fb.temporaryExit = true
	fb.emit(op)
	fb.temporaryExit = false
	fb.current = nil
	return nil
}

// buildReturnTryResultForwarding lowers both outcomes of the Sema-resolved
// forwarding boundary: buildResultPropagation already emits the Err return and
// leaves the success continuation active, which this method wraps in Ok and
// returns. The protected Result expression is evaluated exactly once.
//
// Rules:
//   - rules/errors/errorhandling.md — §26 "return try expression"
//   - rules/errors/errorhandling.md — §37.8 "return try"
func (fb *functionBuilder) buildReturnTryResultForwarding(expr *ast.TryExpression, resolved sema.ResolvedTry) error {
	success, err := fb.buildResultPropagation(expr, resolved)
	if err != nil {
		return err
	}
	resultType, err := fb.enclosingResult(resolved.EnclosingResultType)
	if err != nil {
		return err
	}
	op := Operation{Kind: OpResultOk, Location: location(expr.Token)}
	if !fb.owner.isVoidType(success.typ) {
		op.Operands = []ValueID{success.id}
	}
	forwarded := fb.result(op, resultType)
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{forwarded.id}, Location: location(expr.Token)})
	fb.current = nil
	return nil
}

func (fb *functionBuilder) buildIf(stmt *ast.IfStatement) error {
	if stmt.OptionBinding != nil {
		return fb.buildOptionBindingIf(stmt)
	}
	condition, err := fb.buildCondition(stmt.Condition)
	if err != nil {
		return err
	}
	thenBlock := fb.newBlock()
	var elseBlock, merge *Block
	if stmt.Alternative != nil {
		elseBlock = fb.newBlock()
	} else {
		merge = fb.newBlock()
		elseBlock = merge
	}
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: thenBlock.ID}, {Block: elseBlock.ID}}, Location: location(stmt.Token)})
	fb.current = thenBlock
	if err := fb.buildScope(stmt.Consequence); err != nil {
		return err
	}
	thenEnd := fb.current
	// Without an else branch the false edge already targets merge; only an
	// explicit alternative has its own end block to join.
	elseEnd := merge
	if stmt.Alternative != nil {
		fb.current = elseBlock
		if err := fb.buildScope(stmt.Alternative); err != nil {
			return err
		}
		elseEnd = fb.current
	}
	if merge == nil && (thenEnd != nil || elseEnd != nil) {
		merge = fb.newBlock()
	}
	if thenEnd != nil {
		fb.current = thenEnd
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID}}, Location: location(stmt.Token)})
	}
	if elseEnd != nil && elseEnd != merge {
		fb.current = elseEnd
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID}}, Location: location(stmt.Token)})
	}
	fb.current = merge
	return nil
}

// buildOptionBindingIf lowers the Sema-resolved copy-trivial subset of the
// narrow `if option is Some(binding)` rule. The Option subject is evaluated
// once, tested once, and projected only in the proven Some successor.
// Ownership-sensitive projections remain behind the existing Semantic IR
// union-payload transfer gate rather than being reconstructed from syntax.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests" and §17 "Branch scopes"
//   - rules/control-flow/flowcontrol_match.md — ordinary payload ownership rules
//   - rules/compiler/semantic_ir.md — "Unsupported lowerings"
func (fb *functionBuilder) buildOptionBindingIf(stmt *ast.IfStatement) error {
	if fb.owner.maxPackage < 12 {
		return fb.unsupported("Option presence binding", stmt.Token)
	}
	plan, ok := fb.owner.analyzer.ResolvedOptionIfBindingOf(stmt)
	if !ok {
		return fb.unsupported("unresolved Option presence binding", stmt.Token)
	}
	owned := plan.BindingAction == sema.MatchBindingMove && fb.owner.lowersOwnership()
	if plan.BindingAction != sema.MatchBindingCopyTrivial && !owned {
		return fb.unsupported("ownership-sensitive Option presence binding "+string(plan.BindingAction), stmt.OptionBinding.Token)
	}
	subject, subjectPlace, observed := fb.observeOwnedSubject(stmt.OptionBinding.Subject)
	if !observed {
		var err error
		if subject, err = fb.buildExpr(stmt.OptionBinding.Subject, 0); err != nil {
			return err
		}
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return err
	}
	condition := fb.result(Operation{
		Kind: OpUnionIsVariant, Operands: []ValueID{subject.id},
		UnionVariant: UnionVariantIndex(plan.VariantIndex), Location: location(stmt.OptionBinding.Token),
	}, boolType)
	thenBlock := fb.newBlock()
	var elseBlock, merge *Block
	// A fresh subject holds nothing on the None edge but still ends there.
	freshNone := owned && isFreshOwner(stmt.OptionBinding.Subject) && !fb.owner.triviallyDestructible(plan.SubjectType)
	if stmt.Alternative != nil || freshNone {
		elseBlock = fb.newBlock()
	} else {
		merge = fb.newBlock()
		elseBlock = merge
	}
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: thenBlock.ID}, {Block: elseBlock.ID}}, Location: location(stmt.Token)})

	fb.current = thenBlock
	payloadType, err := fb.owner.internType(plan.PayloadType)
	if err != nil {
		return err
	}
	action := UnionPayloadCopyTrivial
	if owned {
		action = UnionPayloadMove
		if err := fb.prepareOwnedPayload(stmt.OptionBinding.Subject, stmt.OptionBinding.Binding.Token); err != nil {
			return err
		}
	}
	var payload builtValue
	if observed {
		fb.variantGuard = condition.id
		if payload, err = fb.moveStoredPayload(stmt.OptionBinding.Subject, subjectPlace.place, UnionVariantIndex(plan.VariantIndex), payloadType, stmt.OptionBinding.Binding.Token); err != nil {
			return err
		}
	} else {
		payload = fb.result(Operation{
			Kind: OpUnionUnwrapPayload, Operands: []ValueID{subject.id},
			UnionVariant: UnionVariantIndex(plan.VariantIndex), PayloadActions: []UnionPayloadAction{action},
			Location: location(stmt.OptionBinding.Binding.Token),
		}, payloadType)
	}
	bindingFact, ok := fb.owner.analyzer.ResolvedBindingOf(stmt.OptionBinding.Binding)
	if !ok {
		return fmt.Errorf("Option presence binding %s has no resolved identity", plan.BindingName)
	}
	previous, existed := fb.bindings[bindingFact.ID]
	fb.bindings[bindingFact.ID] = binding{value: payload.id, typ: payload.typ}
	ownedScopes := len(fb.cleanupScopes)
	if registration, tracked := fb.ownedCleanupOptionBindingOf(stmt); tracked && owned {
		if err := fb.trackOwned(stmt.OptionBinding.Binding.Token, registration, payload, plan.PayloadType); err != nil {
			return err
		}
		fb.cleanupScopes = append(fb.cleanupScopes, registration.Scope)
	}
	if err := fb.buildScope(stmt.Consequence); err != nil {
		return err
	}
	fb.runScopeCleanup(sema.CleanupExitFallthrough, stmt.OptionBinding.Binding.Token)
	fb.cleanupScopes = fb.cleanupScopes[:ownedScopes]
	thenEnd := fb.current
	if existed {
		fb.bindings[bindingFact.ID] = previous
	} else {
		delete(fb.bindings, bindingFact.ID)
	}

	// Without an else the false edge is the merge itself; leaving the then
	// block current here would branch out of it twice.
	fb.current = elseBlock
	if stmt.Alternative != nil || freshNone {
		if freshNone {
			if err := fb.destroyFreshSubject(subject, plan.SubjectType, stmt.OptionBinding.Binding.Token); err != nil {
				return err
			}
		}
		if err := fb.buildScope(stmt.Alternative); err != nil {
			return err
		}
	}
	elseEnd := fb.current
	if merge == nil && (thenEnd != nil || elseEnd != nil) {
		merge = fb.newBlock()
	}
	if thenEnd != nil {
		fb.current = thenEnd
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID}}, Location: location(stmt.Token)})
	}
	if elseEnd != nil && elseEnd != merge {
		fb.current = elseEnd
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID}}, Location: location(stmt.Token)})
	}
	fb.current = merge
	return nil
}

type builtValue struct {
	id  ValueID
	typ TypeID
}

// buildExpr lowers expressions supported by the selected Semantic IR package
// and stops deferred ownership/view operations at their explicit package gate.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Unsupported lowerings"
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 44, 89, 103
func (fb *functionBuilder) buildExpr(expr ast.Expression, expected TypeID) (builtValue, error) {
	value, err := fb.buildExpressionValue(expr, expected)
	if err == nil {
		fb.noteAvailabilityMove(expr)
		value = fb.strengthenCallable(value, expected, location(expressionToken(expr)))
	}
	return value, err
}

// buildExpressionValue builds the value of one expression.
// Rules: rules/compiler/semantic_ir.md — § 23.
func (fb *functionBuilder) buildExpressionValue(expr ast.Expression, expected TypeID) (builtValue, error) {
	if plan, ok := fb.owner.analyzer.CompactArenaDefaultPlanOf(expr); ok {
		return fb.buildCompactArenaDefault(plan.Type, plan.Default, plan, "")
	}
	if value, ok := fb.prebuilt[expr]; ok {
		return value, nil
	}
	if concrete, widens, err := fb.concreteErrorSource(expr, expected); err != nil {
		return builtValue{}, err
	} else if widens {
		value, err := fb.buildExpr(expr, concrete)
		if err != nil {
			return builtValue{}, err
		}
		return fb.widenError(value, expected, expressionToken(expr))
	}
	// Await requires the complete lifecycle/commit/cancellation contract; a
	// result type or a historical opcode spelling cannot supply that contract.
	// Rules: rules/concurrency/await.md §60; rules/compiler/semantic_ir.md §77(6–11).
	if await, ok := expr.(*ast.AwaitExpression); ok {
		return builtValue{}, fb.unsupported("await lifecycle, commit and cancellation", await.Token)
	}
	if value, handled, err := fb.buildRawPointerNull(expr, expected); handled {
		return value, err
	}
	if value, handled, err := fb.buildFunctionValue(expr, expected); handled {
		return value, err
	}
	if plan, ok := fb.owner.analyzer.DurationConversionPlanOf(expr); ok {
		return fb.buildDurationConversion(expr, plan)
	}
	if plan, ok := fb.owner.analyzer.UnitConversionPlanOf(expr); ok && !fb.unitConverting[expr] {
		return fb.buildUnitConversion(expr, plan)
	}
	if source, renamed := fb.unitIdentitySource(expr, expected); renamed {
		value, err := fb.buildExpr(expr, source)
		if err != nil {
			return builtValue{}, err
		}
		loc := location(expressionToken(expr))
		return fb.publishCarrier(fb.readCarrier(value, loc), expected, loc), nil
	}
	if plan, ok := fb.owner.analyzer.ExplicitUnitConversionOf(expr); ok {
		return fb.buildExplicitUnitConversion(expr, plan)
	}
	if conversion, ok := expr.(*ast.ConversionExpression); ok && conversion.Rounding != nil {
		if plan, rounded := fb.owner.analyzer.RoundedConversionOf(conversion); rounded {
			return fb.buildRoundedConversion(conversion, conversion.Value, plan)
		}
	}
	if value, handled, err := fb.buildPropertyRead(expr); handled {
		return value, err
	}
	// MD-126: source acceptance is separate from the P23 view producer.
	if rangeExpr, ok := expr.(*ast.SliceExpression); ok {
		if plan, resolved := fb.owner.analyzer.ResolvedStringRangeOf(rangeExpr); resolved {
			if fb.owner.maxPackage < sliceLoweringPackage {
				return builtValue{}, fb.unsupported("StringView borrowed UTF-8 range (native lowering is P23)", rangeExpr.Token)
			}
			return fb.lowerStringRange(rangeExpr, plan)
		}
	}
	// An intermediate Result receiver of a protected chain yields its Ok value;
	// a receiver borrow of it builds that value as its producer first.
	if fb.failures != nil && fb.failures.chain[expr] && (expected == 0 || !fb.typeHasKind(expected, TypeReference)) {
		return fb.buildChainCarrier(expr)
	}
	if okExpr, ok := expr.(*ast.OkExpression); ok {
		return fb.buildResultConstructor(okExpr.Value, expected, true, location(okExpr.Token))
	}
	if extraction, ok := expr.(*ast.BitExtractionExpression); ok {
		return fb.buildBitExtraction(extraction)
	}
	if errExpr, ok := expr.(*ast.ErrExpression); ok {
		return fb.buildResultConstructor(errExpr.Value, expected, false, location(errExpr.Token))
	}
	if value, handled, err := fb.buildPackExpression(expr, expected); handled {
		return value, err
	}
	if value, handled, err := fb.wholeOwnerView(expr, expected); handled {
		return value, err
	}
	if value, handled, err := fb.p16SliceExpression(expr); handled {
		return value, err
	}
	if fb.owner.maxPackage >= referenceLoweringPackage || fb.nativeArenaReference(expr) || fb.nativeArenaNewUse(expr) {
		if value, err := fb.p15Reference(expr); err != errNotReference {
			return value, err
		}
	}
	if literal, ok := expr.(*ast.CollectionLiteral); ok && fb.owner.lowersDynamicArrays() {
		// `list[T] {}`, written or the omitted default (collections.md § 13.3).
		if plan, dynamic := fb.owner.analyzer.ResolvedDynamicArrayPlanOf(literal); dynamic {
			typeID, err := fb.owner.internType(plan.ArrayType)
			if err != nil {
				return builtValue{}, err
			}
			return fb.buildDynamicArrayEmpty(typeID, location(literal.Token)), nil
		}
	}
	if arrayLiteral, ok := expr.(*ast.ArrayLiteral); ok && fb.owner.lowersDynamicArrays() {
		if _, dynamic := fb.owner.analyzer.ResolvedDynamicArrayPlanOf(arrayLiteral); dynamic {
			if len(arrayLiteral.Elements) != 0 {
				return builtValue{}, fb.unsupported("non-empty dynamic-array literal needs allocation (P18-16)", arrayLiteral.Token)
			}
			typ, _ := fb.owner.analyzer.ResolvedTypeOf(arrayLiteral)
			typeID, err := fb.owner.internType(typ)
			if err != nil {
				return builtValue{}, err
			}
			return fb.buildDynamicArrayEmpty(typeID, location(arrayLiteral.Token)), nil
		}
	}
	if arrayLiteral, ok := expr.(*ast.ArrayLiteral); ok && fb.owner.maxPackage >= 14 {
		plan, resolved := fb.owner.analyzer.ResolvedArrayLiteralPlanOf(arrayLiteral)
		if !resolved || plan.Length == nil {
			return builtValue{}, fb.unsupported("unresolved array literal", arrayLiteral.Token)
		}
		resultType := expected
		if resultType == 0 {
			var err error
			resultType, err = fb.owner.internType(sema.NewFixedArrayType(plan.ElementType, plan.Length))
			if err != nil {
				return builtValue{}, err
			}
		}
		return fb.buildArrayLiteral(arrayLiteral, resultType)
	}
	if reference, ok := expr.(*ast.RefExpression); ok && fb.owner.maxPackage >= 14 {
		if index, indexed := reference.Value.(*ast.IndexExpression); indexed {
			if plan, resolved := fb.owner.analyzer.ResolvedArrayIndexPlanOf(index); resolved {
				if _, fixed := sema.FixedArrayLength(plan.ArrayType); fixed {
					kind := "shared"
					if reference.Mutable {
						kind = "mutable"
					}
					return builtValue{}, fb.unsupported(kind+" fixed-array element borrow", reference.Token)
				}
			}
		}
		if _, sliced := reference.Value.(*ast.SliceExpression); sliced {
			return builtValue{}, fb.unsupported("array-to-slice creation", reference.Token)
		}
	}
	if slice, ok := expr.(*ast.SliceExpression); ok && fb.owner.maxPackage >= 14 {
		return builtValue{}, fb.unsupported("slice expression", slice.Token)
	}
	// Imported generic calls may have a resolved target without a standalone
	// expression-type fact. Refuse the known pack boundary before requiring
	// executable expression facts (rules/compiler/semantic_ir.md §27A).
	if call, ok := expr.(*ast.CallExpression); ok {
		// The canonical ConversionError carrier can contain payload types that
		// this package cannot intern. Report the conversion's own boundary first.
		// Rules: rules/types/types.md — Exact integer conversion proof;
		// rules/compiler/semantic_ir.md — §124.
		if conversion, found := fb.owner.analyzer.ResolvedEnumConversionOf(call); found && conversion.Kind == sema.ResolvedEnumToInteger && conversion.Fallible {
			return fb.buildEnumConversion(call, conversion, 0)
		}
		// A forward's callee exists per specialization (§ 27A(7)).
		if fb.owner.analyzer.IsTypePackForward(call) {
			return fb.buildCall(call)
		}
		if target, found := fb.owner.analyzer.ResolvedCallTarget(call); found && target.Kind != sema.ResolvedInterfaceMethodCall && isGenericInstance(target.Function) {
			if _, err := fb.owner.demandSpecialization(call, target.Function); err != nil {
				return builtValue{}, err
			}
			return fb.buildCall(call)
		}
	}
	if member, ok := expr.(*ast.MemberExpression); ok {
		if value, lowered, err := fb.buildTypePackLength(member); lowered || err != nil {
			return value, err
		}
	}
	resolved, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok {
		// Generic union constructors may be resolved from the expected type or
		// their payload arguments without acquiring a standalone expression-type
		// fact.  The construction fact is nevertheless complete and immutable, so
		// use its concrete substituted union type directly.
		if fb.owner.maxPackage >= 11 {
			if plan, resolved := fb.owner.analyzer.ResolvedUnionConstructionOf(expr); resolved {
				typeID, err := fb.owner.internType(plan.UnionType)
				if err != nil {
					return builtValue{}, err
				}
				if expected != 0 {
					typeID = expected
				}
				return fb.buildUnionConstruction(expr, plan, typeID)
			}
		}
		return builtValue{}, fmt.Errorf("missing resolved type for %T at %s", expr, formatLocation(location(expressionToken(expr))))
	}
	// Slice-typed expressions reach this point only through routes that
	// p16SliceExpression admitted (calls returning slices).
	typeID, err := fb.owner.internSignatureType(resolved)
	if err != nil {
		return builtValue{}, err
	}
	if expected != 0 {
		typeID = expected
	}
	if value, handled := fb.buildSignedIntegerLiteral(expr, typeID); handled {
		return value, nil
	}
	if value, handled, foldErr := fb.buildFoldedStringConcat(expr, typeID); handled {
		return value, foldErr
	}
	if value, handled, err := fb.buildRuntimeStringConcat(expr, typeID); handled {
		return value, err
	}
	loc := locationFromExpression(expr)
	switch e := expr.(type) {
	case *ast.QuantityLiteral:
		return fb.buildQuantityLiteral(e, typeID)
	case *ast.IntegerLiteral:
		resolvedType, _ := fb.owner.module.Types.Lookup(typeID)
		// A named type over another named type resolves to its carrier.
		for depth := 0; resolvedType.Kind == TypeNamed && depth < 64; depth++ {
			resolvedType, _ = fb.owner.module.Types.Lookup(resolvedType.Base)
		}
		if resolvedType.Kind == TypeDecimal || resolvedType.Kind == TypeDecimal128 {
			decimal, err := fb.decimalFromLiteralPlan(e, typeID)
			if err != nil {
				return builtValue{}, err
			}
			return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, typeID), nil
		}
		if resolvedType.Kind == TypeFloat {
			return fb.buildFloatConstant(e.Token.Lexeme, typeID, loc)
		}
		value, ok := ast.ParseIntegerLiteralLexeme(e.Token.Lexeme)
		if !ok {
			return builtValue{}, fmt.Errorf("invalid integer literal %q", e.Token.Lexeme)
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: loc}, typeID), nil
	case *ast.BooleanLiteral:
		v := e.Value
		return fb.result(Operation{Kind: OpConstBool, Bool: &v, Location: loc}, typeID), nil
	case *ast.AvailabilityExpression:
		fact, ok := fb.owner.analyzer.ResolvedAvailabilityTestOf(e)
		if !ok {
			return builtValue{}, fb.unsupported("unresolved ownership availability test", e.Token)
		}
		if !fact.StaticallyKnown {
			return fb.buildAvailabilityTest(e, fact)
		}
		v := fact.Value
		return fb.result(Operation{Kind: OpConstBool, Bool: &v, Location: loc}, typeID), nil
	case *ast.CharLiteral:
		value, ok := singleScalarValue(e.Value)
		if !ok {
			return builtValue{}, fmt.Errorf("invalid decoded character literal %q", e.Token.Lexeme)
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(value)), Location: loc}, typeID), nil
	case *ast.StringLiteral:
		// A literal shaped to a named string is the builtin literal given the
		// named identity (types.md § 26(6); layout.md § 18).
		if named, ok := fb.owner.module.Types.Lookup(typeID); ok && named.Kind == TypeNamed && fb.isStringValueType(typeID) {
			stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
			literal := fb.result(Operation{Kind: OpConstString, String: e.Value, Location: loc}, stringType)
			return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{literal.id}, Location: loc}, typeID), nil
		}
		return fb.result(Operation{Kind: OpConstString, String: e.Value, Location: loc}, typeID), nil
	case *ast.FloatLiteral:
		// A named (possibly chained) float literal keeps its named type and
		// takes the canonical bits of its float carrier (MD-150).
		if t, _ := floatScalarType(fb.owner.module.Types, typeID); t.Kind == TypeFloat {
			return fb.buildFloatConstant(e.Token.Lexeme, typeID, loc)
		}
		// `int(3.0)` shapes its literal to the integer (types.md § 17.4(5)).
		if value, integer := fb.owner.analyzer.IntegerValueOfLiteral(e); integer {
			return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: loc}, typeID), nil
		}
		decimal, err := fb.decimalFromLiteralPlan(e, typeID)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, typeID), nil
	case *ast.Identifier:
		if known, compilerOwned := fb.owner.analyzer.CompilerKnownValueAt(e.Token.File, e.Token.Line, e.Token.Column); compilerOwned {
			return fb.buildWallClockRead(e, known)
		}
		if static, isStatic, err := fb.staticOfIdentifier(e); isStatic {
			if err != nil {
				return builtValue{}, err
			}
			return fb.result(Operation{Kind: OpStaticLoad, Static: static.ID, Location: loc}, static.Type), nil
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(e)
		if !ok {
			if fb.owner.maxPackage >= 11 {
				if plan, resolved := fb.owner.analyzer.ResolvedUnionConstructionOf(e); resolved {
					return fb.buildUnionConstruction(e, plan, typeID)
				}
			}
			return builtValue{}, fmt.Errorf("missing resolved binding for %s", e.Value)
		}
		bind, ok := fb.bindings[fact.ID]
		if !ok {
			return builtValue{}, fmt.Errorf("binding %d has no IR value", fact.ID)
		}
		if _, fixed := sema.FixedArrayLength(fact.Type); fixed && fb.owner.copyClassificationOf(fact.Type) != sema.CopyTrivial && !fb.owner.lowersOwnership() {
			return builtValue{}, fb.unsupported("non-trivial fixed-array value transfer", e.Token)
		}
		if bind.capture != 0 {
			return fb.readCapturedBinding(e, fact, bind)
		}
		if bind.referent != 0 {
			return builtValue{}, fb.unsupported("whole reference value of a reference holder a defer body captured", e.Token)
		}
		if owned, isOwned := fb.ownedStorages[fact.ID]; isOwned {
			return fb.readOwnedStorage(e, fact.ID, owned)
		}
		if bind.storage != 0 {
			if containsOwnedMutableSlice(fb.owner.module, bind.typ) && fb.owner.lowersOwnership() {
				return fb.moveExclusiveHolder(e)
			}
			return fb.result(Operation{Kind: OpStorageLoad, Storage: bind.storage, Location: loc}, bind.typ), nil
		}
		if moved, handled, err := fb.moveOwnedLocal(e, fact.ID, builtValue{id: bind.value, typ: bind.typ}); handled {
			return moved, err
		}
		return builtValue{id: bind.value, typ: bind.typ}, nil
	case *ast.MemberExpression:
		if e.Property != nil {
			// `module.Name` of an imported module's variable reads that
			// module's static (static.md § 166); `Type.Name` reads the
			// static storage of the type's impl (§ 8).
			if static, isStatic, err := fb.staticOfIdentifier(e.Property); isStatic {
				if err != nil {
					return builtValue{}, err
				}
				return fb.result(Operation{Kind: OpStaticLoad, Static: static.ID, Location: loc}, static.Type), nil
			}
		}
		if value, handled, err := fb.buildUnitMetadataMember(e, typeID); handled {
			return value, err
		}
		if fb.owner.maxPackage >= 14 && e.Property != nil {
			member, resolved := fb.owner.analyzer.CompilerKnownMemberAt(e.Property.Token.File, e.Property.Token.Line, e.Property.Token.Column)
			if resolved && (member.ID == "CKM-LEN-ARRAY" || member.ID == "CKM-LEN-LIST") {
				return fb.buildFixedArrayLength(e.Object, e.Property.Token, typeID)
			}
			if resolved && member.ID == "CKM-LIST-CAPACITY" && fb.owner.lowersDynamicArrays() && fb.receiverIsDynamicArray(e.Object) {
				return fb.buildListCapacity(e)
			}
			if resolved && (member.ID == "CKM-ISEMPTY-ARRAY" || member.ID == "CKM-ISEMPTY-LIST") {
				return fb.buildArrayIsEmpty(e)
			}
			// P23 phase A: Len counts scalars, value SizeOf counts UTF-8 bytes.
			if resolved && (member.ID == "CKM-LEN-STRING" || member.ID == "CKM-SIZEOF-VALUE") && fb.receiverIsStringValue(e.Object) {
				return fb.buildStringValueLength(e.Object, e.Token, member.ID == "CKM-SIZEOF-VALUE")
			}
			if resolved && fb.owner.lowersDynamicArrays() && fb.receiverIsDynamicArray(e.Object) {
				switch member.ID {
				case "CKM-SIZEOF-VALUE":
					return fb.buildDynamicArrayPayloadSize(e)
				case "CKM-PTR-VALUE":
					return fb.buildDynamicArrayDataPointer(e, typeID)
				}
			}
			if resolved && fb.owner.maxPackage >= sliceLoweringPackage && (member.ID == "CKM-ISEMPTY-SLICE" || member.ID == "CKM-SIZEOF-VALUE") {
				if source, typed := fb.owner.analyzer.ResolvedTypeOf(e.Object); typed && sourceSliceType(source) {
					return fb.buildSliceExtentMember(e, source, member.ID == "CKM-SIZEOF-VALUE")
				}
			}
			if resolved && fb.owner.maxPackage >= sliceLoweringPackage && member.ID == "CKM-PTR-VALUE" {
				if source, typed := fb.owner.analyzer.ResolvedTypeOf(e.Object); typed && sourceSliceType(source) {
					return fb.observeSlice(OpSliceDataPointer, e.Object, typeID, e)
				}
			}
			if resolved && member.ID == "CKM-PTR-VALUE" && fb.receiverIsStringValue(e.Object) {
				return fb.buildStringDataPointer(e.Object, e.Token, typeID)
			}
			if resolved && member.ID == "CKM-PTR-VALUE" {
				if value, handled, err := fb.buildLocalPlacePointer(e.Object, typeID); handled {
					return value, err
				}
				if _, chained := e.Object.(*ast.Identifier); !chained {
					if value, handled, err := fb.buildPlacePointer(e.Object); handled {
						if err == nil && value.typ != typeID {
							return fb.firstElementPointer(value, typeID, e)
						}
						return value, err
					}
				}
			}
			if resolved && (member.ID == "CKM-SIZEOF-TYPE" || member.ID == "CKM-SIZEOF-VALUE") {
				if value, handled, err := fb.buildStaticSizeOf(e, member.ID == "CKM-SIZEOF-TYPE"); handled {
					return value, err
				}
			}
			if resolved && (member.ID == "CKM-STRINGVIEW-LEN" || member.ID == "CKM-STRINGVIEW-SIZEOF") && fb.owner.maxPackage >= sliceLoweringPackage {
				return fb.buildStringViewLength(e, member.ID == "CKM-STRINGVIEW-SIZEOF")
			}
		}
		if fb.owner.maxPackage >= 7 && e.Property != nil {
			site := e.Property.Token
			if member, resolved := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); resolved && member.Kind == sema.CompilerKnownProperty {
				if value, handled, err := fb.buildNumericTypeProperty(e, member, typeID); handled {
					return value, err
				}
			}
		}
		if fb.owner.maxPackage >= registerLoweringPackage {
			if plan, resolved := fb.owner.analyzer.ResolvedRegisterFieldOf(e); resolved {
				return fb.buildRegisterFieldRead(e, plan)
			}
			if err := fb.hardwareInstanceMemberBoundary(e); err != nil {
				return builtValue{}, err
			}
		}
		if moved, handled, err := fb.moveOwnedField(e); handled {
			return moved, err
		}
		if fb.owner.maxPackage >= 13 {
			if plan, resolved := fb.owner.analyzer.ResolvedStructMemberOf(e); resolved && plan.Kind == sema.MemberStoredField {
				if plan.Action != sema.StructFieldCopyTrivial && !fb.owner.concreteTriviallyCopyable(plan.MemberType) && plan.MemberType.Kind != sema.FunctionType {
					return builtValue{}, fb.unsupported("non-trivial struct field read", e.Token)
				}
				if read, captured, err := fb.readCapturedField(e, plan); captured {
					return read, err
				}
				if fb.owningStatic(fb.elementPathRoot(e)) {
					// Static storage with owned parts is observed in place.
					place, err := fb.elementChainPlace(e)
					if err != nil {
						return builtValue{}, err
					}
					return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, typeID), nil
				}
				if owned, isOwned := fb.ownedStorageOf(e.Object); isOwned {
					return fb.readOwnedStorageField(e, owned, plan)
				}
				if read, handled, err := fb.readBelowElement(e, typeID); handled {
					return read, err
				}
				if read, handled, err := fb.readNestedOwnedField(e, typeID); handled {
					return read, err
				}
				if place, fresh := fb.owner.analyzer.TemporaryFieldPlaceOf(e); fresh && fb.owner.lowersOwnership() {
					if objectType, typed := fb.owner.analyzer.ResolvedTypeOf(e.Object); typed && !fb.owner.triviallyDestructible(objectType) {
						field, err := fb.temporaryPathPlace(e, place)
						if err != nil {
							return builtValue{}, err
						}
						return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{field.id}, Location: loc}, typeID), nil
					}
				}
				// A field read does not end a fresh owner: it stays alive to the end of
				// the full expression (destruction.md § 8), which has no cleanup yet.
				if objectType, typed := fb.owner.analyzer.ResolvedTypeOf(e.Object); typed && fb.owner.lowersOwnership() && !fb.owner.triviallyDestructible(objectType) {
					switch e.Object.(type) {
					case *ast.Identifier, *ast.MemberExpression, *ast.IndexExpression:
						// A binding, or a projection whose own read names its boundary.
					case *ast.CallExpression, *ast.TryExpression, *ast.StructLiteral, *ast.MatchExpression:
						// The fresh owner lives to the end of the full expression.
						source, err := fb.buildExpr(e.Object, 0)
						if err != nil {
							return builtValue{}, err
						}
						fb.holdTemporary(source, objectType, e.Token)
						return fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{source.id}, StructField: StructFieldID(plan.FieldID), StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: loc}, typeID), nil
					default:
						return builtValue{}, fb.unsupported("owned struct temporary field read cleanup (P17-40)", e.Token)
					}
				}
				if read, handled, err := fb.readBesideExclusiveField(e, typeID); handled {
					return read, err
				}
				source, err := fb.buildExpr(e.Object, 0)
				if err != nil {
					return builtValue{}, err
				}
				return fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{source.id}, StructField: StructFieldID(plan.FieldID), StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: loc}, typeID), nil
			}
		}
		if fb.owner.maxPackage >= 11 {
			if enumCase, resolved := fb.owner.analyzer.ResolvedEnumCaseOf(e); resolved {
				return fb.enumConstant(EnumCaseID(enumCase.Ordinal), typeID, e.Token)
			}
			if plan, resolved := fb.owner.analyzer.ResolvedUnionConstructionOf(e); resolved {
				return fb.buildUnionConstruction(e, plan, typeID)
			}
		}
		if e.Property != nil {
			if known, isKnown := fb.owner.analyzer.CompilerKnownMemberAt(e.Property.Token.File, e.Property.Token.Line, e.Property.Token.Column); isKnown && (known.ID == "CKM-DECIMAL-SCALE" || known.ID == "CKM-DECIMAL128-SCALE") {
				return fb.buildDecimalScale(e, typeID)
			}
			if known, isKnown := fb.owner.analyzer.CompilerKnownMemberAt(e.Property.Token.File, e.Property.Token.Line, e.Property.Token.Column); isKnown && strings.HasPrefix(known.ID, "CKM-FLOAT-") {
				if value, handled, err := fb.buildFloatCoreProperty(e, known); handled {
					return value, err
				}
			}
			if value, handled, err := fb.buildDecimalCoreMember(e, e, nil); handled {
				return value, err
			}
			// MD-153: the headroom query needs its own read-only Arena
			// observation op; never a fabricated boolean or a dropped read.
			// Rules: rules/memory/arena.md — § 132(11).
			if member, known := fb.owner.analyzer.CompilerKnownMemberAt(e.Property.Token.File, e.Property.Token.Line, e.Property.Token.Column); known && member.Name == "HasResetHeadroom" && member.ID == "CKM-ARENA-HASRESETHEADROOM" {
				if plan, planned := fb.owner.analyzer.ResolvedArenaHeadroomObservationOf(e); planned {
					return fb.buildArenaHeadroom(e, plan)
				}
				return builtValue{}, fb.unsupported("Arena.HasResetHeadroom read without a resolved observation plan (MD-153)", e.Token)
			}
		}
		return builtValue{}, fb.unsupported("member expression", e.Token)
	case *ast.NewExpression:
		return fb.buildNew(e)
	case *ast.CallExpression:
		if fb.owner.maxPackage >= 11 {
			if conversion, resolved := fb.owner.analyzer.ResolvedEnumConversionOf(e); resolved {
				return fb.buildEnumConversion(e, conversion, typeID)
			}
			if plan, resolved := fb.owner.analyzer.ResolvedUnionConstructionOf(e); resolved {
				return fb.buildUnionConstruction(e, plan, typeID)
			}
		}
		if fb.owner.maxPackage < 3 {
			return builtValue{}, fb.unsupported("function call", e.Token)
		}
		if fb.owner.maxPackage >= registerLoweringPackage && len(e.Arguments) == 1 {
			if conversion, resolved := fb.owner.analyzer.ResolvedRegisterConversionOf(e.Arguments[0]); resolved {
				return fb.buildRegisterConversion(e, conversion)
			}
		}
		if plan, resolved := fb.owner.analyzer.ResolvedNamedContractConversionOf(e); resolved {
			return fb.buildNamedContractConversion(e, plan)
		}
		if conversion, resolved := fb.owner.analyzer.ResolvedIntegerConversionOf(e); resolved {
			return fb.buildIntegerConversion(e, conversion)
		}
		if conversion, resolved := fb.owner.analyzer.ResolvedNamedConversionOf(e); resolved {
			return fb.buildNamedConversion(e, conversion)
		}
		if plan, resolved := fb.owner.analyzer.ResolvedNumericConversionPlanOf(e); resolved && len(e.Arguments) == 1 {
			return fb.buildNamedNumericConversion(e, plan)
		}
		if id, resolved := fb.owner.analyzer.ResolvedNumericStringConversionOf(e); resolved {
			return fb.buildNumericStringConversion(e, id)
		}
		if plan, resolved := fb.owner.analyzer.ResolvedDecimalConversionPlanOf(e); resolved {
			if value, handled, err := fb.buildDecimalConversion(e, plan); handled {
				return value, err
			}
		}

		if value, handled, err := fb.buildRawPointerConversion(e); handled {
			return value, err
		}
		if value, handled, err := fb.buildVolatileCall(e); handled {
			return value, err
		}
		if value, handled, err := fb.buildRawPointerCall(e); handled {
			return value, err
		}
		if member, ok := e.Callee.(*ast.MemberExpression); ok && member.Property != nil && fb.owner.maxPackage >= 7 {
			if value, handled, err := fb.buildDecimalCoreMember(e, member, e.Arguments); handled {
				return value, err
			}
			site := member.Property.Token
			if known, resolved := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); resolved && known.Kind == sema.CompilerKnownMethod {
				if value, handled, err := fb.buildFloatCoreCall(e, member, known); handled {
					return value, err
				}
				if strings.HasPrefix(known.ID, "CKM-STRINGVIEW-") && fb.owner.maxPackage >= sliceLoweringPackage {
					return fb.buildStringViewMethod(e, member, known)
				}
			}
		}
		return fb.buildCall(e)
	case *ast.PrefixExpression, *ast.InfixExpression:
		if prefix, ok := expr.(*ast.PrefixExpression); ok && prefix.Operator == "<-" && fb.owner.lowersOwnership() {
			// The explicit move marker (copy_move.md § 8.2): the operand's
			// own transfer plan lowers the move.
			return fb.buildExpr(prefix.Right, typeID)
		}
		if fb.owner.maxPackage < 7 {
			return builtValue{}, fb.unsupported("integer operator", expressionToken(expr))
		}
		if value, handled, err := fb.buildUnitDimensionEquality(expr, typeID); handled {
			return value, err
		}
		if value, handled, err := fb.buildBuiltinStringEquality(expr); handled {
			return value, err
		}
		if value, handled, err := fb.buildBuiltinBooleanEquality(expr); handled {
			return value, err
		}
		if value, handled, err := fb.buildRawPointerEquality(expr); handled {
			return value, err
		}
		if fb.owner.maxPackage >= 13 {
			if value, handled, err := fb.buildBooleanOperator(expr); handled {
				return value, err
			}
		}
		return fb.buildResolvedOperator(expr)
	case *ast.StructLiteral:
		// MD-136: `Arena {}` (also an omitted Arena initialization) is the
		// builtin default creation, never an ordinary struct literal.
		if plan, isDefault := fb.owner.analyzer.ResolvedArenaOperationPlanOf(e); isDefault {
			return fb.buildArenaDefault(e, plan)
		}
		if fb.owner.maxPackage >= 13 {
			if plan, resolved := fb.owner.analyzer.ResolvedStructLiteralPlanOf(e); resolved {
				return fb.buildStructLiteral(e, plan, typeID)
			}
		}
		if fb.owner.maxPackage >= 11 {
			if plan, resolved := fb.owner.analyzer.ResolvedUnionConstructionOf(e); resolved {
				return fb.buildUnionConstruction(e, plan, typeID)
			}
		}
		return builtValue{}, fb.unsupported("struct literal", e.Token)
	case *ast.ArrayLiteral:
		if fb.owner.maxPackage < 14 {
			return builtValue{}, fb.unsupported("array literal", e.Token)
		}
		return fb.buildArrayLiteral(e, typeID)
	case *ast.IndexExpression:
		if value, pack := fb.packIndexValue(e); pack {
			return value, nil
		}
		if fb.owner.maxPackage < 14 {
			return builtValue{}, fb.unsupported("fixed-array index", e.Token)
		}
		if fb.owner.lowersDynamicArrays() {
			if plan, ok := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(e); ok {
				return fb.lowerDynamicArrayIndexRead(e, plan)
			}
		}
		return fb.buildArrayIndexRead(e, typeID)
	case *ast.BlockExpression:
		// grammar.md § 67A: a local result continuation (semantic_ir.md
		// amendment block expressions).
		return fb.buildBlockExpression(e, typeID)
	case *ast.SetLiteral:
		// collections.md §15.1A: Sema resolves the construction plan; its
		// insertion, uniqueness and failure edges have no Semantic IR yet.
		return builtValue{}, fb.unsupported("set literal construction", e.Token)
	case *ast.TryExpression:
		if fb.owner.maxPackage < 9 {
			return builtValue{}, fb.unsupported("try expression", e.Token)
		}
		return fb.buildTryExpression(e)
	case *ast.MatchExpression:
		if fb.owner.maxPackage < 12 {
			return builtValue{}, fb.unsupported("match expression", e.Token)
		}
		return fb.buildMatchExpression(e, typeID)
	case *ast.StateTestExpression:
		return fb.buildStateTest(e)
	default:
		return builtValue{}, fb.unsupported(fmt.Sprintf("expression %T", expr), expressionToken(expr))
	}
}

// buildFixedArrayLength connects the compiler-known fixed-array Len property and
// len(array) to
// the compact, foldable Semantic IR array.len operation without reconstructing
// member semantics from its source spelling.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md sections 29 and 65
//   - rules/mlir/semantic-ir/sec_semantic_ir_fixed_array_v1.md — "Array length"
//   - rules/compiler/compiler_known_members.md — §§ 34, 41(2A), 41(7)
//   - rules/mlir/packages/sec-mlir-dialect_package17.md — §65 whole-array observation without copying
func (fb *functionBuilder) buildFixedArrayLength(source ast.Expression, at lexer.Token, resultType TypeID) (builtValue, error) {
	receiverType, ok := fb.observedType(source)
	if !ok {
		return builtValue{}, fmt.Errorf("fixed-array Len receiver has no resolved type")
	}
	length, fixed := sema.FixedArrayLength(receiverType)
	if !fixed {
		if _, dynamic := sema.ResolveDynamicArrayPlan(receiverType); dynamic && fb.owner.lowersDynamicArrays() {
			return fb.buildDynamicArrayLength(source, at)
		}
		return builtValue{}, fb.unsupported("non-fixed array Len", at)
	}
	if fb.owner.lowersOwnership() && !fb.owner.triviallyDestructible(receiverType) {
		if _, binding := source.(*ast.Identifier); !binding {
			_, literal := source.(*ast.ArrayLiteral)
			if !isFreshOwner(source) && !literal {
				return builtValue{}, fb.unsupported("owned fixed-array temporary observation cleanup (P17-40)", at)
			}
			// The fresh array is still evaluated and lives to the end of the
			// full expression; its length is the exact fixed count.
			array, err := fb.buildExpr(source, 0)
			if err != nil {
				return builtValue{}, err
			}
			fb.holdTemporary(array, receiverType, at)
		}
		// Sema proved this stable binding available. Fixed length is a pure
		// observation, so neither load nor copy a non-trivial owned array.
		return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(length), Location: location(at)}, resultType), nil
	}
	if holder, ok := source.(*ast.Identifier); ok {
		if typ, known := fb.owner.analyzer.ResolvedTypeOf(holder); known && typ.Kind == sema.ReferenceType {
			// The length is part of the referent's type; nothing is read.
			return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(length), Location: location(at)}, resultType), nil
		}
	}
	arrayType, err := fb.owner.internType(receiverType)
	if err != nil {
		return builtValue{}, err
	}
	receiver, err := fb.buildObservedValue(source, arrayType)
	if err != nil {
		return builtValue{}, err
	}
	if receiver.typ != arrayType {
		return builtValue{}, fmt.Errorf("fixed-array Len receiver type mismatch")
	}
	return fb.result(Operation{
		Kind: OpArrayLength, Operands: []ValueID{receiver.id},
		ArrayLength: length.String(), Location: location(at),
	}, resultType), nil
}

// buildArrayIndexRead implements
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 42, 48, 71, and
// 73. The array expression is evaluated first and the index second, each
// exactly once. Runtime checks branch through one canonical predicate;
// proven-safe reads carry Sema's explicit proof and emit no failure path.
func (fb *functionBuilder) buildArrayIndexRead(expr *ast.IndexExpression, resultType TypeID) (builtValue, error) {
	plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(expr)
	if !ok || plan.UseKind != sema.ArrayIndexRead {
		return builtValue{}, fb.unsupported("unresolved or non-read fixed-array index", expr.Token)
	}
	if plan.Action != sema.ArrayTransferCopyTrivial {
		return builtValue{}, fb.unsupported("non-trivial fixed-array element read", expr.Token)
	}
	arrayType, err := fb.owner.internType(plan.ArrayType)
	if err != nil {
		return builtValue{}, err
	}
	indexType, err := fb.owner.internType(plan.IndexType)
	if err != nil {
		return builtValue{}, err
	}
	array, err := fb.buildExpr(expr.Left, arrayType)
	if err != nil {
		return builtValue{}, err
	}
	index, err := fb.buildExpr(expr.Index, indexType)
	if err != nil {
		return builtValue{}, err
	}
	if array.typ != arrayType || index.typ != indexType {
		return builtValue{}, fmt.Errorf("fixed-array index operand type mismatch")
	}
	array = fb.readArrayCarrier(array, expr.Token)

	op := Operation{
		Kind: OpArrayExtract, Operands: []ValueID{array.id, index.id},
		ArrayActions: []ArrayTransferAction{ArrayActionCopyTrivial}, Location: location(expr.Token),
	}
	if plan.CheckKind == sema.ArrayIndexProvenSafe {
		proof, proofOK := semanticArrayIndexProof(plan.ProofKind)
		if !proofOK || plan.FailureMode != sema.ArrayIndexFailureNone {
			return builtValue{}, fmt.Errorf("invalid proven-safe fixed-array index plan")
		}
		op.ArrayCheckKind = ArrayIndexProvenSafe
		op.ArrayProofKind = proof
		return fb.result(op, resultType), nil
	}
	point, routed := fb.failurePoint(expr)
	routed = routed && plan.FailureMode == sema.ArrayIndexFailureFallible
	if plan.CheckKind != sema.ArrayIndexRuntimeCheck || (plan.FailureMode != sema.ArrayIndexFailureOrdinary && !routed) {
		return builtValue{}, fb.unsupported("non-ordinary fixed-array index failure mode", expr.Token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	predicate := fb.result(Operation{
		Kind: OpArrayIndexInBounds, Operands: []ValueID{array.id, index.id},
		ArrayIndexSigned: plan.IndexSigned, Location: location(expr.Token),
	}, boolType)
	success := fb.newBlock()
	failure := fb.newBlock()
	fb.emit(Operation{
		Kind: OpCondBranch, Operands: []ValueID{predicate.id},
		Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: location(expr.Token),
	})
	fb.current = failure
	if routed {
		errorValue, err := fb.outOfBoundsError(point.ErrorType, expr.Token)
		if err != nil {
			return builtValue{}, err
		}
		fb.routeFailure(expr, errorValue, location(expr.Token))
	} else {
		fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: location(expr.Token)})
	}
	fb.current = success
	op.ArrayCheckKind = ArrayIndexRuntimeCheck
	op.ArrayProofKind = ArrayIndexProofGuarded
	op.ArrayGuard = predicate.id
	return fb.result(op, resultType), nil
}

// semanticArrayIndexProof maps Sema's detailed proof provenance into the
// currently maintained Semantic IR proof categories. Assertion provenance is
// preserved as the existing general analysis category until semantic-ir.panic
// introduces its dedicated assertion representation.
//
// Rules:
//   - rules/errors/panic.md — § 15.6 "Assertion refinement"
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 32, 36 "Bounds proofs", "Proof provenance"
func semanticArrayIndexProof(proof sema.ArrayIndexProofKind) (ArrayIndexProofKind, bool) {
	switch proof {
	case sema.ArrayIndexProofConstant:
		return ArrayIndexProofConstant, true
	case sema.ArrayIndexProofRange:
		return ArrayIndexProofRange, true
	case sema.ArrayIndexProofBranch:
		return ArrayIndexProofBranch, true
	case sema.ArrayIndexProofContract:
		return ArrayIndexProofContract, true
	case sema.ArrayIndexProofAssertion, sema.ArrayIndexProofOther:
		return ArrayIndexProofAnalysis, true
	default:
		return "", false
	}
}

func (fb *functionBuilder) buildStructLiteral(expr *ast.StructLiteral, plan sema.ResolvedStructLiteralPlan, resultType TypeID) (builtValue, error) {
	definition, ok := fb.owner.structDefinition(resultType)
	if !ok || len(definition.Fields) != len(plan.FinalFields) || !plan.FullyInitialized {
		return builtValue{}, fb.unsupported("struct construction without complete definition/plan", expr.Token)
	}
	explicit := map[int]builtValue{}
	explicitExpressions := map[int]ast.Expression{}
	spread := map[int][]builtValue{}
	depth := len(fb.prepared)
	defer fb.takePrepared(depth)
	for _, entry := range plan.Entries {
		switch entry.Kind {
		case sema.StructEntryExplicit:
			fieldType := definition.Fields[entry.FieldID].Type
			value, err := fb.buildExpr(entry.Expression, fieldType)
			if err != nil {
				return builtValue{}, err
			}
			fb.prepareOperand(value, plan.FinalFields[entry.FieldID].FieldType, expressionToken(entry.Expression))
			explicit[entry.SourceIndex] = value
			explicitExpressions[entry.SourceIndex] = entry.Expression
		case sema.StructEntrySpread:
			source, err := fb.buildExpr(entry.Expression, resultType)
			if err != nil {
				return builtValue{}, err
			}
			op := Operation{Kind: OpStructSpreadFields, Operands: []ValueID{source.id}, Location: locationFromExpression(entry.Expression)}
			values := make([]builtValue, len(definition.Fields))
			for index, field := range definition.Fields {
				if fb.owner.copyClassificationOf(plan.FinalFields[index].FieldType) != sema.CopyTrivial {
					return builtValue{}, fb.unsupported("non-trivial struct spread", expressionToken(entry.Expression))
				}
				value := fb.newValue(field.Type, OwnershipImmediate, op.Location)
				op.Results = append(op.Results, value)
				op.StructActions = append(op.StructActions, StructActionCopyTrivial)
				values[index] = builtValue{id: value.ID, typ: value.Type}
			}
			fb.emit(op)
			spread[entry.SourceIndex] = values
		}
	}
	op := Operation{Kind: OpStructConstruct, Location: location(expr.Token)}
	if definition.Overlapping {
		return fb.buildForeignUnionLiteral(plan, explicit, resultType, op.Location)
	}
	for index, field := range plan.FinalFields {
		var value builtValue
		var err error
		switch field.SourceKind {
		case sema.StructFieldSourceExplicit:
			value = explicit[field.SourceEntryIndex]
			op.StructOrigins = append(op.StructOrigins, StructOriginExplicit)
		case sema.StructFieldSourceSpread:
			value = spread[field.SourceEntryIndex][field.SpreadFieldID]
			op.StructOrigins = append(op.StructOrigins, StructOriginSpread)
		case sema.StructFieldSourceDefault:
			if field.DefaultExpression != nil {
				// MD-136 T07: an omitted Arena-bearing field from its analyzed default.
				var fieldType TypeID
				if fieldType, err = fb.owner.internType(field.FieldType); err == nil {
					value, err = fb.buildExpr(field.DefaultExpression, fieldType)
				}
			} else {
				value, err = fb.buildResolvedDefault(field.FieldType, field.Default, location(expr.Token))
			}
			if err != nil {
				return builtValue{}, err
			}
			fb.markDefaultOrigin(value.id, DefaultContextOmittedField, field.Default.Kind)
			op.StructOrigins = append(op.StructOrigins, StructOriginDefault)
		default:
			return builtValue{}, fmt.Errorf("struct field %d has no resolved source", index)
		}
		action, ok := semanticStructAction(field.Action)
		// A template's move of an unknown parameter is a trivial copy for a
		// trivially copyable concrete argument (monomorphization.md § 11.2).
		if ok && action == StructActionMove && len(fb.owner.substitution) != 0 && fb.owner.concreteTriviallyCopyable(field.FieldType) {
			action = StructActionCopyTrivial
		}
		// An implicit move of an owned local (`Pair { left: handle }`) was
		// built as own.move with its cancellation, so the field takes the
		// fresh value directly, exactly as for `<-handle`.
		if ok && action == StructActionMove && field.SourceKind == sema.StructFieldSourceExplicit && fb.ownedArgumentLowerable(explicitExpressions[field.SourceEntryIndex]) {
			action = StructActionConstructDirect
		}
		if !ok || action != StructActionConstructDirect && action != StructActionCopyTrivial {
			return builtValue{}, fb.unsupported("non-trivial struct field action "+string(field.Action), expr.Token)
		}
		op.Operands = append(op.Operands, value.id)
		op.StructActions = append(op.StructActions, action)
	}
	return fb.checkConstruction(expr, fb.result(op, resultType))
}

func semanticStructAction(action sema.ResolvedStructFieldAction) (StructFieldAction, bool) {
	switch action {
	case sema.StructFieldConstructDirect:
		return StructActionConstructDirect, true
	case sema.StructFieldCopyTrivial:
		return StructActionCopyTrivial, true
	case sema.StructFieldMove:
		return StructActionMove, true
	default:
		return "", false
	}
}

func (b *builder) unionDefinition(typeID TypeID) (UnionDefinition, bool) {
	for _, definition := range b.module.Unions {
		if definition.TypeID == typeID {
			return definition, true
		}
	}
	return UnionDefinition{}, false
}

func (b *builder) structDefinition(typeID TypeID) (StructDefinition, bool) {
	for _, definition := range b.module.Structs {
		if definition.TypeID == typeID {
			return definition, true
		}
	}
	return StructDefinition{}, false
}

func (b *builder) enumDefinition(typeID TypeID) (EnumDefinition, bool) {
	for _, definition := range b.module.Enums {
		if definition.TypeID == typeID {
			return definition, true
		}
	}
	return EnumDefinition{}, false
}

func enumCaseIDByName(definition EnumDefinition, name string) (EnumCaseID, bool) {
	for _, enumCase := range definition.Cases {
		if enumCase.Name == name {
			return enumCase.ID, true
		}
	}
	return 0, false
}

// resultLiteral reports `Ok(...)` or `Err(...)`, which takes its Result type
// from where it is written.
// Rules: rules/errors/errorhandling.md — § 5; rules/types/types.md — § 17.5.
func resultLiteral(value ast.Expression) bool {
	switch value.(type) {
	case *ast.OkExpression, *ast.ErrExpression:
		return true
	}
	return false
}

func (fb *functionBuilder) buildResultConstructor(value ast.Expression, resultType TypeID, okResult bool, loc Location) (builtValue, error) {
	typ, exists := fb.owner.module.Types.Lookup(resultType)
	if !exists || typ.Kind != TypeResult {
		return builtValue{}, fb.unsupported("Result constructor without expected Result type", expressionToken(value))
	}
	payloadType := typ.Error
	kind := OpResultErr
	if okResult {
		payloadType, kind = typ.Success, OpResultOk
	}
	op := Operation{Kind: kind, Location: loc}
	if value != nil {
		payload, err := fb.buildExpr(value, payloadType)
		if err != nil {
			return builtValue{}, err
		}
		op.Operands = []ValueID{payload.id}
	} else if !fb.owner.isVoidType(payloadType) {
		return builtValue{}, fb.unsupported("empty non-void Result constructor", lexer.Token{})
	}
	return fb.result(op, resultType), nil
}

func (b *builder) isVoidType(id TypeID) bool {
	t, ok := b.module.Types.Lookup(id)
	return ok && t.Kind == TypeVoid
}

func (fb *functionBuilder) buildTryExpression(expr *ast.TryExpression) (builtValue, error) {
	resolved, ok := fb.owner.analyzer.ResolvedTryOf(expr)
	if !ok {
		return builtValue{}, fb.unsupported("unresolved try expression", expr.Token)
	}
	switch resolved.Kind {
	case sema.ResolvedTryArithmeticPropagation:
		if len(expr.Handlers) != 0 {
			return builtValue{}, fb.unsupported("handled arithmetic try", expr.Token)
		}
		previous := fb.propagatingTry
		fb.propagatingTry = expr.Token
		value, err := fb.buildResolvedOperatorWithFailure(expr.Expression, &resolved, nil)
		fb.propagatingTry = previous
		return value, err
	case sema.ResolvedTryResultPropagation:
		if fb.owner.maxPackage < 10 {
			return builtValue{}, fb.unsupported("Result try propagation", expr.Token)
		}
		return fb.buildResultPropagation(expr, resolved)
	case sema.ResolvedTryResultReturnForwarding:
		return builtValue{}, fb.unsupported("Result return-try forwarding outside its return boundary", expr.Token)
	case sema.ResolvedTryHandledResult:
		if fb.owner.maxPackage < 10 {
			return builtValue{}, fb.unsupported("handled Result try", expr.Token)
		}
		return fb.buildHandledResult(expr)
	case sema.ResolvedTryHandledArithmetic:
		if fb.owner.maxPackage < 10 {
			return builtValue{}, fb.unsupported("handled arithmetic try", expr.Token)
		}
		return fb.buildResolvedOperatorWithFailure(expr.Expression, nil, expr)
	case sema.ResolvedTryBoundsPropagation, sema.ResolvedTryHandledBounds:
		return fb.buildBoundsTryExpression(expr, resolved)
	case sema.ResolvedTryOptionPropagation, sema.ResolvedTryHandledOption:
		if fb.owner.maxPackage < 12 {
			return builtValue{}, fb.unsupported("Option try", expr.Token)
		}
		return fb.buildOptionTry(expr, resolved)
	case sema.ResolvedTryFailureSetPropagation, sema.ResolvedTryHandledFailureSet:
		return fb.buildFailureSetTry(expr, resolved)
	case sema.ResolvedTryInfallibleLiteral:
		// rules/errors/errorhandling.md §9 Amendment MD-137: the literal
		// has only its success path; no failure edge exists to lower.
		return fb.buildExpr(expr.Expression, 0)
	default:
		return builtValue{}, fb.unsupported("handled try expression", expr.Token)
	}
}

// buildBoundsTryExpression lowers one Sema-resolved fixed-array check to typed
// IndexError.OutOfBounds flow without a panic endpoint. Rules:
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 50-54.
func (fb *functionBuilder) buildBoundsTryExpression(expr *ast.TryExpression, resolved sema.ResolvedTry) (builtValue, error) {
	indexExpr, ok := expr.Expression.(*ast.IndexExpression)
	if !ok {
		return builtValue{}, fb.unsupported("bounds try without index expression", expr.Token)
	}
	plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(indexExpr)
	if !ok || plan.CheckKind != sema.ArrayIndexRuntimeCheck || plan.FailureMode != sema.ArrayIndexFailureFallible || plan.Action != sema.ArrayTransferCopyTrivial {
		return builtValue{}, fb.unsupported("non-runtime fallible fixed-array index", expr.Token)
	}
	arrayType, err := fb.owner.internType(plan.ArrayType)
	if err != nil {
		return builtValue{}, err
	}
	indexType, err := fb.owner.internType(plan.IndexType)
	if err != nil {
		return builtValue{}, err
	}
	elementType, err := fb.owner.internType(plan.ElementType)
	if err != nil {
		return builtValue{}, err
	}
	array, err := fb.buildExpr(indexExpr.Left, arrayType)
	if err != nil {
		return builtValue{}, err
	}
	index, err := fb.buildExpr(indexExpr.Index, indexType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	predicate := fb.result(Operation{Kind: OpArrayIndexInBounds, Operands: []ValueID{array.id, index.id}, ArrayIndexSigned: plan.IndexSigned, Location: location(indexExpr.Token)}, boolType)
	successBlock, errorBlock := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{predicate.id}, Successors: []BranchTarget{{Block: successBlock.ID}, {Block: errorBlock.ID}}, Location: location(expr.Token)})
	fb.current = successBlock
	successValue := fb.result(Operation{Kind: OpArrayExtract, Operands: []ValueID{array.id, index.id}, ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: predicate.id, ArrayActions: []ArrayTransferAction{ArrayActionCopyTrivial}, Location: location(indexExpr.Token)}, elementType)

	errorType, err := fb.owner.internType(resolved.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.enumDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("IndexError enum definition", expr.Token)
	}
	caseID, ok := enumCaseIDByName(definition, "OutOfBounds")
	if !ok {
		return builtValue{}, fb.unsupported("IndexError.OutOfBounds", expr.Token)
	}
	fb.current = errorBlock
	errorValue := fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: location(expr.Token)}, errorType)
	if resolved.Kind == sema.ResolvedTryHandledBounds {
		plan, ok := fb.owner.analyzer.ResolvedTryPlanOf(expr)
		if !ok || !lowerableTryPlan(plan) {
			return builtValue{}, fb.unsupported("unresolved bounds handlers", expr.Token)
		}
		return fb.buildLocalTryHandlers(expr, plan, successBlock, successValue, errorBlock, errorValue)
	}
	if resolved.TestBoundary {
		if err := fb.failAtTestBoundary(errorValue, Operation{Location: location(expr.Token)}); err != nil {
			return builtValue{}, err
		}
		fb.current = successBlock
		return successValue, nil
	}
	enclosingResult, err := fb.enclosingResult(resolved.EnclosingResultType)
	if err != nil {
		return builtValue{}, err
	}
	propagated, err := fb.propagatedErr(errorValue, enclosingResult, expr.Token)
	if err != nil {
		return builtValue{}, err
	}
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: location(expr.Token)})
	fb.current = successBlock
	return successValue, nil
}

// lowerableTryPlan accepts exhaustive plans and partial plans whose unmatched
// failures propagate.
// Rules: rules/errors/errorhandling.md — §16, §19, §21.1, §35.
func lowerableTryPlan(plan sema.ResolvedTryPlan) bool {
	return plan.Exhaustive || plan.ResidualPropagates
}

func (fb *functionBuilder) buildHandledResult(expr *ast.TryExpression) (builtValue, error) {
	plan, ok := fb.owner.analyzer.ResolvedTryPlanOf(expr)
	if !ok || !lowerableTryPlan(plan) {
		return builtValue{}, fb.unsupported("unresolved or non-exhaustive Result handler plan", expr.Token)
	}
	resultValue, err := fb.buildTryOperand(expr.Expression)
	if err != nil {
		return builtValue{}, err
	}
	resultType, ok := fb.owner.module.Types.Lookup(resultValue.typ)
	if !ok || resultType.Kind != TypeResult {
		return builtValue{}, fb.unsupported("handled try operand without Semantic IR Result type", expr.Token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	isErr := fb.result(Operation{Kind: OpResultIsErr, Operands: []ValueID{resultValue.id}, Location: location(expr.Token)}, boolType)
	errorBlock, successBlock := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{isErr.id}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: location(expr.Token)})

	fb.current = errorBlock
	errorValue := fb.result(Operation{Kind: OpResultUnwrapErr, Operands: []ValueID{resultValue.id}, Location: location(expr.Token)}, resultType.Error)
	fb.current = successBlock
	successValue := builtValue{typ: resultType.Success}
	if !fb.owner.isVoidType(resultType.Success) {
		successValue = fb.unwrapOk(resultValue, resultType.Success, location(expr.Token))
	}
	return fb.buildLocalTryHandlers(expr, plan, successBlock, successValue, errorBlock, errorValue)
}

// buildTryResidualPropagation returns the unmatched error through the
// enclosing Result, widened when that channel is the open root.
// Rules: rules/errors/errorhandling.md — §§ 12.1, 16.
func (fb *functionBuilder) buildTryResidualPropagation(expr *ast.TryExpression, plan sema.ResolvedTryPlan, errorValue builtValue) error {
	if plan.ResidualTestBoundary {
		// errorhandling.md § 41: an unhandled Err fails the test invocation.
		return fb.failAtTestBoundary(errorValue, Operation{TryHandlerKind: TryHandlerResidual, TryHandlerIndex: -1, TryResidualPropagates: true, Location: location(expr.Token)})
	}
	enclosing, err := fb.enclosingResult(plan.EnclosingResultType)
	if err != nil {
		return err
	}
	if _, _, isOption := fb.optionVariants(enclosing); isOption {
		// rules/errors/errorhandling.md §§12.2, 16: None left unhandled by
		// guarded handlers leaves through the compatible Option return.
		return fb.returnOptionNone(enclosing, Operation{TryHandlerKind: TryHandlerResidual, TryHandlerIndex: -1, TryResidualPropagates: true, Location: location(expr.Token)})
	}
	propagated, err := fb.propagatedErr(errorValue, enclosing, expr.Token)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, TryHandlerKind: TryHandlerResidual, TryHandlerIndex: -1, TryResidualPropagates: true, Location: location(expr.Token)})
	fb.current = nil
	return nil
}

func (fb *functionBuilder) buildTryHandler(expr *ast.TryExpression, plan sema.ResolvedTryHandler, input builtValue, selected matchErrorArm, merge *Block, exhaustive bool, residual bool, guardFalse *Block) error {
	if plan.SourceIndex < 0 || plan.SourceIndex >= len(expr.Handlers) {
		return fb.unsupported("invalid resolved try handler source index", expr.Token)
	}
	handler := expr.Handlers[plan.SourceIndex]
	kind := semanticTryHandlerKind(plan.PatternKind)
	// An owned error is the handler's to end: a binding takes it or its payload,
	// otherwise it lives through the handler like a match subject an arm leaves
	// (destruction.md § 8(8); errorhandling.md § 20).
	errorSema, ownedError := fb.ownedTryError(expr, input)
	protected := input
	// A guarded handler that moves an owned payload gives its guard a
	// candidate read of the payload and moves it only on a true guard, so a
	// false guard leaves the error whole for the next handler (errorhandling.md
	// § 19; flowcontrol_match.md § 17).
	bindingMoves, err := fb.tryBindingMoves(handler, plan)
	if err != nil {
		return err
	}
	guardedMove := ownedError && plan.Guarded && plan.ErrorPayload && bindingMoves
	if guardedMove {
		candidate, err := fb.tryGuardCandidate(handler, plan, selected)
		if err != nil {
			return err
		}
		input = candidate
	} else {
		restoreFields, err := fb.bindTryHandlerPayload(handler, plan, &input, selected)
		if err != nil {
			return err
		}
		defer restoreFields()
	}
	armDepth := len(fb.armTemporaries)
	defer func() { fb.armTemporaries = fb.armTemporaries[:armDepth] }()
	ownedScopes := len(fb.cleanupScopes)
	defer func() { fb.cleanupScopes = fb.cleanupScopes[:ownedScopes] }()
	// The handler takes responsibility for an owned error once it is selected:
	// at once without a guard, and only on a true guard otherwise, so a false
	// guard hands the untouched error to the next handler (errorhandling.md
	// § 19; destruction.md § 8(8)).
	takeOwnedError := func() error {
		if !ownedError {
			return nil
		}
		if registration, owned := fb.ownedCleanupHandlerBindingOf(handler); owned {
			if err := fb.trackOwned(handler.Token, registration, input, registration.Place.Type); err != nil {
				return err
			}
			fb.cleanupScopes = append(fb.cleanupScopes, registration.Scope)
		} else if !plan.ErrorPayload || !bindingMoves {
			fb.holdArmTemporary(protected, errorSema, handler.Token)
		}
		return nil
	}
	if !plan.Guarded {
		if err := takeOwnedError(); err != nil {
			return err
		}
	}
	leaveHandler := func() error {
		fb.runScopeCleanup(sema.CleanupExitFallthrough, handler.Token)
		return fb.endArmTemporaries(armDepth)
	}
	previous, hadBinding := binding{}, false
	var bindingID sema.BindingID
	if identifier := tryHandlerPatternIdentifier(handler); identifier != nil && identifier.Value != "_" {
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(identifier)
		if !ok {
			return fmt.Errorf("try handler binding %s has no resolved identity", identifier.Value)
		}
		bindingID = fact.ID
		previous, hadBinding = fb.bindings[bindingID]
		fb.bindings[bindingID] = binding{value: input.id, typ: input.typ}
		defer func() {
			if hadBinding {
				fb.bindings[bindingID] = previous
			} else {
				delete(fb.bindings, bindingID)
			}
		}()
	}

	metadata := Operation{TryHandlerKind: kind, TryHandlerIndex: plan.SourceIndex, TryHandlerExhaustive: exhaustive, TryHandlerGuarded: plan.Guarded, TryResidualPropagates: residual, Variant: plan.Variant, Location: location(handler.Token)}
	// rules/errors/errorhandling.md §19: the guard runs after the pattern
	// matched, with the binding in scope; false continues with the next
	// handler.
	if plan.Guarded {
		if handler.Guard == nil || guardFalse == nil {
			return fb.unsupported("guarded try handler without a continuation", handler.Token)
		}
		guard, err := fb.buildCondition(handler.Guard)
		if err != nil {
			return err
		}
		body := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: guardFalse.ID}}, Location: location(handler.Token)})
		fb.current = body
		if guardedMove {
			meta := Operation{TryHandlerKind: TryHandlerErrVariant, TryHandlerIndex: plan.SourceIndex, Variant: plan.Variant, Location: location(handler.Token)}
			payload, err := fb.unionVariantPayload(selected.value, selected.variant, plan.BindingType, UnionPayloadMove, meta, handler.Token)
			if err != nil {
				return err
			}
			input = payload
			if bindingID != 0 {
				fb.bindings[bindingID] = binding{value: input.id, typ: input.typ}
			}
		}
		if err := takeOwnedError(); err != nil {
			return err
		}
	}
	if handler.ReturnBody != nil {
		return fb.buildTryHandlerReturn(handler.ReturnBody, metadata)
	}
	if handler.BlockBody != nil {
		statements := handler.BlockBody.Statements
		// rules/errors/errorhandling.md §21.1: a value-producing handler
		// block yields its final expression as the recovery value.
		if plan.BlockValue && len(statements) > 0 {
			final, ok := statements[len(statements)-1].(*ast.ExpressionStatement)
			if !ok || final.Expression == nil {
				return fb.unsupported("block recovery value without a final expression", handler.Token)
			}
			popScope := fb.enterBuildScope(handler.BlockBody)
			defer popScope()
			if err := fb.buildStatements(statements[:len(statements)-1]); err != nil {
				return err
			}
			if fb.current == nil {
				return nil
			}
			value, err := fb.buildExpr(final.Expression, mergeParameterType(merge, input.typ))
			if err != nil {
				return err
			}
			// The recovery value is built first; leaving the block then runs
			// its owned-value cleanup (P17-42).
			fb.runScopeCleanup(sema.CleanupExitFallthrough, handler.BlockBody.Token)
			if err := leaveHandler(); err != nil {
				return err
			}
			fb.branchToTryMerge(merge, value, metadata)
			return nil
		}
		if err := fb.buildScope(handler.BlockBody); err != nil {
			return err
		}
		if fb.current != nil {
			if err := leaveHandler(); err != nil {
				return err
			}
			fb.branchToTryMerge(merge, builtValue{typ: input.typ}, metadata)
		}
		return nil
	}
	if handler.Body == nil {
		return fb.unsupported("empty resolved try handler", handler.Token)
	}
	value, err := fb.buildExpr(handler.Body, mergeParameterType(merge, input.typ))
	if err != nil {
		return err
	}
	if err := leaveHandler(); err != nil {
		return err
	}
	fb.branchToTryMerge(merge, value, metadata)
	return nil
}

// ownedTryError reports the error a handler receives when it needs destruction,
// with its Sema type.
func (fb *functionBuilder) ownedTryError(expr *ast.TryExpression, input builtValue) (sema.Type, bool) {
	if !fb.owner.lowersOwnership() || input.id == 0 || trivialDestruction(fb.owner.module, input.typ) {
		return sema.Type{}, false
	}
	if fb.openError(input.typ) {
		// The handlers of a heterogeneous failure set receive the open root.
		return sema.Type{Name: "error", Kind: sema.ErrorRootType}, true
	}
	operand, typed := fb.owner.analyzer.ResolvedTypeOf(expr.Expression)
	if !typed || operand.Kind != sema.ResultType || len(operand.TypeArgs) != 2 {
		return sema.Type{}, false
	}
	return operand.TypeArgs[1], true
}

func (fb *functionBuilder) buildTryHandlerReturn(statement *ast.ReturnStatement, metadata Operation) error {
	block := fb.current
	if err := fb.buildReturn(statement); err != nil {
		return err
	}
	terminator := &block.Operations[len(block.Operations)-1]
	terminator.TryHandlerKind = metadata.TryHandlerKind
	terminator.TryHandlerIndex = metadata.TryHandlerIndex
	terminator.Variant = metadata.Variant
	return nil
}

func (fb *functionBuilder) branchToTryMerge(merge *Block, value builtValue, metadata Operation) {
	metadata.Kind = OpBranch
	metadata.Successors = []BranchTarget{{Block: merge.ID}}
	if len(merge.Parameters) != 0 {
		metadata.Successors[0].Arguments = []ValueID{value.id}
	}
	fb.emit(metadata)
	fb.current = nil
}

func mergeParameterType(merge *Block, fallback TypeID) TypeID {
	if len(merge.Parameters) != 0 {
		return merge.Parameters[0].Type
	}
	return fallback
}

// semanticTryHandlerKind maps the failure-only Sema handler plan to Semantic
// IR provenance; the implicit success edge is emitted separately.
//
// Rules:
//   - rules/errors/errorhandling.md — §§15–16 "Local try handlers" and partial handlers
//   - rules/compiler/semantic_ir.md — resolved try control flow
func semanticTryHandlerKind(kind sema.ResolvedTryHandlerPatternKind) TryHandlerKind {
	switch kind {
	case sema.TryHandlerErrCatchAll:
		return TryHandlerErrCatchAll
	case sema.TryHandlerOptionNone:
		return TryHandlerNone
	default:
		return TryHandlerErrVariant
	}
}

// tryHandlerPatternIdentifier returns the source binding for a resolved Err
// handler. Success patterns are forbidden before Semantic IR construction.
//
// Rules:
//   - rules/errors/errorhandling.md — §§15.1 and 17
//   - rules/compiler/semantic_ir.md — source binding identity
func tryHandlerPatternIdentifier(handler *ast.TryHandler) *ast.Identifier {
	if handler == nil {
		return nil
	}
	// A structured MD-029 pattern binds only through its payload pattern,
	// `Err(E.Variant(binding))`; a contextual `.Variant` is no binding.
	if pattern := handler.ErrPattern; pattern != nil {
		if pattern.ErrorPayload != nil && pattern.ErrorPayload.Binding != nil {
			return pattern.ErrorPayload.Binding.Name
		}
		return nil
	}
	switch pattern := handler.Pattern.(type) {
	case *ast.ErrExpression:
		identifier, _ := pattern.Value.(*ast.Identifier)
		return identifier
	default:
		return nil
	}
}

func (fb *functionBuilder) buildResultPropagation(expr *ast.TryExpression, resolved sema.ResolvedTry) (builtValue, error) {
	resultValue, err := fb.buildTryOperand(expr.Expression)
	if err != nil {
		return builtValue{}, err
	}
	resultType, ok := fb.owner.module.Types.Lookup(resultValue.typ)
	if !ok || resultType.Kind != TypeResult {
		return builtValue{}, fb.unsupported("try operand without Semantic IR Result type", expr.Token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	isErr := fb.result(Operation{Kind: OpResultIsErr, Operands: []ValueID{resultValue.id}, Location: location(expr.Token)}, boolType)
	errorBlock, successBlock := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{isErr.id}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: location(expr.Token)})

	fb.current = errorBlock
	errorValue := fb.result(Operation{Kind: OpResultUnwrapErr, Operands: []ValueID{resultValue.id}, Location: location(expr.Token)}, resultType.Error)
	if resolved.TestBoundary {
		if err := fb.failAtTestBoundary(errorValue, Operation{Location: location(expr.Token)}); err != nil {
			return builtValue{}, err
		}
	} else {
		enclosingResult, err := fb.enclosingResult(resolved.EnclosingResultType)
		if err != nil {
			return builtValue{}, err
		}
		propagated, err := fb.propagatedErr(errorValue, enclosingResult, expr.Token)
		if err != nil {
			return builtValue{}, err
		}
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: location(expr.Token)})
	}

	fb.current = successBlock
	if fb.owner.isVoidType(resultType.Success) {
		return builtValue{typ: resultType.Success}, nil
	}
	return fb.unwrapOk(resultValue, resultType.Success, location(expr.Token)), nil
}

// buildResolvedOperator applies package capability gates before lowering a
// Sema-resolved operator into the current Semantic IR vocabulary.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Unsupported lowerings"
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 82-83, 103
func (fb *functionBuilder) buildResolvedOperator(expr ast.Expression) (builtValue, error) {
	if feature, deferred := fb.package14DeferredArrayOperator(expr); deferred {
		return builtValue{}, fb.unsupported(feature, expressionToken(expr))
	}
	return fb.buildResolvedOperatorWithFailure(expr, nil, nil)
}

// package14DeferredArrayOperator identifies source-valid fixed-array operators
// whose exact-once aggregate lowering is deliberately deferred beyond P14.
// The check consumes Sema's resolved operand types and does not reinterpret
// membership typing in the Semantic IR builder.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 82-83, 103
func (fb *functionBuilder) package14DeferredArrayOperator(expr ast.Expression) (string, bool) {
	if fb.owner.maxPackage < 14 {
		return "", false
	}
	infix, ok := expr.(*ast.InfixExpression)
	if !ok {
		return "", false
	}
	if infix.Operator == "in" || infix.Operator == "not in" {
		right, resolved := fb.owner.analyzer.ResolvedTypeOf(infix.Right)
		if _, array := sema.FixedArrayLength(right); resolved && array {
			return "fixed-array membership lowering", true
		}
	}
	return "", false
}

// semanticOperatorKind selects the Semantic IR operation for one
// Sema-resolved operator. Binary expressions and compound assignments share
// it, so `x op= y` lowers to exactly the operation of `x op y`.
//
// Rules:
//   - rules/foundations/operators.md — "Compound arithmetic failure"
//   - rules/foundations/operators.md — "Logical negation"
//   - rules/compiler/semantic_ir.md — § 58 "Arithmetic"
func semanticOperatorKind(resolved sema.ResolvedOperator, op *Operation) bool {
	if resolved.Decimal != nil {
		return decimalOperatorKind(resolved, op)
	}
	switch resolved.Kind {
	case sema.ResolvedBoolNot:
		op.Kind = OpBoolNot
	case sema.ResolvedIntegerUnaryPlus:
		op.Kind = OpIntUnaryPlus
	case sema.ResolvedIntegerNegateChecked:
		op.Kind = OpIntNegChecked
	case sema.ResolvedIntegerBitNot:
		op.Kind = OpIntBitNot
	case sema.ResolvedIntegerAddChecked:
		op.Kind, op.IntegerBinary = OpIntBinaryChecked, IntegerCheckedAdd
	case sema.ResolvedIntegerSubtractChecked:
		op.Kind, op.IntegerBinary = OpIntBinaryChecked, IntegerCheckedSubtract
	case sema.ResolvedIntegerMultiplyChecked:
		op.Kind, op.IntegerBinary = OpIntBinaryChecked, IntegerCheckedMultiply
	case sema.ResolvedIntegerDivideChecked:
		op.Kind, op.IntegerBinary = OpIntBinaryChecked, IntegerCheckedDivide
	case sema.ResolvedIntegerRemainderChecked:
		op.Kind, op.IntegerBinary = OpIntBinaryChecked, IntegerCheckedRemainder
	case sema.ResolvedIntegerBitAnd:
		op.Kind, op.IntegerBitwise = OpIntBitwise, IntegerBitwiseAnd
	case sema.ResolvedIntegerBitOr:
		op.Kind, op.IntegerBitwise = OpIntBitwise, IntegerBitwiseOr
	case sema.ResolvedIntegerBitXor:
		op.Kind, op.IntegerBitwise = OpIntBitwise, IntegerBitwiseXor
	case sema.ResolvedIntegerShiftLeftUnsignedChecked:
		op.Kind, op.IntegerShift = OpIntShiftChecked, IntegerShiftLeftUnsigned
	case sema.ResolvedIntegerShiftLeftSignedChecked:
		op.Kind, op.IntegerShift = OpIntShiftChecked, IntegerShiftLeftSigned
	case sema.ResolvedIntegerShiftRightUnsignedChecked:
		op.Kind, op.IntegerShift = OpIntShiftChecked, IntegerShiftRightUnsigned
	case sema.ResolvedIntegerShiftRightSignedChecked:
		op.Kind, op.IntegerShift = OpIntShiftChecked, IntegerShiftRightSigned
	case sema.ResolvedIntegerCompareEQ, sema.ResolvedCharacterCompareEQ:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareEQ
	case sema.ResolvedIntegerCompareNE, sema.ResolvedCharacterCompareNE:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareNE
	case sema.ResolvedIntegerCompareLT, sema.ResolvedCharacterCompareLT:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareLT
	case sema.ResolvedIntegerCompareLE, sema.ResolvedCharacterCompareLE:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareLE
	case sema.ResolvedIntegerCompareGT, sema.ResolvedCharacterCompareGT:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareGT
	case sema.ResolvedIntegerCompareGE, sema.ResolvedCharacterCompareGE:
		op.Kind, op.IntegerCompare = OpIntCompare, IntegerCompareGE
	case sema.ResolvedEnumCompareEQ:
		op.Kind, op.IntegerCompare = OpEnumCompare, IntegerCompareEQ
	case sema.ResolvedEnumCompareNE:
		op.Kind, op.IntegerCompare = OpEnumCompare, IntegerCompareNE
	case sema.ResolvedFloatNegate:
		op.Kind = OpFloatNeg
	case sema.ResolvedFloatAdd:
		op.Kind, op.FloatBinary = OpFloatBinary, FloatBinaryAdd
	case sema.ResolvedFloatSubtract:
		op.Kind, op.FloatBinary = OpFloatBinary, FloatBinarySub
	case sema.ResolvedFloatMultiply:
		op.Kind, op.FloatBinary = OpFloatBinary, FloatBinaryMul
	case sema.ResolvedFloatDivide:
		op.Kind, op.FloatBinary = OpFloatBinary, FloatBinaryDiv
	case sema.ResolvedFloatRemainder:
		op.Kind, op.FloatBinary = OpFloatBinary, FloatBinaryRem
	case sema.ResolvedFloatCompareEQ:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareEQ
	case sema.ResolvedFloatCompareNE:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareNE
	case sema.ResolvedFloatCompareLT:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareLT
	case sema.ResolvedFloatCompareLE:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareLE
	case sema.ResolvedFloatCompareGT:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareGT
	case sema.ResolvedFloatCompareGE:
		op.Kind, op.IntegerCompare = OpFloatCompare, IntegerCompareGE
	default:
		return false
	}
	return true
}

func (fb *functionBuilder) emitCheckedOperator(op Operation, resultType TypeID, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression, source ast.Expression) (builtValue, error) {
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	result := fb.newValue(resultType, OwnershipImmediate, op.Location)
	failed := fb.newValue(boolType, OwnershipImmediate, op.Location)
	reasonType := fb.owner.module.Types.Intern(Type{Kind: TypeArithmeticFailureReason, Name: "ArithmeticFailureReason"})
	reason := fb.newValue(reasonType, OwnershipImmediate, op.Location)
	op.Results = []Value{result, failed, reason}
	fb.emit(op)
	failure := fb.newBlock()
	success := fb.newBlock()
	failureReason := fb.newValue(reasonType, OwnershipImmediate, op.Location)
	failure.Parameters = []Value{failureReason}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID, Arguments: []ValueID{reason.ID}}, {Block: success.ID}}, Location: op.Location})
	fb.current = failure
	var localError builtValue
	if localTry != nil {
		plan, ok := fb.owner.analyzer.ResolvedTryPlanOf(localTry)
		if !ok || !lowerableTryPlan(plan) {
			return builtValue{}, fb.unsupported("unresolved or non-exhaustive arithmetic handler plan", localTry.Token)
		}
		errorType, err := fb.owner.internType(plan.ErrorType)
		if err != nil {
			return builtValue{}, err
		}
		localError = fb.result(Operation{Kind: OpArithmeticErrorFromReason, Operands: []ValueID{failureReason.ID}, Location: op.Location}, errorType)
	} else if point, routed := fb.failurePoint(source); routed && arithmeticTry == nil {
		// A checked operator inside a failure-set try fails into the try's
		// failure edge instead of panicking (runtime_checks.md "What try converts").
		errorType, err := fb.owner.internType(point.ErrorType)
		if err != nil {
			return builtValue{}, err
		}
		errorValue, err := fb.routedArithmeticError(point.ErrorType, errorType, failureReason.ID, expressionToken(source), op.Location)
		if err != nil {
			return builtValue{}, err
		}
		fb.routeFailure(source, errorValue, op.Location)
	} else if arithmeticTry == nil {
		fb.emit(Operation{Kind: OpArithmeticFailure, Operands: []ValueID{failureReason.ID}, FailureCategory: failureCategory(op), Operator: op.Operator, Location: op.Location})
	} else {
		errorType, err := fb.owner.internType(arithmeticTry.ErrorType)
		if err != nil {
			return builtValue{}, err
		}
		errorValue := fb.result(Operation{Kind: OpArithmeticErrorFromReason, Operands: []ValueID{failureReason.ID}, Location: op.Location}, errorType)
		if arithmeticTry.TestBoundary {
			fb.notePropagationReturn(op.Location)
			if err := fb.failAtTestBoundary(errorValue, Operation{Location: op.Location}); err != nil {
				return builtValue{}, err
			}
			fb.current = success
			return builtValue{id: result.ID, typ: result.Type}, nil
		}
		resultContainer, err := fb.enclosingResult(arithmeticTry.EnclosingResultType)
		if err != nil {
			return builtValue{}, err
		}
		errResult, err := fb.propagatedErr(errorValue, resultContainer, expressionToken(source))
		if err != nil {
			return builtValue{}, err
		}
		fb.notePropagationReturn(op.Location)
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{errResult.id}, Location: op.Location})
	}
	fb.current = success
	successValue := builtValue{id: result.ID, typ: result.Type}
	if localTry != nil {
		plan, _ := fb.owner.analyzer.ResolvedTryPlanOf(localTry)
		return fb.buildLocalTryHandlers(localTry, plan, success, successValue, failure, localError)
	}
	return successValue, nil
}

// failureCategory is the panic category of a checked operator; it equals the
// verifier's expectation by construction.
func failureCategory(op Operation) ArithmeticFailureCategory {
	return expectedFailureCategory(op)
}

func operatorSpelling(expr ast.Expression) string {
	switch expression := expr.(type) {
	case *ast.PrefixExpression:
		return expression.Operator
	case *ast.InfixExpression:
		return expression.Operator
	default:
		return ""
	}
}

func (fb *functionBuilder) result(op Operation, typ TypeID) builtValue {
	// P20 §§18,63–69: stamp policies at production, never in a consumer.
	if floatSemanticOperation(op.Kind) && op.FloatSemantics.SourceType == 0 {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, typ, op)
	}
	v := fb.newValue(typ, OwnershipImmediate, op.Location)
	op.Results = []Value{v}
	fb.emit(op)
	return builtValue{id: v.ID, typ: typ}
}
func (fb *functionBuilder) emit(op Operation) {
	if op.Kind == OpReturn && len(fb.blockExpressions) > 0 && !fb.testExit {
		// grammar.md § 67A(5): inside a block expression every lowered
		// failure return propagates through the block result.
		fb.emitBlockFailureEdge(op)
		return
	}
	fb.leaveOnReturn(op)
	if op.Kind == OpStorageDeclare && len(fb.loops) > 0 {
		if fb.loopStorages == nil {
			fb.loopStorages = map[StorageID]bool{}
		}
		fb.loopStorages[op.Storage] = true
	}
	if endsEpochs(op.Kind) {
		fb.epochEndings++
	}
	fb.current.Operations = append(fb.current.Operations, op)
}
func (fb *functionBuilder) newValue(typ TypeID, own OwnershipClass, loc Location) Value {
	if isRawPointerType(fb.owner.module.Types, typ) {
		own = OwnershipRawPointer
	}
	v := Value{ID: fb.nextValue, Type: typ, Ownership: own, Location: loc}
	fb.nextValue++
	return v
}
func (fb *functionBuilder) newBlock() *Block {
	b := &Block{ID: fb.nextBlock}
	fb.nextBlock++
	fb.fn.Blocks = append(fb.fn.Blocks, b)
	return b
}

// moveBlockToEnd moves an already created block to the end of the layout;
// block identities are unchanged.
func (fb *functionBuilder) moveBlockToEnd(block *Block) {
	for index, candidate := range fb.fn.Blocks {
		if candidate == block {
			fb.fn.Blocks = append(append(fb.fn.Blocks[:index:index], fb.fn.Blocks[index+1:]...), block)
			return
		}
	}
}

func (fb *functionBuilder) unsupported(feature string, token lexer.Token) error {
	return &UnsupportedFeatureError{Feature: feature, Package: fb.owner.maxPackage, Location: location(token)}
}

// storageAllowed admits represented value holders without choosing physical
// storage; immutable string payloads are held for transactional append.
// Rules: rules/compiler/semantic_ir.md — §§17,31;
// rules/foundations/operators.md — §29.9(2).
func (fb *functionBuilder) storageAllowed(id TypeID) bool {
	t, ok := fb.owner.module.Types.Lookup(id)
	if !ok {
		return false
	}
	// A builtin string value is copy-trivial and immutable (P23 § 7), so its
	// storage holds a descriptor copy from the string-value package on.
	// MD-039 transactional append on a mutable holder stays an allocation
	// operation gated by its own producer.
	// Rules: rules/compiler/semantic_ir.md — §§17,31;
	// rules/foundations/operators.md — §29.9(2);
	// rules/mlir/packages/sec-mlir-dialect_package23.md — § 7.
	if t.Kind == TypeString {
		if t.Name == "string" && fb.owner.maxPackage >= stringValuePackage {
			return true
		}
		return fb.owner.maxPackage >= arenaLoweringPackage
	}
	if t.Kind == TypeNamed {
		return fb.storageAllowed(t.Base)
	}
	if t.Kind == TypeArray {
		// rules/mlir/packages/sec-mlir-dialect_package14.md sections 44-45:
		// only recursively copy-trivial, trivially destructible fixed-array
		// values enter P5 high-level storage. No physical layout is selected.
		return fb.owner.maxPackage >= 14 && fb.storageAllowed(t.Element)
	}
	if t.Kind == TypeUnion {
		definition, ok := fb.owner.unionDefinition(id)
		return ok && definition.CopyClassification == string(sema.CopyTrivial) && definition.TriviallyDestructible
	}
	if t.Kind == TypeStruct {
		definition, ok := fb.owner.structDefinition(id)
		return ok && definition.CopyClassification == string(sema.CopyTrivial) && definition.TriviallyDestructible
	}
	return t.Kind != TypeString && t.Kind != TypeVoid && t.Kind != TypeNever
}

// ownershipForParameter classifies parameter ownership at the package boundary.
// Package 14 may temporarily admit an owned non-trivial fixed-array parameter
// so its exact operation boundary can be diagnosed; buildFunction still rejects
// the function if the deferred parameter cleanup obligation remains.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package13.md — sections 83-86
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 88-89, 103
func ownershipForParameter(p sema.FunctionParameter, maxPackage uint8, lowersOwnership bool) (OwnershipClass, error) {
	if p.MutableRef || p.Type.Kind == sema.ReferenceType && p.Type.ReferenceMutable {
		return OwnershipMutableReference, nil
	}
	if p.Ref || p.Type.Kind == sema.ReferenceType {
		return OwnershipSharedReference, nil
	}
	switch p.Type.Kind {
	case sema.StringViewType:
		// MD-126: a view is a shared non-owning borrow holder.
		if maxPackage >= sliceLoweringPackage {
			return OwnershipSharedReference, nil
		}
	case sema.RawPtrType, sema.ForeignFunctionType:
		return OwnershipRawPointer, nil
	case sema.FunctionType:
		if maxPackage >= arenaLoweringPackage {
			return OwnershipImmediate, nil
		}
	case sema.StringType:
		// P23 § 7: an immutable string value is implicitly copyable without
		// allocation or cleanup (copy_move.md § 4.5).
		if maxPackage >= stringValuePackage && sema.IsStringValueType(p.Type) {
			return OwnershipImmediate, nil
		}
	case sema.BoolType, sema.IntType, sema.UintType, sema.FloatType, sema.DecimalType, sema.CharType, sema.RuneType, sema.EnumType:
		return OwnershipImmediate, nil
	case sema.RegisterType:
		// A detached register value is a trivially copyable bit layout
		// (MD-077 § 5).
		if maxPackage >= registerLoweringPackage {
			return OwnershipImmediate, nil
		}
	case sema.UnitDimensionType:
		// A copyable immutable value with no owned resource (MD-062 § 7(5));
		// it needs no cleanup, so it is immediate from the schema-13 package
		// that introduced UnitDimension values on.
		if maxPackage >= unitDimensionLoweringPackage {
			return OwnershipImmediate, nil
		}
	case sema.ArrayType:
		if maxPackage >= 14 && sema.CopyClassificationOf(p.Type) == sema.CopyTrivial && sema.TriviallyDestructible(p.Type) {
			return OwnershipImmediate, nil
		}
		if maxPackage >= 14 {
			return OwnershipOwned, nil
		}
	case sema.UnionType, sema.ResultType, sema.StructType, sema.ErrorRootType:
		if sema.CopyClassificationOf(p.Type) == sema.CopyTrivial && sema.TriviallyDestructible(p.Type) {
			return OwnershipImmediate, nil
		}
		// An owned by-value parameter is the callee's to destroy
		// (functions.md § 6; P17 owned-parameter registration).
		if lowersOwnership {
			return OwnershipOwned, nil
		}
	}
	return "", &UnsupportedFeatureError{Feature: "non-scalar parameter type " + p.Type.Name, Package: maxPackage}
}

// parseDecimal reads an exact decimal literal with no coefficient-width
// limit; parseDecimalFor fits it to a decimal type.
func parseDecimal(lexeme string) (DecimalConstant, error) {
	return parseDecimalFor(lexeme, 0)
}

// parseDecimalFor reads a decimal literal exactly as Sema does: the signed
// int32 scale its spelling implies, moved only to the closest exact legal
// scale whose coefficient fits bits (64 for decimal, 128 for decimal128, 0
// for no limit). Integer-form spellings (`0x10m`) have scale 0.
// Rules: rules/types/types.md — "Decimal scale" (MD-066 § 3(7));
// rules/memory/layout.md — § 19.
func parseDecimalFor(lexeme string, bits int) (DecimalConstant, error) {
	coefficient, scale := (*big.Int)(nil), int64(0)
	if integer, ok := ast.ParseIntegerFormNumericLiteralLexeme(lexeme); ok {
		coefficient = integer
	} else {
		digits, _ := ast.SplitNumericLiteralSuffix(lexeme)
		var parsed bool
		coefficient, scale, parsed = constant.DecimalLiteral(ast.NormalizeNumericLiteralLexeme(digits))
		if !parsed {
			return DecimalConstant{}, fmt.Errorf("invalid decimal %q", lexeme)
		}
	}
	fitted, legalScale, ok := constant.FitDecimal(coefficient, scale, bits)
	if !ok {
		return DecimalConstant{}, fmt.Errorf("decimal %q has no exact representation with a %d-bit coefficient and int32 scale", lexeme, bits)
	}
	return DecimalConstant{Coefficient: fitted, Scale: legalScale, Lexeme: lexeme}, nil
}

// decimalBits is the coefficient width of a decimal Semantic IR type.
func (fb *functionBuilder) decimalBits(typeID TypeID) int {
	resolved, _ := fb.owner.module.Types.Lookup(typeID)
	for depth := 0; resolved.Kind == TypeNamed && depth < 64; depth++ {
		resolved, _ = fb.owner.module.Types.Lookup(resolved.Base)
	}
	if resolved.Kind == TypeDecimal128 {
		return 128
	}
	return 64
}
func requestedModule(program *ast.Program, files []string) string {
	wanted := map[string]bool{}
	for _, f := range files {
		wanted[f] = true
	}
	result := ""
	for _, s := range program.Statements {
		if m, ok := s.(*ast.ModuleStatement); ok && (len(wanted) == 0 || wanted[m.Token.File]) {
			result = m.Path
		}
	}
	return result
}
func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
func location(t lexer.Token) Location                  { return Location{File: t.File, Line: t.Line, Column: t.Column} }
func locationFromExpression(e ast.Expression) Location { return location(expressionToken(e)) }

// expressionToken preserves the source anchor used for IR locations and
// implementation-capability diagnostics, including unsupported await nodes.
// Rules: rules/compiler/semantic_ir.md §16; rules/concurrency/await.md §60(2).
func expressionToken(e ast.Expression) lexer.Token {
	switch x := e.(type) {
	case *ast.LambdaExpression:
		return x.Token
	case *ast.AwaitExpression:
		return x.Token
	case *ast.Identifier:
		return x.Token
	case *ast.QuantityLiteral:
		return x.Token
	case *ast.IntegerLiteral:
		return x.Token
	case *ast.FloatLiteral:
		return x.Token
	case *ast.BooleanLiteral:
		return x.Token
	case *ast.StringLiteral:
		return x.Token
	case *ast.InterpolatedStringLiteral:
		return x.Token
	case *ast.CharLiteral:
		return x.Token
	case *ast.CallExpression:
		return x.Token
	case *ast.ConversionExpression:
		return x.Token
	case *ast.BitExtractionExpression:
		return x.Token
	case *ast.MemberExpression:
		return x.Token
	case *ast.StructLiteral:
		return x.Token
	case *ast.RefExpression:
		return x.Token
	case *ast.PrefixExpression:
		return x.Token
	case *ast.InfixExpression:
		return x.Token
	case *ast.AvailabilityExpression:
		return x.Token
	}
	return lexer.Token{}
}

// singleScalarValue extracts the exact Unicode scalar represented by a decoded
// character literal before it is emitted as a typed Semantic IR constant.
//
// Rules:
//   - rules/compiler/semantic_ir.md — §11 "Constants"
//   - rules/foundations/lexical_structure.md — §13 "Character literals"
func singleScalarValue(value string) (rune, bool) {
	runes := []rune(value)
	if len(runes) != 1 {
		return 0, false
	}
	return runes[0], true
}

// statementToken preserves a statement's own source anchor at CFG/lifetime and
// unsupported-lowering boundaries, including select preparation boundaries.
// Rules: rules/compiler/semantic_ir.md — §§6,80(11);
// rules/compiler/compiler_pipeline.md — §§32–34.
func statementToken(s ast.Statement) lexer.Token {
	switch x := s.(type) {
	case *ast.SelectStatement:
		return x.Token
	case *ast.LetStatement:
		return x.Token
	case *ast.LetGroupStatement:
		return x.Token
	case *ast.AssignmentStatement:
		return x.Token
	case *ast.ReturnStatement:
		return x.Token
	case *ast.AssertStatement:
		return x.Token
	case *ast.IfStatement:
		return x.Token
	case *ast.ExpressionStatement:
		return x.Token
	case *ast.UnsafeStatement:
		return x.Token
	case *ast.TryAssignmentStatement:
		return x.Token
	case *ast.DiscardStatement:
		// Sema keys a lifetime end that precedes an explicit discard by the
		// discard token (rules/tooling/diagnostics.md — § 22(5a)).
		return x.Token
	}
	return lexer.Token{}
}
func statementLocation(s ast.Statement) Location { return location(statementToken(s)) }

// declareImportedCallee adds, once, the signature-only declaration of a
// called function that another module of the assembled program defines
// (semantic_ir.md § 5(1)). Functions of this module, generic
// specializations and compiler-known callables need none. Free functions and
// the static and instance methods of imported types are declared from their
// declaration in the assembled program; a callable without one (such as a
// property accessor) stays an explicit boundary.
func (b *builder) declareImportedCallee(function sema.Function, site lexer.Token) error {
	if function.Module == b.module.Identity || function.Module == "" {
		return nil
	}
	if function.CompilerKnownID != "" && b.importedDeclarations[function.Token] == nil {
		// A source method that satisfies a compiler-known requirement (an
		// Iterator's Next) carries its identity and still has a declaration.
		return nil
	}
	id := functionID(function, b.module.Types)
	if b.importedBuilt[id] {
		return nil
	}
	decl := b.importedDeclarations[function.Token]
	if decl == nil {
		return &UnsupportedFeatureError{Feature: "call to imported callable " + string(id) + " without a module-level declaration", Package: b.maxPackage, Location: location(site)}
	}
	b.importedBuilt[id] = true
	// The declaration has no parameters for one call's extra C arguments.
	function.Parameters, function.CVariadicArguments = sema.DeclaredParameters(function), 0
	substitution := b.substitution
	b.substitution = nil
	defer func() { b.substitution = substitution }()
	return b.buildConcreteFunction(decl, function, nil)
}

// allocationKnowledgeOf reads Sema's canonical allocation knowledge of the
// callable declared at token (P19 § 130 demand-summary metadata). A
// declaration with several graph nodes (specializations) keeps the most
// conservative knowledge.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 77, 130;
// rules/memory/allocation.md — § 24.
func (b *builder) allocationKnowledgeOf(token lexer.Token) string {
	if b.allocationKnowledge == nil {
		b.allocationKnowledge = map[string]string{}
		rank := map[string]int{string(sema.AllocationFree): 1, string(sema.AllocationMayAllocate): 2, string(sema.AllocationUnknown): 3}
		for _, fact := range b.analyzer.CallGraph().AllocationFacts() {
			key := fmt.Sprintf("%s:%d:%d", fact.Declaration.File, fact.Declaration.Line, fact.Declaration.Column)
			if knowledge := string(fact.Knowledge); rank[knowledge] > rank[b.allocationKnowledge[key]] {
				b.allocationKnowledge[key] = knowledge
			}
		}
	}
	return b.allocationKnowledge[fmt.Sprintf("%s:%d:%d", token.File, token.Line, token.Column)]
}

// explicitStructLayout reports whether any MD-019 modifier was written.
// Rules: rules/declarations/struct.md — § 15A(1).
func explicitStructLayout(modifiers sema.StructLayoutModifiers) bool {
	if modifiers.Pack != nil || modifiers.MinAlign != nil {
		return true
	}
	for _, field := range modifiers.Fields {
		if field.MinAlign != nil || field.ByteOffset != nil {
			return true
		}
	}
	return false
}
