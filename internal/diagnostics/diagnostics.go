package diagnostics

import (
	"fmt"
	"sort"
)

// SpecializationResourceLimit reports compiler work exhaustion, never source
// non-convergence. Rules: rules/compiler/monomorphization.md — §18.7.
const SpecializationResourceLimit = "S1268"

// GenericTypeConstraintUnsatisfied rejects a type argument without the declared
// error-category or explicit interface-conformance proof.
// Rules: rules/declarations/generics.md — §§14,15A,33.
const GenericTypeConstraintUnsatisfied = "S1274"

// InvalidOwnerType rejects invalid payloads or forged ownership carriers.
// Rules: rules/memory/owner.md — §§2-3,9(1),(6).
const InvalidOwnerType = "S1275"

// SetLiteralElementTypeUnknown rejects an empty set literal with neither an
// explicit set type nor an expected set type.
// Rules: rules/types/types.md — §17.5(MD-137); rules/collections/collections.md — §15.1A(1).
const SetLiteralElementTypeUnknown = "S1276"

// SetLiteralElementTypeMismatch rejects a set literal element whose type is
// not the literal's element type.
// Rules: rules/collections/collections.md — §15.1A(1); MD-137 § 9(4).
const SetLiteralElementTypeMismatch = "S1277"

// ParserSetLiteralSeparator rejects a missing, empty or doubled element
// separator in a set literal.
// Rules: rules/foundations/grammar.md — §72A(2); MD-137 § 9(4).
const ParserSetLiteralSeparator = "P2045"

// ParserMLIRBodyPlacement rejects an MLIR body on a callable that cannot have
// one: a foreign function, an interface requirement or a lambda. A native
// function missing unsafe is distinguished by ParserMLIRRequiresUnsafe.
// Rules: rules/foundations/grammar.md — §§ 32(6), 36(3); rules/memory/unsafe.md — § 56.2.
const ParserMLIRBodyPlacement = "P2046"

// PreparedOwnerDomainUnproved rejects AbandonPrepared when Sema cannot prove
// that the reservation belongs to the receiver's ArenaDomain on every path.
// Rules: rules/memory/owner.md — §6(9).
const PreparedOwnerDomainUnproved = "S1278"

// Native linking boundaries have stable identities independent of source errors.
const (
	LinkToolchainInvocation  = "S1262"
	LinkResolution           = "S1263"
	LinkArtifactVerification = "S1264"
)

type Severity string

const (
	SeverityError       Severity = "error"
	SeverityWarning     Severity = "warning"
	SeverityInformation Severity = "information"
)

// Definition is the canonical logical registry contract, separate from an occurrence.
// Rules: rules/tooling/diagnostics.md — §7(3).
type Definition struct {
	ID              string
	Name            string
	Family          string
	Namespace       Namespace
	Category        string
	Arguments       []ArgumentDefinition
	ShortMessageKey string
	ExplanationKey  string
	RelatedIDs      []string
	DefaultSeverity Severity
	Mandatory       bool
	Retired         bool
}

const (
	LexerInvalidUTF8                              = "L1001"
	LexerUnexpectedByteOrderMark                  = "L1002"
	LexerUnsupportedWhitespace                    = "L1003"
	LexerNonNFCIdentifier                         = "L1004"
	LexerIdentifierCharacter                      = "L1005"
	LexerUnknownEscape                            = "L1006"
	LexerMalformedEscape                          = "L1007"
	LexerInvalidUnicodeEscape                     = "L1008"
	LexerCharacterLiteralLength                   = "L1009"
	LexerMalformedBaseLiteral                     = "L1010"
	LexerInvalidBaseDigit                         = "L1011"
	LexerInvalidDigitSeparator                    = "L1012"
	LexerInvalidNumericSuffix                     = "L1013"
	LexerMissingExponentDigits                    = "L1014"
	LexerUnterminatedBlockComment                 = "L1015"
	LexerUnterminatedOrdinaryString               = "L1016"
	LexerUnterminatedRawString                    = "L1017"
	LexerUnterminatedCharacterLiteral             = "L1018"
	LexerUnterminatedInterpolatedString           = "L1019"
	LexerInvalidSourceCharacter                   = "L1020"
	LexerUnescapedInterpolationClosingBrace       = "L1021"
	LexerUnterminatedMLIRBody                     = "L1022"
	ParserSyntaxError                             = "P2001"
	ParserMissingToken                            = "P2002"
	ParserUnexpectedToken                         = "P2003"
	ParserUnterminatedDelimiter                   = "P2004"
	ParserInvalidDeclaration                      = "P2005"
	ParserInvalidStatement                        = "P2006"
	ParserInvalidExpression                       = "P2007"
	ParserInvalidTypeReference                    = "P2008"
	ParserInvalidPattern                          = "P2009"
	ParserMissingSeparator                        = "P2010"
	ParserMisplacedKeyword                        = "P2011"
	ParserReservedSyntax                          = "P2012"
	ParserInvalidAssignmentExpr                   = "P2013"
	ParserChainedComparison                       = "P2014"
	ParserRecoveryLimit                           = "P2015"
	ParserUnexpectedEndOfFile                     = "P2016"
	ParserInvalidBlockMember                      = "P2017"
	ParserCompatibilitySyntax                     = "P2018"
	ParserUnimplementedFunction                   = "P2019"
	ParserInvalidTestDeclaration                  = "P2020"
	ParserMalformedForeignQualification           = "P2021"
	ParserUnsupportedForeignForm                  = "P2022"
	ParserLegacyAssignedType                      = "P2023"
	ParserMultipleUnderlyingTypes                 = "P2024"
	ParserLegacyInlineContract                    = "P2025"
	ParserPrefixSequenceType                      = "P2026"
	ParserFutureStructDeclaration                 = "P2027"
	ParserLegacyEnumColonInitializer              = "P2028"
	ParserMultipleTypeDeclarationNames            = "P2029"
	ParserFunctionLikeAssert                      = "P2030"
	ParserAssertMessageNotLiteral                 = "P2031"
	ParserAssertMessageSeparator                  = "P2032"
	ParserAssertMissingCondition                  = "P2033"
	ParserLegacyTryMatchWrapper                   = "P2034"
	ParserRemovedUppercaseForeignQualifier        = "P2035"
	ParserInvalidHardwareDeclaration              = "P2036"
	ParserMutFnInImpl                             = "P2037"
	ParserInterfaceConformancePlacement           = "P2038"
	ParserConsumingInterfaceReceiver              = "P2039"
	ParserFormerFileTarget                        = "P2048"
	MissingModuleDeclaration                      = "S1001"
	DuplicateModuleDeclaration                    = "S1002"
	ModuleDeclarationConflict                     = "S1003"
	DuplicateLocalVariable                        = "S1004"
	UnhandledMustUseResult                        = "S1005"
	NonDiscardableValue                           = "S1006"
	ImplicitMoveDisallowed                        = "S1007"
	InvalidExplicitDefault                        = "S1008"
	NoDefaultValue                                = "S1009"
	MissingNonDefaultableField                    = "S1010"
	InvalidMembershipValue                        = "S1011"
	InterfaceInheritanceCycle                     = "S1012"
	IncompatibleUnitConversion                    = "S1013"
	IncompleteEnumSwitch                          = "S1014"
	DuplicateSwitchCase                           = "S1015"
	OperatorNonOrderable                          = "S1016"
	OperatorInvalidShiftCount                     = "S1017"
	OperatorShiftOverflow                         = "S1018"
	OperatorNonComparable                         = "S1019"
	OperatorStringRuntimeConcat                   = "S1020"
	OperatorInvalidMembership                     = "S1021"
	OperatorInvalidConcatOperand                  = "S1022"
	OperatorIntegerOverflow                       = "S1023"
	OperatorDivisionByZero                        = "S1024"
	OperatorRemainderByZero                       = "S1025"
	RedundantAssociatedStatic                     = "S1026"
	InvalidGenericParameterName                   = "S1027"
	ReservedDeclarationName                       = "S1028"
	OperatorInvalidInterpolationValue             = "S1029"
	TestDeclarationOutsideTestFile                = "S1030"
	TestDeclarationOutsideTestPlan                = "S1282"
	EmptyTestName                                 = "S1031"
	DuplicateTestIdentity                         = "S1032"
	TestReturnValue                               = "S1033"
	TestingOutsideTestContext                     = "S1034"
	InvalidTestingExpectArguments                 = "S1035"
	InvalidTestingRequireArguments                = "S1036"
	InvalidTestingLogArguments                    = "S1037"
	InvalidNominalTypeName                        = "S1038"
	GenericParameterShadowsType                   = "S1039"
	ParameterShadowsType                          = "S1040"
	UnresolvedGenericExtern                       = "S1041"
	InvalidTestingExpectEqualArguments            = "S1042"
	InvalidTestingRequireEqualArguments           = "S1043"
	InvalidTestingTerminationArguments            = "S1044"
	UnreachableTryHandler                         = "S1045"
	UnknownAttribute                              = "S1046"
	ImmutableRequiresInitializer                  = "S1047"
	UnattachedAttribute                           = "S1048"
	ForbiddenTrySuccessHandler                    = "S1049"
	StorageSiteContract                           = "S1050"
	UnresolvedImport                              = "S1051"
	UnionPayloadMoveStorage                       = "S1052"
	DuplicateContractMembershipValue              = "S1053"
	EmptyContractMembership                       = "S1054"
	RecursiveStructLayout                         = "S1055"
	SwitchPatternBinding                          = "S1056"
	LocalShadowsDeclaration                       = "S1057"
	RegexContractUnavailable                      = "S1058"
	DefaultViolatesContract                       = "S1059"
	DefaultNotRepresentable                       = "S1060"
	AmbiguousImplicitDefault                      = "S1061"
	TypeNoDefaultValue                            = "S1062"
	InvalidDefaultedField                         = "S1063"
	InapplicableContract                          = "S1064"
	UnsatisfiableContractSet                      = "S1065"
	InvalidContractArgument                       = "S1066"
	IncompatibleMembershipValue                   = "S1067"
	ValueViolatesContract                         = "S1068"
	ConstrainedAssignmentRequiresTry              = "S1069"
	AuthoritativeMemberReplacement                = "S1070"
	RecursiveUnionLayout                          = "S1071"
	ArenaUnsizedAllocationType                    = "S1072"
	ArenaAllocationMissingDefault                 = "S1073"
	ArenaNonTrivialDestructionType                = "S1074"
	StructuralMutationDuringIteration             = "S1075"
	ForeignUnknownCFundamentalType                = "S1076"
	ForeignCABIModelUnavailable                   = "S1077"
	ForeignUnresolvedCBindingType                 = "S1078"
	IllegalForeignType                            = "S1079"
	NullOutsideUnsafe                             = "S1080"
	NullWithoutRawPointerContext                  = "S1081"
	NullEquality                                  = "S1082"
	NullTestRequiresRawPointer                    = "S1083"
	InvalidCustomFreeDeclaration                  = "S1084"
	CustomFreePartialMove                         = "S1085"
	DeferInsideFree                               = "S1086"
	FreeConsumesSelf                              = "S1087"
	UseAfterMove                                  = "S1088"
	ConditionallyUnavailableUse                   = "S1089"
	PartiallyUnavailableUse                       = "S1090"
	HeterogeneousTryErrorBinding                  = "S1091"
	NoPanicViolation                              = "S1092"
	TryPropagationIncompatible                    = "S1093"
	TryResidualUnpropagatable                     = "S1094"
	InvalidTryHandlerPattern                      = "S1095"
	TryAssignmentWithoutFallibleTarget            = "S1096"
	StringMaterializationRequiresTry              = "S1097"
	StringMaterializationWithoutAllocationContext = "S1098"
	ConfusableIdentifier                          = "S1099"
	ToStringSignature                             = "S1100"
	SemanticCompileTimeExecutionUnavailable       = "S1101"
	AssertConditionNotBool                        = "S1102"
	IfConditionNotBool                            = "S1246"
	// MatchExpressionWithoutValue rejects a match in value position whose
	// continuing arms produce no result value (flowcontrol_match.md § 20,
	// § 39(2)).
	MatchExpressionWithoutValue = "S1283"
	// ImmutablePlaceAssignment rejects a write through a field, element or
	// dereference path whose root grants no write authority
	// (ownership.md § 8).
	ImmutablePlaceAssignment = "S1284"
	// ImmutableVariableAssignment rejects assigning an immutable binding.
	ImmutableVariableAssignment = "S1285"
	// UnassignedUse rejects reading, borrowing or capturing a variable on a
	// path where it has no value yet (compiler_analysis.md § 32).
	UnassignedUse = "S1286"
	// DiscardWithoutValue rejects `discard` without an operand or with `_`
	// (discard.md §§ 2, 5).
	DiscardWithoutValue = "S1287"
	// InvalidExplicitMove rejects an explicit move or consuming operation whose
	// source is not a reusable, addressable, independently tracked owned
	// Place, or whose destination cannot take ownership (ownership.md §§ 10–14).
	InvalidExplicitMove = "S1288"
	// OverlappingTransfer rejects a move into overlapping storage: a value
	// moved into itself, or two call arguments transferring overlapping
	// storage (ownership.md § 14; copy_move.md § 8).
	OverlappingTransfer = "S1289"
	// InvalidParameterMode rejects consuming, reference and variadic parameter
	// modes that cannot combine (functions.md §§ 9, 28, 36).
	InvalidParameterMode = "S1290"
	// ResourceOpenAtScopeExit rejects an owned close-tracked resource that is
	// neither closed nor transferred at scope exit (destruction.md § 6).
	ResourceOpenAtScopeExit = "S1291"
	// InvalidTestingRunArguments rejects a testing.Run call whose name is not
	// a string or whose body is not a parameterless void callable
	// (testing.md §§ 22.2-22.3).
	InvalidTestingRunArguments = "S1292"
	// TerminalTestingOperationInDefer rejects testing.Pass, Fail, Skip, Require
	// or RequireEqual inside a defer body of the invocation it would terminate
	// (testing.md § 21.5).
	TerminalTestingOperationInDefer = "S1300"
	// StructLayoutModifierInvalidArgument rejects a struct layout modifier
	// whose argument is missing, not a compile-time integer, not a positive
	// power of two (pack, minAlign) or negative (byteOffset) (MD-019;
	// struct.md § 15A(2)-(5)).
	StructLayoutModifierInvalidArgument = "S1301"
	// StructLayoutModifierInvalidPlacement rejects an unknown name in a
	// struct layout modifier position, a modifier on the wrong declaration
	// (pack/byteOffset placement) and a repeated modifier kind (grammar.md
	// § 19(1); struct.md § 15A(1)).
	StructLayoutModifierInvalidPlacement = "S1302"
	// StructLayoutModifierConflict rejects an impossible combination of
	// layout modifiers: a byteOffset that violates the field's effective
	// alignment, or explicit offsets that reorder or overlap stored fields
	// (struct.md § 15A(4)-(5); layout.md § 29(5)).
	StructLayoutModifierConflict = "S1303"
	// MisalignedFieldReference rejects ref/ref mut to a field whose address
	// is not proven to meet the referent type's alignment because a packed
	// struct placed it (struct.md § 15A(7); layout.md § 27(3)-(4)).
	MisalignedFieldReference = "S1304"
	// ArenaDemandProofUnavailable rejects a represented Arena demand whose
	// required strict bound or backing proof is missing (arena.md §114A).
	ArenaDemandProofUnavailable = "S1305"
	// ArenaAllocationSuccessImpossible diagnoses a proven impossible try
	// success continuation (rules/memory/arena.md §89).
	ArenaAllocationSuccessImpossible = "S1306"
	// ArenaCapacityExceeded is a mandatory strict proven capacity violation (MD-152).
	ArenaCapacityExceeded = "S1307"
	// ForeignFunctionPointerMayBeNull rejects a call through a C function
	// pointer without a non-null proof (rules/platform/ffi.md § 24).
	ForeignFunctionPointerMayBeNull = "S1308"
	// InvalidForeignCallback rejects a callable that c::callback cannot adapt
	// (rules/platform/ffi.md § 25).
	InvalidForeignCallback = "S1309"
	// IncompleteForeignType rejects a use of a bodyless extern "C" struct that
	// needs its size (rules/platform/ffi.md § 17).
	IncompleteForeignType    = "S1319"
	ForeignUnionConstruction = "S1320"
	// InvalidForeignBitfield rejects the declaration of a C bitfield, and
	// ForeignBitfieldAccess its address and a value not proven to fit it
	// (rules/platform/ffi.md § 20).
	InvalidForeignBitfield = "S1321"
	ForeignBitfieldAccess  = "S1322"
	// InvalidFlexibleArray rejects a misplaced c::flex[T], and
	// FlexibleArrayAccess a use other than its address behind a reference
	// (rules/platform/ffi.md § 22).
	InvalidFlexibleArray = "S1323"
	FlexibleArrayAccess  = "S1324"
	// ForbiddenOwnershipBookkeeping rejects an operation that needs ownership
	// state at run time where the plan forbids it (rules/memory/destruction.md
	// § 11.2, MD-154).
	ForbiddenOwnershipBookkeeping = "S1325"
	// InvalidDereferenceOperand rejects prefix `*` on a value that is not a
	// safe direct reference (rules/memory/references.md, MD-063).
	InvalidDereferenceOperand = "S1310"
	// InitializerFieldNotSet rejects an init that reads a field it has not set,
	// or completes without giving a field a value (impl.md §§ 15.5, 18).
	InitializerFieldNotSet = "S1311"
	// CollectionGrowthWithoutAllocationContext rejects a reachable collection
	// growth or core array materialization, a nonempty set literal, or an
	// escaping closure environment, on a target profile that provides no
	// allocation context (allocation.md §§ 3(2a), 18(2a), 22).
	CollectionGrowthWithoutAllocationContext = "S1293"
	// AssignmentInCondition rejects `=` written where a boolean condition is
	// required: if, else if, while, assert and match guards (diagnostics.md
	// § 23; parser_recovery.md § 7.3).
	AssignmentInCondition              = "S3201"
	UnresolvedCreationLifecycle        = "S1247"
	UnresolvedChildLifecycle           = "S1280"
	DetachBeforeCreationHandled        = "S1281"
	CAliasOutsideBindingModule         = "S1248"
	CAliasInvalidName                  = "S1249"
	CAliasDuplicate                    = "S1250"
	CAliasCycle                        = "S1251"
	CAliasIllegalTarget                = "S1252"
	ExplicitSelfParameter              = "S1103"
	ParameterShadowsDeclaration        = "S1104"
	GenericParameterShadowsDeclaration = "S1105"
	InterfaceMemberMissing             = "S1106"
	InterfaceMemberIncompatible        = "S1107"
	NoAllocViolation                   = "S1108"
	ProgramEntryMissing                = "S1109"
	ProgramEntryInvalid                = "S1110"
	ProgramEntryDuplicate              = "S1111"
	AttributeDuplicate                 = "S1112"
	AttributeDuplicateArgument         = "S1113"
	AttributeInvalidArgument           = "S1114"
	AttributeNotAllowedOnTarget        = "S1115"
	NoBlockViolation                   = "S1116"
	AttributeConflict                  = "S1117"
	AttributeArgumentNotCompileTime    = "S1118"
	ArrayRangeSegmentInvalid           = "S1119"
	InvalidUnicodeScalarLiteral        = "S1120"
	StackBudgetExceeded                = "S1121"
	StackBudgetProofUnavailable        = "S1122"
	StackBudgetUnboundedDemand         = "S1123"
	RequiredAnalysisInvalid            = "S1124"
	RequiredProofUnavailable           = "S1125"
	ArenaResetLiveDependency           = "S1126"
	ArenaReleaseLiveDependency         = "S1127"
	EscapeLocalStorage                 = "S1128"
	EscapeOuterPlace                   = "S1129"
	EscapeMatchPayload                 = "S1130"
	EscapeClosureCapture               = "S1131"
	EscapeProvenanceUnknown            = "S1132"
	EscapeVariadicPack                 = "S1133"
	IndexOutOfBounds                   = "S1134"
	UnitPolymorphismReserved           = "S1135"
	// DefaultCycle and BackendDefaultLeftUndefined are semantic compiler-rule
	// identities, including failures found during lowering, not build-rule IDs.
	// Rules: rules/types/default_values.md — "Diagnostics";
	// rules/tooling/diagnostics.md — §§5(3), 5(6–9).
	DefaultCycle                = "S1136"
	BackendDefaultLeftUndefined = "S1137"
	// CharLiteralOutOfRange rejects a t-suffixed literal or a single-quoted
	// literal shaped by char context whose value is outside char's 0..255.
	// Rules: rules/types/types.md — "char"; rules/foundations/lexical_structure.md
	// — §12.7, §13; rules/corrections/applied/md043-char-rune-literal-correction-20261008.md — §6.3.
	CharLiteralOutOfRange = "S1138"
	// CheckedConversionRequiresTry rejects an explicit scalar conversion that
	// may fail at run time unless try converts its failure into ConversionError.
	// Rules: rules/types/types.md — "Explicit conversions"; rules/platform/ffi.md — §8;
	// rules/corrections/applied/md012-md022-conversion-errors-ffi-literals-correction-20261008.md — §2.5, §4.8.
	CheckedConversionRequiresTry = "S1139"
	// TypeNameUsedAsValue rejects a compiler-known type name such as list in
	// value position. Rules: rules/types/types.md — compiler-known types.
	TypeNameUsedAsValue = "S1140"
	// UnsafeFunctionValueMismatch rejects using an unsafe function as a
	// function value: Sec has no unsafe function type, so the value would be a
	// safe callable that erases the caller obligations.
	// Rules: rules/memory/unsafe.md — §39(1), §39(2), §39(4), §50(2).
	UnsafeFunctionValueMismatch = "S1141"
	// RawPointerNullDereference rejects raw-pointer access or reference formation
	// whose receiver the compiler proves null; unsafe does not make it valid.
	// Rules: rules/memory/raw_pointers.md — § 7(6)-(8), § 34;
	// rules/memory/unsafe.md — § 8(6), § 21(2), § 50(2).
	RawPointerNullDereference = "S1142"
	// StaticStoreOfShortLivedReference rejects storing a borrowed dependency
	// whose referent is not static into Static storage.
	// Rules: rules/analysis/escape_analysis.md — "Static and thread-local
	// destinations", "Diagnostic categories"; rules/memory/lifetime_analysis.md — § 19.
	StaticStoreOfShortLivedReference = "S1143"
	// ThreadLocalStoreOfShortLivedReference is the ThreadLocal-storage form.
	ThreadLocalStoreOfShortLivedReference = "S1144"
	// ProductionDependsOnTest rejects a production declaration that resolves
	// a name declared only in *_test.sec source.
	// Rules: rules/tooling/testing.md — § 25 "Test-only dependency direction", § 26.2, § 40.1.
	ProductionDependsOnTest = "S1145"
	// TryHandlerMissingRecoveryValue rejects a try handler in value position
	// that can complete without returning, propagating, terminating or
	// producing a value of the protected operation's success type.
	// Rules: rules/errors/errorhandling.md — § 21 "Recovery values", § 21.1, § 30.
	TryHandlerMissingRecoveryValue = "S1146"
	// AmbiguousContextualArgument rejects a call whose viable overloads give a
	// contextual argument (None, [] or null) incompatible types.
	// Rules: rules/types/types.md — "Contextual None and empty-literal arguments" (MD-027).
	AmbiguousContextualArgument = "S1147"
	// ProjectRootModuleMismatch enforces the root source name from the manifest.
	// Rules: rules/projects/projects.md — §§7(7),14,53(8).
	ProjectRootModuleMismatch = "S1148"
	// ProjectSourceLayout enforces reserved storage and internal access markers.
	// Rules: rules/projects/projects.md — §15; rules/projects/modules.md — §13.
	ProjectSourceLayout = "S1149"
	// ProjectInvalidVersion reports invalid structured manifest versions.
	// Rules: rules/projects/projects.md — §§8–11,48(1–3).
	ProjectInvalidVersion = "S1150"
	// ProjectInvalidBoundary rejects nested project manifests during discovery.
	// Rules: rules/projects/projects.md — §§4,48(1–3).
	ProjectInvalidBoundary = "S1154"
	// ProjectInvalidTargetConfiguration rejects an invalid Target, Variant or
	// build-profile declaration of the Project manifest: names, kinds,
	// required fields, Variant references and canonical platform names.
	// Rules: rules/projects/projects.md — §§17,19,22,48(1–3).
	ProjectInvalidTargetConfiguration = "S1299"
	// ProjectInvalidManifest rejects a Project manifest that is not TOML, has a
	// top-level table no rulebook defines, or has no valid [project] identity.
	// Rules: rules/projects/projects.md — §§5(2–3),7,48(1–3).
	ProjectInvalidManifest = "S1344"
	// DynamicArrayLiteralInvalid rejects nonempty literals targeting an owning T[].
	// Rules: rules/collections/collections.md — §5.6a; rules/types/types.md — contextual empty literals (MD-027).
	DynamicArrayLiteralInvalid = "S1155"
	// FillElementNotCopyable rejects repeated-copy construction or replacement
	// when the element type has no ordinary infallible copying operation.
	// Rules: rules/compiler/compiler_known_members.md — Contextual fill;
	// rules/collections/collections.md — §7.9 Slice Fill.
	FillElementNotCopyable = "S1156"
	// FillCountSigned rejects a fill count that is a signed runtime value or a
	// negative constant (MD-155, owner decision 2026-11-28).
	// Rules: rules/compiler/compiler_known_members.md — § 50(2).
	FillCountSigned = "S1267"
	// StaticStorageConsumption rejects moving an owned value out of static
	// storage or discarding it, which would leave the static Place
	// unavailable (MD-130).
	// Rules: rules/declarations/static.md — Amendment MD-130; rules/memory/ownership.md — Amendment MD-130.
	StaticStorageConsumption = "S1269"
	// UnknownCallTarget identifies a failed function/type call lookup.
	// Rules: rules/projects/modules.md — §21; rules/declarations/static.md — static methods.
	UnknownCallTarget = "S1157"
	// ImportedModuleMismatch rejects conflicting module headers in one import.
	// Rules: rules/projects/modules.md — §§3,9,21.
	ImportedModuleMismatch = "S1158"
	// DuplicateImport and SelfImport reject a repeated import of one canonical
	// module identity in a source file and a module importing itself.
	// Rules: rules/projects/modules.md — §§ 14, 21.
	DuplicateImport = "S1217"
	SelfImport      = "S1218"
	// ImportQualifierCollision rejects two imports binding one local qualifier.
	ImportQualifierCollision = "S1220"
	// ModuleImportCycle rejects modules that import each other in a circle.
	// Rules: rules/projects/modules.md — §§ 14, 14.1, 21.
	ModuleImportCycle = "S1312"
	// ModuleNotImported rejects a qualified use of a module that the using
	// source file does not import under that name.
	// Rules: rules/projects/modules.md — §§ 10-12.
	ModuleNotImported = "S1313"
	// PublicSurfaceInaccessibleType rejects a public declaration whose
	// signature names a type that other modules cannot access.
	// Rules: rules/projects/modules.md — §§ 16, 21.
	PublicSurfaceInaccessibleType = "S1314"
	// ReceiverFieldLeftEmpty rejects a method that ends while a field it moved
	// out of holds no value (ownership.md § 9).
	ReceiverFieldLeftEmpty = "S1315"
	// DuplicateDeclaration rejects a same-signature callable declared twice, a
	// member colliding with another member category of the same name, and a
	// repeated associated member, across primary and extension fragments.
	DuplicateDeclaration = "S1221"
	// ArenaUseAfterInvalidation rejects a use of a reference or slice into
	// Arena storage after the Reset/Release that ended its epoch.
	// Rules: rules/memory/arena.md — §§ 38, 44(1).
	ArenaUseAfterInvalidation = "S1222"
	// Required semantic compile-time evaluation outcomes that executed but
	// established no value (compile_time_evaluation.md §§ 47–49, 54, 72):
	// a reached assert/panic/semantic operation failure or non-CTE value,
	// a forbidden executed effect, an exhausted evaluator budget and a
	// compile-time value dependency cycle.
	CompileTimeEvaluationFailed = "S1223"
	CompileTimeForbiddenEffect  = "S1224"
	CompileTimeResourceLimit    = "S1225"
	// CompileTimeResultNotMaterializable distinguishes storage validation from execution failure.
	CompileTimeResultNotMaterializable = "S1244"
	CompileTimeDependencyCycle         = "S1226"
	// CompileTimeCompilerInvariantFailure reports a fault of the compile-time
	// evaluator itself, a compiler bug rather than a source property
	// (compile_time_evaluation.md §§ 57, 72(2)).
	CompileTimeCompilerInvariantFailure = "S1228"
	// Program initialization and shutdown plan verification before lowering
	// (initialization.md §§ 34, 39, 42): a required runtime facility the
	// TargetProfile cannot provide, a startup or shutdown dependency cycle,
	// demanded deterministic static destruction the profile does not
	// support, and a Target without a supported normal termination policy.
	ProgramRuntimeUnsupported           = "S1229"
	ProgramStartupCycle                 = "S1230"
	ProgramShutdownCycle                = "S1231"
	ProgramStaticDestructionUnsupported = "S1232"
	ProgramTerminationUnsupported       = "S1233"
	// Source selection (attributes.md §§ 22, 23, 27, 28): two target variants
	// of one symbol active in one plan, mutually exclusive variants with
	// different public shapes, and an @when condition naming an undeclared
	// or ill-typed compile-time parameter.
	OverlappingTargetVariants = "S1237"
	IncompatibleVariantShape  = "S1235"
	UnknownConfigParameter    = "S1236"
	// NoActiveVariant reports a use of a symbol whose every variant source
	// selection excluded for this plan (attributes.md § 24).
	NoActiveVariant = "S1238"
	// ImpossibleTargetSelection reports an @target that no plan can match
	// (attributes.md § 20(4)).
	ImpossibleTargetSelection = "S1331"
	// CompilerCapabilityUnavailable reports valid source that the current
	// compiler implementation does not support yet, distinct from source
	// and target errors (compiler_pipeline.md § 32).
	CompilerCapabilityUnavailable = "S1239"
	// MutexTargetCapability reports a selected target/profile lock contract failure.
	MutexTargetCapability = "S1253"
	// PhysicalThreadCapability reports a selected physical-thread identity denial.
	PhysicalThreadCapability = "S1254"
	// ObserverWaitUnavailable rejects synthetic task/thread observer wait APIs.
	ObserverWaitUnavailable = "S1255"
	// SelectOperationNotSelectable rejects ordinary operations as select primitives.
	SelectOperationNotSelectable = "S1256"
	// ProcessObserverInvalidOperation enforces the opaque observer call/construction surface.
	ProcessObserverInvalidOperation = "S1257"
	// ThreadObserverInvalidOperation enforces metadata-only, non-owning observation.
	ThreadObserverInvalidOperation = "S1279"
	// BuildInfoUnavailable rejects BuildInfo.Current() without a resolved
	// Target and Variant (MD-143).
	// Rules: rules/compiler/compiler_known_members.md — § 113B(3).
	BuildInfoUnavailable = "S1258"
	// FloatTargetCapability reports float use on a plan whose known float
	// contract lacks a required P20 semantic (P20 § 83).
	FloatTargetCapability = "S1260"
	// AtomicTargetCapability reports a concrete atomic operation that the
	// selected CompilationPlan proves unsupported (MD-095; atomics.md
	// §§ 37A(11), 48(4); diagnostics.md § 24(4l)).
	AtomicTargetCapability = "S1261"
	// AtomicCapabilityUnverified reports an atomic operation whose capability
	// is still unproven at executable emission (MD-095; atomics.md § 37A(12)).
	AtomicCapabilityUnverified = "S1265"
	// AtomicLayoutIncomplete reports an atomic operation whose atomic storage
	// layout is unresolved at executable emission (MD-095; layout.md § 47.6).
	AtomicLayoutIncomplete = "S1266"
	// OperatorIncompatibleOperands identifies an unsupported binary operand pair.
	OperatorIncompatibleOperands = "S1259"
	// Unsafe context diagnostics from the canonical unsafe-operation
	// registry (unsafe.md §§ 5, 47, 50): a call or operation that needs an
	// unsafe context, and an unsafe context that authorizes nothing or is
	// nested in another one (informational).
	UnsafeCallRequiresContext      = "S1240"
	UnsafeOperationRequiresContext = "S1241"
	UnsafeUnnecessary              = "S1242"
	UnsafeRedundant                = "S1243"
	// InterruptEntryNotCallable enforces interrupts.md §4 for ordinary calls.
	InterruptEntryNotCallable = "S1245"

	// ThreadTerminationNotPortable rejects a fabricated portable hard-kill
	// capability on the compiler-owned Thread/ThreadObserver identities.
	// Rules: rules/concurrency/threads.md — §§40(6),52(7),53(1–4).
	ThreadTerminationNotPortable = "S1227"

	// TaskFailureDomainMismatch explains incompatible task creation/termination
	// categories and prevents silent flattening of nested callable results.
	// Rules: rules/concurrency/tasks.md — §§11–15,30(1),(8–9).
	TaskFailureDomainMismatch = "S1234"
	// Borrow conflict identities follow requested semantic actions, preserving
	// origins and mentor explanations rather than classifying rendered prose.
	// Rules: rules/memory/borrowing.md — §§7,8,9,12,15,21–23,32–33;
	// rules/tooling/diagnostics.md — §§5–7,15,17.
	BorrowSharedConflict       = "S1159"
	BorrowMutableConflict      = "S1160"
	BorrowOwnerReadConflict    = "S1161"
	BorrowMutationConflict     = "S1162"
	BorrowOwnershipEndConflict = "S1163"
	BorrowLoopCarriedConflict  = "S1164"
	BorrowMutableAuthority     = "S1165"
	BorrowProvenanceUnknown    = "S1166"
	BorrowEscape               = "S1167"
	// BorrowNonAddressable rejects a borrow of a value with no storage of its
	// own, such as a property or a call result.
	// Rules: rules/memory/borrowing.md — §5.3; rules/mlir/packages/sec-mlir-dialect_package15.md — § 43.
	BorrowNonAddressable = "S1168"
	// BorrowExplicitRefRequired rejects an owned value used where a direct
	// reference is required outside a call argument.
	// Rules: rules/memory/borrowing.md — §§ 5.1, 15.2; rules/memory/references.md — § 5.
	BorrowExplicitRefRequired = "S1169"
	// AtomicOrderNotCompileTime rejects runtime-dependent explicit order arguments.
	// Rules: rules/concurrency/atomics.md — §24(4–6).
	AtomicOrderNotCompileTime = "S1170"
	// AtomicInvalidMemoryOrder rejects an incorrectly typed or disallowed order.
	// Rules: rules/concurrency/atomics.md — §§12–13,24(1–2),45(5–8).
	AtomicInvalidMemoryOrder = "S1171"
	// InterfaceByValueParameter rejects a parameter of an interface type
	// written by value: an interface is not an owned type; a borrowed view or
	// a named generic parameter is required (MD-057, MD-107).
	// Rules: rules/declarations/interfaces.md — § 7.1; flowcontrol_for.md — § 37.1.
	InterfaceByValueParameter = "S1172"
	// ShapedMetadataLiteralInvalid rejects a shaped metadata literal whose
	// arity, component types or statically checked Axes/AxisList invariant
	// is wrong (MD-016).
	// Rules: rules/collections/shaped-types.md — §§ 4.1, 6.0, 15.3.
	ShapedMetadataLiteralInvalid = "S1173"
	// ConversionUnavailable rejects an explicit conversion whose source/target
	// types have no conversion relation; try cannot create such a relation.
	// Rules: rules/types/types.md — "Explicit conversions", "Numeric-to-text conversion".
	ConversionUnavailable = "S1174"
	// FloatLiteralOutOfRange rejects a source literal that rounds to infinity
	// in its resolved binary width, before lowering or constant evaluation.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §16.
	FloatLiteralOutOfRange = "S1175"
	// MoveIntoBorrowedParameter rejects explicit ownership transfer to a
	// selected reference parameter without consuming the caller's source.
	// Rules: rules/declarations/functions.md — §§7,9–10; rules/memory/borrowing.md — §15.
	MoveIntoBorrowedParameter = "S1176"
	// GenericTypePackExpansionUnavailable identifies a compiler implementation
	// boundary, not invalid MD-117 declaration syntax.
	// Rules: rules/declarations/generics.md — §16A; MD-117 — §§2,10(4).
	GenericTypePackExpansionUnavailable = "S1177"
	// Hardware metadata diagnostics distinguish the failure categories in MD-111
	// §13(2); rules/tooling/diagnostics.md §24(4i).
	HardwareMemberType         = "S1178"
	HardwareMemberSchema       = "S1179"
	HardwareEnumCase           = "S1180"
	HardwareUnknownDomain      = "S1181"
	HardwareAddressExtent      = "S1182"
	HardwareSymbolResolution   = "S1183"
	HardwareRequiredCapability = "S1184"
	HardwareRegionConflict     = "S1185"
	HardwareSchemaUnavailable  = "S1186"
	HardwareContextUnavailable = "S1187"
	HardwareAddressBinding     = "S1188"

	// InterfaceReceiverCapability identifies a rejected method/iteration receiver.
	InterfaceReceiverCapability = "S1189"
	InterfaceConsumingReceiver  = "S1211"
	OrdinaryConsumingReceiver   = "S1212"
	// LogicalTaskContextRequired identifies a real-task requirement at an invalid root.
	LogicalTaskContextRequired = "S1213"
	CpuSetLiteral              = "S1214"
	ThreadStorageCapacity      = "S1215"
	PropertyNotVisible         = "S1216"
	// PropertyReceiverMutable requires writable authority for an inferred mutating getter.
	// Rules: rules/declarations/properties.md — §8; rules/memory/borrowing.md — §7.
	PropertyReceiverMutable = "S1219"
	// InterfaceConformancePlacement is the Sema guard for recovered/programmatic ASTs.
	InterfaceConformancePlacement = "S1190"
	// MD-120 uses separate rules for Result eligibility, variant knowledge and
	// complete interface specialization; none is a backend capability failure.
	InvalidResultErrorChannel           = "S1191"
	ErrorVariantRequiresConcreteChannel = "S1192"
	GenericInterfaceArgumentCount       = "S1193"
	GuardConsumesBinding                = "S1194"
	// StaticInstanceReceiverRequired rejects an impl scope used as a value receiver.
	StaticInstanceReceiverRequired = "S1195"
	// StaticFunctionContext rejects static fn outside a direct member context.
	StaticFunctionContext     = "S1196"
	AssociatedStorageConflict = "S1197"
	// NonConvergingSpecialization reports a generic template whose
	// specialization demand provably grows without bound (monomorphization.md § 18.5).
	NonConvergingSpecialization = "S1198"
	// ForBindingModeUnavailable rejects a ref or ref mut loop binding the
	// iterated source does not provide (flowcontrol_for.md § 40).
	ForBindingModeUnavailable = "S1199"
	// MD-126 / collections.md 7.4-7.5,7.10: registered source and range failures.
	InvalidRangeSource    = "S1200"
	InvalidSliceRange     = "S1201"
	InvalidStringViewCall = "S1202"
	// InvalidDeferredCleanup identifies invalid cleanup context/control flow.
	// Rules: rules/control-flow/defer.md — §§3,14–18,31.
	InvalidDeferredCleanup = "S1203"
	// Raw-pointer mentor categories distinguish authorization from invalidity.
	// Rules: rules/memory/raw_pointers.md — §34(1–4).
	RawPointerUnsafeRequired   = "S1204"
	RawPointerInvalidOperation = "S1205"
	RawPointerDanglingOrigin   = "S1206"
	RawPointerMisaligned       = "S1316"
	RawPointerOutOfRange       = "S1317"
	// WallClockCapability reports a reachable current-time read on a target
	// without a UTC wall clock (platform_model.md § 14.1).
	WallClockCapability           = "S1318"
	AsmInvalidRegisterOperandType = "S1207"
	// The ordinary asm contract (inline_assembly.md §§ 10, 18–20, 37–41 and
	// 62–93): the names in an asm block, and what its template may not do.
	AsmInvalidRegister        = "S1332"
	AsmForbiddenDirective     = "S1333"
	AsmControlFlow            = "S1334"
	AsmStackEffect            = "S1335"
	AsmUndeclaredSymbol       = "S1336"
	AsmUnavailableInstruction = "S1337"
	AsmRejectedByAssembler    = "S1338"
	// The source contracts of structured asm (inline_assembly.md § 158).
	AsmOutputNeedsType = "S1342"
	AsmInvalidContract = "S1343"
	// A callable that must not be copied enters a function type whose values may
	// be (lambda-functions.md § 48).
	CallableCopyErasure = "S1339"
	// Mutable access to a part of a constrained value that could break its
	// contract unseen (contracts.md § 17.2).
	ConstrainedPartMutation = "S1340"
	// The wildcard `arch: "any"` of #target and @target (attributes.md § 17(8)).
	DeprecatedTargetSelector      = "S1341"
	ThreadLocalAutomaticKey       = "S1208"
	ThreadLocalInitialNotCopyable = "S1209"
	// StaticTypeQualifiedAccess rejects a static member reached through a
	// value instead of its type (rules/declarations/static.md § 8).
	StaticTypeQualifiedAccess = "S1210"
	HardwareRegionOverlap     = "A2010"

	// UnionVariantPayloadRequired rejects a payload-carrying union variant
	// used as a value without its payload.
	// Rules: rules/declarations/unions.md — §§5.2,5.3.
	UnionVariantPayloadRequired = "S1151"
	// UnionPatternPayloadBindingRequired rejected a match pattern that names a
	// payload-carrying union variant without binding its payload. Retired by
	// MD-029: the bare variant pattern is valid and reports
	// OmittedPayloadPattern (A2007) instead; the ID stays reserved.
	// Rules: rules/declarations/unions.md — § 9.2a.
	UnionPatternPayloadBindingRequired = "S1152"
	// DurationConversionInvalid rejects a time-quantity-to-duration conversion
	// that is inexact without a rounding mode, out of the int64 nanosecond
	// range, not a linear time difference, or unprovable in a context.
	// Rules: rules/types/temporal.md — "Conversion of time quantities to duration".
	DurationConversionInvalid = "S1153"
	UnreachableStatement      = "S3001"
	// UnreachableBranch marks an if/else-if branch or while body whose
	// condition constant, relational or known-state analysis proves never
	// true on entry (mandatory, diagnostics.md §§21(2a),24(1);
	// flowcontrol_if.md §20). An empty branch is not reported.
	UnreachableBranch = "S3002"
	// UnreachableArm marks a match arm, switch case or select branch excluded
	// by source coverage, earlier path conditions or constant default/timeout
	// priority, so no execution
	// can select it (mandatory, diagnostics.md §§21(6),24(1); select.md §34).
	// A valid arm excluded only by a proven subject state is A2008 instead.
	UnreachableArm = "S3003"
	// DeadStore rejects a store proven removable without changing evaluation,
	// property, ownership, borrow, destruction, volatile or target effects.
	// Rules: rules/tooling/diagnostics.md §§21(2a),21(7)-(9).
	DeadStore = "S3004"
	// UnusedLocalVariable and UnusedLocalConstant are a `let mut` and an
	// immutable `let` local whose value is never used (owner decisions
	// 2026-12-09: mandatory, diagnostics.md § 22(5a)).
	UnusedLocalVariable = "S3101"
	UnusedLocalConstant = "S3102"
	// UnusedCapture is a capture(...) entry the lambda body never uses
	// (owner decision 2026-12-09: mandatory, diagnostics.md § 22(5a)).
	UnusedCapture = "S3105"
	// UnusedGenericParameter is a generic parameter of a function or method
	// that occurs nowhere in its declaration (diagnostics.md § 22(5a)).
	UnusedGenericParameter = "S3106"
	// UnusedImport is an import whose qualifier the importing source file never
	// uses, in any target or variant selection (diagnostics.md § 22).
	UnusedImport = "S3104"
	// UnusedParameter is a parameter of an ordinary function, method or
	// lambda that no contract fixes and no use reaches (diagnostics.md § 22).
	UnusedParameter = "S3103"
	// UnusedPrivateSymbol is a module-internal or source-file-private
	// module-scope declaration nothing references (diagnostics.md § 22).
	UnusedPrivateSymbol          = "S3107"
	UseAfterDiscard              = "S4001"
	LargeValueParameter          = "A2001"
	RedundantStateTestComparison = "A2002"
	NegatedStateTest             = "A2003"
	PitfallAdvisory              = "A2004"
	// ExplicitReborrow explains a legal explicit reborrow `ref r`/`ref mut r`
	// through a reference holder (MD-061). Information by default; projects may
	// promote it (rules/tooling/diagnostics.md § 18).
	ExplicitReborrow = "A2005"
	// RedundantDiscard describes a legal no-op on a definitely unavailable Place.
	// Rules: rules/control-flow/discard.md — §§5,37–38.
	RedundantDiscard = "A2006"
	// OmittedPayloadPattern explains a legal bare variant pattern that selects
	// a payload-carrying variant without binding its payload (MD-029).
	// Rules: rules/control-flow/flowcontrol_match.md — § 8;
	// rules/tooling/diagnostics.md — § 24(4e).
	OmittedPayloadPattern = "A2007"
	// InactiveMatchArm explains a valid match arm whose variant a sound proof
	// of the subject's current state excludes (MD-042). It is not the
	// mandatory S3003 unreachable-arm error.
	// Rules: rules/control-flow/flowcontrol_match.md — § 25A;
	// rules/tooling/diagnostics.md — § 24(4e).
	InactiveMatchArm = "A2008"
	// ImplicitEmptyCatchAll is optional guidance for an unguarded wildcard
	// handling a reachable empty union state without an explicit empty arm.
	// Rules: rules/declarations/unions.md — §10.4.
	ImplicitEmptyCatchAll = "A2009"
	// UncheckedContractMayPanic explains a run-time contract check outside
	// try: a conversion into, or a compound update of, a constrained named
	// type that panics with ContractFailure on violation. Owner decision
	// 2026-11-11: the untried form is valid; try makes the failure a handled
	// ContractError.
	// Rules: rules/types/contracts.md — § 12; rules/errors/panic.md — ContractFailure.
	UncheckedContractMayPanic = "A2011"
	// InferredDecimalScale reports the fixed scale a named decimal type
	// inferred from its range bounds (MD-049). Structured arguments: type,
	// carrier_width, preferred_scale, selected_scale, capacity_reduced, limiting_bound.
	// Rules: rules/tooling/diagnostics.md — § 31A; rules/types/contracts.md — § 16.
	InferredDecimalScale = "A2012"
	// ArenaResetHeadroomUnproven advises at a reachable, otherwise valid
	// Arena.Reset whose retained epoch exhaustion is not proven impossible
	// (MD-153), identically for every logical epoch width.
	// Rules: rules/tooling/diagnostics.md — § 31B; rules/memory/arena.md — § 132(9).
	ArenaResetHeadroomUnproven = "A2013"
	// Permissive demand diagnostics (rules/memory/arena.md §114A(6)-(7)).
	ArenaDemandUnknown   = "A2014"
	ArenaDemandUnbounded = "A2015"
	// ArenaCapacityExceededAdvisory warns on the same proof under permissive policy.
	ArenaCapacityExceededAdvisory = "A2016"
	// ImplicitDiscardedResult is retired by the owner decision of 2026-12-10.
	// Its ID remains reserved; ordinary ignored call results are undiagnosed.
	// Rules: rules/control-flow/discard.md — §§12,37–38.
	ImplicitDiscardedResult = "A3001"
	// Optional guidance for proven effect-free discard and discarded void.
	// Rules: rules/control-flow/discard.md — §§13,27,37–38.
	UselessExplicitDiscard = "A3002"
	RedundantVoidDiscard   = "A3003"
)

var registry = map[string]Definition{
	ArenaCapacityExceeded:            {ID: ArenaCapacityExceeded, Name: "arena.capacity-exceeded", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaCapacityExceededAdvisory:    {ID: ArenaCapacityExceededAdvisory, Name: "arena.capacity-exceeded-advisory", Family: "arena", DefaultSeverity: SeverityWarning},
	ArenaAllocationSuccessImpossible: {ID: ArenaAllocationSuccessImpossible, Name: "arena.allocation-success-impossible", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaDemandProofUnavailable:      {ID: ArenaDemandProofUnavailable, Name: "arena.demand-proof-unavailable", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaDemandUnknown:               {ID: ArenaDemandUnknown, Name: "arena.demand-unknown", Family: "arena", DefaultSeverity: SeverityInformation},
	ArenaDemandUnbounded:             {ID: ArenaDemandUnbounded, Name: "arena.demand-unbounded", Family: "arena", DefaultSeverity: SeverityWarning},

	LinkToolchainInvocation:    {ID: LinkToolchainInvocation, Name: "linking.toolchain-invocation-failure", Family: "linking", DefaultSeverity: SeverityError, Mandatory: true},
	LinkResolution:             {ID: LinkResolution, Name: "linking.resolution-failure", Family: "linking", DefaultSeverity: SeverityError, Mandatory: true},
	LinkArtifactVerification:   {ID: LinkArtifactVerification, Name: "linking.artifact-verification-failure", Family: "linking", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareMemberType:         {ID: HardwareMemberType, Name: "hardware.member-type", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareMemberSchema:       {ID: HardwareMemberSchema, Name: "hardware.member-schema", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareEnumCase:           {ID: HardwareEnumCase, Name: "hardware.enum-case", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareUnknownDomain:      {ID: HardwareUnknownDomain, Name: "hardware.unknown-domain", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareAddressExtent:      {ID: HardwareAddressExtent, Name: "hardware.address-extent", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareSymbolResolution:   {ID: HardwareSymbolResolution, Name: "hardware.symbol-resolution", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareRequiredCapability: {ID: HardwareRequiredCapability, Name: "hardware.required-capability", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareRegionConflict:     {ID: HardwareRegionConflict, Name: "hardware.region-conflict", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareSchemaUnavailable:  {ID: HardwareSchemaUnavailable, Name: "compiler.hardware-schema-unavailable", Family: "compiler-capability", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareContextUnavailable: {ID: HardwareContextUnavailable, Name: "compiler.hardware-context-unavailable", Family: "compiler-capability", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareAddressBinding:     {ID: HardwareAddressBinding, Name: "hardware.address-binding", Family: "hardware", DefaultSeverity: SeverityError, Mandatory: true},
	HardwareRegionOverlap:      {ID: HardwareRegionOverlap, Name: "hardware.region-overlap", Family: "hardware", DefaultSeverity: SeverityWarning, Mandatory: false},
	UselessExplicitDiscard:     {ID: UselessExplicitDiscard, Name: "ownership.useless-explicit-discard", Family: "ownership", DefaultSeverity: SeverityInformation, Mandatory: false},
	RedundantVoidDiscard:       {ID: RedundantVoidDiscard, Name: "ownership.redundant-void-discard", Family: "ownership", DefaultSeverity: SeverityInformation, Mandatory: false},
	ImplicitDiscardedResult:    {ID: ImplicitDiscardedResult, Name: "ownership.implicit-discarded-result", Family: "ownership", DefaultSeverity: SeverityInformation, Mandatory: false, Retired: true},
	RedundantDiscard:           {ID: RedundantDiscard, Name: "ownership.redundant-discard", Family: "ownership", DefaultSeverity: SeverityInformation, Mandatory: false},
	OmittedPayloadPattern:      {ID: OmittedPayloadPattern, Name: "union.omitted-payload-pattern", Family: "union", DefaultSeverity: SeverityInformation, Mandatory: false},
	InactiveMatchArm:           {ID: InactiveMatchArm, Name: "control-flow.inactive-match-arm", Family: "control-flow", DefaultSeverity: SeverityInformation, Mandatory: false},
	ImplicitEmptyCatchAll:      {ID: ImplicitEmptyCatchAll, Name: "union.implicit-empty-catch-all", Family: "union", DefaultSeverity: SeverityWarning, Mandatory: false},
	UncheckedContractMayPanic:  {ID: UncheckedContractMayPanic, Name: "contracts.unchecked-contract-may-panic", Family: "types", DefaultSeverity: SeverityInformation, Mandatory: false},
	ArenaResetHeadroomUnproven: {ID: ArenaResetHeadroomUnproven, Name: "arena.reset-headroom-unproven", Family: "arena", DefaultSeverity: SeverityInformation, Mandatory: false},
	InferredDecimalScale: {ID: InferredDecimalScale, Name: "types.inferred-decimal-scale", Family: "types", DefaultSeverity: SeverityInformation, Mandatory: false, Arguments: []ArgumentDefinition{
		{Name: "type", Kind: ArgumentType, Required: true, Description: "Named decimal type that inferred a scale."},
		{Name: "carrier_width", Kind: ArgumentInteger, Required: true, Description: "Coefficient carrier width in bits."},
		{Name: "preferred_scale", Kind: ArgumentInteger, Required: true, Description: "Preferred represented bound scale."},
		{Name: "selected_scale", Kind: ArgumentInteger, Required: true, Description: "Selected signed decimal scale."},
		{Name: "capacity_reduced", Kind: ArgumentBoolean, Required: true, Description: "Whether coefficient capacity reduced the preferred scale."},
		{Name: "limiting_bound", Kind: ArgumentValue, Required: false, Description: "Exact limiting bound when capacity reduced the scale."},
	}},
	DurationConversionInvalid:            {ID: DurationConversionInvalid, Name: "temporal.invalid-duration-conversion", Family: "temporal", DefaultSeverity: SeverityError, Mandatory: true},
	UnionVariantPayloadRequired:          {ID: UnionVariantPayloadRequired, Name: "union.variant-payload-required", Family: "union", DefaultSeverity: SeverityError, Mandatory: true},
	UnionPatternPayloadBindingRequired:   {ID: UnionPatternPayloadBindingRequired, Name: "union.pattern-payload-binding-required", Family: "union", DefaultSeverity: SeverityError, Mandatory: true, Retired: true},
	ProjectInvalidTargetConfiguration:    {ID: ProjectInvalidTargetConfiguration, Name: "projects.invalid-target-configuration", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	ProjectInvalidManifest:               {ID: ProjectInvalidManifest, Name: "projects.invalid-manifest", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	ProjectInvalidVersion:                {ID: ProjectInvalidVersion, Name: "projects.invalid-version", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	ProjectInvalidBoundary:               {ID: ProjectInvalidBoundary, Name: "projects.invalid-project-boundary", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	DynamicArrayLiteralInvalid:           {ID: DynamicArrayLiteralInvalid, Name: "collections.dynamic-array-literal-invalid", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	FillElementNotCopyable:               {ID: FillElementNotCopyable, Name: "collections.fill-element-not-copyable", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	StaticStorageConsumption:             {ID: StaticStorageConsumption, Name: "ownership.static-storage-consumption", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	FillCountSigned:                      {ID: FillCountSigned, Name: "collections.fill-count-signed", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	UnknownCallTarget:                    {ID: UnknownCallTarget, Name: "names.unknown-call-target", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	ImportedModuleMismatch:               {ID: ImportedModuleMismatch, Name: "modules.inconsistent-source-module", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	DuplicateImport:                      {ID: DuplicateImport, Name: "modules.duplicate-import", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	SelfImport:                           {ID: SelfImport, Name: "modules.self-import", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	ModuleImportCycle:                    {ID: ModuleImportCycle, Name: "modules.import-cycle", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	ModuleNotImported:                    {ID: ModuleNotImported, Name: "modules.module-not-imported", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	PublicSurfaceInaccessibleType:        {ID: PublicSurfaceInaccessibleType, Name: "modules.public-surface-inaccessible-type", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	ImportQualifierCollision:             {ID: ImportQualifierCollision, Name: "modules.import-qualifier-collision", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	DuplicateDeclaration:                 {ID: DuplicateDeclaration, Name: "declarations.duplicate-declaration", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaUseAfterInvalidation:            {ID: ArenaUseAfterInvalidation, Name: "arena.use-after-invalidation", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeEvaluationFailed:          {ID: CompileTimeEvaluationFailed, Name: "compile-time.evaluation-failed", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeForbiddenEffect:           {ID: CompileTimeForbiddenEffect, Name: "compile-time.forbidden-effect", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeResultNotMaterializable:   {ID: CompileTimeResultNotMaterializable, Name: "compile-time.result-not-materializable", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeResourceLimit:             {ID: CompileTimeResourceLimit, Name: "compile-time.resource-limit", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeDependencyCycle:           {ID: CompileTimeDependencyCycle, Name: "compile-time.dependency-cycle", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	CompileTimeCompilerInvariantFailure:  {ID: CompileTimeCompilerInvariantFailure, Name: "compile-time.compiler-invariant-failure", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramRuntimeUnsupported:            {ID: ProgramRuntimeUnsupported, Name: "initialization.unsupported-runtime-requirement", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramStartupCycle:                  {ID: ProgramStartupCycle, Name: "initialization.startup-dependency-cycle", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramShutdownCycle:                 {ID: ProgramShutdownCycle, Name: "initialization.shutdown-dependency-cycle", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramStaticDestructionUnsupported:  {ID: ProgramStaticDestructionUnsupported, Name: "initialization.unsupported-static-destruction", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramTerminationUnsupported:        {ID: ProgramTerminationUnsupported, Name: "initialization.unsupported-termination-policy", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	OverlappingTargetVariants:            {ID: OverlappingTargetVariants, Name: "attribute.overlapping-target-variants", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	IncompatibleVariantShape:             {ID: IncompatibleVariantShape, Name: "attribute.incompatible-variant-shape", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	UnknownConfigParameter:               {ID: UnknownConfigParameter, Name: "attribute.unknown-config-parameter", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	ImpossibleTargetSelection:            {ID: ImpossibleTargetSelection, Name: "attribute.impossible-target-selection", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	NoActiveVariant:                      {ID: NoActiveVariant, Name: "attribute.no-active-variant", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	CompilerCapabilityUnavailable:        {ID: CompilerCapabilityUnavailable, Name: "compiler.capability-unavailable", Family: "compiler-capability", DefaultSeverity: SeverityError, Mandatory: true},
	MutexTargetCapability:                {ID: MutexTargetCapability, Name: "mutex.target-capability", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	FloatTargetCapability:                {ID: FloatTargetCapability, Name: "float.target-capability", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	AtomicTargetCapability:               {ID: AtomicTargetCapability, Name: "atomics.target-capability", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	AtomicCapabilityUnverified:           {ID: AtomicCapabilityUnverified, Name: "atomics.capability-unverified", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	AtomicLayoutIncomplete:               {ID: AtomicLayoutIncomplete, Name: "atomics.layout-incomplete", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	PhysicalThreadCapability:             {ID: PhysicalThreadCapability, Name: "thread.physical-capability", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	ObserverWaitUnavailable:              {ID: ObserverWaitUnavailable, Name: "observer.wait-unavailable", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	SelectOperationNotSelectable:         {ID: SelectOperationNotSelectable, Name: "select.operation-not-selectable", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	ProcessObserverInvalidOperation:      {ID: ProcessObserverInvalidOperation, Name: "process.observer-invalid-operation", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadObserverInvalidOperation:       {ID: ThreadObserverInvalidOperation, Name: "thread.observer-invalid-operation", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	BuildInfoUnavailable:                 {ID: BuildInfoUnavailable, Name: "build-info.unresolved-plan", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	UnsafeCallRequiresContext:            {ID: UnsafeCallRequiresContext, Name: "unsafe.call-requires-context", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	UnsafeOperationRequiresContext:       {ID: UnsafeOperationRequiresContext, Name: "unsafe.operation-requires-context", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	UnsafeUnnecessary:                    {ID: UnsafeUnnecessary, Name: "unsafe.unnecessary", Family: "unsafe", DefaultSeverity: SeverityInformation},
	UnsafeRedundant:                      {ID: UnsafeRedundant, Name: "unsafe.redundant", Family: "unsafe", DefaultSeverity: SeverityInformation},
	BorrowExplicitRefRequired:            {ID: BorrowExplicitRefRequired, Name: "borrowing.explicit-ref-required", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	AtomicOrderNotCompileTime:            {ID: AtomicOrderNotCompileTime, Name: "atomic.order-not-compile-time", Family: "atomic", DefaultSeverity: SeverityError, Mandatory: true},
	AtomicInvalidMemoryOrder:             {ID: AtomicInvalidMemoryOrder, Name: "atomic.invalid-memory-order", Family: "atomic", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceReceiverCapability:          {ID: InterfaceReceiverCapability, Name: "interfaces.receiver-capability", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceConsumingReceiver:           {ID: InterfaceConsumingReceiver, Name: "interfaces.consuming-receiver", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	OrdinaryConsumingReceiver:            {ID: OrdinaryConsumingReceiver, Name: "functions.consuming-receiver", Family: "functions", DefaultSeverity: SeverityError, Mandatory: true},
	ExecutionRequirementContractMismatch: {ID: ExecutionRequirementContractMismatch, Name: "concurrency.insufficient-execution-contract", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	ExecutionRequirementErasure:          {ID: ExecutionRequirementErasure, Name: "concurrency.execution-requirement-erasure", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	CancellableExecutionContextRequired:  {ID: CancellableExecutionContextRequired, Name: "concurrency.cancellable-context-required", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	SpawnExecutionRequirementMismatch:    {ID: SpawnExecutionRequirementMismatch, Name: "concurrency.spawn-execution-requirement-mismatch", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	LogicalTaskContextRequired:           {ID: LogicalTaskContextRequired, Name: "concurrency.logical-task-context-required", Family: "concurrency", DefaultSeverity: SeverityError, Mandatory: true},
	CpuSetLiteral:                        {ID: CpuSetLiteral, Name: "thread.invalid-cpu-set-literal", Family: "thread", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadStorageCapacity:                {ID: ThreadStorageCapacity, Name: "thread.invalid-storage-capacity", Family: "thread", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadTerminationNotPortable:         {ID: ThreadTerminationNotPortable, Name: "thread.termination-not-portable", Family: "thread", DefaultSeverity: SeverityError, Mandatory: true},
	TaskFailureDomainMismatch:            {ID: TaskFailureDomainMismatch, Name: "task.failure-domain-mismatch", Family: "task", DefaultSeverity: SeverityError, Mandatory: true},
	PropertyNotVisible:                   {ID: PropertyNotVisible, Name: "properties.not-visible", Family: "properties", DefaultSeverity: SeverityError, Mandatory: true},
	PropertyReceiverMutable:              {ID: PropertyReceiverMutable, Name: "properties.mutable-receiver-required", Family: "properties", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceConformancePlacement:        {ID: InterfaceConformancePlacement, Name: "interfaces.conformance-placement", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	GuardConsumesBinding:                 {ID: GuardConsumesBinding, Name: "ownership.guard-consumes-binding", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	StaticInstanceReceiverRequired:       {ID: StaticInstanceReceiverRequired, Name: "static.instance-receiver-required", Family: "static", DefaultSeverity: SeverityError, Mandatory: true},
	StaticFunctionContext:                {ID: StaticFunctionContext, Name: "static.invalid-function-context", Family: "static", DefaultSeverity: SeverityError, Mandatory: true},
	AssociatedStorageConflict:            {ID: AssociatedStorageConflict, Name: "static.associated-member-conflict", Family: "static", DefaultSeverity: SeverityError, Mandatory: true},
	SpecializationResourceLimit: {ID: SpecializationResourceLimit, Name: "generics.specialization-resource-limit", Family: "compiler-resource", DefaultSeverity: SeverityError, Mandatory: true,
		Arguments: []ArgumentDefinition{
			{Name: "diagnostic_class", Kind: ArgumentText, Required: true, Description: "Resource-limit classification, independent of source validity."},
			{Name: "resource", Kind: ArgumentIdentifier, Required: true, Description: "The compiler work resource whose budget was exhausted."},
			{Name: "limit", Kind: ArgumentInteger, Required: true, Description: "Maximum unique specializations permitted by this compiler work budget."},
			{Name: "requested", Kind: ArgumentInteger, Required: true, Description: "Distinct specialization demand that would exceed the budget."},
			{Name: "template", Kind: ArgumentIdentifier, Required: true, Description: "Template whose specialization request reached the work limit."},
		}},
	InvalidOwnerType:                      {ID: InvalidOwnerType, Name: "ownership.invalid-owner-type", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	SetLiteralElementTypeUnknown:          {ID: SetLiteralElementTypeUnknown, Name: "collections.set-literal-element-type-unknown", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	SetLiteralElementTypeMismatch:         {ID: SetLiteralElementTypeMismatch, Name: "collections.set-literal-element-type-mismatch", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	PreparedOwnerDomainUnproved:           {ID: PreparedOwnerDomainUnproved, Name: "ownership.prepared-owner-domain-unproved", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	GenericTypeConstraintUnsatisfied:      {ID: GenericTypeConstraintUnsatisfied, Name: "generics.type-constraint-unsatisfied", Family: "generics", DefaultSeverity: SeverityError, Mandatory: true},
	NonConvergingSpecialization:           {ID: NonConvergingSpecialization, Name: "generics.non-converging-specialization", Family: "generics", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidRangeSource:                    {ID: InvalidRangeSource, Name: "bounds.invalid-range-source", Family: "bounds", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidSliceRange:                     {ID: InvalidSliceRange, Name: "bounds.invalid-slice-range", Family: "bounds", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidStringViewCall:                 {ID: InvalidStringViewCall, Name: "calls.invalid-string-view-call", Family: "calls", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidDeferredCleanup:                {ID: InvalidDeferredCleanup, Name: "cleanup.invalid-deferred-control-flow", Family: "cleanup", DefaultSeverity: SeverityError, Mandatory: true},
	ForBindingModeUnavailable:             {ID: ForBindingModeUnavailable, Name: "for.binding-mode-unavailable", Family: "for", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidResultErrorChannel:             {ID: InvalidResultErrorChannel, Name: "errors.invalid-result-error-channel", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	ErrorVariantRequiresConcreteChannel:   {ID: ErrorVariantRequiresConcreteChannel, Name: "errors.variant-requires-concrete-channel", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	GenericInterfaceArgumentCount:         {ID: GenericInterfaceArgumentCount, Name: "interfaces.generic-argument-count", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceByValueParameter:             {ID: InterfaceByValueParameter, Name: "interfaces.by-value-parameter", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	ShapedMetadataLiteralInvalid:          {ID: ShapedMetadataLiteralInvalid, Name: "collections.shaped-metadata-literal", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	ConversionUnavailable:                 {ID: ConversionUnavailable, Name: "types.conversion-unavailable", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	FloatLiteralOutOfRange:                {ID: FloatLiteralOutOfRange, Name: "literal.float-out-of-range", Family: "literal", DefaultSeverity: SeverityError, Mandatory: true},
	MoveIntoBorrowedParameter:             {ID: MoveIntoBorrowedParameter, Name: "ownership.move-into-borrowed-parameter", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowNonAddressable:                  {ID: BorrowNonAddressable, Name: "borrowing.non-addressable-place", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowSharedConflict:                  {ID: BorrowSharedConflict, Name: "borrowing.shared-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowMutableConflict:                 {ID: BorrowMutableConflict, Name: "borrowing.mutable-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowOwnerReadConflict:               {ID: BorrowOwnerReadConflict, Name: "borrowing.owner-read-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowMutationConflict:                {ID: BorrowMutationConflict, Name: "borrowing.mutation-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowOwnershipEndConflict:            {ID: BorrowOwnershipEndConflict, Name: "borrowing.ownership-end-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowLoopCarriedConflict:             {ID: BorrowLoopCarriedConflict, Name: "borrowing.loop-carried-conflict", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowMutableAuthority:                {ID: BorrowMutableAuthority, Name: "borrowing.mutable-authority", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowProvenanceUnknown:               {ID: BorrowProvenanceUnknown, Name: "borrowing.provenance-unknown", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	BorrowEscape:                          {ID: BorrowEscape, Name: "borrowing.escape", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true},
	ProjectSourceLayout:                   {ID: ProjectSourceLayout, Name: "projects.invalid-source-layout", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	ProjectRootModuleMismatch:             {ID: ProjectRootModuleMismatch, Name: "projects.root-module-name-mismatch", Family: "projects", DefaultSeverity: SeverityError, Mandatory: true},
	DefaultCycle:                          {ID: DefaultCycle, Name: "types.default-cycle", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	BackendDefaultLeftUndefined:           {ID: BackendDefaultLeftUndefined, Name: "backend.default-left-undefined", Family: "backend", DefaultSeverity: SeverityError, Mandatory: true},
	CharLiteralOutOfRange:                 {ID: CharLiteralOutOfRange, Name: "literal.char-out-of-range", Family: "literal", DefaultSeverity: SeverityError, Mandatory: true},
	CheckedConversionRequiresTry:          {ID: CheckedConversionRequiresTry, Name: "types.checked-conversion-requires-try", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	TypeNameUsedAsValue:                   {ID: TypeNameUsedAsValue, Name: "types.type-name-used-as-value", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	UnsafeFunctionValueMismatch:           {ID: UnsafeFunctionValueMismatch, Name: "unsafe.function-value-mismatch", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	InterruptEntryNotCallable:             {ID: InterruptEntryNotCallable, Name: "interrupt.entry-not-callable", Family: "interrupt", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerNullDereference:             {ID: RawPointerNullDereference, Name: "unsafe.raw-pointer-null", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerUnsafeRequired:              {ID: RawPointerUnsafeRequired, Name: "unsafe.raw-pointer-context", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerInvalidOperation:            {ID: RawPointerInvalidOperation, Name: "unsafe.raw-pointer-operation", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerMisaligned:                  {ID: RawPointerMisaligned, Name: "unsafe.raw-pointer-misaligned", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerOutOfRange:                  {ID: RawPointerOutOfRange, Name: "unsafe.raw-pointer-range", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	WallClockCapability:                   {ID: WallClockCapability, Name: "platform.wall-clock-capability", Family: "platform", DefaultSeverity: SeverityError, Mandatory: true},
	RawPointerDanglingOrigin:              {ID: RawPointerDanglingOrigin, Name: "unsafe.raw-pointer-dangling", Family: "unsafe", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadLocalAutomaticKey:               {ID: ThreadLocalAutomaticKey, Name: "thread-local.automatic-key", Family: "thread-local", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadLocalInitialNotCopyable:         {ID: ThreadLocalInitialNotCopyable, Name: "thread-local.initial-not-copyable", Family: "thread-local", DefaultSeverity: SeverityError, Mandatory: true},
	StaticTypeQualifiedAccess:             {ID: StaticTypeQualifiedAccess, Name: "static.type-qualified-access-required", Family: "static", DefaultSeverity: SeverityError, Mandatory: true},
	AsmInvalidRegisterOperandType:         {ID: AsmInvalidRegisterOperandType, Name: "asm.invalid-register-operand-type", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmInvalidRegister:                    {ID: AsmInvalidRegister, Name: "asm.invalid-register", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmForbiddenDirective:                 {ID: AsmForbiddenDirective, Name: "asm.forbidden-directive", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmControlFlow:                        {ID: AsmControlFlow, Name: "asm.control-flow", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmStackEffect:                        {ID: AsmStackEffect, Name: "asm.stack-effect", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmUndeclaredSymbol:                   {ID: AsmUndeclaredSymbol, Name: "asm.undeclared-symbol", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmUnavailableInstruction:             {ID: AsmUnavailableInstruction, Name: "asm.unavailable-instruction", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	DeprecatedTargetSelector:              {ID: DeprecatedTargetSelector, Name: "attribute.deprecated-target-selector", Family: "attribute", DefaultSeverity: SeverityWarning},
	ConstrainedPartMutation:               {ID: ConstrainedPartMutation, Name: "contracts.constrained-part-mutation", Family: "contracts", DefaultSeverity: SeverityError, Mandatory: true},
	CallableCopyErasure:                   {ID: CallableCopyErasure, Name: "callable.copy-restriction-erased", Family: "callable", DefaultSeverity: SeverityError, Mandatory: true},
	AsmOutputNeedsType:                    {ID: AsmOutputNeedsType, Name: "asm.output-needs-type", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmInvalidContract:                    {ID: AsmInvalidContract, Name: "asm.invalid-contract", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	AsmRejectedByAssembler:                {ID: AsmRejectedByAssembler, Name: "asm.rejected-by-assembler", Family: "asm", DefaultSeverity: SeverityError, Mandatory: true},
	StaticStoreOfShortLivedReference:      {ID: StaticStoreOfShortLivedReference, Name: "escape.static-store-of-short-lived-reference", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	ThreadLocalStoreOfShortLivedReference: {ID: ThreadLocalStoreOfShortLivedReference, Name: "escape.thread-local-store-of-short-lived-reference", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	ProductionDependsOnTest:               {ID: ProductionDependsOnTest, Name: "testing.production-dependency-on-test", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true},
	TryHandlerMissingRecoveryValue:        {ID: TryHandlerMissingRecoveryValue, Name: "errors.try-handler-missing-recovery-value", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	AmbiguousContextualArgument:           {ID: AmbiguousContextualArgument, Name: "types.ambiguous-contextual-argument", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	UnitPolymorphismReserved:              {ID: UnitPolymorphismReserved, Name: "units.unit-polymorphic-generics-reserved", Family: "units", DefaultSeverity: SeverityError, Mandatory: true},
	ExplicitReborrow:                      {ID: ExplicitReborrow, Name: "ownership.explicit-reborrow", Family: "ownership", DefaultSeverity: SeverityInformation, Mandatory: false},
	PitfallAdvisory:                       {ID: PitfallAdvisory, Name: "suspicious.pitfall", Family: "suspicious", DefaultSeverity: SeverityInformation, Mandatory: false},
	IndexOutOfBounds:                      {ID: IndexOutOfBounds, Name: "bounds.index-out-of-bounds", Family: "bounds", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeLocalStorage:                    {ID: EscapeLocalStorage, Name: "escape.local-storage", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeOuterPlace:                      {ID: EscapeOuterPlace, Name: "escape.outer-place", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeMatchPayload:                    {ID: EscapeMatchPayload, Name: "escape.match-payload", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeClosureCapture:                  {ID: EscapeClosureCapture, Name: "escape.closure-capture", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeProvenanceUnknown:               {ID: EscapeProvenanceUnknown, Name: "escape.provenance-unknown", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},
	EscapeVariadicPack:                    {ID: EscapeVariadicPack, Name: "escape.variadic-pack", Family: "escape", DefaultSeverity: SeverityError, Mandatory: true},

	ArenaResetLiveDependency:                      {ID: ArenaResetLiveDependency, Name: "arena.reset-live-dependency", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaReleaseLiveDependency:                    {ID: ArenaReleaseLiveDependency, Name: "arena.release-live-dependency", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	RequiredAnalysisInvalid:                       {ID: RequiredAnalysisInvalid, Name: "pipeline.required-analysis-invalid", Family: "pipeline", DefaultSeverity: SeverityError, Mandatory: true},
	RequiredProofUnavailable:                      {ID: RequiredProofUnavailable, Name: "pipeline.required-proof-unavailable", Family: "pipeline", DefaultSeverity: SeverityError, Mandatory: true},
	StackBudgetExceeded:                           {ID: StackBudgetExceeded, Name: "stack.budget-exceeded", Family: "stack", DefaultSeverity: SeverityError, Mandatory: true},
	StackBudgetProofUnavailable:                   {ID: StackBudgetProofUnavailable, Name: "stack.budget-proof-unavailable", Family: "stack", DefaultSeverity: SeverityError, Mandatory: true},
	StackBudgetUnboundedDemand:                    {ID: StackBudgetUnboundedDemand, Name: "stack.budget-unbounded-demand", Family: "stack", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidUnicodeScalarLiteral:                   {ID: InvalidUnicodeScalarLiteral, Name: "literal.invalid-unicode-scalar", Family: "literal", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidGenericParameterName:                   {ID: InvalidGenericParameterName, Name: "names.invalid-generic-type-parameter", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidNominalTypeName:                        {ID: InvalidNominalTypeName, Name: "names.invalid-nominal-type", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	GenericParameterShadowsType:                   {ID: GenericParameterShadowsType, Name: "names.generic-parameter-shadows-type", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	ParameterShadowsType:                          {ID: ParameterShadowsType, Name: "names.parameter-shadows-type", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	UnresolvedGenericExtern:                       {ID: UnresolvedGenericExtern, Name: "ffi.unresolved-generic-extern", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	UnknownAttribute:                              {ID: UnknownAttribute, Name: "attribute.unknown", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	ImmutableRequiresInitializer:                  {ID: ImmutableRequiresInitializer, Name: "variables.immutable-requires-initializer", Family: "variables", DefaultSeverity: SeverityError, Mandatory: true},
	UnattachedAttribute:                           {ID: UnattachedAttribute, Name: "attribute.unattached", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	ForbiddenTrySuccessHandler:                    {ID: ForbiddenTrySuccessHandler, Name: "error-handling.forbidden-try-success-handler", Family: "error-handling", DefaultSeverity: SeverityError, Mandatory: true},
	StorageSiteContract:                           {ID: StorageSiteContract, Name: "types.storage-site-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	UnresolvedImport:                              {ID: UnresolvedImport, Name: "modules.unresolved-import", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	UnionPayloadMoveStorage:                       {ID: UnionPayloadMoveStorage, Name: "ownership.union-payload-move-storage", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	DuplicateContractMembershipValue:              {ID: DuplicateContractMembershipValue, Name: "types.duplicate-in-contract-value", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	EmptyContractMembership:                       {ID: EmptyContractMembership, Name: "types.empty-in-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	RecursiveStructLayout:                         {ID: RecursiveStructLayout, Name: "struct.recursive-by-value-layout", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true},
	SwitchPatternBinding:                          {ID: SwitchPatternBinding, Name: "switch.pattern-binding", Family: "flow-control", DefaultSeverity: SeverityError, Mandatory: true},
	LocalShadowsDeclaration:                       {ID: LocalShadowsDeclaration, Name: "names.local-shadows-declaration", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	RegexContractUnavailable:                      {ID: RegexContractUnavailable, Name: "types.regex-contract-unavailable", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	DefaultViolatesContract:                       {ID: DefaultViolatesContract, Name: "types.default-violates-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	DefaultNotRepresentable:                       {ID: DefaultNotRepresentable, Name: "types.default-not-representable", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	AmbiguousImplicitDefault:                      {ID: AmbiguousImplicitDefault, Name: "types.ambiguous-implicit-default", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	TypeNoDefaultValue:                            {ID: TypeNoDefaultValue, Name: "types.no-default-value", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidDefaultedField:                         {ID: InvalidDefaultedField, Name: "struct.invalid-defaulted-field", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true},
	InapplicableContract:                          {ID: InapplicableContract, Name: "types.inapplicable-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	UnsatisfiableContractSet:                      {ID: UnsatisfiableContractSet, Name: "types.unsatisfiable-contract-set", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidContractArgument:                       {ID: InvalidContractArgument, Name: "types.invalid-contract-argument", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	IncompatibleMembershipValue:                   {ID: IncompatibleMembershipValue, Name: "types.incompatible-in-contract-value", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	ValueViolatesContract:                         {ID: ValueViolatesContract, Name: "types.value-violates-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true},
	ConstrainedAssignmentRequiresTry:              {ID: ConstrainedAssignmentRequiresTry, Name: "types.constrained-assignment-requires-try", Family: "types", DefaultSeverity: SeverityError, Mandatory: true, Retired: true},
	AuthoritativeMemberReplacement:                {ID: AuthoritativeMemberReplacement, Name: "members.authoritative-compiler-property", Family: "members", DefaultSeverity: SeverityError, Mandatory: true},
	RecursiveUnionLayout:                          {ID: RecursiveUnionLayout, Name: "union.recursive-by-value-layout", Family: "union", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaUnsizedAllocationType:                    {ID: ArenaUnsizedAllocationType, Name: "arena.unsized-allocation-type", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaAllocationMissingDefault:                 {ID: ArenaAllocationMissingDefault, Name: "arena.allocation-missing-default", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	ArenaNonTrivialDestructionType:                {ID: ArenaNonTrivialDestructionType, Name: "arena.non-trivially-destructible-allocation", Family: "arena", DefaultSeverity: SeverityError, Mandatory: true},
	StructuralMutationDuringIteration:             {ID: StructuralMutationDuringIteration, Name: "for.structural-mutation-during-iteration", Family: "flow-control", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignUnknownCFundamentalType:                {ID: ForeignUnknownCFundamentalType, Name: "ffi.unknown-c-fundamental-type", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignCABIModelUnavailable:                   {ID: ForeignCABIModelUnavailable, Name: "ffi.c-abi-model-unavailable", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignUnresolvedCBindingType:                 {ID: ForeignUnresolvedCBindingType, Name: "ffi.unresolved-c-binding-type", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignFunctionPointerMayBeNull:               {ID: ForeignFunctionPointerMayBeNull, Name: "ffi.function-pointer-may-be-null", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidDereferenceOperand:                     {ID: InvalidDereferenceOperand, Name: "reference.invalid-dereference-operand", Family: "reference", DefaultSeverity: SeverityError, Mandatory: true},
	InitializerFieldNotSet:                        {ID: InitializerFieldNotSet, Name: "construction.field-not-set", Family: "construction", DefaultSeverity: SeverityError, Mandatory: true},
	ReceiverFieldLeftEmpty:                        {ID: ReceiverFieldLeftEmpty, Name: "ownership.receiver-field-left-empty", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidForeignCallback:                        {ID: InvalidForeignCallback, Name: "ffi.invalid-callback", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	IncompleteForeignType:                         {ID: IncompleteForeignType, Name: "ffi.incomplete-foreign-type", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidForeignBitfield:                        {ID: InvalidForeignBitfield, Name: "ffi.invalid-c-bitfield", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignBitfieldAccess:                         {ID: ForeignBitfieldAccess, Name: "ffi.c-bitfield-access", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidFlexibleArray:                          {ID: InvalidFlexibleArray, Name: "ffi.invalid-flexible-array", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	FlexibleArrayAccess:                           {ID: FlexibleArrayAccess, Name: "ffi.flexible-array-access", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ForbiddenOwnershipBookkeeping:                 {ID: ForbiddenOwnershipBookkeeping, Name: "ownership.forbidden-bookkeeping", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	ForeignUnionConstruction:                      {ID: ForeignUnionConstruction, Name: "ffi.foreign-union-construction", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	IllegalForeignType:                            {ID: IllegalForeignType, Name: "ffi.illegal-foreign-type", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	NullOutsideUnsafe:                             {ID: NullOutsideUnsafe, Name: "ffi.null-outside-unsafe", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	NullWithoutRawPointerContext:                  {ID: NullWithoutRawPointerContext, Name: "ffi.null-without-raw-pointer-context", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	NullEquality:                                  {ID: NullEquality, Name: "ffi.null-equality", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	NullTestRequiresRawPointer:                    {ID: NullTestRequiresRawPointer, Name: "ffi.null-test-requires-raw-pointer", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidCustomFreeDeclaration:                  {ID: InvalidCustomFreeDeclaration, Name: "destruction.invalid-custom-free", Family: "destruction", DefaultSeverity: SeverityError, Mandatory: true},
	CustomFreePartialMove:                         {ID: CustomFreePartialMove, Name: "ownership.custom-free-partial-move", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	DeferInsideFree:                               {ID: DeferInsideFree, Name: "destruction.defer-inside-free", Family: "destruction", DefaultSeverity: SeverityError, Mandatory: true},
	FreeConsumesSelf:                              {ID: FreeConsumesSelf, Name: "destruction.free-consumes-self", Family: "destruction", DefaultSeverity: SeverityError, Mandatory: true},
	UseAfterMove:                                  {ID: UseAfterMove, Name: "ownership.use-after-move", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	ConditionallyUnavailableUse:                   {ID: ConditionallyUnavailableUse, Name: "ownership.conditionally-unavailable-use", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	PartiallyUnavailableUse:                       {ID: PartiallyUnavailableUse, Name: "ownership.partially-unavailable-use", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	HeterogeneousTryErrorBinding:                  {ID: HeterogeneousTryErrorBinding, Name: "errors.heterogeneous-try-error-binding", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	NoPanicViolation:                              {ID: NoPanicViolation, Name: "panic.no-panic-violation", Family: "panic", DefaultSeverity: SeverityError, Mandatory: true},
	TryPropagationIncompatible:                    {ID: TryPropagationIncompatible, Name: "errors.try-propagation-incompatible", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	TryResidualUnpropagatable:                     {ID: TryResidualUnpropagatable, Name: "errors.try-residual-unpropagatable", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidTryHandlerPattern:                      {ID: InvalidTryHandlerPattern, Name: "errors.invalid-try-handler-pattern", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	TryAssignmentWithoutFallibleTarget:            {ID: TryAssignmentWithoutFallibleTarget, Name: "errors.try-assignment-without-fallible-target", Family: "errors", DefaultSeverity: SeverityError, Mandatory: true},
	StringMaterializationRequiresTry:              {ID: StringMaterializationRequiresTry, Name: "operators.string-materialization-requires-try", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true},
	StringMaterializationWithoutAllocationContext: {ID: StringMaterializationWithoutAllocationContext, Name: "allocation.string-materialization-without-context", Family: "allocation", DefaultSeverity: SeverityError, Mandatory: true},
	ConfusableIdentifier:                          {ID: ConfusableIdentifier, Name: "names.confusable-identifier", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	ToStringSignature:                             {ID: ToStringSignature, Name: "members.tostring-signature", Family: "members", DefaultSeverity: SeverityError, Mandatory: true},
	GenericTypePackExpansionUnavailable:           {ID: GenericTypePackExpansionUnavailable, Name: "compiler.type-pack-expansion-unavailable", Family: "compiler-capability", DefaultSeverity: SeverityError, Mandatory: true},
	SemanticCompileTimeExecutionUnavailable:       {ID: SemanticCompileTimeExecutionUnavailable, Name: "compile-time.execution-unavailable", Family: "compile-time", DefaultSeverity: SeverityError, Mandatory: true},
	AssertConditionNotBool:                        {ID: AssertConditionNotBool, Name: "panic.assert-condition-not-bool", Family: "panic", DefaultSeverity: SeverityError, Mandatory: true},
	IfConditionNotBool:                            {ID: IfConditionNotBool, Name: "control-flow.if-condition-not-bool", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	UnresolvedCreationLifecycle:                   {ID: UnresolvedCreationLifecycle, Name: "ownership.unresolved-creation-result", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	UnresolvedChildLifecycle:                      {ID: UnresolvedChildLifecycle, Name: "ownership.unresolved-child-handle", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	DetachBeforeCreationHandled:                   {ID: DetachBeforeCreationHandled, Name: "ownership.detach-before-creation-handled", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	MatchExpressionWithoutValue:                   {ID: MatchExpressionWithoutValue, Name: "control-flow.match-expression-without-value", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	ImmutablePlaceAssignment:                      {ID: ImmutablePlaceAssignment, Name: "variables.immutable-place-assignment", Family: "variables", DefaultSeverity: SeverityError, Mandatory: true},
	ImmutableVariableAssignment:                   {ID: ImmutableVariableAssignment, Name: "variables.immutable-variable-assignment", Family: "variables", DefaultSeverity: SeverityError, Mandatory: true},
	UnassignedUse:                                 {ID: UnassignedUse, Name: "variables.unassigned-use", Family: "variables", DefaultSeverity: SeverityError, Mandatory: true},
	DiscardWithoutValue:                           {ID: DiscardWithoutValue, Name: "ownership.discard-without-value", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidExplicitMove:                           {ID: InvalidExplicitMove, Name: "ownership.invalid-explicit-move", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	OverlappingTransfer:                           {ID: OverlappingTransfer, Name: "ownership.overlapping-transfer", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	InvalidParameterMode:                          {ID: InvalidParameterMode, Name: "functions.invalid-parameter-mode", Family: "functions", DefaultSeverity: SeverityError, Mandatory: true},
	ResourceOpenAtScopeExit:                       {ID: ResourceOpenAtScopeExit, Name: "ownership.resource-open-at-scope-exit", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	AssignmentInCondition:                         {ID: AssignmentInCondition, Name: "control-flow.assignment-in-condition", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	CAliasOutsideBindingModule:                    {ID: CAliasOutsideBindingModule, Name: "ffi.c-alias-outside-binding-module", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	CAliasInvalidName:                             {ID: CAliasInvalidName, Name: "ffi.c-alias-invalid-name", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	CAliasDuplicate:                               {ID: CAliasDuplicate, Name: "ffi.c-alias-duplicate", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	CAliasCycle:                                   {ID: CAliasCycle, Name: "ffi.c-alias-cycle", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	CAliasIllegalTarget:                           {ID: CAliasIllegalTarget, Name: "ffi.c-alias-illegal-target", Family: "ffi", DefaultSeverity: SeverityError, Mandatory: true},
	ExplicitSelfParameter:                         {ID: ExplicitSelfParameter, Name: "declarations.explicit-self-parameter", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	ParameterShadowsDeclaration:                   {ID: ParameterShadowsDeclaration, Name: "names.parameter-shadows-declaration", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	GenericParameterShadowsDeclaration:            {ID: GenericParameterShadowsDeclaration, Name: "names.generic-parameter-shadows-declaration", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceMemberMissing:                        {ID: InterfaceMemberMissing, Name: "interfaces.missing-member", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	InterfaceMemberIncompatible:                   {ID: InterfaceMemberIncompatible, Name: "interfaces.incompatible-member", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true},
	NoAllocViolation:                              {ID: NoAllocViolation, Name: "allocation.no-alloc-violation", Family: "allocation", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramEntryMissing:                           {ID: ProgramEntryMissing, Name: "initialization.missing-entry", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramEntryInvalid:                           {ID: ProgramEntryInvalid, Name: "initialization.invalid-entry", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	ProgramEntryDuplicate:                         {ID: ProgramEntryDuplicate, Name: "initialization.duplicate-entry", Family: "initialization", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeDuplicate:                            {ID: AttributeDuplicate, Name: "attribute.duplicate", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeDuplicateArgument:                    {ID: AttributeDuplicateArgument, Name: "attribute.duplicate-argument", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeInvalidArgument:                      {ID: AttributeInvalidArgument, Name: "attribute.invalid-argument", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeNotAllowedOnTarget:                   {ID: AttributeNotAllowedOnTarget, Name: "attribute.not-allowed-on-target", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	NoBlockViolation:                              {ID: NoBlockViolation, Name: "blocking.no-block-violation", Family: "blocking", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeConflict:                             {ID: AttributeConflict, Name: "attribute.conflict", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	AttributeArgumentNotCompileTime:               {ID: AttributeArgumentNotCompileTime, Name: "attribute.argument-not-compile-time", Family: "attribute", DefaultSeverity: SeverityError, Mandatory: true},
	ArrayRangeSegmentInvalid:                      {ID: ArrayRangeSegmentInvalid, Name: "collections.range-segment-invalid", Family: "collections", DefaultSeverity: SeverityError, Mandatory: true},
	UseAfterDiscard:                               {ID: UseAfterDiscard, Name: "ownership.use-after-discard", Family: "ownership", DefaultSeverity: SeverityError, Mandatory: true},
	UnreachableStatement:                          {ID: UnreachableStatement, Name: "control-flow.unreachable-statement", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	UnreachableBranch:                             {ID: UnreachableBranch, Name: "control-flow.unreachable-branch", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	DeadStore:                                     {ID: DeadStore, Name: "data-flow.dead-store", Family: "data-flow", DefaultSeverity: SeverityError, Mandatory: true, Arguments: []ArgumentDefinition{{Name: "binding", Kind: ArgumentIdentifier, Required: true, Description: "Resolved local binding whose stored value is overwritten before any read."}}},
	UnreachableArm:                                {ID: UnreachableArm, Name: "control-flow.unreachable-arm", Family: "control-flow", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedLocalVariable:                           {ID: UnusedLocalVariable, Name: "declarations.unused-local-variable", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedLocalConstant:                           {ID: UnusedLocalConstant, Name: "declarations.unused-local-constant", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedCapture:                                 {ID: UnusedCapture, Name: "lambdas.unused-capture", Family: "lambdas", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedGenericParameter:                        {ID: UnusedGenericParameter, Name: "generics.unused-parameter", Family: "generics", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedImport:                                  {ID: UnusedImport, Name: "modules.unused-import", Family: "modules", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedParameter:                               {ID: UnusedParameter, Name: "declarations.unused-parameter", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	UnusedPrivateSymbol:                           {ID: UnusedPrivateSymbol, Name: "declarations.unused-private-symbol", Family: "declarations", DefaultSeverity: SeverityError, Mandatory: true},
	ReservedDeclarationName:                       {ID: ReservedDeclarationName, Name: "names.reserved-declaration-name", Family: "names", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnknownEscape:                            {ID: LexerUnknownEscape, Name: "lexer.unknown-escape", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerMalformedEscape:                          {ID: LexerMalformedEscape, Name: "lexer.malformed-escape", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerInvalidUnicodeEscape:                     {ID: LexerInvalidUnicodeEscape, Name: "lexer.invalid-unicode-escape", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerCharacterLiteralLength:                   {ID: LexerCharacterLiteralLength, Name: "lexer.character-literal-length", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerMalformedBaseLiteral:                     {ID: LexerMalformedBaseLiteral, Name: "lexer.malformed-base-literal", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerInvalidBaseDigit:                         {ID: LexerInvalidBaseDigit, Name: "lexer.invalid-base-digit", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerInvalidDigitSeparator:                    {ID: LexerInvalidDigitSeparator, Name: "lexer.invalid-digit-separator", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerInvalidNumericSuffix:                     {ID: LexerInvalidNumericSuffix, Name: "lexer.invalid-numeric-suffix", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerMissingExponentDigits:                    {ID: LexerMissingExponentDigits, Name: "lexer.missing-exponent-digits", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedBlockComment:                 {ID: LexerUnterminatedBlockComment, Name: "lexer.unterminated-block-comment", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedOrdinaryString:               {ID: LexerUnterminatedOrdinaryString, Name: "lexer.unterminated-ordinary-string", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedRawString:                    {ID: LexerUnterminatedRawString, Name: "lexer.unterminated-raw-string", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedCharacterLiteral:             {ID: LexerUnterminatedCharacterLiteral, Name: "lexer.unterminated-character-literal", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedInterpolatedString:           {ID: LexerUnterminatedInterpolatedString, Name: "lexer.unterminated-interpolated-string", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerInvalidSourceCharacter:                   {ID: LexerInvalidSourceCharacter, Name: "lexer.invalid-source-character", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnescapedInterpolationClosingBrace:       {ID: LexerUnescapedInterpolationClosingBrace, Name: "lexer.unescaped-interpolation-closing-brace", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerUnterminatedMLIRBody:                     {ID: LexerUnterminatedMLIRBody, Name: "lexer.unterminated-mlir-body", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true},
	LexerNonNFCIdentifier: {
		ID: LexerNonNFCIdentifier, Name: "lexer.non-nfc-identifier", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true,
	},
	LexerIdentifierCharacter: {
		ID: LexerIdentifierCharacter, Name: "lexer.invalid-identifier-character", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true,
	},
	LexerInvalidUTF8: {
		ID: LexerInvalidUTF8, Name: "lexer.invalid-utf8", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true,
	},
	LexerUnexpectedByteOrderMark: {
		ID: LexerUnexpectedByteOrderMark, Name: "lexer.unexpected-byte-order-mark", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true,
	},
	LexerUnsupportedWhitespace: {
		ID: LexerUnsupportedWhitespace, Name: "lexer.unsupported-unicode-whitespace", Family: "lexer", DefaultSeverity: SeverityError, Mandatory: true,
	},
	ParserSyntaxError: {
		ID:              ParserSyntaxError,
		Name:            "parser.syntax-error",
		Family:          "parser",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	ParserMissingToken:          parserDefinition(ParserMissingToken, "parser.missing-token"),
	ParserUnexpectedToken:       parserDefinition(ParserUnexpectedToken, "parser.unexpected-token"),
	ParserUnterminatedDelimiter: parserDefinition(ParserUnterminatedDelimiter, "parser.unterminated-delimiter"),
	ParserInvalidDeclaration:    parserDefinition(ParserInvalidDeclaration, "parser.invalid-declaration"),
	ParserInvalidStatement:      parserDefinition(ParserInvalidStatement, "parser.invalid-statement"),
	ParserInvalidExpression:     parserDefinition(ParserInvalidExpression, "parser.invalid-expression"),
	ParserInvalidTypeReference:  parserDefinition(ParserInvalidTypeReference, "parser.invalid-type-reference"),
	ParserInvalidPattern:        parserDefinition(ParserInvalidPattern, "parser.invalid-pattern"),
	ParserMissingSeparator:      parserDefinition(ParserMissingSeparator, "parser.missing-separator"),
	ParserMisplacedKeyword:      parserDefinition(ParserMisplacedKeyword, "parser.misplaced-keyword"),
	ParserReservedSyntax:        parserDefinition(ParserReservedSyntax, "parser.reserved-syntax"),
	ParserInvalidAssignmentExpr: parserDefinition(
		ParserInvalidAssignmentExpr,
		"parser.invalid-assignment-expression",
	),
	ParserChainedComparison:             parserDefinition(ParserChainedComparison, "parser.chained-comparison"),
	ParserRecoveryLimit:                 parserDefinition(ParserRecoveryLimit, "parser.recovery-limit"),
	ParserUnexpectedEndOfFile:           parserDefinition(ParserUnexpectedEndOfFile, "parser.unexpected-end-of-file"),
	ParserInvalidBlockMember:            parserDefinition(ParserInvalidBlockMember, "parser.invalid-block-member"),
	ParserUnimplementedFunction:         parserDefinition(ParserUnimplementedFunction, "parser.unimplemented-function"),
	ParserInvalidTestDeclaration:        parserDefinition(ParserInvalidTestDeclaration, "parser.invalid-test-declaration"),
	ParserMalformedForeignQualification: parserDefinition(ParserMalformedForeignQualification, "parser.malformed-foreign-qualification"),
	ParserUnsupportedForeignForm:        parserDefinition(ParserUnsupportedForeignForm, "parser.unsupported-foreign-form"),
	ParserLegacyAssignedType:            parserDefinition(ParserLegacyAssignedType, "parser.legacy-assigned-type"),
	ParserMultipleUnderlyingTypes:       parserDefinition(ParserMultipleUnderlyingTypes, "parser.multiple-underlying-types"),
	ParserLegacyInlineContract:          parserDefinition(ParserLegacyInlineContract, "parser.legacy-inline-contract"),
	ParserPrefixSequenceType:            parserDefinition(ParserPrefixSequenceType, "parser.prefix-sequence-type"),
	ParserFutureStructDeclaration:       parserDefinition(ParserFutureStructDeclaration, "parser.future-struct-declaration"),
	ParserLegacyEnumColonInitializer:    parserDefinition(ParserLegacyEnumColonInitializer, "parser.legacy-enum-colon-initializer"),
	ParserMultipleTypeDeclarationNames:  parserDefinition(ParserMultipleTypeDeclarationNames, "parser.multiple-type-declaration-names"),
	ParserFunctionLikeAssert:            parserDefinition(ParserFunctionLikeAssert, "parser.function-like-assert"),
	ParserAssertMessageNotLiteral:       parserDefinition(ParserAssertMessageNotLiteral, "parser.assert-message-not-literal"),
	ParserAssertMessageSeparator:        parserDefinition(ParserAssertMessageSeparator, "parser.assert-message-separator"),
	ParserAssertMissingCondition:        parserDefinition(ParserAssertMissingCondition, "parser.assert-missing-condition"),
	ParserLegacyTryMatchWrapper:         parserDefinition(ParserLegacyTryMatchWrapper, "parser.legacy-try-match-wrapper"),
	// rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md §2.1
	ParserRemovedUppercaseForeignQualifier:   parserDefinition(ParserRemovedUppercaseForeignQualifier, "parser.removed-uppercase-foreign-qualifier"),
	ParserInvalidHardwareDeclaration:         parserDefinition(ParserInvalidHardwareDeclaration, "parser.invalid-hardware-declaration"),
	ParserInterfaceConformancePlacement:      parserDefinition(ParserInterfaceConformancePlacement, "parser.interface-conformance-placement"),
	ParserFormerFileTarget:                   parserDefinition(ParserFormerFileTarget, "parser.former-file-target"),
	ParserConsumingInterfaceReceiver:         parserDefinition(ParserConsumingInterfaceReceiver, "parser.consuming-interface-receiver"),
	ParserExecutionRequirementEntry:          parserDefinition(ParserExecutionRequirementEntry, "parser.unsupported-execution-requirement"),
	ParserExecutionRequirementEmpty:          parserDefinition(ParserExecutionRequirementEmpty, "parser.empty-execution-requirement-clause"),
	ParserExecutionRequirementRepeatedEntry:  parserDefinition(ParserExecutionRequirementRepeatedEntry, "parser.repeated-execution-requirement"),
	ParserExecutionRequirementRepeatedClause: parserDefinition(ParserExecutionRequirementRepeatedClause, "parser.repeated-execution-requirement-clause"),
	ParserExecutionRequirementMalformed:      parserDefinition(ParserExecutionRequirementMalformed, "parser.malformed-execution-requirement-clause"),
	ParserSetLiteralSeparator:                parserDefinition(ParserSetLiteralSeparator, "parser.set-literal-separator"),
	ParserMLIRBodyPlacement:                  parserDefinition(ParserMLIRBodyPlacement, "parser.mlir-body-placement"),
	ParserMutFnInImpl:                        parserDefinition(ParserMutFnInImpl, "parser.mut-fn-in-impl"),
	ParserCompatibilitySyntax: {
		ID:              ParserCompatibilitySyntax,
		Name:            "parser.compatibility-syntax",
		Family:          "parser",
		DefaultSeverity: SeverityWarning,
		Mandatory:       false,
	},
	MissingModuleDeclaration: {
		ID:              MissingModuleDeclaration,
		Name:            "modules.missing-module-declaration",
		Family:          "modules",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	DuplicateModuleDeclaration: {
		ID:              DuplicateModuleDeclaration,
		Name:            "modules.duplicate-module-declaration",
		Family:          "modules",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	ModuleDeclarationConflict: {
		ID:              ModuleDeclarationConflict,
		Name:            "names.module-declaration-conflict",
		Family:          "names",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	DuplicateLocalVariable: {
		ID:              DuplicateLocalVariable,
		Name:            "names.duplicate-local-variable",
		Family:          "names",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	UnhandledMustUseResult: {
		ID:              UnhandledMustUseResult,
		Name:            "ownership.unhandled-must-use-result",
		Family:          "ownership",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	NonDiscardableValue: {
		ID:              NonDiscardableValue,
		Name:            "ownership.non-discardable-value",
		Family:          "ownership",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
	},
	ImplicitMoveDisallowed: {
		ID:              ImplicitMoveDisallowed,
		Name:            "ownership.implicit-move-disallowed",
		Family:          "ownership",
		DefaultSeverity: SeverityError,
		Mandatory:       true,
		Arguments: []ArgumentDefinition{
			{Name: "transfer_intent", Kind: ArgumentText, Required: false, Description: "consuming-parameter when the destination is a parameter declared to take ownership (`->name`), so a call-site `<-` is the proven repair; absent otherwise."},
		},
	},
	InvalidExplicitDefault: {
		ID: InvalidExplicitDefault, Name: "types.invalid-explicit-default", Family: "types", DefaultSeverity: SeverityError, Mandatory: true,
	},
	NoDefaultValue: {
		ID: NoDefaultValue, Name: "variables.nondefaultable-requires-initializer", Family: "variables", DefaultSeverity: SeverityError, Mandatory: true,
	},
	MissingNonDefaultableField: {
		ID: MissingNonDefaultableField, Name: "struct.missing-nondefaultable-field", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidMembershipValue: {
		ID: InvalidMembershipValue, Name: "types.in-list-value-violates-contract", Family: "types", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InterfaceInheritanceCycle: {
		ID: InterfaceInheritanceCycle, Name: "interfaces.inheritance-cycle", Family: "interfaces", DefaultSeverity: SeverityError, Mandatory: true,
	},
	IncompatibleUnitConversion: {
		ID: IncompatibleUnitConversion, Name: "units.incompatible-conversion-dimensions", Family: "units", DefaultSeverity: SeverityError, Mandatory: true,
	},
	IncompleteEnumSwitch: {
		ID: IncompleteEnumSwitch, Name: "switch.incomplete-enum-coverage", Family: "flow-control", DefaultSeverity: SeverityWarning, Mandatory: false,
	},
	DuplicateSwitchCase: {
		ID: DuplicateSwitchCase, Name: "switch.duplicate-constant-case", Family: "flow-control", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorNonOrderable: {
		ID: OperatorNonOrderable, Name: "operator.non-orderable-operands", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorIncompatibleOperands: {
		ID: OperatorIncompatibleOperands, Name: "operator.incompatible-operand-types", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorInvalidShiftCount: {
		ID: OperatorInvalidShiftCount, Name: "operator.invalid-shift-count", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorShiftOverflow: {
		ID: OperatorShiftOverflow, Name: "operator.signed-left-shift-overflow", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorNonComparable: {
		ID: OperatorNonComparable, Name: "operator.non-comparable-operands", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorStringRuntimeConcat: {
		ID: OperatorStringRuntimeConcat, Name: "operator.string-runtime-concat", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true, Retired: true,
	},
	OperatorInvalidMembership: {
		ID: OperatorInvalidMembership, Name: "operator.invalid-membership", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorInvalidConcatOperand: {
		ID: OperatorInvalidConcatOperand, Name: "operator.invalid-concat-operand", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorInvalidInterpolationValue: {
		ID: OperatorInvalidInterpolationValue, Name: "operator.invalid-interpolation-value", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorIntegerOverflow: {
		ID: OperatorIntegerOverflow, Name: "operator.constant-integer-overflow", Family: "operators", DefaultSeverity: SeverityWarning, Mandatory: false,
	},
	OperatorDivisionByZero: {
		ID: OperatorDivisionByZero, Name: "operator.constant-division-by-zero", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	OperatorRemainderByZero: {
		ID: OperatorRemainderByZero, Name: "operator.constant-remainder-by-zero", Family: "operators", DefaultSeverity: SeverityError, Mandatory: true,
	},
	TestDeclarationOutsideTestFile: {
		ID: TestDeclarationOutsideTestFile, Name: "testing.declaration-outside-test-file", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	TestDeclarationOutsideTestPlan: {ID: TestDeclarationOutsideTestPlan, Name: "testing.declaration-outside-test-plan", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true},
	EmptyTestName: {
		ID: EmptyTestName, Name: "testing.empty-test-name", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	DuplicateTestIdentity: {
		ID: DuplicateTestIdentity, Name: "testing.duplicate-test-identity", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	TestReturnValue: {
		ID: TestReturnValue, Name: "testing.return-value", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	TestingOutsideTestContext: {
		ID: TestingOutsideTestContext, Name: "testing.outside-test-context", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingExpectArguments: {
		ID: InvalidTestingExpectArguments, Name: "testing.invalid-expect-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingRequireArguments: {
		ID: InvalidTestingRequireArguments, Name: "testing.invalid-require-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingLogArguments: {
		ID: InvalidTestingLogArguments, Name: "testing.invalid-log-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingExpectEqualArguments: {
		ID: InvalidTestingExpectEqualArguments, Name: "testing.invalid-expect-equal-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingRequireEqualArguments: {
		ID: InvalidTestingRequireEqualArguments, Name: "testing.invalid-require-equal-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingTerminationArguments: {
		ID: InvalidTestingTerminationArguments, Name: "testing.invalid-termination-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	CollectionGrowthWithoutAllocationContext: {
		ID: CollectionGrowthWithoutAllocationContext, Name: "allocation.collection-growth-without-context", Family: "allocation", DefaultSeverity: SeverityError, Mandatory: true,
	},
	InvalidTestingRunArguments: {
		ID: InvalidTestingRunArguments, Name: "testing.invalid-run-arguments", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	TerminalTestingOperationInDefer: {
		ID: TerminalTestingOperationInDefer, Name: "testing.terminal-operation-in-defer", Family: "testing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	StructLayoutModifierInvalidArgument: {
		ID: StructLayoutModifierInvalidArgument, Name: "struct.layout-modifier-invalid-argument", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true,
	},
	StructLayoutModifierInvalidPlacement: {
		ID: StructLayoutModifierInvalidPlacement, Name: "struct.layout-modifier-invalid-placement", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true,
	},
	StructLayoutModifierConflict: {
		ID: StructLayoutModifierConflict, Name: "struct.layout-modifier-conflict", Family: "struct", DefaultSeverity: SeverityError, Mandatory: true,
	},
	MisalignedFieldReference: {
		ID: MisalignedFieldReference, Name: "borrowing.misaligned-field-reference", Family: "borrowing", DefaultSeverity: SeverityError, Mandatory: true,
	},
	UnreachableTryHandler: {
		ID: UnreachableTryHandler, Name: "error-handling.unreachable-try-handler", Family: "error-handling", DefaultSeverity: SeverityError, Mandatory: true,
	},
	RedundantAssociatedStatic: {
		ID:              RedundantAssociatedStatic,
		Name:            "associated-values.redundant-static",
		Family:          "declarations",
		DefaultSeverity: SeverityInformation,
		Mandatory:       false,
		Retired:         true,
	},
	LargeValueParameter: {
		ID:              LargeValueParameter,
		Name:            "performance.large-value-parameter",
		Family:          "performance",
		DefaultSeverity: SeverityInformation,
		Mandatory:       false,
	},
	RedundantStateTestComparison: {
		ID:              RedundantStateTestComparison,
		Name:            "operators.redundant-state-test-comparison",
		Family:          "operators",
		DefaultSeverity: SeverityWarning,
		Mandatory:       false,
	},
	NegatedStateTest: {
		ID:              NegatedStateTest,
		Name:            "operators.negated-state-test",
		Family:          "operators",
		DefaultSeverity: SeverityWarning,
		Mandatory:       false,
	},
}

func parserDefinition(id string, name string) Definition {
	return Definition{ID: id, Name: name, Family: "parser", DefaultSeverity: SeverityError, Mandatory: true}
}

func Lookup(id string) (Definition, bool) {
	definition, ok := registry[id]
	if !ok {
		return Definition{}, false
	}
	return definitionSnapshot(definition), true
}

func DefaultSeverity(id string) Severity {
	if definition, ok := Lookup(id); ok {
		return definition.DefaultSeverity
	}
	return ""
}

func All() []Definition {
	definitions := make([]Definition, 0, len(registry))
	for _, definition := range registry {
		definitions = append(definitions, definitionSnapshot(definition))
	}
	sort.Slice(definitions, func(i int, j int) bool {
		return definitions[i].ID < definitions[j].ID
	})
	return definitions
}

func Validate() error {
	names := map[string]string{}
	for id, definition := range registry {
		if definition.ID != id {
			return fmt.Errorf("diagnostic registry key %s does not match definition ID %s", id, definition.ID)
		}
		if err := validateDefinition(definitionSnapshot(definition)); err != nil {
			return err
		}
		if definition.Name == "" {
			return fmt.Errorf("diagnostic %s is missing a symbolic name", id)
		}
		if previousID, exists := names[definition.Name]; exists {
			return fmt.Errorf("diagnostic name %s is used by both %s and %s", definition.Name, previousID, id)
		}
		names[definition.Name] = id
		switch definition.DefaultSeverity {
		case SeverityError, SeverityWarning, SeverityInformation:
		default:
			return fmt.Errorf("diagnostic %s has invalid severity %q", id, definition.DefaultSeverity)
		}
	}
	return nil
}

// IsNonUseProof reports a diagnostic that proves a declaration is never used.
// Such a proof needs syntactically valid source: a parse error can drop the
// use, so tools publish it only for a document without parser diagnostics.
// Rules: rules/tooling/diagnostics.md — §§ 22(5), 22(5a).
func IsNonUseProof(id string) bool {
	return id == UnusedLocalVariable || id == UnusedLocalConstant || id == UnusedCapture || id == UnusedGenericParameter || id == UnusedImport || id == UnusedParameter || id == UnusedPrivateSymbol
}
