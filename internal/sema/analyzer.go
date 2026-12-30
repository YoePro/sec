// Frontend semantic validation coordinates declaration, ownership, borrow and
// continuing control-flow facts. Arena-specific domain/epoch owners live in
// analyzer_arena.go and analyzer_arena_flow.go; individual functions retain
// precise normative references where the represented domains meet.
// Rules: rules/compiler/compiler_analysis.md — §2(3–8);
// rules/corrections/applied/correction25-20260823.md — Part II traceability.
package sema

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/hardware"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/modules"
)

type Analyzer struct {
	recoveryAdmission map[recoveryAdmissionKey]bool
	// recoveredTypes and recoveredCalls are editor previews of quarantined
	// syntax; no analysis or lowering reads them.
	recoveredTypes  map[ast.Expression]Type
	recoveredCalls  map[*ast.CallExpression]RecoveredCallPreview
	matchArmFlows   map[*ast.MatchArm]ResolvedMatchArmFlow
	matchArmOrigins map[*ast.MatchArm]localReferenceOrigin
	// endsBeforeStore names the holders whose last use is the value of the
	// assignment being checked; true also covers their mutable borrows.
	endsBeforeStore map[string]bool
	// movedBorrows holds the borrows of a moved holder until its value has a new one.
	movedBorrows           map[string][]borrowRecord
	resolvedStatementFlows map[ast.Statement]ResolvedStatementFlow
	// structLayoutModifiers holds the validated MD-019 layout modifiers per
	// struct declaration identity (struct_layout_modifiers.go).
	structLayoutModifiers map[string]StructLayoutModifiers
	// layoutModifierFacts are the hover facts of validated modifiers.
	layoutModifierFacts map[sourceTokenKey]StructLayoutModifierFact
	// genericStructLayouts are the generic structs with generic-dependent
	// layout modifiers; structLayoutSpecializations their evaluated concrete
	// specializations (struct_layout_specialization.go).
	genericStructLayouts           map[string]genericStructLayout
	structLayoutSpecializations    map[genericInstanceKey]StructLayoutModifiers
	structLayoutModifiersValidated bool
	pendingLayoutSpecializations   []pendingLayoutSpecialization
	layoutSpecialization           *layoutSpecializationSite
	// fixedScaleMemberPlans are the MD-049 § 12(7) plans of T-producing
	// member calls on fixed-scale decimals (decimal_fixed_scale_members.go).
	fixedScaleMemberPlans map[*ast.CallExpression]FixedScaleMemberPlan
	// cteContext belongs to one cancellable compiler-work request, never Sec state.
	// Rules: rules/compiler/compile_time_evaluation.md §§53(6),57(1–3).
	cteContext          context.Context
	analysisCancellable bool
	hardwareContext     HardwareModuleContext
	hardwareFacts       hardware.Facts
	hardwareFactsValid  bool
	hardwareImports     map[string]map[string][]modules.ModuleIdentity // per-file hardware import scope for @address
	hardwareBindings    map[sourceTokenKey]ResolvedHardwareBinding
	cleanupIdentities   cleanupIdentityAllocator
	currentCleanupScope CleanupScopeID
	cleanupScopes       map[*ast.BlockStatement]CleanupScopeID
	cleanupDefers       map[*ast.DeferStatement]ResolvedDeferIdentity
	cleanupFlow         cleanupFlowState
	resolvedDeferPlans  map[*ast.DeferStatement]ResolvedDeferPlan
	// deferRequiredOwners are the locals a defer reaches through a reference.
	deferRequiredOwners map[BindingID]bool
	// availabilityEnds are the positions that end a value of each binding.
	availabilityEnds            map[BindingID][]AvailabilityEnd
	deferredResourceSites       map[CallableID]map[deferredResourceSiteKey]ResolvedDeferredResourceSite
	ownedCleanupInitializations map[*ast.LetStatement]ResolvedOwnedCleanupRegistration
	ownedCleanupMatchBindings   map[*ast.MatchArm]ResolvedOwnedCleanupRegistration
	matchArmScopes              map[*ast.MatchArm]*ast.BlockStatement
	optionBindingArms           map[*ast.IfStatement]*ast.MatchArm
	matchGuardPlaces            map[*ast.MatchArm]Place
	tryGuardPlaces              map[*ast.TryHandler]Place
	tryHandlerBindingNodes      map[*ast.TryHandler]*ast.Identifier
	loopAssignments             map[*ast.BlockStatement][]string
	dynamicArrayOwners          map[ast.Expression]DynamicArrayOwner
	temporaryFieldPlaces        map[*ast.MemberExpression]Place
	temporaryElementRoots       map[ast.Expression]Place
	allocationOperationPlans    map[*ast.CallExpression]ResolvedAllocationOperationPlan
	arenaOperationPlans         map[*ast.CallExpression]ResolvedArenaOperationPlan
	// arenaDefaultPlans holds the MD-136 default creations `Arena {}`.
	arenaDefaultPlans     map[*ast.StructLiteral]ResolvedArenaOperationPlan
	compactArenaDefaults  map[ast.Expression]CompactArenaDefaultPlan
	ownedFieldAssignments map[*ast.AssignmentStatement]CleanupPreviousValue
	// runtimeFieldReplacements holds the stored fields an assignment replaces
	// on only some paths; runtimeOwnershipExits the owners an exit ends on only
	// some paths (ownership.md § 21.3).
	runtimeFieldReplacements    map[*ast.AssignmentStatement]Place
	runtimeOwnershipExits       map[exitOwnerKey]exitOwner
	matchSubjectPlaces          map[*ast.MatchExpression]Place
	handlerScopes               map[*ast.TryHandler]*ast.BlockStatement
	ownedCleanupHandlerBindings map[*ast.TryHandler]ResolvedOwnedCleanupRegistration
	// ownedCleanupLoopBindings holds the per-iteration obligation of an owned
	// value an Iterator[T] loop yields, in the scope loopBindingScopes names.
	ownedCleanupLoopBindings map[*ast.ForStatement]ResolvedOwnedCleanupRegistration
	loopBindingScopes        map[*ast.ForStatement]*ast.BlockStatement
	ownedCleanupParameters   map[BindingID]ownedCleanupParameter
	// ownedPackScopes holds the scope that ends an owned type pack parameter;
	// each specialization registers its elements separately.
	ownedPackScopes map[BindingID]CleanupScopeID
	// changedOwners holds the parameters that a body writes or borrows mutably.
	changedOwners             map[BindingID]bool
	currentInitializer        *initializerState
	integerLiteralContexts    map[ast.Expression]Type
	returnedLambda            *ast.LambdaExpression
	unavailableAtLoopEntry    map[string]bool
	initializerFields         map[sourceTokenKey][]ResolvedInitializerField
	initializerDefaults       map[BindingID]bool
	ownedCleanupCancellations map[sourceTokenKey][]ResolvedOwnedCleanupCancellation
	ownedCleanupDeclarations  map[BindingID]*ast.LetStatement
	// ownedCleanupEmptyDeclarations holds the registration template of an
	// owned union binding declared empty; its assignments register.
	ownedCleanupEmptyDeclarations map[BindingID]ResolvedOwnedCleanupRegistration
	// matchArmValueContext is true while the arms of a match expression are
	// analyzed: a continuing block arm then yields its final expression
	// (flowcontrol_match.md § 21).
	matchArmValueContext bool
	// matchArmExpectedResult is the Result type a value-producing match is
	// expected to produce (a return or typed initializer); each continuing
	// arm result is analyzed against it, so `Ok(...)`/`Err(...)` arms
	// construct that Result (return-context-ownership-forwarding correction
	// § 6; flowcontrol_match.md § 20(2)). Zero when no Result is expected.
	matchArmExpectedResult  Type
	ownedCleanupAssignments map[*ast.AssignmentStatement]ResolvedOwnedCleanupAssignment
	// analyzedContractNodes tracks exact declarations consumed during this analysis.
	// Rules: rules/compiler/compiler_pipeline.md — lowering prerequisites.
	analyzedContractNodes  map[ast.Contract]bool
	analysisDepth          AnalysisDepth
	analysisBudget         AnalysisBudget
	pitfallPrioritySources map[string]bool
	pitfallCacheRun        *pitfallCacheRun
	parameterBudget        ParameterUsageBudget
	analysisSchedule       []AnalysisPassRecord
	targetUintWidthBits    uint16
	// scalarPlanWidthBits is the selected CompilationPlan's pointer width,
	// or zero when no plan was supplied; plan-specific exactness proofs use
	// only a resolved width (MD-104 Option A).
	scalarPlanWidthBits               uint16
	targetCapabilityPlan              layout.ResolvedScalarPlan
	resolvedThreadCurrentCapabilities map[*ast.CallExpression]ResolvedThreadCurrentCapability
	resolvedMutexTargetCapabilities   map[*ast.CallExpression]ResolvedMutexTargetCapability
	// shadowSummaries are the MD-113 shadow-knowledge summaries of register
	// impl members, keyed "T.M", "T.P.get" or "T.P.set".
	shadowSummaries map[string]*shadowSummary
	// shadowContractTokens maps member declaration and call names to their
	// summary keys for tooling.
	shadowContractTokens map[sourceTokenKey]string
	// functionStaticHolders are the function-local static reference holders
	// whose borrows stay live in every callable (MD-081 § 6(3)).
	functionStaticHolders []functionStaticHolder
	// addressDomains are the selected plan's hardware address domains (MD-111).
	addressDomains             []layout.AddressDomain
	legacyDefaultAST           bool
	probeDefaults              []*ast.LetStatement
	types                      map[string]Type
	units                      map[string]UnitDefinition
	unitTypeNames              map[string]bool             // type-table entries a unit declaration owns
	shadowedUnitTypes          map[string]Type             // unit entries hidden by a same-spelled ordinary type of another module (rules/types/units.md)
	shadowedUnitImpls          map[*ast.ImplStatement]bool // impl blocks that target a shadowed unit
	implementsClauseTokens     map[string]lexer.Token      // type\x00interface -> its implements reference
	functions                  map[string][]Function
	declaredCallableGuarantees map[sourceTokenKey]DeclaredCallableGuarantees
	externSymbols              map[string]Function
	implBlocks                 map[string]lexer.Token
	implBlockModules           map[string]string
	validImplStatements        map[*ast.ImplStatement]bool
	currentImplTarget          string
	currentImplRoot            string // outermost lexical owner of a nested impl
	currentModule              string
	currentSourceFile          string
	genericTypes               map[string]Type
	genericTypeInstances       map[genericInstanceKey]Type
	pendingInterfaces          map[string]bool // declared interfaces whose requirements are not resolved yet
	genericFuncInstances       map[genericInstanceKey]Function
	symbols                    *symbolTable
	completionSymbols          *symbolTable
	predeclaredStatic          map[sourceTokenKey]bool
	// staticMemberOwners is the generic owner type written at each use of its
	// static storage, keyed by the member identifier.
	staticMemberOwners map[*ast.Identifier]Type
	// predeclaredAssociated names the `static let` members visible before
	// their impl is registered.
	predeclaredAssociated map[string]lexer.Token
	// associatedInitializers check the values of typed `static let` members
	// once every function they may call is registered.
	associatedInitializers []func()
	// associatedDefaults supply the default value of one without a value.
	associatedDefaults []func()
	// associatedUntyped register the untyped `static let` members whose
	// value needs a function of the program, once those are registered.
	associatedUntyped []*untypedAssociatedStatic
	// associatedStaticsFinal reports what no registration order resolved.
	associatedStaticsFinal bool
	expressionTypes        map[ast.Expression]Type
	// numericStringConversions maps an explicit string(numericValue) to the
	// compiler-known ToString identity it spells (MD-051).
	numericStringConversions  map[ast.Expression]string
	rawPointerToolingFacts    map[sourceTokenKey]RawPointerFact
	callableExpressions       map[ast.Expression]callableContents // what compound function values may be
	callableArms              map[*ast.MatchArm]callableContents
	callableWrites            *callableWriteLog // stores of the current function
	callableReceivers         map[string]bool   // bindings the current function calls a method on
	declaredMethodNames       map[string]bool
	currentReturnedCallables  *callableContents // joined over the returns of the current function
	blockExitCallables        map[*ast.BlockStatement]map[string]callableExit
	pendingFunctionValueCalls []pendingFunctionValueCall
	currentRawAddress         *rawAddressSummary // joined over the returns of the current function
	rawAddressCalls           map[*ast.CallExpression]rawPointerKnowledge
	rawReferenceConversions   map[*ast.MemberExpression]ResolvedRawReferenceConversion
	rawAccessRequirements     map[sourceTokenKey][]rawAccessRequirement
	ownerPayloadRequirements  map[sourceTokenKey][]ownerPayloadRequirement
	expectedExpressionTypes   map[ast.Expression]Type
	bindingIDs                map[sourceTokenKey]BindingID
	bindingFacts              map[sourceTokenKey]ResolvedBinding
	forBindingModes           map[sourceTokenKey]ForBindingResolution
	threadStorageCapacities   map[*ast.CallExpression]string
	compilerKnownMemberFacts  map[sourceTokenKey]CompilerKnownMember
	compilerKnownValueFacts   map[sourceTokenKey]CompilerKnownValue
	resolvedTestMetadata      map[*ast.TestDeclaration]ResolvedTestMetadata
	resolvedTests             []ResolvedTestMetadata
	resolvedCalls             map[*ast.CallExpression]ResolvedCall
	foreignPointerCalls       map[*ast.CallExpression]Function
	foreignCallbacks          map[*ast.CallExpression]ResolvedForeignCallback
	functionValueInstances    map[ast.Expression]Function
	// namedFunctionTargets is the function each function name in value position means.
	namedFunctionTargets         map[ast.Expression]Function
	receiverMoves                map[*ast.CallExpression]Place
	typePackByValueLoops         map[sourceTokenKey]lexer.Token
	typePackLoopBorrows          map[*ast.ForStatement]ResolvedReferencePlan
	sequenceLoopBorrows          map[*ast.ForStatement]ResolvedSequenceLoopBorrow
	typePackIndexes              map[*ast.IndexExpression]int
	typePackIndexReaders         map[*ast.IndexExpression]sourceTokenKey
	typePackBorrowedIndexes      map[*ast.IndexExpression]bool
	typePackIndexLimits          map[sourceTokenKey]typePackIndexLimit
	typePackForwards             map[*ast.CallExpression]*typePackForward
	foreignExtentContracts       *ForeignBufferExtentContractStore
	resolvedForeignBufferExtents map[*ast.CallExpression][]ResolvedForeignBufferExtent
	resolvedTestingOperations    map[*ast.CallExpression]ResolvedTestingOperation
	// subtestBodies are the lambda bodies of testing.Run, analyzed as nested
	// invocations of their test (testing.md § 22.4).
	subtestBodies map[*ast.LambdaExpression]*ast.TestDeclaration
	// subtestOwnedCaptures are the owned move captures a subtest body
	// destroys at its exits (testing.md § 22.4; lambda-functions.md § 17).
	subtestOwnedCaptures map[*ast.LambdaExpression][]ownedCleanupParameter
	// subtestBorrowCaptureFacts are the callee-side reference facts of a
	// subtest body's borrow captures, keyed by the capture name's token.
	subtestBorrowCaptureFacts  map[sourceTokenKey]ReferenceFacts
	resolvedInterpolationPlans map[*ast.InterpolatedStringLiteral]ResolvedInterpolationPlan
	stringConcatPlans          map[ast.Expression]StringConcatPlan
	// targetProfile records the explicitly selected allocation profile. The
	// selection flag distinguishes unresolved input from the unbound source-
	// analysis hosted default; scalar width does not select a profile.
	targetProfile             string
	allocationProfileSelected bool
	// stringMaterializationSites and protectedStringMaterializations track
	// runtime string materializations and the try that protects each (MD-004).
	stringMaterializationSites      map[ast.Expression]stringMaterializationSite
	protectedStringMaterializations map[ast.Expression]bool
	// stringMaterializerSites tracks compiler-known operations that
	// materialize a string in the ambient context (MD-109 § 2.6,
	// compiler_known_members.md §§ 62, 88).
	stringMaterializerSites map[*ast.CallExpression]stringMaterializerSite
	// stringFills are the plans of contextual string fill calls.
	stringFills map[*ast.CallExpression]ResolvedStringFillPlan
	// setLiteralSites and protectedSetLiterals track nonempty set literal
	// constructions and those protected by try (collections.md §15.1A, MD-137).
	setLiteralSites      map[*ast.SetLiteral]setLiteralSite
	protectedSetLiterals map[*ast.SetLiteral]bool
	resolvedSetLiterals  map[*ast.SetLiteral]ResolvedSetLiteralPlan
	// stringAppends and their sites resolve compound `string +=` (MD-039);
	// tryAppendValue is the right operand of the try assignment being analyzed.
	stringAppends          map[ast.Expression]ResolvedStringAppend
	stringAppendSites      map[ast.Expression]stringMaterializationSite
	protectedStringAppends map[ast.Expression]bool
	tryAppendValue         ast.Expression
	// checkedConversions and protectedCheckedConversions track explicit
	// scalar conversions that may fail at run time and the subset a try
	// protects (rules/types/types.md "Explicit conversions"; ffi.md §8).
	checkedConversions          map[ast.Expression]checkedConversion
	protectedCheckedConversions map[ast.Expression]bool
	// arenaGenericRequirements and genericInstantiations check deferred
	// typed Arena allocations per specialization.
	arenaGenericRequirements map[sourceTokenKey][]arenaGenericRequirement
	genericInstantiations    map[sourceTokenKey]genericInstantiation
	// receiverFieldTypes is the type of each field of self a move or discard
	// ended, by its source location; genericEmptyFields holds, per generic
	// template, the ones only a concrete type can decide.
	receiverFieldTypes     map[sourceTokenKey]Type
	genericEmptyFields     map[sourceTokenKey][]emptyReceiverField
	genericConstraintCalls map[sourceTokenKey][]genericConstraintCall
	// fallibleConversionRelations holds conversions whose type domains can
	// fail even when a value proof makes them safe on this target.
	fallibleConversionRelations  map[ast.Expression]ConversionFailureKind
	resolvedForIterations        map[*ast.ForStatement]ResolvedForIteration
	iteratorLoweringRequirements map[*ast.ForStatement]*iteratorLoweringRequirement
	iteratorLoweringProgram      *ast.Program
	// completedProgram and completedErrors are set last, so an abandoned
	// analysis never counts and a later query cannot change the result.
	completedProgram               *ast.Program
	completedErrors                []Error
	interfaceConformanceFacts      []InterfaceConformanceFact
	namedFunctionTypeIntroductions map[ast.Expression]namedFunctionTypeIntroduction
	floatContractConstants         map[*ast.MemberExpression]DefaultConstant
	floatCheckedGetters            map[*ast.MemberExpression]FloatCheckedGetterPlan
	structEqualities               map[*ast.InfixExpression]ResolvedStructEquality
	membershipEqualities           map[*ast.InfixExpression]ResolvedStructEqualityField
	collectionSearches             map[*ast.CallExpression]ResolvedCollectionSearch
	activeCollectionIterations     []activeCollectionIteration
	// structural holds what each function mutates structurally below its
	// parameters, and the calls made while a loop iterates.
	structural                  structuralSummaries
	iterationDependencies       map[*ast.ForStatement]ForIterationDependencies
	activeIterationDependencies []activeIterationDependency
	iterationDependencyProbe    bool
	// cABIModel is the active target's C ABI data model; empty when the
	// analyzer has no target plan or the target defines no C ABI.
	cABIModel layout.CABIModel
	// cBindingSurface and cAliases are the MD-021 binding surface: the
	// selected binding files and the specialized @cAlias definitions.
	cBindingSurface CBindingSurface
	// buildInfo is the MD-143 snapshot of the selected plan, nil when no
	// Target and Variant were resolved.
	buildInfo *BuildInfoSnapshot
	// compilationMode is the plan's mode (testing.md § 3.1); empty is production.
	compilationMode CompilationMode
	// decimalConstantConversions are proven compile-time conversions into
	// named decimal types (MD-049 § 15(3)).
	decimalConstantConversions map[*ast.CallExpression]DecimalValue
	// allocationContextRequirements caches the P19 § 77 summary of the
	// last analysis.
	allocationContextRequirements map[CallableID]AllocationContextRequirement
	// stringContextRequirements caches the same summary seeded only by
	// runtime string materialization (RequiresStringContextOf).
	stringContextRequirements map[CallableID]bool
	// ownedArenaContextRequirements caches the summary seeded only by owned
	// Arena creation (RequiresOwnedArenaContextOf).
	ownedArenaContextRequirements map[CallableID]bool
	// dynamicArrayContextRequirements caches the summary seeded only by
	// owning dynamic-array growth (RequiresDynamicArrayContextOf).
	dynamicArrayContextRequirements map[CallableID]bool
	// buildInfoCalls are the BuildInfo.Current() calls Semantic IR
	// materializes from the snapshot (MD-143 § 113B(2)).
	buildInfoCalls map[*ast.CallExpression]bool
	cAliases       map[string]*cAliasDefinition
	// cAliasTargetsComplete is set once every declared type has its fields.
	cAliasTargetsComplete         bool
	resolvedConstructions         map[*ast.NewExpression]ResolvedConstruction
	constructionSignatures        map[*ast.NewExpression][]ConstructionSignature
	resolvedOperators             map[ast.Expression]ResolvedOperator
	resolvedShapedMultiplies      map[*ast.InfixExpression]ResolvedShapedMultiply
	resolvedLogicalFlows          map[*ast.InfixExpression]ResolvedLogicalFlow
	resolvedIfFlows               map[*ast.IfStatement]ResolvedIfFlow
	resolvedWhileFlows            map[*ast.WhileStatement]ResolvedWhileFlow
	resolvedCompoundAssignments   map[*ast.AssignmentStatement]ResolvedOperator
	constrainedUpdates            map[*ast.AssignmentStatement]ResolvedConstrainedUpdate
	constrainedOperators          map[ast.Expression]ResolvedConstrainedUpdate
	resolvedRangeMemberships      map[*ast.InfixExpression]ResolvedRangeMembership
	resolvedRangeAppends          map[*ast.CallExpression]ResolvedArrayLiteralEntry
	runeArrayMaterializations     map[*ast.CallExpression]ResolvedRuneArrayMaterializationPlan
	stringArrayMaterializations   map[*ast.CallExpression]ResolvedStringArrayMaterializationPlan
	dynamicArrayFills             map[*ast.CallExpression]ResolvedDynamicArrayFillPlan
	coreArrayMaterializationSites map[sourceTokenKey]bool
	// unitConversionPlans records each implicit fixed unit conversion Sema
	// proved exact (rules/types/units.md, "Exact fixed conversions").
	unitConversionPlans map[ast.Expression]UnitConversionPlan
	// durationConversions records each resolved time-quantity-to-duration
	// conversion (rules/types/temporal.md, "Conversion of time quantities to
	// duration").
	durationConversions map[ast.Expression]DurationConversionPlan
	// unitMetadataReads records the resolved value of each `<U>.Member`
	// metadata read (rules/types/units.md, "Unit metadata value types").
	unitMetadataReads map[*ast.MemberExpression]UnitMetadataRead
	// decimalScaleWrites records each accepted `try value.Scale = scale`
	// (rules/library/core-library.md § 10.1, MD-066).
	decimalScaleWrites map[*ast.AssignmentStatement]bool
	// roundedConversions records explicit conversions with a RoundingMode
	// (MD-047, rules/types/units.md "Explicit rounding").
	roundedConversions map[ast.Expression]RoundedConversionPlan
	// explicitUnitConversions records explicit conversions without one whose
	// source or target is a quantity (rules/types/units.md § 40(4)).
	explicitUnitConversions map[ast.Expression]ExplicitUnitConversionPlan
	// synthesizedStructTypes holds the exact struct or union type of each
	// struct-shaped literal that Sema materialized as a default, so a generic
	// instance such as Box[int] is not re-resolved from its bare name.
	synthesizedStructTypes map[*ast.StructLiteral]Type
	// synthesizedArenaDiscriminators separates the builtin `Arena {}` defaults
	// of one synthesized default tree, which share a source token, so each
	// gets its own fresh domain (MD-136 T07). synthesizedArenaOrdinals counts
	// them per token in traversal order.
	synthesizedArenaDiscriminators map[*ast.StructLiteral]string
	synthesizedArenaOrdinals       map[sourceTokenKey]int
	// comparisonConstantOperands records, per comparison operand, the integer
	// value of a named compile-time constant (an immutable, non-transient
	// binding) resolved in the operand's own scope, so later analyses never
	// look constants up by name outside that scope.
	comparisonConstantOperands map[ast.Expression]*big.Int
	// Only the candidate itself defers its waiting effect. Its operands and
	// timeout expressions execute normally during preparation (select.md §42).
	selectOperation     ast.Expression
	selectPreparation   *preparedSelectBranch
	resolvedSwitchFlows map[*ast.SwitchStatement]ResolvedSwitchFlow
	// resolvedEnumCaseOwners retains actual case selection, including compiler-provided enums.
	resolvedEnumCaseOwners  map[*ast.MemberExpression]Type
	numericUnitOwners       map[*ast.MemberExpression]Type
	resolvedEnumConstants   map[ast.Expression]*big.Int
	resolvedEnumConversions map[ast.Expression]ResolvedEnumConversion
	// provenEnumStrings keeps the proven values of a runtime string converted
	// to a string-backed enum, by its source expression.
	provenEnumStrings map[ast.Expression][]string
	// Accepted explicit conversion call identities; ordinary/intrinsic calls are excluded.
	// Rules: rules/declarations/enums.md — §12; rules/tooling/lsp.md — Hover.
	enumConversionCalls map[*ast.CallExpression]bool

	resolvedNumericConversionPlans map[*ast.CallExpression]ResolvedNumericConversionPlan
	resolvedDecimalConversionPlans map[ast.Expression]ResolvedDecimalConversionPlan
	resolvedDecimalOperatorPlans   map[ast.Node]ResolvedDecimalOperatorPlan
	resolvedDecimalMemberPlans     map[ast.Node]ResolvedDecimalMemberPlan
	// resolvedNamedContractConversions are the runtime-checked conversions
	// into constrained named types (named_contract_conversion.go).
	resolvedNamedContractConversions map[*ast.CallExpression]ResolvedNamedContractConversion

	resolvedIntegerConversions   map[*ast.CallExpression]ResolvedIntegerConversion
	resolvedNamedConversions     map[*ast.CallExpression]ResolvedNamedConversion
	resolvedForRangeSteps        map[*ast.ForStatement]*big.Int
	resolvedForRangeProgressions map[*ast.ForStatement]ResolvedForRangeProgression
	resolvedAssertions           map[*ast.AssertStatement]ResolvedAssertion
	resolvedExplicitPanics       map[*ast.PanicStatement]ResolvedExplicitPanic
	resolvedInlineAsm            map[*ast.AsmStatement]ResolvedInlineAsm
	resolvedConditionFacts       map[ast.Expression]ResolvedConditionFact
	resolvedTries                map[*ast.TryExpression]ResolvedTry
	resolvedTryPlans             map[*ast.TryExpression]ResolvedTryPlan
	resolvedTryAssignments       map[*ast.TryAssignmentStatement]ResolvedTryAssignment
	resolvedMatchPlans           map[*ast.MatchExpression]ResolvedMatchPlan
	resolvedCallReferences       map[*ast.CallExpression]ReferenceFacts
	resolvedPropertyReferences   map[ast.Expression]ReferenceFacts
	// mutableReferenceCallees indexes callables with a `ref mut` parameter by
	// their unqualified name for receiver inference.
	mutableReferenceCallees        map[string][]Function
	resolvedCallOkReferences       map[*ast.CallExpression]ReferenceFacts
	resolvedCompareExchanges       map[*ast.CallExpression]ResolvedCompareExchange
	resolvedAtomicMemoryOperations map[*ast.CallExpression]ResolvedAtomicMemoryOperation
	resolvedAtomicFences           map[*ast.CallExpression]string
	// atomicCapabilities are the MD-095 capability results of the final
	// analysis, one per atomic operation and applicable execution context.
	atomicCapabilities []ResolvedAtomicCapability
	// atomicLayoutResolver resolves Atomic[T] storage under the plan.
	atomicLayoutResolver *layout.Resolver
	// arenaDemandReports are the per-callable Arena demand summaries of the
	// final analysis, for tooling (arena_demand_report.go).
	arenaDemandReports []ArenaDemandReport
	// arenaDemandBodies indexes final analyzed declarations for closed-call demand.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §81.
	arenaDemandBodies map[sourceTokenKey]*ast.FunctionDeclaration
	// costModel resolves parameter-usage copy cost through the plan layout.
	costModel         *parameterCostModel
	staticBindings    map[sourceTokenKey]ResolvedStatic
	receiverReborrows map[ast.Expression]ReferenceFacts
	// compoundGetterReborrows: the getter reborrow of a compound property
	// update's single receiver (property_receiver_lowering.go).
	compoundGetterReborrows   map[ast.Expression]ReferenceFacts
	matchTerminationPlans     map[*ast.MatchExpression]ResolvedMatchPlan
	resolvedOptionIfBindings  map[*ast.IfStatement]ResolvedOptionIfBinding
	resolvedAvailabilityTests map[*ast.AvailabilityExpression]ResolvedAvailabilityTest
	// logicalRHSAvailability holds the ownership state after the right operand
	// of a logical condition that tests availability.
	logicalRHSAvailability map[*ast.InfixExpression]branchAnalysis
	resolvedStateTests     map[*ast.StateTestExpression]ResolvedStateTest
	resolvedLambdaCaptures map[*ast.LambdaExpression][]CaptureRecord
	// lambdaBorrowCaptures holds the validated `ref`/`ref mut` captures of
	// each lambda, which the closure's binding then holds (lambda_capabilities.go).
	lambdaBorrowCaptures map[*ast.LambdaExpression][]lambdaBorrowCapture
	// staticWriteFacts collects, during final body analysis, each callable's
	// direct mutable-static writes, its known callees and the calls made
	// while a mutable static was borrowed (static_write_effects.go).
	staticWriteFacts staticWriteFacts
	// spawnBlockCallables is the stable analysis-only child callable of each
	// value-returning spawn block, spawnBlockReturnTypes its inferred T, and
	// spawnReturnProbe the active return-candidate collection (MD-133).
	spawnBlockCallables   map[*ast.SpawnExpression]*ast.LambdaExpression
	spawnBlockReturnTypes map[*ast.LambdaExpression]Type
	spawnReturnProbe      *spawnReturnProbe
	spawnResults          map[sourceTokenKey]ResolvedSpawnResult
	spawnTransfers        map[sourceTokenKey]SpawnTransferFact
	currentLambdaNode     *ast.LambdaExpression
	// firstIterationConsts and firstIterationDepth hold the pre-loop values
	// of loop-assigned bindings for first-iteration overflow warnings, and
	// blockExitConstInts the constants requested branch blocks end with
	// (constant_scopes.go).
	firstIterationConsts map[string]*big.Int
	firstIterationDepth  int
	blockExitConstInts   map[*ast.BlockStatement]map[string]*big.Int
	// blockExitKnownVariants holds the variants proven at each block's end
	// for the join after it (variant_state_joins.go).
	blockExitKnownVariants map[*ast.BlockStatement]knownVariantSet
	// resolvedMapIndexPlans holds indexed map lookups and upserts.
	resolvedMapIndexPlans map[*ast.IndexExpression]ResolvedMapIndexPlan
	// resolvedDynamicArrayIndexPlans holds P18-09 owning-array index plans.
	resolvedDynamicArrayIndexPlans map[*ast.IndexExpression]ResolvedDynamicArrayIndexPlan
	// lambdaInitializerNames holds the bindings a let is initializing with a
	// lambda, for the direct-recursion diagnostic.
	lambdaInitializerNames map[string]bool
	// lambdaEnvironment is the environment use of the lambda body being
	// analyzed, nil outside lambdas.
	lambdaEnvironment          *lambdaEnvironmentState
	resolvedCallableIdentities map[ast.Expression]ResolvedCallableIdentity
	resolvedCallableTargets    map[ast.Expression]resolvedCallableTargets
	resolvedClosureCreations   map[*ast.LambdaExpression]ClosureCreationSummary
	// SEC-MLIR Package 14 sections 14-17: compact Sema-owned array literal
	// facts keyed by source syntax. Consumers will use the read-only query
	// introduced in P14-19 instead of rebuilding the literal from the AST.
	resolvedArrayLiteralPlans       map[*ast.ArrayLiteral]ResolvedArrayLiteralPlan
	resolvedArrayIndexPlans         map[*ast.IndexExpression]ResolvedArrayIndexPlan
	resolvedListIndexPlans          map[*ast.IndexExpression]ResolvedListIndexPlan
	resolvedSliceIndexPlans         map[*ast.IndexExpression]ResolvedSliceIndexPlan
	activeConditionFacts            []activeConditionFact
	arenaHeadroom                   arenaHeadroomState
	executionContracts              map[CallableID]ResolvedExecutionContract
	executionRequirementInvocations map[CallableID][]executionRequirementInvocation
	callableRequirementChecks       []callableRequirementCheck
	// MD-135 transactional collection insertions (collection_transactions.go).
	collectionTransactions        map[*ast.CallExpression]ResolvedCollectionTransaction
	staticConsumptionReported     map[sourceTokenKey]bool
	pendingCollectionTransactions map[*ast.CallExpression]Place
	// booleanTransactions marks the insertions whose Ok(false) also refuses.
	booleanTransactions      map[*ast.CallExpression]bool
	matchTransactionSource   *Place
	matchSpawnSubject        *ast.SpawnExpression
	arenaHeadroomPlans       map[*ast.MemberExpression]ResolvedArenaHeadroomObservation
	arenaHeadroomBarrier     uint64
	conditionBindingVersions map[string]uint64
	conditionProofBarrier    uint64
	// conditionCallBarrier counts the part of conditionProofBarrier that calls
	// caused, so a fact calls cannot reach survives them.
	conditionCallBarrier     uint64
	placeRootIDs             map[sourceTokenKey]PlaceRootID // deterministic Place root identities
	synchronizationResources map[ast.Expression]SynchronizationResourceFact
	resourceIdentityDomain   *SynchronizationResourceSnapshot
	// nestedCallableWrites logs, per function-value binding declaration, the
	// identities assigned in scopes nested below the declaration, and
	// loopWrittenNames the bindings the current function assigns inside a
	// loop; both keep callable target sets sound across control-flow joins.
	nestedCallableWrites        map[sourceTokenKey][]nestedCallableWrite
	loopWrittenNames            map[string]bool
	mutablyBorrowingCallables   map[string]bool // callable name -> one of its declarations takes ref mut
	currentStableBindings       map[string]bool // parameters and locals the current function never changes
	arrayIndexMutationEpoch     uint64
	resolvedUnionConstructions  map[ast.Expression]ResolvedUnionConstruction
	resolvedStructLiteralPlans  map[*ast.StructLiteral]ResolvedStructLiteralPlan
	resolvedStructMemberPlans   map[*ast.MemberExpression]ResolvedStructMemberPlan
	resolvedRegisterFields      map[*ast.MemberExpression]ResolvedRegisterFieldPlan
	resolvedRegisterWrites      map[*ast.AssignmentStatement]ResolvedRegisterWriteProof
	resolvedRegisterConversions map[ast.Expression]ResolvedRegisterConversion
	// tryProtections are the effects and call sites each try's protected
	// expression introduced (ResolvedTryRemainingPanicsOf).
	tryProtections              map[*ast.TryExpression]tryProtection
	softwareOnlyRegisterMembers map[string]softwareOnlyReason
	hardwareOnlyRegisterMembers map[string]softwareOnlyReason
	resolvedRegisterOperations  map[*ast.CallExpression]ResolvedRegisterOperation
	registerWriteTargets        map[ast.Expression]*ast.AssignmentStatement
	registerMemberUses          []registerMemberUse
	resolvedPropertyAccesses    map[ast.Expression]ResolvedPropertyAccess
	nextBindingID               BindingID
	definitionTokens            map[sourceTokenKey][]lexer.Token
	// patternBindings are the local bindings introduced by for, match,
	// select and try-handler patterns, for the S3101 non-use proof.
	patternBindings []lexer.Token
	// moduleVariables records module-level bindings per declaring module
	// (module_variables.go).
	moduleVariables map[string]map[string]Symbol
	// definitionJournals undo definition writes made while a loop body is
	// replayed for its fixed point (definition_journal.go).
	definitionJournals        []definitionJournal
	callGraph                 *CallGraph
	escapeAnalysis            *EscapeAnalysis
	parameterUsageAnalysis    *ParameterUsageAnalysis
	importedParameterDemands  map[CallableID]persistedParameterDemand
	pitfallAnalysis           *PitfallAnalysis
	resolvedStateRequirements map[ast.Expression]ResolvedStateRequirement
	pitfallDiagnosticOwners   map[pitfallRootCause]int
	boundsDiagnostics         map[sourceTokenKey]int
	boundsFindings            map[sourceTokenKey][]PitfallFinding
	boundsIncomplete          map[sourceTokenKey]bool
	currentCallable           CallableID
	callGraphPathReachable    bool
	generatedIdentities       *GeneratedIdentityIndex
	spawnCallExpression       *ast.CallExpression
	spawnCallExecution        CallExecutionRelation
	typeDefinitionTokens      map[string]lexer.Token
	invalidTypeDeclarations   map[sourceTokenKey]bool
	genericTypeDefinitions    map[string]lexer.Token
	// confusableSkeletons caches UTS #39 skeletons and confusableModuleIndex
	// indexes module declarations a local may not shadow (MD-001).
	confusableSkeletons         map[string]string
	confusableModuleIndex       map[string]map[string][]confusableDeclaration
	genericParameterFacts       map[sourceTokenKey]GenericParameterFact
	implGenericParameterTargets map[*ast.GenericParameter]string
	customFreeDeclarations      map[string]lexer.Token
	// noPanicAccessors and noPanicLambdas are the MD-030 callable bodies with
	// attribute-declared guarantees that are verified after the call graph
	// is complete (validateNoPanicGuarantees).
	noPanicAccessors []noPanicAccessor
	noPanicLambdas   []*ast.LambdaExpression
	// bodyAttributeSets are the verified-guarantee attachment sets of MD-030
	// callable bodies with the callable each belongs to, for tooling.
	bodyAttributeSets []CallableBodyAttributeSet
	noPanicLambdaSeen map[*ast.LambdaExpression]bool
	// atomicFenceOrders retains the established order of each valid
	// atomic.Fence call (atomics.md § 26).
	atomicFenceOrders map[*ast.CallExpression]string
	tryFailureSet     *tryFailureSetContext
	tryHandlerDepth   int
	// tryHandlerFields holds the shallow field bindings of MD-029
	// `Err(E.Variant { ... })` try handlers for their handler bodies.
	tryHandlerFields            map[*ast.TryHandler][]matchFieldBinding
	openErrorObligationsReady   bool
	openErrorObligationList     []Type
	invalidInterfaceInheritance map[string]bool
	registerDeclarations        map[string]*ast.TypeDeclStatement
	// resolvingReferent is set while the type directly behind a reference or
	// RawPtr is resolved, the only place an incomplete C type may stand.
	resolvingReferent       bool
	registerResolutionState map[string]uint8
	registerWidthConstants  map[string]map[string]*big.Int
	// flexibleAddress is the member expression whose address is being taken
	// (rules/platform/ffi.md § 22).
	flexibleAddress *ast.MemberExpression
	// moduleImmutableBindings maps each module to its immutable, initialized,
	// non-addressed module-level bindings, the compile-time-established values
	// a SemanticCompileTimeRequiredContext may read (MD-011).
	moduleImmutableBindings map[string]map[string]*ast.LetStatement
	atomicTypeUses          map[sourceTokenKey]atomicTypeUse
	resolvedSourceTypeUses  map[sourceTokenKey]resolvedSourceTypeUse
	// moduleSurfaces maps each module to its first top-level declaration per
	// name (units excluded), the unqualified module scope of shadowing checks.
	moduleSurfaces map[string]map[string]moduleDeclaration
	// importBindings maps each user source file to the names its imports bind.
	importBindings map[string]map[string]moduleDeclaration
	// unitConversionSuggestions are compiler-proven explicit unit conversions
	// for rejected values, exposed to tooling code actions.
	unitConversionSuggestions  []UnitConversionSuggestion
	constInts                  map[string]*big.Int
	assigned                   map[string]bool
	availabilityStates         placeAvailabilityStates
	closedResources            resourceLifecycleStates
	borrows                    map[string][]borrowRecord
	localRefContainers         map[string]localReferenceOrigin
	expressionReferenceOrigins map[ast.Expression]localReferenceOrigin
	spreadReferents            map[*ast.SpreadExpression]ast.Expression
	arenaGenerations           map[string]int
	// arenaResetCallables are the bodies that end an Arena epoch
	// (closure_arena_resets.go).
	arenaResetCallables map[CallableID]bool
	// arenaDomainJoins lists the domains a binding may own instead of the key
	// after a conditional replacement (arena_owner_end.go).
	arenaDomainJoins map[string][]string
	// heldArenas lists the Arenas inside each aggregate binding of the
	// current function (arena_place_receivers.go).
	heldArenas              map[string][]heldArena
	deferArenaEntries       map[string]deferArenaEntry
	currentFunctionName     string
	currentFunctionReturn   Type
	currentFunctionToken    lexer.Token
	currentFunctionMetadata Function
	// fallibleSetterBody marks analysis of a try set body, whose success is
	// implicit (rules/errors/errorhandling.md §24).
	fallibleSetterBody bool
	// interfaceSetterErrorRefs and interfaceSetterErrors hold the declared
	// fallible-setter error contracts of interface properties, keyed by
	// Interface.Property; contracts resolve after all error types exist.
	interfaceSetterErrorRefs  map[string]interfaceSetterErrorReference
	interfaceSetterErrors     map[string]*Type
	currentFunctionSummary    localReferenceOrigin
	hasCurrentFunctionSummary bool
	currentTest               *ast.TestDeclaration
	summaryPass               bool
	referenceSummaryRound     map[sourceTokenKey]Function
	referenceSummaryGrowth    map[sourceTokenKey]int
	referenceSummaryPending   map[ast.Expression]bool
	// resolvedPlaces, resolvedReferencePlans, resolvedReferenceUses and
	// referenceLifetimeEnds are the P15 read-only Place/reference facts, and
	// referencePolicy the CompilationPlan reference policy (reference_plans.go).
	resolvedPlaces              map[ast.Expression]Place
	resolvedSequenceProjections map[ast.Expression]PlaceProjection
	resolvedReferencePlans      map[ast.Expression]ResolvedReferencePlan
	resolvedSliceCreationPlans  map[*ast.RefExpression]ResolvedSliceCreationPlan
	stringRanges                map[*ast.SliceExpression]ResolvedStringRangePlan
	resolvedSliceLengthPlans    map[ast.Expression]ResolvedSliceLengthPlan
	resolvedReferenceUses       map[ast.Expression]ResolvedReferenceUse
	// foldedPathReads are intermediate Places of a longer access path, which
	// the outer access validates (foldPathValidation).
	foldedPathReads map[ast.Expression]bool
	// resolvedHolderReads holds the reference facts of each read of a holder
	// kept in a mutable binding (reference_plans.go).
	resolvedHolderReads map[*ast.Identifier]ReferenceFacts
	// resolvedContainedReads holds the facts of references read out of an
	// aggregate path (reference_plans.go).
	resolvedContainedReads map[ast.Expression]ReferenceFacts
	// referenceParameterFacts holds the reference facts of each ref/ref mut
	// parameter, keyed by its declaration location (P15-47).
	referenceParameterFacts map[sourceTokenKey]ReferenceFacts
	// receiverFacts and implicitReceiverUses publish the implicit receiver of
	// instance methods (receiver_facts.go).
	receiverFacts map[sourceTokenKey]ReferenceFacts
	// resolvedBitExtractions holds the facts of `bit[N](value)` (bit_extraction.go).
	resolvedBitExtractions map[*ast.BitExtractionExpression]ResolvedBitExtraction
	implicitReceiverUses   map[*ast.Identifier]ImplicitReceiverUse
	referenceLifetimeEnds  []ReferenceLifetimeEnd
	referencePolicy        layout.ResolvedReferencePolicy
	// arenaLayoutResolver is the plan's canonical layout resolver, built on
	// first Arena New/Alloc (layout.md § 47.5: one layout authority).
	arenaLayoutResolver *layout.Resolver
	// statementTries marks try expressions used as statements, whose locally
	// handled failures need no recovery value (errorhandling.md §21), and
	// tryHandlerValueRequired is set while analyzing the handlers of a try in
	// value position.
	statementTries map[*ast.TryExpression]bool
	// tryChainReceivers marks, while a try's protected expression is
	// inferred, each member receiver with the member it is accessed through;
	// a conversion operand uses an empty member name for the same protected
	// Result-success adaptation (errorhandling.md §13; MD-093).
	// tryUnwrappedReceivers records the receivers whose Result type the try
	// unwraps to continue a chain (try_chain.go).
	tryChainReceivers map[ast.Expression]string
	// deferredContextualArguments holds the None, [] and null arguments of
	// the call being resolved whose type the selected overload decides.
	deferredContextualArguments map[ast.Expression]bool
	tryUnwrappedReceivers       map[ast.Expression]Type
	tryHandlerValueRequired     bool
	// tryAssignmentHandlers, when set, analyzes each handler of the current
	// try assignment as a separate branch from the failure-edge state and
	// collects the branch states for the statement join.
	tryAssignmentHandlers *tryAssignmentHandlerBranches
	// tryHandlerOrigins receives the reference origins at the end of the
	// handler body being captured, before its scope is restored.
	tryHandlerOrigins *map[string]Type
	// currentStatementToken locates the statement being analyzed, the source
	// of resolved borrow ends.
	currentStatementToken lexer.Token
	// statementFrames is the stack of blocks and statement positions being
	// analyzed, and identifierUses caches the names each AST subtree
	// mentions; both drive non-lexical borrow liveness (borrow_liveness.go).
	statementFrames []statementFrame
	identifierUses  map[any]identifierUse
	// diagnosticRules is the project's rule-specific diagnostic policy
	// (rules/tooling/diagnostics.md § 18), applied when an optional
	// diagnostic is recorded.
	diagnosticRules           diagnostics.RulePolicy
	explicitDiscardAdvisories map[*ast.DiscardStatement]Error
	discardConvergence        map[*ast.DiscardStatement]ResolvedDiscardConvergence
	// Conflicting associated storage declarations across the merged impl surface.
	implStorageConflicts map[*ast.LetStatement]implStorageConflict
	// placeIdentities allocates the canonical P15 storage, invalidation,
	// epoch, address-space, borrow and lifetime identities (place_identities.go).
	placeIdentities placeIdentityAllocator
	// productionTestDependencies deduplicates S1145 per production use
	// (test_dependency_direction.go).
	productionTestDependencies map[sourceTokenKey]bool
	// currentArenaParameterResets collects the Arena parameters the current
	// function body may Reset (arena_parameter_effects.go).
	currentArenaParameterResets map[int]bool
	// currentArenaPlaceResets collects the caller-owned Arenas inside an
	// argument or the receiver that the current function may Reset.
	currentArenaPlaceResets map[string]bool
	// currentEnvironmentStores collects the closures the current function keeps
	// in storage of its caller (closure_retention.go).
	currentEnvironmentStores map[environmentStore]bool
	inFunctionBody           bool
	inLambda                 bool
	lambdaOuterSymbols       map[string]Symbol
	inUnsafe                 bool
	// blockExpressionFrames is the stack of active block expression result
	// boundaries (grammar.md § 67A).
	blockExpressionFrames []*blockExpressionFrame
	// blockFrameBase is the number of frames that belong to enclosing
	// invocations: a deferred body only sees block expressions opened
	// inside it.
	blockFrameBase int
	// resolvedBlockExpressions are the analyzed block expressions keyed by
	// their opening brace, for tooling (grammar.md § 67A).
	resolvedBlockExpressions map[sourceTokenKey]ResolvedBlockExpression
	// pendingBlockResultHolders are the synthetic borrow holders of block
	// results completed in the current statement.
	pendingBlockResultHolders []string
	switchCaseBody            *ast.BlockStatement
	inDeferBlock              bool
	deferFactBase             int              // active condition facts when the current defer body began
	spawnArena                *spawnArenaState // Arena dependencies retained by spawned children (P19 § 141)
	deferOuterSymbols         *symbolTable
	deferCaptures             map[string]borrowRecord
	// exclusiveAccesses holds, by source position, the storage an expression
	// changes, moves or borrows exclusively (borrowing.md § 15.4(2)).
	// afterBlockQuery asks holderUsedLater about the time after the innermost
	// block has ended.
	afterBlockQuery       bool
	exclusiveAccesses     map[sourceTokenKey][]evaluationAccess
	suppressPlaceRootRead int
	placeBaseExpr         ast.Expression
	loopBackedgePlaces    map[string]bool
	cancellableDepth      int
	// executionRequirements holds the operations each callable performs that
	// need a current-execution context (task_context_requirement.go).
	executionRequirements map[CallableID][]executionRequirementSite
	// terminalReturnDepth carries the intrinsically transferring return
	// context through structural construction. constructionOwnershipDepth is
	// narrower: it admits explicit <- only while an owning field or payload is
	// being formed. See ownership.md section 17 and copy_move.md sections 9-10.
	terminalReturnDepth        int
	constructionOwnershipDepth int
	loopDepth                  int
	loopBreakFrames            []loopBreakFrame
	scopeDepth                 int
	allocationContext          AllocationContext
	trustedCoreSources         map[string]bool
	// sourceProvenance is the loader provenance of each analyzed file; only
	// user (and unprovenanced) sources receive program-style diagnostics
	// such as unused locals (diagnostics.md § 22(5a)).
	sourceProvenance map[string]ast.SourceProvenance
	errors           []Error
	errorKeys        map[string]bool
	warnings         []Error
	// resolvedTransferPlans holds the P17 ownership transfer plan of each
	// validated source expression (transfer_plans.go).
	resolvedTransferPlans map[ast.Expression]ResolvedTransferPlan
	transferDestinations  map[transferDestinationKey]TransferDestinationID

	// firstIterationBranchDepths counts, per scope depth, the open branch
	// joins that merge the first-iteration domain (constantBranches).
	firstIterationBranchDepths map[int]int

	// currentVersionTrackedBindings are changed only by direct assignment, so
	// versioned proof facts on them stay valid until their next write.
	currentVersionTrackedBindings map[string]bool
	// constantExposed names bindings of the current body that something other
	// than a direct assignment may write (exposeConstantWrites).
	constantExposed map[string]bool
	// forwardedPack is set while a pack forwarding call resolves what it returns.
	forwardedPack *forwardedPackOrigin
	// contractedMemberTryTargets marks try assignments whose field or
	// property target has a constrained named type, so the statement's
	// error channel is ContractError (contracts.md § 12).
	contractedMemberTryTargets map[*ast.AssignmentStatement]bool
	// uncheckedContractSites describes may-panic contract effect sites for
	// the A2011 advisory, keyed by source location.
	uncheckedContractSites map[sourceTokenKey]uncheckedContractSite
	// placeUses are the availability facts of accepted local reads,
	// incomingMoves the move that last initialized each root, and
	// loopStarts the enclosing loop statements (copy_move.md § 29(2)).
	placeUses map[sourceTokenKey]ResolvedPlaceUse
	// unionStateUses are the union state facts at binding uses
	// (unions.md §§ 7.1, 8.1).
	unionStateUses map[sourceTokenKey]ResolvedUnionState
	incomingMoves  map[PlaceRootID]ast.Expression
	loopStarts     []lexer.Token
	// borrowHolders links borrow creation sites to their holder binding.
	borrowHolders map[sourceTokenKey]borrowHolderFact
	// deferredUses are the defer-body uses of outer bindings, keyed by
	// the binding's declaration.
	deferredUses map[sourceTokenKey][]lexer.Token
	// arenaCreations and arenaUses are the Arena tooling facts.
	arenaCreations map[string]ArenaCreationFact
	arenaUses      map[sourceTokenKey]arenaUseFact
	// lifetimeFacts and arenaInvalidations are the lifetime tooling facts.
	lifetimeFacts      map[sourceTokenKey]ResolvedLifetimeFact
	arenaInvalidations map[string][]ArenaInvalidation
	// interfaceRequirementOwners names the interface that declares each
	// requirement, keyed by the requirement's declaration token.
	interfaceRequirementOwners map[sourceTokenKey]string
	// Semantic compile-time evaluation (cte_requests.go): the constructor
	// and recorded configuration to rebuild an equivalent analyzer, the
	// probe flag, the probe's pending required requests and the outcomes
	// this analysis reads.
	rebuildBase            func() *Analyzer
	configurationReplay    []func(*Analyzer)
	replayingConfiguration bool
	cteProbe               bool
	ctePending             []ctePendingRequest
	cteResults             map[ast.Expression]cteResult
	deferredStatics        []deferredStaticInitializer
	// deferredChannelConfigurations and resolvedChannelConfigurations hold
	// the required CTE fields of Channel[T](options) (channels.md §6(3)).
	deferredChannelConfigurations []deferredChannelConfiguration
	resolvedChannelConfigurations map[*ast.CallExpression]ResolvedChannelConfiguration
	// resolvedOwnerProductions records the Arena Owner producer calls and the
	// ArenaDomain each issued carrier depends on (owner.md §§4–5, 9.2).
	resolvedOwnerProductions map[*ast.CallExpression]ResolvedOwnerProduction
	// preparedOwnerDomains maps an immutable PreparedOwner binding (by its
	// declaration token) to the ArenaDomain its reservation was proven to
	// come from (owner.md §6(9)).
	preparedOwnerDomains map[sourceTokenKey]string
	// cteMemo holds successful receiver-free call results of this analysis.
	cteMemo map[string]DefaultConstant
	// cteMemoDependencies are the dependencies of each memoized result.
	cteMemoDependencies map[string][]CompileTimeDependency
	// moveSources are the identifier and member expressions Sema accepted
	// as ownership transfers; the CTE executor ends the source's destruction
	// responsibility when it executes one (compile_time_evaluation.md § 26).
	moveSources map[ast.Expression]bool
	// cteFactContext names the type fact (a range bound or the default)
	// whose required position is being analyzed, so a deferred CTE request
	// knows which fact it establishes (cte_conversions.go).
	cteFactContext *cteFactRequest
	// cteExpected is the aggregate type a required default is a value of; its
	// literals are typed by it (default_values.md § 7).
	cteExpected *Type
	// sourceSelection is the plan's source-selection facts; activeProgram
	// and excludedStatements are the result of applying them
	// (source_selection.go).
	sourceSelection    *SourceSelection
	activeProgram      *ast.Program
	excludedStatements []ast.Statement
	// planTargetOS and planTargetArch are the selected plan's target
	// identity, empty without a plan.
	planTargetOS, planTargetArch string
	// planTargetName and planVariant are the selected project Target and
	// Variant, empty when the build selected none (MD-136 § 6(4)).
	planTargetName, planVariant string
	// planFingerprints are the selected plan's semantic fingerprints.
	planFingerprints layout.PlanFingerprints
	// contractTrust identifies the plan's authorized external contracts.
	contractTrust string
	// Unsafe operation sites, active unsafe blocks and call-form prefixes
	// (unsafe_operations.go).
	unsafeSites        []UnsafeOperationSite
	unsafeSiteIndex    map[sourceTokenKey]int
	unsafeContexts     []unsafeContext
	unsafePrefixes     map[*ast.CallExpression]bool
	usedUnsafePrefixes map[*ast.CallExpression]bool
	unsafeAdvisories   []Error
	// dynamicArrayLengthCalls are the compiler-known len(...) calls whose
	// argument is an owning dynamic array (P18 § 50).
	dynamicArrayLengthCalls map[*ast.CallExpression]bool
	// fixedArrayLengthCalls are the len(...) calls on a fixed array, whose
	// count belongs to its type.
	fixedArrayLengthCalls map[*ast.CallExpression]bool
	// stringLengthCalls are the compiler-known len(...) calls whose argument
	// is a builtin string value (P23 § 5).
	stringLengthCalls map[*ast.CallExpression]bool
	// stringSubrangeCalls are the core-private __StringSliceUnchecked calls.
	stringSubrangeCalls map[*ast.CallExpression]bool
	// fixedArrayFillCalls are the resolved contextual fixed-array fill(value)
	// calls (compiler_known_members.md "Contextual fill").
	fixedArrayFillCalls map[*ast.CallExpression]bool
	// sizeOfTypeSubjects are the resolved type receivers of `T.SizeOf`.
	sizeOfTypeSubjects map[sourceTokenKey]Type
	// fileTargets are the canonical file-level selections by file.
	fileTargets map[string][]ast.TargetSelector
	// selectBranchFacts contains accepted ordinary branch contracts, never
	// runtime readiness/commit proofs (select.md §§54,58–59).
	selectBranchFacts   map[*ast.SelectBranch]SelectBranchInfo
	resolvedSelectPlans map[*ast.SelectStatement]ResolvedSelectPlan
	// compileTimeContexts classify every compile-time-required position
	// (cte_contexts.go).
	compileTimeContexts map[ast.Expression]CompileTimeContext
	// detachSites are accepted detach statements by callable, and
	// programTargetKind the Target kind selected before analysis
	// (program_plans.go).
	detachSites       []programDetachSite
	programTargetKind ProgramTargetKind
	// schedulingPoints separates logical scheduling/cancellation from physical
	// scheduler hints at successfully resolved yield calls (scheduling.md §15).
	schedulingPoints map[*ast.CallExpression]ResolvedSchedulingPoint
}

type borrowKind string

const (
	sharedBorrow  borrowKind = "shared"
	mutableBorrow borrowKind = "mutable"
	// rules/memory/arena.md §51: validity dependency, not an exclusive borrow of the Arena owner.
	arenaParentDependency      borrowKind = "arena-parent-dependency"
	deferredUse                borrowKind = "deferred-use"
	deferredReferenceHolderUse borrowKind = "deferred-reference-holder-use"
)

const dynamicArrayLength int64 = -1
const maxReferenceOriginAlternatives = 16

type borrowRecord struct {
	ArenaOwner  string // Display name for a parent-domain dependency; Root keeps canonical domain identity.
	Root        string
	Place       Place
	Holder      string
	Kind        borrowKind
	Token       lexer.Token
	LoopCarried bool
	// Cleanup marks a borrow that code run by the holder's cleanup may use.
	Cleanup bool
}

type localReferenceOrigin struct {
	Name        string
	Token       lexer.Token
	Local       bool
	MatchScoped bool
	Mutable     bool
	Ambiguous   bool
	Unknown     bool
	// Empty marks a stored value that certainly refers to nothing, so a join
	// does not mistake it for a missing fact.
	Empty    bool
	Place    Place
	Places   []Place
	HasPlace bool
	// Contained tracks reference origins stored below an aggregate root. Keys
	// are canonical relative access paths such as ".field" and "[2].view".
	Contained map[string]localReferenceOrigin
	// Arena lists the Arena domains and epochs a stored reference depends on,
	// since a domain has no Place. In a function's return summary the domain
	// is the root of the parameter that lends the Arena. ArenaMixed reports
	// another alternative whose storage is not one of these Arenas.
	// Rules: rules/memory/arena.md — §§ 38, 44.
	Arena      []ReferenceOriginAlternative
	ArenaMixed bool
}

// loopEdgeState is one structured snapshot of every loop-carried semantic
// domain at a break or continue edge: definite assignment, move state,
// close-tracked resources, borrows, local reference origins and ArenaDomain
// generations. Every edge records every domain, so adding a domain cannot
// leave one edge kind without it.
//
// Rules:
//   - rules/control-flow/flowcontrol_while.md — §§28–29 loop-carried state
//   - rules/control-flow/flowcontrol_for.md — §§30–31, 42
//   - rules/corrections/applied/correction25-20260823.md — Part I
type loopEdgeState struct {
	assigned           map[string]bool
	availabilityStates placeAvailabilityStates
	closedResources    resourceLifecycleStates
	borrows            map[string][]borrowRecord
	localRefContainers map[string]localReferenceOrigin
	arenaGenerations   map[string]int
	// referenceOrigins carries outer reference holders' origins across the
	// edge (reference_origin_join.go).
	referenceOrigins map[string]Type
	// knownVariants is the proven variant state at the edge
	// (variant_state_joins.go).
	knownVariants knownVariantSet
}

// loopBreakFrame collects the edge states of the nearest active loop.
type loopBreakFrame struct {
	breaks    []loopEdgeState
	continues []loopEdgeState
}

// edges returns the break edges followed by the continue edges.
func (f loopBreakFrame) edges() []loopEdgeState {
	return append(append([]loopEdgeState(nil), f.breaks...), f.continues...)
}

func (f loopBreakFrame) breakAssigned() []map[string]bool {
	out := make([]map[string]bool, 0, len(f.breaks))
	for _, edge := range f.breaks {
		out = append(out, edge.assigned)
	}
	return out
}

// captureLoopEdgeState snapshots ownership, borrows and lifecycle obligations
// for a loop edge, retaining resolved creation obligations before facts expire.
// Rules: rules/memory/ownership.md §§20–21; rules/concurrency/tasks.md §§4–5;
// rules/control-flow/flowcontrol_while.md §§28–29.
func (a *Analyzer) captureLoopEdgeState() loopEdgeState {
	a.recordResolvedCreationLifecycles()
	return loopEdgeState{
		assigned:           copyAssigned(a.assigned),
		availabilityStates: copyAvailabilityStates(a.availabilityStates),
		closedResources:    copyResourceLifecycleStates(a.closedResources),
		borrows:            copyBorrows(a.borrows),
		localRefContainers: copyLocalRefContainers(a.localRefContainers),
		arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
		referenceOrigins:   captureReferenceOrigins(a.symbols),
		knownVariants:      a.currentKnownVariants(),
	}
}

// clearBinding removes a scoped binding from every domain of the edge.
func (e loopEdgeState) clearBinding(name string, clearMoves bool) {
	if clearMoves {
		clearRootPlaceStateMaps(e.availabilityStates, name)
	}
	delete(e.closedResources, name)
	delete(e.referenceOrigins, name)
	clearLoopBindingReferenceState(e.borrows, e.localRefContainers, name)
}

type genericInstanceKey struct {
	// BoundArguments separates owner arguments from a method's own list.
	// Rules: rules/declarations/generics.md — §§9,18,25.
	BoundArguments string
	Declaration    string
	Arguments      string
	ConstArguments string
}

type sourceTokenKey struct {
	File   string
	Line   int
	Column int
}

func NewAnalyzer() *Analyzer {
	return NewAnalyzerWithDepth(AnalysisStandard)
}

func NewAnalyzerWithDepth(depth AnalysisDepth) *Analyzer {
	if _, err := ParseAnalysisDepth(string(depth)); err != nil {
		depth = AnalysisStandard
	}
	return &Analyzer{
		analysisDepth:       depth,
		analysisBudget:      analysisBudget(depth),
		parameterBudget:     parameterUsageBudget(depth),
		targetUintWidthBits: 64,
		legacyDefaultAST:    true,
		types:               builtinTypes(),
		// rules/types/units.md; correction6.md requires ordinary unit identities
		// to enter Sema through declarations/imported catalogs, never spelling.
		units:                  map[string]UnitDefinition{},
		unitTypeNames:          map[string]bool{},
		shadowedUnitTypes:      map[string]Type{},
		shadowedUnitImpls:      map[*ast.ImplStatement]bool{},
		implementsClauseTokens: map[string]lexer.Token{},
	}
}

// SetLegacyASTDefaultMaterialization controls only the temporary compatibility
// mutation described by rules/mlir/packages/sec-mlir-dialect_package13.md
// section 26. ResolvedStructLiteralPlan is recorded before this helper runs and
// remains the compiler-owned semantic authority regardless of this setting.
func (a *Analyzer) SetLegacyASTDefaultMaterialization(enabled bool) {
	if a != nil {
		a.legacyDefaultAST = enabled
	}
}

func (a *Analyzer) AnalysisDepth() AnalysisDepth { return a.analysisDepth }

func (a *Analyzer) AnalysisBudget() AnalysisBudget { return a.analysisBudget }

// analyzeProgram completes declaration and body producers for one program snapshot,
// then publishes the iterator-specific lowering prerequisite for that snapshot.
// Rules: rules/compiler/compiler_analysis.md — §§9–10,14;
// rules/compiler/compiler_pipeline.md — §§23(3), 27, 33(1).
func (a *Analyzer) analyzeProgram(program *ast.Program) []Error {
	a.recoveryAdmission = nil
	a.recoveredTypes = nil
	a.recoveredCalls = nil
	if program != nil {
		a.recoveryAdmission = map[recoveryAdmissionKey]bool{}
		for _, node := range program.RecoveredSyntax {
			a.recoveryAdmission[recoveryAdmissionKey{node, false}] = true
			a.recoveryAdmission[recoveryAdmissionKey{node, true}] = true
		}
	}
	// attributes.md § 13: source selection precedes ordinary Sema; excluded
	// declarations stay parsed but never enter this analysis.
	a.selectBranchFacts = nil
	a.resolvedSelectPlans = nil
	a.classifyCompileTimeContexts(program)
	program, selectionErrors := a.selectActiveSource(program)
	a.activeProgram = program
	a.prepareCompileTimeEvaluation(program)
	if a.compileTimeCancellation() != nil {
		return nil
	}
	a.ctePending = nil
	a.deferredStatics = nil
	a.deferredChannelConfigurations = nil
	a.resolvedChannelConfigurations = map[*ast.CallExpression]ResolvedChannelConfiguration{}
	a.resolvedOwnerProductions = map[*ast.CallExpression]ResolvedOwnerProduction{}
	a.preparedOwnerDomains = map[sourceTokenKey]string{}
	a.cteMemo = nil
	a.cteMemoDependencies = nil
	a.moveSources = nil
	a.unsafeSites, a.unsafeSiteIndex, a.unsafeContexts = nil, nil, nil
	a.unsafePrefixes, a.usedUnsafePrefixes, a.unsafeAdvisories = nil, nil, nil
	a.dynamicArrayLengthCalls = nil
	a.fixedArrayLengthCalls = nil
	a.stringLengthCalls = nil
	a.stringSubrangeCalls = nil
	a.fixedArrayFillCalls = nil
	a.sizeOfTypeSubjects = nil
	a.detachSites = nil
	a.hardwareFacts = hardware.Facts{}
	a.hardwareFactsValid = false
	a.hardwareImports = nil
	a.hardwareBindings = nil
	a.cleanupIdentities = cleanupIdentityAllocator{}
	a.currentCleanupScope = 0
	a.cleanupScopes = nil
	a.cleanupDefers = nil
	a.cleanupFlow = cleanupFlowState{}
	a.resolvedDeferPlans = nil
	a.deferRequiredOwners = nil
	a.availabilityEnds = nil
	a.deferredResourceSites = nil
	a.ownedCleanupInitializations = nil
	a.ownedCleanupMatchBindings = nil
	a.ownedCleanupHandlerBindings = nil
	a.ownedCleanupLoopBindings = nil
	a.loopBindingScopes = nil
	a.handlerScopes = nil
	a.matchArmScopes = nil
	a.optionBindingArms = nil
	a.matchGuardPlaces = nil
	a.tryGuardPlaces = nil
	a.tryHandlerBindingNodes = nil
	a.loopAssignments = nil
	a.dynamicArrayOwners = nil
	a.temporaryFieldPlaces = nil
	a.temporaryElementRoots = nil
	a.allocationOperationPlans = nil
	a.ownedFieldAssignments = nil
	a.runtimeFieldReplacements = nil
	a.runtimeOwnershipExits = nil
	a.ownedCleanupParameters = nil
	a.ownedPackScopes = nil
	a.changedOwners = nil
	a.currentInitializer = nil
	a.initializerFields = nil
	a.initializerDefaults = nil
	a.ownedCleanupCancellations = nil
	a.ownedCleanupDeclarations = nil
	a.ownedCleanupEmptyDeclarations = nil
	a.ownedCleanupAssignments = nil
	a.placeUses = nil
	a.unionStateUses = nil
	a.incomingMoves = nil
	a.loopStarts = nil
	a.borrowHolders = nil
	a.deferredUses = nil
	a.arenaOperationPlans = nil
	a.arenaDemandBodies = nil
	a.arenaDemandReports = nil
	a.arenaDefaultPlans = nil
	a.compactArenaDefaults = nil
	a.arenaCreations = nil
	a.arenaUses = nil
	a.lifetimeFacts = nil
	a.arenaInvalidations = nil
	// P16 range identities belong to this analysis, never an earlier edit.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — § 26.
	a.placeIdentities.sliceRanges = nil
	a.analyzedContractNodes = map[ast.Contract]bool{}
	a.errors = nil
	a.rawPointerToolingFacts = nil
	a.rawAddressCalls = nil
	a.rawReferenceConversions = map[*ast.MemberExpression]ResolvedRawReferenceConversion{}
	a.rawAccessRequirements = map[sourceTokenKey][]rawAccessRequirement{}
	a.ownerPayloadRequirements = map[sourceTokenKey][]ownerPayloadRequirement{}
	a.analysisSchedule = nil
	a.trustedCoreSources = map[string]bool{}
	a.sourceProvenance = map[string]ast.SourceProvenance{}
	if program != nil {
		for file, provenance := range program.SourceProvenance {
			a.sourceProvenance[filepath.Clean(file)] = provenance
			if provenance == ast.SourceCore {
				a.trustedCoreSources[filepath.Clean(file)] = true
			}
		}
	}
	a.errorKeys = map[string]bool{}
	a.errors = append(a.errors, selectionErrors...)
	a.warnings = nil
	a.explicitDiscardAdvisories = map[*ast.DiscardStatement]Error{}
	a.discardConvergence = map[*ast.DiscardStatement]ResolvedDiscardConvergence{}
	a.implStorageConflicts = nil
	a.symbols = newSymbolTable()
	a.completionSymbols = newSymbolTable()
	a.predeclaredStatic = map[sourceTokenKey]bool{}
	a.moduleVariables = nil
	a.expressionTypes = map[ast.Expression]Type{}
	a.integerLiteralContexts = nil
	a.numericStringConversions = map[ast.Expression]string{}
	a.expectedExpressionTypes = map[ast.Expression]Type{}
	a.bindingIDs = map[sourceTokenKey]BindingID{}
	a.bindingFacts = map[sourceTokenKey]ResolvedBinding{}
	a.forBindingModes = map[sourceTokenKey]ForBindingResolution{}
	a.threadStorageCapacities = map[*ast.CallExpression]string{}
	a.compilerKnownMemberFacts = map[sourceTokenKey]CompilerKnownMember{}
	a.compilerKnownValueFacts = map[sourceTokenKey]CompilerKnownValue{}
	a.resolvedTestMetadata = map[*ast.TestDeclaration]ResolvedTestMetadata{}
	a.resolvedTests = nil
	a.resolvedCalls = map[*ast.CallExpression]ResolvedCall{}
	a.foreignPointerCalls = map[*ast.CallExpression]Function{}
	a.foreignCallbacks = map[*ast.CallExpression]ResolvedForeignCallback{}
	a.functionValueInstances = map[ast.Expression]Function{}
	a.namedFunctionTargets = map[ast.Expression]Function{}
	a.receiverMoves = nil
	a.typePackByValueLoops = nil
	a.typePackLoopBorrows = nil
	a.sequenceLoopBorrows = nil
	a.typePackIndexes = nil
	a.typePackIndexReaders = nil
	a.typePackBorrowedIndexes = nil
	a.typePackIndexLimits = nil
	a.typePackForwards = nil
	a.resolvedForeignBufferExtents = map[*ast.CallExpression][]ResolvedForeignBufferExtent{}
	a.resolvedTestingOperations = map[*ast.CallExpression]ResolvedTestingOperation{}
	a.subtestBodies = map[*ast.LambdaExpression]*ast.TestDeclaration{}
	a.subtestOwnedCaptures = map[*ast.LambdaExpression][]ownedCleanupParameter{}
	a.subtestBorrowCaptureFacts = map[sourceTokenKey]ReferenceFacts{}
	a.resolvedInterpolationPlans = map[*ast.InterpolatedStringLiteral]ResolvedInterpolationPlan{}
	a.stringConcatPlans = map[ast.Expression]StringConcatPlan{}
	a.confusableSkeletons = map[string]string{}
	a.confusableModuleIndex = map[string]map[string][]confusableDeclaration{}
	a.stringMaterializationSites = map[ast.Expression]stringMaterializationSite{}
	a.protectedStringMaterializations = map[ast.Expression]bool{}
	a.setLiteralSites = map[*ast.SetLiteral]setLiteralSite{}
	a.protectedSetLiterals = map[*ast.SetLiteral]bool{}
	a.resolvedSetLiterals = map[*ast.SetLiteral]ResolvedSetLiteralPlan{}
	a.stringAppends = map[ast.Expression]ResolvedStringAppend{}
	a.stringAppendSites = map[ast.Expression]stringMaterializationSite{}
	a.protectedStringAppends = map[ast.Expression]bool{}
	a.checkedConversions = map[ast.Expression]checkedConversion{}
	a.protectedCheckedConversions = map[ast.Expression]bool{}
	a.arenaGenericRequirements = map[sourceTokenKey][]arenaGenericRequirement{}
	a.genericInstantiations = map[sourceTokenKey]genericInstantiation{}
	a.receiverFieldTypes = map[sourceTokenKey]Type{}
	a.genericEmptyFields = map[sourceTokenKey][]emptyReceiverField{}
	a.genericConstraintCalls = map[sourceTokenKey][]genericConstraintCall{}
	a.fallibleConversionRelations = map[ast.Expression]ConversionFailureKind{}
	a.resolvedForIterations = map[*ast.ForStatement]ResolvedForIteration{}
	a.iteratorLoweringRequirements = map[*ast.ForStatement]*iteratorLoweringRequirement{}
	a.iteratorLoweringProgram = nil
	a.completedProgram, a.completedErrors = nil, nil
	a.interfaceConformanceFacts = nil
	a.namedFunctionTypeIntroductions = nil
	a.floatContractConstants = nil
	a.floatCheckedGetters = nil
	a.structEqualities = nil
	a.membershipEqualities = nil
	a.collectionSearches = nil
	a.interfaceSetterErrorRefs = nil
	a.interfaceSetterErrors = nil
	a.activeCollectionIterations = nil
	a.structural = structuralSummaries{}
	a.iterationDependencies = map[*ast.ForStatement]ForIterationDependencies{}
	a.activeIterationDependencies = nil
	a.iterationDependencyProbe = false
	a.resolvedConstructions = map[*ast.NewExpression]ResolvedConstruction{}
	a.constructionSignatures = map[*ast.NewExpression][]ConstructionSignature{}
	a.resolvedOperators = map[ast.Expression]ResolvedOperator{}
	a.resolvedShapedMultiplies = map[*ast.InfixExpression]ResolvedShapedMultiply{}
	a.resolvedLogicalFlows = map[*ast.InfixExpression]ResolvedLogicalFlow{}
	a.resolvedIfFlows = map[*ast.IfStatement]ResolvedIfFlow{}
	a.resolvedWhileFlows = map[*ast.WhileStatement]ResolvedWhileFlow{}
	a.resolvedCompoundAssignments = map[*ast.AssignmentStatement]ResolvedOperator{}
	a.constrainedUpdates = nil
	a.constrainedOperators = nil
	a.resolvedRangeMemberships = map[*ast.InfixExpression]ResolvedRangeMembership{}
	a.resolvedRangeAppends = map[*ast.CallExpression]ResolvedArrayLiteralEntry{}
	a.runeArrayMaterializations = nil
	a.stringArrayMaterializations = nil
	a.dynamicArrayFills = nil
	a.coreArrayMaterializationSites = nil
	a.stringMaterializerSites = nil
	a.stringFills = nil
	a.unitConversionPlans = map[ast.Expression]UnitConversionPlan{}
	a.durationConversions = map[ast.Expression]DurationConversionPlan{}
	a.roundedConversions = map[ast.Expression]RoundedConversionPlan{}
	a.explicitUnitConversions = map[ast.Expression]ExplicitUnitConversionPlan{}
	a.synthesizedStructTypes = map[*ast.StructLiteral]Type{}
	a.synthesizedArenaDiscriminators = map[*ast.StructLiteral]string{}
	a.synthesizedArenaOrdinals = map[sourceTokenKey]int{}
	a.comparisonConstantOperands = map[ast.Expression]*big.Int{}
	a.resolvedSwitchFlows = map[*ast.SwitchStatement]ResolvedSwitchFlow{}
	a.resolvedStatementFlows = map[ast.Statement]ResolvedStatementFlow{}
	a.resolvedEnumCaseOwners = map[*ast.MemberExpression]Type{}
	a.numericUnitOwners = map[*ast.MemberExpression]Type{}
	a.resolvedEnumConstants = map[ast.Expression]*big.Int{}
	a.resolvedEnumConversions = map[ast.Expression]ResolvedEnumConversion{}
	a.enumConversionCalls = nil
	a.provenEnumStrings = nil
	a.resolvedNumericConversionPlans = map[*ast.CallExpression]ResolvedNumericConversionPlan{}
	a.resolvedDecimalConversionPlans = map[ast.Expression]ResolvedDecimalConversionPlan{}
	a.resolvedDecimalOperatorPlans = map[ast.Node]ResolvedDecimalOperatorPlan{}
	a.resolvedDecimalMemberPlans = map[ast.Node]ResolvedDecimalMemberPlan{}
	a.resolvedNamedContractConversions = map[*ast.CallExpression]ResolvedNamedContractConversion{}
	a.decimalConstantConversions = nil
	a.allocationContextRequirements = nil
	a.stringContextRequirements = nil
	a.ownedArenaContextRequirements = nil
	a.dynamicArrayContextRequirements = nil
	a.buildInfoCalls = nil
	a.resolvedIntegerConversions = map[*ast.CallExpression]ResolvedIntegerConversion{}
	a.resolvedNamedConversions = map[*ast.CallExpression]ResolvedNamedConversion{}
	a.resolvedTransferPlans = map[ast.Expression]ResolvedTransferPlan{}
	a.transferDestinations = nil
	a.resolvedForRangeSteps = map[*ast.ForStatement]*big.Int{}
	a.resolvedForRangeProgressions = nil
	a.resolvedAssertions = map[*ast.AssertStatement]ResolvedAssertion{}
	a.resolvedExplicitPanics = map[*ast.PanicStatement]ResolvedExplicitPanic{}
	a.resolvedInlineAsm = map[*ast.AsmStatement]ResolvedInlineAsm{}
	a.resolvedConditionFacts = map[ast.Expression]ResolvedConditionFact{}
	a.placeRootIDs = map[sourceTokenKey]PlaceRootID{}
	a.synchronizationResources = map[ast.Expression]SynchronizationResourceFact{}
	a.resourceIdentityDomain = NewSynchronizationResourceSnapshot()
	a.resolvedTries = map[*ast.TryExpression]ResolvedTry{}
	a.resolvedTryPlans = map[*ast.TryExpression]ResolvedTryPlan{}
	a.resolvedTryAssignments = map[*ast.TryAssignmentStatement]ResolvedTryAssignment{}
	a.resolvedMatchPlans = map[*ast.MatchExpression]ResolvedMatchPlan{}
	a.matchSubjectPlaces = nil
	a.resolvedCallReferences = map[*ast.CallExpression]ReferenceFacts{}
	a.resolvedPropertyReferences = map[ast.Expression]ReferenceFacts{}
	a.resolvedCallOkReferences = map[*ast.CallExpression]ReferenceFacts{}
	a.resolvedCompareExchanges = map[*ast.CallExpression]ResolvedCompareExchange{}
	a.resolvedAtomicMemoryOperations = map[*ast.CallExpression]ResolvedAtomicMemoryOperation{}
	a.resolvedAtomicFences = map[*ast.CallExpression]string{}
	a.atomicCapabilities = nil
	a.resolvedMutexTargetCapabilities = map[*ast.CallExpression]ResolvedMutexTargetCapability{}
	a.resolvedThreadCurrentCapabilities = map[*ast.CallExpression]ResolvedThreadCurrentCapability{}
	a.staticBindings = map[sourceTokenKey]ResolvedStatic{}
	a.receiverReborrows = map[ast.Expression]ReferenceFacts{}
	a.matchTerminationPlans = map[*ast.MatchExpression]ResolvedMatchPlan{}
	a.matchArmFlows = map[*ast.MatchArm]ResolvedMatchArmFlow{}
	a.resolvedOptionIfBindings = map[*ast.IfStatement]ResolvedOptionIfBinding{}
	a.resolvedAvailabilityTests = map[*ast.AvailabilityExpression]ResolvedAvailabilityTest{}
	a.logicalRHSAvailability = map[*ast.InfixExpression]branchAnalysis{}
	a.resolvedStateTests = map[*ast.StateTestExpression]ResolvedStateTest{}
	a.resolvedLambdaCaptures = map[*ast.LambdaExpression][]CaptureRecord{}
	a.lambdaBorrowCaptures = map[*ast.LambdaExpression][]lambdaBorrowCapture{}
	a.staticWriteFacts = staticWriteFacts{}
	a.spawnBlockCallables = map[*ast.SpawnExpression]*ast.LambdaExpression{}
	a.spawnBlockReturnTypes = map[*ast.LambdaExpression]Type{}
	a.spawnReturnProbe = nil
	a.spawnResults = map[sourceTokenKey]ResolvedSpawnResult{}
	a.spawnTransfers = map[sourceTokenKey]SpawnTransferFact{}
	a.resolvedCallableIdentities = map[ast.Expression]ResolvedCallableIdentity{}
	a.callableExpressions, a.callableArms, a.pendingFunctionValueCalls, a.declaredMethodNames = nil, nil, nil, nil
	a.resolvedCallableTargets = map[ast.Expression]resolvedCallableTargets{}
	a.resolvedClosureCreations = map[*ast.LambdaExpression]ClosureCreationSummary{}
	a.resolvedArrayLiteralPlans = map[*ast.ArrayLiteral]ResolvedArrayLiteralPlan{}
	a.resolvedArrayIndexPlans = map[*ast.IndexExpression]ResolvedArrayIndexPlan{}
	a.resolvedPlaces = map[ast.Expression]Place{}
	a.resolvedSequenceProjections = map[ast.Expression]PlaceProjection{}
	a.resolvedReferencePlans = map[ast.Expression]ResolvedReferencePlan{}
	a.resolvedSliceCreationPlans = map[*ast.RefExpression]ResolvedSliceCreationPlan{}
	a.stringRanges = map[*ast.SliceExpression]ResolvedStringRangePlan{}
	a.resolvedSliceLengthPlans = map[ast.Expression]ResolvedSliceLengthPlan{}
	a.resolvedReferenceUses = map[ast.Expression]ResolvedReferenceUse{}
	a.foldedPathReads = map[ast.Expression]bool{}
	a.resolvedHolderReads = map[*ast.Identifier]ReferenceFacts{}
	a.resolvedContainedReads = map[ast.Expression]ReferenceFacts{}
	a.referenceParameterFacts = map[sourceTokenKey]ReferenceFacts{}
	a.receiverFacts = map[sourceTokenKey]ReferenceFacts{}
	a.implicitReceiverUses = map[*ast.Identifier]ImplicitReceiverUse{}
	a.referenceLifetimeEnds = nil
	a.resolvedListIndexPlans = map[*ast.IndexExpression]ResolvedListIndexPlan{}
	a.resolvedSliceIndexPlans = map[*ast.IndexExpression]ResolvedSliceIndexPlan{}
	a.resolvedDynamicArrayIndexPlans = map[*ast.IndexExpression]ResolvedDynamicArrayIndexPlan{}
	a.resolvedMapIndexPlans = map[*ast.IndexExpression]ResolvedMapIndexPlan{}
	a.activeConditionFacts = nil
	a.conditionBindingVersions = map[string]uint64{}
	a.conditionProofBarrier = 0
	a.conditionCallBarrier = 0
	a.arenaHeadroom = arenaHeadroomState{}
	a.arenaHeadroomPlans = nil
	a.callableRequirementChecks = nil
	a.collectionTransactions = nil
	a.staticConsumptionReported = nil
	a.pendingCollectionTransactions = map[*ast.CallExpression]Place{}
	a.booleanTransactions = map[*ast.CallExpression]bool{}
	a.matchTransactionSource = nil
	a.arenaHeadroomBarrier = 0
	a.arrayIndexMutationEpoch = 0
	a.resolvedUnionConstructions = map[ast.Expression]ResolvedUnionConstruction{}
	a.resolvedStructLiteralPlans = map[*ast.StructLiteral]ResolvedStructLiteralPlan{}
	a.resolvedStructMemberPlans = map[*ast.MemberExpression]ResolvedStructMemberPlan{}
	a.resolvedRegisterFields = map[*ast.MemberExpression]ResolvedRegisterFieldPlan{}
	a.resolvedRegisterWrites = map[*ast.AssignmentStatement]ResolvedRegisterWriteProof{}
	a.resolvedRegisterConversions = nil
	a.tryProtections = nil
	a.softwareOnlyRegisterMembers = nil
	a.hardwareOnlyRegisterMembers = nil
	a.resolvedRegisterOperations = nil
	a.registerWriteTargets = nil
	a.registerMemberUses = nil
	a.resolvedPropertyAccesses = map[ast.Expression]ResolvedPropertyAccess{}
	a.nextBindingID = 1
	a.definitionTokens = map[sourceTokenKey][]lexer.Token{}
	a.callGraph = newCallGraph()
	a.callGraph.syntaxOrigins = prepareGraphSyntaxOrigins(program)
	a.generatedIdentities = NewGeneratedIdentityIndex(program)
	a.escapeAnalysis = newEscapeAnalysis()
	a.parameterUsageAnalysis = newParameterUsageAnalysis()
	a.pitfallAnalysis = newPitfallAnalysis()
	a.resolvedStateRequirements = map[ast.Expression]ResolvedStateRequirement{}
	a.pitfallDiagnosticOwners = map[pitfallRootCause]int{}
	a.boundsDiagnostics = map[sourceTokenKey]int{}
	a.boundsFindings = map[sourceTokenKey][]PitfallFinding{}
	a.boundsIncomplete = map[sourceTokenKey]bool{}
	a.currentCallable = ""
	a.callGraphPathReachable = true
	a.spawnCallExpression = nil
	a.spawnCallExecution = ""
	a.typeDefinitionTokens = map[string]lexer.Token{}
	a.invalidTypeDeclarations = map[sourceTokenKey]bool{}
	a.genericTypeDefinitions = nil
	a.genericParameterFacts = map[sourceTokenKey]GenericParameterFact{}
	a.openErrorObligationsReady = false
	a.openErrorObligationList = nil
	a.implGenericParameterTargets = map[*ast.GenericParameter]string{}
	a.customFreeDeclarations = map[string]lexer.Token{}
	a.noPanicAccessors = nil
	a.noPanicLambdas = nil
	a.bodyAttributeSets = nil
	a.noPanicLambdaSeen = map[*ast.LambdaExpression]bool{}
	a.atomicFenceOrders = map[*ast.CallExpression]string{}
	a.schedulingPoints = map[*ast.CallExpression]ResolvedSchedulingPoint{}
	a.invalidInterfaceInheritance = map[string]bool{}
	a.registerDeclarations = map[string]*ast.TypeDeclStatement{}
	a.registerResolutionState = map[string]uint8{}
	a.registerWidthConstants = map[string]map[string]*big.Int{}
	a.moduleImmutableBindings = map[string]map[string]*ast.LetStatement{}
	a.atomicTypeUses = map[sourceTokenKey]atomicTypeUse{}
	a.resolvedSourceTypeUses = map[sourceTokenKey]resolvedSourceTypeUse{}
	a.moduleSurfaces = map[string]map[string]moduleDeclaration{}
	a.importBindings = map[string]map[string]moduleDeclaration{}
	a.unitConversionSuggestions = nil
	a.constInts = map[string]*big.Int{}
	a.assigned = map[string]bool{}
	a.availabilityStates = placeAvailabilityStates{}
	a.closedResources = resourceLifecycleStates{}
	a.borrows = map[string][]borrowRecord{}
	a.localRefContainers = map[string]localReferenceOrigin{}
	a.expressionReferenceOrigins = map[ast.Expression]localReferenceOrigin{}
	a.spreadReferents = map[*ast.SpreadExpression]ast.Expression{}
	a.exclusiveAccesses = nil
	a.arenaGenerations = map[string]int{}
	a.functions = map[string][]Function{}
	a.declaredCallableGuarantees = map[sourceTokenKey]DeclaredCallableGuarantees{}
	a.externSymbols = map[string]Function{}
	a.mutablyBorrowingCallables = nil
	a.registerCompilerKnownFunctions()
	a.registerOwnerBorrowMembers()
	a.implBlocks = map[string]lexer.Token{}
	a.implBlockModules = map[string]string{}
	a.validImplStatements = map[*ast.ImplStatement]bool{}
	a.currentImplTarget = ""
	a.currentImplRoot = ""
	a.currentModule = ""
	a.currentSourceFile = ""
	a.genericTypes = nil
	a.genericTypeInstances = map[genericInstanceKey]Type{}
	a.genericFuncInstances = map[genericInstanceKey]Function{}
	a.currentFunctionName = ""
	a.currentFunctionReturn = Type{}
	a.currentFunctionToken = lexer.Token{}
	a.currentFunctionMetadata = Function{}
	a.currentFunctionSummary = localReferenceOrigin{}
	a.hasCurrentFunctionSummary = false
	a.currentTest = nil
	a.summaryPass = false
	a.inFunctionBody = false
	a.inLambda = false
	a.lambdaOuterSymbols = nil
	a.inUnsafe = false
	a.switchCaseBody = nil
	a.inDeferBlock = false
	a.suppressPlaceRootRead = 0
	a.placeBaseExpr = nil
	a.loopBackedgePlaces = nil
	a.cancellableDepth = 0
	a.executionRequirements = nil
	a.executionRequirementInvocations = nil
	a.executionContracts = nil
	a.loopDepth = 0
	a.loopBreakFrames = nil
	a.scopeDepth = 0
	a.allocationContext = AllocationContext{Available: false, Origin: StorageOriginUnknown}
	if a.rejectUnimplementedExecutionContracts(program) {
		return cloneSemanticErrors(a.errors)
	}
	a.validateReservedDeclarationNames(program)
	a.validateModuleDeclaration(program)
	a.validateModuleDeclarationNamespace(program)
	a.registerImportBindings(program)
	a.analyzeHardwareDeclarations(program)
	a.validateTestDeclarations(program)
	a.validateAttributeSemantics(program)
	a.registerTypeDeclarations(program)
	a.collectCAliasDeclarations(program)
	a.collectCompileTimeIntegerBindings(program)
	a.validateCallableGuaranteeArguments(program)
	a.registerImplTypeDeclarations(program)
	a.validateNestedTypeNames(program)
	// Nested types have their names here, so a free of one is found too.
	a.registerCustomFreeDeclarations(program)
	a.recordImplNavigation(program)
	a.analyzeInterfaceDeclarations(program)
	a.analyzeEarlyEnumDeclarations(program)
	// Unit facts must be complete before named types and fields copy them.
	// Rules: rules/types/units.md — Validation of metadata; Compiler semantic representation.
	a.analyzeUnitMetadata(program)
	a.analyzeTypeDeclarations(program)
	a.analyzeEnumDeclarations(program)
	a.analyzeImplTypeDeclarations(program)
	a.refreshTypesResolvedThroughNestedImplDeclarations(program)
	a.completeCAliases()
	a.rejectNonConvergingTypes()
	a.applyCustomFreeDeclarations()
	a.refreshInterfaceSignatureTypes()
	a.validateStructLayoutCycles(program)
	a.validateStructLayoutModifiers(program)
	a.validateForeignStructs(program)
	a.predeclareModuleStaticStorage(program)
	a.predeclareUntypedStatics(program, false)
	a.registerImplDeclarations(program)
	a.withdrawRejectedStatics()
	a.registerFunctionDeclarations(program)
	// Again with every callee known: a call may lend receiver storage to a
	// `ref mut` parameter of a function.
	a.resolveImplMethodReceiverMutability(program)
	a.registerDeferredStatics(program)
	for _, check := range a.associatedInitializers {
		check()
	}
	a.validateStaticInitialization(program)
	for _, supply := range a.associatedDefaults {
		supply()
	}
	a.associatedInitializers, a.associatedDefaults = nil, nil
	a.validateInterfaceConformance()
	a.runSemanticAnalysisPipeline(program)
	a.validateModuleSurface(program)
	a.validateInterruptEntryCalls(program)
	instances := a.typePackInstances()
	a.checkTypePackByValueLoops(instances)
	a.checkTypePackIndexLimits(instances)
	a.validateResolvedFloatLiterals()
	a.validateResolvedDecimalLiterals()
	a.validateResolvedIntegerLiterals()
	a.resolveRegisterHardwareRequests()
	a.checkRegisterReceiverRequirements()
	a.analyzeShadowKnowledge(program)
	a.iteratorLoweringProgram = program
	// Advisory promotion must not change mandatory ownership/effect analysis.
	// Rules: rules/control-flow/discard.md — §§5,38.
	a.emitExplicitDiscardAdvisories()
	a.emitArenaResetHeadroomAdvisories()
	a.emitUncheckedContractAdvisories()
	a.executeDeferredStaticInitializers(program)
	a.executeChannelConfigurations(program)
	a.checkFloatTargetCapabilities()
	a.freezeStaticScalarInitializers()
	a.reportUnusedUnsafePrefixes()
	a.reportUnusedDeclarations(program)
	a.explainUnavailableVariants()
	// Holder and contained reads take their borrow identities after every
	// other identity, so they never renumber existing facts.
	a.allocateHolderReadIdentities()
	a.freezeUnionConstructionPreparations()
	a.completedProgram, a.completedErrors = program, cloneSemanticErrors(a.errors)

	return cloneSemanticErrors(a.errors)
}

// validateTestDeclarations validates the source-level portion of canonical
// test identity without registering tests as ordinary callable functions.
// Filename and TestCompilationPlan membership are independent requirements.
//
// Rules:
//   - rules/tooling/testing.md — §4.2 "Test declaration location", §§25–26 "TestCompilationPlan"
//   - rules/tooling/testing.md — §5.4 "Name requirement"
//   - rules/tooling/testing.md — §6 "Test identity"
//   - rules/tooling/diagnostics.md — §§12 and 30 "Diagnostic registry" and "Testing requirements"
func (a *Analyzer) validateTestDeclarations(program *ast.Program) {
	seen := map[string]lexer.Token{}
	a.withProgramModules(program, func(statement ast.Statement) {
		declaration, ok := statement.(*ast.TestDeclaration)
		if !ok || declaration == nil {
			return
		}
		valid := !declaration.Invalid
		if !strings.HasSuffix(filepath.Base(declaration.Token.File), "_test.sec") {
			a.addErrorAtTokenWithID(
				declaration.Token,
				diagnostics.TestDeclarationOutsideTestFile,
				"test declarations are only allowed in *_test.sec files",
			)
			valid = false
		} else if a.CompilationMode() != CompilationTest {
			endLine, endColumn := declaration.Token.EndPosition()
			a.appendError(Error{ID: diagnostics.TestDeclarationOutsideTestPlan, Severity: diagnostics.SeverityError,
				File: declaration.Token.File, Line: declaration.Token.Line, Column: declaration.Token.Column, EndLine: endLine, EndColumn: endColumn,
				Message: "test declarations require a TestCompilationPlan; this is a production compilation",
				Help:    "Use sec test to compile test declarations, or exclude *_test.sec files from the production source selection."})
			valid = false
		}
		if declaration.Name == nil {
			return
		}
		if declaration.Name.Value == "" {
			a.addErrorAtTokenWithID(
				declaration.Name.Token,
				diagnostics.EmptyTestName,
				"test name must be a non-empty string literal",
			)
			return
		}
		key := a.currentModule + "\x00" + declaration.Name.Value
		if previous, exists := seen[key]; exists {
			a.addErrorAtTokenWithPreviousID(
				declaration.Name.Token,
				previous,
				diagnostics.DuplicateTestIdentity,
				"duplicate test %q in module %s",
				declaration.Name.Value,
				moduleDisplayName(a.currentModule),
			)
			return
		}
		seen[key] = declaration.Name.Token
		if valid {
			a.recordResolvedTestMetadata(declaration)
		}
	})
}

// refreshTypesResolvedThroughNestedImplDeclarations closes the forward
// declaration cycle permitted by rules/declarations/impl.md sections 6 and 10:
// a module-level struct may store a qualified nested type whose definition is
// owned by the struct's impl. Package 13 requires the resulting field to carry
// the nested struct's qualified identity, not the InvalidType placeholder used
// during declaration registration.
//
// A component may itself hold a placeholder, so each declaration is resolved
// again after the ones it names, once; a recursive type keeps the reference to
// its own declaration.
func (a *Analyzer) refreshTypesResolvedThroughNestedImplDeclarations(program *ast.Program) {
	declarations := map[string]func(){}
	modules := map[string]string{}
	order := []string{}
	add := func(name string, resolve func()) {
		if _, exists := declarations[name]; !exists {
			declarations[name], modules[name] = resolve, a.currentModule
			order = append(order, name)
		}
	}
	a.withProgramModules(program, func(statement ast.Statement) {
		if impl, ok := statement.(*ast.ImplStatement); ok {
			a.addNestedTypeResolvers(impl, add)
			return
		}
		declaration, ok := statement.(*ast.TypeDeclStatement)
		if !ok || declaration == nil || declaration.Name == nil || !declaration.Union && declaration.StructType == nil {
			return
		}
		name := declaration.Name.Value
		add(name, func() {
			a.withGenericTypeParameters(declaration.GenericParameters, func() {
				implements := a.types[name].Implements
				var typ Type
				if declaration.Union {
					typ = a.typeFromUnionDeclaration(name, declaration)
				} else {
					typ = a.typeFromStructDeclaration(declaration)
				}
				typ.Implements = implements
				a.types[name] = typ
			})
		})
	})
	visited, refreshed := map[string]bool{}, map[string]bool{}
	var refresh func(name string)
	refresh = func(name string) {
		if visited[name] {
			return
		}
		visited[name] = true
		stale := false
		seen := map[string]bool{}
		for _, component := range storedTypes(a.types[name]) {
			walkStoredTypes(component, seen, func(part Type) {
				if _, declared := declarations[part.Name]; declared {
					refresh(part.Name)
				}
				resolved, known := a.types[part.Name]
				stale = stale || refreshed[part.Name] || part.Kind == InvalidType && (part.Name == "" || known && resolved.Kind != InvalidType && part.Name != name)
			})
		}
		if !stale {
			return
		}
		refreshed[name] = true
		previous := a.currentModule
		a.currentModule = modules[name]
		declarations[name]()
		a.currentModule = previous
		// A generic instance built before holds the old copy.
		maps.DeleteFunc(a.genericTypeInstances, func(_ genericInstanceKey, instance Type) bool {
			holds := instance.Name == name
			walkStoredTypes(instance, map[string]bool{}, func(part Type) { holds = holds || part.Name == name })
			return holds
		})
	}
	for _, name := range order {
		refresh(name)
	}
}

// storedTypes lists the types of the fields and payloads a declaration stores.
// Rules: rules/declarations/unions.md — "Payloads"; rules/declarations/struct.md — § 16.
func storedTypes(typ Type) []Type {
	stored := []Type{}
	for _, field := range typ.Fields {
		stored = append(stored, field.Type)
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil {
			stored = append(stored, *variant.Payload)
		}
		for _, field := range variant.PayloadFields {
			stored = append(stored, field.Type)
		}
	}
	return stored
}

// walkStoredTypes visits typ and, once per named type, its element, arguments,
// fields and payloads: `Option[Status]` and `Status[4]` both name Status.
// Rules: rules/foundations/names_scopes_visibility.md — source-order independence.
func walkStoredTypes(typ Type, seen map[string]bool, visit func(Type)) {
	visit(typ)
	if key := canonicalTypeIdentity(typ); typ.Name != "" {
		if seen[key] {
			return
		}
		seen[key] = true
	}
	if typ.Element != nil {
		walkStoredTypes(*typ.Element, seen, visit)
	}
	for _, part := range append(storedTypes(typ), typ.TypeArgs...) {
		walkStoredTypes(part, seen, visit)
	}
}

func (a *Analyzer) Warnings() []Error {
	return cloneSemanticErrors(a.warnings)
}

func (a *Analyzer) TypeOf(expr ast.Expression) (Type, bool) {
	if expr == nil {
		return Type{}, false
	}
	if inferred, ok := a.expressionTypes[expr]; ok && inferred.Kind != InvalidType {
		return inferred, true
	}
	inferred, _ := a.inferExpression(expr)
	if inferred.Kind == InvalidType {
		return Type{}, false
	}
	return inferred, true
}

// DefinitionsAt returns the declarations resolved by Sema for one source
// token. Most valid uses have exactly one declaration; unresolved or ambiguous
// source may have none or several.
func (a *Analyzer) DefinitionsAt(file string, line int, column int) []lexer.Token {
	definitions := a.definitionTokens[sourceTokenKey{File: file, Line: line, Column: column}]
	return append([]lexer.Token(nil), definitions...)
}

// CompilerKnownMemberAt returns the canonical registry entry resolved for a
// source selector. Tooling consumes this Sema fact instead of duplicating
// member-name or receiver-category rules.
func (a *Analyzer) CompilerKnownMemberAt(file string, line int, column int) (CompilerKnownMember, bool) {
	member, ok := a.compilerKnownMemberFacts[sourceTokenKey{File: file, Line: line, Column: column}]
	if !ok {
		return CompilerKnownMember{}, false
	}
	return withSyntheticMetadata(member), true
}

// EscapeAnalysis returns an immutable snapshot of escape facts and callable
// summaries produced by the most recent analysis.
func (a *Analyzer) EscapeAnalysis() *EscapeAnalysis {
	return a.escapeAnalysis.clone()
}

// ParameterUsageAnalysis returns an immutable snapshot of the demands derived
// from the most recent completed semantic analysis.
func (a *Analyzer) ParameterUsageAnalysis() *ParameterUsageAnalysis {
	return a.parameterUsageAnalysis.clone()
}

// PitfallAnalysis returns an immutable snapshot of structured pitfall results
// produced from facts recorded by the most recent completed semantic analysis.
func (a *Analyzer) PitfallAnalysis() *PitfallAnalysis {
	return a.pitfallAnalysis.clone()
}

// recordCompilerKnownEffects publishes effects owned by the canonical member
// registry. See compiler_known_members.md and volatile.md sections 9 and 38.
func (a *Analyzer) recordCompilerKnownEffects(member CompilerKnownMember, source lexer.Token) {
	if a.summaryPass || !a.callGraphPathReachable {
		return
	}
	for _, kind := range member.Effects {
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: kind, Source: source})
	}
}

// recordArrayIndexEffect publishes the ordinary runtime bounds effect required
// by rules/mlir/packages/sec-mlir-dialect_package14.md section 54. Proven-safe
// and validated fallible indexes use the same boundary to remove the effect.
func (a *Analyzer) recordArrayIndexEffect(expr *ast.IndexExpression, plan ResolvedArrayIndexPlan) {
	if a.summaryPass || expr == nil {
		return
	}
	source := expressionToken(expr)
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, source)
	if !a.callGraphPathReachable || plan.CheckKind != ArrayIndexRuntimeCheck || plan.FailureMode != ArrayIndexFailureOrdinary {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicBounds, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonBoundsFailure}})
}

// recordListIndexEffect publishes the mandatory ordinary list bounds check as
// a may-panic effect without claiming any lowering representation.
//
// Rules:
//   - rules/collections/collections.md — §8.3 "Bounds"
func (a *Analyzer) recordListIndexEffect(expr *ast.IndexExpression, plan ResolvedListIndexPlan) {
	if a.summaryPass || expr == nil {
		return
	}
	source := expressionToken(expr)
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, source)
	if !a.callGraphPathReachable || plan.CheckKind != ArrayIndexRuntimeCheck || plan.FailureMode != ArrayIndexFailureOrdinary {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicBounds, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonBoundsFailure}})
}

func (a *Analyzer) recordDefinition(token lexer.Token) {
	if !validDefinitionToken(token) {
		return
	}
	a.setDefinitions(token, token)
}

func (a *Analyzer) bindDefinition(use lexer.Token, declaration lexer.Token) {
	if !validDefinitionToken(use) || !validDefinitionToken(declaration) {
		return
	}
	if _, exists := a.definitionTokens[sourceTokenLocation(use)]; exists {
		return
	}
	a.setDefinitions(use, declaration)
}

func (a *Analyzer) bindDefinitions(use lexer.Token, declarations []lexer.Token) {
	if !validDefinitionToken(use) {
		return
	}
	valid := make([]lexer.Token, 0, len(declarations))
	seen := map[sourceTokenKey]bool{}
	for _, declaration := range declarations {
		if !validDefinitionToken(declaration) {
			continue
		}
		a.checkProductionDependsOnTest(use, declaration)
		key := sourceTokenLocation(declaration)
		if seen[key] {
			continue
		}
		seen[key] = true
		valid = append(valid, declaration)
	}
	if len(valid) == 0 {
		return
	}
	a.writeDefinitions(sourceTokenLocation(use), valid)
}

func (a *Analyzer) setDefinitions(use lexer.Token, declarations ...lexer.Token) {
	a.bindDefinitions(use, declarations)
}

func sourceTokenLocation(token lexer.Token) sourceTokenKey {
	return sourceTokenKey{File: token.File, Line: token.Line, Column: token.Column}
}

func validDefinitionToken(token lexer.Token) bool {
	return token.Line > 0 && token.Column > 0
}

func (a *Analyzer) registerTypeDefinition(name string, token lexer.Token) {
	if name == "" || !validDefinitionToken(token) {
		return
	}
	a.typeDefinitionTokens[name] = token
	a.recordDefinition(token)
}

func (a *Analyzer) Types() map[string]Type {
	out := make(map[string]Type, len(a.types))
	for name, typ := range a.types {
		out[name] = typ
	}
	return out
}

func (a *Analyzer) IntrinsicTypes() map[string]Type {
	out := map[string]Type{}
	for name, typ := range a.types {
		if typ.Intrinsic {
			out[name] = typ
		}
	}
	return out
}

func (a *Analyzer) Functions() map[string][]Function {
	out := make(map[string][]Function, len(a.functions))
	for name, functions := range a.functions {
		out[name] = append([]Function(nil), functions...)
	}
	return out
}

func (a *Analyzer) Symbols() map[string]Symbol {
	out := make(map[string]Symbol, a.symbols.len()+a.completionSymbols.len())
	for name, symbol := range a.completionSymbols.all() {
		out[name] = cloneSymbol(symbol)
	}
	for name, symbol := range a.symbols.all() {
		out[name] = cloneSymbol(symbol)
	}
	return out
}

// withProgramModules supplies declaration module and source-file context to
// each semantic pass, restoring both when nested visits complete.
// Rules: rules/foundations/names_scopes_visibility.md — §§3, 12.3, 19.
func (a *Analyzer) withProgramModules(program *ast.Program, visit func(ast.Statement)) {
	previousFile := a.currentSourceFile
	previous := a.currentModule
	module := ""
	for _, stmt := range program.Statements {
		a.checkAnalysisCancellation()
		if isNilStatement(stmt) {
			continue
		}
		if moduleStmt, ok := stmt.(*ast.ModuleStatement); ok {
			module = moduleStmt.Path
			continue
		}
		a.currentModule = module
		a.currentSourceFile = statementToken(stmt).File
		visit(stmt)
	}
	a.currentModule = previous
	a.currentSourceFile = previousFile
}

// validateModuleDeclaration requires every source file to declare exactly one
// module. A module may span several files, each with its own declaration,
// but one file cannot hold sections of several modules.
//
// Rules:
//   - rules/foundations/grammar.md — "Source file": CompilationUnit has one ModuleDeclaration
func (a *Analyzer) validateModuleDeclaration(program *ast.Program) {
	firstByFile := map[string]*ast.ModuleStatement{}
	found := false
	for _, stmt := range program.Statements {
		if isNilStatement(stmt) {
			continue
		}
		if moduleStmt, ok := stmt.(*ast.ModuleStatement); ok {
			if moduleStmt == nil || moduleStmt.Path == "" {
				continue
			}
			found = true
			previous := firstByFile[moduleStmt.Token.File]
			if previous == nil {
				firstByFile[moduleStmt.Token.File] = moduleStmt
				continue
			}
			if previous.Path == moduleStmt.Path {
				a.addErrorAtTokenWithPreviousID(moduleStmt.Token, previous.Token, diagnostics.DuplicateModuleDeclaration, "duplicate module declaration %s", moduleStmt.Path)
				continue
			}
			a.addErrorAtTokenWithPreviousID(moduleStmt.Token, previous.Token, diagnostics.DuplicateModuleDeclaration,
				"source file declares module %s after module %s; a source file declares exactly one module", moduleStmt.Path, previous.Path)
		}
	}

	if !found {
		a.appendError(Error{
			ID:       diagnostics.MissingModuleDeclaration,
			Severity: diagnostics.SeverityError,
			Message:  "missing module declaration",
		})
	}
}

func isAllowedModuleStatement(stmt ast.Statement) bool {
	switch stmt.(type) {
	case *ast.TargetDirective,
		*ast.ModuleStatement,
		*ast.ImportStatement,
		*ast.MLIRImportStatement,
		*ast.TypeDeclStatement,
		*ast.UnitDeclStatement,
		*ast.EnumDeclaration,
		*ast.InterfaceDeclaration,
		*ast.ImplStatement,
		*ast.FunctionDeclaration,
		*ast.TestDeclaration,
		*ast.StructStatement,
		*ast.LetStatement,
		*ast.LetGroupStatement,
		*ast.CommentStatement,
		*ast.InvalidDeclaration,
		*ast.InvalidStatement:
		return true
	default:
		return false
	}
}

func isNilStatement(stmt ast.Statement) bool {
	if stmt == nil {
		return true
	}
	switch stmt := stmt.(type) {
	case *ast.TargetDirective:
		return stmt == nil
	case *ast.ModuleStatement:
		return stmt == nil
	case *ast.ImportStatement:
		return stmt == nil
	case *ast.MLIRImportStatement:
		return stmt == nil
	case *ast.TypeDeclStatement:
		return stmt == nil
	case *ast.UnitDeclStatement:
		return stmt == nil
	case *ast.EnumDeclaration:
		return stmt == nil
	case *ast.InterfaceDeclaration:
		return stmt == nil
	case *ast.ImplStatement:
		return stmt == nil
	case *ast.FunctionDeclaration:
		return stmt == nil
	case *ast.TestDeclaration:
		return stmt == nil
	case *ast.HardwareDeclaration:
		return stmt == nil
	case *ast.StructStatement:
		return stmt == nil
	case *ast.LetStatement:
		return stmt == nil
	case *ast.LetGroupStatement:
		return stmt == nil
	case *ast.CommentStatement:
		return stmt == nil
	case *ast.InvalidStatement:
		return stmt == nil
	case *ast.InvalidDeclaration:
		return stmt == nil
	case *ast.AssignmentStatement:
		return stmt == nil
	case *ast.TryAssignmentStatement:
		return stmt == nil
	case *ast.DeferStatement:
		return stmt == nil
	case *ast.DiscardStatement:
		return stmt == nil
	case *ast.AssertStatement:
		return stmt == nil
	case *ast.PanicStatement:
		return stmt == nil
	case *ast.UnreachableStatement:
		return stmt == nil
	case *ast.DetachStatement:
		return stmt == nil
	case *ast.JoinStatement:
		return stmt == nil
	case *ast.CancelStatement:
		return stmt == nil
	case *ast.ExpressionStatement:
		return stmt == nil
	case *ast.ReturnStatement:
		return stmt == nil
	case *ast.IfStatement:
		return stmt == nil
	case *ast.ForStatement:
		return stmt == nil
	case *ast.WhileStatement:
		return stmt == nil
	case *ast.SwitchStatement:
		return stmt == nil
	case *ast.SelectStatement:
		return stmt == nil
	case *ast.FallthroughStatement:
		return stmt == nil
	case *ast.BreakStatement:
		return stmt == nil
	case *ast.ContinueStatement:
		return stmt == nil
	case *ast.UnsafeStatement:
		return stmt == nil
	case *ast.AsmStatement:
		return stmt == nil
	case *ast.MatchStatement:
		return stmt == nil
	default:
		return false
	}
}

func (a *Analyzer) addTopLevelStatementError(stmt ast.Statement) {
	switch stmt := stmt.(type) {
	case *ast.AssignmentStatement:
		a.addErrorAtToken(stmt.Token, "assignment is not allowed at module scope")
	case *ast.ReturnStatement:
		a.addErrorAtToken(stmt.Token, "return is not allowed at module scope")
	case *ast.DeferStatement:
		a.addErrorAtToken(stmt.Token, "defer is only valid inside functions")
	default:
		a.addErrorAtToken(statementToken(stmt), "code is not allowed at module scope")
	}
}

type moduleDeclarationKind string

const (
	moduleDeclarationFunction  moduleDeclarationKind = "function"
	moduleDeclarationType      moduleDeclarationKind = "type"
	moduleDeclarationUnit      moduleDeclarationKind = "unit"
	moduleDeclarationEnum      moduleDeclarationKind = "enum"
	moduleDeclarationInterface moduleDeclarationKind = "interface"
	moduleDeclarationVariable  moduleDeclarationKind = "variable"
	moduleDeclarationImport    moduleDeclarationKind = "import"
)

type moduleDeclaration struct {
	Name  string
	Kind  moduleDeclarationKind
	Token lexer.Token
}

func (a *Analyzer) validateModuleDeclarationNamespace(program *ast.Program) {
	declared := map[string]moduleDeclaration{}
	skeletons := map[string]moduleDeclaration{}
	a.withProgramModules(program, func(stmt ast.Statement) {
		for _, decl := range moduleDeclarationsFromStatement(stmt) {
			if decl.Name == "" {
				continue
			}
			// MD-040: unit symbols form their own namespace; a unit and an
			// ordinary declaration of one spelling coexist even in one module.
			namespace := "\x00"
			if decl.Kind == moduleDeclarationUnit {
				namespace = "\x00unit\x00"
			}
			key := a.currentModule + namespace + decl.Name
			previous, exists := declared[key]
			if !exists && decl.Kind != moduleDeclarationUnit {
				surface := a.moduleSurfaces[a.currentModule]
				if surface == nil {
					surface = map[string]moduleDeclaration{}
					a.moduleSurfaces[a.currentModule] = surface
				}
				if _, known := surface[decl.Name]; !known {
					surface[decl.Name] = decl
				}
			}
			if !exists {
				declared[key] = decl
				// MD-001: a distinct spelling whose UTS #39 skeleton collides
				// with an earlier declaration of the same module namespace is
				// an error; unit symbols live in a separate namespace (§ 8.10).
				skeletonKey := a.currentModule + namespace + a.confusableSkeleton(decl.Name)
				if other, collides := skeletons[skeletonKey]; collides && other.Name != decl.Name && !unitAndValueDeclaration(other.Kind, decl.Kind) {
					a.reportConfusableIdentifier(decl.Name, decl.Token, other.Name, other.Token)
				} else if !collides {
					skeletons[skeletonKey] = decl
				}
				continue
			}
			if previous.Kind == moduleDeclarationFunction && decl.Kind == moduleDeclarationFunction {
				continue
			}
			if previous.Kind == moduleDeclarationVariable && decl.Kind == moduleDeclarationVariable {
				continue
			}
			if previous.Kind == decl.Kind {
				a.addErrorAtTokenWithPreviousID(decl.Token, previous.Token, diagnostics.ModuleDeclarationConflict, "duplicate declaration %s in module %s", decl.Name, moduleDisplayName(a.currentModule))
				continue
			}
			// Unit symbols occupy a separate unit-symbol namespace, so they do
			// not conflict with functions, variables or types of the same
			// spelling (MD-040: `<Unit>` qualification makes every reference
			// unambiguous).
			// Rules: rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md § 8;
			// rules/types/units.md — "Unit names and compiler-known names".
			if unitAndValueDeclaration(previous.Kind, decl.Kind) {
				continue
			}
			a.addErrorAtTokenWithPreviousID(decl.Token, previous.Token, diagnostics.ModuleDeclarationConflict, "%s %s conflicts with %s %s declared here", decl.Kind, decl.Name, previous.Kind, previous.Name)
		}
	})
}

func unitAndValueDeclaration(first, second moduleDeclarationKind) bool {
	isValue := func(kind moduleDeclarationKind) bool {
		return kind == moduleDeclarationFunction || kind == moduleDeclarationVariable
	}
	return first == moduleDeclarationUnit && isValue(second) || second == moduleDeclarationUnit && isValue(first)
}

func moduleDeclarationsFromStatement(stmt ast.Statement) []moduleDeclaration {
	switch stmt := stmt.(type) {
	case *ast.TypeDeclStatement:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationType, Token: stmt.Name.Token}}
	case *ast.UnitDeclStatement:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationUnit, Token: stmt.Name.Token}}
	case *ast.EnumDeclaration:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationEnum, Token: stmt.Name.Token}}
	case *ast.InterfaceDeclaration:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationInterface, Token: stmt.Name.Token}}
	case *ast.StructStatement:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationType, Token: stmt.Name.Token}}
	case *ast.FunctionDeclaration:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationFunction, Token: stmt.Name.Token}}
	case *ast.LetStatement:
		if stmt == nil || stmt.Name == nil {
			return nil
		}
		return []moduleDeclaration{{Name: stmt.Name.Value, Kind: moduleDeclarationVariable, Token: stmt.Name.Token}}
	case *ast.LetGroupStatement:
		if stmt == nil {
			return nil
		}
		decls := []moduleDeclaration{}
		for _, let := range stmt.Lets {
			if let == nil || let.Name == nil {
				continue
			}
			decls = append(decls, moduleDeclaration{Name: let.Name.Value, Kind: moduleDeclarationVariable, Token: let.Name.Token})
		}
		return decls
	default:
		return nil
	}
}

func moduleDisplayName(module string) string {
	if module == "" {
		return "<unnamed>"
	}
	return module
}

func hasAttribute(attributes []*ast.Attribute, name string) bool {
	for _, attribute := range attributes {
		if attribute != nil && attribute.Name != nil && attribute.Name.Value == name {
			return true
		}
	}
	return false
}

func (a *Analyzer) registerTypeDeclarations(program *ast.Program) {
	seenUnits := map[string]lexer.Token{}
	a.withProgramModules(program, func(stmt ast.Statement) {
		if a.registerPanicMetadataDeclaration(stmt) {
			return
		}
		switch stmt := stmt.(type) {
		case *ast.TypeDeclStatement:
			if stmt.Name == nil {
				return
			}
			if a.rejectCompareExchangeResultNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectIPCCoreEnumNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadAttachErrorNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadLifecycleErrorNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadConfigurationNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectUnitMetadataEnumNonEnum(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			if a.rejectIntrinsicTypeRedeclaration(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			if !a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
				a.validateNominalTypeName(stmt.Name)
			}
			a.registerTypeDefinition(stmt.Name.Value, stmt.Name.Token)
			if a.registerInstantDeclaration(stmt) {
				return
			}
			if a.registerThreadConfigDeclaration(stmt) {
				return
			}
			if a.registerThreadStorageDeclaration(stmt) {
				return
			}
			if a.registerCpuSetDeclaration(stmt) {
				return
			}
			if a.registerMutexDeclaration(stmt) {
				return
			}
			if a.registerThreadTerminationDeclaration(stmt) {
				return
			}
			if a.registerChannelRevokeDeclaration(stmt) {
				return
			}
			if a.registerThreadSettingDeclaration(stmt) {
				return
			}
			if a.registerContextDeclaration(stmt) {
				return
			}

			params := a.genericParameterNames(stmt.GenericParameters)
			noCopy := hasAttribute(stmt.Attributes, "noCopy")
			origin := ""
			if noCopy {
				origin = stmt.Name.Value
			}
			// rules/errors/errorhandling.md §3: the error marker is declaration
			// identity, known before any signature (including interface
			// requirements analyzed ahead of type bodies) names the type.
			a.types[stmt.Name.Value] = Type{Name: stmt.Name.Value, Module: a.currentModule, Kind: InvalidType, Intrinsic: a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token), GenericParameters: params, ExplicitlyNonCopyable: noCopy, NoCopyPolicyOrigin: origin, ErrorAssignable: stmt.ErrorType, ForeignABI: stmt.ForeignABI, ForeignIncomplete: declaresIncompleteType(stmt)}
			if stmt.RegisterType != nil {
				a.registerDeclarations[stmt.Name.Value] = stmt
			}
		case *ast.UnitDeclStatement:
			if stmt.Name == nil {
				return
			}
			if a.rejectUnitNameCollision(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			// MD-040: a unit is always referenced as <Unit>, so its type
			// entry lives in the unit table, never in the ordinary type table.
			a.recordDefinition(stmt.Name.Token)
			if previous, exists := seenUnits[stmt.Name.Value]; exists {
				a.addErrorAtTokenWithPrevious(stmt.Name.Token, previous, "unit %s already declared", stmt.Name.Value)
				return
			}
			seenUnits[stmt.Name.Value] = stmt.Name.Token
			category := UnitCategory(stmt.Category)
			if category == "" {
				category = OtherUnit
			}
			dimension, dimensionEstablished := defaultUnitDimension(a.currentModule, stmt.Name.Value, category)
			defaultNumeric := "decimal"
			status := StatusActive
			if existing, ok := a.units[stmt.Name.Value]; ok {
				category = existing.Category
				dimension = existing.Dimension
				dimensionEstablished = existing.DimensionEstablished
				if existing.DefaultNumeric != "" {
					defaultNumeric = existing.DefaultNumeric
				}
				if existing.Status != "" {
					status = existing.Status
				}
			}
			a.units[stmt.Name.Value] = UnitDefinition{Name: stmt.Name.Value, Module: a.currentModule, Category: category, Dimension: dimension, DimensionEstablished: dimensionEstablished, DefaultNumeric: defaultNumeric, Status: status, Transform: LinearUnitTransform, ScaleValue: big.NewRat(1, 1), Token: stmt.Name.Token}
			a.shadowedUnitTypes[stmt.Name.Value] = Type{Name: stmt.Name.Value, Module: a.currentModule, Kind: InvalidType}
		case *ast.EnumDeclaration:
			if stmt.Name == nil {
				return
			}
			if a.rejectInstantNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectMutexNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectCpuSetNonOpaque(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadStorageNonStruct(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadConfigNonStruct(stmt.Name.Value, stmt.Name.Token) || a.rejectContextNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadSettingNonUnion(stmt.Name.Value, stmt.Name.Token) || a.rejectChannelRevokeNonUnion(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadTerminationNonStruct(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			if a.rejectIntrinsicTypeRedeclaration(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			a.validateNominalTypeName(stmt.Name)
			a.registerTypeDefinition(stmt.Name.Value, stmt.Name.Token)
			noCopy := hasAttribute(stmt.Attributes, "noCopy")
			origin := ""
			if noCopy {
				origin = stmt.Name.Value
			}
			params := a.genericParameterNames(stmt.GenericParameters)
			module := a.currentModule
			if stmt.Name.Value == "ArithmeticError" && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
				// The declaration becomes the compiler-known type, so a signature
				// analyzed ahead of it already names that identity.
				module = a.types[stmt.Name.Value].Module
			}
			a.types[stmt.Name.Value] = Type{Name: stmt.Name.Value, Module: module, Kind: InvalidType, GenericParameters: params, ExplicitlyNonCopyable: noCopy, NoCopyPolicyOrigin: origin, ErrorAssignable: stmt.ErrorType}
		case *ast.InterfaceDeclaration:
			if stmt.Name == nil {
				return
			}
			if a.rejectCompareExchangeResultNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectIPCCoreEnumNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadAttachErrorNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadLifecycleErrorNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadConfigurationNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectUnitMetadataEnumNonEnum(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			if a.rejectInstantNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectMutexNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectCpuSetNonOpaque(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadStorageNonStruct(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadConfigNonStruct(stmt.Name.Value, stmt.Name.Token) || a.rejectContextNonOpaqueDeclaration(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadSettingNonUnion(stmt.Name.Value, stmt.Name.Token) || a.rejectChannelRevokeNonUnion(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadTerminationNonStruct(stmt.Name.Value, stmt.Name.Token) || a.rejectThreadTerminationKindNonEnum(stmt.Name.Value, stmt.Name.Token) || a.rejectMessageDispositionInterface(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			if a.rejectIntrinsicTypeRedeclaration(stmt.Name.Value, stmt.Name.Token) {
				return
			}
			a.validateNominalTypeName(stmt.Name)
			a.registerTypeDefinition(stmt.Name.Value, stmt.Name.Token)
			params := a.genericParameterNames(stmt.GenericParameters)
			a.types[stmt.Name.Value] = Type{Name: stmt.Name.Value, Module: a.currentModule, Kind: InterfaceType, Named: true, Declared: true, Underlying: "interface", GenericParameters: params}
		}
	})
}

// collectCompileTimeIntegerBindings makes allocation-free module constants
// available to declaration widths before ordinary statement analysis. This is
// the same compiler-owned integer evaluator used later for constant folding;
// no runtime initialization is introduced.
//
// rules/declarations/registers.md, section 3.
func (a *Analyzer) collectCompileTimeIntegerBindings(program *ast.Program) {
	type moduleBinding struct {
		module  string
		name    string
		binding *ast.LetStatement
	}
	pending := []moduleBinding{}
	collect := func(owner string, binding *ast.LetStatement) {
		if binding != nil && binding.Name != nil && !binding.Mutable && binding.Address == nil && binding.Value != nil {
			pending = append(pending, moduleBinding{module: a.currentModule, name: owner + binding.Name.Value, binding: binding})
		}
	}
	a.withProgramModules(program, func(statement ast.Statement) {
		switch statement := statement.(type) {
		case *ast.LetStatement:
			collect("", statement)
		case *ast.LetGroupStatement:
			for _, binding := range statement.Lets {
				collect("", binding)
			}
		case *ast.ImplStatement:
			if statement.Target == nil || statement.Target.UnitOnly || len(statement.Target.TypeArgs) != 0 {
				return
			}
			for _, member := range statement.Members {
				if binding, ok := member.(*ast.LetStatement); ok && binding != nil && binding.Static {
					collect(statement.Target.Name+".", binding)
				}
			}
		}
	})

	for _, candidate := range pending {
		bindings := a.moduleImmutableBindings[candidate.module]
		if bindings == nil {
			bindings = map[string]*ast.LetStatement{}
			a.moduleImmutableBindings[candidate.module] = bindings
		}
		bindings[candidate.name] = candidate.binding
	}

	// Iterate to a fixed point so constants may refer to earlier or later
	// allocation-free constants without making declaration order semantic.
	for changed := true; changed; {
		changed = false
		for _, candidate := range pending {
			bindings := a.registerWidthConstants[candidate.module]
			if bindings == nil {
				bindings = map[string]*big.Int{}
				a.registerWidthConstants[candidate.module] = bindings
			}
			value, ok := a.integerConstantValueUsing(candidate.binding.Value, bindings)
			if !ok {
				continue
			}
			if _, exists := bindings[candidate.name]; !exists {
				bindings[candidate.name] = new(big.Int).Set(value)
				changed = true
			}
		}
	}
}

func (a *Analyzer) rejectIntrinsicTypeRedeclaration(name string, token lexer.Token) bool {
	if a.displaceUnitTypeEntry(name, token) {
		return true
	}
	existing, exists := a.types[name]
	if lexer.IsReservedDeclarationName(name) && (!exists || !existing.Intrinsic) {
		a.addErrorAtTokenWithID(token, diagnostics.ReservedDeclarationName, "type name %s is reserved by the language and cannot be declared", name)
		a.invalidTypeDeclarations[sourceTokenLocation(token)] = true
		return true
	}
	if !exists || !existing.Intrinsic {
		return false
	}
	// Several compiler-known identities also have canonical source declarations
	// in trusted core. The source declaration refines the standalone fallback;
	// ordinary project code still cannot shadow any of these names.
	//
	// Rules: rules/library/core-library.md; rules/concurrency/tasks.md sections
	// 4-5 and 11-16; rules/concurrency/await.md section 4; Package 14 sections
	// 50-54 for IndexError.
	if isCoreBuiltinDeclaration(name) && a.isTrustedCoreSourceToken(token) {
		return false
	}
	a.addErrorAtTokenWithID(token, diagnostics.ReservedDeclarationName, "type name %s is compiler-known and cannot be redeclared", name)
	a.invalidTypeDeclarations[sourceTokenLocation(token)] = true
	return true
}

// displaceUnitTypeEntry lets an ordinary type declaration take a spelling
// that a unit of another module already holds in the type table: unit
// symbols occupy their own namespace, so the unit entry moves aside and
// stays reachable for its own impl block and unit expressions. A unit and an
// ordinary type of the same spelling in one module stay a module declaration
// conflict (S1003), because which of them `impl Name` targets is undecided
// (MD-040).
//
// Rules:
//   - rules/types/units.md — "Unit names and compiler-known names" (separate unit-symbol namespace)
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — § 8
func (a *Analyzer) displaceUnitTypeEntry(name string, token lexer.Token) bool {
	if !a.unitTypeNames[name] {
		return false
	}
	unitEntry := a.types[name]
	if unitEntry.Module == a.currentModule {
		// The module declaration-conflict pass reports S1003 for this pair.
		a.invalidTypeDeclarations[sourceTokenLocation(token)] = true
		return true
	}
	a.shadowedUnitTypes[name] = unitEntry
	delete(a.unitTypeNames, name)
	delete(a.types, name)
	return false
}

func (a *Analyzer) rejectUnitNameCollision(name string, token lexer.Token) bool {
	existing, intrinsic := a.types[name]
	if name != "bit" && lexer.IsReservedDeclarationName(name) && (!intrinsic || !existing.Intrinsic) {
		a.addErrorAtTokenWithID(token, diagnostics.ReservedDeclarationName, "unit name %s is reserved by the language and cannot be declared", name)
		a.invalidTypeDeclarations[sourceTokenLocation(token)] = true
		return true
	}
	if name != "bit" && (!intrinsic || !existing.Intrinsic) {
		return false
	}
	a.addErrorAtTokenWithID(token, diagnostics.ReservedDeclarationName, "unit name %s is compiler-known and cannot be declared", name)
	a.invalidTypeDeclarations[sourceTokenLocation(token)] = true
	return true
}

func (a *Analyzer) invalidTypeDeclaration(token lexer.Token) bool {
	return a.invalidTypeDeclarations[sourceTokenLocation(token)]
}

// genericParameterNames validates declared type-parameter names and duplicates,
// preserving parameter order for specialization.
// Rules: rules/foundations/names_scopes_visibility.md — §15 Generic parameters;
// rules/declarations/generics.md — §2 Generic parameter syntax.
func (a *Analyzer) genericParameterNames(parameters []*ast.GenericParameter) []string {
	a.validateGenericTypeParameterNames(parameters)
	if len(parameters) == 0 {
		return nil
	}
	names := make([]string, 0, len(parameters))
	seen := map[string]lexer.Token{}
	for _, param := range parameters {
		if param == nil || param.Name == nil {
			continue
		}
		if previous, exists := seen[param.Name.Value]; exists {
			_ = previous
			a.addErrorAtToken(param.Name.Token, "duplicate generic parameter %q", param.Name.Value)
			continue
		}
		a.checkConfusableInDomains(param.Name.Value, param.Name.Token, seen)
		seen[param.Name.Value] = param.Name.Token
		names = append(names, param.Name.Value)
	}
	return names
}

func genericParameterNameValues(parameters []*ast.GenericParameter) []string {
	if len(parameters) == 0 {
		return nil
	}
	names := make([]string, 0, len(parameters))
	for _, param := range parameters {
		if param == nil || param.Name == nil {
			continue
		}
		names = append(names, param.Name.Value)
	}
	return names
}

// registerImplTypeDeclarations registers owner surfaces before dependent impl
// headers, retaining primary-before-extension validation at every owner depth.
// Rules: rules/declarations/impl.md §§9–10,22–23.
func (a *Analyzer) registerImplTypeDeclarations(program *ast.Program) {
	maxDepth := 0
	a.withProgramModules(program, func(stmt ast.Statement) {
		if impl, ok := stmt.(*ast.ImplStatement); ok && impl != nil && impl.Target != nil {
			if depth := strings.Count(impl.Target.Name, "."); depth > maxDepth {
				maxDepth = depth
			}
		}
	})
	for depth := 0; depth <= maxDepth; depth++ {
		for _, extension := range []bool{false, true} {
			a.withProgramModules(program, func(stmt ast.Statement) {
				impl, ok := stmt.(*ast.ImplStatement)
				if !ok || impl == nil || impl.Target == nil || impl.Extends != extension || strings.Count(impl.Target.Name, ".") != depth {
					return
				}
				if _, ok := a.validateImplTarget(impl); !ok {
					return
				}
				key := a.implBlockKey(impl)
				if !extension {
					if previous, exists := a.implBlocks[key]; exists {
						a.addErrorAtTokenWithPrevious(impl.Target.Token, previous, "duplicate impl block for %s; additional blocks must use impl extends %s", impl.Target.Name, impl.Target.Name)
						return
					}
					a.implBlocks[key] = impl.Target.Token
					a.implBlockModules[key] = a.currentModule
				} else {
					primary, exists := a.implBlocks[key]
					if !exists {
						a.addErrorAtToken(impl.Target.Token, "impl extends %s requires a primary impl %s block in the same module", impl.Target.Name, impl.Target.Name)
						return
					}
					if primaryModule := a.implBlockModules[key]; primaryModule != a.currentModule {
						a.addErrorAtTokenWithPrevious(impl.Target.Token, primary, "impl extension for %s must be in module %s", impl.Target.Name, moduleDisplayName(primaryModule))
						return
					}
				}
				a.validImplStatements[impl] = true
				a.registerImplNestedTypeNames(impl)
			})
		}
	}
}

// implBlockKey separates the impl block of a shadowed unit from the impl
// block of the same-spelled ordinary type in another module.
func (a *Analyzer) implBlockKey(impl *ast.ImplStatement) string {
	if impl.Target.UnitOnly {
		return "unit " + impl.Target.Name
	}
	return impl.Target.Name
}

func implNestedTypeName(member ast.ImplMember) (string, lexer.Token, bool) {
	switch member := member.(type) {
	case *ast.TypeDeclStatement:
		if member.Name == nil {
			return "", lexer.Token{}, false
		}
		return member.Name.Value, member.Name.Token, true
	case *ast.UnitDeclStatement:
		if member.Name == nil {
			return "", lexer.Token{}, false
		}
		return member.Name.Value, member.Name.Token, true
	case *ast.EnumDeclaration:
		if member.Name == nil {
			return "", lexer.Token{}, false
		}
		return member.Name.Value, member.Name.Token, true
	default:
		return "", lexer.Token{}, false
	}
}

// isTrustedCoreSourceToken enforces rules/library/core-library.md source
// authority. correction9.md requires loader provenance rather than a forgeable
// /sec/core/ pathname substring.
func (a *Analyzer) isTrustedCoreSourceToken(token lexer.Token) bool {
	return token.File != "" && a.trustedCoreSources[filepath.Clean(token.File)]
}

func (a *Analyzer) validateImplGenericTarget(stmt *ast.ImplStatement, target Type) bool {
	if len(target.GenericParameters) == 0 {
		if len(stmt.Target.TypeArgs) > 0 {
			a.addErrorAtToken(stmt.Target.Token, "%s is not generic", stmt.Target.Name)
			return false
		}
		return true
	}

	if len(stmt.Target.TypeArgs) == 0 {
		a.addErrorAtToken(stmt.Target.Token, "%s requires %d generic arguments, got 0", stmt.Target.Name, len(target.GenericParameters))
		return false
	}
	if len(stmt.Target.TypeArgs) != len(target.GenericParameters) {
		a.addErrorAtToken(stmt.Target.Token, "%s requires %d generic arguments, got %d", stmt.Target.Name, len(target.GenericParameters), len(stmt.Target.TypeArgs))
		return false
	}

	ok := true
	for i, arg := range stmt.Target.TypeArgs {
		expected := target.GenericParameters[i]
		if arg == nil || arg.Name != expected || len(arg.TypeArgs) > 0 || arg.ElementType != nil {
			a.addErrorAtToken(typeReferenceToken(arg, stmt.Target.Token), "unknown generic parameter %s in impl target %s", typeReferenceDisplayName(arg), stmt.Target.Name)
			ok = false
		}
	}
	return ok
}

// implGenericParametersForTarget creates the impl-scope parameters named by
// the impl target. They are the target declaration's own parameters, not new
// implicit ones, so each keeps the target's declared constraint conjunction.
//
// Rules:
//   - rules/declarations/generics.md — §8 "Generic impl blocks"
//   - rules/declarations/generics.md — §15 "Operations available on generic parameters"
func (a *Analyzer) implGenericParametersForTarget(stmt *ast.ImplStatement, target Type) []*ast.GenericParameter {
	if len(target.GenericParameters) == 0 || len(stmt.Target.TypeArgs) != len(target.GenericParameters) {
		return nil
	}
	params := make([]*ast.GenericParameter, 0, len(stmt.Target.TypeArgs))
	for _, arg := range stmt.Target.TypeArgs {
		if arg == nil || arg.Name == "" || len(arg.TypeArgs) > 0 || arg.ElementType != nil {
			return nil
		}
		param := &ast.GenericParameter{
			Token: arg.Token,
			Name:  &ast.Identifier{Token: arg.Token, Value: arg.Name},
		}
		a.implGenericParameterTargets[param] = stmt.Target.Name
		params = append(params, param)
	}
	return params
}

func typeReferenceToken(ref *ast.TypeReference, fallback lexer.Token) lexer.Token {
	if ref == nil {
		return fallback
	}
	return ref.Token
}

func typeReferenceDisplayName(ref *ast.TypeReference) string {
	if ref == nil {
		return "<nil>"
	}
	if ref.ElementType != nil {
		element := typeReferenceDisplayName(ref.ElementType)
		if ref.Slice {
			return element + "[]"
		}
		if ref.ArrayLengthExpression != nil {
			return fmt.Sprintf("%s[%s]", element, ref.ArrayLengthExpression.String())
		}
		return fmt.Sprintf("%s[%d]", element, ref.ArrayLength)
	}
	out := ref.Name
	if ref.UnitOnly {
		out = "<" + ref.Unit + ">"
	} else if ref.Unit != "" {
		out += "<" + ref.Unit + ">"
	}
	if len(ref.TypeArgs) > 0 || len(ref.ConstArgs) > 0 {
		parts := make([]string, 0, len(ref.TypeArgs)+len(ref.ConstArgs))
		for _, arg := range ref.TypeArgs {
			parts = append(parts, typeReferenceDisplayName(arg))
		}
		for _, arg := range ref.ConstArgs {
			parts = append(parts, arg.String())
		}
		if ref.EventCapacitySet && ref.EventCapacityExpression != nil {
			parts = append(parts, ref.EventCapacityExpression.String())
		}
		out = ast.TypeArgumentText(out, ref.OwnerArguments, parts)
	}
	return out
}

func (a *Analyzer) analyzeTypeDeclarations(program *ast.Program) {
	resolvedTypes := a.analyzeLayoutTypeDependencies(program)
	a.withProgramModules(program, func(stmt ast.Statement) {
		switch stmt := stmt.(type) {
		case *ast.TypeDeclStatement:
			if resolvedTypes[stmt] {
				return
			}
			a.analyzeTypeDeclaration(stmt)
		case *ast.UnitDeclStatement:
			a.analyzeUnitDeclaration(stmt)
		}
	})
}

func (a *Analyzer) analyzeEnumDeclarations(program *ast.Program) {
	a.withProgramModules(program, func(stmt ast.Statement) {
		enum, ok := stmt.(*ast.EnumDeclaration)
		if !ok || enum.Name == nil {
			return
		}
		if a.invalidTypeDeclaration(enum.Name.Token) {
			return
		}
		if enum.BitUnderlying {
			return
		}
		if existing := a.types[enum.Name.Value]; existing.Kind == EnumType {
			return
		}
		a.analyzeEnumDeclaration(enum.Name.Value, enum)
	})
}

func (a *Analyzer) analyzeEarlyEnumDeclarations(program *ast.Program) {
	a.withProgramModules(program, func(stmt ast.Statement) {
		enum, ok := stmt.(*ast.EnumDeclaration)
		if !ok || enum.Name == nil || !a.enumCanAnalyzeEarly(enum) {
			return
		}
		if a.invalidTypeDeclaration(enum.Name.Token) {
			return
		}
		a.analyzeEnumDeclaration(enum.Name.Value, enum)
	})
	for _, stmt := range program.Statements {
		if isNilStatement(stmt) {
			continue
		}
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok || !a.validImplStatements[impl] || impl.Target == nil {
			continue
		}
		for _, member := range impl.Members {
			enum, ok := member.(*ast.EnumDeclaration)
			if !ok || enum.Name == nil || !a.enumCanAnalyzeEarly(enum) {
				continue
			}
			qualified := impl.Target.Name + "." + enum.Name.Value
			a.analyzeEnumDeclaration(qualified, enum)
		}
	}
}

func (a *Analyzer) enumCanAnalyzeEarly(enum *ast.EnumDeclaration) bool {
	if enum.BitUnderlying || enum.UnderlyingType == nil {
		return true
	}
	underlying, ok := a.types[enum.UnderlyingType.Name]
	if ok && underlying.Kind == StringType {
		// Literal texts need no constant that is declared later. Any other
		// initializer waits (refreshTypesResolvedThroughNestedImplDeclarations).
		for _, value := range enum.Values {
			if value == nil || value.Initializer == nil {
				return false
			}
			if _, literal := value.Initializer.(*ast.StringLiteral); !literal {
				return false
			}
		}
		return true
	}
	return ok && (underlying.Kind == IntType || underlying.Kind == UintType)
}

// analyzeEnumDeclaration registers a generic enum template under its ordinary
// generic parameter scope. Concrete instances are created later by resolveType.
//
// Rules:
//   - rules/declarations/generics.md — "Generic enums"
//   - rules/declarations/enums.md — "Generic enums"
//   - rules/foundations/names_scopes_visibility.md — §15 Generic parameters
func (a *Analyzer) analyzeEnumDeclaration(name string, enum *ast.EnumDeclaration) {
	a.validateGenericTypeParameterNames(enum.GenericParameters)
	if len(enum.GenericParameters) == 0 {
		a.types[name] = a.typeFromEnumDeclaration(name, enum)
		return
	}
	a.validateGenericParameterConstraints(enum.GenericParameters)
	a.withGenericTypeParameters(enum.GenericParameters, func() {
		a.types[name] = a.typeFromEnumDeclaration(name, enum)
	})
}

func (a *Analyzer) analyzeImplTypeDeclarations(program *ast.Program) {
	for _, stmt := range program.Statements {
		if isNilStatement(stmt) {
			continue
		}
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok {
			continue
		}
		if !a.validImplStatements[impl] {
			continue
		}
		target, ok := a.types[impl.Target.Name]
		if !ok {
			continue
		}
		genericParams := a.implGenericParametersForTarget(impl, target)

		for _, member := range impl.Members {
			switch member := member.(type) {
			case *ast.TypeDeclStatement:
				qualified := impl.Target.Name + "." + member.Name.Value
				a.withImplScope(impl, func() {
					a.withGenericTypeParameters(genericParams, func() {
						a.analyzeNestedTypeDeclaration(qualified, member)
						a.publishNestedType(qualified, target)
					})
				})
			case *ast.UnitDeclStatement:
				qualified := impl.Target.Name + "." + member.Name.Value
				a.withImplScope(impl, func() {
					a.withGenericTypeParameters(genericParams, func() {
						a.analyzeNestedUnitDeclaration(qualified, member)
					})
				})
			case *ast.EnumDeclaration:
				qualified := impl.Target.Name + "." + member.Name.Value
				if member.BitUnderlying {
					continue
				}
				if existing := a.types[qualified]; existing.Kind == EnumType {
					a.publishNestedType(qualified, target)
					continue
				}
				a.withImplScope(impl, func() {
					a.withGenericTypeParameters(genericParams, func() {
						a.analyzeEnumDeclaration(qualified, member)
						a.publishNestedType(qualified, target)
					})
				})
			}
		}
	}
}

func (a *Analyzer) withImplTarget(target string, fn func()) {
	previous := a.currentImplTarget
	a.currentImplTarget = target
	defer func() {
		a.currentImplTarget = previous
	}()
	fn()
}

// analyzeStatement validates one source statement and publishes its completed
// local continuation fact after nested analysis and lexical state restoration.
// Rules: rules/control-flow/flowcontrol_match.md — §§23–24;
// rules/compiler/compiler_analysis.md — immutable shared analysis results.
func (a *Analyzer) analyzeStatement(stmt ast.Statement) {
	if a.rejectRecoveredStatement(stmt) {
		return
	}
	if !a.summaryPass {
		delete(a.resolvedStatementFlows, stmt)
	}
	defer a.recordStatementFlow(stmt, len(a.errors))
	a.checkAnalysisCancellation()
	previousStatementToken := a.currentStatementToken
	a.currentStatementToken = statementToken(stmt)
	defer func() { a.currentStatementToken = previousStatementToken }()
	if a.spawnArena != nil {
		first := len(a.spawnArena.pending)
		defer a.checkUnboundSpawnBorrows(stmt, first)
	}
	// grammar.md § 67A(6): block results nobody took over end with the
	// statement that evaluated them.
	pendingBlockResults := len(a.pendingBlockResultHolders)
	defer func() {
		if len(a.pendingBlockResultHolders) > pendingBlockResults {
			holders := a.pendingBlockResultHolders[pendingBlockResults:]
			a.pendingBlockResultHolders = a.pendingBlockResultHolders[:pendingBlockResults]
			for _, holder := range holders {
				a.dropBorrowsHeldBy(holder)
				delete(a.localRefContainers, holder)
			}
		}
	}()
	// rules/compiler/compiler_analysis.md §18(2): observe live body borrows
	// before block cleanup removes lexical holders.
	if len(a.activeIterationDependencies) != 0 {
		defer a.recordIterationBorrowDependencies("body")
	}
	switch stmt := stmt.(type) {
	case *ast.TypeDeclStatement:
		a.analyzeTypeDeclaration(stmt)
	case *ast.UnitDeclStatement:
		a.analyzeUnitDeclaration(stmt)
	case *ast.EnumDeclaration:
		a.analyzeEnumDeclaration(stmt.Name.Value, stmt)
	case *ast.InterfaceDeclaration:
		a.analyzeInterfaceDeclaration(stmt)
	case *ast.FunctionDeclaration:
		a.registerFunctionDeclaration(stmt)
	case *ast.LetStatement:
		a.analyzeLetStatement(stmt)
	case *ast.LetGroupStatement:
		for _, let := range stmt.Lets {
			a.analyzeLetStatement(let)
		}
	case *ast.AssignmentStatement:
		a.analyzeAssignmentStatement(stmt, false)
	case *ast.TryAssignmentStatement:
		a.analyzeTryAssignmentStatement(stmt)
	case *ast.DeferStatement:
		a.analyzeDeferStatement(stmt)
	case *ast.DiscardStatement:
		a.analyzeDiscardStatement(stmt)
	case *ast.AssertStatement:
		a.analyzeAssertStatement(stmt)
	case *ast.PanicStatement:
		a.analyzePanicStatement(stmt)
		a.recordCleanupPanic(stmt.Token)
	case *ast.UnreachableStatement:
		a.analyzeUnreachableStatement(stmt)
		a.recordCleanupPanic(stmt.Token)
	case *ast.DetachStatement:
		a.analyzeDetachStatement(stmt)
	case *ast.JoinStatement:
		a.analyzeJoinStatement(stmt)
	case *ast.CancelStatement:
		a.analyzeCancelStatement(stmt)
	case *ast.ExpressionStatement:
		a.analyzeExpressionStatement(stmt)
	case *ast.ReturnStatement:
		if stmt.BlockTarget.Type != "" && a.blockExpressionFrameFor(stmt.BlockTarget) != nil {
			// grammar.md § 67A(4): a local block-expression result, not a
			// callable, test or deferred-cleanup return. A block outside
			// the current deferred body is not a target from inside it.
			a.analyzeBlockExpressionReturn(stmt)
			return
		}
		if a.inDeferBlock {
			a.reportInvalidDeferredCleanup(stmt.Token, "return")
			return
		}
		if a.currentTest != nil {
			a.analyzeTestReturnStatement(stmt)
			if stmt.Value == nil {
				// testing.md § 21.1: a bare return ends the invocation
				// through ordinary cleanup.
				a.recordCleanupReturn(stmt)
			}
			return
		}
		if a.inFunctionBody {
			a.analyzeReturnStatement(a.currentFunctionName, a.currentFunctionReturn, stmt)
			a.recordCleanupReturn(stmt)
		}
	case *ast.IfStatement:
		a.analyzeIfStatement(stmt)
	case *ast.ForStatement:
		a.analyzeForStatement(stmt)
	case *ast.WhileStatement:
		a.analyzeWhileStatement(stmt)
	case *ast.SwitchStatement:
		a.analyzeSwitchStatement(stmt)
	case *ast.SelectStatement:
		a.analyzeSelectStatement(stmt)
	case *ast.MatchStatement:
		a.analyzeMatchStatement(stmt)
	case *ast.FallthroughStatement:
		if !a.isDirectSwitchFallthrough(stmt) {
			if a.inDeferBlock {
				a.reportInvalidDeferredCleanup(stmt.Token, "fallthrough")
				return
			}
			a.addErrorAtToken(stmt.Token, "fallthrough is only valid directly inside a switch case")
		}
	case *ast.BreakStatement:
		if a.loopDepth == 0 {
			if a.inDeferBlock {
				a.reportInvalidDeferredCleanup(stmt.Token, "break")
				return
			}
			a.addErrorAtToken(stmt.Token, "break is only valid inside a loop")
		} else {
			a.recordLoopBreak()
			a.recordCleanupJump(CleanupExitBreak, stmt.Token)
		}
	case *ast.ContinueStatement:
		if a.loopDepth == 0 {
			if a.inDeferBlock {
				a.reportInvalidDeferredCleanup(stmt.Token, "continue")
				return
			}
			a.addErrorAtToken(stmt.Token, "continue is only valid inside a loop")
		} else {
			a.recordLoopContinue()
			a.recordCleanupJump(CleanupExitContinue, stmt.Token)
		}
	case *ast.UnsafeStatement:
		a.analyzeUnsafeStatement(stmt)
	case *ast.AsmStatement:
		a.analyzeAsmStatement(stmt)
	case *ast.ImplStatement:
		a.registerImplStatement(stmt)
	case *ast.StructStatement:
		for _, field := range stmt.Fields {
			a.resolveType(field.Type)
		}
	case *ast.InvalidStatement:
		// A node the parser has already reported is not reported again
		// (rules/compiler/parser_recovery.md — "Diagnostic deduplication").
		if stmt.Message != "" && !parserReported(stmt.Recovery) {
			a.addErrorAtToken(stmt.Token, "%s", stmt.Message)
		}
		return
	case *ast.InvalidDeclaration:
		if stmt.Message != "" && !parserReported(stmt.Recovery) {
			a.addErrorAtToken(stmt.Token, "%s", stmt.Message)
		}
		return
	}
}

// analyzeTestReturnStatement accepts only the bare early-success return form.
// A value is still analyzed for ordinary dependent diagnostics, but it never
// becomes a source-visible return type or test result value.
//
// Rules:
//   - rules/tooling/testing.md — §9.3 "Bare return"
//   - rules/tooling/testing.md — §9.4 "Return values are forbidden"
//   - rules/tooling/diagnostics.md — §§12 and 30 "Diagnostic registry" and "Testing requirements"
func (a *Analyzer) analyzeTestReturnStatement(statement *ast.ReturnStatement) {
	if statement == nil || statement.Value == nil {
		return
	}
	a.inferExpression(statement.Value)
	testName := ""
	if a.currentTest.Name != nil {
		testName = a.currentTest.Name.Value
	}
	a.addErrorAtTokenWithID(
		expressionToken(statement.Value),
		diagnostics.TestReturnValue,
		"test %q cannot return a value; use bare return to end the test invocation",
		testName,
	)
}

func isMustUseType(typ Type) bool {
	return typeRequiresExplicitHandling(typ, map[string]bool{})
}

func typeRequiresExplicitHandling(typ Type, visiting map[string]bool) bool {
	if typ.Kind == ReferenceType {
		// A reference does not own the lifecycle value it views.
		return false
	}
	typ = dereferenceType(typ)
	if typ.Kind == ResultType || isTaskType(typ) || isThreadType(typ) {
		return true
	}
	key := typeObligationKey(typ)
	if key != "" {
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)
	}
	for _, argument := range typ.TypeArgs {
		if typeRequiresExplicitHandling(argument, visiting) {
			return true
		}
	}
	if typ.Element != nil && typeRequiresExplicitHandling(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if typeRequiresExplicitHandling(field.Type, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeRequiresExplicitHandling(*variant.Payload, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if typeRequiresExplicitHandling(field.Type, visiting) {
				return true
			}
		}
	}
	return false
}

func isDiscardableType(typ Type) bool {
	return typeIsDiscardable(typ, map[string]bool{})
}

// typeIsDiscardable follows owned payload obligations, excluding observer T.
// Rules: rules/control-flow/discard.md — recursive discardability;
// rules/concurrency/threads.md §§40–42.
func typeIsDiscardable(typ Type, visiting map[string]bool) bool {
	if typ.Kind == ReferenceType {
		return true
	}
	// An error constraint does not prove that the substituted owned payload
	// is discardable, including inside another wrapper (MD-120 §4(4)).
	if typ.Kind == GenericType && typ.ErrorAssignable {
		return false
	}
	typ = dereferenceType(typ)
	// The observer's T is identity metadata, not an owned completion payload.
	// Rules: rules/concurrency/threads.md §§40(3),41(4),42(2–3).
	if isThreadObserverType(typ) {
		return true
	}
	if isTaskType(typ) || isThreadType(typ) {
		return false
	}
	key := typeObligationKey(typ)
	if key != "" {
		if visiting[key] {
			return true
		}
		visiting[key] = true
		defer delete(visiting, key)
	}
	for _, argument := range typ.TypeArgs {
		if !typeIsDiscardable(argument, visiting) {
			return false
		}
	}
	if typ.Element != nil && !typeIsDiscardable(*typ.Element, visiting) {
		return false
	}
	for _, field := range typ.Fields {
		if !typeIsDiscardable(field.Type, visiting) {
			return false
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && !typeIsDiscardable(*variant.Payload, visiting) {
			return false
		}
		for _, field := range variant.PayloadFields {
			if !typeIsDiscardable(field.Type, visiting) {
				return false
			}
		}
	}
	return true
}

func typeObligationKey(typ Type) string {
	if typ.Name != "" {
		return typeDisplayName(typ)
	}
	if typ.Kind == StructType || typ.Kind == UnionType || typ.Kind == ArrayType || typ.Kind == SliceType {
		return string(typ.Kind)
	}
	return ""
}

func expressionStatementDisplayName(expr ast.Expression) string {
	if call, ok := expr.(*ast.CallExpression); ok {
		if name := callExpressionName(call); name != "" {
			return name
		}
	}
	return expr.String()
}

// analyzeUnreachableStatement records the defined panic effect of a reachable
// checked unreachable statement. Branch analysis suppresses the effect when
// the source path has already been proven impossible.
//
// Rules:
//   - rules/errors/panic.md — § 16(2)–(6) "Checked unreachable"
//   - rules/errors/panic.md — § 21(5)–(6) "Panic-effect model"
func (a *Analyzer) analyzeUnreachableStatement(stmt *ast.UnreachableStatement) {
	if stmt == nil || a.summaryPass || !a.callGraphPathReachable {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicUnreachable, Source: stmt.Token, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonCheckedUnreachableReached}})
}

// analyzeDetachStatement requires a successfully created lifecycle owner before
// applying explicit relinquishment of its eventual result observation.
// Rules: rules/control-flow/discard.md §§23–24; rules/concurrency/tasks.md §22;
// rules/concurrency/threads.md — "Detach".
func (a *Analyzer) analyzeDetachStatement(stmt *ast.DetachStatement) {
	if stmt.Value == nil {
		a.addErrorAtToken(stmt.Token, "detach requires task or thread handle")
		return
	}
	valueType, _ := a.inferExpression(stmt.Value)
	if valueType.Kind == InvalidType {
		return
	}
	if _, creation := creationOwnerType(valueType); creation {
		a.addErrorAtTokenWithMetadata(expressionToken(stmt.Value), diagnostics.DetachBeforeCreationHandled,
			"Handle creation failure with try or match first, then detach the successful Task or Thread handle. The discard modifier relinquishes the eventual result; it never handles the creation error.",
			"cannot detach %s before handling creation failure", typeDisplayName(valueType))
		return
	}
	if !isTaskType(valueType) && !isThreadType(valueType) {
		a.addErrorAtToken(expressionToken(stmt.Value), "detach requires Task[T] or Thread[T], got %s", typeDisplayName(valueType))
		return
	}
	if len(valueType.TypeArgs) != 1 {
		return
	}
	resultType := valueType.TypeArgs[0]
	if resultType.Kind != VoidType && !stmt.DiscardResult {
		a.reportDetachWithoutResultDiscard(expressionToken(stmt.Value), valueType)
		return
	}
	if a.markMoveSource(stmt.Value) {
		if ident, ok := stmt.Value.(*ast.Identifier); ok {
			a.renameAvailabilityEnd(ident.Value, "detached")
		}
	}
	a.noteDetachSite(stmt.Token)
}

func (a *Analyzer) analyzeCancelStatement(stmt *ast.CancelStatement) {
	if a.inDeferBlock {
		a.reportInvalidDeferredCleanup(stmt.Token, "cancel")
		return
	}
	if a.cancellableDepth > 0 {
		return
	}
	if a.currentCallable == "" {
		a.addErrorAtToken(stmt.Token, "cancel is not valid outside a task or explicit thread context")
		return
	}
	// cancellation.md §§ 19–22: the callable requires a cancellable
	// execution; roots without one are rejected after the call graph exists.
	a.recordExecutionRequirement(requiresCancellableExecution, "cancel", stmt.Token)
}

func (a *Analyzer) bindAvailabilityPlaceRoot(expr ast.Expression) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if symbol, ok := a.symbols.lookup(expr.Value); ok {
			a.bindDefinition(expr.Token, symbol.Token)
		}
	case *ast.MemberExpression:
		a.bindAvailabilityPlaceRoot(expr.Object)
	case *ast.IndexExpression:
		a.bindAvailabilityPlaceRoot(expr.Left)
	case *ast.SliceExpression:
		a.bindAvailabilityPlaceRoot(expr.Left)
	}
}

// resolveOptionIfBinding validates the sole payload-binding form admitted in
// an if header and records the exact payload type, variant, and ownership
// action for branch analysis, lowering, and tooling.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests", §13 "No pattern binding in if", §17 "Branch scopes"
//   - rules/control-flow/flowcontrol_match.md — §12 "Payload binding scope" and ordinary payload ownership rules
//   - rules/corrections/applied/if-errorhandling-correction-20260824.md — "Positive Some binding"
func (a *Analyzer) resolveOptionIfBinding(stmt *ast.IfStatement) (matchPatternInfo, bool) {
	binding := stmt.OptionBinding
	if binding == nil || binding.Subject == nil || binding.Binding == nil {
		return matchPatternInfo{}, false
	}
	subjectType, _ := a.inferExpression(binding.Subject)
	if subjectType.Kind == InvalidType {
		return matchPatternInfo{BindingName: binding.Binding.Value, BindingType: Type{Kind: InvalidType}, PayloadToken: binding.Binding.Token}, true
	}
	if subjectType.Kind != UnionType || subjectType.Name != "Option" || len(subjectType.TypeArgs) != 1 {
		a.addErrorAtToken(binding.Token, "if is Some(binding) requires Option subject, got %s; use match for other payload variants", typeDisplayName(subjectType))
		return matchPatternInfo{BindingName: binding.Binding.Value, BindingType: Type{Kind: InvalidType}, PayloadToken: binding.Binding.Token}, true
	}
	variant, ok := lookupUnionVariant(subjectType, "Some")
	if !ok || variant.Payload == nil {
		a.addErrorAtToken(binding.Token, "compiler-known Option Some variant has no payload")
		return matchPatternInfo{BindingName: binding.Binding.Value, BindingType: Type{Kind: InvalidType}, PayloadToken: binding.Binding.Token}, true
	}

	info := matchPatternInfo{
		BindingName:    binding.Binding.Value,
		BindingType:    *variant.Payload,
		Kind:           "variant",
		Variant:        "Some",
		VariantIndex:   unionVariantIndex(subjectType, "Some"),
		PayloadVariant: "Some",
		PayloadToken:   binding.Binding.Token,
		PayloadNode:    binding.Binding,
		Subject:        binding.Subject,
	}
	if subjectPlace, placeOK := a.resolvePlace(binding.Subject); placeOK {
		info.PayloadPlace = unionPayloadPlace(subjectPlace, "Some", info.BindingType, info.PayloadToken)
	}
	info.PayloadMoves = requiresOwnershipTransfer(info.BindingType)
	a.resolvedOptionIfBindings[stmt] = ResolvedOptionIfBinding{
		SubjectType:   subjectType,
		PayloadType:   info.BindingType,
		BindingName:   info.BindingName,
		VariantIndex:  info.VariantIndex,
		BindingAction: resolvedMatchBindingAction(info),
	}
	return info, true
}

// analyzeOptionBindingBranchWithCallGraphReachability reuses the canonical
// union-payload branch machinery so the binding is true-branch-local and its
// copy/move state participates in the ordinary continuing-path merge.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests" and §17 "Branch scopes"
//   - rules/control-flow/flowcontrol_match.md — §12 "Payload binding scope"
func (a *Analyzer) analyzeOptionBindingBranchWithCallGraphReachability(stmt *ast.IfStatement, info matchPatternInfo, reachable bool) branchAnalysis {
	previous := a.callGraphPathReachable
	a.callGraphPathReachable = previous && reachable
	defer func() { a.callGraphPathReachable = previous }()
	if a.optionBindingArms == nil {
		a.optionBindingArms = map[*ast.IfStatement]*ast.MatchArm{}
	}
	arm := a.optionBindingArms[stmt]
	if arm == nil {
		arm = &ast.MatchArm{Token: stmt.OptionBinding.Binding.Token, BlockBody: stmt.Consequence}
		a.optionBindingArms[stmt] = arm
	}
	_, branch := a.analyzeMatchArmBody(arm, info)
	return branch
}

func (a *Analyzer) analyzeBranchBlockWithCallGraphReachability(block *ast.BlockStatement, reachable bool) branchAnalysis {
	previous := a.callGraphPathReachable
	a.callGraphPathReachable = previous && reachable
	defer func() {
		a.callGraphPathReachable = previous
	}()
	return a.analyzeBranchBlock(block)
}

type branchAnalysis struct {
	assigned           map[string]bool
	availabilityStates placeAvailabilityStates
	closedResources    resourceLifecycleStates
	borrows            map[string][]borrowRecord
	localRefContainers map[string]localReferenceOrigin
	arenaGenerations   map[string]int
	// referenceOrigins snapshots outer reference holders' origins at the end
	// of the branch; nil means the pre-branch origins (reference_origin_join.go).
	referenceOrigins map[string]Type
	continues        bool
	fallsThrough     bool
	// emptied names the matched bindings whose variant in this arm has nothing
	// to destroy (emptied_variants.go).
	emptied map[string]bool
}

// loopIterationAnalysisState is the loop-header snapshot: the same
// structured loopEdgeState every break and continue edge carries, plus the
// lexical scope state needed to replay the body.
type loopIterationAnalysisState struct {
	loopEdgeState
	symbols           *symbolTable
	completionSymbols *symbolTable
	constInts         map[string]*big.Int
	scopeDepth        int
}

func (a *Analyzer) captureLoopIterationAnalysisState() loopIterationAnalysisState {
	// The snapshot and the continuing analysis each get a layer over the
	// current one, which is no longer written (symbolTable invariant).
	snapshot, completionSnapshot := a.symbols.child(), a.completionSymbols.child()
	a.symbols, a.completionSymbols = a.symbols.child(), a.completionSymbols.child()
	return loopIterationAnalysisState{
		loopEdgeState:     a.captureLoopEdgeState(),
		symbols:           snapshot,
		completionSymbols: completionSnapshot,
		constInts:         copyConstInts(a.constInts),
		scopeDepth:        a.scopeDepth,
	}
}

func (a *Analyzer) analyzeBranchBlock(block *ast.BlockStatement) branchAnalysis {
	if block == nil {
		return branchAnalysis{assigned: copyAssigned(a.assigned), availabilityStates: copyAvailabilityStates(a.availabilityStates), closedResources: copyResourceLifecycleStates(a.closedResources), borrows: copyBorrows(a.borrows), localRefContainers: copyLocalRefContainers(a.localRefContainers), arenaGenerations: copyArenaGenerations(a.arenaGenerations), referenceOrigins: captureReferenceOrigins(a.symbols), continues: true}
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	a.closedResources = copyResourceLifecycleStates(previousClosedResources)
	a.borrows = copyBorrows(previousBorrows)
	a.localRefContainers = copyLocalRefContainers(previousLocalRefContainers)
	a.arenaGenerations = copyArenaGenerations(previousArenaGenerations)
	defer func() {
		a.symbols = previousSymbols
		a.restoreConstInts(previousConstInts)
		a.assigned = previousAssigned
		a.availabilityStates = previousMoveReasons
		a.closedResources = previousClosedResources
		a.borrows = previousBorrows
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
	}()

	a.analyzeBlockStatements(block)
	return branchAnalysis{
		assigned:           copyAssigned(a.assigned),
		availabilityStates: copyAvailabilityStates(a.availabilityStates),
		closedResources:    copyResourceLifecycleStates(a.closedResources),
		borrows:            copyBorrows(a.borrows),
		localRefContainers: copyLocalRefContainers(a.localRefContainers),
		arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
		referenceOrigins:   captureReferenceOrigins(a.symbols),
		continues:          a.blockCanFallThrough(block),
	}
}

func mergeContinuingAssigned(before map[string]bool, branches ...branchAnalysis) map[string]bool {
	var merged map[string]bool
	foundContinuing := false
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		if !foundContinuing {
			merged = copyAssigned(branch.assigned)
			foundContinuing = true
			continue
		}
		for name := range before {
			merged[name] = merged[name] && branch.assigned[name]
		}
	}
	if !foundContinuing {
		return copyAssigned(before)
	}
	return merged
}

func mergeContinuingBorrows(before map[string][]borrowRecord, branches ...branchAnalysis) map[string][]borrowRecord {
	merged := map[string][]borrowRecord{}
	foundContinuing := false
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		foundContinuing = true
		for root, records := range branch.borrows {
			for _, record := range records {
				if joinBorrowRecord(merged[root], record) {
					continue
				}
				record.Place = clonePlace(record.Place)
				merged[root] = append(merged[root], record)
			}
		}
	}
	if !foundContinuing {
		return copyBorrows(before)
	}
	return merged
}

func containsBorrowRecord(records []borrowRecord, target borrowRecord) bool {
	return borrowRecordIndex(records, target) >= 0
}

// joinBorrowRecord reports a record that already stands for target, after
// reducing it to what is known about both. The records own their Places.
// Rules: rules/memory/borrowing.md — §§ 12(8), 14.3(4).
func joinBorrowRecord(records []borrowRecord, target borrowRecord) bool {
	index := borrowRecordIndex(records, target)
	if index < 0 {
		return false
	}
	joinSymbolicPlaces(&records[index].Place, target.Place)
	return true
}

// borrowRecordIndex finds the record of the same borrow, or -1.
// Rules: rules/memory/borrowing.md — § 12(8).
func borrowRecordIndex(records []borrowRecord, target borrowRecord) int {
	for index, record := range records {
		if record.Root == target.Root &&
			record.Holder == target.Holder &&
			record.Kind == target.Kind &&
			record.Token.File == target.Token.File &&
			record.Token.Line == target.Token.Line &&
			record.Token.Column == target.Token.Column &&
			samePlaceIdentity(record.Place, target.Place) {
			return index
		}
	}
	return -1
}

func mergeContinuingLocalRefContainers(before map[string]localReferenceOrigin, branches ...branchAnalysis) map[string]localReferenceOrigin {
	states := make([]map[string]localReferenceOrigin, 0, len(branches))
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		states = append(states, branch.localRefContainers)
	}
	if len(states) == 0 {
		return copyLocalRefContainers(before)
	}
	return mergeReferenceOriginStates(states...)
}

// analyzeSelectBranchBody applies the already-prepared candidate's ownership
// commit and checks its body in a separate control-flow state. Operand evaluation
// is shared preparation and never repeated inside this selected path.
// Rules: rules/concurrency/select.md — §§7,38–42;
// rules/concurrency/blocking.md — §§3(3),7.
func (a *Analyzer) analyzeSelectBranchBody(prepared *preparedSelectBranch) branchAnalysis {
	branch := prepared.branch
	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	a.closedResources = copyResourceLifecycleStates(previousClosedResources)
	a.borrows = copyBorrows(previousBorrows)
	a.localRefContainers = copyLocalRefContainers(previousLocalRefContainers)
	a.arenaGenerations = copyArenaGenerations(previousArenaGenerations)
	defer func() {
		a.symbols = previousSymbols
		a.restoreConstInts(previousConstInts)
		a.assigned = previousAssigned
		a.availabilityStates = previousMoveReasons
		a.closedResources = previousClosedResources
		a.borrows = previousBorrows
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
	}()

	resultType, selectable := prepared.result, prepared.selectable
	for _, commit := range prepared.commits {
		a.applyConcurrentOwnership(commit)
	}
	if branch.Kind != ast.SelectDefaultBranch && !selectable {
		a.addErrorAtTokenWithMetadata(branch.Token, diagnostics.SelectOperationNotSelectable, "Use a compiler-defined waiting operation: ProcessObserver.Wait(), an eligible channel operation, await or join. Ordinary methods, metadata properties and Try operations do not define select readiness.", "operation is not selectable")
	}
	if branch.Binding != nil && resultType.Kind != InvalidType && resultType.Kind != VoidType {
		if a.defineSymbol(branch.Binding.Value, resultType, false, branch.Binding.Token) {
			a.assigned[branch.Binding.Value] = true
			a.patternBindings = append(a.patternBindings, branch.Binding.Token)
		}
	} else if branch.Binding != nil && resultType.Kind == VoidType {
		a.addErrorAtToken(branch.Binding.Token, "select branch binding requires non-void operation result")
	}
	a.analyzeBlockStatements(branch.Body)
	return branchAnalysis{
		assigned:           copyAssigned(a.assigned),
		availabilityStates: copyAvailabilityStates(a.availabilityStates),
		closedResources:    copyResourceLifecycleStates(a.closedResources),
		borrows:            copyBorrows(a.borrows),
		localRefContainers: copyLocalRefContainers(a.localRefContainers),
		arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
		referenceOrigins:   captureReferenceOrigins(a.symbols),
		continues:          a.blockCanFallThrough(branch.Body),
	}
}

func isOrderedSwitchType(typ Type) bool {
	return isNumericType(typ) || typ.Kind == StringType || typ.Kind == CharType || typ.Kind == RuneType
}

func (a *Analyzer) analyzeUnsafeStatement(stmt *ast.UnsafeStatement) {
	if stmt.Body == nil {
		return
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousUnsafe := a.inUnsafe

	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.enterUnsafeContext(stmt)
	a.inUnsafe = true

	a.analyzeBlockStatements(stmt.Body)
	a.leaveUnsafeContext()
	updatedAssigned := a.assigned
	a.symbols = previousSymbols
	a.restoreConstInts(previousConstInts)
	a.assigned = previousAssigned
	a.inUnsafe = previousUnsafe

	for name := range previousAssigned {
		if updatedAssigned[name] {
			a.assigned[name] = true
		}
	}
}

func (a *Analyzer) registerFunctionDeclarations(program *ast.Program) {
	a.withProgramModules(program, func(stmt ast.Statement) {
		fn, ok := stmt.(*ast.FunctionDeclaration)
		if !ok {
			return
		}
		a.registerFunctionDeclaration(fn)
	})
}

// registerFunctionDeclaration registers an ordinary module/local declaration;
// type-associated static members use the separate named registration path.
// Rules: rules/declarations/static.md — §9;
// rules/declarations/functions.md — §§22–24.
func (a *Analyzer) registerFunctionDeclaration(fn *ast.FunctionDeclaration) {
	if fn == nil || fn.Name == nil {
		return
	}
	if a.rejectNonMemberStaticFunction(fn) {
		return
	}
	a.registerFunctionDeclarationNamed(fn, fn.Name.Value)
}

func (a *Analyzer) registerFunctionDeclarationNamed(fn *ast.FunctionDeclaration, name string) {
	if a.recoveryInvalid(fn, false) {
		if fn != nil && fn.Name != nil {
			a.defineOrReuseStaticSymbol(name, Type{Kind: InvalidType}, false, fn.Name.Token)
		}
		return
	}
	if !a.validateOrdinaryReceiverContract(fn) {
		return
	}
	if isCompilerKnownFunctionName(name) || isCompilerKnownValueName(name) {
		a.addErrorAtToken(fn.Name.Token, "function %s is compiler-known and cannot be declared", name)
		return
	}
	if a.rejectUnresolvedGenericExtern(fn) {
		return
	}
	if len(fn.GenericParameters) > 0 {
		a.genericParameterNames(fn.GenericParameters)
		a.validateGenericParameterConstraints(fn.GenericParameters)
		a.withGenericTypeParameters(fn.GenericParameters, func() {
			a.registerFunctionDeclarationBody(fn, name)
		})
		return
	}
	a.registerFunctionDeclarationBody(fn, name)
}

func (a *Analyzer) registerCompilerKnownFunctions() {
	for _, known := range CompilerKnownFunctions() {
		a.functions[known.Name] = []Function{{
			Name:             known.Name,
			Module:           "core",
			CompilerKnownID:  known.ID,
			CompilerInternal: known.Internal,
			Parameters:       known.Parameters,
			ReturnType:       known.Result,
		}}
	}
}

func isCompilerKnownFunctionName(name string) bool {
	_, ok := compilerKnownFunction(name)
	return ok
}

func (a *Analyzer) registerFunctionDeclarationBody(fn *ast.FunctionDeclaration, name string) {
	// Recovered or programmatic ASTs must not bypass the declaration context.
	// Rules: rules/declarations/static.md — §9.
	if a.currentImplTarget == "" && a.rejectNonMemberStaticFunction(fn) {
		return
	}
	a.recordDefinition(fn.Name.Token)
	function := Function{
		Name:               name,
		CallableGuarantees: a.declaredCallableGuarantees[sourceTokenLocation(fn.Name.Token)],
		Module:             a.currentModule,
		GenericParameters:  genericParameterNameValues(fn.GenericParameters),
		GenericTypePack:    genericTypePackName(fn.GenericParameters),
		GenericConstraints: a.resolvedGenericParameterConstraints(fn.GenericParameters),
		Token:              fn.Name.Token,
		DeclarationEnd:     functionDeclarationEnd(fn),
		Extern:             fn.Extern,
		CVariadic:          fn.CVariadic != nil,
		Unsafe:             fn.Unsafe,
		Static:             fn.Static,
		ABI:                fn.ABI,
		LinkName:           fn.LinkName,
		AllocationEffect:   AllocationEffectNone,
	}
	if fn.HasBody() && !fn.Extern {
		function.ExecutionRequirements = normalizedRequirementClause(fn.ExecutionRequirements)
	}
	if a.currentImplTarget != "" {
		function.ImplTarget = a.currentImplTarget
		if !fn.Static {
			if target, ok := a.types[a.currentImplTarget]; ok {
				function.ReceiverMutable = a.functionBodyWritesTargetMember(fn.Body, target, functionParameterNames(fn))
			}
		}
	}
	if fn.Extern && !isSupportedExternABI(fn.ABI) {
		a.addErrorAtToken(fn.Token, "unknown extern ABI %q", fn.ABI)
	}
	if fn.Extern && hasAttribute(fn.Attributes, "noPanic") {
		function.TrustedNoPanic = true
	}
	if fn.Extern && hasAttribute(fn.Attributes, "noAlloc") {
		function.TrustedNoAlloc = true
	}
	if fn.Extern && hasAttribute(fn.Attributes, "noBlock") {
		function.TrustedNoBlock = true
	}

	seenParams := map[string]lexer.Token{}
	seenVariadic := false
	a.rejectExplicitImplSelfParameter(fn)
	for parameterIndex, param := range fn.Parameters {
		if a.currentImplTarget != "" && param.Name != nil && param.Name.Value == "self" {
			continue
		}
		if previous, exists := seenParams[param.Name.Value]; exists {
			a.addErrorAtTokenWithMetadataAndPrevious(param.Name.Token, previous, diagnostics.DuplicateLocalVariable,
				"Give each parameter a distinct name; a parameter list declares every name once (names_scopes_visibility.md).",
				"duplicate parameter %q", param.Name.Value)
			continue
		}
		a.checkConfusableInDomains(param.Name.Value, param.Name.Token, seenParams)
		seenParams[param.Name.Value] = param.Name.Token
		a.recordDefinition(param.Name.Token)
		a.validateParameterTypeShadowing(param.Name)

		paramType, ok := a.resolveType(param.Type)
		if !ok {
			// The reported parameter keeps its name and position, so neither its
			// uses nor calls of the function add follow-on errors.
			paramType = Type{Kind: InvalidType}
		}
		if paramType.Kind == VoidType {
			a.addErrorAtToken(param.Type.Token, "parameter %q cannot have type void; void is only valid as a function result or in an explicitly permitted type argument", param.Name.Value)
			continue
		}
		if isBareSliceType(paramType) {
			a.addErrorAtToken(param.Type.Token, "bare slice type %s must be used behind ref", typeDisplayName(paramType))
			continue
		}
		// The parameter stays declared so its uses report no follow-on errors.
		a.rejectInterfaceByValueParameter(param.Name.Value, paramType, param.Type.Token)
		if param.Consuming && paramType.Kind == ReferenceType {
			if paramType.ReferenceMutable {
				a.reportInvalidParameterMode(param.Name.Token, "consuming parameter cannot use ref mut type")
			} else {
				a.reportInvalidParameterMode(param.Name.Token, "consuming parameter cannot use ref type")
			}
			continue
		}
		if param.Variadic {
			// rules/declarations/functions.md sections 28 and 36: a native
			// pack is final, unique, and always uses ordinary per-element
			// transfer rather than `->` or a reference parameter mode.
			if seenVariadic {
				a.addErrorAtToken(param.Name.Token, "function may declare only one variadic parameter")
				continue
			}
			seenVariadic = true
			if parameterIndex != len(fn.Parameters)-1 {
				a.addErrorAtToken(param.Name.Token, "variadic parameter must be last")
				continue
			}
			if param.Consuming {
				a.reportInvalidParameterMode(param.Name.Token, "consuming variadic parameters are not supported")
				continue
			}
			if (param.Ref || param.MutableRef || paramType.Kind == ReferenceType) && !isDeclaredTypePackMode(paramType, function.GenericTypePack) {
				a.addErrorAtToken(param.Name.Token, "variadic parameter cannot use ref type")
				continue
			}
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
		if isBareSliceType(returnType) {
			a.addErrorAtToken(fn.ReturnType.Token, "bare slice type %s must be used behind ref", typeDisplayName(returnType))
			returnType = Type{Kind: InvalidType}
		}
		function.ReturnType = returnType
	} else {
		function.ReturnType = Type{Kind: InvalidType}
	}
	if a.currentImplTarget != "" {
		a.checkToStringSignature(fn, function.ReturnType)
	}

	for _, existing := range a.functions[name] {
		if sameFunctionSignature(existing, function) {
			if strings.HasPrefix(name, "@init:") {
				parameters := make([]string, 0, len(function.Parameters))
				for _, parameter := range function.Parameters {
					parameters = append(parameters, typeDisplayName(parameter.Type))
				}
				a.addErrorAtTokenWithPrevious(
					fn.Name.Token,
					existing.Token,
					"duplicate init signature init(%s) for %s; construction error types do not distinguish initializer overloads",
					strings.Join(parameters, ", "),
					strings.TrimPrefix(name, "@init:"),
				)
				return
			}
			if functionParametersDifferOnlyByConsumingMode(existing.Parameters, function.Parameters) {
				a.addErrorAtTokenWithMetadataAndPrevious(fn.Name.Token, existing.Token, diagnostics.InvalidParameterMode, "A call cannot choose an overload by ownership marker: give the overloads different parameter types or different names.", "function overloads cannot differ only by consuming parameter mode")
				return
			}
			a.addErrorAtTokenWithPreviousID(fn.Name.Token, existing.Token, diagnostics.DuplicateDeclaration, "duplicate function %q with same signature", name)
			return
		}
	}
	if function.Extern && function.LinkName != "" {
		foreignName := function.LinkName
		if previous, exists := a.externSymbols[foreignName]; exists {
			a.addErrorAtTokenWithPrevious(fn.Name.Token, previous.Token, "duplicate extern symbol %q", foreignName)
			return
		}
		a.externSymbols[foreignName] = function
	}

	a.functions[name] = append(a.functions[name], function)
	nodeID := a.callGraph.addCallable(function)
	// A library Target has no program entry (initialization.md § 26), so its
	// `main` is an ordinary function, not a program-entry root.
	if isProgramEntryFunction(function) && a.programTargetKind != ProgramTargetLibrary {
		a.callGraph.addRoot(CallRootProgramEntry, nodeID, function.Token)
	}
}

func isProgramEntryFunction(function Function) bool {
	if function.Module != "main" || function.Name != "main" || function.Extern || len(function.Parameters) != 0 {
		return false
	}
	return function.ReturnType.Kind == VoidType || (function.ReturnType.Kind == IntType && function.ReturnType.Name == "int")
}

func functionParametersDifferOnlyByConsumingMode(left []FunctionParameter, right []FunctionParameter) bool {
	if len(left) != len(right) {
		return false
	}
	different := false
	for i := range left {
		if left[i].Variadic != right[i].Variadic || !sameConcreteType(left[i].Type, right[i].Type) || left[i].Ref != right[i].Ref || left[i].MutableRef != right[i].MutableRef {
			return false
		}
		if left[i].Consuming != right[i].Consuming {
			different = true
		}
	}
	return different
}

// functionVariadicParameter returns the final native parameter pack described
// by rules/declarations/functions.md sections 28 and 35. Function.Parameters
// stores its element type; the pack itself only exists in the callee body.
func functionVariadicParameter(function Function) (FunctionParameter, bool) {
	if len(function.Parameters) == 0 {
		return FunctionParameter{}, false
	}
	parameter := function.Parameters[len(function.Parameters)-1]
	return parameter, parameter.Variadic
}

// functionFixedParameterCount separates the required prefix from the final
// native pack required by rules/declarations/functions.md section 28.
func functionFixedParameterCount(function Function) int {
	if _, ok := functionVariadicParameter(function); ok {
		return len(function.Parameters) - 1
	}
	return len(function.Parameters)
}

// functionAcceptsArgumentCount admits zero or more trailing pack elements as
// required by rules/declarations/functions.md section 28.
func functionAcceptsArgumentCount(function Function, argumentCount int) bool {
	if sequence, known := inferredTypePack(function); known {
		return argumentCount == functionFixedParameterCount(function)+len(sequence)
	}
	if _, variadic := functionVariadicParameter(function); variadic {
		return argumentCount >= functionFixedParameterCount(function)
	}
	if function.CVariadic && function.CVariadicArguments == 0 {
		return argumentCount >= len(function.Parameters)
	}
	return argumentCount == len(function.Parameters)
}

// functionAcceptsCallArguments additionally verifies that a runtime-length
// spread begins only after every fixed parameter. A possibly empty source
// cannot safely satisfy a required fixed parameter; rules/declarations/
// functions.md section 35 reserves runtime arity for the trailing pack.
func functionAcceptsCallArguments(function Function, argumentCount int, runtimeSpreadValues []bool) bool {
	if len(runtimeSpreadValues) != argumentCount {
		return false
	}
	for argumentIndex, runtimeSpread := range runtimeSpreadValues {
		if runtimeSpread {
			if function.GenericTypePack != "" {
				return false
			}
			if _, variadic := functionVariadicParameter(function); !variadic || argumentIndex < functionFixedParameterCount(function) {
				return false
			}
		}
	}
	return functionAcceptsArgumentCount(function, argumentCount)
}

// functionParameterForArgument maps every trailing source argument to the
// variadic element parameter, retaining owned/shared/exclusive mode per position.
// Rules: rules/declarations/functions.md §§33,38A(3),(9).
func functionParameterForArgument(function Function, argumentIndex int) (FunctionParameter, bool) {
	if argumentIndex < 0 {
		return FunctionParameter{}, false
	}
	fixedCount := functionFixedParameterCount(function)
	if argumentIndex < fixedCount {
		return function.Parameters[argumentIndex], true
	}
	if parameter, variadic := functionVariadicParameter(function); variadic {
		if sequence, known := inferredTypePack(function); known {
			index := argumentIndex - fixedCount
			if index < 0 || index >= len(sequence) {
				return FunctionParameter{}, false
			}
			element := sequence[index]
			parameter.PackPosition = index + 1
			if parameter.Type.Kind == ReferenceType {
				parameter.Type.Element = &element
			} else {
				parameter.Type = element
			}
		}
		return parameter, true
	}
	return FunctionParameter{}, false
}

// anyFunctionIsVariadic decides whether source spread evaluation may use the
// runtime-arity path defined by rules/declarations/functions.md section 35.
func anyFunctionIsVariadic(functions []Function) bool {
	for _, function := range functions {
		if _, ok := functionVariadicParameter(function); ok {
			return true
		}
	}
	return false
}

func isSupportedExternABI(abi string) bool {
	switch abi {
	case "Sec", "C", "system":
		return true
	default:
		return false
	}
}

func numericTypeSizeBytes(typ Type) int64 {
	switch typ.Name {
	case "int8", "uint8", "byte":
		return 1
	case "int16", "uint16":
		return 2
	case "int32", "uint32", "float32":
		return 4
	case "int128", "uint128":
		return 16
	case "int256", "uint256":
		return 32
	default:
		return 8
	}
}

func isFFICompatibleParameterType(typ Type) bool {
	// Safe references are legal only in this parameter-specific position. They
	// express a non-null, call-bounded, non-retained foreign borrow and remain
	// invalid as raw foreign returns or stored foreign pointer fields.
	return typ.Kind == ReferenceType || isFFICompatibleType(typ)
}

func isFFICompatibleType(typ Type) bool {
	switch typ.Kind {
	case IntType, UintType, FloatType, RawPtrType, VoidType:
		return true
	case EnumType:
		return typ.Underlying != "" && typ.Underlying != "enum"
	default:
		return false
	}
}

func (a *Analyzer) lookupFunctionByToken(name string, token lexer.Token) (Function, bool) {
	for _, function := range a.functions[name] {
		if function.Token.File == token.File && function.Token.Line == token.Line && function.Token.Column == token.Column {
			return function, true
		}
	}
	return Function{}, false
}

func (a *Analyzer) analyzeFunctionBodies(program *ast.Program) {
	a.withProgramModules(program, func(stmt ast.Statement) {
		fn, ok := stmt.(*ast.FunctionDeclaration)
		if !ok {
			return
		}
		a.analyzeFunctionBody(fn)
	})
}

func (a *Analyzer) analyzeFunctionBody(fn *ast.FunctionDeclaration) {
	if fn == nil || fn.Name == nil {
		return
	}
	a.analyzeFunctionBodyNamed(fn, fn.Name.Value)
}

// rejectExplicitImplSelfParameter reports the legacy explicit receiver
// parameter with its registered migration diagnostic: impl methods receive
// self implicitly, and receiver capability is written on the method.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 3–4 (explicit `ref self` is invalid legacy syntax)
//   - rules/declarations/impl.md — implicit receiver
func (a *Analyzer) rejectExplicitImplSelfParameter(fn *ast.FunctionDeclaration) {
	if a.currentImplTarget == "" || fn == nil {
		return
	}
	for _, param := range fn.Parameters {
		if param.Name != nil && param.Name.Value == "self" {
			a.addErrorAtTokenWithMetadata(param.Name.Token, diagnostics.ExplicitSelfParameter,
				"remove the self parameter; the method receives self implicitly, and a mutating method is inferred from writes to self",
				"impl methods have implicit self; remove self from the parameter list")
		}
	}
}

func (a *Analyzer) defineImplicitImplSelfSymbol(block *ast.BlockStatement, mutableSelf bool) {
	if a.currentImplTarget == "" {
		return
	}
	target, ok := a.types[a.currentImplTarget]
	if !ok || target.Kind == InvalidType {
		return
	}
	a.defineInstanceSymbols(target, mutableSelf, lexer.Token{})
}

func (a *Analyzer) defineImplicitImplInstanceSymbols(block *ast.BlockStatement, mutableSelf bool) {
	a.defineImplicitImplSelfSymbol(block, mutableSelf)
}

func (a *Analyzer) defineInstanceSymbols(target Type, mutableSelf bool, selfToken lexer.Token) {
	target = a.ownInstance(target)
	a.symbols.set("self", Symbol{Name: "self", Type: target, Mutable: mutableSelf, Token: selfToken, Storage: StorageOriginAutomatic, Local: false, ScopeDepth: 0})
	a.assigned["self"] = true
	delete(a.constInts, "self")
	for _, field := range target.Fields {
		if _, exists := a.symbols.lookup(field.Name); exists {
			continue
		}
		a.symbols.set(field.Name, Symbol{Name: field.Name, Type: field.Type, Mutable: mutableSelf, ImplicitMember: true, Token: field.Token, Storage: StorageOriginAutomatic, Local: false, ScopeDepth: 0})
		a.assigned[field.Name] = true
		delete(a.constInts, field.Name)
	}
	for _, field := range target.RegisterFields {
		if field.Name == "_" {
			continue
		}
		if _, exists := a.symbols.lookup(field.Name); exists {
			continue
		}
		a.symbols.set(field.Name, Symbol{Name: field.Name, Type: field.Type, Mutable: mutableSelf, ImplicitMember: true, Token: field.Token, Storage: StorageOriginAutomatic, Local: false, ScopeDepth: 0, RegisterAccess: field.Access})
		a.assigned[field.Name] = true
		delete(a.constInts, field.Name)
	}
	for _, property := range target.Properties {
		if property.Static {
			continue
		}
		if _, exists := a.symbols.lookup(property.Name); exists {
			continue
		}
		a.symbols.set(property.Name, Symbol{Name: property.Name, Type: property.Type, Mutable: mutableSelf && property.HasSetter, ImplicitMember: true, Token: property.Token, Storage: StorageOriginAutomatic, Local: false, ScopeDepth: 0})
		a.assigned[property.Name] = true
		delete(a.constInts, property.Name)
	}
	for _, event := range target.Events {
		if _, exists := a.symbols.lookup(event.Name); exists {
			continue
		}
		a.symbols.set(event.Name, Symbol{Name: event.Name, Type: event.Type, Mutable: false, ImplicitMember: true, Token: event.Token, Storage: StorageOriginAutomatic, Local: false, ScopeDepth: 0})
		a.assigned[event.Name] = true
		delete(a.constInts, event.Name)
	}
}

func functionBodyUsesSelf(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.Statements {
		if statementUsesSelf(stmt) {
			return true
		}
	}
	return false
}

func functionBodyWritesSelf(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.Statements {
		if statementWritesSelf(stmt) {
			return true
		}
	}
	return false
}

func functionParameterNames(fn *ast.FunctionDeclaration) map[string]bool {
	names := map[string]bool{}
	if fn == nil {
		return names
	}
	for _, param := range fn.Parameters {
		if param != nil && param.Name != nil {
			names[param.Name.Value] = true
		}
	}
	return names
}

func copyBoolMap(in map[string]bool) map[string]bool {
	out := map[string]bool{}
	for name, value := range in {
		out[name] = value
	}
	return out
}

func expressionUsesSelf(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case nil:
		return false
	case *ast.Identifier:
		return expr.Value == "self"
	case *ast.PrefixExpression:
		return expressionUsesSelf(expr.Right)
	case *ast.InfixExpression:
		return expressionUsesSelf(expr.Left) || expressionUsesSelf(expr.Right)
	case *ast.RangeExpression:
		return expressionUsesSelf(expr.Start) || expressionUsesSelf(expr.End)
	case *ast.BitExtractionExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.ConversionExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.CallExpression:
		if expressionUsesSelf(expr.Callee) {
			return true
		}
		for _, arg := range expr.Arguments {
			if expressionUsesSelf(arg) {
				return true
			}
		}
	case *ast.OkExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.ErrExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.TryExpression:
		return expressionUsesSelf(expr.Expression)
	case *ast.MatchExpression:
		if expressionUsesSelf(expr.Subject) {
			return true
		}
		for _, arm := range expr.Arms {
			if arm == nil {
				continue
			}
			if expressionUsesSelf(arm.Guard) || expressionUsesSelf(arm.Body) {
				return true
			}
			if arm.ReturnBody != nil && statementUsesSelf(arm.ReturnBody) {
				return true
			}
			if functionBodyUsesSelf(arm.BlockBody) {
				return true
			}
		}
	case *ast.MemberExpression:
		return expressionUsesSelf(expr.Object)
	case *ast.ArrayLiteral:
		for _, element := range expr.Elements {
			if expressionUsesSelf(element) {
				return true
			}
		}
	case *ast.SpreadExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.IndexExpression:
		return expressionUsesSelf(expr.Left) || expressionUsesSelf(expr.Index)
	case *ast.SliceExpression:
		return expressionUsesSelf(expr.Left) || expressionUsesSelf(expr.Start) || expressionUsesSelf(expr.End)
	case *ast.RefExpression:
		return expressionUsesSelf(expr.Value)
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field != nil && expressionUsesSelf(field.Value) {
				return true
			}
		}
	case *ast.SpawnExpression:
		return expressionUsesSelf(expr.Configuration) || expressionUsesSelf(expr.Value) || functionBodyUsesSelf(expr.Body)
	case *ast.AwaitExpression:
		return expressionUsesSelf(expr.Value)
	}
	return false
}

func (a *Analyzer) matchPatternInfoNoDiagnostics(pattern ast.Expression, subjectType Type) (matchPatternInfo, bool) {
	switch pattern := pattern.(type) {
	case *ast.OkExpression:
		if subjectType.Kind != ResultType || len(subjectType.TypeArgs) != 2 {
			return matchPatternInfo{}, false
		}
		return matchPatternInfo{Kind: "Ok"}, true
	case *ast.ErrExpression:
		if subjectType.Kind != ResultType || len(subjectType.TypeArgs) != 2 {
			return matchPatternInfo{}, false
		}
		return matchPatternInfo{Kind: "Err"}, true
	case *ast.MemberExpression:
		// rules/control-flow/flowcontrol_match.md, "Variant patterns": the
		// match subject supplies generic arguments for a qualified payload-less
		// union variant such as Option.None. Resolving the open Option symbol
		// first would incorrectly compare Option against Option[T].
		if subjectType.Kind == UnionType {
			owner, ownerOK := typePathFromExpression(pattern.Object)
			variant, variantOK := lookupUnionVariant(subjectType, pattern.Property.Value)
			if ownerOK && a.resolveTypeName(owner) == subjectType.Name && variantOK {
				if variant.Payload != nil || len(variant.PayloadFields) > 0 {
					return matchPatternInfo{}, false
				}
				return matchPatternInfo{Kind: "variant", Variant: variant.Name, VariantIndex: unionVariantIndex(subjectType, variant.Name)}, true
			}
		}
		patternType, ok := a.inferMemberExpression(pattern)
		if !ok || patternType.Kind == InvalidType || !sameConcreteType(patternType, subjectType) {
			return matchPatternInfo{}, false
		}
		if subjectType.Kind == EnumType {
			enumCase, exists := subjectType.EnumConsts[pattern.Property.Value]
			key, keyed := enumValueClassKey(enumCase)
			if !exists || !keyed {
				return matchPatternInfo{}, false
			}
			info := matchPatternInfo{
				Kind: "variant", Variant: pattern.Property.Value,
				EnumValueKey: key, EnumCaseName: enumCase.Name,
			}
			if enumCase.Value != nil {
				info.EnumNumericValue = new(big.Int).Set(enumCase.Value)
			}
			return info, true
		}
		return matchPatternInfo{Kind: "variant", Variant: pattern.Property.Value, VariantIndex: unionVariantIndex(subjectType, pattern.Property.Value)}, true
	case *ast.CallExpression:
		if subjectType.Kind != UnionType {
			return matchPatternInfo{}, false
		}
		variantName := ""
		switch callee := pattern.Callee.(type) {
		case *ast.Identifier:
			variantName = callee.Value
		case *ast.MemberExpression:
			variantName = callee.Property.Value
		}
		variant, ok := lookupUnionVariant(subjectType, variantName)
		if !ok || len(pattern.Arguments) != 1 || variant.Payload == nil && len(variant.PayloadFields) == 0 {
			return matchPatternInfo{}, false
		}
		return matchPatternInfo{Kind: "variant", Variant: variant.Name}, true
	case *ast.Identifier:
		// flowcontrol_match.md § 8(1), (4): bare Ok/Err of a Result subject.
		if subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 && (pattern.Value == "Ok" || pattern.Value == "Err") {
			if _, shadowed := a.symbols.lookup(pattern.Value); !shadowed {
				return matchPatternInfo{Kind: pattern.Value, PayloadVariant: pattern.Value}, true
			}
		}
		if pattern.Value != "_" {
			return matchPatternInfo{}, false
		}
		return matchPatternInfo{BindingName: pattern.Value, BindingType: subjectType, Kind: "catchall"}, true
	default:
		return matchPatternInfo{}, false
	}
}

func isBoolLiteral(expr ast.Expression, value bool) bool {
	lit, ok := expr.(*ast.BooleanLiteral)
	return ok && lit.Value == value
}

func blockEndsWithFallthrough(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}
	for i := len(block.Statements) - 1; i >= 0; i-- {
		if _, ok := block.Statements[i].(*ast.CommentStatement); ok {
			continue
		}
		_, ok := block.Statements[i].(*ast.FallthroughStatement)
		return ok
	}
	return false
}

func switchCoversBoolLiterals(stmt *ast.SwitchStatement) bool {
	if stmt == nil || stmt.Subject == nil {
		return false
	}
	seen := map[bool]bool{}
	for _, clause := range stmt.Cases {
		for _, item := range clause.Items {
			valueCase, ok := item.(*ast.SwitchValueCase)
			if !ok {
				continue
			}
			literal, ok := valueCase.Value.(*ast.BooleanLiteral)
			if ok {
				seen[literal.Value] = true
			}
		}
	}
	return seen[true] && seen[false]
}

// typeContainsReference follows carried references rather than phantom result
// identities. A reference to an observer still borrows the observer itself.
// Rules: rules/memory/references.md — reference-containing types;
// rules/concurrency/threads.md §§40(3),42(3).
func typeContainsReference(typ Type, visiting map[string]bool) bool {
	if typeCarriesReferenceOrigin(typ) {
		return true
	}
	if isThreadObserverType(typ) {
		return false
	}
	identity := typeDeclarationIdentity(typ)
	if identity != "" && visiting[identity] {
		return false
	}
	if identity != "" {
		visiting[identity] = true
		defer delete(visiting, identity)
	}
	if typ.Element != nil && typeContainsReference(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if typeContainsReference(field.Type, visiting) {
			return true
		}
	}
	for _, arg := range typ.TypeArgs {
		if typeContainsReference(arg, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeContainsReference(*variant.Payload, visiting) {
			return true
		}
	}
	return false
}

func (a *Analyzer) setFunctionReferenceSummary(function Function) {
	overloads := a.functions[function.Name]
	for index := range overloads {
		if overloads[index].Token.Line != function.Token.Line || overloads[index].Token.Column != function.Token.Column {
			continue
		}
		overloads[index].ReturnOrigin = a.widenGrowingSummary(function.Token, overloads[index].ReturnOrigin, overloads[index].HasReturnOrigin, cloneLocalReferenceOrigin(a.currentFunctionSummary))
		overloads[index].HasReturnOrigin = a.hasCurrentFunctionSummary
		overloads[index].rawAddress = a.currentRawAddress
		overloads[index].returnedCallables = a.returnedCallables()
		overloads[index].ArenaParameterResets = sortedArenaParameterResets(a.currentArenaParameterResets)
		overloads[index].ArenaPlaceResets = sortedArenaPlaceResets(a.currentArenaPlaceResets)
		overloads[index].EnvironmentStores = sortedEnvironmentStores(a.currentEnvironmentStores)
		a.functions[function.Name] = overloads
		return
	}
}

func containsCapturedLambdaExpression(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.LambdaExpression:
		return len(expr.Captures) > 0
	case *ast.PrefixExpression:
		return containsCapturedLambdaExpression(expr.Right)
	case *ast.InfixExpression:
		return containsCapturedLambdaExpression(expr.Left) || containsCapturedLambdaExpression(expr.Right)
	case *ast.BitExtractionExpression:
		return containsCapturedLambdaExpression(expr.Value)
	case *ast.ConversionExpression:
		return containsCapturedLambdaExpression(expr.Value)
	}
	return false
}

func cloneLocalReferenceOrigin(origin localReferenceOrigin) localReferenceOrigin {
	origin.Place = clonePlace(origin.Place)
	origin.Places = clonePlaces(origin.Places)
	origin.Arena = append([]ReferenceOriginAlternative(nil), origin.Arena...)
	if len(origin.Contained) > 0 {
		contained := origin.Contained
		origin.Contained = make(map[string]localReferenceOrigin, len(contained))
		for path, child := range contained {
			origin.Contained[path] = cloneLocalReferenceOrigin(child)
		}
	}
	return origin
}

func recomputeContainedOriginSummary(origin *localReferenceOrigin) {
	if origin == nil {
		return
	}
	origin.Local = false
	origin.MatchScoped = false
	origin.Name = ""
	origin.Token = lexer.Token{}
	for _, child := range origin.Contained {
		if child.Local && !origin.Local {
			origin.Local, origin.Name, origin.Token = true, child.Name, child.Token
		}
		if child.MatchScoped && !origin.MatchScoped {
			origin.MatchScoped = true
			if origin.Name == "" {
				origin.Name, origin.Token = child.Name, child.Token
			}
		}
	}
}

func prefixContainedOrigins(prefix string, origins map[string]localReferenceOrigin, out map[string]localReferenceOrigin) {
	for path, origin := range origins {
		out[prefix+path] = cloneLocalReferenceOrigin(origin)
	}
}

func (a *Analyzer) directReferenceOrigin(expr ast.Expression) (localReferenceOrigin, bool) {
	if spread, ok := expr.(*ast.SpreadExpression); ok {
		return a.directReferenceOrigin(spread.Value)
	}
	// `P: <-view` stores the moved holder's own borrow.
	if move, ok := expr.(*ast.PrefixExpression); ok && move.Operator == "<-" {
		return a.directReferenceOrigin(move.Right)
	}
	typ, ok := a.expressionTypes[expr]
	if !ok {
		typ, _ = a.inferExpression(expr)
	}
	if !typeCarriesReferenceOrigin(typ) {
		return localReferenceOrigin{}, false
	}
	origin := localReferenceOrigin{
		Name:        typ.ReferenceOriginName,
		Token:       typ.ReferenceOriginToken,
		Local:       typ.ReferenceOriginLocal,
		MatchScoped: typ.ReferenceOriginMatchScoped,
		Mutable:     typ.ReferenceMutable,
		Arena:       arenaOriginAlternatives(typ),
	}
	if known, tracked := a.trackedReferenceOrigin(expr); tracked && !origin.Local && known.Local {
		origin.Name, origin.Token, origin.Local = known.Name, known.Token, true
	}
	if a.referencePlaceOriginIsAmbiguous(expr) {
		origin.Unknown = true
		origin.Ambiguous = true
		return origin, true
	}
	if place, placeOK := a.referencePlaceOrigin(expr); placeOK {
		origin = localOriginWithPlaces(origin, placeOriginAlternatives(place))
	} else if place, placeOK := a.resolvePlace(expr); placeOK {
		// A reference parameter has no local holder entry, but its parameter
		// place is still a stable compile-time provenance root.
		origin = localOriginWithPlaces(origin, placeOriginAlternatives(place))
	}
	if len(localOriginPlaces(origin)) == 0 {
		// A value with no Place of its own, such as the joined arms of a
		// match, still refers to what was recorded when it was produced
		// (borrowing.md § 12(7); lifetime_analysis.md § 11).
		if known, produced := a.expressionReferenceOrigins[expr]; produced && (len(localOriginPlaces(known)) != 0 || known.Unknown) {
			return cloneLocalReferenceOrigin(known), true
		}
	}
	if !origin.Local && !origin.MatchScoped && len(localOriginPlaces(origin)) == 0 && len(origin.Arena) == 0 {
		return localReferenceOrigin{}, false
	}
	return origin, true
}

// trackedReferenceOrigin reads the origin kept for a produced reference or for
// the binding that holds one. A type alone does not say that the reference a
// call returned refers to storage of this function.
// Rules: rules/memory/lifetime_analysis.md — §§ 14.7, 28; rules/memory/references.md — § 7.
func (a *Analyzer) trackedReferenceOrigin(expr ast.Expression) (localReferenceOrigin, bool) {
	if origin, produced := a.expressionReferenceOrigins[expr]; produced {
		return origin, true
	}
	if name, named := expr.(*ast.Identifier); named {
		origin, held := a.localRefContainers[name.Value]
		return origin, held
	}
	return a.producedPartOrigin(expr)
}

func (a *Analyzer) localReferenceOriginForExpression(value ast.Expression) (localReferenceOrigin, bool) {
	originName, originToken, ok := a.localReferenceOriginInExpression(value)
	origin := localReferenceOrigin{Name: originName, Token: originToken, Local: ok}
	if !ok {
		originName, originToken, ok = a.matchScopedReferenceOriginInExpression(value)
		if !ok {
			return localReferenceOrigin{}, false
		}
		origin.Name = originName
		origin.Token = originToken
		origin.MatchScoped = true
	}
	if place, placeOK := a.referencePlaceOrigin(value); placeOK {
		origin = localOriginWithPlaces(origin, placeOriginAlternatives(place))
	}
	return origin, true
}

// matchScopedReferenceOriginInExpression identifies values that would carry a
// union-arm borrow beyond the arm. A computed property result inherits that
// restriction only when its declared type can itself contain a reference.
//
// Rules:
//   - rules/declarations/properties.md — §4 "Getter semantics"
//   - rules/memory/ownership.md — §28.1 "Match bindings"
func (a *Analyzer) matchScopedReferenceOriginInExpression(expr ast.Expression) (string, lexer.Token, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if origin, ok := a.localRefContainers[expr.Value]; ok && origin.MatchScoped {
			return origin.Name, origin.Token, true
		}
		if symbol, ok := a.symbols.lookup(expr.Value); ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginMatchScoped {
			return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, true
		}
	case *ast.CallExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok && origin.MatchScoped {
			return origin.Name, origin.Token, true
		}
	case *ast.RefExpression:
		return a.matchScopedReferenceOriginInExpression(expr.Value)
	case *ast.MemberExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok && origin.MatchScoped {
			return origin.Name, origin.Token, true
		}
		if origin, ok := a.containedOriginForAccess(expr); ok {
			if origin.MatchScoped {
				return origin.Name, origin.Token, true
			}
			return "", lexer.Token{}, false
		}
		if valueType, ok := a.expressionTypes[expr]; ok {
			// A getter may compute an ordinary value from a branch-scoped
			// receiver. Only a member result that can itself carry reference
			// provenance keeps the receiver's escape restriction.
			if !typeCarriesReferenceOrigin(valueType) {
				return "", lexer.Token{}, false
			}
			if valueType.ReferenceOriginMatchScoped {
				return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
			}
		}
		return a.matchScopedReferenceOriginInExpression(expr.Object)
	case *ast.IndexExpression:
		if origin, ok := a.containedOriginForAccess(expr); ok {
			if origin.MatchScoped {
				return origin.Name, origin.Token, true
			}
			return "", lexer.Token{}, false
		}
		if valueType, ok := a.expressionTypes[expr]; ok && typeCarriesReferenceOrigin(valueType) && valueType.ReferenceOriginMatchScoped {
			return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
		}
		return a.matchScopedReferenceOriginInExpression(expr.Left)
	case *ast.SliceExpression:
		if valueType, ok := a.expressionTypes[expr]; ok && typeCarriesReferenceOrigin(valueType) && valueType.ReferenceOriginMatchScoped {
			return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
		}
		return a.matchScopedReferenceOriginInExpression(expr.Left)
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field != nil {
				if name, token, ok := a.matchScopedReferenceOriginInExpression(field.Value); ok {
					return name, token, true
				}
			}
		}
	case *ast.ArrayLiteral:
		for _, element := range expr.Elements {
			if name, token, ok := a.matchScopedReferenceOriginInExpression(element); ok {
				return name, token, true
			}
		}
	case *ast.OkExpression:
		if expr.Value != nil {
			return a.matchScopedReferenceOriginInExpression(expr.Value)
		}
	case *ast.ErrExpression:
		if expr.Value != nil {
			return a.matchScopedReferenceOriginInExpression(expr.Value)
		}
	case *ast.BitExtractionExpression:
		return a.matchScopedReferenceOriginInExpression(expr.Value)
	case *ast.ConversionExpression:
		return a.matchScopedReferenceOriginInExpression(expr.Value)
	case *ast.PrefixExpression:
		if expr.Operator == "*" {
			// MD-063: `*r` reads the referent value, not the reference.
			return "", lexer.Token{}, false
		}
		return a.matchScopedReferenceOriginInExpression(expr.Right)
	case *ast.InfixExpression:
		if a.membershipDropsReferenceOrigins(expr) {
			return "", lexer.Token{}, false
		}
		if name, token, ok := a.matchScopedReferenceOriginInExpression(expr.Left); ok {
			return name, token, true
		}
		return a.matchScopedReferenceOriginInExpression(expr.Right)
	case *ast.LambdaExpression:
		for _, capture := range expr.Captures {
			if capture.Name == nil {
				continue
			}
			if origin, ok := a.localRefContainers[capture.Name.Value]; ok && origin.MatchScoped {
				return origin.Name, origin.Token, true
			}
			if symbol, ok := a.symbols.lookup(capture.Name.Value); ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginMatchScoped {
				return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, true
			}
		}
	}
	return "", lexer.Token{}, false
}

func (a *Analyzer) localReferenceOriginForTransfer(value ast.Expression) (localReferenceOrigin, bool) {
	switch value := value.(type) {
	case *ast.Identifier:
		if origin, ok := a.localRefContainers[value.Value]; ok {
			return cloneLocalReferenceOrigin(origin), true
		}
	case *ast.BitExtractionExpression:
		return a.localReferenceOriginForTransfer(value.Value)
	case *ast.ConversionExpression:
		return a.localReferenceOriginForTransfer(value.Value)
	}
	return localReferenceOrigin{}, false
}

func (a *Analyzer) referencePlaceOriginIsAmbiguous(expr ast.Expression) bool {
	if origin, ok := a.expressionReferenceOrigins[expr]; ok && origin.Unknown {
		return true
	}
	if origin, ok := a.containedOriginForAccess(expr); ok {
		return origin.Unknown
	}
	root, ok := borrowRootName(expr)
	if !ok {
		return false
	}
	origin, ok := a.localRefContainers[root]
	return ok && origin.Unknown
}

func placeFromReferenceOrigin(origin localReferenceOrigin, holder string) (Place, bool) {
	places := localOriginPlaces(origin)
	if len(places) == 0 {
		return Place{}, false
	}
	place := clonePlace(places[0])
	place.ReferenceHolder = holder
	for _, alternative := range places[1:] {
		alternative = clonePlace(alternative)
		alternative.ReferenceHolder = holder
		place.AlternativeOrigins = append(place.AlternativeOrigins, alternative)
	}
	return place, true
}

func mustBorrowRootName(expr ast.Expression) string {
	root, _ := borrowRootName(expr)
	return root
}

func (a *Analyzer) aggregateAccessPath(expr ast.Expression) (string, string, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, "", true
	case *ast.MemberExpression:
		root, path, ok := a.aggregateAccessPath(expr.Object)
		if !ok || expr.Property == nil {
			return "", "", false
		}
		return root, path + "." + expr.Property.Value, true
	case *ast.IndexExpression:
		root, path, ok := a.aggregateAccessPath(expr.Left)
		if !ok {
			return "", "", false
		}
		index := "*"
		if value, constant := a.integerConstantValue(expr.Index); constant {
			index = value.String()
		}
		return root, path + "[" + index + "]", true
	default:
		return "", "", false
	}
}

func containedPathMatches(query, candidate string) bool {
	if query == candidate {
		return true
	}
	if !strings.Contains(query, "[*]") && !strings.Contains(candidate, "[*]") {
		return false
	}
	return normalizeContainedIndexPath(query) == normalizeContainedIndexPath(candidate)
}

func normalizeContainedIndexPath(path string) string {
	var normalized strings.Builder
	for index := 0; index < len(path); index++ {
		if path[index] != '[' {
			normalized.WriteByte(path[index])
			continue
		}
		end := strings.IndexByte(path[index:], ']')
		if end < 0 {
			normalized.WriteString(path[index:])
			break
		}
		normalized.WriteString("[*]")
		index += end
	}
	return normalized.String()
}

func (a *Analyzer) updateContainedOriginsForAssignment(target ast.Expression, value ast.Expression) {
	if root, path, ok := a.aggregateAccessPath(target); ok && path != "" {
		a.storeContainedOrigins(root, path, value)
	}
}

// storeContainedOrigins records what the part of the aggregate root at path
// refers to once it holds value. A part at an unknown index joins what the
// other elements may refer to.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/memory/lifetime_analysis.md — § 14.
func (a *Analyzer) storeContainedOrigins(root, path string, value ast.Expression) {
	symbol, ok := a.symbols.lookup(root)
	building := root == "self" && a.currentFunctionMetadata.Initializer
	if !ok || !symbol.Local && !building || typeCarriesReferenceOrigin(symbol.Type) {
		return
	}
	container := cloneLocalReferenceOrigin(a.localRefContainers[root])
	if container.Contained == nil {
		container.Contained = map[string]localReferenceOrigin{}
	}
	direct, hasDirect := a.directReferenceOrigin(value)
	children := a.containedReferenceOrigins(value)
	if strings.Contains(path, "[*]") {
		alternatives := make([]localReferenceOrigin, 0, len(container.Contained)+1)
		for candidate, origin := range container.Contained {
			if containedPathMatches(path, candidate) {
				alternatives = append(alternatives, origin)
			}
		}
		if hasDirect {
			alternatives = append(alternatives, direct)
		}
		if len(alternatives) > 0 {
			container.Contained[path] = mergeLocalReferenceOrigins(alternatives, false)
		}
		for childPath, child := range children {
			// Another element may already keep something at this path.
			if earlier, kept := container.Contained[path+childPath]; kept {
				child = mergeLocalReferenceOrigins([]localReferenceOrigin{earlier, child}, false)
			}
			container.Contained[path+childPath] = cloneLocalReferenceOrigin(child)
		}
	} else {
		for candidate := range container.Contained {
			if candidate == path || strings.HasPrefix(candidate, path+".") || strings.HasPrefix(candidate, path+"[") {
				delete(container.Contained, candidate)
			}
		}
		if hasDirect {
			container.Contained[path] = direct
		} else if a.carriesNoReference(value) {
			container.Contained[path] = localReferenceOrigin{Empty: true}
		} else if stored := a.expressionTypes[value]; len(children) == 0 && typeContainsReference(stored, map[string]bool{}) {
			container.Contained[path] = localReferenceOrigin{Unknown: true, Ambiguous: true, Token: expressionToken(value)}
		}
		prefixContainedOrigins(path, children, container.Contained)
	}
	recomputeContainedOriginSummary(&container)
	if len(container.Contained) == 0 && !container.HasPlace && len(container.Places) == 0 {
		delete(a.localRefContainers, root)
		return
	}
	a.localRefContainers[root] = container
}

func localOriginWithPlaces(origin localReferenceOrigin, places []Place) localReferenceOrigin {
	origin.Place = Place{}
	origin.Places = nil
	origin.HasPlace = false
	origin.Ambiguous = false
	unique := uniquePlaces(places)
	if len(unique) > maxReferenceOriginAlternatives {
		origin.Unknown = true
		origin.Ambiguous = true
		return origin
	}
	if len(unique) == 1 {
		origin.Place = clonePlace(unique[0])
		origin.HasPlace = true
	} else if len(unique) > 1 {
		origin.Places = clonePlaces(unique)
		origin.Ambiguous = true
	}
	return origin
}

func localOriginPlaces(origin localReferenceOrigin) []Place {
	if origin.HasPlace {
		return []Place{clonePlace(origin.Place)}
	}
	return clonePlaces(origin.Places)
}

func uniquePlaces(places []Place) []Place {
	unique := make([]Place, 0, len(places))
	for _, place := range places {
		place.AlternativeOrigins = nil
		found := false
		for index, existing := range unique {
			if samePlaceIdentity(existing, place) {
				joinSymbolicPlaces(&unique[index], place)
				found = true
				break
			}
		}
		if !found {
			unique = append(unique, clonePlace(place))
		}
	}
	return unique
}

func (a *Analyzer) localReferenceOriginInExpression(expr ast.Expression) (string, lexer.Token, bool) {
	switch expr := expr.(type) {
	case *ast.TryExpression, *ast.MatchExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok && origin.Local {
			return origin.Name, origin.Token, true
		}
	case *ast.RefExpression:
		originName, originToken, originLocal, _, _ := a.referenceOriginForExpression(expr.Value)
		if originLocal {
			return originName, originToken, true
		}
	case *ast.SliceExpression:
		// Read the checked facts: origin queries must not repeat source/endpoint
		// effects (collections.md 7.10; MD-126 2(4)).
		valueType, known := a.expressionTypes[expr]
		if !known {
			valueType, _ = a.inferSliceExpression(expr)
		}
		if typeCarriesReferenceOrigin(valueType) && valueType.ReferenceOriginLocal {
			return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
		}
	case *ast.Identifier:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			// A property of the enclosing receiver, read without `self.`.
			return origin.Name, origin.Token, origin.Local
		}
		if origin, ok := a.localRefContainers[expr.Value]; ok {
			if origin.Local {
				return origin.Name, origin.Token, true
			}
		}
		symbol, ok := a.symbols.lookup(expr.Value)
		if ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginLocal {
			return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, true
		}
	case *ast.CallExpression, *ast.NewExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok && origin.Local {
			return origin.Name, origin.Token, true
		}
	case *ast.MemberExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			return origin.Name, origin.Token, origin.Local
		}
		if origin, ok := a.containedOriginForAccess(expr); ok {
			if origin.Local {
				return origin.Name, origin.Token, true
			}
			return "", lexer.Token{}, false
		}
		valueType, ok := a.inferMemberExpression(expr)
		if ok && typeCarriesReferenceOrigin(valueType) && valueType.ReferenceOriginLocal {
			return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
		}
	case *ast.IndexExpression:
		if origin, ok := a.containedOriginForAccess(expr); ok {
			if origin.Local {
				return origin.Name, origin.Token, true
			}
			return "", lexer.Token{}, false
		}
		valueType, _ := a.inferIndexExpression(expr)
		if typeCarriesReferenceOrigin(valueType) && valueType.ReferenceOriginLocal {
			return valueType.ReferenceOriginName, valueType.ReferenceOriginToken, true
		}
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field == nil || field.Value == nil {
				continue
			}
			if name, token, ok := a.localReferenceOriginInExpression(field.Value); ok {
				return name, token, true
			}
		}
	case *ast.ArrayLiteral:
		for _, element := range expr.Elements {
			if name, token, ok := a.localReferenceOriginInExpression(element); ok {
				return name, token, true
			}
		}
	case *ast.OkExpression:
		if expr.Value != nil {
			return a.localReferenceOriginInExpression(expr.Value)
		}
	case *ast.ErrExpression:
		if expr.Value != nil {
			return a.localReferenceOriginInExpression(expr.Value)
		}
	case *ast.BitExtractionExpression:
		return a.localReferenceOriginInExpression(expr.Value)
	case *ast.ConversionExpression:
		return a.localReferenceOriginInExpression(expr.Value)
	case *ast.PrefixExpression:
		if expr.Operator == "*" {
			// MD-063: `*r` reads the referent value, not the reference.
			return "", lexer.Token{}, false
		}
		return a.localReferenceOriginInExpression(expr.Right)
	case *ast.InfixExpression:
		if a.membershipDropsReferenceOrigins(expr) {
			return "", lexer.Token{}, false
		}
		if name, token, ok := a.localReferenceOriginInExpression(expr.Left); ok {
			return name, token, true
		}
		return a.localReferenceOriginInExpression(expr.Right)
	case *ast.LambdaExpression:
		for _, capture := range expr.Captures {
			if capture.Name == nil {
				continue
			}
			symbol, ok := a.symbols.lookup(capture.Name.Value)
			if ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginLocal {
				return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, true
			}
			if origin, ok := a.localRefContainers[capture.Name.Value]; ok {
				if origin.Local {
					return origin.Name, origin.Token, true
				}
			}
		}
		// A `ref`/`ref mut` capture makes the closure value a reference
		// holder of local storage (lambda-functions.md §§ 20, 23-24).
		if captures := a.lambdaBorrowCaptures[expr]; len(captures) != 0 {
			return captures[0].Name, captures[0].Token, true
		}
	}
	return "", lexer.Token{}, false
}

// analyzeReturnTryResultForwarding validates the success half of direct
// `return try expression` after ordinary bodyless-try analysis has validated
// its failure channel. The resolved fact is consumed verbatim by Semantic IR.
//
// Rules:
//   - rules/errors/errorhandling.md — §26 "return try expression"
//   - rules/errors/errorhandling.md — §37.8 "return try"
func (a *Analyzer) analyzeReturnTryResultForwarding(functionName string, returnType Type, expr *ast.TryExpression) {
	successType, _ := a.inferExpression(expr)
	if successType.Kind == InvalidType {
		return
	}

	resolved, ok := a.resolvedTries[expr]
	if !ok {
		return
	}
	if resolved.Kind != ResolvedTryResultPropagation {
		a.addErrorAtToken(expr.Token, "function %s returning %s must return Ok(...) or Err(...)", functionName, typeDisplayName(returnType))
		return
	}
	if !a.canInitialize(returnType.TypeArgs[1], resolved.ErrorType, expr.Expression) {
		// inferTryExpression has already emitted the focused incompatible-
		// propagation diagnostic. Do not bless an invalid try with a forwarding
		// fact that lowering could consume.
		return
	}

	expected := returnType.TypeArgs[0]
	if !a.canInitialize(expected, successType, expr) {
		a.addErrorAtToken(expr.Token, "function %s uses return try with success type %s, but %s requires Ok(%s)", functionName, typeDisplayName(successType), typeDisplayName(returnType), typeDisplayName(expected))
		return
	}

	resolved.Kind = ResolvedTryResultReturnForwarding
	a.resolvedTries[expr] = resolved
	a.recordFunctionReturnOrigin(expected, expr, "")
	a.markResourceTransfer(expr.Expression)
	a.markMoveSource(expr.Expression)
}

// cloneSymbol detaches analysis-owned callable target storage whenever symbol
// state crosses a scope or public snapshot boundary, including exact immutable
// string rune-count evidence (rules/collections/collections.md §7.10).
//
// Rules:
//   - rules/compiler/compiler_analysis.md — immutable analysis results
//   - rules/analysis/closure_analysis.md — "Callable target sets"
func cloneSymbol(symbol Symbol) Symbol {
	symbol.callableTargets = cloneCallableTargetSet(symbol.callableTargets)
	symbol.stringRuneLength = clonePlaceConstantIndex(symbol.stringRuneLength)
	if symbol.HasCallableIdentity {
		symbol.CallableIdentity = cloneResolvedCallableIdentity(symbol.CallableIdentity)
	}
	return symbol
}

func copyConstInts(in map[string]*big.Int) map[string]*big.Int {
	out := make(map[string]*big.Int, len(in))
	for name, value := range in {
		out[name] = new(big.Int).Set(value)
	}
	return out
}

func copyAssigned(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for name, assigned := range in {
		out[name] = assigned
	}
	return out
}

func copyBorrows(in map[string][]borrowRecord) map[string][]borrowRecord {
	out := make(map[string][]borrowRecord, len(in))
	for name, records := range in {
		copied := make([]borrowRecord, len(records))
		for index, record := range records {
			record.Place = clonePlace(record.Place)
			copied[index] = record
		}
		out[name] = copied
	}
	return out
}

func clearLoopBindingReferenceState(borrows map[string][]borrowRecord, origins map[string]localReferenceOrigin, name string) {
	delete(borrows, name)
	for root, records := range borrows {
		kept := records[:0]
		for _, record := range records {
			if record.Holder != name {
				kept = append(kept, record)
			}
		}
		if len(kept) == 0 {
			delete(borrows, root)
		} else {
			borrows[root] = kept
		}
	}
	delete(origins, name)
}

func (a *Analyzer) clearScopedBindingFromLoopEdges(name string) {
	for _, frame := range a.loopBreakFrames {
		for _, edge := range frame.edges() {
			edge.clearBinding(name, false)
		}
	}
}

func copyLocalRefContainers(in map[string]localReferenceOrigin) map[string]localReferenceOrigin {
	out := make(map[string]localReferenceOrigin, len(in))
	for name, origin := range in {
		out[name] = cloneLocalReferenceOrigin(origin)
	}
	return out
}

// clonePlace returns independent Place projection and origin facts, including
// defensive copies of arbitrary-precision constant indexes.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
func clonePlace(place Place) Place {
	place.Projections = clonePlaceProjections(place.Projections)
	place.AlternativeOrigins = clonePlaces(place.AlternativeOrigins)
	return place
}

// clonePlaces defensively copies a finite Place-origin set and its exact index
// values without retaining mutable big.Int aliases.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
func clonePlaces(places []Place) []Place {
	cloned := make([]Place, len(places))
	for index, place := range places {
		place.Projections = clonePlaceProjections(place.Projections)
		place.AlternativeOrigins = nil
		cloned[index] = place
	}
	return cloned
}

func (a *Analyzer) endBorrowsHeldBy(holder string) {
	a.recordReferenceLifetimeEnd(holder, a.currentStatementToken)
	a.dropBorrowsHeldBy(holder)
}

// dropBorrowsHeldBy removes the borrow records a holder grants, after its end
// has been recorded.
func (a *Analyzer) dropBorrowsHeldBy(holder string) {
	for root, records := range a.borrows {
		out := records[:0]
		for _, record := range records {
			if record.Holder != holder {
				out = append(out, record)
			}
		}
		if len(out) == 0 {
			delete(a.borrows, root)
			continue
		}
		a.borrows[root] = out
	}
}

func (a *Analyzer) pushLoopBreakFrame() int {
	a.loopBreakFrames = append(a.loopBreakFrames, loopBreakFrame{})
	return len(a.loopBreakFrames) - 1
}

func (a *Analyzer) popLoopBreakFrame(frame int) loopBreakFrame {
	if frame < 0 || frame >= len(a.loopBreakFrames) {
		return loopBreakFrame{}
	}
	breaks := a.loopBreakFrames[frame]
	a.loopBreakFrames = a.loopBreakFrames[:frame]
	return breaks
}

// recordLoopBreak snapshots all represented flow domains, including Arena epochs,
// at a break of the nearest active loop for that loop's exit merge.
// Rules: rules/control-flow/flowcontrol_while.md — §§28–29;
// rules/control-flow/flowcontrol_for.md — §§30–31, 42;
// rules/corrections/applied/correction25-20260823.md — Part I, corrections 1–5.
func (a *Analyzer) recordLoopBreak() {
	if len(a.loopBreakFrames) == 0 {
		return
	}
	top := len(a.loopBreakFrames) - 1
	a.loopBreakFrames[top].breaks = append(a.loopBreakFrames[top].breaks, a.captureLoopEdgeState())
}

// recordLoopContinue snapshots all represented flow domains, including Arena
// epochs, at a continue edge of the nearest loop for next-iteration checking.
// Rules: rules/control-flow/flowcontrol_while.md — §§28–29;
// rules/control-flow/flowcontrol_for.md — §§30–31, 42;
// rules/corrections/applied/correction25-20260823.md — Part I, corrections 1–5.
func (a *Analyzer) recordLoopContinue() {
	if len(a.loopBreakFrames) == 0 {
		return
	}
	top := len(a.loopBreakFrames) - 1
	// rules/control-flow/flowcontrol_while.md and flowcontrol_for.md;
	// correction25.md: every continue edge carries the complete state,
	// including the Arena epoch.
	a.loopBreakFrames[top].continues = append(a.loopBreakFrames[top].continues, a.captureLoopEdgeState())
}

func loopBackedgeBorrowState(entry map[string][]borrowRecord, loop map[string][]borrowRecord, frame loopBreakFrame, bodyFallsThrough bool) map[string][]borrowRecord {
	states := []map[string][]borrowRecord{entry}
	if bodyFallsThrough {
		states = append(states, loop)
	}
	for _, edge := range frame.continues {
		states = append(states, edge.borrows)
	}
	merged := mergeBorrowStates(states...)
	for root, records := range merged {
		entryRecords := entry[root]
		for index := range records {
			records[index].LoopCarried = !containsBorrowRecord(entryRecords, records[index])
		}
		merged[root] = records
	}
	return merged
}

func mergeLoopBorrowState(entry map[string][]borrowRecord, loop map[string][]borrowRecord, frame loopBreakFrame) map[string][]borrowRecord {
	states := []map[string][]borrowRecord{entry, loop}
	for _, edge := range frame.edges() {
		states = append(states, edge.borrows)
	}
	merged := mergeBorrowStates(states...)
	for root, records := range merged {
		for index := range records {
			records[index].LoopCarried = false
		}
		merged[root] = records
	}
	return merged
}

func mergeBorrowStates(states ...map[string][]borrowRecord) map[string][]borrowRecord {
	merged := map[string][]borrowRecord{}
	for _, state := range states {
		for root, records := range state {
			for _, record := range records {
				if joinBorrowRecord(merged[root], record) {
					continue
				}
				record.Place = clonePlace(record.Place)
				merged[root] = append(merged[root], record)
			}
		}
	}
	return merged
}

func loopBackedgeReferenceState(entry map[string]localReferenceOrigin, loop map[string]localReferenceOrigin, frame loopBreakFrame, bodyFallsThrough bool) map[string]localReferenceOrigin {
	states := []map[string]localReferenceOrigin{entry}
	if bodyFallsThrough {
		states = append(states, loop)
	}
	for _, edge := range frame.continues {
		states = append(states, edge.localRefContainers)
	}
	return mergeReferenceOriginStates(states...)
}

func mergeReferenceOriginStates(states ...map[string]localReferenceOrigin) map[string]localReferenceOrigin {
	merged := map[string]localReferenceOrigin{}
	names := map[string]bool{}
	for _, state := range states {
		for name := range state {
			names[name] = true
		}
	}
	for name := range names {
		origins := make([]localReferenceOrigin, 0, len(states))
		missing := false
		for _, state := range states {
			origin, ok := state[name]
			if !ok {
				missing = true
				continue
			}
			origins = append(origins, origin)
		}
		if len(origins) > 0 {
			merged[name] = mergeLocalReferenceOrigins(origins, missing)
		}
	}
	return merged
}

func mergeLocalReferenceOrigins(origins []localReferenceOrigin, missing bool) localReferenceOrigin {
	if len(origins) == 0 {
		return localReferenceOrigin{Unknown: missing, Ambiguous: missing}
	}
	joined := cloneLocalReferenceOrigin(origins[0])
	places := localOriginPlaces(joined)
	containedPaths := map[string]bool{}
	for path := range joined.Contained {
		containedPaths[path] = true
	}
	for _, origin := range origins[1:] {
		places = append(places, localOriginPlaces(origin)...)
		joined.Local = joined.Local || origin.Local
		joined.MatchScoped = joined.MatchScoped || origin.MatchScoped
		joined.Mutable = joined.Mutable || origin.Mutable
		joined.Unknown = joined.Unknown || origin.Unknown
		joined.Empty = joined.Empty && origin.Empty
		joined.ArenaMixed = joined.ArenaMixed || origin.ArenaMixed || (len(joined.Arena) == 0) != (len(origin.Arena) == 0)
		for _, dependency := range origin.Arena {
			if !slices.Contains(joined.Arena, dependency) {
				joined.Arena = append(joined.Arena, dependency)
			}
		}
		if joined.Name != origin.Name {
			joined.Name = ""
		}
		for path := range origin.Contained {
			containedPaths[path] = true
		}
	}
	if joined.Local {
		for _, origin := range origins {
			if origin.Local {
				joined.Name, joined.Token = origin.Name, origin.Token
				break
			}
		}
	} else if joined.MatchScoped {
		for _, origin := range origins {
			if origin.MatchScoped {
				joined.Name, joined.Token = origin.Name, origin.Token
				break
			}
		}
	}
	joined = localOriginWithPlaces(joined, places)
	joined.Unknown = joined.Unknown || missing
	joined.Ambiguous = joined.Ambiguous || joined.Unknown
	if len(containedPaths) > 0 {
		joined.Contained = make(map[string]localReferenceOrigin, len(containedPaths))
		for path := range containedPaths {
			children := make([]localReferenceOrigin, 0, len(origins))
			childMissing := missing
			for _, origin := range origins {
				child, ok := origin.Contained[path]
				if !ok {
					// An environment lists every borrow it holds.
					childMissing = childMissing || !emptyAbove(origin, path) && environmentPrefix(path) == path
					continue
				}
				children = append(children, child)
			}
			if !missing && !slices.ContainsFunc(children, func(child localReferenceOrigin) bool { return !child.Empty }) {
				// What the other paths hold here has facts of its own below it.
				childMissing = false
			}
			joined.Contained[path] = mergeLocalReferenceOrigins(children, childMissing)
		}
	}
	return joined
}

func sameReferenceOrigin(left, right localReferenceOrigin) bool {
	if left.Name != right.Name || left.Local != right.Local || left.MatchScoped != right.MatchScoped || left.Mutable != right.Mutable || left.Unknown != right.Unknown || left.Empty != right.Empty {
		return false
	}
	if len(left.Arena) != len(right.Arena) || left.ArenaMixed != right.ArenaMixed {
		return false
	}
	for _, dependency := range left.Arena {
		if !slices.Contains(right.Arena, dependency) {
			return false
		}
	}
	leftPlaces := uniquePlaces(localOriginPlaces(left))
	rightPlaces := uniquePlaces(localOriginPlaces(right))
	if len(leftPlaces) != len(rightPlaces) {
		return false
	}
	for _, leftPlace := range leftPlaces {
		found := false
		for _, rightPlace := range rightPlaces {
			if samePlaceIdentity(leftPlace, rightPlace) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(left.Contained) != len(right.Contained) {
		return false
	}
	for path, leftChild := range left.Contained {
		rightChild, ok := right.Contained[path]
		if !ok || !sameReferenceOrigin(leftChild, rightChild) {
			return false
		}
	}
	return true
}

// checkLoopBackedgeFixedPoint rechecks the next condition/body using reachable
// header ownership, borrow, origin and Arena-epoch facts. An epoch-only change
// is sufficient to trigger replay; speculative dependency facts are not published.
// Rules: rules/control-flow/flowcontrol_while.md — §§28–29;
// rules/control-flow/flowcontrol_for.md — §§30–31, 42;
// rules/corrections/applied/correction25-20260823.md — Part I, corrections 1–5.
func (a *Analyzer) checkLoopBackedgeFixedPoint(
	condition ast.Expression,
	body *ast.BlockStatement,
	entry loopIterationAnalysisState,
	headerReasons placeAvailabilityStates,
	headerClosedResources resourceLifecycleStates,
	header loopHeader,
) (loopEdgeState, loopBreakFrame, bool) {
	previousDependencyProbe := a.iterationDependencyProbe
	a.iterationDependencyProbe = true
	defer func() { a.iterationDependencyProbe = previousDependencyProbe }()
	backedgePlaces := map[string]bool{}
	for place := range headerReasons {
		if _, existedAtEntry := entry.availabilityStates[place]; !existedAtEntry {
			backedgePlaces[place] = true
		}
	}
	if len(backedgePlaces) == 0 && resourceLifecycleStatesEqual(entry.closedResources, headerClosedResources) && borrowStatesEqual(entry.borrows, header.borrows) && referenceOriginStatesEqual(entry.localRefContainers, header.containers) && arenaGenerationStatesEqual(entry.arenaGenerations, header.generations) && len(header.origins) == 0 {
		return loopEdgeState{}, loopBreakFrame{}, false
	}

	previousSymbols := a.symbols
	previousCompletionSymbols := a.completionSymbols
	a.beginDefinitionJournal()
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	previousScopeDepth := a.scopeDepth
	previousLoopBackedgePlaces := a.loopBackedgePlaces
	previousCallGraph := a.callGraph
	previousCallGraphPathReachable := a.callGraphPathReachable
	previousWarningCount := len(a.warnings)

	a.symbols = entry.symbols.child()
	for name, origin := range header.origins {
		if symbol, ok := a.symbols.lookup(name); ok {
			symbol.Type = referenceTypeWithOrigin(symbol.Type, origin)
			a.symbols.set(name, symbol)
		}
	}
	a.completionSymbols = entry.completionSymbols.child()
	a.constInts = copyConstInts(entry.constInts)
	a.assigned = copyAssigned(entry.assigned)
	a.availabilityStates = copyAvailabilityStates(headerReasons)
	a.closedResources = copyResourceLifecycleStates(headerClosedResources)
	a.borrows = copyBorrows(header.borrows)
	a.localRefContainers = copyLocalRefContainers(header.containers)
	a.forgetIterationBounds(a.borrows, a.localRefContainers)
	a.arenaGenerations = copyArenaGenerations(header.generations)
	a.scopeDepth = entry.scopeDepth
	a.loopBackedgePlaces = backedgePlaces
	a.callGraph = previousCallGraph.clone()
	a.callGraphPathReachable = previousCallGraphPathReachable
	frame := a.pushLoopBreakFrame()

	conditionErrorCount := len(a.errors)
	if condition != nil {
		a.inferExpression(condition)
	}
	if len(a.errors) == conditionErrorCount {
		a.refineConditionAvailability(condition, true)
		a.analyzeBlockStatements(body)
	}
	end := a.captureLoopEdgeState()
	edges := a.popLoopBreakFrame(frame)

	a.symbols = previousSymbols
	a.completionSymbols = previousCompletionSymbols
	a.endDefinitionJournal()
	a.constInts = previousConstInts
	a.assigned = previousAssigned
	a.availabilityStates = previousMoveReasons
	a.closedResources = previousClosedResources
	a.borrows = previousBorrows
	a.localRefContainers = previousLocalRefContainers
	a.arenaGenerations = previousArenaGenerations
	a.scopeDepth = previousScopeDepth
	a.loopBackedgePlaces = previousLoopBackedgePlaces
	a.callGraph = previousCallGraph
	a.callGraphPathReachable = previousCallGraphPathReachable
	a.warnings = a.warnings[:previousWarningCount]
	return end, edges, true
}

func borrowStatesEqual(left, right map[string][]borrowRecord) bool {
	if len(left) != len(right) {
		return false
	}
	for root, leftRecords := range left {
		rightRecords, ok := right[root]
		if !ok || len(leftRecords) != len(rightRecords) {
			return false
		}
		for _, record := range leftRecords {
			if !containsBorrowRecord(rightRecords, record) {
				return false
			}
		}
	}
	return true
}

func referenceOriginStatesEqual(left, right map[string]localReferenceOrigin) bool {
	if len(left) != len(right) {
		return false
	}
	for name, leftOrigin := range left {
		rightOrigin, ok := right[name]
		if !ok || leftOrigin.Ambiguous != rightOrigin.Ambiguous || !sameReferenceOrigin(leftOrigin, rightOrigin) {
			return false
		}
	}
	return true
}

func (a *Analyzer) analyzeTypeDeclaration(stmt *ast.TypeDeclStatement) {
	if stmt == nil || stmt.Name == nil || a.invalidTypeDeclaration(stmt.Name.Token) {
		return
	}
	if stmt.RegisterType != nil {
		switch a.registerResolutionState[stmt.Name.Value] {
		case 1:
			a.addErrorAtToken(stmt.Name.Token, "register %s has a recursive or infinitely sized nested layout", stmt.Name.Value)
			return
		case 2:
			return
		}
		a.registerResolutionState[stmt.Name.Value] = 1
		defer func() { a.registerResolutionState[stmt.Name.Value] = 2 }()
	}
	if len(stmt.GenericParameters) > 0 {
		a.validateGenericParameterConstraints(stmt.GenericParameters)
		a.withGenericTypeParameters(stmt.GenericParameters, func() {
			a.analyzeTypeDeclarationBody(stmt)
		})
		return
	}
	a.analyzeTypeDeclarationBody(stmt)
}

type interfaceInheritanceEdge struct {
	Target string
	Token  lexer.Token
}

func (a *Analyzer) validateInterfaceInheritanceCycles(program *ast.Program) {
	if program == nil {
		return
	}

	edges := map[string][]interfaceInheritanceEdge{}
	order := []string{}
	for _, statement := range program.Statements {
		declaration, ok := statement.(*ast.InterfaceDeclaration)
		if !ok || declaration == nil || declaration.Name == nil {
			continue
		}
		name := declaration.Name.Value
		order = append(order, name)
		for _, parent := range declaration.Implements {
			if parent == nil {
				continue
			}
			parentType, exists := a.types[parent.Name]
			if !exists || parentType.Kind != InterfaceType {
				continue
			}
			edges[name] = append(edges[name], interfaceInheritanceEdge{Target: parentType.Name, Token: parent.Token})
		}
	}

	const (
		interfaceUnvisited uint8 = iota
		interfaceVisiting
		interfaceVisited
	)
	state := map[string]uint8{}
	stack := []string{}
	stackIndex := map[string]int{}

	var visit func(string) bool
	visit = func(name string) bool {
		state[name] = interfaceVisiting
		stackIndex[name] = len(stack)
		stack = append(stack, name)
		reachesCycle := false

		for _, edge := range edges[name] {
			switch state[edge.Target] {
			case interfaceUnvisited:
				if visit(edge.Target) {
					reachesCycle = true
				}
			case interfaceVisiting:
				start := stackIndex[edge.Target]
				cycle := append([]string(nil), stack[start:]...)
				cycle = append(cycle, edge.Target)
				for _, member := range cycle[:len(cycle)-1] {
					a.invalidInterfaceInheritance[member] = true
				}
				a.addErrorAtTokenWithMetadata(
					edge.Token,
					diagnostics.InterfaceInheritanceCycle,
					"remove one implements relationship from the cycle",
					"interface inheritance cycle: %s",
					strings.Join(cycle, " -> "),
				)
				reachesCycle = true
			case interfaceVisited:
				if a.invalidInterfaceInheritance[edge.Target] {
					reachesCycle = true
				}
			}
		}

		stack = stack[:len(stack)-1]
		delete(stackIndex, name)
		state[name] = interfaceVisited
		if reachesCycle {
			a.invalidInterfaceInheritance[name] = true
		}
		return reachesCycle
	}

	for _, name := range order {
		if state[name] == interfaceUnvisited {
			visit(name)
		}
	}
}

func (a *Analyzer) analyzeInterfaceDeclaration(stmt *ast.InterfaceDeclaration) {
	if stmt == nil || stmt.Name == nil || a.invalidTypeDeclaration(stmt.Name.Token) {
		return
	}

	if len(stmt.GenericParameters) > 0 {
		a.validateGenericParameterConstraints(stmt.GenericParameters)
		a.withGenericTypeParameters(stmt.GenericParameters, func() {
			a.analyzeInterfaceDeclarationBody(stmt)
		})
		return
	}
	a.analyzeInterfaceDeclarationBody(stmt)
}

func (a *Analyzer) analyzeInterfaceDeclarationBody(stmt *ast.InterfaceDeclaration) {
	// rules/declarations/interfaces.md §3.4: `Self` in a requirement names
	// the conforming type; it is substituted during conformance.
	restoreSelf := a.bindInterfaceSelfType()
	defer restoreSelf()
	iface := Type{
		Name:               stmt.Name.Value,
		Module:             a.currentModule,
		Kind:               InterfaceType,
		Named:              true,
		Declared:           true,
		Underlying:         "interface",
		GenericParameters:  genericParameterNameValues(stmt.GenericParameters),
		GenericConstraints: a.resolvedGenericParameterConstraints(stmt.GenericParameters),
	}

	iface.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Name.Value)

	methodGroups := map[string][]Function{}
	// MD-001: methods, properties, and events of one interface share one
	// requirement namespace for confusable detection.
	seenMethods := map[string]lexer.Token{}
	for _, method := range stmt.Methods {
		if method == nil || method.Name == nil {
			continue
		}
		if !a.validateInterfaceReceiverContract(method) {
			continue
		}
		// rules/declarations/interfaces.md section 9 and
		// rules/declarations/generics.md section 10 keep an interface's
		// dispatch surface finite: requirements may use the interface's generic
		// parameters, but may not introduce method-level parameters of their own.
		if len(method.GenericParameters) > 0 {
			a.validateGenericTypeParameterNames(method.GenericParameters)
			token := method.Name.Token
			if parameter := method.GenericParameters[0]; parameter != nil && parameter.Name != nil {
				token = parameter.Name.Token
			}
			a.addErrorAtToken(token, "interface method %s cannot declare method-level generic parameters; use interface generic parameters instead", method.Name.Value)
			continue
		}
		requirement := a.interfaceMethodRequirement(stmt.Name.Value, method)
		conflict := false
		for _, previous := range methodGroups[requirement.Name] {
			if !sameInterfaceOverloadIdentity(previous, requirement) {
				continue
			}
			if sameInterfaceRequirementSignature(previous, requirement) && sameConcreteType(previous.ReturnType, requirement.ReturnType) {
				a.addErrorAtTokenWithMetadataAndPrevious(method.Name.Token, previous.Token, diagnostics.DuplicateDeclaration,
					"Remove the repeated requirement or give it a distinct signature.",
					"duplicate interface method requirement %q in %s", method.Name.Value, stmt.Name.Value)
			} else {
				a.addErrorAtTokenWithMetadataAndPrevious(method.Name.Token, previous.Token, diagnostics.InterfaceMemberIncompatible,
					"Use one requirement with an identical callable contract, or distinct parameter types for ordinary overloads; effect guarantees do not distinguish overloads.",
					"interface method requirement %s has incompatible callable contract in %s", method.Name.Value, stmt.Name.Value)
			}
			conflict = true
			break
		}
		if conflict {
			continue
		}
		if len(methodGroups[requirement.Name]) == 0 {
			a.checkConfusableInDomains(method.Name.Value, method.Name.Token, seenMethods)
			seenMethods[method.Name.Value] = method.Name.Token
		}
		methodGroups[requirement.Name] = append(methodGroups[requirement.Name], requirement)
		iface.InterfaceMethods = append(iface.InterfaceMethods, requirement)
		a.noteInterfaceRequirementOwner(requirement.Token, stmt.Name.Value)
	}

	seenProperties := map[string]lexer.Token{}
	for _, property := range stmt.Properties {
		if property == nil || property.Name == nil {
			continue
		}
		if previous, exists := seenProperties[property.Name.Value]; exists {
			_ = previous
			a.addErrorAtToken(property.Name.Token, "duplicate interface property %q in %s", property.Name.Value, stmt.Name.Value)
			continue
		}
		a.checkConfusableInDomains(property.Name.Value, property.Name.Token, seenMethods, seenProperties)
		seenProperties[property.Name.Value] = property.Name.Token
		propertyType, ok := a.resolveType(property.Type)
		if !ok {
			continue
		}
		if propertyType.Kind == VoidType {
			a.addErrorAtToken(property.Type.Token, "interface property %s.%s cannot have type void", stmt.Name.Value, property.Name.Value)
			continue
		}
		iface.InterfaceProperties = append(iface.InterfaceProperties, InterfaceProperty{
			Name:           property.Name.Value,
			Type:           propertyType,
			Token:          property.Name.Token,
			Static:         property.Static,
			RequiresGet:    property.RequiresGet,
			RequiresSet:    property.RequiresSet,
			SetterFallible: property.SetterFallible,
		})
		a.recordInterfaceSetterContract(stmt.Name.Value, property)
		a.noteInterfaceRequirementOwner(property.Name.Token, stmt.Name.Value)
	}
	seenEvents := map[string]lexer.Token{}
	for _, event := range stmt.Events {
		if event == nil || event.Name == nil {
			continue
		}
		if previous, exists := seenEvents[event.Name.Value]; exists {
			_ = previous
			a.addErrorAtToken(event.Name.Token, "duplicate interface event %q in %s", event.Name.Value, stmt.Name.Value)
			continue
		}
		a.checkConfusableInDomains(event.Name.Value, event.Name.Token, seenMethods, seenProperties, seenEvents)
		seenEvents[event.Name.Value] = event.Name.Token
		payload, ok := a.resolveType(event.Payload)
		if !ok {
			continue
		}
		iface.InterfaceEvents = append(iface.InterfaceEvents, InterfaceEvent{
			Name:    event.Name.Value,
			Payload: payload,
			Token:   event.Name.Token,
		})
		a.noteInterfaceRequirementOwner(event.Name.Token, stmt.Name.Value)
	}

	a.mergeInheritedInterfaceRequirements(&iface, stmt.Name.Token)
	a.types[stmt.Name.Value] = iface
	for _, method := range iface.InterfaceMethods {
		name := iface.Name + "." + method.Name
		a.functions[name] = append(a.functions[name], method)
	}
}

// mergeInheritedInterfaceRequirements composes inherited requirements from the
// already resolved parent identity. For Parent[int], this must use the concrete
// specialization rather than looking the unspecialized Parent template up by
// name and thereby restoring its generic parameter types. A conflict belongs to
// the inheriting declaration, since each inherited one is valid by itself.
//
// Rules:
//   - rules/declarations/generics.md — § 22 "Generic interfaces"
//   - rules/declarations/interfaces.md — § 5 "Interface inheritance"
//   - rules/declarations/interfaces.md — § 6 "Conformance requirements"
func (a *Analyzer) mergeInheritedInterfaceRequirements(iface *Type, declaration lexer.Token) {
	if iface == nil {
		return
	}

	methods := map[string][]Function{}
	for _, method := range iface.InterfaceMethods {
		methods[method.Name] = append(methods[method.Name], method)
	}
	properties := map[string]InterfaceProperty{}
	for _, property := range iface.InterfaceProperties {
		properties[property.Name] = property
	}
	events := map[string]InterfaceEvent{}
	for _, event := range iface.InterfaceEvents {
		events[event.Name] = event
	}

	for _, parent := range iface.Implements {
		parentType := parent
		if parentType.Kind != InterfaceType {
			continue
		}
		for _, method := range parentType.InterfaceMethods {
			matched := false
			for _, existing := range methods[method.Name] {
				if !sameInterfaceOverloadIdentity(existing, method) {
					continue
				}
				matched = true
				if !sameInterfaceRequirementSignature(existing, method) || !sameConcreteType(existing.ReturnType, method.ReturnType) {
					a.addErrorAtTokenWithMetadataAndPrevious(declaration, method.Token, diagnostics.InterfaceMemberIncompatible,
						"Inherited requirements with the same overload signature must have identical callable contracts, including declared effect guarantees and execution requirements; change the declarations or remove the conflicting inheritance.",
						"inherited interface method %s conflicts in %s", method.Name, iface.Name)
				}
				break
			}
			if matched {
				continue
			}
			methods[method.Name] = append(methods[method.Name], method)
			iface.InterfaceMethods = append(iface.InterfaceMethods, method)
		}
		for _, property := range parentType.InterfaceProperties {
			if existing, exists := properties[property.Name]; exists {
				if existing.Static != property.Static ||
					!sameConcreteType(existing.Type, property.Type) ||
					(property.RequiresGet && !existing.RequiresGet) ||
					(property.RequiresSet && !existing.RequiresSet) ||
					(property.RequiresSet && existing.SetterFallible != property.SetterFallible) {
					a.addErrorAtToken(declaration, "inherited interface property %s conflicts in %s", property.Name, iface.Name)
				}
				continue
			}
			properties[property.Name] = property
			iface.InterfaceProperties = append(iface.InterfaceProperties, property)
		}
		for _, event := range parentType.InterfaceEvents {
			if existing, exists := events[event.Name]; exists {
				if !sameConcreteType(existing.Payload, event.Payload) {
					a.addErrorAtToken(declaration, "inherited interface event %s conflicts in %s", event.Name, iface.Name)
				}
				continue
			}
			events[event.Name] = event
			iface.InterfaceEvents = append(iface.InterfaceEvents, event)
		}
	}
}

func (a *Analyzer) analyzeUnitDeclaration(stmt *ast.UnitDeclStatement) {
	if stmt.Name == nil || stmt.BaseType == nil || a.invalidTypeDeclaration(stmt.Name.Token) {
		return
	}

	baseType, ok := a.resolveType(stmt.BaseType)
	if !ok {
		return
	}
	if !isPlainUnitNumericCarrier(baseType, stmt.BaseType) {
		a.addErrorAtToken(stmt.BaseType.Token, "unit %s default representation must be a plain compiler-known numeric scalar, got %s", stmt.Name.Value, typeReferenceDisplayName(stmt.BaseType))
		return
	}

	unitName := stmt.Name.Value
	unit := a.units[unitName]
	if unit.Name == "" {
		dimension, established := defaultUnitDimension(a.currentModule, unitName, OtherUnit)
		unit = UnitDefinition{Name: unitName, Module: a.currentModule, Category: OtherUnit, Dimension: dimension, DimensionEstablished: established, DefaultNumeric: "decimal", Status: StatusActive, Transform: LinearUnitTransform, ScaleValue: big.NewRat(1, 1), Token: stmt.Name.Token}
	}
	if stmt.Category != "" {
		unit.Category = UnitCategory(stmt.Category)
	}
	unit.DefaultNumeric = baseType.Name
	if unit.Status == "" {
		unit.Status = StatusActive
	}
	a.units[unitName] = unit

	typ := baseType
	typ.Name = unitName
	typ.Module = a.currentModule
	typ.Named = true
	typ.Declared = true
	typ.Underlying = baseType.Name
	typ.Unit = unitName
	typ.Dimension = unit.Dimension
	if semantics, dimension, err := resolveNamedUnitSemantics(unitName, a.units); err == nil {
		typ.UnitSemantics = semantics
		typ.Dimension = dimension
	}
	a.storeUnitTypeEntry(unitName, typ)
}

// unitTypeEntry returns the unit's own type entry, also when an ordinary
// type of another module holds the spelling in the type table.
func (a *Analyzer) unitTypeEntry(name string) Type {
	if shadowed, ok := a.shadowedUnitTypes[name]; ok {
		return shadowed
	}
	return a.types[name]
}

// storeUnitTypeEntry updates the unit's own type entry without overwriting a
// same-spelled ordinary type of another module.
func (a *Analyzer) storeUnitTypeEntry(name string, typ Type) {
	if _, ok := a.shadowedUnitTypes[name]; ok {
		a.shadowedUnitTypes[name] = typ
		return
	}
	a.types[name] = typ
}

func isPlainUnitNumericCarrier(typ Type, ref *ast.TypeReference) bool {
	if ref == nil || ref.Unit != "" || ref.UnitOnly || len(ref.TypeArgs) != 0 || len(ref.ConstArgs) != 0 || ref.ElementType != nil {
		return false
	}
	return isNumericType(typ) && typ.Intrinsic && !typ.Named && !typ.Declared
}

func (a *Analyzer) analyzeTypeDeclarationBody(stmt *ast.TypeDeclStatement) {
	if (stmt.Name.Value == "PanicID" || stmt.Name.Value == "PanicInfo") && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		return // Exact source metadata validated at registration (panic.md §13).
	}
	if (stmt.Name.Value == "ChannelRevokeResult" || stmt.Name.Value == "MessageDisposition") && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		if stmt.Name.Value == "ChannelRevokeResult" {
			typ := a.types[stmt.Name.Value]
			disposition := a.types["MessageDisposition"]
			typ.UnionVariants[1].Payload = &disposition
			a.types[stmt.Name.Value] = typ
		}
		return // Exact union validated at registration (channels.md §§13–14).
	}
	if (stmt.Name.Value == "ThreadTermination" || stmt.Name.Value == "ThreadTerminationKind") && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		return // Exact metadata was validated during registration (threads.md §23).
	}
	if (stmt.Name.Value == "ThreadStorage" || stmt.Name.Value == "ThreadConfig") && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		return // Exact noCopy metadata validated during registration (threads.md §§8,10).
	}
	if stmt.Name.Value == "ThreadSetting" && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		return // Exact generic union validated during registration (threads.md §4).
	}
	if (stmt.Name.Value == "Mutex" || stmt.Name.Value == "MutexGuard" || stmt.Name.Value == "Context") && a.isTrustedCoreBuiltinDeclaration(stmt.Name.Value, stmt.Name.Token) {
		return // The opaque identity was validated during registration (§§5–6,8).
	}
	if stmt.Name.Value == "Instant" && a.isTrustedCoreBuiltinDeclaration("Instant", stmt.Name.Token) {
		return // Opaque identity was validated and retained during registration.
	}

	if stmt.Union {
		typ := a.typeFromUnionDeclaration(stmt.Name.Value, stmt)
		typ.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Name.Value)
		a.types[stmt.Name.Value] = typ
		return
	}

	if stmt.StructType != nil {
		typ := a.typeFromStructDeclaration(stmt)
		typ.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Name.Value)
		a.types[stmt.Name.Value] = typ
		return
	}
	if stmt.RegisterType != nil {
		typ := a.typeFromRegisterDeclaration(stmt.Name.Value, stmt)
		typ.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Name.Value)
		a.types[stmt.Name.Value] = typ
		return
	}
	if len(stmt.Variants) > 0 {
		a.types[stmt.Name.Value] = a.typeFromVariantDeclaration(stmt.Name.Value, stmt.Variants, stmt.Attributes)
		return
	}

	var baseType Type
	var baseTypeOK bool
	if stmt.BaseType != nil {
		baseType, baseTypeOK = a.resolveType(stmt.BaseType)
	}

	if stmt.AssignedType != nil {
		baseType, baseTypeOK = a.resolveType(stmt.AssignedType)
	}

	if baseTypeOK {
		a.checkContractLiteralBounds(baseType, stmt.Contract)
	}

	if baseTypeOK {
		typ := a.typeFromDeclaration(stmt, baseType)
		typ.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Name.Value)
		a.types[stmt.Name.Value] = typ
	}
}

// analyzeNestedTypeDeclaration resolves an associated nominal declaration and
// validates its generic type-parameter names and same-module type shadowing in
// the owner's member namespace.
// Rules: rules/declarations/impl.md — Associated declarations;
// rules/foundations/names_scopes_visibility.md — §8 Shadowing, §15 Generic parameters.
func (a *Analyzer) analyzeNestedTypeDeclaration(qualifiedName string, stmt *ast.TypeDeclStatement) {
	a.validateGenericTypeParameterNames(stmt.GenericParameters)
	a.validateGenericParameterTypeShadowing(stmt.GenericParameters)
	a.validateGenericParameterConstraints(stmt.GenericParameters)
	a.withGenericTypeParameters(stmt.GenericParameters, func() {
		a.resolveNestedTypeDeclaration(qualifiedName, stmt)
	})
}

// resolveNestedTypeDeclaration publishes the declaration under its qualified
// name while its own and its owner's type parameters are in scope.
// Rules: rules/declarations/impl.md — § 9; rules/declarations/generics.md — §§ 5, 30.
func (a *Analyzer) resolveNestedTypeDeclaration(qualifiedName string, stmt *ast.TypeDeclStatement) {
	if stmt.Union {
		a.types[qualifiedName] = a.typeFromUnionDeclaration(qualifiedName, stmt)
		return
	}
	if stmt.StructType != nil {
		a.types[qualifiedName] = a.typeFromStructDeclarationWithName(qualifiedName, stmt)
		return
	}
	if len(stmt.Variants) > 0 {
		a.types[qualifiedName] = a.typeFromVariantDeclaration(qualifiedName, stmt.Variants, stmt.Attributes)
		return
	}

	var baseType Type
	var baseTypeOK bool
	if stmt.BaseType != nil {
		baseType, baseTypeOK = a.resolveType(stmt.BaseType)
	}

	if stmt.AssignedType != nil {
		baseType, baseTypeOK = a.resolveType(stmt.AssignedType)
	}

	if baseTypeOK {
		a.checkContractLiteralBounds(baseType, stmt.Contract)
	}

	if baseTypeOK {
		a.types[qualifiedName] = a.typeFromDeclarationWithName(qualifiedName, stmt, baseType)
	}
}

func (a *Analyzer) analyzeNestedUnitDeclaration(qualifiedName string, stmt *ast.UnitDeclStatement) {
	if stmt.Name == nil || stmt.BaseType == nil {
		return
	}
	originalName := stmt.Name.Value
	stmt.Name.Value = qualifiedName
	defer func() {
		stmt.Name.Value = originalName
	}()
	a.analyzeUnitDeclaration(stmt)
}

func (a *Analyzer) typeFromStructDeclaration(stmt *ast.TypeDeclStatement) Type {
	return a.typeFromStructDeclarationWithName(stmt.Name.Value, stmt)
}

func (a *Analyzer) typeFromStructDeclarationWithName(name string, stmt *ast.TypeDeclStatement) Type {
	noCopy := hasAttribute(stmt.Attributes, "noCopy")
	typ := Type{
		Name:                  name,
		Module:                a.currentModule,
		Kind:                  StructType,
		Named:                 true,
		Declared:              true,
		ExplicitlyNonCopyable: noCopy,
		Underlying:            "struct",
		GenericParameters:     genericParameterNameValues(stmt.GenericParameters),
		GenericConstraints:    a.resolvedGenericParameterConstraints(stmt.GenericParameters),
		ForeignABI:            stmt.ForeignABI,
		ForeignIncomplete:     declaresIncompleteType(stmt),
		ForeignUnion:          stmt.StructType.Overlapping,
	}
	// A trusted core declaration supplies the concrete shape of a
	// compiler-known identity. Preserve its intrinsic status so a backing struct
	// never accidentally gains user-defined defaults or redeclaration rights.
	// Rules: rules/library/core-library.md; rules/types/temporal.md §2.
	if existing, exists := a.types[name]; exists && existing.Intrinsic && stmt != nil && stmt.Name != nil && a.isTrustedCoreBuiltinDeclaration(name, stmt.Name.Token) {
		typ.Intrinsic = true
	}
	if noCopy {
		typ.NoCopyPolicyOrigin = name
	}

	seen := map[string]lexer.Token{}
	for index, field := range stmt.StructType.Fields {
		unnamed := field.Bitfield != nil && field.Name.Value == "_"
		if previous, exists := seen[field.Name.Value]; exists && !unnamed {
			a.addErrorAtTokenWithMetadataAndPrevious(field.Name.Token, previous, diagnostics.DuplicateDeclaration,
				"Remove or rename one of the fields; a struct declares each field name once.",
				"duplicate field %q in struct %s", field.Name.Value, name)
			continue
		}
		if !unnamed {
			a.checkConfusableInDomains(field.Name.Value, field.Name.Token, seen)
			seen[field.Name.Value] = field.Name.Token
		}

		if a.guardGenericInlineSelfStorage(name, stmt, field.Type, field.Name.Value, field.Name.Token) {
			// The declaration layout graph owns the complete dependency diagnostic.
			continue
		}

		flexible := field.Type != nil && field.Type.ForeignFlexible && !field.Type.Invalid
		var fieldType Type
		var ok bool
		if flexible {
			fieldType, ok = a.resolveFlexibleField(typ, field, index == len(stmt.StructType.Fields)-1)
		} else {
			fieldType, ok = a.resolveType(field.Type)
		}
		if !ok {
			continue
		}
		if fieldType.Kind == VoidType {
			a.addErrorAtToken(field.Type.Token, "stored field %s.%s cannot have type void", name, field.Name.Value)
			continue
		}
		if isEventType(fieldType) {
			event := eventFromField(name, field.Name.Value, fieldType, field.Name.Token)
			typ.Events = append(typ.Events, event)
		}
		if isBareSliceType(fieldType) {
			a.addErrorAtToken(field.Type.Token, "bare slice type %s must be used behind ref", typeDisplayName(fieldType))
			continue
		}
		if field.Contract != nil && !a.rejectStorageSiteContract(field.Contract, "field", name+"."+field.Name.Value) {
			a.checkContractLiteralBounds(fieldType, field.Contract)
			fieldType = a.applyContracts(fieldType, field.Contract)
		}

		var width uint16
		if field.Bitfield != nil {
			if width, ok = a.resolveBitfield(typ, field, fieldType); !ok {
				continue
			}
			if unnamed {
				typ.UnnamedBitfields = append(typ.UnnamedBitfields, UnnamedBitfield{Before: len(typ.Fields), Type: fieldType, Width: width})
				continue
			}
		}

		typ.Fields = append(typ.Fields, StructField{
			Name:     field.Name.Value,
			Type:     fieldType,
			Token:    field.Name.Token,
			Tags:     semaStructTags(field.Tags),
			BitWidth: width,

			ForeignFlexible: flexible,
		})
		a.recordDefinition(field.Name.Token)
	}

	return typ
}

func (a *Analyzer) typeFromRegisterDeclaration(name string, stmt *ast.TypeDeclStatement) Type {
	noCopy := hasAttribute(stmt.Attributes, "noCopy")
	registerWidth, registerWidthOK := a.resolveRegisterWidth(
		stmt.RegisterType.WidthExpression,
		stmt.RegisterType.Width,
		stmt.RegisterType.Token,
		fmt.Sprintf("register %s width", name),
	)
	typ := Type{
		Name:                    name,
		Module:                  a.currentModule,
		Kind:                    RegisterType,
		Named:                   true,
		Declared:                true,
		ExplicitlyNonCopyable:   noCopy,
		Underlying:              "register",
		RegisterWidth:           registerWidth,
		RegisterAllocationOrder: stmt.RegisterType.AllocationOrder,
		RegisterShadow:          effectiveRegisterShadow(stmt.RegisterType.Shadow, ""),
		RegisterByteOrder:       stmt.RegisterType.ByteOrder,
		GenericParameters:       genericParameterNameValues(stmt.GenericParameters),
	}
	if noCopy {
		typ.NoCopyPolicyOrigin = name
	}

	used := int64(0)
	invalidFieldWidth := !registerWidthOK
	seen := map[string]lexer.Token{}
	for _, field := range stmt.RegisterType.Fields {
		if field == nil || field.Name == nil {
			continue
		}
		fieldWidth := field.Width
		fieldType := Type{}
		if field.Type != nil {
			if field.Name.Value == "_" {
				a.addErrorAtToken(field.Type.Token, "reserved register field _ must use bit or bit[N]")
				invalidFieldWidth = true
				continue
			}
			resolved, ok := a.resolveRegisterFieldType(field.Type)
			if !ok {
				invalidFieldWidth = true
				continue
			}
			if resolved.Kind != RegisterType && (resolved.Kind != EnumType || resolved.BitWidth <= 0) {
				a.addErrorAtToken(field.Type.Token, "register field %s.%s type must be bit, a bit-backed enum, or a register, got %s", name, field.Name.Value, typeDisplayName(resolved))
				invalidFieldWidth = true
				continue
			}
			if resolved.Kind == RegisterType {
				fieldWidth = resolved.RegisterWidth
			} else {
				fieldWidth = resolved.BitWidth
			}
			fieldType = resolved
		} else {
			var widthOK bool
			fieldWidth, widthOK = a.resolveRegisterWidth(
				field.WidthExpression,
				field.Width,
				field.Token,
				fmt.Sprintf("register field %s.%s width", name, field.Name.Value),
			)
			if !widthOK {
				invalidFieldWidth = true
				continue
			}
		}
		used += fieldWidth

		if field.Name.Value != "_" {
			if previous, exists := seen[field.Name.Value]; exists {
				_ = previous
				a.addErrorAtToken(field.Name.Token, "duplicate register field %q in %s", field.Name.Value, name)
				continue
			}
			seen[field.Name.Value] = field.Name.Token
		}

		if field.Type == nil {
			fieldType = a.registerFieldType(field, fieldWidth)
		}
		if field.Unit != "" {
			if _, ok := a.units[field.Unit]; !ok {
				a.addErrorAtToken(field.Token, "unknown unit %s on register field %s.%s", field.Unit, name, field.Name.Value)
			}
		}

		bitOffset := used - fieldWidth
		if stmt.RegisterType.AllocationOrder == "msb-first" {
			bitOffset = registerWidth - used
		}
		typ.RegisterFields = append(typ.RegisterFields, RegisterField{
			Name:      field.Name.Value,
			Width:     fieldWidth,
			BitOffset: bitOffset,
			Unit:      field.Unit,
			Type:      fieldType,
			Token:     field.Name.Token,
			Access:    registerFieldAccessFromAST(field.Access),
			Shadow:    effectiveRegisterShadow(field.Shadow, stmt.RegisterType.Shadow),
		})
		a.recordDefinition(field.Name.Token)
	}

	if registerWidth > 0 && !invalidFieldWidth && used != registerWidth {
		a.addErrorAtToken(stmt.RegisterType.Token, "register %s declares %d bits but its fields occupy %d bits", name, registerWidth, used)
	}

	return typ
}

// resolveRegisterFieldType recursively materializes nominal register fields.
// This makes finite nested layouts source-order independent while the visiting
// state in analyzeTypeDeclaration rejects recursive storage.
//
// rules/declarations/registers.md, sections 10 and 11.6.
func (a *Analyzer) resolveRegisterFieldType(reference *ast.TypeReference) (Type, bool) {
	resolved, ok := a.resolveType(reference)
	if ok && resolved.Kind != InvalidType {
		return resolved, true
	}
	declaration, nested := a.registerDeclarations[reference.Name]
	if !nested || declaration == nil || declaration.Name == nil {
		return resolved, ok
	}
	if a.registerResolutionState[reference.Name] == 1 {
		a.addErrorAtToken(reference.Token, "register %s has a recursive or infinitely sized nested layout through %s", reference.Name, reference.Name)
		return Type{Kind: InvalidType}, false
	}
	a.analyzeTypeDeclaration(declaration)
	resolved = a.types[reference.Name]
	return resolved, resolved.Kind == RegisterType && resolved.RegisterWidth > 0
}

// resolveRegisterWidth evaluates the positive compile-time integer contract
// shared by register[N] and raw bit[N] fields without introducing runtime work.
func (a *Analyzer) resolveRegisterWidth(expression ast.Expression, literal int64, token lexer.Token, subject string) (int64, bool) {
	if expression == nil {
		if literal > 0 {
			return literal, true
		}
		a.addErrorAtToken(token, "%s must be positive", subject)
		return 0, false
	}
	value, ok := a.integerConstantValueUsing(expression, a.registerWidthConstants[a.currentModule])
	if !ok {
		a.addErrorAtToken(expressionToken(expression), "%s must be a compile-time integer", subject)
		return 0, false
	}
	if value.Sign() <= 0 {
		a.addErrorAtToken(expressionToken(expression), "%s must be positive", subject)
		return 0, false
	}
	if !value.IsInt64() {
		a.addErrorAtToken(expressionToken(expression), "%s cannot be represented by int64", subject)
		return 0, false
	}
	return value.Int64(), true
}

// registerFieldAccessFromAST transfers the normalized field-access contract,
// including canonical read-clear destructive reads, into the semantic type.
//
// Rules:
//   - rules/declarations/registers.md — § 11.3 "Specialized write semantics"
//   - rules/declarations/registers.md — § 11.4 "Specialized read semantics"
func registerFieldAccessFromAST(access ast.RegisterFieldAccess) RegisterFieldAccess {
	switch access {
	case ast.RegisterReadOnly:
		return RegisterReadOnly
	case ast.RegisterWriteOnly:
		return RegisterWriteOnly
	case ast.RegisterWriteOneClear:
		return RegisterWriteOneClear
	case ast.RegisterWriteOneSet:
		return RegisterWriteOneSet
	case ast.RegisterWriteOneToggle:
		return RegisterWriteOneToggle
	case ast.RegisterWriteZeroClear:
		return RegisterWriteZeroClear
	case ast.RegisterWriteZeroSet:
		return RegisterWriteZeroSet
	case ast.RegisterWriteZeroToggle:
		return RegisterWriteZeroToggle
	case ast.RegisterReadClear:
		return RegisterReadClear
	case ast.RegisterReadSet:
		return RegisterReadSet
	default:
		return RegisterReadWrite
	}
}

// registerFieldType implements exact raw field domains from
// rules/declarations/registers.md. correction13.md requires arbitrary-precision
// bit[N] bounds independent of host and target-sized uint widths.
func (a *Analyzer) registerFieldType(field *ast.RegisterField, width int64) Type {
	if width == 1 && field.Unit == "" {
		return Type{Name: "bool", Kind: BoolType}
	}
	// MD-046 (registers.md § 12.2): an observation of a bit[N] field is the
	// smallest unsigned carrier holding N bits, with the unit of bit[N]<U>
	// preserved and the field-derived interval 0..2^N-1 retained.
	minInteger := big.NewInt(0)
	maxInteger := new(big.Int).Lsh(big.NewInt(1), uint(width))
	maxInteger.Sub(maxInteger, big.NewInt(1))
	typ := a.bitExtractionResultType(width)
	typ.MinInteger = minInteger
	typ.MaxInteger = maxInteger
	typ.MinUint, typ.MaxUint = nil, nil
	if width <= 64 {
		min, max := uint64(0), maxInteger.Uint64()
		typ.MinUint = &min
		typ.MaxUint = &max
	}
	if field.Unit != "" {
		typ.Unit = field.Unit
		semantics, dimension, err := resolveUnitSemantics(field.Unit, field.UnitExpression, a.units)
		if err == nil {
			typ.Dimension = dimension
			typ.UnitSemantics = semantics
		} else {
			typ.Dimension = a.parseDimension(field.Unit)
		}
	}
	return typ
}

func (a *Analyzer) typeFromUnionDeclaration(name string, stmt *ast.TypeDeclStatement) Type {
	noCopy := hasAttribute(stmt.Attributes, "noCopy")
	typ := Type{
		Name:                  name,
		Module:                a.currentModule,
		Kind:                  UnionType,
		Named:                 true,
		Declared:              true,
		ExplicitlyNonCopyable: noCopy,
		// rules/errors/errorhandling.md section 3.2: the marker changes
		// error assignability, never the union's ordinary payload semantics.
		ErrorAssignable:    stmt.ErrorType,
		Underlying:         "union",
		GenericParameters:  genericParameterNameValues(stmt.GenericParameters),
		GenericConstraints: a.resolvedGenericParameterConstraints(stmt.GenericParameters),
	}
	// A trusted core declaration supplies the concrete shape of a
	// compiler-known union identity such as StringError and keeps its
	// intrinsic status, as for core-declared structs.
	// Rules: rules/library/core-library.md.
	if stmt.Name != nil && a.isTrustedCoreBuiltinDeclaration(name, stmt.Name.Token) {
		typ.Intrinsic = true
	}
	if noCopy {
		typ.NoCopyPolicyOrigin = name
	}

	if len(stmt.UnionVariants) == 0 {
		a.addErrorAtToken(stmt.Name.Token, "union %s must declare at least one variant", name)
	}

	seen := map[string]lexer.Token{}
	var defaultToken lexer.Token
	for _, variant := range stmt.UnionVariants {
		if variant == nil || variant.Name == nil {
			continue
		}
		if previous, exists := seen[variant.Name.Value]; exists {
			_ = previous
			a.addErrorAtToken(variant.Name.Token, "duplicate union variant %q in %s", variant.Name.Value, name)
			continue
		}
		a.checkConfusableInDomains(variant.Name.Value, variant.Name.Token, seen)
		seen[variant.Name.Value] = variant.Name.Token

		unionVariant := UnionVariant{
			Name:         variant.Name.Value,
			Token:        variant.Name.Token,
			Default:      variant.Default,
			DefaultToken: variant.DefaultToken,
		}
		if variant.Default {
			if defaultToken.Type != "" {
				a.addErrorAtTokenWithPrevious(variant.DefaultToken, defaultToken, "union %s may only mark one variant default", name)
			} else {
				defaultToken = variant.DefaultToken
				typ.UnionDefault = variant.Name.Value
			}
		}
		if variant.Payload != nil {
			if a.guardGenericInlineSelfStorage(name, stmt, variant.Payload, variant.Name.Value, variant.Name.Token) {
				// The declaration layout graph owns the complete dependency diagnostic.
				continue
			}
			payload, ok := a.resolveType(variant.Payload)
			if !ok {
				continue
			}
			if sameConcreteType(typ, payload) {
				a.addErrorAtToken(variant.Name.Token, "recursive union %s has infinite size", typeDisplayName(typ))
				continue
			}
			unionVariant.Payload = &payload
		}
		if len(variant.PayloadFields) > 0 {
			fieldSeen := map[string]lexer.Token{}
			for _, field := range variant.PayloadFields {
				if field == nil || field.Name == nil {
					continue
				}
				if _, exists := fieldSeen[field.Name.Value]; exists {
					a.addErrorAtToken(field.Name.Token, "duplicate payload field %s in %s.%s", field.Name.Value, name, variant.Name.Value)
					continue
				}
				fieldSeen[field.Name.Value] = field.Name.Token
				if a.guardGenericInlineSelfStorage(name, stmt, field.Type, variant.Name.Value+"."+field.Name.Value, field.Name.Token) {
					// The declaration layout graph owns the complete dependency diagnostic.
					continue
				}

				fieldType, ok := a.resolveType(field.Type)
				if !ok {
					continue
				}
				if sameConcreteType(typ, fieldType) {
					a.addErrorAtToken(field.Name.Token, "recursive union %s has infinite size", typeDisplayName(typ))
					continue
				}
				unionVariant.PayloadFields = append(unionVariant.PayloadFields, StructField{
					Name:  field.Name.Value,
					Type:  fieldType,
					Token: field.Name.Token,
					Tags:  semaStructTags(field.Tags),
				})
			}
		}
		typ.UnionVariants = append(typ.UnionVariants, unionVariant)
		a.recordDefinition(variant.Name.Token)
	}
	if typ.UnionDefault != "" {
		if resolution := DefaultValueOf(typ); resolution.Kind != UnionDefault {
			a.addErrorAtToken(defaultToken, "default union variant %s.%s cannot be default-constructed", name, typ.UnionDefault)
		}
	}

	return typ
}

func (a *Analyzer) typeFromVariantDeclaration(name string, variants []*ast.Identifier, attributes []*ast.Attribute) Type {
	enum := &ast.EnumDeclaration{
		Token:      lexer.Token{Type: lexer.ENUM, Lexeme: "enum"},
		Attributes: attributes,
		Name:       &ast.Identifier{Token: variants[0].Token, Value: name},
	}
	for _, variant := range variants {
		enum.Values = append(enum.Values, &ast.EnumValue{
			Token: variant.Token,
			Name:  variant,
		})
	}
	return a.typeFromEnumDeclaration(name, enum)
}

// typeFromEnumDeclaration resolves integer-, string-, and bit-backed enum
// domains, generic template identity, member constants, aliases, and defaults
// into one nominal Type.
//
// Rules:
//   - rules/declarations/enums.md — "Core model"
//   - rules/declarations/enums.md — "Member initializer syntax"
//   - rules/declarations/enums.md — "Enum defaults"
//   - rules/declarations/generics.md — "Generic enums"
//
// typeFromEnumDeclaration resolves the enum carrier, member constants and
// default, preserving reserved compiler identity for trusted core declarations.
// Rules: rules/declarations/enums.md — §§3–10;
// rules/concurrency/atomics.md — §§4–5;
// rules/concurrency/channels.md — §§4–5.
func semaStructTags(tags []ast.StructTag) []StructTag {
	out := make([]StructTag, 0, len(tags))
	for _, tag := range tags {
		out = append(out, StructTag{Key: tag.Key, Value: tag.Value})
	}
	return out
}

func (a *Analyzer) registerImplDeclarations(program *ast.Program) {
	a.implStorageConflicts = a.collectImplStorageConflicts(program)
	a.withProgramModules(program, func(stmt ast.Statement) {
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok {
			return
		}
		a.registerImplStatement(impl)
	})
	a.resolveImplMethodReceiverMutability(program)
}

// registerImplStatement registers implementation members with their explicit
// static/instance category; unsupported instance bindings are never made static.
// Rules: rules/declarations/impl.md — "Static members";
// rules/declarations/static.md — "Static declarations in implementations";
// rules/declarations/generics.md — §§5.6,8–9,30 (nested owner/method scopes).
func (a *Analyzer) registerImplStatement(stmt *ast.ImplStatement) {
	if !a.validImplStatements[stmt] {
		return
	}
	if a.shadowedUnitImpls[stmt] {
		a.registerUnitImplStatement(stmt)
		return
	}
	target, ok := a.types[stmt.Target.Name]
	if !ok {
		return
	}

	if !target.Named && target.Kind != InvalidType && !a.isAllowedCoreBuiltinImpl(stmt.Target.Name, stmt.Target.Token) {
		return
	}
	if !a.validateImplGenericTarget(stmt, target) {
		return
	}
	genericParams := a.implGenericParametersForTarget(stmt, target)

	fields := map[string]lexer.Token{}
	for _, field := range target.Fields {
		fields[field.Name] = field.Token
	}
	methods := map[string]lexer.Token{}
	properties := map[string]lexer.Token{}
	for _, property := range target.Properties {
		properties[property.Name] = property.Token
	}
	events := map[string]lexer.Token{}
	for _, event := range target.Events {
		events[event.Name] = event.Token
	}

	targetChanged := false
	if len(stmt.Implements) > 0 {
		if stmt.Extends {
			if !parserReported(stmt.ConformanceRecovery) {
				a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.InterfaceConformancePlacement, "Move the implements list to the primary impl of "+stmt.Target.Name+"; keep the extension members here.", "impl extends %s cannot declare interface conformance; place implements on the primary impl", stmt.Target.Name)
			}
		} else {
			a.withGenericTypeParameters(genericParams, func() {
				target.Implements = a.resolveImplementedInterfaces(stmt.Implements, stmt.Target.Name)
			})
			targetChanged = true
		}
	}
	for _, member := range stmt.Members {
		if a.rejectAuthoritativeMemberReplacement(stmt.Target.Name, target, member) {
			continue
		}
		if invalid, ok := member.(*ast.InvalidStatement); ok {
			if invalid.Message != "" && !parserReported(invalid.Recovery) {
				a.addErrorAtToken(invalid.Token, "%s", invalid.Message)
			}
			continue
		}
		if invalid, ok := member.(*ast.InvalidMember); ok {
			if invalid.Message != "" && !parserReported(invalid.Recovery) {
				a.addErrorAtToken(invalid.Token, "%s", invalid.Message)
			}
			continue
		}
		if _, ok := member.(*ast.UnitMetadataDeclaration); ok {
			continue
		}
		if let, ok := member.(*ast.LetStatement); ok {
			if !let.Static {
				a.reportCapabilityUnavailable(let.Token, "Declare the field in the type's struct declaration until per-instance impl storage is implemented.", "instance member %s requires per-instance storage and initialization, which are not implemented yet", let.Name.Value)
				continue
			}
			a.withGenericTypeParameters(genericParams, func() {
				a.analyzeImplAssociatedLet(stmt.Target.Name, let)
			})
			continue
		}
		if initializer, ok := member.(*ast.InitDeclaration); ok {
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.registerInitDeclaration(stmt.Target.Name, target, initializer)
				})
			})
			continue
		}
		if free, ok := member.(*ast.FreeDeclaration); ok {
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.registerFreeDeclaration(stmt.Target.Name, free)
				})
			})
			continue
		}

		if fn, ok := member.(*ast.FunctionDeclaration); ok {
			name := fn.Name.Value
			if a.rejectReservedRegisterMember(target, name, fn.Name.Token) {
				continue
			}
			if _, exists := fields[name]; exists {
				a.addErrorAtTokenWithID(fn.Name.Token, diagnostics.DuplicateDeclaration, "method %s conflicts with field %s in %s", name, name, stmt.Target.Name)
				continue
			}
			if _, exists := properties[name]; exists {
				a.addErrorAtTokenWithID(fn.Name.Token, diagnostics.DuplicateDeclaration, "method %s conflicts with property %s in %s", name, name, stmt.Target.Name)
				continue
			}
			if _, exists := events[name]; exists {
				a.addErrorAtTokenWithID(fn.Name.Token, diagnostics.DuplicateDeclaration, "method %s conflicts with event %s in %s", name, name, stmt.Target.Name)
				continue
			}
			if _, exists := a.types[stmt.Target.Name+"."+name]; exists {
				a.addErrorAtTokenWithID(fn.Name.Token, diagnostics.DuplicateDeclaration, "method %s conflicts with nested type %s in %s", name, name, stmt.Target.Name)
				continue
			}
			a.checkConfusableInDomains(name, fn.Name.Token, fields, properties, events, methods, a.typeMethodTokens(stmt.Target.Name))
			methods[name] = fn.Name.Token
			// Method headers enter their own generic scope inside the owner's
			// scope, just as their bodies do (generics.md §§5.6,9,30).
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.registerFunctionDeclarationNamed(fn, stmt.Target.Name+"."+fn.Name.Value)
					if a.isUnitConversionFunctionTarget(stmt.Target.Name, fn) && a.validateUnitConversionDimensions(stmt.Target.Name, fn) {
						a.registerFunctionDeclarationNamed(fn, fn.Name.Value)
					}
				})
			})
			continue
		}

		if event, ok := member.(*ast.EventDeclaration); ok {
			if event.Name != nil && a.rejectReservedRegisterMember(target, event.Name.Value, event.Name.Token) {
				continue
			}
			a.registerImplEventDeclaration(stmt.Target.Name, &target, event, fields, methods, properties, events)
			targetChanged = true
			continue
		}

		property, ok := member.(*ast.PropertyDeclaration)
		if !ok {
			continue
		}

		if a.rejectReservedRegisterMember(target, property.Name.Value, property.Name.Token) {
			continue
		}
		if field, exists := fields[property.Name.Value]; exists {
			a.addErrorAtTokenWithMetadataAndPrevious(property.Name.Token, field, diagnostics.DuplicateDeclaration,
				"Rename the property or the field; a field and a property of one type cannot share a name.",
				"property %s conflicts with field %s in %s", property.Name.Value, property.Name.Value, stmt.Target.Name)
			continue
		}
		if previous, exists := properties[property.Name.Value]; exists {
			_ = previous
			a.addErrorAtToken(property.Name.Token, "duplicate property %q in impl %s", property.Name.Value, stmt.Target.Name)
			continue
		}
		if _, exists := events[property.Name.Value]; exists {
			a.addErrorAtTokenWithID(property.Name.Token, diagnostics.DuplicateDeclaration, "property %s conflicts with event %s in %s", property.Name.Value, property.Name.Value, stmt.Target.Name)
			continue
		}
		if _, exists := methods[property.Name.Value]; exists || len(a.functions[stmt.Target.Name+"."+property.Name.Value]) > 0 {
			a.addErrorAtTokenWithID(property.Name.Token, diagnostics.DuplicateDeclaration, "property %s conflicts with method %s in %s", property.Name.Value, property.Name.Value, stmt.Target.Name)
			continue
		}
		if _, exists := a.types[stmt.Target.Name+"."+property.Name.Value]; exists {
			a.addErrorAtTokenWithID(property.Name.Token, diagnostics.DuplicateDeclaration, "property %s conflicts with nested type %s in %s", property.Name.Value, property.Name.Value, stmt.Target.Name)
			continue
		}
		a.checkConfusableInDomains(property.Name.Value, property.Name.Token, fields, properties, events, methods, a.typeMethodTokens(stmt.Target.Name))
		properties[property.Name.Value] = property.Name.Token

		var propertyType Type
		var typeOK bool
		var errorType *Type
		a.withImplScope(stmt, func() {
			a.withGenericTypeParameters(genericParams, func() {
				propertyType, typeOK = a.resolveType(property.Type)
				if property.Setter != nil && property.Setter.Fallible && !property.Setter.Invalid {
					errorType = a.resolveSetterErrorContract(property.Setter.ErrorType, property.Setter.Token, property.Name.Value)
				}
			})
		})
		if !typeOK {
			continue
		}
		if propertyType.Kind == VoidType {
			a.addErrorAtToken(property.Type.Token, "property %s.%s cannot have type void", stmt.Target.Name, property.Name.Value)
			continue
		}

		target.Properties = append(target.Properties, propertyWithAccessors(target, property, Property{
			DeclaringModule: a.currentModule,
			Name:            property.Name.Value,
			Type:            propertyType,
			Token:           property.Name.Token,
			Static:          property.Static,
			Fallible:        property.Setter != nil && property.Setter.Fallible,
			Error:           errorType,
			HasGetter:       property.Getter != nil,
			HasSetter:       property.Setter != nil,
		}))
		a.recordDefinition(property.Name.Token)
		targetChanged = true
	}

	if targetChanged {
		a.types[target.Name] = target
	}
}

func initFunctionName(target string) string { return "@init:" + target }

func (a *Analyzer) registerInitDeclaration(targetName string, target Type, initializer *ast.InitDeclaration) {
	if initializer == nil {
		return
	}
	name := &ast.Identifier{Token: initializer.Token, Value: "init"}
	returnRef := &ast.TypeReference{Token: initializer.Token, Name: "void"}
	if initializer.ErrorType != nil {
		returnRef = &ast.TypeReference{
			Token: initializer.Token,
			Name:  "Result",
			TypeArgs: []*ast.TypeReference{
				{Token: initializer.Token, Name: "void"},
				initializer.ErrorType,
			},
		}
	}
	fn := &ast.FunctionDeclaration{
		Token:      initializer.Token,
		Name:       name,
		Parameters: initializer.Parameters,
		ReturnType: returnRef,
		Body:       initializer.Body,
	}
	key := initFunctionName(targetName)
	before := len(a.functions[key])
	a.registerFunctionDeclarationBody(fn, key)
	functions := a.functions[key]
	if len(functions) != before+1 {
		return
	}
	index := len(functions) - 1
	constructionType := target
	functions[index].Initializer = true
	functions[index].ConstructionType = &constructionType
	if initializer.ErrorType != nil {
		if errorType, ok := a.resolveType(initializer.ErrorType); ok {
			functions[index].ConstructionError = &errorType
		}
	}
	a.functions[key] = functions
}

// analyzeImplAssociatedLet registers explicitly static impl storage only.
// A bare let is instance-bound and must never enter this symbol category.
//
// Rules:
//   - rules/declarations/static.md — "Static declarations in implementations"
//   - rules/declarations/impl.md — "Static members"
func (a *Analyzer) analyzeImplAssociatedLet(targetName string, stmt *ast.LetStatement) {
	if stmt == nil || stmt.Name == nil || !stmt.Static {
		return
	}
	if a.rejectImplStorageConflict(targetName, stmt) {
		return
	}
	qualifiedName := targetName + "." + stmt.Name.Value
	var declaredType Type
	var ok bool
	if stmt.Type != nil {
		a.withImplTarget(targetName, func() {
			declaredType, ok = a.resolveType(stmt.Type)
		})
	} else if stmt.Value != nil {
		if declaredType, ok = a.inferAssociatedStaticType(targetName, stmt); !ok {
			return
		}
	}
	if !ok {
		return
	}
	if stmt.Value == nil && !stmt.Mutable {
		a.reportImmutableRequiresInitializer(stmt.Name, stmt.Type)
		return
	}
	generic := len(a.types[targetName].GenericParameters) > 0
	if stmt.Value == nil && stmt.Type != nil && !generic {
		// The type's default is no source initializer to execute.
		a.associatedDefaults = append(a.associatedDefaults, func() { a.synthesizeMutableDefault(stmt, declaredType) })
	}
	if stmt.Value != nil && stmt.Type != nil && !stmt.SynthesizedDefault {
		check := func() {
			valueType, _ := a.inferExpressionWithExpected(stmt.Value, declaredType)
			if valueType.Kind != InvalidType && !a.canInitialize(declaredType, valueType, stmt.Value) {
				a.addTypeMismatchError(expressionToken(stmt.Value), declaredType, valueType, stmt.Value, "cannot initialize %s with %s", typeDisplayName(declaredType), typeDisplayName(valueType))
			}
		}
		// The value may call any function of the program, so it is
		// checked once every function is registered (static.md § 15).
		a.associatedInitializers = append(a.associatedInitializers, a.inDeclarationScope(check))
	}
	if previous, exists := a.symbols.lookup(qualifiedName); exists && a.predeclaredAssociated[qualifiedName] != stmt.Name.Token {
		a.addErrorAtTokenWithPreviousID(stmt.Name.Token, previous.Token, diagnostics.DuplicateDeclaration, "associated member %s already declared", qualifiedName)
		return
	}
	symbol := Symbol{Name: qualifiedName, Type: declaredType, Mutable: stmt.Mutable, Token: stmt.Name.Token, Storage: StorageOriginStatic, Local: false}
	a.symbols.set(qualifiedName, symbol)
	a.completionSymbols.set(qualifiedName, symbol)
	a.assigned[qualifiedName] = stmt.Value != nil
	delete(a.predeclaredAssociated, qualifiedName)
	a.recordDefinition(stmt.Name.Token)
	a.recordAssociatedStatic(targetName, stmt, symbol)
}

func (a *Analyzer) registerImplEventDeclaration(targetName string, target *Type, event *ast.EventDeclaration, fields map[string]lexer.Token, methods map[string]lexer.Token, properties map[string]lexer.Token, events map[string]lexer.Token) {
	if event == nil || event.Name == nil {
		return
	}
	name := event.Name.Value
	if _, exists := fields[name]; exists {
		a.addErrorAtTokenWithID(event.Name.Token, diagnostics.DuplicateDeclaration, "event %s conflicts with field %s in %s", name, name, targetName)
		return
	}
	if _, exists := methods[name]; exists || len(a.functions[targetName+"."+name]) > 0 {
		a.addErrorAtTokenWithID(event.Name.Token, diagnostics.DuplicateDeclaration, "event %s conflicts with method %s in %s", name, name, targetName)
		return
	}
	if _, exists := properties[name]; exists {
		a.addErrorAtTokenWithID(event.Name.Token, diagnostics.DuplicateDeclaration, "event %s conflicts with property %s in %s", name, name, targetName)
		return
	}
	if _, exists := a.types[targetName+"."+name]; exists {
		a.addErrorAtTokenWithID(event.Name.Token, diagnostics.DuplicateDeclaration, "event %s conflicts with nested type %s in %s", name, name, targetName)
		return
	}
	if previous, exists := events[name]; exists {
		_ = previous
		a.addErrorAtToken(event.Name.Token, "duplicate event %q in impl %s", name, targetName)
		return
	}
	if event.Storage == nil {
		a.addErrorAtToken(event.Token, "event %s must specify storage with using", name)
		return
	}
	storageType, ok := lookupStructField(*target, event.Storage.Value)
	if !ok {
		a.addErrorAtToken(event.Storage.Token, "event %s uses unknown storage field %s", name, event.Storage.Value)
		return
	}
	if !isEventStorageType(storageType) {
		a.addErrorAtToken(event.Storage.Token, "event %s storage field %s must be EventStorage, got %s", name, event.Storage.Value, typeDisplayName(storageType))
		return
	}
	eventType := eventTypeFromStorage(storageType)
	target.Events = append(target.Events, Event{
		Name:          name,
		Type:          eventType,
		Payload:       storageType.TypeArgs[0],
		Capacity:      eventCapacity(storageType),
		Token:         event.Name.Token,
		Owner:         targetName,
		Storage:       event.Storage.Value,
		StorageBacked: true,
	})
	a.recordDefinition(event.Name.Token)
	a.checkConfusableInDomains(name, event.Name.Token, fields, properties, events, methods, a.typeMethodTokens(targetName))
	events[name] = event.Name.Token
}

// isUnitConversionFunctionTarget reports a function of `impl <U>` that is named
// like the unit: its conversion function.
// Rules: rules/types/units.md — § 31(2).
func (a *Analyzer) isUnitConversionFunctionTarget(targetName string, fn *ast.FunctionDeclaration) bool {
	// An imported unit's impl target is module-qualified, its function is not.
	if fn == nil || fn.Name == nil || fn.Name.Value != targetName[strings.LastIndex(targetName, ".")+1:] {
		return false
	}
	target := a.unitTypeEntry(targetName)
	return target.Unit == targetName && isNumericType(target)
}

func (a *Analyzer) validateUnitConversionDimensions(targetName string, fn *ast.FunctionDeclaration) bool {
	if fn == nil || len(fn.Parameters) != 1 || fn.Parameters[0] == nil || fn.Parameters[0].Type == nil {
		return true
	}
	target := a.unitTypeEntry(targetName)
	targetOK := target.Unit == targetName
	source, sourceOK := a.resolveType(fn.Parameters[0].Type)
	if !targetOK || !sourceOK || source.Unit == "" || source.Unit == targetName {
		return true
	}
	if target.Dimension.Equal(source.Dimension) {
		return true
	}

	a.addErrorAtTokenWithMetadata(
		fn.Parameters[0].Type.Token,
		diagnostics.IncompatibleUnitConversion,
		"Use a source unit with the same normalized dimension, or correct the Dimension metadata on the source or target unit.",
		"unit conversion %s from %s requires compatible dimensions",
		targetName,
		typeDisplayName(source),
	)
	return false
}

// hasValidExplicitInterfaceConformance reports whether a concrete substituted
// type has an explicit implements path to the required interface and the
// declared conformance is valid. Merely possessing structurally matching
// members never satisfies a generic constraint.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/interfaces.md — §4 "Explicit conformance"
//   - rules/declarations/interfaces.md — §5 "Interface inheritance"
//   - rules/declarations/interfaces.md — §6 "Conformance requirements"
func (a *Analyzer) hasValidExplicitInterfaceConformance(argument Type, required Type) bool {
	concrete := dereferenceType(argument)
	if concrete.Kind == InterfaceType {
		return interfaceIncludesConstraint(concrete, required, map[string]bool{})
	}
	for _, declared := range a.declaredConformances(concrete) {
		if !interfaceIncludesConstraint(declared, required, map[string]bool{}) {
			continue
		}
		if a.typeSatisfiesInterfaceRequirements(concrete, declared) {
			return true
		}
	}
	return false
}

// interfaceIncludesConstraint follows explicit interface inheritance when a
// child interface is used to satisfy a parent generic constraint.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/interfaces.md — §5 "Interface inheritance"
func interfaceIncludesConstraint(candidate Type, required Type, visiting map[string]bool) bool {
	if sameConcreteType(candidate, required) {
		return true
	}
	identity := canonicalTypeIdentity(candidate)
	if visiting[identity] {
		return false
	}
	visiting[identity] = true
	defer delete(visiting, identity)
	for _, parent := range candidate.Implements {
		if interfaceIncludesConstraint(parent, required, visiting) {
			return true
		}
	}
	return false
}

// typeSatisfiesInterfaceRequirements performs the non-diagnostic half of
// ordinary conformance validation so a malformed explicit implements clause
// cannot satisfy a generic substitution.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/interfaces.md — §6 "Conformance requirements"
func (a *Analyzer) typeSatisfiesInterfaceRequirements(typ Type, iface Type) bool {
	for _, required := range iface.InterfaceMethods {
		if !a.hasCompatibleInterfaceMethod(typ, iface, a.functions[typ.Name+"."+required.Name], required) {
			return false
		}
	}
	for _, required := range iface.InterfaceProperties {
		property, ok := lookupProperty(typ, required.Name)
		if !ok || !sameConcreteType(property.Type, required.Type) || property.Static != required.Static {
			return false
		}
		if required.RequiresGet && (!property.HasGetter || getterMutatesReceiver(property)) {
			return false
		}
		if required.RequiresSet && (!property.HasSetter || property.Fallible != required.SetterFallible) {
			return false
		}
		if required.RequiresSet && required.SetterFallible && !setterErrorContractSatisfied(property, a.interfaceSetterErrorContract(iface, required)) {
			return false
		}
	}
	for _, required := range iface.InterfaceEvents {
		event, ok := lookupEvent(typ, required.Name)
		if !ok || !sameConcreteType(event.Payload, required.Payload) {
			return false
		}
	}
	return true
}

func explicitInterfaceComparableParameters(parameters []FunctionParameter) []FunctionParameter {
	if len(parameters) > 0 && isSelfParameter(parameters[0]) {
		return parameters[1:]
	}
	return parameters
}

func isSelfParameter(param FunctionParameter) bool {
	return param.Name == "self"
}

func (a *Analyzer) analyzeImplBodies(program *ast.Program) {
	a.withProgramModules(program, func(stmt ast.Statement) {
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok {
			return
		}
		a.analyzeImplBody(impl)
	})
}

func (a *Analyzer) analyzeImplBody(stmt *ast.ImplStatement) {
	if !a.validImplStatements[stmt] {
		return
	}
	if a.shadowedUnitImpls[stmt] {
		a.analyzeUnitImplBody(stmt)
		return
	}
	target, ok := a.types[stmt.Target.Name]
	if !ok || (!target.Named && !a.isAllowedCoreBuiltinImpl(stmt.Target.Name, stmt.Target.Token)) {
		return
	}
	genericParams := a.implGenericParametersForTarget(stmt, target)

	for _, member := range stmt.Members {
		switch member := member.(type) {
		case *ast.FunctionDeclaration:
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.analyzeFunctionBodyNamed(member, stmt.Target.Name+"."+member.Name.Value)
				})
			})
		case *ast.InitDeclaration:
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.analyzeInitBody(stmt.Target.Name, member)
				})
			})
		case *ast.FreeDeclaration:
			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					a.analyzeFreeBody(stmt.Target.Name, member)
				})
			})
		case *ast.PropertyDeclaration:
			registeredProperty, ok := lookupPropertyByToken(target, member.Name.Value, member.Name.Token)
			if !ok || a.summaryPass && (member.Getter == nil || !mayHoldBorrow(registeredProperty.Type)) {
				continue
			}

			a.withImplScope(stmt, func() {
				a.withGenericTypeParameters(genericParams, func() {
					if a.summaryPass {
						a.analyzeGetterBody(target, member, registeredProperty.Type)
						return
					}
					a.analyzePropertyBody(target, member, registeredProperty.Type)
				})
			})
		}
	}
}

func (a *Analyzer) analyzeInitBody(targetName string, initializer *ast.InitDeclaration) {
	if initializer == nil {
		return
	}
	fn := &ast.FunctionDeclaration{
		Token:      initializer.Token,
		Name:       &ast.Identifier{Token: initializer.Token, Value: "init"},
		Parameters: initializer.Parameters,
		Body:       initializer.Body,
	}
	a.analyzeFunctionBodyInScope(fn, initFunctionName(targetName))
}

func blockReturnsErr(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.Statements {
		if statementReturnsErr(stmt) {
			return true
		}
	}
	return false
}

func statementReturnsErr(stmt ast.Statement) bool {
	switch stmt := stmt.(type) {
	case *ast.ReturnStatement:
		if stmt.Value == nil {
			return false
		}
		_, ok := stmt.Value.(*ast.ErrExpression)
		return ok
	case *ast.IfStatement:
		return blockReturnsErr(stmt.Consequence) || blockReturnsErr(stmt.Alternative)
	case *ast.SwitchStatement:
		for _, clause := range stmt.Cases {
			if clause != nil && blockReturnsErr(clause.Body) {
				return true
			}
		}
		return stmt.Default != nil && blockReturnsErr(stmt.Default.Body)
	case *ast.SelectStatement:
		for _, branch := range stmt.Branches {
			if branch != nil && blockReturnsErr(branch.Body) {
				return true
			}
		}
	case *ast.UnsafeStatement:
		return blockReturnsErr(stmt.Body)
	}
	return false
}

func (a *Analyzer) defineOrReuseStaticSymbol(name string, typ Type, mutable bool, token lexer.Token) bool {
	key := sourceTokenLocation(token)
	if a.predeclaredStatic[key] {
		symbol := a.symbols.get(name)
		symbol.Type = typ
		symbol.Mutable = mutable
		a.symbols.set(name, symbol)
		a.completionSymbols.set(name, symbol)
		return true
	}
	return a.defineSymbol(name, typ, mutable, token)
}

func (a *Analyzer) analyzeAddressedLetStatement(stmt *ast.LetStatement, declaredType Type) {
	if stmt.Type == nil {
		a.addErrorAtToken(stmt.AddressToken, "@address requires an explicit register type")
		return
	}
	if declaredType.Kind != RegisterType {
		a.addErrorAtToken(stmt.Type.Token, "@address requires register type, got %s", typeDisplayName(declaredType))
		return
	}
	if stmt.Value != nil {
		a.addErrorAtToken(expressionToken(stmt.Value), "addressed register %s cannot have initializer", stmt.Name.Value)
	}

	endpoint, bound := a.resolveAddressEndpoint(stmt)

	symbol := a.symbols.get(stmt.Name.Value)
	// MD-077 § 4(7): the binding denotes the software instance of T.
	a.requireHardwareImpl(declaredType, stmt.Type.Token)
	symbol.Type = hardwareInstanceType(declaredType)
	symbol.Addressed = true
	symbol.Volatile = true
	if bound {
		symbol.Address = endpoint.Identity.Module.String() + "::" + endpoint.Identity.Name
		a.recordHardwareBinding(stmt, declaredType, endpoint)
	}
	// Fixed placement is orthogonal to storage origin. A platform-owned
	// hardware region remains Unknown until a target contract proves more.
	symbol.Storage = StorageOriginUnknown
	symbol.AddressStability = AddressStabilityFixed
	a.symbols.set(stmt.Name.Value, symbol)
	a.assigned[stmt.Name.Value] = true
}

// analyzeAssignmentStatement validates and commits assignment, retaining
// success-only cleanup facts before destination availability is reset.
// Rules: rules/memory/copy_move.md — §§12.1–12.3;
// rules/memory/destruction.md — §6.1(2–3), §13.
func (a *Analyzer) analyzeAssignmentStatement(stmt *ast.AssignmentStatement, allowFallible bool) {
	delete(a.resolvedDecimalOperatorPlans, stmt)
	delete(a.resolvedDecimalMemberPlans, stmt)
	errorsBefore := len(a.errors)
	// Assertion facts retain independent binding versions; older bounds/state
	// consumers still use the conservative assignment epoch.
	// Rules: rules/errors/panic.md — §15.6, §15.8; rules/memory/borrowing.md — mutation authority.
	defer func() {
		a.finishDecimalAssignmentPlans(stmt, len(a.errors) == errorsBefore)
		a.arrayIndexMutationEpoch++
		a.invalidateAssignmentProofFacts(stmt)
		if len(a.errors) == errorsBefore {
			a.recordAssignedVariant(stmt)
			a.storeCallables(stmt)
			// lambda-functions.md § 25: storing a closure into a place that
			// outlives the frame is an escape that may allocate.
			if (stmt.Operator == "=" || stmt.Operator == "<-") && a.placeOutlivesFrame(stmt.Target) {
				a.recordCallableEnvironmentEscape(stmt.Value, stmt.Token)
			}
		}
	}()
	a.recordReferenceWriteUse(stmt.Target)
	a.recordDeferPlaceExpression(stmt.Target)
	if a.assignmentReplacesIteratedCollection(stmt) {
		return
	}
	if dereference, ok := dereferenceExpression(stmt.Target); ok {
		a.analyzeDereferenceAssignmentStatement(stmt, dereference, allowFallible)
		return
	}
	if member, ok := stmt.Target.(*ast.MemberExpression); ok {
		a.analyzeMemberAssignmentStatement(stmt, member, allowFallible)
		return
	}
	if index, ok := stmt.Target.(*ast.IndexExpression); ok {
		a.analyzeIndexAssignmentStatement(stmt, index, allowFallible)
		return
	}

	target, ok := stmt.Target.(*ast.Identifier)
	if !ok {
		a.addErrorAtToken(expressionToken(stmt.Target), "invalid assignment target")
		return
	}

	symbol, ok := a.symbols.lookup(target.Value)
	if !ok {
		if !a.reportStaticSelf(target.Token, target.Value) {
			a.addErrorAtToken(target.Token, "undefined variable %s", target.Value)
		}
		return
	}
	a.bindDefinition(target.Token, symbol.Token)
	a.recordDeferCapture(target.Value, symbol, target.Token)
	a.recordImplicitReceiverUse(target, symbol)

	property, propertyOK := a.lookupCurrentImplProperty(target.Value)
	if propertyOK && !property.HasSetter {
		a.addErrorAtToken(target.Token, "property %s has no setter", target.Value)
		return
	}
	if propertyOK && stmt.Operator != "=" && !property.HasGetter {
		a.addErrorAtToken(target.Token, "property %s has no getter and cannot be used with %s", target.Value, stmt.Operator)
		return
	}
	if symbol.RegisterAccess != "" {
		field := RegisterField{Name: target.Value, Access: symbol.RegisterAccess}
		if !a.validateRegisterFieldWrite(field, RegisterRootImplReceiver, stmt.Operator, target.Token) {
			return
		}
	}
	if symbol.Type.Kind == ReferenceType && stmt.Operator != "=" && stmt.Ownership != ast.OwnershipMove {
		// MD-063 § 6(2): a compound operator on a holder targets the
		// reference, not its referent.
		a.addErrorAtToken(target.Token, "compound assignment %s targets reference holder %s of type %s, not its referent; %s", stmt.Operator, target.Value, typeDisplayName(symbol.Type), referenceHolderAssignmentHelp(target.Value))
		return
	}
	if !symbol.Mutable {
		a.reportImmutableVariableAssignment(target.Token, target.Value)
		return
	}
	if propertyOK && property.Fallible && !allowFallible {
		a.addErrorAtToken(target.Token, "assigning fallible property %s requires try", target.Value)
		return
	}
	if propertyOK && property.Fallible && property.Error != nil && stmt.Operator != "=" && hasContracts(property.Type) {
		a.addErrorAtToken(target.Token, "compound %s on fallible property %s of constrained type %s would mix ContractError with %s; compute the new value with a checked %s conversion first, then assign it", stmt.Operator, target.Value, typeDisplayName(property.Type), typeDisplayName(*property.Error), typeDisplayName(property.Type))
		return
	}
	// rules/memory/borrowing.txt: rebinding a mutable reference holder replaces
	// its borrowed authority; it does not mutate the referent. Release the old
	// holder edge before creating the replacement borrow, but restore it if the
	// assignment fails before commit.
	rebindingReference := stmt.Operator == "=" && (symbol.Type.Kind == ReferenceType || symbol.Type.Kind == StringViewType)
	previousBorrows := map[string][]borrowRecord(nil)
	referenceRebindCommitted := false
	if rebindingReference {
		if place, ok := a.rootPlace(symbol.Name); ok && a.checkDeferredReferenceHolderUsePlace(place, target.Token, "replace") {
			return
		}
		previousBorrows = copyBorrows(a.borrows)
		a.endBorrowsHeldBy(symbol.Name)
		defer func() {
			if !referenceRebindCommitted {
				a.borrows = previousBorrows
			}
		}()
	} else if a.checkAssignedMutation(stmt, symbol.Type, func() bool { return a.checkBorrowedMutation(target.Value, target.Token) }) {
		return
	}

	if hasContracts(symbol.Type) && !allowFallible && stmt.Operator != "=" {
		a.recordCompoundContractEffect(target.Token, target.Value, symbol.Type)
	}
	if !a.validateMoveAssignmentTarget(stmt) {
		return
	}

	exprType, _ := a.inferExpressionWithExpected(stmt.Value, assignedOperandType(stmt, symbol.Type))
	if exprType.Kind == InvalidType {
		return
	}
	if field, implicit := a.implicitRegisterFieldOf(target, symbol); implicit && stmt.Operator == "=" {
		if a.checkImplicitRegisterFieldWrite(stmt, field, exprType) {
			a.recordRegisterWriteTarget(target, stmt)
			a.assigned[symbol.Name] = true
			delete(a.constInts, symbol.Name)
		}
		return
	}
	if a.checkAssignmentEscapesMatchPayload(stmt.Target, stmt.Value) {
		return
	}
	if a.checkStorageDomainStore(stmt.Target, symbol.Type, stmt.Value, exprType) {
		return
	}
	member, receiverField := a.receiverMember(stmt.Target)
	if receiverField && a.checkAssignmentEscapesLocalReference(member, stmt.Value) {
		return
	}

	if rebindingReference && exprType.Kind != ReferenceType && symbol.Type.Element != nil && sameConcreteType(*symbol.Type.Element, exprType) {
		// MD-063 § 15(1): `r = value` rebinds the holder and never writes
		// through it.
		a.addErrorAtToken(expressionToken(stmt.Value), "cannot assign %s to reference holder %s of type %s; %s", typeDisplayName(exprType), target.Value, typeDisplayName(symbol.Type), referenceHolderAssignmentHelp(target.Value))
		return
	}
	assignmentType := exprType
	if stmt.Operator != "=" {
		var valid bool
		if !a.checkCompoundOperandFamily(stmt.Operator, symbol.Type, exprType, stmt.Value) {
			return
		}
		assignmentType, valid = a.inferCompoundAssignmentType(stmt.Operator, symbol.Type, exprType, stmt.Value)
		if !valid {
			return
		}
		a.recordResolvedCompoundAssignment(stmt, symbol.Type, exprType)
	}

	if a.checkIntegerAssignmentRange(symbol, stmt) {
		return
	}
	if a.checkStringLiteralContracts(symbol.Type, stmt.Value) {
		return
	}

	if a.checkInitializerType(symbol.Type, assignmentType, stmt.Value) {
		referenceOrigin, hasReferenceOrigin := a.localReferenceOriginForTransfer(stmt.Value)
		if !a.validateAssignmentOwnership(stmt) {
			return
		}
		if propertyOK {
			a.recordResolvedPropertyWrite(stmt.Target, a.types[a.currentImplTarget], property, stmt.Operator)
		}
		cleanupAssignment := a.prepareOwnedCleanupAssignment(stmt, errorsBefore)
		a.applyAssignmentOwnership(stmt)
		a.commitInitializerField(stmt)
		a.updateAssignedConstInt(symbol.Name, stmt)
		a.assigned[symbol.Name] = true
		a.clearRootPlaceState(symbol.Name)
		if isCloseTrackedResourceType(symbol.Type) {
			delete(a.closedResources, symbol.Name)
		}
		a.endBorrowsHeldBy(symbol.Name)
		a.bindBorrowHoldersFromExpression(stmt.Value, symbol.Name)
		referenceRebindCommitted = true
		if typeCarriesReferenceOrigin(symbol.Type) && typeCarriesReferenceOrigin(exprType) {
			symbol.Type = referenceTypeWithOrigin(symbol.Type, exprType)
			a.symbols.set(symbol.Name, symbol)
		}
		delete(a.localRefContainers, symbol.Name)
		a.markLocalRefContainerFromValue(symbol.Name, stmt.Value)
		if hasReferenceOrigin {
			a.localRefContainers[symbol.Name] = referenceOrigin
		}
		if receiverField && (stmt.Operator == "=" || stmt.Operator == "<-") {
			a.updateContainedOriginsForAssignment(member, stmt.Value)
		}
		a.recordBoundCallableIdentity(symbol.Name, stmt.Value)
		a.logNestedCallableWrite(symbol.Name)
		a.recordOwnedCleanupAssignment(stmt, cleanupAssignment, errorsBefore)
	}
}

// applyLetOwnership retains arena and mutex-guard provenance before committing
// the validated source transfer.
// Rules: rules/memory/copy_move.md — §10; rules/concurrency/mutex.md — §§28,42–43.
func (a *Analyzer) applyLetOwnership(stmt *ast.LetStatement) {
	if stmt == nil {
		return
	}
	a.bindMutexAcquisition(stmt.Name.Value, stmt.Value)
	a.bindArenaDomainFromExpression(stmt.Name.Value, stmt.Value)
	a.holdMovedArenas(stmt.Name.Value, stmt.Value, true)
	a.bindSpawnArenaRetention(stmt.Name.Value, stmt.Value)
	if spawn := unwrapSpawn(stmt.Value); spawn != nil {
		a.bindSpawnBorrows(stmt.Name.Value, spawn)
	}
	a.bindPreparedOwnerDomain(stmt.Name.Value, stmt.Value, stmt.Mutable)
	if stmt.Ownership == ast.OwnershipMove {
		a.markExplicitMoveSource(stmt.Value)
	} else {
		a.markMoveSource(stmt.Value)
	}
	a.leaveMovedArenas(stmt.Value)
}

func (a *Analyzer) validateMoveAssignmentTarget(stmt *ast.AssignmentStatement) bool {
	if stmt == nil || stmt.Ownership != ast.OwnershipMove {
		return true
	}
	source, ok := a.resolvePlace(stmt.Value)
	if !ok {
		return true
	}
	destination, ok := a.resolvePlace(stmt.Target)
	if !ok {
		return true
	}
	if !placesMayOverlap(destination, source) {
		return true
	}
	a.reportOverlappingTransfer(expressionToken(stmt.Value), nil, "The destination overlaps the moved source, so the move would empty its own target: move into a different Place, or move the part out into a local first.", "cannot move value %s into itself", source.String())
	return false
}

// applyAssignmentOwnership replaces resource provenance and commits a validated
// assignment transfer, preserving the acquisition of a moved guard.
// Rules: rules/memory/copy_move.md — §12; rules/concurrency/mutex.md — §§28,42–43,46.
func (a *Analyzer) applyAssignmentOwnership(stmt *ast.AssignmentStatement) {
	if stmt == nil {
		return
	}
	a.invalidateMutexAcquisitionsForWrite(stmt.Target)
	a.noteReplacedValue(stmt)
	if place, ok := a.resolvePlace(stmt.Target); ok {
		a.noteLambdaEnvironmentWrite(place, expressionToken(stmt.Target))
	}
	if target, ok := stmt.Target.(*ast.Identifier); ok {
		a.bindMutexAcquisition(target.Value, stmt.Value)
		a.replaceArenaOwner(target, stmt.Value)
	} else {
		a.storeArenas(stmt.Target, stmt.Value, stmt.Token)
	}
	if target, ok := stmt.Target.(*ast.Identifier); ok {
		// A reassigned binding loses any proven reservation domain.
		a.bindPreparedOwnerDomain(target.Value, stmt.Value, true)
	}
	if place, ok := a.resolvePlace(stmt.Target); ok {
		if root, bound := a.symbols.lookup(place.Root); bound {
			if valueType, typed := a.expressionTypes[stmt.Value]; typed {
				a.rejectOwnerCarrierEscape(stmt.Value, valueType, "the value stored into "+place.String(), &root.Token, stmt.Token)
			}
		}
	}
	if stmt.Ownership == ast.OwnershipMove {
		a.markExplicitMoveSource(stmt.Value)
	} else {
		a.markMoveSource(stmt.Value)
	}
	a.leaveMovedArenas(stmt.Value)
}

func directNonCopyableField(typ Type) (string, Type, bool) {
	for _, field := range typ.Fields {
		if CopyClassificationOf(field.Type) == CopyNonCopyable {
			return field.Name, field.Type, true
		}
	}
	return "", Type{}, false
}

func nonCopyableCause(typ Type) string {
	if typ.ExplicitlyNonCopyable {
		if typ.NoCopyPolicyOrigin != "" && typ.NoCopyPolicyOrigin != typ.Name {
			return fmt.Sprintf("underlying nominal type %s explicitly forbids implicit copy through @noCopy", typ.NoCopyPolicyOrigin)
		}
		return fmt.Sprintf("%s explicitly forbids implicit copy through @noCopy", typeDisplayName(typ))
	}
	if fieldName, fieldType, ok := directNonCopyableField(typ); ok {
		if fieldType.ExplicitlyNonCopyable {
			return fmt.Sprintf("field %s has type %s, which explicitly forbids implicit copy through @noCopy", fieldName, typeDisplayName(fieldType))
		}
		return fmt.Sprintf("field %s has non-copyable type %s", fieldName, typeDisplayName(fieldType))
	}
	if compilerKnownNonCopyable(typ) {
		return fmt.Sprintf("%s is compiler-known non-copyable", typeDisplayName(typ))
	}
	return "its type is non-copyable"
}

func compilerKnownNonCopyable(typ Type) bool {
	if typ.Kind != StructType {
		return false
	}
	switch typ.Name {
	case "Mutex", "Atomic", "ThreadLocal", "Event", "EventStorage", "ChannelOptions", "SenderID":
		return true
	default:
		return false
	}
}

func (a *Analyzer) registerBorrowFromReturnedOrigin(holder string, origin localReferenceOrigin, token lexer.Token) {
	if origin.Unknown {
		return
	}
	kind := sharedBorrow
	if origin.Mutable {
		kind = mutableBorrow
	}
	for _, place := range localOriginPlaces(origin) {
		for _, alternative := range placeOriginAlternatives(place) {
			a.borrows[alternative.Root] = append(a.borrows[alternative.Root], borrowRecord{
				Root: alternative.Root, Place: alternative, Holder: holder, Kind: kind, Token: token,
			})
		}
	}
	for _, child := range origin.Contained {
		a.registerBorrowFromReturnedOrigin(holder, child, token)
	}
}

func (a *Analyzer) transferBorrowHolderFromExpression(expr ast.Expression, holder string) {
	ident, ok := expr.(*ast.Identifier)
	if !ok || holder == "" || ident.Value == holder {
		return
	}
	symbol, ok := a.symbols.lookup(ident.Value)
	if !ok {
		return
	}
	if !typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.Name != "Arena" {
		a.shareAggregateBorrows(ident.Value, holder)
		return
	}
	if !MoveOnly(symbol.Type) || symbol.Type.Kind != ReferenceType && symbol.Type.Name != "Arena" {
		return
	}
	a.transferBorrowHolder(ident.Value, holder)
}

func (a *Analyzer) registerBorrow(holder string, expr *ast.RefExpression) {
	if holder == "" || expr == nil {
		return
	}
	place, ok := a.borrowedPlace(expr.Value)
	if !ok {
		return
	}
	kind := sharedBorrow
	if expr.Mutable {
		kind = mutableBorrow
	}
	a.noteBorrowHolder(expr.Token, holder)
	for _, alternative := range placeOriginAlternatives(place) {
		root := alternative.Root
		a.borrows[root] = append(a.borrows[root], borrowRecord{
			Root:   root,
			Place:  alternative,
			Holder: holder,
			Kind:   kind,
			Token:  expr.Token,
		})
	}
}

func (a *Analyzer) transferBorrowHolder(from string, to string) {
	for root, records := range a.borrows {
		for i := range records {
			if records[i].Holder == from {
				records[i].Holder = to
			}
		}
		a.borrows[root] = records
	}
	if origin, ok := a.localRefContainers[from]; ok {
		a.localRefContainers[to] = cloneLocalReferenceOrigin(origin)
		delete(a.localRefContainers, from)
	}
}

func (a *Analyzer) updateReferenceSymbolOrigin(name string, typ Type) {
	if !typeCarriesReferenceOrigin(typ) {
		return
	}
	symbol, ok := a.symbols.lookup(name)
	if !ok {
		return
	}
	symbol.Type = typ
	a.symbols.set(name, symbol)
}

// variadicPackSymbol identifies a callee-local pack binding for the pack
// escape restrictions in rules/declarations/functions.md sections 32 and 34.
func (a *Analyzer) variadicPackSymbol(name string) bool {
	symbol, ok := a.symbols.lookup(name)
	return ok && variadicPackValue(symbol.Type)
}

// variadicPackElementExpression traces projections rooted at a pack so the
// no-element-move rule in rules/declarations/functions.md section 34 applies
// to both an indexed element and a field projected from that element.
func (a *Analyzer) variadicPackElementExpression(expr ast.Expression) bool {
	switch value := expr.(type) {
	case *ast.IndexExpression:
		if identifier, ok := value.Left.(*ast.Identifier); ok {
			return a.variadicPackSymbol(identifier.Value)
		}
		return a.variadicPackElementExpression(value.Left)
	case *ast.MemberExpression:
		return a.variadicPackElementExpression(value.Object)
	default:
		return false
	}
}

func variadicPackValue(typ Type) bool {
	typ = dereferenceType(typ)
	return typ.Kind == VariadicPackType
}

func borrowRootName(expr ast.Expression) (string, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, true
	case *ast.MemberExpression:
		return borrowRootName(expr.Object)
	case *ast.IndexExpression:
		return borrowRootName(expr.Left)
	case *ast.SliceExpression:
		return borrowRootName(expr.Left)
	default:
		return "", false
	}
}

func (a *Analyzer) analyzeMemberAssignmentStatement(stmt *ast.AssignmentStatement, member *ast.MemberExpression, allowFallible bool) {
	// rules/declarations/properties.md, Assignment; correction12.md. Property
	// metadata must be resolved without performing a getter read so write-only
	// properties remain valid targets of simple assignment.
	property, staticProperty := a.lookupStaticPropertyOnMember(member)
	propertyOK := staticProperty
	staticSymbol, staticSymbolOK := a.lookupStaticSymbolOnMember(member)
	if !propertyOK && !staticSymbolOK {
		property, propertyOK = a.lookupPropertyOnMember(member)
	}
	var targetType Type
	registerField := RegisterField{}
	registerFieldOK := false
	decimalScale := false
	if propertyOK {
		if property.Type.Kind == InvalidType {
			return
		}
		targetType = property.Type
		a.bindDefinition(member.Property.Token, property.Token)
	} else if staticSymbolOK {
		targetType = staticSymbol.Type
		a.bindDefinition(member.Property.Token, staticSymbol.Token)
	} else {
		objectType, _ := a.inferPlaceBase(member.Object)
		if a.rejectHardwareFieldAccess(member, objectType) {
			return
		}
		registerField, registerFieldOK = lookupRegisterFieldInfo(objectType, member.Property.Value)
		if registerFieldOK {
			targetType = registerField.Type
			a.bindDefinition(member.Property.Token, registerField.Token)
			a.recordRegisterField(member, objectType)
			a.recordRegisterWriteTarget(member, stmt)
		} else if decimalScaleMember(objectType, member) {
			if !a.checkDecimalScaleWrite(stmt, member, objectType, allowFallible) {
				return
			}
			targetType, decimalScale = builtinType("int32"), true
			a.recordDecimalScaleSetterPlan(stmt, member, objectType)
		} else if a.rejectCompilerKnownPropertyWrite(objectType, member) {
			return
		} else {
			var ok bool
			targetType, ok = a.inferMemberExpression(member)
			if !ok {
				return
			}
		}
	}

	if symbol, ok := a.symbolForMemberObject(member.Object); ok {
		symbolType := dereferenceType(symbol.Type)
		if symbolType.Kind == RegisterType && !a.canWriteThroughSymbol(symbol) {
			if symbol.Addressed {
				a.addErrorAtToken(member.Property.Token, "cannot assign to field %s on read-only addressed register %s", member.Property.Value, symbol.Name)
			} else {
				a.addErrorAtToken(member.Property.Token, "cannot assign to field %s through read-only receiver %s", member.Property.Value, symbol.Name)
			}
			return
		}
	}
	if propertyOK && !property.HasSetter {
		a.addErrorAtToken(member.Property.Token, "property %s has no setter", member.Property.Value)
		return
	}
	if staticSymbolOK && !staticSymbol.Mutable {
		a.addErrorAtToken(member.Property.Token, "cannot assign to immutable static storage %s", staticSymbol.Name)
		return
	}
	if propertyOK && stmt.Operator != "=" && !property.HasGetter {
		a.addErrorAtToken(member.Property.Token, "property %s has no getter and cannot be used with %s", member.Property.Value, stmt.Operator)
		return
	}
	if registerFieldOK && !a.validateRegisterFieldWrite(registerField, a.registerRootKind(member.Object), stmt.Operator, member.Property.Token) {
		return
	}
	if registerFieldOK && !a.validateRegisterFieldWriteAncestors(member.Object, member.Property.Token) {
		return
	}
	place, placeOK := Place{}, false
	if !staticProperty && !staticSymbolOK && !decimalScale {
		place, placeOK = a.resolvePlace(member)
	}
	if placeOK && !place.Mutable {
		a.reportImmutablePlaceAssignment(member.Property.Token, place)
		return
	}
	if !placeOK && !staticProperty && !staticSymbolOK {
		if root, reference, viaValue := a.referenceValueRoot(member.Object); viaValue && !reference.ReferenceMutable {
			a.reportSharedReferenceWrite(member.Property.Token, root, reference)
			return
		}
	}

	if propertyOK {
		if property.Fallible && !allowFallible {
			a.addErrorAtToken(member.Property.Token, "assigning fallible property %s requires try", member.Property.Value)
			return
		}
		if placeOK {
			// The setter borrows what its accessors can touch of the receiver,
			// through the reference that names it when there is one
			// (properties.md § 5; borrowing.md § 13.3(2)).
			receiver, ok := a.resolvePlace(member.Object)
			if !ok {
				receiver, ok = a.rootPlace(place.Root)
			}
			receiver = appendPlaceProjection(receiver, PlaceProjection{Kind: PlaceProperty, Name: property.Name, Overlapping: a.overlappingReceiver(member.Object), touched: touchedFields(property), Token: member.Property.Token})
			if ok && a.checkBorrowedMutationPlace(receiver, member.Property.Token) {
				return
			}
		}
	} else if placeOK && a.checkAssignedMutation(stmt, targetType, func() bool { return a.checkBorrowedMutationPlace(place, member.Property.Token) }) {
		return
	}
	// contracts.md § 12(2)-(3): the result of a compound update of a
	// constrained field or property is a runtime value checked against the
	// contracts: under try it fails with ContractError, without try it panics
	// with ContractFailure and reports A2011, exactly like a local.
	if contracted := hasContracts(targetType) && !registerFieldOK && !decimalScale; contracted {
		if stmt.Operator != "=" && propertyOK && property.Fallible {
			a.addErrorAtToken(member.Property.Token, "compound %s on fallible property %s of constrained type %s would mix ContractError with %s; compute the new value with a checked %s conversion first, then assign it", stmt.Operator, member.Property.Value, typeDisplayName(targetType), typeDisplayName(*property.Error), typeDisplayName(targetType))
			return
		}
		if allowFallible && !(propertyOK && property.Fallible) {
			a.markContractedTryTarget(stmt)
		} else if stmt.Operator != "=" && !allowFallible {
			a.recordCompoundContractEffect(member.Property.Token, member.String(), targetType)
		}
	}

	valueType, _ := a.inferExpressionWithExpected(stmt.Value, assignedOperandType(stmt, targetType))
	if valueType.Kind == InvalidType {
		return
	}
	if a.checkStorageDomainStore(stmt.Target, targetType, stmt.Value, valueType) {
		return
	}
	if a.checkAssignmentEscapesLocalReference(stmt.Target, stmt.Value) {
		return
	}
	if !a.validateMoveAssignmentTarget(stmt) {
		return
	}
	// A borrowing closure stored into a field of a local owner makes that
	// owner the holder of its capture borrows, as a struct literal does
	// (lambda-functions.md §§ 20, 23).
	if lambda, isLambda := stmt.Value.(*ast.LambdaExpression); isLambda && stmt.Operator == "=" {
		if root, rooted := borrowRootName(stmt.Target); rooted {
			a.registerLambdaBorrowCaptures(root, lambda)
		}
	}

	if !staticProperty && !staticSymbolOK && stmt.Operator == "=" && a.isRegisterBitField(member) && a.isZeroOrOneIntegerConstant(stmt.Value) {
		if value, constant := a.integerConstantValue(stmt.Value); constant {
			a.recordRegisterWrite(stmt, ResolvedRegisterWriteProof{Basis: RegisterWriteConstant, Low: value, High: new(big.Int).Set(value)})
		}
		return
	}
	registerWrite := false
	if !staticProperty && !staticSymbolOK {
		if field, ok := a.registerValueField(member); ok {
			if !a.checkRegisterFieldWrite(stmt, field, valueType) {
				return
			}
			registerWrite = true
		}
	}

	if !staticProperty && !staticSymbolOK && !propertyOK && isIntegerType(valueType) && !a.checkBitfieldAssignment(stmt, valueType) {
		return
	}

	if !registerWrite && stmt.Operator == "=" && a.checkCompileTimeContractExpression(targetType, stmt.Value) {
		return
	}

	assignmentType := valueType
	if stmt.Operator != "=" {
		var valid bool
		if !registerWrite && !registerFieldOK && !a.checkCompoundOperandFamily(stmt.Operator, targetType, valueType, stmt.Value) {
			return
		}
		assignmentType, valid = a.inferCompoundAssignmentType(stmt.Operator, targetType, valueType, stmt.Value)
		if !valid {
			return
		}
		a.recordResolvedCompoundAssignment(stmt, targetType, valueType)
	}

	if !registerWrite && a.rejectImplicitBorrow(targetType, assignmentType, stmt.Value) {
		return
	}
	if !registerWrite && !a.canInitialize(targetType, assignmentType, stmt.Value) {
		a.addTypeMismatchError(expressionToken(stmt.Value), targetType, assignmentType, stmt.Value, "cannot assign %s to %s", typeDisplayName(valueType), typeDisplayName(targetType))
		return
	}
	if registerFieldOK && !registerWrite {
		a.recordRegisterWrite(stmt, ResolvedRegisterWriteProof{Basis: RegisterWriteTyped})
	}
	if !a.validateAssignmentOwnership(stmt) {
		return
	}
	if propertyOK {
		a.recordResolvedPropertyWrite(stmt.Target, a.propertyOwnerForMember(member, staticProperty), property, stmt.Operator)
	}
	a.applyAssignmentOwnership(stmt)
	// `p.f <- v` replaces the field like `p.f = v` with an explicit move.
	replacement := stmt.Operator == "=" || stmt.Operator == "<-"
	if replacement && !propertyOK && !staticSymbolOK {
		a.storeInAggregate(member, stmt.Value)
	}
	if placeOK {
		if replacement {
			a.recordOwnedFieldAssignment(stmt, place)
		}
		a.commitInitializerField(stmt)
		a.markPlaceAvailable(place)
	}
}

// validateRegisterFieldWrite enforces the direct frontend access rules from
// rules/declarations/registers.md. Special write lowering remains a later
// Semantic IR/backend responsibility, but unsafe read-modify-write syntax is
// rejected here rather than losing the field contract.
//
// A specialized field of a software register is ordinary bits (owner decision
// 2026-10-23, registers.md § 11.7), so the compound-assignment restriction
// applies only on hardware; inside a register impl it makes the member
// software-only.
func (a *Analyzer) validateRegisterFieldWrite(field RegisterField, root RegisterRootKind, operator string, token lexer.Token) bool {
	switch field.Access {
	case RegisterReadOnly:
		a.addErrorAtToken(token, "register field %s is read-only and cannot be written", field.Name)
		return false
	case RegisterWriteOnly:
		if operator != "=" {
			a.addErrorAtToken(token, "write-only register field %s cannot be used with %s because compound assignment reads the field", field.Name, operator)
			return false
		}
	case RegisterWriteOneClear, RegisterWriteOneSet, RegisterWriteOneToggle,
		RegisterWriteZeroClear, RegisterWriteZeroSet, RegisterWriteZeroToggle,
		RegisterReadClear, RegisterReadSet:
		if operator != "=" {
			switch root {
			case RegisterRootDetached:
			case RegisterRootImplReceiver:
				a.markSoftwareOnlyMember(token, "uses compound assignment on "+string(field.Access)+" register field "+field.Name)
			default:
				a.addErrorAtToken(token, "register field %s with %s semantics cannot use compound assignment", field.Name, field.Access)
				return false
			}
		}
	}
	if field.Type.Kind == RegisterType {
		if path, access, special := nestedRegisterSpecialAccess(field.Type, field.Name); special {
			a.addErrorAtToken(token, "cannot write whole nested register field %s because contained field %s has %s semantics", field.Name, path, access)
			return false
		}
	}
	return true
}

// validateRegisterFieldWriteAncestors preserves access semantics on every
// nominal projection in Outer.Inner.Field, not merely on the final field. The
// qualified name of a static is the root of the path, not a projection.
// Rules: rules/declarations/registers.md — §§ 10-11;
// rules/declarations/static.md — § 8.
func (a *Analyzer) validateRegisterFieldWriteAncestors(expression ast.Expression, token lexer.Token) bool {
	member, ok := expression.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return true
	}
	if _, static := a.lookupStaticSymbolOnMember(member); static {
		return true
	}
	if !a.validateRegisterFieldWriteAncestors(member.Object, token) {
		return false
	}
	objectType, _ := a.inferPlaceBase(member.Object)
	field, ok := lookupRegisterFieldInfo(objectType, member.Property.Value)
	if !ok || field.Access == "" || field.Access == RegisterReadWrite {
		return true
	}
	a.addErrorAtToken(token, "cannot write through nested register field %s with %s semantics", member.Property.Value, field.Access)
	return false
}

// nestedRegisterSpecialAccess walks the retained nominal layout rather than
// flattening it. Whole-field writes are rejected when they would erase an
// inner access contract; direct writes to ordinary nested fields remain legal.
func nestedRegisterSpecialAccess(register Type, prefix string) (string, RegisterFieldAccess, bool) {
	for _, field := range register.RegisterFields {
		path := prefix + "." + field.Name
		if field.Access != "" && field.Access != RegisterReadWrite {
			return path, field.Access, true
		}
		if field.Type.Kind == RegisterType {
			if nestedPath, access, ok := nestedRegisterSpecialAccess(field.Type, path); ok {
				return nestedPath, access, true
			}
		}
	}
	return "", "", false
}

func (a *Analyzer) isRegisterBitField(member *ast.MemberExpression) bool {
	if member == nil || member.Property == nil {
		return false
	}
	objectType, _ := a.inferPlaceBase(member.Object)
	if objectType.Kind == InvalidType {
		return false
	}
	objectType = dereferenceType(objectType)
	if objectType.Kind != RegisterType {
		return false
	}
	for _, field := range objectType.RegisterFields {
		if field.Name == member.Property.Value {
			return field.Width == 1
		}
	}
	return false
}

func (a *Analyzer) isZeroOrOneIntegerConstant(expr ast.Expression) bool {
	value, ok := a.integerConstantValue(expr)
	return ok && (value.Sign() == 0 || value.Cmp(big.NewInt(1)) == 0)
}

func (a *Analyzer) resolveType(ref *ast.TypeReference) (Type, bool) {
	behindAddress := a.resolvingReferent
	a.resolvingReferent = false
	typ, ok := a.resolveTypeReference(ref)
	if ok && typ.ForeignIncomplete && !behindAddress {
		a.reportIncompleteForeignType(ref.Token, typ, "needs its size here")
		return Type{Kind: InvalidType}, false
	}
	if ok {
		typ = a.withCustomFree(typ)
		a.recordAtomicTypeReference(ref, typ)
		a.recordSourceTypeReference(ref, typ)
	}
	return typ, ok
}

func (a *Analyzer) validateCompilerKnownGenericType(token lexer.Token, typ *Type) bool {
	if typ != nil && !a.validateOwnerPayloadTypes(token, *typ) {
		return false
	}
	if typ == nil {
		return false
	}
	switch typ.Name {
	case "list":
		if typ.Declared {
			return true
		}
		return a.validateCompilerKnownTypeArity(token, *typ, 1, 0, 1)
	case "map":
		if typ.Declared {
			return true
		}
		return a.validateCompilerKnownTypeArity(token, *typ, 2, 0, 1)
	case "set":
		if typ.Declared {
			return true
		}
		return a.validateCompilerKnownTypeArity(token, *typ, 1, 0, 1)
	case "vector":
		if typ.Declared {
			return true
		}
		return a.validateShapedStaticType(token, typ, 1, 1)
	case "matrix":
		if typ.Declared {
			return true
		}
		return a.validateShapedStaticType(token, typ, 2, 2)
	case "tensor":
		if typ.Declared {
			return true
		}
		return a.validateTensorType(token, typ)
	case "tensor_view":
		if typ.Declared {
			return true
		}
		return a.validateShapedStaticType(token, typ, 1, 1)
	case "Shape", "Strides", "TensorLayout", "Axes", "AxisList":
		if typ.Declared {
			return true
		}
		return a.validateCompilerKnownTypeArity(token, *typ, 0, 1, 1)
	case "HardwareInstance":
		// MD-077 § 4(6): the instance type of a hardware-bound register.
		if len(typ.TypeArgs) != 1 {
			return false
		}
		if typ.TypeArgs[0].Kind != RegisterType {
			a.addErrorAtToken(token, "HardwareInstance[T] requires a register type, got %s", typeDisplayName(typ.TypeArgs[0]))
			return false
		}
	case "Atomic":
		if len(typ.TypeArgs) != 1 {
			return false
		}
		if !atomicElementTypeSupported(typ.TypeArgs[0]) {
			a.addErrorAtToken(token, "type %s is not supported by Atomic", typeDisplayName(typ.TypeArgs[0]))
			return false
		}
	case "Task",
		"TaskOutcome",
		"Thread",
		"ThreadObserver",
		"ThreadLocal",
		"Mutex",
		"MutexGuard",
		"CompareExchangeResult",
		"Event",
		"EventStorage",
		"Channel",
		"Sender",
		"Receiver",
		"MessageTicket",
		"ChannelSendResult",
		"ChannelTrySendResult",
		"ChannelTryReceiveResult",
		"ChannelRevocableSendResult",
		"ChannelRevokeResult":
		if len(typ.TypeArgs) != 1 {
			return false
		}
		if (typ.Name == "Event" || typ.Name == "EventStorage") && typ.EventCapacitySet && typ.EventCapacity <= 0 {
			a.addErrorAtToken(token, "event capacity must be greater than zero")
			return false
		}
		if typ.Name == "EventStorage" && !typ.EventCapacitySet {
			a.addErrorAtToken(token, "EventStorage requires explicit capacity")
			return false
		}
		return true
	}
	return true
}

// validateVoidTypeArguments permits void only in canonical pointer, result and
// execution-completion positions, including declared wrappers of those families.
// Rules: rules/types/types.md — void; rules/concurrency/tasks.md — §§3(3), 12(9), 16(11); rules/concurrency/threads.md — completion handles.
func (a *Analyzer) validateVoidTypeArguments(token lexer.Token, typ Type) bool {
	representation := a.namedRepresentation(typ)
	for index, argument := range typ.TypeArgs {
		if argument.Kind != VoidType {
			continue
		}
		if typ.Kind == RawPtrType || typ.Kind == ResultType && index == 0 {
			continue
		}
		// rules/concurrency/tasks.md sections 3(3), 12(9), and 16(11), plus
		// rules/concurrency/threads.md: execution handles and task outcomes may
		// carry void. This denotes completion without a value, not stored void.
		if index == 0 && (representation.Name == "Task" || representation.Name == "TaskOutcome" || representation.Name == "Thread" || representation.Name == "ThreadObserver") {
			continue
		}
		a.addErrorAtToken(token, "%s does not permit void as a type argument", typ.Name)
		return false
	}
	return true
}

func (a *Analyzer) validateCompilerKnownTypeArity(token lexer.Token, typ Type, typeArgCount int, minConstArgs int, maxConstArgs int) bool {
	if len(typ.TypeArgs) != typeArgCount {
		a.addErrorAtToken(token, "%s requires %d type arguments, got %d", typ.Name, typeArgCount, len(typ.TypeArgs))
		return false
	}
	if len(typ.ConstArgs) < minConstArgs || (maxConstArgs >= 0 && len(typ.ConstArgs) > maxConstArgs) {
		expected := fmt.Sprintf("%d", minConstArgs)
		if maxConstArgs != minConstArgs {
			if maxConstArgs < 0 {
				expected = fmt.Sprintf("at least %d", minConstArgs)
			} else {
				expected = fmt.Sprintf("%d to %d", minConstArgs, maxConstArgs)
			}
		}
		a.addErrorAtToken(token, "%s requires %s compile-time integer arguments, got %d", typ.Name, expected, len(typ.ConstArgs))
		return false
	}
	for _, arg := range typ.ConstArgs {
		if arg < 0 {
			a.addErrorAtToken(token, "%s arguments must be non-negative", typ.Name)
			return false
		}
	}
	if (typ.Name == "list" || typ.Name == "map" || typ.Name == "set") && len(typ.ConstArgs) == 1 && typ.ConstArgs[0] <= 0 {
		a.addErrorAtToken(token, "%s capacity must be greater than zero", typ.Name)
		return false
	}
	return true
}

// resolveArrayLength implements Package 14 sections 10-12: source expressions
// are evaluated exactly and source validity is independent of host int64.
func (a *Analyzer) resolveArrayLength(ref *ast.TypeReference) (*big.Int, bool) {
	if ref.ArrayLengthExpression == nil {
		if ref.ArrayLength < 0 {
			a.addErrorAtToken(ref.Token, "array length must be non-negative")
			return nil, false
		}
		return big.NewInt(ref.ArrayLength), true
	}

	value, ok := a.arrayLengthValue(ref.ArrayLengthExpression)
	if !ok {
		a.addErrorAtToken(expressionToken(ref.ArrayLengthExpression), "array length must be a compile-time integer")
		return nil, false
	}
	if value.Sign() < 0 {
		a.addErrorAtToken(expressionToken(ref.ArrayLengthExpression), "array length must be non-negative")
		return nil, false
	}
	return new(big.Int).Set(value), true
}

func arrayLengthFitsUint(length *big.Int, width uint16) bool {
	if length == nil || length.Sign() < 0 || width == 0 {
		return false
	}
	maximum := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(width)), big.NewInt(1))
	return length.Cmp(maximum) <= 0
}

func (a *Analyzer) resolveUnitOnlyType(ref *ast.TypeReference) (Type, bool) {
	if !a.validateConcreteUnitParameters(ref) {
		return Type{Kind: InvalidType}, false
	}
	unit, named := a.units[ref.Unit]
	numeric := "decimal"
	if named {
		numeric = unit.DefaultNumeric
	}
	if numeric == "" {
		numeric = "decimal"
	}
	baseType, ok := a.types[numeric]
	if !ok || !isNumericType(baseType) {
		a.addErrorAtToken(ref.Token, "unit expression %s has invalid default numeric type %s", ref.Unit, numeric)
		return Type{Kind: InvalidType}, false
	}
	semantics, dimension, err := resolveUnitSemantics(ref.Unit, ref.UnitExpression, a.units)
	if err != nil {
		a.addErrorAtToken(ref.Token, "invalid unit expression %s: %s", ref.Unit, err)
		return Type{Kind: InvalidType}, false
	}
	if named {
		a.warnUnitStatus(ref.Token, ref.Unit)
	}
	typ := baseType
	typ.Unit = ref.Unit
	typ.Dimension = dimension
	typ.UnitSemantics = semantics
	return typ, true
}

// genericNamedTypeWithRepresentation carries representation semantics from a
// substituted type parameter without turning the named specialization into a
// transparent alias. Ordered type arguments remain part of nominal identity.
//
// Rules:
//   - rules/declarations/generics.md — §§4 and 5.3
//   - rules/types/types.md — named types
func genericNamedTypeWithRepresentation(template Type, representation Type) Type {
	out := representation
	base := representation
	out.NamedBase = &base
	out.FixedNamedArguments = false
	out.Name = template.Name
	out.Module = template.Module
	out.Named = true
	out.Declared = true
	out.Underlying = representation.Name
	out.TypeArgs = append([]Type(nil), template.TypeArgs...)
	out.ConstArgs = append([]int64(nil), template.ConstArgs...)
	out.GenericParameters = nil
	out.Contracts = append([]Contract(nil), template.Contracts...)
	out.ExplicitDefault = template.ExplicitDefault
	out.InvalidExplicitDefault = template.InvalidExplicitDefault
	out.ExplicitlyNonCopyable = template.ExplicitlyNonCopyable || representation.ExplicitlyNonCopyable
	out.NoCopyPolicyOrigin = template.NoCopyPolicyOrigin
	if out.NoCopyPolicyOrigin == "" && representation.ExplicitlyNonCopyable {
		out.NoCopyPolicyOrigin = representation.NoCopyPolicyOrigin
	}
	return out
}

func (a *Analyzer) resolveFunctionType(ref *ast.TypeReference) (Type, bool) {
	params := make([]Type, 0, len(ref.FunctionParameterTypes))
	ok := true
	if len(ref.FunctionParameterConsuming) > len(ref.FunctionParameterTypes) || (ref.FunctionVariadic && len(ref.FunctionParameterTypes) == 0) {
		a.addErrorAtToken(ref.Token, "invalid function type parameter-mode shape")
		return Type{Kind: InvalidType}, false
	}
	for i, paramRef := range ref.FunctionParameterTypes {
		paramType, paramOK := a.resolveType(paramRef)
		if !paramOK {
			ok = false
			continue
		}
		if paramType.Kind == VoidType {
			a.addErrorAtToken(paramRef.Token, "function type parameter cannot have type void")
			ok = false
			continue
		}
		consuming := i < len(ref.FunctionParameterConsuming) && ref.FunctionParameterConsuming[i]
		variadic := ref.FunctionVariadic && i == len(ref.FunctionParameterTypes)-1
		if (consuming && variadic) || ((consuming || variadic) && paramType.Kind == ReferenceType) {
			a.reportInvalidParameterMode(paramRef.Token, "function type cannot combine consuming, reference and variadic parameter modes")
			ok = false
		}
		a.rejectInterfaceByValueParameter("", paramType, paramRef.Token)
		params = append(params, paramType)
	}

	if ref.FunctionReturnType == nil {
		a.addErrorAtToken(ref.Token, "function type return type is required")
		return Type{Kind: InvalidType}, false
	}

	returnType, returnOK := a.resolveType(ref.FunctionReturnType)
	if !returnOK {
		ok = false
	}
	if !ok {
		return Type{Kind: InvalidType}, false
	}

	capability := callableCapabilityFromAST(ref.FunctionCapability)
	resolved := Type{
		Name:                       functionTypeName(params, returnType, capability),
		Kind:                       FunctionType,
		FunctionParameterTypes:     params,
		FunctionReturnType:         &returnType,
		FunctionCapability:         capability,
		FunctionParameterConsuming: append([]bool(nil), ref.FunctionParameterConsuming...),
		FunctionVariadic:           ref.FunctionVariadic,
		DeclarationToken:           ref.Token,
	}
	// MD-138 § 6: a declared clause is part of the function type; a type
	// without one declares the empty contract.
	resolved.FunctionRequirements = normalizedRequirementClause(ref.ExecutionRequirements)
	if resolved.FunctionRequirements == nil {
		resolved.FunctionRequirements = []string{}
	}
	resolved.Name = typeDisplayName(resolved)
	return resolved, true
}

// callableCapabilityFromAST translates the syntax retained under
// rules/declarations/lambda-functions.md into the Sema-owned capability fact.
func callableCapabilityFromAST(capability ast.CallableCapability) CallableCapability {
	switch capability {
	case ast.CallableMutable:
		return CallableMutable
	case ast.CallableConsuming:
		return CallableConsuming
	default:
		return CallableShared
	}
}

type expressionValue struct {
	Display  string
	Negative bool
}

// resolveInterpolationFormatter applies ordinary fallback-member precedence
// without synthesizing a second evaluation of the hole expression.
//
// Rules:
//   - rules/foundations/operators.md — "Interpolation and formatting"
//   - rules/compiler/compiler_known_members.md — "Lookup order", "ToString()"
func (a *Analyzer) resolveInterpolationFormatter(sourceIndex int, valueType Type) (ResolvedInterpolationHole, bool) {
	hole := ResolvedInterpolationHole{SourceIndex: sourceIndex, ValueType: valueType}
	lookupType := dereferenceType(valueType)
	if function, ok := a.exactUserToStringReplacement(lookupType); ok {
		hole.Kind = InterpolationFormatUserToString
		hole.UserFunction = &function
		return hole, true
	}
	if !lookupType.Named {
		switch lookupType.Kind {
		case StringType, CharType, RuneType:
			hole.Kind = InterpolationFormatDirectText
			return hole, true
		}
	}
	if !compilerKnownInterpolationFallbackReceiver(valueType) {
		return ResolvedInterpolationHole{}, false
	}
	member, ok := compilerKnownMember(valueType, "ToString", false)
	if !ok || member.Kind != CompilerKnownMethod {
		return ResolvedInterpolationHole{}, false
	}
	hole.Kind = InterpolationFormatCompilerKnown
	hole.CompilerKnownID = member.ID
	return hole, true
}

// exactUserToStringReplacement selects only the replaceable canonical shared
// no-argument Result[string, StringError]-returning shape. Other overloads remain ordinary methods
// and neither replace the universal fallback nor accidentally become
// interpolation formatting contracts.
//
// Rules: rules/compiler/compiler_known_members.md — "User-defined ToString()".
func (a *Analyzer) exactUserToStringReplacement(typ Type) (Function, bool) {
	if typ.Name == "" {
		return Function{}, false
	}
	// Only trusted core may implement the builtin string, bool, integer,
	// float, decimal and char types. Core's `ToString() { return Ok(self) }`
	// spells the compiler-known identity CKM-TOSTRING-STRING (P23 § 26), its
	// bool, integer and decimal bodies the canonical "true"/"false", decimal
	// and R formatters (compiler_known_members.md §§ 55-56; core-library.md
	// § 10.7), the float text is § 56(7), and a char's text is the code
	// point U+0000 + c (§ 57(7), owner 2026-12-20). The exact compiler-known
	// member precedes the privileged core member (§ 12(1)), a replacement is
	// only permitted on user-owned nominal types (§ 11(4)), and core bodies
	// are helper implementations (§§ 52.1(5), 79(1)). Overloads with
	// arguments, such as a code-page ToString, stay ordinary core methods.
	if !typ.Named && (typ.Kind == StringType || typ.Kind == BoolType || typ.Kind == IntType || typ.Kind == UintType || typ.Kind == FloatType || typ.Kind == DecimalType || typ.Kind == CharType) {
		return Function{}, false
	}
	return a.exactToStringDeclaration(typ)
}

// exactToStringDeclaration finds the one accessible shared no-argument
// `ToString() Result[string, StringError]` declared for typ, whether it
// replaces the fallback or, on a builtin scalar, is core's helper
// implementation of the compiler-known member (§ 52.1(5)).
// Rules: rules/compiler/compiler_known_members.md — §§ 11(4), 12(1), 52.1(5).
func (a *Analyzer) exactToStringDeclaration(typ Type) (Function, bool) {
	functions := a.accessibleFunctions(a.functions[typ.Name+".ToString"])
	matches := make([]Function, 0, 1)
	for _, function := range functions {
		if function.ImplTarget != typ.Name || function.Static || function.ReceiverMutable ||
			len(function.GenericParameters) != 0 || len(function.Parameters) != 0 ||
			!isToStringResultType(function.ReturnType) {
			continue
		}
		matches = append(matches, function)
	}
	if len(matches) != 1 {
		return Function{}, false
	}
	return matches[0], true
}

func spawnExecutionRelation(kind string) (CallExecutionRelation, bool) {
	switch kind {
	case "", "task":
		return CallExecutionSpawnTask, true
	case "thread":
		return CallExecutionSpawnThread, true
	case "process":
		return CallExecutionSpawnProcess, false
	default:
		return "", false
	}
}

func (a *Analyzer) withCancellableContext(fn func()) {
	a.cancellableDepth++
	defer func() {
		a.cancellableDepth--
	}()
	fn()
}

func (a *Analyzer) typeWithExpectedDimension(expr ast.Expression, typ Type, value expressionValue, expected Type) (Type, expressionValue) {
	if _, ok := expr.(*ast.InfixExpression); !ok {
		return typ, value
	}
	if !isNumericType(typ) || typ.Kind != expected.Kind || !typ.Dimension.Equal(expected.Dimension) {
		return typ, value
	}
	if hasUnitSemantics(typ) || hasUnitSemantics(expected) {
		actualUnit, expectedUnit := effectiveUnitSemantics(typ), effectiveUnitSemantics(expected)
		// rules/types/units.md, "Kind inference": target context may select a
		// named unit only after validating the structural quantity.
		if !unitKindCompatible(actualUnit, expectedUnit) || !unitOriginCompatible(actualUnit, expectedUnit) ||
			actualUnit.Transform == LogarithmicUnitTransform || expectedUnit.Transform == LogarithmicUnitTransform {
			return typ, value
		}
		if expected.Named && (typ.UnitSemantics.Identity == StructuralUnitIdentity || !hasUnitSemantics(typ)) {
			return expected, value
		}
		if !hasUnitSemantics(expected) && typ.Dimension.IsZero() {
			return expected, value
		}
	}
	if typ.Kind == DecimalType && expected.Kind == DecimalType && expected.Named && typ.Dimension.Equal(expected.Dimension) {
		return expected, value
	}
	return typ, value
}

// recordSynthesizedDefaultTypes records the canonical type of every node in a
// materialized default expression. The nodes come from DefaultValueOf, so
// their types are known exactly; recording them keeps later passes from
// re-inferring a context-free empty literal such as the default of int[].
//
// Rules:
//   - rules/types/default_values.md — canonical default resolution
//   - rules/mlir/packages/sec-mlir-dialect_package13.md — § 26 legacy default materialization
func (a *Analyzer) recordSynthesizedDefaultTypes(expr ast.Expression, typ Type) {
	if expr == nil {
		return
	}
	a.expressionTypes[expr] = typ
	switch expr := expr.(type) {
	case *ast.ArrayLiteral:
		if typ.Element != nil {
			for _, element := range expr.Elements {
				a.recordSynthesizedDefaultTypes(element, *typ.Element)
			}
		}
	case *ast.StructLiteral:
		if typ.Kind == StructType || typ.Kind == UnionType {
			a.synthesizedStructTypes[expr] = typ
		}
		if isBuiltinArenaType(typ) {
			if _, numbered := a.synthesizedArenaDiscriminators[expr]; !numbered {
				key := sourceTokenLocation(expr.Token)
				a.synthesizedArenaDiscriminators[expr] = fmt.Sprintf("synthesized-default#%d", a.synthesizedArenaOrdinals[key])
				a.synthesizedArenaOrdinals[key]++
			}
		}
		var variant UnionVariant
		variantOK := false
		if typ.Kind == UnionType && expr.Type != nil {
			if _, variantName, split := splitUnionVariantTypeName(expr.Type.Name); split {
				variant, variantOK = lookupUnionVariant(typ, variantName)
			}
		}
		for _, field := range expr.Fields {
			if field == nil || field.Name == nil {
				continue
			}
			if variantOK {
				if fieldType, ok := unionPayloadFieldType(variant, field.Name.Value); ok {
					a.recordSynthesizedDefaultTypes(field.Value, fieldType)
				}
			} else if fieldType, ok := lookupStructField(typ, field.Name.Value); ok {
				a.recordSynthesizedDefaultTypes(field.Value, fieldType)
			}
		}
	}
}

func resolvedStructCopyAction(typ Type) ResolvedStructFieldAction {
	switch CopyClassificationOf(typ) {
	case CopyTrivial:
		return StructFieldCopyTrivial
	case CopyMoveOnly, CopyNonCopyable, CopyConditional:
		return StructFieldMove
	default:
		return StructFieldConstructDirect
	}
}

// resolvedStructExpressionAction records the current P13/P17 transfer fact.
// Fresh expressions construct directly; reusable Places use their canonical
// copy classification. Explicit move syntax for fields remains owned by the
// source-language struct/copy-move rules rather than inferred here.
func resolvedStructExpressionAction(expr ast.Expression, typ Type) ResolvedStructFieldAction {
	switch expr.(type) {
	case *ast.Identifier, *ast.MemberExpression, *ast.IndexExpression:
		return resolvedStructCopyAction(typ)
	default:
		return StructFieldConstructDirect
	}
}

// caseInsensitiveCompilerKnownMember finds a compiler-known member of typ
// whose canonical name differs from name only by letter case.
func caseInsensitiveCompilerKnownMember(typ Type, name string) (string, bool) {
	for _, static := range []bool{false, true} {
		for _, member := range CompilerKnownMembersForType(typ, static) {
			if member.Name != name && strings.EqualFold(member.Name, name) {
				return member.Name, true
			}
		}
	}
	return "", false
}

func isAddressablePointerSource(expr ast.Expression) bool {
	// `(*r).Ptr` names the referent's storage exactly like `r.Ptr` (MD-063,
	// MD-070 § 3(2)).
	if _, ok := dereferenceExpression(expr); ok {
		return true
	}
	switch expr.(type) {
	case *ast.Identifier,
		*ast.MemberExpression,
		*ast.IndexExpression,
		*ast.StringLiteral,
		*ast.InterpolatedStringLiteral:
		return true
	default:
		return false
	}
}

func rawPointerType(element Type) Type {
	return Type{
		Name:      "RawPtr",
		Kind:      RawPtrType,
		Intrinsic: true,
		TypeArgs:  []Type{element},
	}
}

func memberDefinitionToken(typ Type, name string) (lexer.Token, bool) {
	for _, field := range typ.Fields {
		if field.Name == name {
			return field.Token, true
		}
	}
	for _, field := range typ.RegisterFields {
		if field.Name == name {
			return field.Token, true
		}
	}
	for _, property := range typ.Properties {
		if property.Name == name {
			return property.Token, true
		}
	}
	for _, event := range typ.Events {
		if event.Name == name {
			return event.Token, true
		}
	}
	for _, method := range typ.InterfaceMethods {
		if method.Name == name {
			return method.Token, true
		}
	}
	for _, property := range typ.InterfaceProperties {
		if property.Name == name {
			return property.Token, true
		}
	}
	for _, event := range typ.InterfaceEvents {
		if event.Name == name {
			return event.Token, true
		}
	}
	return lexer.Token{}, false
}

// arraySpreadTransferAction records the compiler-owned copy classification in
// the action vocabulary required by SEC-MLIR Package 14 sections 21-23. Sema
// may record semantic copy, while the P14 Semantic IR executable subset admits
// only copy-trivial and rejects the later actions explicitly.
func arraySpreadTransferAction(classification CopyClassification) (ResolvedArrayTransferAction, bool) {
	switch classification {
	case CopyTrivial:
		return ArrayTransferCopyTrivial, true
	default:
		return "", false
	}
}

// arrayLiteralEntryElementType interprets the entry Type field according to
// SEC-MLIR Package 14 section 15: an element stores T, while a spread stores
// its complete T[N] source type.
func arrayLiteralEntryElementType(entry ResolvedArrayLiteralEntry) Type {
	if entry.Kind == ArrayLiteralSpread && entry.Type.Element != nil {
		return *entry.Type.Element
	}
	return entry.Type
}

// arrayLiteralEntryExpression recovers the original source expression without
// duplicating AST nodes in the Package 14 semantic plan.
func arrayLiteralEntryExpression(expr *ast.ArrayLiteral, entry ResolvedArrayLiteralEntry) ast.Expression {
	if expr == nil || entry.SourceIndex < 0 || entry.SourceIndex >= len(expr.Elements) {
		return nil
	}
	source := expr.Elements[entry.SourceIndex]
	if spread, ok := source.(*ast.SpreadExpression); ok {
		return spread.Value
	}
	return source
}

func referenceTypeName(typ Type, mutable bool) string {
	if mutable {
		return "ref mut " + typeDisplayName(typ)
	}
	return "ref " + typeDisplayName(typ)
}

// indexableKindName chooses the canonical collection category used by index
// diagnostics rather than leaking an implementation TypeKind.
//
// Rules:
//   - rules/collections/collections.md — §8.2 "Valid index types"
func indexableKindName(typ Type) string {
	if isCompilerKnownListType(typ) {
		return "list"
	}
	switch typ.Kind {
	case SliceType:
		return "slice"
	case ArrayType:
		return "array"
	case VariadicPackType:
		return "variadic parameter pack"
	default:
		return typeDisplayName(typ)
	}
}

// isCompilerKnownListType recognizes only the canonical compiler-owned list
// family after generic arity validation has produced its single element type.
//
// Rules:
//   - rules/collections/collections.md — §2 and §8 "Indexing"
func isCompilerKnownListType(typ Type) bool {
	return typ.Name == "list" && len(typ.TypeArgs) == 1
}

func (a *Analyzer) integerExpressionInt64(expr ast.Expression) (int64, bool) {
	if expr == nil {
		return 0, false
	}
	value, ok := a.integerConstantValue(expr)
	if !ok || !value.IsInt64() {
		return 0, false
	}
	return value.Int64(), true
}

func (a *Analyzer) resolveTypeName(name string) string {
	if name == "self" && a.currentImplTarget != "" {
		return a.currentImplTarget
	}
	if a.currentImplTarget == "" || strings.Contains(name, ".") {
		return name
	}

	for owner := a.currentImplTarget; ; {
		if qualified := owner + "." + name; a.typeRegistered(qualified) {
			return qualified
		}
		// An impl written inside its owner's impl sees the owner's nested
		// types by their short names (impl.md §§ 9, 10).
		separator := strings.LastIndexByte(owner, '.')
		if separator < 0 || len(owner) <= len(a.currentImplRoot) || a.currentImplRoot == "" {
			return name
		}
		owner = owner[:separator]
	}
}

// typeRegistered reports a declared type name.
// Rules: rules/foundations/names_scopes_visibility.md — § 17.
func (a *Analyzer) typeRegistered(name string) bool {
	_, ok := a.types[name]
	return ok
}

// withImplScope enters an impl's member scope. An impl written inside others
// keeps the outermost owner, whose short names it also sees.
// Rules: rules/declarations/impl.md — §§ 9, 10.
func (a *Analyzer) withImplScope(impl *ast.ImplStatement, fn func()) {
	previous := a.currentImplRoot
	a.currentImplRoot = ""
	if impl.NestedOwner != "" {
		a.currentImplRoot = impl.NestedOwner
		for depth := impl.NestedDepth; depth > 1; depth-- {
			a.currentImplRoot = a.currentImplRoot[:strings.LastIndexByte(a.currentImplRoot, '.')]
		}
	}
	defer func() { a.currentImplRoot = previous }()
	a.withImplTarget(impl.Target.Name, fn)
}

// typePathFromExpression retains the symbolic path of a type/member selector,
// including a parser-retained generic-owner/index ambiguity. Actual type versus
// value classification remains with resolved name lookup.
// Rules: rules/declarations/generics.md — §§9,18,20;
// rules/foundations/names_scopes_visibility.md — §17.
func typePathFromExpression(expr ast.Expression) (string, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, true
	case *ast.UnitReferenceExpression:
		// MD-040: `<U>` and `<U>.Name` are the function-table keys of the
		// unit's conversion function and unit functions (unitFunctionKey).
		return expr.String(), true
	case *ast.MemberExpression:
		owner := expr.Object
		if indexed, ok := owner.(*ast.IndexExpression); ok && len(expr.OwnerGenericArguments) > 0 {
			owner = indexed.Left
		}
		left, ok := typePathFromExpression(owner)
		if !ok {
			return "", false
		}
		return left + "." + expr.Property.Value, true
	default:
		return "", false
	}
}

func expressionRootIdentifier(expr ast.Expression) (string, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, true
	case *ast.MemberExpression:
		return expressionRootIdentifier(expr.Object)
	default:
		return "", false
	}
}

// lookupStaticSymbolOnMember enforces type-qualified static storage writes as
// specified by rules/declarations/static.md, sections 6-8.
func (a *Analyzer) lookupStaticSymbolOnMember(expr *ast.MemberExpression) (Symbol, bool) {
	if root, ok := expressionRootIdentifier(expr.Object); ok && root == "self" {
		return Symbol{}, false
	}
	if symbol, ok := a.moduleVariableOnMember(expr); ok {
		// Another module's variable is the same static storage here; a
		// hidden one is reported by the ordinary member lookup.
		hidden := expr.Object.(*ast.Identifier).Value != a.currentModule && strings.HasPrefix(expr.Property.Value, "_")
		return symbol, !hidden
	}
	typeName, ok := a.staticMemberTypeName(expr)
	if !ok {
		return Symbol{}, false
	}
	symbol, ok := a.symbols.lookup(typeName + "." + expr.Property.Value)
	if !ok || symbol.Storage != StorageOriginStatic {
		return Symbol{}, false
	}
	if reference, written := a.memberOwnerReference(expr, typeName); written {
		owner, resolved := a.resolveType(reference)
		if !resolved {
			return Symbol{}, false
		}
		a.recordStaticMemberOwner(expr, owner)
		symbol.Type = a.staticMemberTypeOf(typeName, owner, symbol.Type)
	}
	return symbol, true
}

func (a *Analyzer) lookupCurrentImplProperty(name string) (Property, bool) {
	if a.currentImplTarget == "" {
		return Property{}, false
	}
	target, ok := a.types[a.currentImplTarget]
	if !ok {
		return Property{}, false
	}
	return lookupProperty(target, name)
}

func (a *Analyzer) symbolForMemberObject(expr ast.Expression) (Symbol, bool) {
	ident, ok := expr.(*ast.Identifier)
	if !ok {
		return Symbol{}, false
	}
	symbol, ok := a.symbols.lookup(ident.Value)
	return symbol, ok
}

func lookupStructField(typ Type, name string) (Type, bool) {
	typ = dereferenceType(typ)
	for _, field := range typ.Fields {
		if field.Name == name {
			return field.Type, true
		}
	}
	return Type{}, false
}

func (a *Analyzer) canAccessStructField(typ Type, name string) bool {
	typ = dereferenceType(typ)
	return a.canAccessDeclaredName(name, typ.Module)
}

// CanAccessStructFieldFromModule applies the same visibility rule for a
// tooling request after analysis has restored its transient module context, so
// editor suggestions cannot advertise fields that source analysis rejects.
//
// Rules:
//   - rules/foundations/names_scopes_visibility.md — private names
//   - rules/types/temporal.md — §2, backing-field visibility
func (a *Analyzer) CanAccessStructFieldFromModule(typ Type, name string, accessingModule string) bool {
	typ = dereferenceType(typ)
	return canAccessDeclaredNameFromModule(name, typ.Module, accessingModule)
}

func lookupRegisterField(typ Type, name string) (Type, bool) {
	field, ok := lookupRegisterFieldInfo(typ, name)
	if !ok {
		return Type{}, false
	}
	return field.Type, true
}

// lookupRegisterFieldInfo returns the complete compiler-owned field contract;
// callers that need access semantics must not reduce it to the value type.
func lookupRegisterFieldInfo(typ Type, name string) (RegisterField, bool) {
	typ = dereferenceType(typ)
	if typ.Kind != RegisterType || name == "_" {
		return RegisterField{}, false
	}
	for _, field := range typ.RegisterFields {
		if field.Name == name {
			return field, true
		}
	}
	return RegisterField{}, false
}

func dereferenceType(typ Type) Type {
	if typ.Kind == ReferenceType && typ.Element != nil {
		typ = *typ.Element
	}
	// MD-077: a hardware instance exposes the members of its register type's
	// impl; it stays a distinct type for assignment, borrowing and calls.
	if typ.Kind == HardwareInstanceType && len(typ.TypeArgs) == 1 {
		return typ.TypeArgs[0]
	}
	return typ
}

func lookupProperty(typ Type, name string) (Property, bool) {
	typ = dereferenceType(typ)
	for _, property := range typ.Properties {
		if property.Name == name {
			return property, true
		}
	}
	return Property{}, false
}

// lookupResolvedProperty refreshes property metadata through the canonical
// named declaration. Aggregate payloads can retain a Type value resolved
// before impl declarations are registered; their stored fields remain valid,
// but their copied property list is consequently stale.
//
// Rules:
//   - rules/declarations/properties.md — §4 "Getter semantics"
//   - rules/errors/errorhandling.md — §5.1 "Direct Option carrier returns"
//   - rules/compiler/compiler_known_members.md — "Lookup order", "Named and related types"
func (a *Analyzer) lookupResolvedProperty(typ Type, name string) (Property, bool) {
	typ = dereferenceType(typ)
	if typ.Kind == InterfaceType {
		return a.interfaceViewProperty(typ, name)
	}
	if typ.Kind == GenericType {
		// A signature is resolved before setter error contracts are; the
		// scope of the body holds the complete constraint properties.
		if parameter, ok := a.genericTypes[typ.Name]; ok {
			typ = parameter
		}
	}
	declared, current := a.types[typ.Name]
	if !current {
		if property, ok := lookupProperty(typ, name); ok {
			return property, true
		}
		return a.inheritedCoreProperty(typ, name)
	}
	property, ok := lookupProperty(declared, name)
	if !ok {
		if property, ok := lookupProperty(typ, name); ok {
			return property, true
		}
		return a.inheritedCoreProperty(typ, name)
	}
	if len(declared.GenericParameters) == 0 || len(typ.TypeArgs) == 0 {
		return property, true
	}

	substitution := make(map[string]Type, len(declared.GenericParameters))
	for index, parameter := range declared.GenericParameters {
		if index < len(typ.TypeArgs) {
			substitution[parameter] = typ.TypeArgs[index]
		}
	}
	property.Type = substituteGenericType(property.Type, substitution)
	if property.Error != nil {
		errorType := substituteGenericType(*property.Error, substitution)
		property.Error = &errorType
	}
	return property, true
}

// InheritedCoreProperties lists representation-compatible instance properties
// from the trusted core string declaration for a named string receiver. Exact
// nominal properties are resolved separately and retain lookup precedence.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Lookup order", item 4
//   - rules/compiler/compiler_known_members.md — "Named and related types"
//   - rules/library/core-library.md — §5 "String"
func (a *Analyzer) InheritedCoreProperties(typ Type) []Property {
	typ = dereferenceType(typ)
	if typ.Kind != StringType || !typ.Named {
		return nil
	}
	properties := []Property{}
	seen := map[string]bool{}
	for _, owner := range a.relatedUnderlyingTypes(typ) {
		if owner.Kind != StringType {
			continue
		}
		for _, property := range owner.Properties {
			if property.Static || seen[property.Name] || !a.isTrustedCoreSourceToken(property.Token) {
				continue
			}
			seen[property.Name] = true
			properties = append(properties, property)
		}
	}
	return properties
}

// inheritedCoreProperty resolves an eligible trusted-core property after
// exact nominal lookup has failed.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Lookup order", items 1 and 4
//   - rules/compiler/compiler_known_members.md — "Named and related types"
func (a *Analyzer) inheritedCoreProperty(typ Type, name string) (Property, bool) {
	for _, property := range a.InheritedCoreProperties(typ) {
		if property.Name == name {
			return property, true
		}
	}
	return Property{}, false
}

// resolveReadableProperty implements the property read boundary from
// rules/declarations/properties.md. correction12.md requires lookup metadata to
// remain available for writes while expression reads reject missing getters.
// Visibility follows rules/foundations/names_scopes_visibility.md §§12.1–12.3.
func (a *Analyzer) resolveReadableProperty(typ Type, name string, token lexer.Token) (Property, bool) {
	property, ok := a.lookupResolvedProperty(typ, name)
	if !ok {
		return Property{}, false
	}
	if !a.checkPropertyVisibility(typ, property, token) {
		return Property{}, false
	}
	a.bindDefinition(token, property.Token)
	if !property.HasGetter {
		a.addErrorAtToken(token, "property %s has no getter", name)
		return Property{}, false
	}
	return property, true
}

func lookupEvent(typ Type, name string) (Event, bool) {
	typ = dereferenceType(typ)
	for _, event := range typ.Events {
		if event.Name == name {
			return event, true
		}
	}
	return Event{}, false
}

func lookupPropertyByToken(typ Type, name string, token lexer.Token) (Property, bool) {
	for _, property := range typ.Properties {
		if property.Name == name && property.Token.File == token.File && property.Token.Line == token.Line && property.Token.Column == token.Column {
			return property, true
		}
	}
	return Property{}, false
}

func isEventType(typ Type) bool {
	return typ.Name == "Event" && len(typ.TypeArgs) == 1
}

func isEventStorageType(typ Type) bool {
	return typ.Name == "EventStorage" && len(typ.TypeArgs) == 1
}

func isEventFamilyName(name string) bool {
	return name == "Event" || name == "EventStorage"
}

func isSubscriptionType(typ Type) bool {
	return typ.Name == "Subscription" && len(typ.TypeArgs) == 0
}

func eventCapacity(typ Type) int64 {
	if typ.EventCapacitySet {
		return typ.EventCapacity
	}
	return 4
}

func eventFromField(owner string, name string, typ Type, token lexer.Token) Event {
	return Event{
		Name:     name,
		Type:     typ,
		Payload:  typ.TypeArgs[0],
		Capacity: eventCapacity(typ),
		Token:    token,
		Owner:    owner,
	}
}

func eventTypeFromStorage(storage Type) Type {
	return Type{
		Name:             "Event",
		Kind:             StructType,
		Intrinsic:        true,
		TypeArgs:         []Type{storage.TypeArgs[0]},
		EventCapacity:    eventCapacity(storage),
		EventCapacitySet: storage.EventCapacitySet,
	}
}

// validateExplicitUnitConversion covers compiler-known fixed transformations;
// unlike implicit conversion it may cross Kind, but currency needs the runtime
// factor form.
// explicitUnitConversionProven reports, without diagnostics, that the
// explicit conversion Target(value) between two unit quantities is valid under
// the same rules validateExplicitUnitConversion enforces: equal normalized
// dimension, matching point/difference role and compatible origin, or for a
// logarithmic unit compatible linear quantity domains, and no currency
// conversion, which would need an explicit factor.
func explicitUnitConversionProven(target, source Type) bool {
	if !hasUnitSemantics(target) || !hasUnitSemantics(source) {
		return false
	}
	to, from := effectiveUnitSemantics(target), effectiveUnitSemantics(source)
	if (to.Transform == LogarithmicUnitTransform || from.Transform == LogarithmicUnitTransform) && to.Named != from.Named {
		if reason, _ := logarithmicDomainMismatch(to, from, target.Dimension, source.Dimension); reason != "" {
			return false
		}
	} else if !target.Dimension.Equal(source.Dimension) || !unitRoleCompatible(to, from) || !unitOriginCompatible(to, from) {
		return false
	}
	if to.Categories[CurrencyUnit] || from.Categories[CurrencyUnit] {
		return false
	}
	return true
}

func (a *Analyzer) validateExplicitUnitConversion(token lexer.Token, target, source Type) bool {
	to, from := effectiveUnitSemantics(target), effectiveUnitSemantics(source)
	// An explicit numeric value may construct a coordinate in the target unit;
	// this is not a conversion between two unit identities.
	if hasUnitSemantics(target) && !hasUnitSemantics(source) && source.Dimension.IsZero() {
		return true
	}
	// A carrier cast preserves the source unit descriptor. The apparent scalar
	// target describes only the new carrier, not unit erasure.
	if !hasUnitSemantics(target) && hasUnitSemantics(source) && target.Dimension.IsZero() {
		return true
	}
	if (to.Transform == LogarithmicUnitTransform || from.Transform == LogarithmicUnitTransform) && to.Named != from.Named {
		// § 22.2(3)-(4): the linear quantity domains decide; the coordinate
		// unit of a level is dimensionless whatever its Reference measures.
		if reason, help := logarithmicDomainMismatch(to, from, target.Dimension, source.Dimension); reason != "" {
			a.addErrorAtTokenWithMetadata(token, "", help, "cannot convert %s to %s: %s", typeDisplayName(source), typeDisplayName(target), reason)
			return false
		}
	} else if !target.Dimension.Equal(source.Dimension) || !unitRoleCompatible(to, from) || !unitOriginCompatible(to, from) {
		reason, help := linearConversionMismatch(to, from, target.Dimension, source.Dimension)
		a.addErrorAtTokenWithMetadata(token, "", help, "cannot convert incompatible unit quantity %s to %s: %s", typeDisplayName(source), typeDisplayName(target), reason)
		return false
	}
	if to.Categories[CurrencyUnit] && from.Categories[CurrencyUnit] && to.Named != from.Named {
		a.addErrorAtToken(token, "currency conversion from %s to %s requires an explicit factor", typeDisplayName(source), typeDisplayName(target))
		return false
	}
	return true
}

// numericCarrierConversionResult implements rules/types/units.md, "Numeric
// carrier conversion": changing the carrier must not erase quantity semantics.
func numericCarrierConversionResult(target, source Type) (Type, bool) {
	if !isNumericType(target) || !isNumericType(source) || hasUnitSemantics(target) || !hasUnitSemantics(source) {
		return Type{}, false
	}
	result := target
	result.Unit = source.Unit
	result.Dimension = source.Dimension
	result.UnitSemantics = source.UnitSemantics
	return result, true
}

// validateTestingEquality applies the same literal shaping, unit comparison,
// and equality-comparability rules as an ordinary == expression over
// comparison, the `expected == actual` the operation evaluates. Both source
// operands have already been inferred, so neither is visited a second time.
// Rule: rules/tooling/testing.md — §18.5–18.6 "Ordinary Sec equality".
func (a *Analyzer) validateTestingEquality(comparison *ast.InfixExpression, expectedType, actualType Type, token lexer.Token, diagnosticID string) bool {
	expected, actual := comparison.Left, comparison.Right
	if typ, shaped := a.shapeCharacterLiteral(actual, expectedType); shaped {
		actualType = typ
	}
	if typ, shaped := a.shapeCharacterLiteral(expected, actualType); shaped {
		expectedType = typ
	}
	var valid bool
	actualType, valid = a.contextualNumericLiteralType(actual, actualType, expectedType)
	if !valid {
		return false
	}
	expectedType, valid = a.contextualNumericLiteralType(expected, expectedType, actualType)
	if !valid {
		return false
	}
	if hasUnitSemantics(expectedType) || hasUnitSemantics(actualType) {
		return a.validateUnitComparison(comparison, expectedType, actualType)
	}
	if canCompareEquality(expectedType, actualType) {
		return true
	}
	a.addErrorAtTokenWithID(token, diagnosticID,
		"testing equality cannot compare %s and %s", typeDisplayName(expectedType), typeDisplayName(actualType))
	return false
}

func callCalleeDefinitionToken(expr *ast.CallExpression) lexer.Token {
	if expr == nil {
		return lexer.Token{}
	}
	switch callee := expr.Callee.(type) {
	case *ast.Identifier:
		if callee != nil {
			return callee.Token
		}
	case *ast.MemberExpression:
		if callee != nil && callee.Property != nil {
			return callee.Property.Token
		}
	}
	if expr.Function != nil {
		return expr.Function.Token
	}
	return expr.Token
}

func functionDeclarationTokens(functions []Function) []lexer.Token {
	tokens := make([]lexer.Token, 0, len(functions))
	for _, function := range functions {
		tokens = append(tokens, function.Token)
	}
	return tokens
}

func (a *Analyzer) contextualCallArgumentType(arg ast.Expression, actual Type, expected Type) Type {
	arg = explicitMoveSource(arg)
	if typ, shaped := a.shapeCharacterLiteral(arg, expected); shaped {
		return typ
	}
	// MD-057: a conforming argument is passed as a borrowed interface view.
	if a.borrowedInterfaceView(expected, actual) {
		return expected
	}
	return actual
}

// sourceFileMatchesOwner compares a loader-proven source path with the
// repository-relative owner of a private compatibility helper. Absolute build
// paths remain valid, while another trusted file with the same module cannot
// acquire source-file-private authority.
//
// Rules:
//   - rules/foundations/names_scopes_visibility.md — §12.3 "Private names"
//   - rules/compiler/compiler_known_members.md — "Internal core string-slice helper"
//   - rules/corrections/applied/correction-string-slice-helper-20260823.md
func sourceFileMatchesOwner(file string, owner string) bool {
	file = filepath.ToSlash(filepath.Clean(file))
	owner = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(owner)), "./")
	return file == owner || strings.HasSuffix(file, "/"+owner)
}

func (a *Analyzer) compilerKnownCountArgument(expr ast.Expression, operation string) bool {
	typ, _ := a.inferExpression(expr)
	if isIntegerType(typ) {
		return true
	}
	a.addErrorAtToken(expressionToken(expr), "%s count must be an integer, got %s", operation, typeDisplayName(typ))
	return false
}

func compilerKnownCollectionElement(typ Type) (Type, bool) {
	typ = dereferenceType(typ)
	if (typ.Kind == ArrayType || typ.Kind == SliceType) && typ.Element != nil {
		return *typ.Element, true
	}
	if (typ.Name == "list" || typ.Name == "set") && len(typ.TypeArgs) == 1 {
		return typ.TypeArgs[0], true
	}
	return Type{}, false
}

func compilerKnownReceiverRoot(expr ast.Expression) *ast.Identifier {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr
	case *ast.MemberExpression:
		return compilerKnownReceiverRoot(expr.Object)
	case *ast.IndexExpression:
		return compilerKnownReceiverRoot(expr.Left)
	default:
		return nil
	}
}

type eventReceiverInfo struct {
	Type  Type
	Name  string
	Owner string
}

func (a *Analyzer) eventReceiverInfo(expr ast.Expression) (eventReceiverInfo, bool) {
	eventType, _ := a.inferExpression(expr)
	if !isEventType(eventType) {
		return eventReceiverInfo{}, false
	}
	info := eventReceiverInfo{Type: eventType, Name: "event"}
	switch receiver := expr.(type) {
	case *ast.Identifier:
		info.Name = receiver.Value
		if a.currentImplTarget != "" {
			if target, ok := a.types[a.currentImplTarget]; ok {
				if event, ok := lookupEvent(target, receiver.Value); ok {
					info.Owner = event.Owner
				}
			}
		}
	case *ast.MemberExpression:
		info.Name = receiver.Property.Value
		objectType, _ := a.inferExpression(receiver.Object)
		objectType = dereferenceType(objectType)
		if event, ok := lookupEvent(objectType, receiver.Property.Value); ok {
			info.Owner = event.Owner
		}
	}
	return info, true
}

// eventHandlerType is the reusable callback type of an Event[T] subscription:
// the handler borrows the published payload, fn(ref T) void (events.md
// §§ 10(1)-(2), 11(2); MD-134 owner decision 2026-11-13).
func eventHandlerType(payload Type) Type {
	borrowed := Type{Name: referenceTypeName(payload, false), Kind: ReferenceType, Element: &payload}
	return Type{
		Name:                   functionTypeName([]Type{borrowed}, Type{Name: "void", Kind: VoidType}, CallableShared),
		Kind:                   FunctionType,
		FunctionParameterTypes: []Type{borrowed},
		FunctionReturnType:     &Type{Name: "void", Kind: VoidType},
		FunctionCapability:     CallableShared,
	}
}

func (a *Analyzer) checkCompilerKnownCallArity(expr *ast.CallExpression, name string, minArgs int, maxArgs int) bool {
	if len(expr.GenericArguments) != 0 {
		a.addErrorAtToken(expr.Token, "%s does not take type arguments", name)
		return false
	}
	if len(expr.Arguments) < minArgs || len(expr.Arguments) > maxArgs {
		if minArgs == maxArgs {
			a.addErrorAtToken(expr.Token, "%s expects %d arguments, got %d", name, minArgs, len(expr.Arguments))
		} else {
			a.addErrorAtToken(expr.Token, "%s expects %d or %d arguments, got %d", name, minArgs, maxArgs, len(expr.Arguments))
		}
		return false
	}
	return true
}

// callArgumentTypes expands statically sized spreads. A runtime-sized array or
// parameter pack is accepted only when the candidate set has a native
// variadic destination, per rules/declarations/functions.md section 35.
func (a *Analyzer) callArgumentTypes(args []ast.Expression, allowVariadicSpread bool) ([]Type, []ast.Expression, []bool, []bool, bool) {
	types := []Type{}
	expressions := []ast.Expression{}
	preparedSpreadValues := []bool{}
	runtimeSpreadValues := []bool{}
	for _, arg := range args {
		if move, spread, consuming := consumingPackSpread(arg); consuming {
			// `<-values...` moves a complete owned pack into the trailing pack
			// of the selected callee (functions.md §38A(7)(3–4),(7)).
			argType, _ := a.inferExpression(spread.Value)
			if argType.Kind == InvalidType {
				return nil, nil, nil, nil, false
			}
			if argType.Kind != VariadicPackType || argType.Element == nil || argType.Element.Kind == ReferenceType {
				a.reportInvalidExplicitMove(move.Token, "Only a currently owned native parameter pack can be spread with `<-`: drop `<-` to lend it, or spread an owned pack.", "<-%s... needs a complete, currently owned native parameter pack; %s cannot be spread consumingly", spread.Value.String(), typeDisplayName(argType))
				return nil, nil, nil, nil, false
			}
			if !allowVariadicSpread {
				a.addErrorAtToken(spread.Token, "cannot spread %s into fixed-arity call; expansion count is not known at compile time", typeDisplayName(argType))
				return nil, nil, nil, nil, false
			}
			types = append(types, *argType.Element)
			expressions = append(expressions, spread.Value)
			preparedSpreadValues = append(preparedSpreadValues, true)
			runtimeSpreadValues = append(runtimeSpreadValues, true)
			continue
		}
		if spread, ok := arg.(*ast.SpreadExpression); ok {
			argType, _ := a.inferExpression(spread.Value)
			if argType.Kind == InvalidType {
				return nil, nil, nil, nil, false
			}
			sourceDisplay := typeDisplayName(argType)
			argType = dereferenceType(argType)
			if argType.Element == nil || (argType.Kind != ArrayType && argType.Kind != SliceType && argType.Kind != VariadicPackType) {
				a.addErrorAtToken(spread.Token, "cannot spread %s into fixed-arity call; expansion count is not known at compile time", sourceDisplay)
				return nil, nil, nil, nil, false
			}
			if argType.Kind == VariadicPackType || argType.Kind == SliceType || (argType.Kind == ArrayType && arrayShapeOf(argType) == ArrayShapeDynamic) {
				if allowVariadicSpread {
					if !implicitlyCopyable(*argType.Element) {
						a.reportInvalidExplicitMove(spread.Token, fmt.Sprintf("Spreading %s would read its non-copyable elements by value: pass the elements individually with `<-`, or spread a pack of copyable values.", sourceDisplay), "cannot spread %s into function arguments; indexed expansion would require unsupported consuming element reads", sourceDisplay)
						return nil, nil, nil, nil, false
					}
					// A dynamic source contributes elements of its element type to
					// the trailing pack. The call checker validates that no fixed
					// parameter is left unsupplied before accepting this form.
					types = append(types, *argType.Element)
					expressions = append(expressions, a.spreadElement(spread, *argType.Element, -1))
					preparedSpreadValues = append(preparedSpreadValues, true)
					runtimeSpreadValues = append(runtimeSpreadValues, true)
					continue
				}
				a.addErrorAtToken(spread.Token, "cannot spread %s into fixed-arity call; expansion count is not known at compile time", sourceDisplay)
				return nil, nil, nil, nil, false
			}
			if !implicitlyCopyable(*argType.Element) {
				a.reportInvalidExplicitMove(spread.Token, fmt.Sprintf("Spreading %s would read its non-copyable elements by value: pass the elements individually with `<-`, or spread a pack of copyable values.", sourceDisplay), "cannot spread %s into function arguments; indexed expansion would require unsupported consuming element reads", sourceDisplay)
				return nil, nil, nil, nil, false
			}
			length, representable := legacyArrayLength(argType)
			if !representable {
				a.addErrorAtToken(spread.Token, "cannot spread %s into fixed-arity call; exact expansion exceeds the call-arity limit", sourceDisplay)
				return nil, nil, nil, nil, false
			}
			a.recordSpreadReferent(spread, argType)
			for i := int64(0); i < length; i++ {
				types = append(types, *argType.Element)
				expressions = append(expressions, a.spreadElement(spread, *argType.Element, i))
				preparedSpreadValues = append(preparedSpreadValues, true)
				runtimeSpreadValues = append(runtimeSpreadValues, false)
			}
			continue
		}
		if a.deferredContextualArguments[arg] {
			// Typed from the selected overload's parameter (MD-027).
			types = append(types, Type{Kind: InvalidType, Name: "contextual"})
			expressions = append(expressions, arg)
			preparedSpreadValues = append(preparedSpreadValues, false)
			runtimeSpreadValues = append(runtimeSpreadValues, false)
			continue
		}
		argType, _ := a.inferCallArgumentExpression(arg)
		if argType.Kind == InvalidType {
			return nil, nil, nil, nil, false
		}
		types = append(types, argType)
		expressions = append(expressions, arg)
		preparedSpreadValues = append(preparedSpreadValues, false)
		runtimeSpreadValues = append(runtimeSpreadValues, false)
	}
	return types, expressions, preparedSpreadValues, runtimeSpreadValues, true
}

// inheritedCoreMethodCallName resolves an ordinary privileged-core method
// through a named receiver's underlying-type chain without converting the
// receiver or erasing its nominal identity.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Lookup order", item 4
//   - rules/compiler/compiler_known_members.md — "Named and related types"
//   - rules/library/core-library.md — §5 "String"
func (a *Analyzer) inheritedCoreMethodCallName(expr *ast.CallExpression) (string, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || a.expressionNamesType(member.Object) {
		return "", false
	}
	receiver, _ := a.inferExpression(member.Object)
	receiver = dereferenceType(receiver)
	if receiver.Kind != StringType || !receiver.Named {
		return "", false
	}
	for _, owner := range a.relatedUnderlyingTypes(receiver) {
		name := owner.Name + "." + member.Property.Value
		for _, function := range a.functions[name] {
			if function.ImplTarget == owner.Name && !function.Static && a.isTrustedCoreSourceToken(function.Token) {
				return name, true
			}
		}
	}
	return "", false
}

// relatedUnderlyingTypes returns the declared underlying-type chain used only
// for representation-compatible compiler/core member inheritance.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Named and related types"
func (a *Analyzer) relatedUnderlyingTypes(typ Type) []Type {
	related := []Type{}
	seen := map[string]bool{}
	for typ.Underlying != "" && !seen[typ.Underlying] {
		seen[typ.Underlying] = true
		underlying, ok := a.types[typ.Underlying]
		if !ok || underlying.Kind == InvalidType {
			break
		}
		related = append(related, underlying)
		typ = underlying
	}
	return related
}

type methodReceiverInfo struct {
	Type   Type
	Symbol *Symbol
	// Expr is the explicit receiver expression; a fresh owned temporary may
	// be borrowed as the receiver for the call (MD-076).
	Expr ast.Expression
}

func (a *Analyzer) callArgumentTypesForFunction(_ Function, sourceArgTypes []Type, _ methodReceiverInfo, _ bool) []Type {
	return sourceArgTypes
}

func functionUsesReceiver(function Function) bool {
	// rules/declarations/static.md, receiver semantics; correction15.md keeps an
	// owning type for qualification without inventing a receiver for static fn.
	return function.ImplTarget != "" && !function.Static
}

// expressionNamesType distinguishes type-qualified access from an indexed
// value, respecting visible value bindings before the type registry.
// Rules: rules/declarations/generics.md — §§9,18,20;
// rules/foundations/names_scopes_visibility.md — §17.
func (a *Analyzer) expressionNamesType(expr ast.Expression) bool {
	// A parser-retained Type[T].Method[U] ambiguity is type-qualified only
	// when its base resolves to a type, never an ordinary indexed value.
	// Rules: rules/declarations/generics.md — §§9,18,20.
	if indexed, ok := expr.(*ast.IndexExpression); ok {
		return a.expressionNamesType(indexed.Left)
	}
	if ident, ok := expr.(*ast.Identifier); ok {
		if _, exists := a.symbols.lookup(ident.Value); exists {
			return false
		}
	}
	typeName, ok := typePathFromExpression(expr)
	if !ok {
		return false
	}
	if _, exists := a.types[a.resolveTypeName(typeName)]; exists {
		return true
	}
	_, parameter := a.genericParameterOwner(expr)
	return parameter
}

func (a *Analyzer) canWriteThroughSymbol(symbol Symbol) bool {
	if symbol.Type.Kind == ReferenceType {
		return symbol.Type.ReferenceMutable
	}
	return symbol.Mutable
}

func lookupUnionVariant(typ Type, name string) (UnionVariant, bool) {
	for _, variant := range typ.UnionVariants {
		if variant.Name == name {
			return variant, true
		}
	}
	return UnionVariant{}, false
}

func splitUnionVariantTypeName(name string) (string, string, bool) {
	idx := strings.LastIndex(name, ".")
	if idx <= 0 || idx == len(name)-1 {
		return "", "", false
	}
	return name[:idx], name[idx+1:], true
}

// explicitGenericFunctionInstance binds the source-visible positional prefix
// before inferring every remaining parameter from call arguments and permitted
// expected-result context. Explicit bindings remain authoritative; ordinary
// argument compatibility reports any later concrete mismatch.
//
// Rules:
//   - rules/declarations/generics.md — §20 "Partial explicit generic arguments"
//   - rules/declarations/generics.md — §29 "Overload resolution"
//   - rules/declarations/generics.md — §33 "Sema requirements"
func (a *Analyzer) explicitGenericFunctionInstance(function Function, refs []*ast.TypeReference, argTypes []Type, expected Type) (Function, bool, bool) {
	if function.GenericTypePack != "" {
		instance, ok := a.inferTypePackCall(function, refs, argTypes, expected)
		return instance, !ok, ok
	}
	if len(refs) > len(function.GenericParameters) || !functionAcceptsArgumentCount(function, len(argTypes)) {
		return Function{}, false, false
	}

	substitution := genericInferenceBindings(function)
	fixed := map[string]struct{}{}
	for name := range substitution {
		fixed[name] = struct{}{}
	}
	for i, ref := range refs {
		typ, ok := a.resolveType(ref)
		if !ok {
			return Function{}, false, false
		}
		name := function.GenericParameters[i]
		substitution[name] = typ
		fixed[name] = struct{}{}
	}

	for i, argType := range argTypes {
		parameter, parameterOK := functionParameterForArgument(function, i)
		pattern := parameter.Type
		if parameterOK && !typePackPatternNeedsInference(pattern) {
			continue
		}
		if parameterOK && pattern.Kind == ReferenceType && pattern.Element != nil && argType.Kind != ReferenceType {
			// Implicit call-site borrow (borrowing.md §15.2).
			pattern = *pattern.Element
		}
		if parameterOK {
			argType = a.conformingViewArgument(pattern, argType, substitution)
		}
		if !parameterOK || !inferGenericTypeSubstitutionWithFixed(pattern, argType, substitution, fixed) {
			return Function{}, true, false
		}
	}
	if expected.Kind != InvalidType && expected.Kind != "" {
		if !inferGenericTypeSubstitutionWithFixed(function.ReturnType, expected, substitution, fixed) {
			return Function{}, true, false
		}
	}
	for _, name := range function.GenericParameters {
		if _, ok := substitution[name]; !ok {
			return Function{}, true, false
		}
	}

	return a.instantiateGenericFunction(function, substitution), false, true
}

// genericFunctionConstraintFailure verifies every concrete generic function
// substitution against the template's declared interface constraints. A
// matching member shape without an explicit and valid implements relationship
// is deliberately insufficient.
//
// Rules:
//   - rules/declarations/generics.md — §14 "Constraint satisfaction"
//   - rules/declarations/generics.md — §29 "Overload resolution"
//   - rules/declarations/interfaces.md — §4 "Explicit conformance"
func (a *Analyzer) genericFunctionConstraintFailure(function Function, substitution map[string]Type) *GenericConstraintFailure {
	for _, constraint := range function.GenericConstraints {
		argument, exists := substitution[constraint.Parameter]
		if !exists {
			continue
		}
		required := substituteGenericType(constraint.Interface, substitution)
		arguments := []Type{argument}
		if argument.Kind == GenericTypePackType && len(argument.GenericConstraints) == 0 {
			// Every element of a resolved pack satisfies the constraint on its
			// own (rules/declarations/generics.md — §16A(4)).
			arguments = argument.TypeArgs
		}
		for _, argument := range arguments {
			// A forwarded template parameter satisfies the constraint its own
			// declaration guarantees; each concrete specialization was checked
			// at its call (rules/declarations/generics.md — §14).
			if !genericArgumentGuaranteesConstraint(argument, required) && !a.satisfiesGenericConstraint(argument, required) {
				return &GenericConstraintFailure{
					Parameter: constraint.Parameter,
					Argument:  argument,
					Interface: required,
				}
			}
		}
	}
	return nil
}

// genericArgumentGuaranteesConstraint reports whether a template parameter
// used as a generic argument already carries the required interface among
// its own declared constraints or the interfaces they inherit.
// Rules: rules/declarations/generics.md — § 14; rules/declarations/interfaces.md — § 5.
func genericArgumentGuaranteesConstraint(argument, required Type) bool {
	if argument.Kind != GenericType && argument.Kind != GenericTypePackType {
		return false
	}
	for _, constraint := range argument.GenericConstraints {
		if interfaceIncludesConstraint(constraint.Interface, required, map[string]bool{}) {
			return true
		}
	}
	return false
}

func genericTypeInstanceKey(typ Type) genericInstanceKey {
	return genericInstanceKey{
		Declaration:    typeDeclarationIdentity(typ),
		Arguments:      canonicalTypeArgumentsKey(typ.TypeArgs),
		ConstArguments: canonicalConstArgumentsKey(typ.ConstArgs),
	}
}

func canonicalConstArgumentsKey(args []int64) string {
	parts := make([]string, 0, len(args))
	for _, arg := range args {
		parts = append(parts, strconv.FormatInt(arg, 10))
	}
	return strings.Join(parts, ",")
}

func genericFunctionInstanceKey(function Function, substitution map[string]Type) genericInstanceKey {
	args := make([]Type, 0, len(function.GenericParameters))
	for _, name := range function.GenericParameters {
		args = append(args, substitution[name])
	}
	return genericInstanceKey{
		Declaration: functionDeclarationIdentity(function),
		Arguments:   canonicalTypeArgumentsKey(args),
	}
}

func functionDeclarationIdentity(function Function) string {
	// The file distinguishes overloads at the same position of two sources.
	return fmt.Sprintf("%s:fn:%s:%s:%d:%d", function.Module, function.Name, function.Token.File, function.Token.Line, function.Token.Column)
}

func (a *Analyzer) resolveFunctionValueInitializer(target Type, expr ast.Expression) (Type, bool) {
	ident, functions := a.namedFunctionValues(expr)
	if len(functions) == 0 {
		return Type{}, false
	}

	matches := []Function{}
	for _, function := range functions {
		fnType := functionTypeFromFunction(function)
		if sameFunctionType(target, fnType) {
			matches = append(matches, function)
		}
	}

	if len(matches) == 1 {
		a.bindDefinition(ident.Token, matches[0].Token)
		if a.rejectUnsafeFunctionValue(ident, matches[0]) {
			return Type{Kind: InvalidType}, true
		}
		a.selectFunctionValue(expr, ident, matches[0])
		return functionTypeFromFunction(matches[0]), true
	}
	if len(matches) > 1 {
		a.addErrorAtToken(ident.Token, "ambiguous function value %s; explicit function type required", ident.Value)
		return Type{Kind: InvalidType}, true
	}

	return functionTypeFromFunction(functions[0]), true
}

func functionTypeFromFunction(function Function) Type {
	params := make([]Type, 0, len(function.Parameters))
	modes := make([]bool, 0, len(function.Parameters))
	for _, param := range function.Parameters {
		params = append(params, param.Type)
		modes = append(modes, param.Consuming)
	}
	capability := functionCallableCapability(function)
	typ := Type{
		Name:                       functionTypeName(params, function.ReturnType, capability, functionHasVariadicParameter(function)),
		Kind:                       FunctionType,
		FunctionParameterTypes:     params,
		FunctionReturnType:         &function.ReturnType,
		FunctionCapability:         capability,
		FunctionVariadic:           functionHasVariadicParameter(function),
		FunctionParameterConsuming: modes,
		DeclarationToken:           function.Token,
		FunctionGuarantees:         function.CallableGuarantees,
	}
	// MD-138 § 6: a declared contract is the value's requirement identity;
	// an inferred one stays bound to the function body until resolved, and a
	// foreign or bodiless declaration requires nothing.
	switch {
	case function.ExecutionRequirements != nil:
		typ.FunctionRequirements = append([]string(nil), function.ExecutionRequirements...)
		typ.Name = typeDisplayName(typ)
	case function.Extern || function.CompilerKnownID != "" || function.CompilerInternal:
		typ.FunctionRequirements = []string{}
	default:
		typ.FunctionRequirementBody = callableBodyID(function)
	}
	typ.Name = typeDisplayName(typ)
	return typ
}

// functionHasVariadicParameter preserves the callable-shape distinction from
// rules/declarations/functions.md section 37 for first-class function values.
func functionHasVariadicParameter(function Function) bool {
	_, ok := functionVariadicParameter(function)
	return ok
}

// functionTypeAcceptsArgumentCount applies the native pack arity rule from
// rules/declarations/functions.md section 28 to a function value.
func functionTypeAcceptsArgumentCount(typ Type, argumentCount int) bool {
	if typ.FunctionVariadic {
		return argumentCount >= len(typ.FunctionParameterTypes)-1
	}
	return argumentCount == len(typ.FunctionParameterTypes)
}

// functionTypeParameterForArgument maps trailing arguments to the element type
// of a first-class native variadic callable under functions.md section 37.
func functionTypeParameterForArgument(typ Type, argumentIndex int) (Type, bool) {
	if argumentIndex < 0 {
		return Type{}, false
	}
	fixedCount := len(typ.FunctionParameterTypes)
	if typ.FunctionVariadic {
		fixedCount--
	}
	if argumentIndex < fixedCount {
		return typ.FunctionParameterTypes[argumentIndex], true
	}
	if typ.FunctionVariadic && len(typ.FunctionParameterTypes) > 0 {
		return typ.FunctionParameterTypes[len(typ.FunctionParameterTypes)-1], true
	}
	return Type{}, false
}

// functionCallableCapability projects ordinary shared/mutable method authority
// into a bound callable type; consuming callable values have their own Type
// capability and never originate from a whole-self receiver contract.
// Rules: rules/declarations/functions.md — §§22,24–25;
// rules/memory/ownership.md — §9.
func functionCallableCapability(function Function) CallableCapability {
	if function.ReceiverMutable {
		return CallableMutable
	}
	return CallableShared
}

func (a *Analyzer) canAccessDeclaredName(name string, declarationModule string) bool {
	return canAccessDeclaredNameFromModule(name, declarationModule, a.currentModule)
}

func canAccessDeclaredNameFromModule(name string, declarationModule string, accessingModule string) bool {
	base := visibilityBaseName(name)
	if !strings.HasPrefix(base, "_") {
		return true
	}
	if declarationModule == "" || accessingModule == "" {
		return declarationModule == accessingModule
	}
	if moduleRoot(accessingModule) == "io" && moduleRoot(declarationModule) == "platform" {
		return true
	}
	if strings.HasPrefix(base, "__") {
		return accessingModule == declarationModule
	}
	return moduleRoot(accessingModule) == moduleRoot(declarationModule)
}

func visibilityBaseName(name string) string {
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		return name[idx+1:]
	}
	return name
}

func moduleRoot(module string) string {
	if idx := strings.Index(module, "."); idx >= 0 {
		return module[:idx]
	}
	return module
}

func callExpressionName(expr *ast.CallExpression) string {
	if expr.Callee != nil {
		if name, ok := typePathFromExpression(expr.Callee); ok {
			return name
		}
	}
	if expr.Function != nil {
		return expr.Function.Value
	}
	return ""
}

func (a *Analyzer) implScopedFunctionName(name string) (string, bool) {
	if a.currentImplTarget == "" || name == "" || strings.Contains(name, ".") {
		return "", false
	}
	return a.currentImplTarget + "." + name, true
}

type overloadMatch struct {
	Function Function
	Rank     int
}

func overloadArgumentRank(param Type, arg Type) int {
	if sameConcreteType(param, arg) {
		return 0
	}
	return 1
}

func bestOverloadMatches(matches []overloadMatch) []overloadMatch {
	if len(matches) == 0 {
		return nil
	}

	bestRank := matches[0].Rank
	for _, match := range matches[1:] {
		if match.Rank < bestRank {
			bestRank = match.Rank
		}
	}

	best := []overloadMatch{}
	for _, match := range matches {
		if match.Rank == bestRank {
			best = append(best, match)
		}
	}
	// rules/declarations/functions.md section 37: once ordinary conversion
	// ranking ties, the fixed-arity overload wins over a native variadic one.
	if len(best) > 1 {
		fixed := make([]overloadMatch, 0, len(best))
		for _, match := range best {
			if _, variadic := functionVariadicParameter(match.Function); !variadic {
				fixed = append(fixed, match)
			}
		}
		if len(fixed) > 0 {
			return fixed
		}
	}
	return best
}

func formatFunctionArities(functions []Function) string {
	seen := map[string]bool{}
	out := ""
	for _, function := range functions {
		arity := fmt.Sprintf("%d", len(function.Parameters))
		if _, variadic := functionVariadicParameter(function); variadic {
			arity = fmt.Sprintf("at least %d", functionFixedParameterCount(function))
		} else if function.CVariadic {
			arity = fmt.Sprintf("at least %d", len(DeclaredParameters(function)))
		}
		if seen[arity] {
			continue
		}
		seen[arity] = true
		if out != "" {
			out += " or "
		}
		out += arity
	}
	return out
}

// validateConstantIntegerConversion proves an explicitly converted
// compile-time integer in the canonical MD-012 order: first the intrinsic
// target-domain check of the underlying representation, which stops on
// failure, then the declared contracts of a constrained named target in
// source order. A compile-time-known invalid value is diagnosed here instead
// of being lowered into a runtime failure. Runtime conversions keep their
// checked-conversion planning.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — §§ 4.9–4.24
//   - rules/types/types.md — "Explicit conversions"
//   - rules/types/types.md — "int and uint"
func (a *Analyzer) validateConstantIntegerConversion(target Type, source Type, expression ast.Expression) bool {
	if !isIntegerType(target) || !isIntegerType(source) {
		return true
	}
	value, known := a.integerConstantValue(expression)
	if !known {
		return true
	}
	representation, _, ok := a.integerRepresentation(target)
	if !ok {
		return true
	}
	// Intrinsic representability belongs to the underlying primitive domain,
	// not to a contract of the named type.
	if target.Named && representation.Name != "" && representation.Name != target.Name {
		representation.Name = representation.Name + " (the representation of " + target.Name + ")"
	} else {
		representation.Name = target.Name
	}
	representation.Contracts = nil
	if a.checkIntegerValueRange(representation, value, expressionToken(expression)) {
		return false
	}
	if len(target.Contracts) == 0 {
		return true
	}
	return !a.checkIntegerValueRange(target, value, expressionToken(expression))
}

// enumConversionResultType validates explicit construction from the enum's
// integer or string underlying family and selects direct versus Result-valued
// runtime conversion.
//
// Rules:
//   - rules/declarations/enums.md — "Conversions"
//   - rules/declarations/enums.md — "String to string-backed enum"
func (a *Analyzer) enumConversionResultType(target Type, sourceType Type, source ast.Expression) (Type, bool) {
	if target.Underlying == "string" {
		if sourceType.Kind != StringType || sourceType.Named {
			return Type{Kind: InvalidType}, false
		}
		constant, outcome := a.semanticCompileTimeConstant(source)
		if outcome == compileTimeEvaluated && constant.Kind == StringType && !constant.NominalText {
			for _, enumCase := range target.EnumConsts {
				if enumCase.StringValue != nil && *enumCase.StringValue == constant.String {
					return target, true
				}
			}
			a.reportUndeclaredStringEnumValue(expressionToken(source), target, constant.String)
			return Type{Kind: InvalidType}, false
		}
		if domain, proven := a.provenStringDomain(source); proven && len(domain) > 0 {
			declared := enumStringDomain(target)
			if !slices.ContainsFunc(domain, func(value string) bool { return !slices.Contains(declared, value) }) {
				if a.provenEnumStrings == nil {
					a.provenEnumStrings = map[ast.Expression][]string{}
				}
				a.provenEnumStrings[source] = domain
				return target, true
			}
		}
		return a.fallibleEnumConversionType(target), true
	}
	if enumIsOpen(target) {
		if value, constant := a.integerConstantValue(source); constant {
			return target, !a.checkIntegerValueRange(target, value, expressionToken(source))
		}
		if sourceType.MinInteger != nil && sourceType.MaxInteger != nil &&
			target.MinInteger != nil && target.MaxInteger != nil &&
			sourceType.MinInteger.Cmp(target.MinInteger) >= 0 &&
			sourceType.MaxInteger.Cmp(target.MaxInteger) <= 0 {
			return target, true
		}
		return a.fallibleEnumConversionType(target), true
	}
	value, constant := a.integerConstantValue(source)
	if !constant {
		return a.fallibleEnumConversionType(target), true
	}
	if a.checkIntegerValueRange(target, value, expressionToken(source)) {
		return Type{Kind: InvalidType}, false
	}
	for _, enumCase := range target.EnumConsts {
		if enumCase.Value != nil && enumCase.Value.Cmp(value) == 0 {
			return target, true
		}
	}
	a.addErrorAtToken(expressionToken(source), "integer value %s is not a declared value of closed enum %s", value.String(), target.Name)
	return Type{Kind: InvalidType}, false
}

func (a *Analyzer) fallibleEnumConversionType(target Type) Type {
	errorType := a.types["EnumValueError"]
	return Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{target, errorType}}
}

// commitFallibleBoundsIndex publishes positive evidence only after the complete
// try construct has validated. This keeps invalid try syntax from erasing the
// ordinary MayBoundsPanic effect. See Package 14 section 54.
func (a *Analyzer) commitFallibleBoundsIndex(index *ast.IndexExpression, plan ResolvedArrayIndexPlan, errorType Type) {
	if plan.CheckKind == ArrayIndexRuntimeCheck {
		plan.FailureMode = ArrayIndexFailureFallible
	}
	plan.ErrorType = errorType
	a.recordResolvedArrayIndexPlan(index, plan)
	a.recordArrayIndexEffect(index, plan)
}

// analyzeTryHandlers builds the failure-only resolved Result handler plan,
// rejects explicit success arms, and diagnoses unguarded handlers covered by
// an earlier catch-all, identical variant, or the complete set of earlier
// variants of a closed enum error.
// The current plan still requires exhaustive handlers; partial propagation
// remains to be implemented separately.
//
// Rules:
//   - rules/errors/errorhandling.md — §§15.1, 17–18 "Success handlers", "Err(_)", and reachability
//   - rules/control-flow/flowcontrol_match.md — Result error patterns
//   - rules/tooling/diagnostics.md — §26 "Ownership and error-handling diagnostic quality"
//   - rules/corrections/applied/correction20-20260823.md — Err(_) discard
func (a *Analyzer) analyzeTryHandlers(expr *ast.TryExpression, resultType Type) (ResolvedTryPlan, bool) {
	successType := resultType.TypeArgs[0]
	errorType := resultType.TypeArgs[1]
	plan := ResolvedTryPlan{SuccessType: successType, ErrorType: errorType}
	errorsBefore := len(a.errors)
	errorCatchAllSeen := false
	var errorCatchAllToken lexer.Token
	matchedVariants := map[string]lexer.Token{}
	var lastVariantToken lexer.Token

	var arithmeticVariants map[string]bool
	arithmeticKnown, arithmeticChecked := false, false
	for sourceIndex, handler := range expr.Handlers {
		_, bindingName, variantName, bindingType, ok := a.analyzeTryHandlerPattern(handler, errorType)
		if !ok {
			continue
		}
		// MD-042 § 9: failure provenance may make a typed handler inactive.
		if variantName != "" && errorType.Kind == EnumType && errorType.Name == "ArithmeticError" {
			if !arithmeticChecked {
				arithmeticVariants, arithmeticKnown = a.provenArithmeticFailureVariants(expr)
				arithmeticChecked = true
			}
			if arithmeticKnown && !arithmeticVariants[variantName] {
				a.reportInactiveTryHandler(handler, errorType, variantName, arithmeticVariants)
			}
		}

		if errorCatchAllSeen {
			a.addErrorAtTokenWithPreviousID(handler.Token, errorCatchAllToken,
				diagnostics.UnreachableTryHandler,
				"unreachable try handler: an earlier Err catch-all already handles this error")
			continue
		}
		// rules/errors/errorhandling.md — §19: a guarded handler is not assumed
		// to cover its pattern, so it neither ends reachability nor counts
		// toward variant coverage.
		guarded := handler.Guard != nil

		// An MD-029 payload binding selects one variant; only a whole-error
		// binding is a catch-all.
		if bindingName != "" && variantName == "" && !guarded {
			errorCatchAllSeen = true
			errorCatchAllToken = handler.Token
		}
		if variantName != "" {
			if previous, exists := matchedVariants[variantName]; exists {
				a.addErrorAtTokenWithPreviousID(handler.Token, previous,
					diagnostics.UnreachableTryHandler,
					"unreachable try handler: an earlier Err(%s) handler already handles this error variant", variantName)
				continue
			}
		}
		if (bindingName != "" || guarded) && errorType.Kind == EnumType && len(errorType.EnumValues) > 0 &&
			len(matchedVariants) == len(errorType.EnumValues) {
			a.addErrorAtTokenWithPreviousID(handler.Token, lastVariantToken,
				diagnostics.UnreachableTryHandler,
				"unreachable try handler: earlier Err handlers already cover every variant of %s", typeDisplayName(errorType))
			continue
		}
		if variantName != "" && !guarded {
			matchedVariants[variantName] = handler.Token
			lastVariantToken = handler.Token
		}

		patternKind := TryHandlerErrVariant
		if bindingName != "" && variantName == "" {
			patternKind = TryHandlerErrCatchAll
		}
		fieldBindings := a.tryHandlerFields[handler]
		resolvedBindingName := bindingName
		payloadDiscard := false
		if bindingName == "_" {
			// The resolved plan represents discard by the absence of a binding;
			// underscore is only the source-level catch-all marker (correction20.md).
			resolvedBindingName = ""
			payloadDiscard = true
		}
		flow := a.analyzeTryHandlerBodyInPosition(expr, handler, successType, bindingType, resolvedBindingName)
		blockValue := handler.BlockBody != nil && flow == TryHandlerProducesValue && successType.Kind != VoidType && !a.statementTries[expr]
		narrowed := errorType.Kind == ErrorRootType && variantName != ""
		classification := CopyClassificationOf(bindingType)
		bindingCopies := resolvedBindingName != "" && classification == CopyTrivial
		plan.Handlers = append(plan.Handlers, ResolvedTryHandler{PatternKind: patternKind, Variant: variantName, BindingName: resolvedBindingName, BindingType: bindingType, PayloadDiscard: payloadDiscard, Flow: flow, ResultType: successType, SourceIndex: sourceIndex, Guarded: guarded, BlockValue: blockValue, OpenErrorNarrowing: narrowed, BindingCopies: bindingCopies,
			ErrorPayload: variantName != "" && resolvedBindingName != "", FieldBindings: fieldBindings != nil, FieldBindingList: resolvedMatchFieldBindings(matchPatternInfo{FieldBindings: fieldBindings})})
	}

	if errorCatchAllSeen {
		plan.Exhaustive = true
		return plan, len(a.errors) == errorsBefore
	}
	if errorType.Kind == EnumType && len(errorType.EnumValues) > 0 && len(matchedVariants) >= len(errorType.EnumValues) {
		plan.Exhaustive = true
		return plan, len(a.errors) == errorsBefore
	}
	// MD-029: unguarded handlers for every variant of a closed union error,
	// including payload-carrying ones, cover the whole error channel.
	if errorType.Kind == UnionType && len(unhandledTryVariants(errorType, matchedVariants)) == 0 && len(errorType.UnionVariants) > 0 {
		plan.Exhaustive = true
		return plan, len(a.errors) == errorsBefore
	}
	if a.tryFailureSet != nil {
		// rules/errors/errorhandling.md §16 with §11: each failure-set member
		// left unhandled propagates on its own and must fit the channel.
		if a.failureSetResidualPropagates(expr, matchedVariants) {
			plan.ResidualPropagates = true
			plan.ResidualTestBoundary = a.tryPropagatesToTestBoundary()
			plan.EnclosingResultType = a.currentFunctionReturn
		}
		return plan, len(a.errors) == errorsBefore
	}

	// rules/errors/errorhandling.md — §16: try handlers are partial; the
	// unmatched failures continue through normal try propagation.
	if a.checkTryResidualPropagation(expr, errorType, unhandledTryVariants(errorType, matchedVariants)) {
		plan.ResidualPropagates = true
		plan.ResidualTestBoundary = a.tryPropagatesToTestBoundary()
		plan.EnclosingResultType = a.currentFunctionReturn
	}
	return plan, len(a.errors) == errorsBefore
}

// unhandledTryVariants lists the qualified enum error variants that no
// unguarded handler covers, in declaration order.
func unhandledTryVariants(errorType Type, matched map[string]lexer.Token) []string {
	if errorType.Kind == UnionType {
		missing := []string{}
		for _, variant := range errorType.UnionVariants {
			if _, covered := matched[variant.Name]; !covered {
				missing = append(missing, typeDisplayName(errorType)+"."+variant.Name)
			}
		}
		return missing
	}
	if errorType.Kind != EnumType {
		return nil
	}
	missing := []string{}
	for _, variant := range errorType.EnumValues {
		if _, covered := matched[variant]; !covered {
			missing = append(missing, typeDisplayName(errorType)+"."+variant)
		}
	}
	return missing
}

// checkTryResidualPropagation validates that the failures left unmatched by
// partial try handlers can propagate through the enclosing Result return,
// reporting a mentor diagnostic that names the unhandled failures otherwise.
//
// Rules:
//   - rules/errors/errorhandling.md — §12.1 "Result/error propagation", §16 "Partial handlers and implicit propagation"
//   - rules/errors/errorhandling.md — §30 "Diagnostics must act as a mentor", §32 "Cleanup and defer"
func (a *Analyzer) checkTryResidualPropagation(expr *ast.TryExpression, errorType Type, missing []string) bool {
	unhandled := "the remaining " + typeDisplayName(errorType) + " failures"
	if len(missing) > 0 {
		unhandled = strings.Join(missing, ", ")
	}
	switch {
	case a.tryPropagationLeavesDefer():
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.TryResidualUnpropagatable, deferredPropagationHelp(), "try handlers leave %s unhandled, and they cannot propagate from inside defer; add Err(_) => ... to handle the remaining errors", unhandled)
		return false
	case !a.inFunctionBody:
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.TryResidualUnpropagatable, "Handlers in a try are partial: failures they do not match leave the function through return Err. Add a catch-all Err(_) handler, or return a Result whose error channel accepts the remaining failures.", "try handlers leave %s unhandled, and they cannot propagate outside a function; add Err(_) => ... to handle the remaining errors", unhandled)
		return false
	case a.tryPropagatesToTestBoundary():
		// rules/errors/errorhandling.md §41: unmatched failures of a partial
		// handler set propagate like ordinary try to the test invocation
		// boundary, which records Failed and reports the unexpected error.
		return true
	case a.deferTryToBlockChannel(func() {
		if a.checkTryResidualPropagation(expr, errorType, missing) {
			a.patchResidualChannel(expr)
		}
	}):
		// grammar.md § 67A(4)–(5): the block's later returns decide the
		// channel; the check runs after the body.
		return true
	case a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2:
		a.addResidualChannelError(expr.Token, unhandled, "Handlers in a try are partial: failures they do not match leave the function through return Err. Add a catch-all Err(_) handler, or return a Result whose error channel accepts the remaining failures.", "try handlers leave %s unhandled; they would propagate with return Err, but this function returns %s; add Err(_) => ... to handle the remaining errors locally or return Result[%s, %s]",
			unhandled, typeDisplayName(a.currentFunctionReturn), typeDisplayName(a.currentFunctionReturn), typeDisplayName(errorType))
		return false
	case !a.canInitialize(a.currentFunctionReturn.TypeArgs[1], errorType, expr.Expression):
		a.addResidualChannelError(expr.Token, unhandled, "Handlers in a try are partial: failures they do not match leave the function through return Err. Add a catch-all Err(_) handler, or return a Result whose error channel accepts the remaining failures.", "try handlers leave %s unhandled; they would propagate with return Err, but this function returns %s; add Err(_) => ... or map %s to %s",
			unhandled, typeDisplayName(a.currentFunctionReturn), typeDisplayName(errorType), typeDisplayName(a.currentFunctionReturn.TypeArgs[1]))
		return false
	}
	return true
}

// analyzeTryHandlerPattern resolves the failure-pattern family allowed by a
// Result try and gives explicit Ok arms their focused migration diagnostic.
//
// Rules:
//   - rules/errors/errorhandling.md — §15.1 "Success handlers are forbidden"
//   - rules/errors/errorhandling.md — §17 "Err(_) and explicit error acknowledgement"
//   - rules/corrections/applied/grammar-errorhandling-correction-20260824.md — "Try handlers"
func (a *Analyzer) analyzeTryHandlerPattern(handler *ast.TryHandler, errorType Type) (kind string, bindingName string, variantName string, bindingType Type, ok bool) {
	switch pattern := handler.Pattern.(type) {
	case *ast.InvalidPattern:
		return "", "", "", Type{}, false
	case *ast.OkExpression:
		a.reportForbiddenTrySuccessHandler(pattern.Token, "Ok", "Err")
		return "", "", "", Type{}, false
	case *ast.ErrExpression:
		if isStructuredErrPattern(handler.ErrPattern) {
			return a.analyzeTryStructuredErrPattern(handler, errorType)
		}
		return a.analyzeTryErrHandlerPattern(pattern, errorType)
	default:
		a.addErrorAtTokenWithMetadata(expressionToken(handler.Pattern), diagnostics.InvalidTryHandlerPattern,
			"Write Err(_), Err(name), or Err(ErrorType.Variant) for the failures you want to handle.",
			"Result try handlers must use Err(...); success is implicit, so use match to handle both Ok and Err explicitly")
		return "", "", "", Type{}, false
	}
}

// rejectForbiddenOptionTrySuccessHandlers reports explicit Some arms before
// the broader Option-try vertical is available. Success is implicit in every
// try handler list, so this rule is independently enforceable now.
//
// Rules:
//   - rules/errors/errorhandling.md — §15.1 "Success handlers are forbidden"
//   - rules/corrections/applied/grammar-errorhandling-correction-20260824.md — "Try handlers"
//   - rules/tooling/diagnostics.md — §26 "Ownership and error-handling diagnostic quality"
func (a *Analyzer) rejectForbiddenOptionTrySuccessHandlers(expr *ast.TryExpression) bool {
	rejected := false
	for _, handler := range expr.Handlers {
		if name, token, ok := tryHandlerCallPatternName(handler.Pattern); ok && name == "Some" {
			a.reportForbiddenTrySuccessHandler(token, "Some", "None")
			rejected = true
		}
	}
	return rejected
}

// reportForbiddenTrySuccessHandler emits the shared mentor diagnostic for an
// explicit success arm in try; match is the construct for spelling both states.
//
// Rules:
//   - rules/errors/errorhandling.md — §15.1 "Success handlers are forbidden"
//   - rules/errors/errorhandling.md — §30 "Diagnostics must act as a mentor"
func (a *Analyzer) reportForbiddenTrySuccessHandler(token lexer.Token, success string, alternate string) {
	a.addErrorAtTokenWithMetadata(
		token,
		diagnostics.ForbiddenTrySuccessHandler,
		fmt.Sprintf("remove the %s arm, or use match to handle both %s and %s explicitly", success, success, alternate),
		"%s(...) is a success handler and is not allowed in try because success is implicit",
		success,
	)
}

// tryHandlerCallPatternName identifies constructor-shaped handler patterns
// that remain ordinary call expressions until contextual semantic resolution.
//
// Rules:
//   - rules/errors/errorhandling.md — §15.1 "Success handlers are forbidden"
//   - rules/corrections/applied/grammar-errorhandling-correction-20260824.md — "Try handlers"
func tryHandlerCallPatternName(pattern ast.Expression) (string, lexer.Token, bool) {
	call, ok := pattern.(*ast.CallExpression)
	if !ok {
		return "", lexer.Token{}, false
	}
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		return callee.Value, callee.Token, true
	case *ast.MemberExpression:
		if callee.Property != nil {
			return callee.Property.Value, callee.Property.Token, true
		}
	}
	return "", lexer.Token{}, false
}

func enumHasValue(typ Type, name string) bool {
	if typ.Kind != EnumType || typ.EnumConsts == nil {
		return false
	}
	_, ok := typ.EnumConsts[name]
	return ok
}

func rootPlaceReasonState(state placeAvailabilityStates, root string) placeAvailabilityStates {
	result := placeAvailabilityStates{}
	if root == "" {
		return result
	}
	for place, reason := range state {
		if place == root || strings.HasPrefix(place, root+".") || strings.HasPrefix(place, root+"[") {
			result[place] = reason
		}
	}
	return result
}

func (a *Analyzer) analyzeMatchStatement(stmt *ast.MatchStatement) {
	if stmt.Match == nil {
		return
	}
	a.analyzeMatch(stmt.Match, false)
}

type matchPatternInfo struct {
	// BorrowedSubject marks a match over a `ref`/`ref mut` subject, which owns
	// no payload to move (flowcontrol_match.md § 14).
	BorrowedSubject  bool
	BindingName      string
	BindingType      Type
	Kind             string
	Variant          string
	EnumNumericValue *big.Int
	EnumValueKey     string
	EnumCaseName     string
	VariantIndex     uint32
	PayloadVariant   string
	PayloadDiscard   bool
	PayloadPlace     Place
	// Subject is the matched value, whose references the payload keeps.
	Subject              ast.Expression
	PayloadMoves         bool
	PayloadBorrow        bool
	PayloadBorrowMutable bool
	PayloadToken         lexer.Token
	// PayloadBorrowToken identifies the ref keyword independently of the
	// declared payload name (borrowing.md §33(3), diagnostics.md §9).
	PayloadBorrowToken lexer.Token
	// PayloadNode is the bound identifier of the payload, the stable pattern
	// node (MatchPattern.Expression builds fresh wrappers) that keys a
	// borrow's resolved reference plan (P15-45) or a by-value binding's
	// transfer plan (P17-13).
	PayloadNode ast.Expression
	// InitializesSubject names a possibly-empty union subject binding that
	// this arm proves initialized (every variant arm of such a match).
	InitializesSubject string
	// FieldBindings are the shallow named-field bindings of a struct-like
	// union pattern (flowcontrol_match.md § 10).
	FieldBindings []matchFieldBinding
	// PayloadPlaceResolved records that the pattern already projected
	// PayloadPlace, as an MD-029 error pattern does through Err and the
	// selected variant (errorhandling.md § 15.3).
	PayloadPlaceResolved bool
}

// analyzeMatch validates patterns, exhaustiveness, branch state and an optional
// common value type. Incomplete recovery nodes produce InvalidType without
// inventing a match subject or terminating editor analysis.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — patterns, exhaustiveness and value arms
//   - rules/compiler/parser_recovery.md — "Core recovery principle" and "No semantic repair"
func (a *Analyzer) analyzeMatch(expr *ast.MatchExpression, valueContext bool) Type {
	if expr == nil || expr.Subject == nil {
		return Type{Kind: InvalidType}
	}
	analysisErrorCount := len(a.errors)
	subjectType, maybeEmptySubject := a.inferMatchSubject(expr.Subject)
	if subjectType.Kind == InvalidType {
		return Type{Kind: InvalidType}
	}
	previousTransaction := a.matchTransactionSource
	a.matchTransactionSource = nil
	if place, transactional := a.collectionTransactionSource(expr.Subject); transactional {
		a.matchTransactionSource = &place
		a.acceptCollectionTransaction(expr.Subject)
	}
	defer func() { a.matchTransactionSource = previousTransaction }()
	previousSpawnSubject := a.matchSpawnSubject
	a.matchSpawnSubject = unwrapSpawn(expr.Subject)
	defer func() { a.matchSpawnSubject = previousSpawnSubject }()
	// A constructed subject such as `Some(<-h)` owns what it was built from,
	// exactly like the same construction in a `let` initializer: the operands
	// it takes are moved when the subject is evaluated. A Place subject keeps
	// its owner; arm payload bindings decide what leaves it.
	if constructedMatchSubject(expr.Subject) {
		a.markMoveSource(expr.Subject)
	}
	// flowcontrol_match.md § 14: a `ref`/`ref mut` subject matches its
	// referent; payload bindings borrow or copy and never move.
	borrowedSubject := false
	if subjectType.Kind == ReferenceType && subjectType.Element != nil &&
		(subjectType.Element.Kind == UnionType || subjectType.Element.Kind == ResultType) {
		subjectType = *subjectType.Element
		borrowedSubject = true
	}
	if len(expr.Arms) == 0 {
		a.addErrorAtToken(expr.Token, "match requires at least one branch")
		return Type{Kind: InvalidType}
	}
	// rules/control-flow/flowcontrol_match.md section 30 reserves match for
	// structural and variant domains. Diagnose the subject once instead of
	// cascading into one non-structural-pattern error per true/false arm.
	if subjectType.Kind == BoolType {
		a.addErrorAtToken(expressionToken(expr.Subject), "match subject cannot be bool; use if and else for boolean control flow")
		return Type{Kind: InvalidType}
	}

	seenKinds := map[string]bool{}
	seenVariants := map[string]bool{}
	// plainKinds holds unguarded whole-state arms (Some(x), None, Ok(x),
	// Err(e)) without a narrowing error variant: only they cover a proven
	// Option/Result state.
	plainKinds := map[string]bool{}
	seenEnumValues := map[string]string{}
	guardedPayloadEnumValues := map[string]map[string]string{}
	catchAll := false
	plan := ResolvedMatchPlan{SubjectKind: resolvedMatchSubjectKind(subjectType), SubjectType: subjectType, ValueContext: valueContext}
	var resultType Type
	hasResultType := false
	beforeAssigned := copyAssigned(a.assigned)
	beforeMoveReasons := copyAvailabilityStates(a.availabilityStates)
	beforeClosedResources := copyResourceLifecycleStates(a.closedResources)
	beforeBorrows := copyBorrows(a.borrows)
	beforeLocalRefContainers := copyLocalRefContainers(a.localRefContainers)
	beforeArenaGenerations := copyArenaGenerations(a.arenaGenerations)
	branches := []branchAnalysis{}
	patternError := false
	seenEmpty := false
	// Constants and variant proofs every continuing arm ends with hold after
	// the match (constant_scopes.go, variant_state_joins.go). An arm without
	// a block leaves both as they were before the match.
	beforeConstants := copyConstInts(a.constInts)
	beforeVariants := a.currentKnownVariants()
	joinConstants := []map[string]*big.Int{}
	joinVariants := []knownVariantSet{}
	for _, arm := range expr.Arms {
		if arm != nil {
			a.wantBlockExitConstants(arm.BlockBody)
		}
	}
	armConstants := a.startConstantBranches()
	defer func() { armConstants.finishFirstIteration(a, false) }()
	addArmJoin := func(arm *ast.MatchArm, branch branchAnalysis) {
		if !branch.continues {
			return
		}
		if arm != nil && arm.BlockBody != nil {
			joinConstants = append(joinConstants, a.blockExitConstInts[arm.BlockBody])
			joinVariants = append(joinVariants, a.blockExitKnownVariants[arm.BlockBody])
			return
		}
		joinConstants = append(joinConstants, beforeConstants)
		joinVariants = append(joinVariants, beforeVariants)
	}
	defer func() {
		for _, arm := range expr.Arms {
			if arm != nil {
				delete(a.blockExitConstInts, arm.BlockBody)
			}
		}
	}()
	defer func() {
		a.mergeBranchExitConstants(joinConstants)
		a.assertKnownVariants(intersectKnownVariants(joinVariants))
	}()
	// MD-042: a soundly proven active variant restricts the reachable domain.
	provenActive := a.provenMatchVariant(expr.Subject, subjectType, maybeEmptySubject)
	provenVariant := ""
	if provenActive != nil {
		provenVariant = provenActive.Variant
	}
	addArmResult := func(arm *ast.MatchArm, armType Type) {
		if !valueContext || armType.Kind == InvalidType {
			return
		}
		body := arm.Body
		if body == nil {
			// A value-producing arm block yields its final expression (§ 21).
			if final, ok := tryHandlerBlockValue(arm.BlockBody); ok {
				body = final
			}
		}
		if !hasResultType {
			resultType = armType
			hasResultType = true
			return
		}
		if !a.canInitializeUnrecorded(resultType, armType, body) && !a.canInitializeUnrecorded(armType, resultType, body) {
			a.addErrorAtToken(expressionToken(body), "match arms must produce compatible types, got %s and %s", typeDisplayName(resultType), typeDisplayName(armType))
		}
	}
	previousArmValueContext := a.matchArmValueContext
	a.matchArmValueContext = valueContext
	defer func() { a.matchArmValueContext = previousArmValueContext }()
	previousArmExpectedResult := a.matchArmExpectedResult
	a.matchArmExpectedResult = Type{}
	if expected, ok := a.expectedExpressionTypes[expr]; ok && valueContext && expected.Kind == ResultType {
		a.matchArmExpectedResult = expected
	}
	defer func() { a.matchArmExpectedResult = previousArmExpectedResult }()

	for sourceIndex, arm := range expr.Arms {
		if arm == nil || arm.Pattern == nil {
			a.addErrorAtToken(expr.Token, "invalid match arm")
			patternError = true
			continue
		}
		if arm.Pattern.Kind == ast.MatchPatternEmpty {
			if !a.admitEmptyMatchArm(expr, arm, maybeEmptySubject, catchAll, &seenEmpty) {
				continue
			}
			armConstants.enter(a)
			armType, branch := a.analyzeMatchArmBody(arm, matchPatternInfo{})
			addArmJoin(arm, branch)
			branches = append(branches, branch)
			plan.Arms = append(plan.Arms, a.resolvedMatchArmFromAnalysis(subjectType, sourceIndex, arm, matchPatternInfo{}, armType))
			addArmResult(arm, armType)
			continue
		}
		var info matchPatternInfo
		var ok bool
		if arm.Pattern.Kind == ast.MatchPatternFields {
			info, ok = a.analyzeMatchFieldPattern(expr.Subject, arm.Pattern, subjectType)
		} else if isStructuredErrPattern(arm.Pattern) {
			info, ok = a.analyzeMatchErrPattern(expr.Subject, arm.Pattern, subjectType)
		} else {
			info, ok = a.analyzeMatchPattern(arm.Pattern.Expression(), subjectType)
		}
		if !ok {
			patternError = true
			continue
		}
		if maybeEmptySubject != "" && info.Kind != "catchall" {
			info.InitializesSubject = maybeEmptySubject
		}
		// An earlier unguarded Err fallback already handles every error, so a
		// later concrete-variant arm can never be selected; equally, an Err
		// fallback after arms covering every variant of a closed concrete error
		// can never be selected (MD-008, correction §§ 9.7–9.9).
		if isErrorVariantMatchKey(info.Variant) && seenKinds["Err"] {
			a.addErrorAtToken(arm.Token, "unreachable match arm; an earlier Err fallback already handles every error")
			continue
		}
		if info.Kind == "Err" && info.Variant == "" && subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 &&
			concreteErrorDomainCovered(subjectType.TypeArgs[1], seenVariants) {
			a.addErrorAtToken(arm.Token, "unreachable match arm; earlier Err arms already cover every variant of %s", typeDisplayName(subjectType.TypeArgs[1]))
			continue
		}
		if info.BindingName != "" && info.PayloadVariant != "" && !info.PayloadPlaceResolved {
			if subjectPlace, placeOK := a.matchSubjectPlace(expr.Subject); placeOK {
				payloadType := info.BindingType
				if info.PayloadBorrow && payloadType.Element != nil {
					payloadType = *payloadType.Element
				}
				info.PayloadPlace = unionPayloadPlace(subjectPlace, info.PayloadVariant, payloadType, info.PayloadToken)
				if info.PayloadBorrow {
					info.BindingType = a.referenceTypeWithOriginFromExpression(info.BindingType, expr.Subject)
					info.BindingType.ReferenceOriginMatchScoped = true
					info.BindingType.ReferenceOriginToken = info.PayloadToken
				}
			} else if info.PayloadBorrow && !borrowedSubject && constructedMatchSubject(expr.Subject) {
				// A fresh subject lives through the whole match (owner decisions
				// 2026-11-03 and 2026-11-07): the arm borrows its payload through
				// the subject's compiler-materialized temporary Place, and the
				// borrow ends with the arm, before the subject is destroyed.
				payloadType := info.BindingType
				if payloadType.Element != nil {
					payloadType = *payloadType.Element
				}
				subjectPlace := a.temporaryPlace(expr.Subject, subjectType, true)
				info.PayloadPlace = unionPayloadPlace(subjectPlace, info.PayloadVariant, payloadType, info.PayloadToken)
				info.BindingType.ReferenceOriginName = "temporary " + expr.Subject.String()
				info.BindingType.ReferenceOriginLocal = true
				info.BindingType.ReferenceOriginMatchScoped = true
				info.BindingType.ReferenceOriginToken = info.PayloadToken
			} else if info.PayloadBorrow {
				a.reportTemporaryPayloadBorrow(info.PayloadToken, "cannot borrow union payload from temporary match subject")
				info.BindingType = Type{Kind: InvalidType}
			}
			if (subjectType.Kind == UnionType || subjectType.Kind == ResultType) && !info.PayloadBorrow {
				info.PayloadMoves = requiresOwnershipTransfer(info.BindingType)
			}
			// A fresh subject has no Place, but its custom free still needs the
			// payload (destruction.md § 10.3).
			if info.PayloadMoves && info.PayloadPlace.Root == "" && subjectType.CustomFree &&
				a.rejectCustomFreePartialMove(Place{Root: info.PayloadVariant + " payload", CustomFreeOwner: subjectType.Name, CustomFreeOwnerPlace: "the match subject"}, info.PayloadToken) {
				info.PayloadMoves = false
			}
		}
		if catchAll {
			a.addErrorAtToken(arm.Token, "unreachable match arm")
			continue
		}
		guarded := arm.Guard != nil
		if guarded && matchPatternAlreadyCovered(info, seenKinds, seenVariants, seenEnumValues) {
			a.addErrorAtToken(arm.Token, "unreachable match arm")
			continue
		}
		if guarded {
			a.recordGuardedPayloadEnumCoverage(info, arm.Guard, guardedPayloadEnumValues, seenKinds, seenVariants)
		}
		if !guarded {
			if info.Kind == "catchall" {
				catchAll = true
			}
			if info.Kind != "" && info.Variant == "" && info.Kind != "catchall" {
				if seenKinds[info.Kind] {
					a.addErrorAtToken(arm.Token, "duplicate match arm for %s.%s", typeDisplayName(subjectType), info.Kind)
					continue
				}
				seenKinds[info.Kind] = true
				plainKinds[info.Kind] = true
			} else if info.Kind != "" {
				seenKinds[info.Kind] = true
			}
			if info.EnumValueKey != "" {
				key := info.EnumValueKey
				if previous, exists := seenEnumValues[key]; exists {
					a.addErrorAtTokenWithMetadata(arm.Token, diagnostics.UnreachableArm, "An earlier arm already matches every value of this one. Remove this arm or merge its body into the earlier one.", "unreachable enum match arm; underlying value is already covered by %s", previous)
					continue
				}
				seenEnumValues[key] = info.EnumCaseName
			} else if info.Variant != "" {
				if seenVariants[info.Variant] {
					if strings.HasPrefix(info.Variant, openErrorNarrowingPrefix) {
						a.addErrorAtToken(arm.Token, "duplicate match arm for Err(%s)", strings.TrimPrefix(info.Variant, openErrorNarrowingPrefix))
						continue
					}
					if strings.HasPrefix(info.Variant, concreteErrorVariantPrefix) {
						a.addErrorAtTokenWithMetadata(arm.Token, diagnostics.UnreachableArm, "An earlier arm already matches every value of this one. Remove this arm or merge its body into the earlier one.", "unreachable match arm; Err(%s) is already covered by an earlier arm", info.EnumCaseName)
						continue
					}
					a.addErrorAtToken(arm.Token, "duplicate match arm for %s.%s", typeDisplayName(subjectType), info.Variant)
					continue
				}
				seenVariants[info.Variant] = true
			}
		}

		provenInactive := provenVariant != "" && info.Kind == "variant" && info.Variant != "" && info.Variant != provenVariant
		if provenInactive {
			a.reportInactiveMatchArm(arm, expr.Subject, subjectType, info.Variant, provenVariant)
		}
		// An Option/Result arm outside the proven state is legal and warned
		// about; Semantic IR keeps it as an ordinary tested arm, since its
		// reachable-state proof covers union variants only.
		if top := matchArmTopState(subjectType, info); provenVariant != "" && top != "" && top != provenVariant {
			a.reportInactiveMatchArm(arm, expr.Subject, subjectType, top, provenVariant)
		}
		armRefinementCount := len(a.activeConditionFacts)
		if binding, state, known := matchArmResultState(expr.Subject, arm); known {
			a.recordResultStateFact(binding, state, arm.Pattern.Token)
		} else if binding, state, known := a.directResultArmState(expr.Subject, arm); known {
			a.recordResultStateFact(binding, state, arm.Pattern.Token)
			// Retain the canonical variant fact for mutable carriers too;
			// version tracking invalidates it if the arm writes the subject.
			// Rules: ownership.md §§20–21; flowcontrol_match.md §§5,13.
			a.assertKnownVariants(knownVariantSet{binding: state})
		}
		info.BorrowedSubject = borrowedSubject
		armConstants.enter(a)
		info.Subject = expr.Subject
		if !borrowedSubject {
			a.noteUnboundPayload(expr.Subject, subjectType, info, arm.Token)
		}
		armType, branch := a.analyzeMatchArmBody(arm, info)
		if subject, named := expr.Subject.(*ast.Identifier); named && !borrowedSubject && a.matchArmHoldsNothing(subject.Value, subjectType, info, seenKinds, seenVariants) {
			branch.emptied = map[string]bool{subject.Value: true}
		}
		a.activeConditionFacts = a.activeConditionFacts[:armRefinementCount]
		addArmJoin(arm, branch)
		branches = append(branches, branch)
		resolvedArm := a.resolvedMatchArmFromAnalysis(subjectType, sourceIndex, arm, info, armType)
		// Semantic IR carries reachable-state proofs for declared unions only
		// (semantic_ir.md § 71(6)); an Option/Result arm stays an ordinary
		// tested arm and only the diagnostic reports it.
		resolvedArm.ProvenInactive = provenInactive && !isOptionType(subjectType)
		if !guarded && (matchCoverageComplete(subjectType, catchAll, seenKinds, seenVariants, seenEnumValues) || provenVariant != "" && (seenVariants[provenVariant] || plainKinds[provenVariant])) {
			resolvedArm.ResidualAlwaysMatches = true
		}
		plan.Arms = append(plan.Arms, resolvedArm)
		addArmResult(arm, armType)
	}

	if armConstants.entered {
		armConstants.finish(a)
	}
	if catchAll && subjectType.Kind == ResultType && !seenKinds["Err"] &&
		!(len(subjectType.TypeArgs) == 2 && concreteErrorDomainCovered(subjectType.TypeArgs[1], seenVariants)) {
		a.addErrorAtToken(expr.Token, "catch-all pattern may not hide Err")
	}
	exhaustive := true
	if !patternError && !(provenVariant != "" && (seenVariants[provenVariant] || plainKinds[provenVariant])) {
		exhaustive = a.checkMatchExhaustive(expr, subjectType, catchAll, seenKinds, seenVariants, seenEnumValues)
	}
	if !patternError && maybeEmptySubject != "" && !seenEmpty && !catchAll {
		a.addErrorAtToken(expr.Token, "match on %s must handle its possibly empty state; add an empty arm or _", maybeEmptySubject)
		exhaustive = false
	}
	plan.EmptyStateReachable = maybeEmptySubject != ""
	if !patternError && catchAll {
		a.reportImplicitEmptyCatchAll(expr, maybeEmptySubject, plan.Arms)
	}
	if !isOptionType(subjectType) && subjectType.Kind == UnionType {
		plan.ProvenActiveVariant = provenVariant
		plan.ProvenActive = provenActive
	}
	recordPlan := true
	if !exhaustive {
		joinConstants = append(joinConstants, beforeConstants)
		joinVariants = append(joinVariants, beforeVariants)
		branches = append(branches, branchAnalysis{assigned: beforeAssigned, availabilityStates: beforeMoveReasons, closedResources: beforeClosedResources, borrows: beforeBorrows, localRefContainers: beforeLocalRefContainers, arenaGenerations: beforeArenaGenerations, continues: true})
	}
	branches = a.relateBranchEpochs(beforeArenaGenerations, branches...)
	a.assigned = mergeContinuingAssigned(beforeAssigned, branches...)
	a.availabilityStates = mergeContinuingMoveState(beforeMoveReasons, branches...)
	a.closedResources = mergeContinuingClosedResources(beforeClosedResources, branches...)
	a.borrows = mergeContinuingBorrows(beforeBorrows, branches...)
	a.localRefContainers = mergeContinuingLocalRefContainers(beforeLocalRefContainers, branches...)
	a.arenaGenerations = mergeContinuingArenaGenerations(beforeArenaGenerations, branches...)
	a.mergeContinuingReferenceOrigins(branches...)

	if valueContext {
		if !hasResultType {
			allArmsTerminate := !patternError && exhaustive && len(branches) > 0
			for _, branch := range branches {
				if branch.continues {
					allArmsTerminate = false
					break
				}
			}
			if allArmsTerminate {
				resultType = Type{Name: "never", Kind: NeverType}
				plan.ResultType = resultType
				plan.Exhaustive = true
				if recordPlan && plan.SubjectKind != "" && len(a.errors) == analysisErrorCount {
					a.resolvedMatchPlans[expr] = plan
					a.recordMatchSubjectPlace(expr, plan)
				}
				return resultType
			}
			// An arm or exhaustiveness error already explains the missing
			// value; this diagnostic is reported only on its own.
			// Rules: rules/control-flow/flowcontrol_match.md — § 20(1)–(3), § 39(2).
			if !patternError && len(a.errors) == analysisErrorCount {
				a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.MatchExpressionWithoutValue,
					"Give every arm that continues a result value of one common type, or end it with return, break or continue.",
					"match expression must produce a value")
			}
			return Type{Kind: InvalidType}
		}
		if typeCarriesReferenceOrigin(resultType) && resultType.ReferenceOriginMatchScoped {
			a.reportEscapeDiagnostic(expr.Token, resultType.ReferenceOriginToken, diagnostics.EscapeMatchPayload, "match expression cannot produce a branch-scoped union payload reference")
			return Type{Kind: InvalidType}
		}
		a.recordMatchValueOrigin(expr, resultType)
		plan.ResultType = resultType
		plan.Exhaustive = exhaustive
		if recordPlan && plan.SubjectKind != "" && exhaustive && len(a.errors) == analysisErrorCount {
			a.resolvedMatchPlans[expr] = plan
			a.recordMatchSubjectPlace(expr, plan)
		}
		return resultType
	}

	plan.ResultType = Type{Name: "void", Kind: VoidType}
	plan.Exhaustive = exhaustive
	if recordPlan && plan.SubjectKind != "" && exhaustive && len(a.errors) == analysisErrorCount {
		a.resolvedMatchPlans[expr] = plan
		a.recordMatchSubjectPlace(expr, plan)
	}
	// An error inside an arm body withholds the published plan, but coverage
	// and arm flow still decide termination; keeping them avoids a follow-on
	// "must return" diagnostic for a match whose arms all return.
	if recordPlan && plan.SubjectKind != "" && exhaustive && !patternError {
		a.matchTerminationPlans[expr] = plan
	}
	return Type{Name: "void", Kind: VoidType}
}

// recordGuardedPayloadEnumCoverage recognizes the narrow finite-domain proof
// formed by repeated whole-payload guards such as
// Some(value) where value == ClosedEnum.Member. A general guard never covers
// its pattern; the outer variant becomes covered only after equality guards
// cover every reachable underlying value class of the closed enum payload.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — Exhaustiveness
//   - rules/control-flow/flowcontrol_match.md — Guards
//   - rules/declarations/enums.md — match and exhaustiveness
func (a *Analyzer) recordGuardedPayloadEnumCoverage(info matchPatternInfo, guard ast.Expression, covered map[string]map[string]string, seenKinds, seenVariants map[string]bool) {
	if info.BindingName == "" || info.PayloadBorrow || info.BindingType.Kind != EnumType || enumIsOpen(info.BindingType) {
		return
	}
	valueKey, caseName, ok := a.guardedPayloadEnumEquality(info.BindingName, info.BindingType, guard)
	if !ok {
		return
	}
	patternKey := info.Variant
	if patternKey == "" {
		patternKey = info.Kind
	}
	if patternKey == "" || patternKey == "catchall" {
		return
	}
	values := covered[patternKey]
	if values == nil {
		values = map[string]string{}
		covered[patternKey] = values
	}
	values[valueKey] = caseName
	if !enumDomainCovered(info.BindingType, values) {
		return
	}
	if info.Variant != "" {
		seenVariants[info.Variant] = true
		return
	}
	seenKinds[info.Kind] = true
}

func (a *Analyzer) guardedPayloadEnumEquality(bindingName string, enumType Type, guard ast.Expression) (string, string, bool) {
	equality, ok := guard.(*ast.InfixExpression)
	if !ok || equality.Operator != "==" {
		return "", "", false
	}
	if key, name, ok := a.guardedPayloadEnumOperand(bindingName, enumType, equality.Left, equality.Right); ok {
		return key, name, true
	}
	return a.guardedPayloadEnumOperand(bindingName, enumType, equality.Right, equality.Left)
}

func (a *Analyzer) guardedPayloadEnumOperand(bindingName string, enumType Type, bindingExpr, valueExpr ast.Expression) (string, string, bool) {
	binding, ok := bindingExpr.(*ast.Identifier)
	if !ok || binding.Value != bindingName {
		return "", "", false
	}
	member, ok := valueExpr.(*ast.MemberExpression)
	if !ok {
		return "", "", false
	}
	owner, ok := typePathFromExpression(member.Object)
	if !ok {
		return "", "", false
	}
	ownerName := a.resolveTypeName(owner)
	if ownerName != enumType.Name {
		ownerType, exists := a.types[ownerName]
		if !exists || !sameConcreteType(ownerType, enumType) {
			return "", "", false
		}
	}
	enumCase, exists := enumType.EnumConsts[member.Property.Value]
	if !exists {
		return "", "", false
	}
	valueKey, keyed := enumValueClassKey(enumCase)
	return valueKey, enumCase.Name, keyed
}

func matchPatternAlreadyCovered(info matchPatternInfo, seenKinds map[string]bool, seenVariants map[string]bool, seenEnumValues map[string]string) bool {
	if info.EnumValueKey != "" {
		_, covered := seenEnumValues[info.EnumValueKey]
		return covered
	}
	if info.Variant != "" {
		return seenVariants[info.Variant]
	}
	if info.Kind != "" {
		return seenKinds[info.Kind]
	}
	return false
}

// analyzeMatchPattern resolves a structural variant or catch-all and its
// payload binding, retaining lifecycle obligations in non-binding patterns.
// Rules: rules/control-flow/flowcontrol_match.md §§6-9,13-15;
// rules/control-flow/discard.md §18.
func (a *Analyzer) analyzeMatchPattern(pattern ast.Expression, subjectType Type) (matchPatternInfo, bool) {
	if a.rejectCarrierFamilyMismatch(pattern, subjectType) {
		return matchPatternInfo{}, false
	}
	switch pattern := pattern.(type) {
	case *ast.InvalidPattern:
		return matchPatternInfo{}, false
	case *ast.OkExpression:
		if subjectType.Kind == UnionType {
			args := []ast.Expression{}
			if pattern.Value != nil {
				args = append(args, pattern.Value)
			}
			return a.analyzeUnionPayloadPattern("Ok", args, pattern.Token, subjectType)
		}
		if subjectType.Kind != ResultType || len(subjectType.TypeArgs) != 2 {
			a.addErrorAtToken(pattern.Token, "Ok pattern requires Result subject")
			return matchPatternInfo{}, false
		}
		return a.analyzeResultPayloadPattern("Ok", pattern.Value, pattern.Token, subjectType.TypeArgs[0])
	case *ast.ErrExpression:
		if subjectType.Kind == UnionType {
			args := []ast.Expression{}
			if pattern.Value != nil {
				args = append(args, pattern.Value)
			}
			return a.analyzeUnionPayloadPattern("Err", args, pattern.Token, subjectType)
		}
		if subjectType.Kind != ResultType || len(subjectType.TypeArgs) != 2 {
			a.addErrorAtToken(pattern.Token, "Err pattern requires Result subject")
			return matchPatternInfo{}, false
		}
		if member, ok := pattern.Value.(*ast.MemberExpression); ok {
			return a.analyzeMatchErrorNarrowing(member, subjectType.TypeArgs[1])
		}
		return a.analyzeResultPayloadPattern("Err", pattern.Value, pattern.Token, subjectType.TypeArgs[1])
	case *ast.MemberExpression:
		// rules/control-flow/flowcontrol_match.md, "Variant patterns": use the
		// concrete generic subject when resolving qualified payload-less union
		// variants such as Option.None.
		if subjectType.Kind == UnionType {
			owner, ownerOK := typePathFromExpression(pattern.Object)
			variant, variantOK := lookupUnionVariant(subjectType, pattern.Property.Value)
			if ownerOK && a.resolveTypeName(owner) == subjectType.Name && variantOK {
				a.bindDefinition(pattern.Property.Token, variant.Token)
				if !a.checkMatchVariantDiscard(subjectType, variant, pattern.String(), pattern.Property.Token) {
					return matchPatternInfo{}, false
				}
				// MD-029: a bare variant selects a payload-carrying variant
				// without binding its payload.
				if variant.Payload != nil || len(variant.PayloadFields) > 0 {
					a.reportOmittedPayloadPattern(pattern.Property.Token, subjectType, variant)
				}
				return matchPatternInfo{Kind: "variant", Variant: variant.Name, VariantIndex: unionVariantIndex(subjectType, variant.Name)}, true
			}
		}
		patternType, ok := a.genericEnumPatternType(pattern, subjectType)
		if !ok {
			patternType, ok = a.inferMemberExpression(pattern)
		}
		if !ok || patternType.Kind == InvalidType {
			return matchPatternInfo{}, false
		}
		if !sameConcreteType(patternType, subjectType) {
			a.addErrorAtToken(expressionToken(pattern), "match pattern must match %s, got %s", typeDisplayName(subjectType), typeDisplayName(patternType))
			return matchPatternInfo{}, false
		}
		if subjectType.Kind == EnumType {
			enumCase, exists := subjectType.EnumConsts[pattern.Property.Value]
			key, keyed := enumValueClassKey(enumCase)
			if !exists || !keyed {
				return matchPatternInfo{}, false
			}
			info := matchPatternInfo{
				Kind: "variant", Variant: pattern.Property.Value,
				EnumValueKey: key, EnumCaseName: enumCase.Name,
			}
			if enumCase.Value != nil {
				info.EnumNumericValue = new(big.Int).Set(enumCase.Value)
			}
			return info, true
		}
		return matchPatternInfo{Kind: "variant", Variant: pattern.Property.Value, VariantIndex: unionVariantIndex(subjectType, pattern.Property.Value)}, true
	case *ast.CallExpression:
		if subjectType.Kind == UnionType {
			return a.analyzeUnionPayloadMatchPattern(pattern, subjectType)
		}
		a.addErrorAtToken(pattern.Token, "payload match pattern requires a union, Result, or Option subject")
		return matchPatternInfo{}, false
	case *ast.Identifier:
		// flowcontrol_match.md § 8(1), (4): a bare Ok or Err is the Result
		// variant pattern (`Ok =>` for Result[void, E]), not a binding, unless
		// a value of that name is in scope.
		if subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 && (pattern.Value == "Ok" || pattern.Value == "Err") {
			if _, shadowed := a.symbols.lookup(pattern.Value); !shadowed {
				payload := subjectType.TypeArgs[0]
				if pattern.Value == "Err" {
					payload = subjectType.TypeArgs[1]
				}
				return a.analyzeResultPayloadPattern(pattern.Value, nil, pattern.Token, payload)
			}
		}
		if subjectType.Kind == UnionType {
			if variant, ok := lookupUnionVariant(subjectType, pattern.Value); ok {
				a.bindDefinition(pattern.Token, variant.Token)
				if !a.checkMatchVariantDiscard(subjectType, variant, pattern.Value, pattern.Token) {
					return matchPatternInfo{}, false
				}
				// MD-029: a bare variant selects a payload-carrying variant
				// without binding its payload.
				if variant.Payload != nil || len(variant.PayloadFields) > 0 {
					a.reportOmittedPayloadPattern(pattern.Token, subjectType, variant)
				}
				return matchPatternInfo{Kind: "variant", Variant: variant.Name, VariantIndex: unionVariantIndex(subjectType, variant.Name)}, true
			}
		}
		if subjectType.Kind == EnumType {
			if enumCase, exists := subjectType.EnumConsts[pattern.Value]; exists {
				key, keyed := enumValueClassKey(enumCase)
				if !keyed {
					return matchPatternInfo{}, false
				}
				info := matchPatternInfo{
					Kind:         "variant",
					Variant:      pattern.Value,
					EnumValueKey: key,
					EnumCaseName: enumCase.Name,
				}
				if enumCase.Value != nil {
					info.EnumNumericValue = new(big.Int).Set(enumCase.Value)
				}
				return info, true
			}
		}
		if pattern.Value != "_" {
			a.reportUnknownMatchVariant(pattern, subjectType)
			return matchPatternInfo{}, false
		}
		return matchPatternInfo{BindingName: pattern.Value, BindingType: subjectType, Kind: "catchall"}, true
	default:
		a.addErrorAtToken(expressionToken(pattern), "non-structural match pattern reached semantic analysis; use switch for literal or range selection")
		return matchPatternInfo{}, false
	}
}

func (a *Analyzer) analyzeUnionPayloadMatchPattern(pattern *ast.CallExpression, subjectType Type) (matchPatternInfo, bool) {
	variantName := ""
	variantToken := pattern.Token
	switch callee := pattern.Callee.(type) {
	case *ast.Identifier:
		variantName = callee.Value
		variantToken = callee.Token
	case *ast.MemberExpression:
		typeName, ok := typePathFromExpression(callee.Object)
		if !ok {
			a.addErrorAtToken(pattern.Token, "match pattern must match %s", typeDisplayName(subjectType))
			return matchPatternInfo{}, false
		}
		typeName = a.resolveTypeName(typeName)
		if typeName != subjectType.Name {
			a.addErrorAtToken(pattern.Token, "match pattern must match %s", typeDisplayName(subjectType))
			return matchPatternInfo{}, false
		}
		variantName = callee.Property.Value
		variantToken = callee.Property.Token
	default:
		a.addErrorAtToken(pattern.Token, "match pattern must match %s", typeDisplayName(subjectType))
		return matchPatternInfo{}, false
	}

	// atomics.md §44(4–5): associated-enum patterns navigate to the same
	// canonical declaration as construction; ordinary unions share this path.
	if variant, found := lookupUnionVariant(subjectType, variantName); found {
		a.bindDefinition(variantToken, variant.Token)
	}
	return a.analyzeUnionPayloadPattern(variantName, pattern.Arguments, pattern.Token, subjectType)
}

// finalizeMatchBranch checks payload-owner exits and removes arm-local bindings
// from the continuing branch snapshot while retaining carrier lifecycle facts.
// Rules: rules/control-flow/flowcontrol_match.md §13;
// rules/concurrency/tasks.md §30; rules/concurrency/threads.md §34.
func (a *Analyzer) finalizeMatchBranch(info matchPatternInfo, branch branchAnalysis) branchAnalysis {
	a.recordResolvedCreationLifecycles()
	branch.closedResources = copyResourceLifecycleStates(a.closedResources)
	for _, name := range info.matchBindingNames() {
		// Payload bindings are established before the arm block opens, so
		// its ordinary local-scope check cannot see their ownership exit.
		// Rules: flowcontrol_match.md §13; tasks.md §30; threads.md §34.
		a.checkUnresolvedTaskAtScopeExit(name)
		delete(branch.assigned, name)
		delete(branch.closedResources, name)
		for place := range branch.availabilityStates {
			if place == name || strings.HasPrefix(place, name+".") || strings.HasPrefix(place, name+"[") {
				delete(branch.availabilityStates, place)
			}
		}
		removeBorrowHolder(branch.borrows, name)
		delete(branch.localRefContainers, name)
	}
	return branch
}

func removeBorrowHolder(borrows map[string][]borrowRecord, holder string) {
	for root, records := range borrows {
		kept := records[:0]
		for _, record := range records {
			if record.Holder != holder {
				kept = append(kept, record)
			}
		}
		if len(kept) == 0 {
			delete(borrows, root)
		} else {
			borrows[root] = kept
		}
	}
}

func resolvedMatchSubjectKind(subjectType Type) ResolvedMatchSubjectKind {
	switch subjectType.Kind {
	case EnumType:
		return MatchSubjectEnum
	case ResultType:
		return MatchSubjectResult
	case UnionType:
		if subjectType.Name == "Option" {
			return MatchSubjectOption
		}
		return MatchSubjectUnion
	default:
		return ""
	}
}

func unionVariantIndex(subjectType Type, name string) uint32 {
	for index, variant := range subjectType.UnionVariants {
		if variant.Name == name {
			return uint32(index)
		}
	}
	return 0
}

// resolvedMatchArmFromAnalysis publishes binding/pattern facts alongside the
// completed arm flow already consumed by cleanup; it never reclassifies a body.
// Rules: rules/control-flow/flowcontrol_match.md — §§12–24;
// rules/compiler/semantic_ir.md — §69.
func (a *Analyzer) resolvedMatchArmFromAnalysis(subjectType Type, sourceIndex int, arm *ast.MatchArm, info matchPatternInfo, resultType Type) ResolvedMatchArm {
	resolved := ResolvedMatchArm{
		SourceIndex:       sourceIndex,
		EnumCaseName:      info.EnumCaseName,
		UnionVariantIndex: info.VariantIndex,
		UnionVariantName:  info.Variant,
		BindingName:       info.BindingName,
		BindingType:       info.BindingType,
		BindingAction:     resolvedMatchBindingAction(info),
		FieldBindings:     resolvedMatchFieldBindings(info),
		Guarded:           arm.Guard != nil,
		Flow:              MatchArmContinues,
		ResultType:        resultType,
		EnumNumericValue:  nil,
	}
	if info.EnumNumericValue != nil {
		resolved.EnumNumericValue = new(big.Int).Set(info.EnumNumericValue)
	}
	switch {
	case arm.Pattern != nil && arm.Pattern.Kind == ast.MatchPatternEmpty:
		resolved.PatternKind = MatchPatternEmptyState
	case strings.HasPrefix(info.Variant, openErrorNarrowingPrefix):
		resolved.PatternKind = MatchPatternResultErrNarrowed
		resolved.UnionVariantName = strings.TrimPrefix(info.Variant, openErrorNarrowingPrefix)
	case strings.HasPrefix(info.Variant, concreteErrorVariantPrefix):
		resolved.PatternKind = MatchPatternResultErrVariant
		resolved.UnionVariantName = info.EnumCaseName
		resolved.EnumCaseName = ""
	case info.Kind == "catchall":
		resolved.PatternKind = MatchPatternCatchAll
	case subjectType.Kind == EnumType:
		resolved.PatternKind = MatchPatternEnumValue
	case subjectType.Kind == ResultType && info.Kind == "Ok":
		resolved.PatternKind = MatchPatternResultOk
	case subjectType.Kind == ResultType && info.Kind == "Err":
		resolved.PatternKind = MatchPatternResultErr
	case subjectType.Kind == UnionType && subjectType.Name == "Option" && info.Variant == "Some":
		resolved.PatternKind = MatchPatternOptionSome
	case subjectType.Kind == UnionType && subjectType.Name == "Option" && info.Variant == "None":
		resolved.PatternKind = MatchPatternOptionNone
	default:
		resolved.PatternKind = MatchPatternUnionVariant
	}
	resolved.Flow = a.matchArmFlows[arm]

	return resolved
}

func resolvedMatchBindingAction(info matchPatternInfo) ResolvedMatchBindingAction {
	if info.PayloadVariant == "" {
		return MatchBindingNone
	}
	if info.PayloadDiscard {
		return MatchBindingDiscard
	}
	if info.PayloadBorrowMutable {
		return MatchBindingBorrowMutable
	}
	if info.PayloadBorrow {
		return MatchBindingBorrowShared
	}
	if info.BindingName == "" {
		return MatchBindingNone
	}
	switch CopyClassificationOf(info.BindingType) {
	case CopyTrivial:
		return MatchBindingCopyTrivial
	case CopyConditional:
		return MatchBindingConditional
	default:
		return MatchBindingMove
	}
}

func matchCoverageComplete(subjectType Type, catchAll bool, seenKinds map[string]bool, seenVariants map[string]bool, seenEnumValues map[string]string) bool {
	if catchAll {
		return true
	}
	if subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 {
		return seenKinds["Ok"] && (seenKinds["Err"] || concreteErrorDomainCovered(subjectType.TypeArgs[1], seenVariants))
	}
	if subjectType.Kind == EnumType {
		return enumDomainCovered(subjectType, seenEnumValues)
	}
	if subjectType.Kind == UnionType {
		for _, variant := range subjectType.UnionVariants {
			if !seenVariants[variant.Name] {
				return false
			}
		}
		return true
	}
	return false
}

// enumDomainCovered checks closed integer/string aliases by underlying value
// class and open bit enums by their complete representable domain.
//
// Rules:
//   - rules/declarations/enums.md — "match and exhaustiveness"
func enumDomainCovered(subjectType Type, seenEnumValues map[string]string) bool {
	if subjectType.Kind != EnumType {
		return false
	}
	if subjectType.BitWidth > 0 {
		cardinality := new(big.Int).Lsh(big.NewInt(1), uint(subjectType.BitWidth))
		return cardinality.Cmp(new(big.Int).SetUint64(uint64(len(seenEnumValues)))) == 0
	}
	if enumIsOpen(subjectType) {
		// A 32-bit C value or wider has no finite list worth writing.
		return false
	}
	declared := map[string]bool{}
	for _, enumCase := range subjectType.EnumConsts {
		if key, ok := enumValueClassKey(enumCase); ok {
			declared[key] = true
		}
	}
	for value := range declared {
		if _, covered := seenEnumValues[value]; !covered {
			return false
		}
	}
	return len(declared) > 0
}

func (a *Analyzer) checkMatchExhaustive(expr *ast.MatchExpression, subjectType Type, catchAll bool, seenKinds map[string]bool, seenVariants map[string]bool, seenEnumValues map[string]string) bool {
	if matchCoverageComplete(subjectType, catchAll, seenKinds, seenVariants, seenEnumValues) {
		return true
	}
	if subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 {
		if !seenKinds["Ok"] {
			a.addErrorAtToken(expr.Token, "non-exhaustive match for %s: missing Ok", typeDisplayName(subjectType))
		}
		if !seenKinds["Err"] && !concreteErrorDomainCovered(subjectType.TypeArgs[1], seenVariants) {
			if missing := missingConcreteErrorVariants(subjectType.TypeArgs[1], seenVariants); len(missing) > 0 && len(missing) < concreteErrorVariantCount(subjectType.TypeArgs[1]) {
				// rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — § 9.6
				a.addErrorAtToken(expr.Token, "non-exhaustive match for %s: missing %s; cover them or add Err(errorValue)", typeDisplayName(subjectType), strings.Join(missing, ", "))
			} else if len(subjectType.TypeArgs) == 2 && subjectType.TypeArgs[1].Kind == ErrorRootType {
				// rules/errors/errorhandling.md — §27.2: error is an open domain.
				a.addErrorAtToken(expr.Token, "non-exhaustive match for %s: concrete error arms cannot cover the open error domain; add Err(errorValue) or Err(_)", typeDisplayName(subjectType))
			} else {
				a.addErrorAtToken(expr.Token, "non-exhaustive match for %s: missing Err", typeDisplayName(subjectType))
			}
		}
		return false
	}
	if subjectType.Kind == EnumType {
		if subjectType.BitWidth > 0 {
			a.addErrorAtToken(expr.Token, "non-exhaustive match for open bit-backed enum %s; undeclared hardware encodings remain possible; add _ or cover the complete bit[%d] domain", typeDisplayName(subjectType), subjectType.BitWidth)
		} else if enumIsOpen(subjectType) {
			a.addErrorAtToken(expr.Token, "non-exhaustive match for C enum %s; foreign code may give it a value without a name; add _", typeDisplayName(subjectType))
		} else {
			a.addErrorAtToken(expr.Token, "non-exhaustive match for closed enum %s; cover every declared underlying value class or add _", typeDisplayName(subjectType))
		}
		return false
	}
	if subjectType.Kind == UnionType {
		missing := []string{}
		for _, variant := range subjectType.UnionVariants {
			if !seenVariants[variant.Name] {
				missing = append(missing, variant.Name)
			}
		}
		if len(missing) > 0 {
			a.addErrorAtToken(expr.Token, "non-exhaustive match for %s: missing %s", typeDisplayName(subjectType), strings.Join(missing, ", "))
		}
		return false
	}
	return false
}

func (a *Analyzer) enumValuesForType(typ Type) ([]string, bool) {
	if typ.Kind == EnumType && len(typ.EnumValues) > 0 {
		return typ.EnumValues, true
	}
	if typ.Name == "" {
		return nil, false
	}
	registered, ok := a.types[typ.Name]
	if !ok || registered.Kind != EnumType || len(registered.EnumValues) == 0 {
		return nil, false
	}
	return registered.EnumValues, true
}

func (a *Analyzer) currentBranchAnalysisState() branchAnalysis {
	return branchAnalysis{
		assigned:           copyAssigned(a.assigned),
		availabilityStates: copyAvailabilityStates(a.availabilityStates),
		closedResources:    copyResourceLifecycleStates(a.closedResources),
		borrows:            copyBorrows(a.borrows),
		localRefContainers: copyLocalRefContainers(a.localRefContainers),
		arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
		referenceOrigins:   captureReferenceOrigins(a.symbols),
		continues:          true,
	}
}

func (a *Analyzer) applyBranchAnalysisState(state branchAnalysis) {
	a.assigned = copyAssigned(state.assigned)
	a.availabilityStates = copyAvailabilityStates(state.availabilityStates)
	a.closedResources = copyResourceLifecycleStates(state.closedResources)
	a.borrows = copyBorrows(state.borrows)
	a.localRefContainers = copyLocalRefContainers(state.localRefContainers)
	a.arenaGenerations = copyArenaGenerations(state.arenaGenerations)
}

// recordStringConcatPlan flattens already validated child plans into the
// current `+` root. Removing child entries ensures that consumers observe one
// maximal plan rather than nested allocation-shaped plans; a binding naturally
// remains a boundary because its later identifier use is a fresh segment.
//
// Rules:
//   - rules/foundations/operators.md — "Maximal concatenation plan"
//   - rules/foundations/operators.md — "Direct operand matrix"
func (a *Analyzer) recordStringConcatPlan(root *ast.InfixExpression, left ast.Expression, right ast.Expression) {
	segments := make([]StringConcatSegment, 0, 4)
	leftSegments, leftOK, leftNested := a.stringConcatSegments(left)
	rightSegments, rightOK, rightNested := a.stringConcatSegments(right)
	if !leftOK || !rightOK {
		return
	}
	leftInterpolated := leftNested && a.stringConcatPlans[left].Interpolated
	rightInterpolated := rightNested && a.stringConcatPlans[right].Interpolated
	if leftNested {
		delete(a.stringConcatPlans, left)
	}
	if rightNested {
		delete(a.stringConcatPlans, right)
	}
	segments = appendStringConcatSegments(segments, leftSegments...)
	segments = appendStringConcatSegments(segments, rightSegments...)
	a.storeStringConcatPlan(root, segments)
	if plan, ok := a.stringConcatPlans[root]; ok && (leftInterpolated || rightInterpolated) {
		plan.Interpolated = true
		a.stringConcatPlans[root] = plan
	}
}

// recordInterpolationStringConcatPlan consumes the formatter decisions for an
// interpolated literal and preserves constant text and holes in source order.
// Direct nested text plans may be fused; formatting conversions stay explicit
// and execute exactly once.
//
// Rules:
//   - rules/foundations/operators.md — "Interpolation and formatting"
//   - rules/foundations/operators.md — "Maximal concatenation plan"
func (a *Analyzer) recordInterpolationStringConcatPlan(expr *ast.InterpolatedStringLiteral, interpolation ResolvedInterpolationPlan) {
	holes := make(map[int]ResolvedInterpolationHole, len(interpolation.Holes))
	for _, hole := range interpolation.Holes {
		holes[hole.SourceIndex] = hole
	}
	segments := make([]StringConcatSegment, 0, len(expr.Parts))
	for sourceIndex, part := range expr.Parts {
		if part.Expression == nil {
			if part.Text != "" {
				segments = appendStringConcatSegments(segments, StringConcatSegment{Kind: StringConcatConstantString, Text: part.Text, SourceIndex: sourceIndex})
			}
			continue
		}
		hole, ok := holes[sourceIndex]
		if !ok {
			return
		}
		if hole.Kind == InterpolationFormatDirectText {
			if nested, nestedOK := a.stringConcatPlans[part.Expression]; nestedOK {
				segments = appendStringConcatSegments(segments, nested.Segments...)
				delete(a.stringConcatPlans, part.Expression)
				continue
			}
		}
		segment := StringConcatSegment{
			Expression:      part.Expression,
			ValueType:       hole.ValueType,
			CompilerKnownID: hole.CompilerKnownID,
			UserFunction:    hole.UserFunction,
			SourceIndex:     sourceIndex,
		}
		switch hole.Kind {
		case InterpolationFormatDirectText:
			segment.Kind = directStringConcatSegmentKind(hole.ValueType)
		case InterpolationFormatCompilerKnown:
			segment.Kind = StringConcatBuiltinFormatted
		case InterpolationFormatUserToString:
			segment.Kind = StringConcatMaterialized
		default:
			return
		}
		segments = appendStringConcatSegments(segments, segment)
	}
	a.storeStringConcatPlan(expr, segments)
	if plan, ok := a.stringConcatPlans[expr]; ok {
		plan.Interpolated = true
		a.stringConcatPlans[expr] = plan
	}
}

// stringConcatSegments returns a child maximal plan when present, or one direct
// text segment for an ordinary validated operand. The caller receives whether
// an existing child plan may be consumed only after every sibling is valid.
//
// Rules:
//   - rules/foundations/operators.md — "Maximal concatenation plan"
func (a *Analyzer) stringConcatSegments(expr ast.Expression) ([]StringConcatSegment, bool, bool) {
	if plan, ok := a.stringConcatPlans[expr]; ok {
		return plan.Segments, true, true
	}
	typ, ok := a.expressionTypes[expr]
	if !ok || !isConcatOperand(typ) {
		return nil, false, false
	}
	segment := StringConcatSegment{Kind: directStringConcatSegmentKind(typ), Expression: expr, ValueType: typ}
	if isToStringResultType(typ) {
		segment.Kind = StringConcatFallibleText
	}
	if literal, ok := expr.(*ast.StringLiteral); ok {
		segment.Kind = StringConcatConstantString
		segment.Text = literal.Value
		segment.Expression = nil
	}
	return []StringConcatSegment{segment}, true, false
}

// directStringConcatSegmentKind preserves the direct textual operand category
// selected by Sema so lowering never needs to infer it from source spelling.
//
// Rules:
//   - rules/foundations/operators.md — "Direct operand matrix"
//   - rules/foundations/operators.md — "Maximal concatenation plan"
func directStringConcatSegmentKind(typ Type) StringConcatSegmentKind {
	switch dereferenceType(typ).Kind {
	case CharType:
		return StringConcatChar
	case RuneType:
		return StringConcatRune
	default:
		return StringConcatString
	}
}

// appendStringConcatSegments coalesces adjacent constant text without changing
// the evaluation boundary or order of any runtime segment.
//
// Rules:
//   - rules/foundations/operators.md — "Compile-time concatenation"
//   - rules/foundations/operators.md — "Maximal concatenation plan"
func appendStringConcatSegments(target []StringConcatSegment, segments ...StringConcatSegment) []StringConcatSegment {
	for _, segment := range segments {
		if segment.Kind == StringConcatConstantString && segment.Text == "" {
			continue
		}
		if segment.Kind == StringConcatConstantString && len(target) > 0 && target[len(target)-1].Kind == StringConcatConstantString {
			target[len(target)-1].Text += segment.Text
			continue
		}
		target = append(target, segment)
	}
	return target
}

func isTextConcatKind(typ Type) bool {
	switch typ.Kind {
	case StringType, CharType, RuneType:
		return true
	default:
		return false
	}
}

func isDirectTextConcatOperand(typ Type) bool {
	return !typ.Named && isTextConcatKind(typ)
}

// isConcatOperand accepts the direct text operands and a fallible text
// operand of exactly Result[string, StringError], such as a ToString() call.
// The fallible operand makes the whole concatenation one runtime plan whose
// single StringError failure channel is handled by the try around the
// complete expression; `"A" + "B"` stays a constant fold.
//
// Rules:
//   - rules/foundations/operators.md — "Direct operand matrix", "Fallible text operands"
func isConcatOperand(typ Type) bool {
	return isDirectTextConcatOperand(typ) || isToStringResultType(typ)
}

// isConcatTextual reports an operand that selects string concatenation for `+`.
func isConcatTextual(typ Type) bool {
	return isTextConcatKind(typ) || isToStringResultType(typ)
}

func (a *Analyzer) addInvalidConcatOperandError(token lexer.Token, left Type, right Type) {
	a.addErrorAtTokenWithMetadata(
		token,
		diagnostics.OperatorInvalidConcatOperand,
		"Convert the non-text operand explicitly with value.ToString() inside the concatenation and write try before the whole expression, or use interpolation when it has a formatting contract.",
		"cannot concatenate %s and %s directly; string concatenation accepts string, char, rune, and Result[string, StringError]",
		typeDisplayName(left),
		typeDisplayName(right),
	)
}

// unitArithmeticCarrier enforces the ordinary numeric operator contract before
// applying rules/types/units.md unit algebra.
func unitArithmeticCarrier(left, right Type, operator string) (Type, bool) {
	if left.Kind == right.Kind {
		// rules/types/units.md: a unit annotation never makes a mixed-carrier
		// operation valid that the plain carriers reject.
		if !sameConcreteType(left, right) && !sameNumericCarrier(left, right) {
			return Type{}, false
		}
		result := left
		result.Name, result.Named, result.Declared, result.Underlying = numericCarrierName(left), false, false, ""
		return result, true
	}
	if ((left.Kind == DecimalType || left.Kind == FloatType) && (right.Kind == IntType || right.Kind == UintType)) ||
		((right.Kind == DecimalType || right.Kind == FloatType) && (left.Kind == IntType || left.Kind == UintType)) {
		if operator == "*" || operator == "/" {
			// The float operand already carries its resolved width (MD-014).
			if left.Kind == FloatType || right.Kind == FloatType {
				floatOperand := left
				if floatOperand.Kind != FloatType {
					floatOperand = right
				}
				return Type{Name: "float", Kind: FloatType, FloatBits: floatOperand.FloatBits}, true
			}
			return Type{Name: "decimal", Kind: DecimalType}, true
		}
	}
	return Type{}, false
}

// validateUnitComparison implements rules/types/units.md, "Comparison".
func (a *Analyzer) validateUnitComparison(expr *ast.InfixExpression, leftType, rightType Type) bool {
	left, right := effectiveUnitSemantics(leftType), effectiveUnitSemantics(rightType)
	if !isNumericType(leftType) || !isNumericType(rightType) || !leftType.Dimension.Equal(rightType.Dimension) ||
		!unitKindCompatible(left, right) || !unitOriginCompatible(left, right) || !unitRoleCompatible(left, right) {
		if isCoreDurationType(leftType) || isCoreDurationType(rightType) {
			// temporal.md § 5.5(1)–(2): a comparison operand is not a
			// contextual duration position, so the quantity needs duration(...).
			a.addErrorAtTokenWithMetadata(expr.Token, "", "Write the conversion, for example `duration(250<ms>)`: a comparison does not turn a time quantity into a duration.", "cannot compare %s and %s", typeDisplayName(leftType), typeDisplayName(rightType))
		} else {
			a.addErrorAtToken(expr.Token, "cannot compare incompatible unit quantities %s and %s", typeDisplayName(leftType), typeDisplayName(rightType))
		}
		return false
	}
	if left.Transform == LogarithmicUnitTransform || right.Transform == LogarithmicUnitTransform {
		if left.Named != right.Named || left.Named == "" {
			a.addErrorAtToken(expr.Token, "cannot implicitly compare logarithmic unit quantities")
			return false
		}
		return true
	}
	carrier, ok := unitArithmeticCarrier(leftType, rightType, "+")
	// A comparison has no result unit, so either operand may take the exact
	// conversion path into the other's unit.
	if !ok || (!sameConcreteType(leftType, rightType) &&
		!a.implicitUnitOperandConversion(expr.Right, right, left, carrier) &&
		!a.implicitUnitOperandConversion(expr.Left, left, right, carrier)) {
		a.addErrorAtToken(expr.Token, "cannot compare %s and %s without a lossless unit conversion", typeDisplayName(leftType), typeDisplayName(rightType))
		return false
	}
	return true
}

// contextualRangeBoundType gives an untyped numeric literal bound the type of
// the tested value when the literal fits it, so the comparison is between
// values of one type.
//
// Rules:
//   - rules/foundations/operators.md — "Range membership": compatible ordered values
func (a *Analyzer) contextualRangeBoundType(bound ast.Expression, boundType Type, value Type) {
	if isUntypedNumericExpression(bound) && isNumericType(value) && !sameConcreteType(boundType, value) && a.canInitialize(value, boundType, bound) {
		a.expressionTypes[bound] = value
	}
}

// membershipElementType exposes the element equality domain for fixed arrays,
// owning dynamic arrays and slices, without changing collection ownership.
// Rules: rules/foundations/operators.md — "Membership expression",
// "Dynamic-array membership".
func membershipElementType(collection Type) (Type, bool) {
	collection = dereferenceType(collection)
	if collection.Element == nil {
		return Type{}, false
	}

	switch collection.Kind {
	case ArrayType:
		return *collection.Element, true
	case SliceType:
		return *collection.Element, true
	default:
		return Type{}, false
	}
}

func (a *Analyzer) contextualMembershipValueType(expr ast.Expression, actual Type, element Type) Type {
	if typ, shaped := a.shapeCharacterLiteral(expr, element); shaped {
		return typ
	}
	if isUntypedNumericExpression(expr) && isNumericType(element) && a.canInitialize(element, actual, expr) {
		a.expressionTypes[expr] = element
		return element
	}
	return actual
}

func canRangeBoundType(value Type, bound Type, expr ast.Expression) bool {
	if value.Kind == InvalidType || bound.Kind == InvalidType {
		return true
	}
	if isNominal(value) || isNominal(bound) {
		if isNominal(value) && !isNominal(bound) && isUntypedNumericExpression(expr) && sameUnderlyingNumericKind(value, bound) {
			return true
		}
		return sameConcreteType(value, bound)
	}
	return canInitialize(value, bound, expr) || sameConcreteType(value, bound)
}

func sameUnderlyingNumericKind(value Type, bound Type) bool {
	if value.Kind == bound.Kind {
		return true
	}
	switch value.Underlying {
	case "int":
		return bound.Kind == IntType
	case "uint":
		return bound.Kind == UintType
	case "float", "float32", "float64":
		return bound.Kind == FloatType
	case "decimal":
		return bound.Kind == DecimalType
	default:
		return false
	}
}

func canCompareOrdered(left Type, right Type) bool {
	if left.Kind == InvalidType || right.Kind == InvalidType {
		return true
	}

	switch left.Kind {
	case CharType, RuneType, StringType:
		return left.Kind == right.Kind && sameConcreteType(left, right)
	}
	// Two durations order by their signed nanosecond count (owner decision
	// 2026-11-08); duration has no arithmetic operators in Sec 0.1.
	if isCoreDurationType(left) || isCoreDurationType(right) {
		return isCoreDurationType(left) && isCoreDurationType(right)
	}

	if !isNumericType(left) || !isNumericType(right) {
		return false
	}
	if isNominal(left) || isNominal(right) {
		return sameConcreteType(left, right)
	}
	if !left.Dimension.IsZero() || !right.Dimension.IsZero() {
		return left.Dimension.Equal(right.Dimension)
	}
	if left.Named || right.Named {
		return sameConcreteType(left, right)
	}
	return comparableNumericFamilies(left, right)
}

func (a *Analyzer) validateShiftExpression(expr *ast.InfixExpression, leftType Type) bool {
	count, known := a.integerConstantValue(expr.Right)
	if !known {
		return true
	}

	representation, width, ok := a.integerRepresentation(leftType)
	if !ok {
		return true
	}
	if count.Sign() < 0 || !count.IsUint64() || count.Uint64() >= uint64(width) {
		a.addErrorAtTokenWithMetadata(
			expressionToken(expr.Right),
			diagnostics.OperatorInvalidShiftCount,
			fmt.Sprintf("Use a shift count from 0 through %d for %s.", width-1, typeDisplayName(leftType)),
			"shift count %s is outside the valid range 0..%d for %s",
			count.String(),
			width-1,
			typeDisplayName(leftType),
		)
		return false
	}

	if expr.Operator != "<<" || representation.Kind != IntType {
		return true
	}
	left, known := a.integerConstantValue(expr.Left)
	if !known || representation.MinInteger == nil || representation.MaxInteger == nil {
		return true
	}
	shifted := new(big.Int).Lsh(new(big.Int).Set(left), uint(count.Uint64()))
	if shifted.Cmp(representation.MinInteger) >= 0 && shifted.Cmp(representation.MaxInteger) <= 0 {
		return true
	}

	a.addErrorAtTokenWithMetadata(
		expr.Token,
		diagnostics.OperatorShiftOverflow,
		"Use a wider signed type, reduce the shift count, or use an unsigned type when fixed-width bit truncation is intended.",
		"signed left shift %s produces %s, which is outside %s range %s..%s",
		expr.String(),
		shifted.String(),
		typeDisplayName(leftType),
		representation.MinInteger.String(),
		representation.MaxInteger.String(),
	)
	return false
}

func (a *Analyzer) integerRepresentation(typ Type) (Type, int64, bool) {
	if !isIntegerType(typ) {
		return Type{}, 0, false
	}

	current := typ
	seen := map[string]bool{}
	for current.Underlying != "" && !seen[current.Underlying] {
		seen[current.Underlying] = true
		underlying, ok := a.types[current.Underlying]
		if !ok || !isIntegerType(underlying) {
			break
		}
		current = underlying
	}

	width := numericTypeSizeBytes(current) * 8
	if width <= 0 {
		return Type{}, 0, false
	}
	return current, width, true
}

func (a *Analyzer) addError(format string, args ...any) {
	err := Error{Severity: diagnostics.SeverityError, Message: fmt.Sprintf(format, args...)}
	a.appendError(err)
}

func (a *Analyzer) addErrorAtToken(token lexer.Token, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	err := Error{
		Severity:  diagnostics.SeverityError,
		Message:   fmt.Sprintf(format, args...),
		File:      token.File,
		Line:      token.Line,
		Column:    token.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	}
	a.appendError(err)
}

func (a *Analyzer) addErrorAtExpression(expr ast.Expression, format string, args ...any) {
	start := expressionStartToken(expr)
	end := expressionEndToken(expr)
	endLine, endColumn := end.EndPosition()
	err := Error{
		Severity:  diagnostics.SeverityError,
		Message:   fmt.Sprintf(format, args...),
		File:      start.File,
		Line:      start.Line,
		Column:    start.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	}
	a.appendError(err)
}

func expressionStartToken(expr ast.Expression) lexer.Token {
	if expr == nil {
		return lexer.Token{}
	}
	switch expr := expr.(type) {
	case *ast.InfixExpression:
		return expressionStartToken(expr.Left)
	case *ast.RangeExpression:
		return expressionStartToken(expr.Start)
	case *ast.CallExpression:
		return expressionStartToken(expr.Callee)
	case *ast.MemberExpression:
		return expressionStartToken(expr.Object)
	case *ast.SpreadExpression:
		return expressionStartToken(expr.Value)
	case *ast.IndexExpression:
		return expressionStartToken(expr.Left)
	case *ast.SliceExpression:
		return expressionStartToken(expr.Left)
	}
	return expressionToken(expr)
}

func (a *Analyzer) addErrorAtTokenWithID(token lexer.Token, id string, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	err := Error{
		ID:        id,
		Severity:  diagnostics.SeverityError,
		Message:   fmt.Sprintf(format, args...),
		File:      token.File,
		Line:      token.Line,
		Column:    token.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	}
	a.appendError(err)
}

func (a *Analyzer) addErrorAtTokenWithMetadata(token lexer.Token, id string, help string, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	err := Error{
		ID:        id,
		Severity:  diagnostics.SeverityError,
		Help:      help,
		Message:   fmt.Sprintf(format, args...),
		File:      token.File,
		Line:      token.Line,
		Column:    token.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	}
	a.appendError(err)
}

// addPlatformErrorAtToken reports a platform problem whose cause differs from
// the usual one of its diagnostic.
// Rules: rules/platform/platform_model.md — §§ 14, 24.
func (a *Analyzer) addPlatformErrorAtToken(token lexer.Token, id string, cause diagnostics.PlatformCause, help, format string, args ...any) {
	issue := selectionError(token, id, help, format, args...)
	issue.Arguments = diagnostics.WithPlatformCause(nil, cause)
	a.appendError(issue)
}

func (a *Analyzer) addErrorAtTokenWithPrevious(token lexer.Token, previous lexer.Token, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	err := Error{
		Severity:       diagnostics.SeverityError,
		Message:        fmt.Sprintf(format, args...),
		File:           token.File,
		Line:           token.Line,
		Column:         token.Column,
		EndLine:        endLine,
		EndColumn:      endColumn,
		PreviousFile:   previous.File,
		PreviousLine:   previous.Line,
		PreviousColumn: previous.Column,
	}
	a.appendError(err)
}

// addErrorAtTokenWithMetadataAndPrevious records a registered diagnostic with
// help and a related previous location, such as the loop that establishes the
// violated requirement.
//
// Rules:
//   - rules/tooling/diagnostics.md — §8 occurrence schema; §12 related locations
func (a *Analyzer) addErrorAtTokenWithMetadataAndPrevious(token lexer.Token, previous lexer.Token, id string, help string, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	a.appendError(Error{
		ID:             id,
		Severity:       diagnostics.SeverityError,
		Help:           help,
		Message:        fmt.Sprintf(format, args...),
		File:           token.File,
		Line:           token.Line,
		Column:         token.Column,
		EndLine:        endLine,
		EndColumn:      endColumn,
		PreviousFile:   previous.File,
		PreviousLine:   previous.Line,
		PreviousColumn: previous.Column,
	})
}

func (a *Analyzer) addErrorAtTokenWithPreviousID(token lexer.Token, previous lexer.Token, id string, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	err := Error{
		ID:             id,
		Severity:       diagnostics.SeverityError,
		Message:        fmt.Sprintf(format, args...),
		File:           token.File,
		Line:           token.Line,
		Column:         token.Column,
		EndLine:        endLine,
		EndColumn:      endColumn,
		PreviousFile:   previous.File,
		PreviousLine:   previous.Line,
		PreviousColumn: previous.Column,
	}
	a.appendError(err)
}

// errorKey identifies one reported error, so a repeated analysis of the same
// source reports it once.
// Rules: rules/tooling/diagnostics.md — § 24.
func errorKey(err Error) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%s\x00%d\x00%d", err.Message, err.File, err.Line, err.Column, err.PreviousFile, err.PreviousLine, err.PreviousColumn)
}

// dropErrorsFrom withdraws the errors a trial analysis reported after the
// first count ones. The final analysis of the same source reports them again.
// Rules: rules/tooling/diagnostics.md — § 24.
func (a *Analyzer) dropErrorsFrom(count int) {
	for _, err := range a.errors[count:] {
		delete(a.errorKeys, errorKey(err))
	}
	a.errors = a.errors[:count]
}

func (a *Analyzer) appendError(err Error) {
	if a.summaryPass {
		return
	}
	if err.Severity == "" {
		err.Severity = diagnostics.SeverityError
	}
	key := errorKey(err)
	if a.errorKeys == nil {
		a.errorKeys = map[string]bool{}
	}
	if a.errorKeys[key] {
		return
	}
	a.errorKeys[key] = true
	a.errors = append(a.errors, err)
}

func (a *Analyzer) addWarningAtToken(token lexer.Token, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	a.appendWarning(Error{
		Severity:  diagnostics.SeverityWarning,
		Message:   fmt.Sprintf(format, args...),
		File:      token.File,
		Line:      token.Line,
		Column:    token.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	})
}

func (a *Analyzer) addWarningAtTokenWithMetadata(token lexer.Token, id string, help string, format string, args ...any) {
	severity := diagnostics.DefaultSeverity(id)
	if severity == "" {
		severity = diagnostics.SeverityWarning
	}
	endLine, endColumn := token.EndPosition()
	a.appendWarning(Error{
		ID:        id,
		Severity:  severity,
		Help:      help,
		Message:   fmt.Sprintf(format, args...),
		File:      token.File,
		Line:      token.Line,
		Column:    token.Column,
		EndLine:   endLine,
		EndColumn: endColumn,
	})
}

func (a *Analyzer) appendWarning(warning Error) {
	if a.summaryPass {
		return
	}
	if warning.Severity == "" {
		warning.Severity = diagnostics.SeverityWarning
	}
	if warning.ID != "" && len(a.diagnosticRules) > 0 {
		severity, enabled := a.diagnosticRules.Effective(warning.ID)
		if !enabled {
			return
		}
		if severity == diagnostics.SeverityError {
			// A promoted diagnostic keeps its identity and explanation and
			// makes the analysis fail like any error (diagnostics.md § 18).
			warning.Severity = diagnostics.SeverityError
			a.appendError(warning)
			return
		}
		if severity != "" {
			warning.Severity = severity
		}
	}
	a.warnings = append(a.warnings, warning)
}

// SetDiagnosticRules installs the project's rule-specific diagnostic policy
// before Analyze. Mandatory diagnostics are never affected.
func (a *Analyzer) SetDiagnosticRules(rules diagnostics.RulePolicy) {
	a.diagnosticRules = rules
}

func (a *Analyzer) warnUnitStatus(token lexer.Token, unitName string) {
	unit, ok := a.units[unitName]
	if !ok {
		return
	}
	switch unit.Status {
	case StatusDeprecated:
		a.addWarningAtToken(token, "unit %s is deprecated", unitName)
	case StatusObsolete:
		a.addWarningAtToken(token, "unit %s is obsolete", unitName)
	}
}

func (a *Analyzer) defineSymbol(name string, typ Type, mutable bool, token lexer.Token) bool {
	if isCompilerKnownValueName(name) {
		a.addErrorAtToken(token, "name %s is compiler-known and cannot be declared", name)
		return false
	}
	if previous, exists := a.symbols.lookup(name); exists {
		if !previous.ImplicitMember {
			a.appendError(Error{
				ID:             diagnostics.DuplicateLocalVariable,
				Severity:       diagnostics.SeverityError,
				Message:        fmt.Sprintf("variable %q already declared", name),
				File:           token.File,
				Line:           token.Line,
				Column:         token.Column,
				PreviousFile:   previous.Token.File,
				PreviousLine:   previous.Token.Line,
				PreviousColumn: previous.Token.Column,
			})
			return false
		}
	}

	if a.inFunctionBody {
		a.reportLocalShadowsDeclaration(name, token)
		a.checkLocalConfusableIdentifier(name, token)
	}

	storage := StorageOriginAutomatic
	if !a.inFunctionBody {
		// rules/declarations/static.md, storage duration; correction15.md makes
		// module storage static regardless of redundant source spelling.
		storage = StorageOriginStatic
	}
	symbol := Symbol{Name: name, Type: typ, Mutable: mutable, Token: token, Storage: storage, Local: a.inFunctionBody, ScopeDepth: a.scopeDepth}
	a.symbols.set(name, symbol)
	a.completionSymbols.set(name, symbol)
	a.recordDefinition(token)
	if a.inFunctionBody {
		a.recordBinding(token, BindingLocal, name, typ, mutable)
	}
	a.clearRootPlaceState(name)
	return true
}

func (a *Analyzer) checkInitializerType(target Type, value Type, expr ast.Expression) bool {
	if a.rejectImplicitBorrow(target, value, expr) {
		return false
	}
	if a.canInitialize(target, value, expr) {
		return true
	}

	a.addTypeMismatchError(
		expressionToken(expr),
		target,
		value,
		expr,
		"cannot initialize %s with %s",
		typeDisplayName(target),
		typeDisplayName(value),
	)
	return false
}

func (a *Analyzer) intrinsicGenericType(name string, args ...Type) Type {
	typ, ok := a.types[name]
	if !ok {
		return Type{Name: name, Kind: InvalidType, Intrinsic: true, TypeArgs: args}
	}
	typ.TypeArgs = append([]Type(nil), args...)
	if typ.Kind == StructType || typ.Kind == UnionType {
		typ = a.instantiateGenericType(typ)
	}
	typ.Intrinsic = true
	return typ
}

func senderType(message Type) Type {
	return Type{Name: "Sender", Kind: StructType, Intrinsic: true, TypeArgs: []Type{message}}
}

func receiverType(message Type) Type {
	return Type{Name: "Receiver", Kind: StructType, Intrinsic: true, TypeArgs: []Type{message}}
}

func messageTicketType(message Type) Type {
	return Type{Name: "MessageTicket", Kind: StructType, Intrinsic: true, TypeArgs: []Type{message}}
}

func isTaskType(typ Type) bool {
	return typ.Name == "Task" && len(typ.TypeArgs) == 1
}

func isThreadType(typ Type) bool {
	return typ.Name == "Thread" && len(typ.TypeArgs) == 1
}

func isChannelType(typ Type) bool {
	return typ.Name == "Channel" && len(typ.TypeArgs) == 1
}

func isSenderType(typ Type) bool {
	return typ.Name == "Sender" && len(typ.TypeArgs) == 1
}

func isReceiverType(typ Type) bool {
	return typ.Name == "Receiver" && len(typ.TypeArgs) == 1
}

func isMutexType(typ Type) bool {
	return typ.Name == "Mutex" && len(typ.TypeArgs) == 1
}

func isMutexGuardType(typ Type) bool {
	return typ.Name == "MutexGuard" && len(typ.TypeArgs) == 1
}

func implicitlyCopyable(typ Type) bool {
	switch CopyClassificationOf(typ) {
	case CopyTrivial:
		return true
	default:
		return false
	}
}

func assignmentVerb(operator string) string {
	switch operator {
	case "+=":
		return "add"
	case "-=":
		return "subtract"
	case "*=":
		return "multiply"
	case "/=":
		return "divide"
	default:
		return "assign"
	}
}

func infixVerb(operator string) string {
	switch operator {
	case "+":
		return "add"
	case "-":
		return "subtract"
	default:
		return "combine"
	}
}

func isComparisonOperator(operator string) bool {
	switch operator {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	default:
		return false
	}
}

func containsComparisonExpression(expr ast.Expression) bool {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok {
		return false
	}
	return isComparisonOperator(infix.Operator)
}

func isEqualityOperator(operator string) bool {
	return operator == "==" || operator == "!="
}

func isOrderedComparisonOperator(operator string) bool {
	switch operator {
	case "<", "<=", ">", ">=":
		return true
	default:
		return false
	}
}

func isLogicalOperator(operator string) bool {
	return operator == "&&" || operator == "||"
}

func isArithmeticOperator(operator string) bool {
	switch operator {
	case "+", "-", "*", "/", "%":
		return true
	default:
		return false
	}
}

func isBitwiseOperator(operator string) bool {
	switch operator {
	case "&", "|", "^", "<<", ">>":
		return true
	default:
		return false
	}
}

// validCharLiteral shares the lexer-owned Sec escape decoder so Sema validates
// the language's \u{H...} spelling rather than Go's quoted-literal grammar.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §13 "Character literals"
//   - rules/foundations/lexical_structure.md — §15 "Escapes"
func validCharLiteral(lexeme string) bool {
	_, ok := lexer.DecodeCharacterLiteral(lexeme)
	return ok
}

func isUntypedNumericExpression(expr ast.Expression) bool {
	if isNumericLiteral(expr) {
		return true
	}

	_, ok := constantIntegerValue(expr)
	return ok
}

// isExplicitConversionExpression reports a `Type(value)` conversion.
// Rules: rules/types/types.md — §25 "Explicit conversions";
// rules/foundations/names_scopes_visibility.md — §17.
func (a *Analyzer) isExplicitConversionExpression(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.ConversionExpression:
		return true
	case *ast.CallExpression:
		if len(expr.Arguments) != 1 {
			return false
		}
		// A declared function wins over a compiler-known type constructor of
		// the same spelling: `Set(0u)` calls `fn Set`, it converts nothing.
		name := callExpressionName(expr)
		if len(a.functions[name]) > 0 {
			return false
		}
		_, ok := a.types[a.resolveTypeName(name)]
		return ok
	default:
		return false
	}
}

// TypeDisplayName renders a resolved type in source spelling for tooling
// presentations such as `sec analyse`, keeping one display authority.
func TypeDisplayName(typ Type) string { return typeDisplayName(typ) }

// typeDisplayName renders source identity, including declared generic arguments
// without inventing parameters for nongeneric wrappers of generic carriers.
// Rules: rules/types/types.md — Named types, Generic and parameterized types.
func typeDisplayName(typ Type) string {
	// A nongeneric named declaration inherits carrier arguments without gaining
	// new source parameters. Its name remains the declared source spelling.
	// Rules: rules/types/types.md — Named types, Generic and parameterized types.
	if typ.Named && typ.FixedNamedArguments {
		return typ.Name
	}
	if !typ.Named && typ.Kind == ReferenceType && typ.Element != nil {
		if typ.ReferenceMutable {
			return "ref mut " + typeDisplayName(*typ.Element)
		}
		return "ref " + typeDisplayName(*typ.Element)
	}
	// rules/types/types.md "Named types": a named array or slice type is
	// presented by its nominal identity, not its structural representation.
	if typ.Named && typ.Name != "" && len(typ.TypeArgs) == 0 && len(typ.ConstArgs) == 0 && (typ.Kind == ArrayType || typ.Kind == SliceType) {
		return typ.Name
	}
	if !typ.Named && typ.Kind == ArrayType && typ.Element != nil {
		if arrayShapeOf(typ) == ArrayShapeDynamic {
			return typeDisplayName(*typ.Element) + "[]"
		}
		if length, ok := exactFixedArrayLength(typ); ok {
			return typeDisplayName(*typ.Element) + "[" + length.String() + "]"
		}
		return typeDisplayName(*typ.Element) + "[invalid]"
	}
	if !typ.Named && typ.Kind == SliceType && typ.Element != nil {
		return typeDisplayName(*typ.Element) + "[]"
	}
	if typ.Kind == VariadicPackType && typ.Element != nil {
		return "..." + typeDisplayName(*typ.Element)
	}
	if !typ.Named && typ.Kind == ForeignFunctionType {
		return foreignFunctionTypeName(typ)
	}
	if !typ.Named && typ.Kind == FunctionType {
		name := callableTypeDisplayName(typ)
		if len(typ.FunctionRequirements) > 0 {
			name += " require(" + strings.Join(typ.FunctionRequirements, ", ") + ")"
		}
		return name
	}
	if typ.Name != "" && (len(typ.TypeArgs) > 0 || len(typ.ConstArgs) > 0) {
		arguments := make([]string, 0, len(typ.TypeArgs)+len(typ.ConstArgs)+1)
		for _, arg := range typ.TypeArgs {
			arguments = append(arguments, typeDisplayName(arg))
		}
		for _, arg := range typ.ConstArgs {
			arguments = append(arguments, strconv.FormatInt(arg, 10))
		}
		if typ.EventCapacitySet {
			arguments = append(arguments, strconv.FormatInt(typ.EventCapacity, 10))
		}
		return ast.TypeArgumentText(typ.Name, typ.OwnerArguments, arguments)
	}
	if typ.Name != "" && typ.Unit != "" && !typ.Named && typ.Name != typ.Unit {
		return typ.Name + "<" + typ.Unit + ">"
	}
	if typ.Name != "" {
		return typ.Name
	}
	return string(typ.Kind)
}

func isBareSliceType(typ Type) bool {
	return typ.Kind == SliceType
}

func functionReturnType(typ Type) Type {
	if typ.FunctionReturnType == nil {
		return Type{Kind: InvalidType}
	}
	return *typ.FunctionReturnType
}

func functionTypeName(params []Type, returnType Type, capability CallableCapability, variadicShape ...bool) string {
	capability = normalizedCallableCapability(capability)
	variadic := len(variadicShape) != 0 && variadicShape[0]
	prefix := "fn"
	switch capability {
	case CallableMutable:
		prefix = "mut fn"
	case CallableConsuming:
		prefix = "-> fn"
	}
	out := prefix + "("
	for i, param := range params {
		if i > 0 {
			out += ", "
		}
		if variadic && i == len(params)-1 {
			out += "..."
		}
		out += typeDisplayName(param)
	}
	out += ") " + typeDisplayName(returnType)
	return out
}

// normalizedCallableCapability gives pre-capability FunctionType values the
// rules/declarations/lambda-functions.md default shared/reusable authority.
func normalizedCallableCapability(capability CallableCapability) CallableCapability {
	switch capability {
	case CallableMutable, CallableConsuming:
		return capability
	default:
		return CallableShared
	}
}

func expressionToken(expr ast.Expression) lexer.Token {
	switch expr := expr.(type) {
	case *ast.InvalidExpression:
		return expr.Token
	case *ast.InvalidPattern:
		return expr.Token
	case *ast.Identifier:
		return expr.Token
	case *ast.IntegerLiteral:
		return expr.Token
	case *ast.FloatLiteral:
		return expr.Token
	case *ast.QuantityLiteral:
		return expr.Token
	case *ast.UnitReferenceExpression:
		return expr.Token
	case *ast.StringLiteral:
		return expr.Token
	case *ast.CharLiteral:
		return expr.Token
	case *ast.BooleanLiteral:
		return expr.Token
	case *ast.InterpolatedStringLiteral:
		return expr.Token
	case *ast.PrefixExpression:
		return expr.Token
	case *ast.InfixExpression:
		return expr.Token
	case *ast.AvailabilityExpression:
		return expr.Token
	case *ast.StateTestExpression:
		return expr.Token
	case *ast.NullTestExpression:
		return expr.Token
	case *ast.BitExtractionExpression:
		return expr.Token
	case *ast.ConversionExpression:
		return expr.Token
	case *ast.CallExpression:
		return expr.Token
	case *ast.NewExpression:
		return expr.Token
	case *ast.RuntimeCallExpression:
		return expr.Token
	case *ast.TryExpression:
		return expr.Token
	case *ast.SpawnExpression:
		return expr.Token
	case *ast.AwaitExpression:
		return expr.Token
	case *ast.MatchExpression:
		return expr.Token
	case *ast.SpreadExpression:
		return expr.Token
	case *ast.RangeExpression:
		return expr.Token
	case *ast.MemberExpression:
		return expr.Token
	case *ast.ArrayLiteral:
		return expr.Token
	case *ast.IndexExpression:
		return expr.Token
	case *ast.SliceExpression:
		return expr.Token
	case *ast.RefExpression:
		return expr.Token
	case *ast.StructLiteral:
		return expr.Token
	case *ast.CollectionLiteral:
		return expr.Token
	case *ast.SetLiteral:
		return expr.Token
	case *ast.BlockExpression:
		return expr.Token
	case *ast.LambdaExpression:
		return expr.Token
	default:
		return lexer.Token{}
	}
}

func expressionEndToken(expr ast.Expression) lexer.Token {
	if expr == nil {
		return lexer.Token{}
	}
	switch expr := expr.(type) {
	case *ast.PrefixExpression:
		return expressionEndToken(expr.Right)
	case *ast.InfixExpression:
		return expressionEndToken(expr.Right)
	case *ast.RangeExpression:
		return expressionEndToken(expr.End)
	case *ast.BitExtractionExpression:
		return expressionEndToken(expr.Value)
	case *ast.ConversionExpression:
		return expressionEndToken(expr.Value)
	case *ast.CallExpression:
		if len(expr.Arguments) > 0 {
			return expressionEndToken(expr.Arguments[len(expr.Arguments)-1])
		}
	case *ast.NewExpression:
		if len(expr.Arguments) > 0 {
			return expressionEndToken(expr.Arguments[len(expr.Arguments)-1])
		}
	case *ast.MemberExpression:
		if expr.Property != nil {
			return expr.Property.Token
		}
	case *ast.SpreadExpression:
		return expressionEndToken(expr.Value)
	case *ast.IndexExpression:
		return expressionEndToken(expr.Index)
	case *ast.SliceExpression:
		if expr.End != nil {
			return expressionEndToken(expr.End)
		}
		if expr.Start != nil {
			return expressionEndToken(expr.Start)
		}
	case *ast.RefExpression:
		return expressionEndToken(expr.Value)
	}
	return expressionToken(expr)
}

// parserReported reports a recovered node whose diagnostic the parser has
// already emitted.
func parserReported(recovery *ast.RecoveryInfo) bool {
	return recovery != nil && recovery.Reported
}

// symbolIsTask reports a visible Task[T] binding.
func (a *Analyzer) symbolIsTask(name string) bool {
	symbol, ok := a.symbols.lookup(name)
	return ok && isTaskType(symbol.Type)
}
