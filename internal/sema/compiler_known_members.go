package sema

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

type CompilerKnownMemberKind string

const (
	CompilerKnownValueExpression    CompilerKnownMemberKind = "value"
	CompilerKnownProperty           CompilerKnownMemberKind = "property"
	CompilerKnownMethod             CompilerKnownMemberKind = "method"
	CompilerKnownAssociatedFunction CompilerKnownMemberKind = "associated-function"
)

type CompilerKnownMember struct {
	// BoundReceiver identifies the receiver instance for presentation only;
	// ID retains the stable semantic operation identity.
	// Selectable is the canonical primitive-wait eligibility shared with select analysis.
	// Rules: rules/concurrency/select.md — §§51,54,58–59.
	Selectable    bool
	BoundReceiver string
	ID            string
	Name          string
	LegacyNames   []string
	Kind          CompilerKnownMemberKind
	Result        Type
	Signature     string
	// Parameters and CallerObligations are compiler-owned presentation facts,
	// not proof that a particular call satisfies the operation's contract.
	// Rules: rules/memory/raw_pointers.md — §§5.2,11–15,35;
	// rules/tooling/lsp.md — "Signature help".
	Parameters []FunctionParameter
	// OptionalParameters counts trailing parameters with independently valid
	// omitted/present overloads, resolved by the owning member producer.
	// Rules: rules/library/core-library.md — §§10.2,10.4,10.6;
	// rules/compiler/compiler_known_members.md — §74.3, LSP.
	OptionalParameters int
	CallerObligations  []string
	Documentation      string
	Unsafe             bool
	Effects            []EffectKind
	// AllocationBehavior is an explicit operation contract, independent from
	// volatile/panic effects. Empty means no allocation-freedom proof.
	// Rules: rules/memory/allocation.md — §§20(5),24(3),(6).
	AllocationBehavior AllocationKnowledge
	// StructuralMutation is an operation-contract fact consumed by parameter
	// usage analysis; it is not inferred from the source-level member name.
	StructuralMutation bool
	// ElementMutation is an operation that changes stored elements in place
	// without changing the structure (Reverse, Sort, SortBy, Fill).
	ElementMutation bool
	// Category is the semantic-authority classification that determines
	// replacement and conflict policy.
	Category CompilerKnownMemberCategory
	// DeclarationSource is the Sec source file that owns the declaration; it
	// is empty for a compiler-semantic member (compiler_known_authority.go).
	// Rules: rules/compiler/compiler_known_members.md — § 113C(1)–(3).
	DeclarationSource string
	// Rule, Receiver, and TargetRestriction are presentation metadata for
	// hover and synthetic definitions (compiler_known_synthetic.go).
	Rule              string
	Receiver          string
	TargetRestriction string
}

// CompilerKnownMemberCategory classifies a compiler-known member by semantic
// authority. The labels are compiler registry categories, not Sec enums.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — § 6 "Compiler-known fundamental categories", § 22 "Registry synchronization"
type CompilerKnownMemberCategory string

const (
	CompilerProvidedFallbackMember        CompilerKnownMemberCategory = "CompilerProvidedFallbackMember"
	AuthoritativeCompilerSemanticProperty CompilerKnownMemberCategory = "AuthoritativeCompilerSemanticProperty"
	CompilerKnownOperation                CompilerKnownMemberCategory = "CompilerKnownOperation"
	PrivilegedCoreMember                  CompilerKnownMemberCategory = "PrivilegedCoreMember"
	OrdinaryUserMember                    CompilerKnownMemberCategory = "OrdinaryUserMember"
)

// UserReplacementPermitted reports whether an exact user-owned member may
// replace this compiler-known member on an eligible user-owned type.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 7, 9, 11, 22, 23
func (category CompilerKnownMemberCategory) UserReplacementPermitted() bool {
	return category == CompilerProvidedFallbackMember || category == OrdinaryUserMember
}

// MutatesReceiver reports an operation that needs mutable authority over its
// receiver: it changes the structure or the stored elements.
// Rules: rules/memory/borrowing.md — § 7; rules/collections/collections.md — §§ 6.7, 13.12, 23.
func (member CompilerKnownMember) MutatesReceiver() bool {
	return member.StructuralMutation || member.ElementMutation
}

// classifyCompilerKnownMember assigns the § 6 category: the universal
// ToString() is the compiler-provided fallback, compiler-known properties
// expose authoritative semantic facts (layout, length, emptiness, shaped and
// numeric facts), and compiler-known methods and associated functions are
// compiler-known operations.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 6–8, 11, 22
func classifyCompilerKnownMember(member CompilerKnownMember) CompilerKnownMember {
	if member.Category != "" {
		return member
	}
	switch {
	case member.Name == "ToString" && member.Kind == CompilerKnownMethod && strings.HasPrefix(member.ID, "CKM-TOSTRING"):
		member.Category = CompilerProvidedFallbackMember
	case member.Kind == CompilerKnownProperty:
		member.Category = AuthoritativeCompilerSemanticProperty
	default:
		member.Category = CompilerKnownOperation
	}
	return member
}

type CompilerKnownFunction struct {
	ID         string
	Name       string
	Parameters []FunctionParameter
	Result     Type
	Internal   bool
	OwnerFile  string
}

// CompilerKnownValue describes a compiler-owned value expression whose
// semantics cannot be supplied by an ordinary source declaration.
type CompilerKnownValue struct {
	ID                 string
	Name               string
	Result             Type
	Internal           bool
	Effects            []EffectKind
	RequiredCapability string
}

// CompilerKnownValues is the canonical catalog for compiler-owned value
// intrinsics. Values in this catalog are not installed as ordinary symbols;
// Sema applies their authority and visibility rules at each use site.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Private core UTC wall-clock intrinsic"
//   - rules/types/temporal.md — §3 "UTC wall-clock access"
func CompilerKnownValues() []CompilerKnownValue {
	return []CompilerKnownValue{
		{
			ID:                 "CKV-TEMPORAL-NOW",
			Name:               "_now",
			Result:             builtinType("datetime"),
			Internal:           true,
			Effects:            []EffectKind{EffectMayUseNondeterministicInput},
			RequiredCapability: "UTCWallClock",
		},
	}
}

// compilerKnownValue resolves the stable registry entry for a compiler-owned
// value spelling without exposing it through ordinary symbols.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Private core UTC wall-clock intrinsic"
func compilerKnownValue(name string) (CompilerKnownValue, bool) {
	for _, value := range CompilerKnownValues() {
		if value.Name == name {
			return value, true
		}
	}
	return CompilerKnownValue{}, false
}

// isCompilerKnownValueName reserves compiler-owned value identities against
// conflicting source declarations.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Private core UTC wall-clock intrinsic"
func isCompilerKnownValueName(name string) bool {
	_, ok := compilerKnownValue(name)
	return ok
}

// CompilerKnownFunctions is the canonical catalog used to reserve and expose
// compiler-owned global functions. Their detailed contextual validation stays
// in Sema, while LSP observes the same registered Function values.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Global `len`", "Contextual `fill`", and "Internal core string-slice helper"
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 12 and 22.3 remove global SizeOf(TypeName)
func CompilerKnownFunctions() []CompilerKnownFunction {
	types := sharedBuiltinTypes()
	return []CompilerKnownFunction{
		// MD-074/MD-088 (2026-10-17): len(value) is the same nonnegative
		// logical count as value.Len and has type uint (core-library.md § 1.4).
		{ID: "CKF-LEN", Name: "len", Result: types["uint"]},
		{ID: "CKF-FILL", Name: "fill", Result: Type{Kind: InvalidType}},
		{
			ID:        "CKF-STRING-SLICE-UNCHECKED",
			Name:      "__StringSliceUnchecked",
			OwnerFile: "sec/core/string.sec",
			Parameters: []FunctionParameter{
				{Name: "value", Type: types["string"]},
				{Name: "start", Type: types["uint"]},
				{Name: "end", Type: types["uint"]},
			},
			Result:   types["string"],
			Internal: true,
		},
		{
			// MD-091 (2026-10-18): the narrow string-materialization capability.
			// It validates strict UTF-8 itself, so it carries no unsafe
			// obligation; it is not a public API and only loader-proven core
			// knows it (owner decision 2026-10-18: never stdlib).
			ID:   "CKF-STRING-FROM-UTF8",
			Name: "_stringFromUtf8",
			Parameters: []FunctionParameter{
				{Name: "value", Type: compilerKnownSharedReference(NewDynamicArrayType(types["byte"]))},
			},
			Result:   compilerKnownResult(types["string"], types["StringError"]),
			Internal: true,
		},
		{
			// The body of string.Concat: one allocation for all parts.
			ID:   "CKF-STRING-CONCAT",
			Name: "_stringConcat",
			Parameters: []FunctionParameter{
				{Name: "parts", Type: compilerKnownSharedReference(NewDynamicArrayType(types["string"]))},
			},
			Result:   compilerKnownResult(types["string"], types["StringError"]),
			Internal: true,
		},
	}
}

func compilerKnownFunction(name string) (CompilerKnownFunction, bool) {
	for _, function := range CompilerKnownFunctions() {
		if function.Name == name {
			return function, true
		}
	}
	return CompilerKnownFunction{}, false
}

// CompilerKnownMembersForType supplies receiver-resolved registry members and
// compiler-owned interface requirements to semantic lookup and tooling.
// Rules: rules/compiler/compiler_known_members.md — Registry, Built-in type member lookup;
// rules/declarations/interfaces.md — §9.1.
func CompilerKnownMembersForType(typ Type, static bool) []CompilerKnownMember {
	members := compilerKnownValueMembers(typ)
	if !static {
		for _, method := range dereferenceType(typ).InterfaceMethods {
			if member, ok := compilerKnownInterfaceMember(method); ok {
				members = append(members, member)
			}
		}
	}
	if static {
		members = compilerKnownStaticMembers(typ)
	}
	for index := range members {
		members[index].Selectable = !static && IsSelectableMember(typ, members[index].Name)
		members[index].AllocationBehavior = collectionGrowthContract(typ, members[index])
		members[index] = withSyntheticMetadata(classifyCompilerKnownMember(members[index]))
		members[index].DeclarationSource = compilerKnownDeclarationSource(typ, members[index])
		members[index] = instantiateCompilerKnownPresentation(members[index], typ)
	}
	return members
}

// compilerKnownValueMembers builds the canonical registry view for value
// receivers, including operation-contract facts consumed by semantic analyses.
// Structural mutation is attached to the registry entry so downstream passes
// do not recreate member semantics from spellings.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Registry"
//   - rules/compiler/compiler_known_members.md — "Stable member identity"
//   - rules/analysis/parameter_usage_analysis.md — "Structural collection operations"
func compilerKnownValueMembers(typ Type) []CompilerKnownMember {
	if dereferenceType(typ).Kind == StringViewType {
		return stringViewMembers()
	}
	members := []CompilerKnownMember{}
	uintType := builtinType("uint")
	boolType := builtinType("bool")

	members = append(members, compilerKnownShapedFactMembers(typ, false)...)
	members = append(members, channelMemberContracts(typ)...)
	members = append(members, threadStorageMembers(typ)...)
	members = append(members, threadAttachmentMembers(typ, false)...)
	members = append(members, cancellationContextMembers(typ, false)...)

	if compilerKnownPointerReceiver(typ) {
		members = append(members, CompilerKnownMember{ID: "CKM-PTR-VALUE", Name: "Ptr", LegacyNames: []string{"ptr"}, Kind: CompilerKnownProperty, Result: compilerKnownRawPointerResult(typ), Unsafe: true})
	}
	// core-library.md §§ 10.1, 10.4 declare the value property
	// `Scale: int32` with a fallible exact setter on decimal and decimal128
	// (MD-066/MD-068); the core spelling scale is a legacy name, as for
	// Ptr/ptr and Len/len. Each type has one identity.
	if typ.Kind == DecimalType {
		id := "CKM-DECIMAL-SCALE"
		if typ.Name == "decimal128" || typ.Underlying == "decimal128" {
			id = "CKM-DECIMAL128-SCALE"
		}
		members = append(members, CompilerKnownMember{ID: id, Name: "Scale", LegacyNames: []string{"scale"}, Kind: CompilerKnownProperty, Result: builtinType("int32")})
		// core-library.md § 10.2 / MD-068 § 9(2): read-only predicates of the
		// mathematical value, independent of the representation scale.
		prefix := "CKM-DECIMAL-"
		if id == "CKM-DECIMAL128-SCALE" {
			prefix = "CKM-DECIMAL128-"
		}
		members = append(members,
			CompilerKnownMember{ID: prefix + "ISINTEGER", Name: "IsInteger", Kind: CompilerKnownProperty, Result: boolType},
			CompilerKnownMember{ID: prefix + "ISZERO", Name: "IsZero", Kind: CompilerKnownProperty, Result: boolType},
			CompilerKnownMember{ID: prefix + "ISPOSITIVE", Name: "IsPositive", Kind: CompilerKnownProperty, Result: boolType},
			CompilerKnownMember{ID: prefix + "ISNEGATIVE", Name: "IsNegative", Kind: CompilerKnownProperty, Result: boolType},
			CompilerKnownMember{ID: prefix + "SIGN", Name: "Sign", Kind: CompilerKnownProperty, Result: builtinType("int")})
	}
	// cancellation.md §§ 8(2), 9(2): the live, immutable cancellation
	// observation of the current task or thread view.
	if context := dereferenceType(typ); context.Kind == StructType && (context.Name == "TaskContext" || context.Name == "ThreadContext") && context.Module == "" {
		members = append(members, CompilerKnownMember{ID: "CKM-" + strings.ToUpper(context.Name) + "-CANCELREQUESTED", Name: "CancelRequested", Kind: CompilerKnownProperty, Result: boolType})
	}
	// core-library.md § 27.5 (MD-062): the complete public UnitDimension
	// surface besides == and !=; no setters, Get methods or legacy spellings.
	if dereferenceType(typ).Kind == UnitDimensionType {
		members = append(members,
			CompilerKnownMember{ID: "CKM-UNITDIMENSION-AXISCOUNT", Name: "AxisCount", Kind: CompilerKnownProperty, Result: uintType},
			CompilerKnownMember{ID: "CKM-UNITDIMENSION-ISDIMENSIONLESS", Name: "IsDimensionless", Kind: CompilerKnownProperty, Result: boolType})
	}
	if compilerKnownValueSizeReceiver(typ) {
		members = append(members, CompilerKnownMember{ID: "CKM-SIZEOF-VALUE", Name: "SizeOf", Kind: CompilerKnownProperty, Result: uintType})
	}
	if dereferenceType(typ).Kind == VariadicPackType {
		// rules/declarations/functions.md section 30 exposes Len on a native
		// pack without implying array/slice methods, contiguity, or a pointer.
		members = append(members, CompilerKnownMember{ID: "CKM-LEN-VARIADIC-PACK", Name: "Len", LegacyNames: []string{"len"}, Kind: CompilerKnownProperty, Result: uintType})
	} else if compilerKnownSequenceType(typ) {
		members = append(members, CompilerKnownMember{ID: compilerKnownLenID(typ), Name: "Len", LegacyNames: []string{"len"}, Kind: CompilerKnownProperty, Result: uintType})
		// MD-058: string.Len counts Unicode scalars and the value-form SizeOf
		// counts encoded UTF-8 payload bytes; ByteLen/RuneLen aliases are not
		// public members (collections.md § 3.4, compiler_known_members.md).
		if dereferenceType(typ).Kind != StringType {
			members = append(members, CompilerKnownMember{ID: compilerKnownIsEmptyID(typ), Name: "IsEmpty", Kind: CompilerKnownProperty, Result: boolType})
		}
	}
	if compilerKnownToStringReceiver(typ) {
		members = append(members, CompilerKnownMember{ID: compilerKnownToStringID(typ), Name: "ToString", Kind: CompilerKnownMethod, Result: toStringResultType()})
	}
	sequence := dereferenceType(typ)
	if sequence.Kind == ResultType && len(sequence.TypeArgs) == 2 {
		okRef := compilerKnownSharedReference(sequence.TypeArgs[0])
		errRef := compilerKnownSharedReference(sequence.TypeArgs[1])
		members = append(members,
			CompilerKnownMember{
				ID:            "CKM-RESULT-OK",
				Name:          "Ok",
				Kind:          CompilerKnownMethod,
				Result:        compilerKnownOption(sequence.TypeArgs[0]),
				Signature:     "fn Ok() Option[T]",
				Documentation: "Consumes an owned Result and returns its success payload as an Option.",
			},
			CompilerKnownMember{
				ID:            "CKM-RESULT-ERR",
				Name:          "Err",
				Kind:          CompilerKnownMethod,
				Result:        compilerKnownOption(sequence.TypeArgs[1]),
				Signature:     "fn Err() Option[E]",
				Documentation: "Consumes an owned Result and returns its error payload as an Option.",
			},
			CompilerKnownMember{
				ID:            "CKM-RESULT-OK-REF",
				Name:          "OkRef",
				Kind:          CompilerKnownProperty,
				Result:        compilerKnownOption(okRef),
				Signature:     "property OkRef: Option[ref T]",
				Documentation: "Borrows the success payload without consuming the Result.",
			},
			CompilerKnownMember{
				ID:            "CKM-RESULT-ERR-REF",
				Name:          "ErrRef",
				Kind:          CompilerKnownProperty,
				Result:        compilerKnownOption(errRef),
				Signature:     "property ErrRef: Option[ref E]",
				Documentation: "Borrows the error payload without consuming the Result.",
			},
		)
	}
	members = append(members, compilerKnownFloatMembers(sequence)...)
	members = append(members, compilerKnownDecimalMembers(sequence)...)
	members = append(members, compilerKnownThreadLocalMembers(sequence)...)
	members = append(members, compilerKnownAtomicMembers(sequence)...)
	members = append(members, compilerKnownMutexMembers(sequence)...)
	members = append(members, compilerKnownTicketMembers(sequence)...)
	if sequence.Kind == ArrayType && arrayShapeOf(sequence) == ArrayShapeDynamic && sequence.Element != nil {
		members = append(members,
			CompilerKnownMember{ID: "CKM-DYNAMIC-ARRAY-APPEND", Name: "Append", Kind: CompilerKnownMethod, Result: compilerKnownResult(builtinType("void"), builtinType("CollectionError")), StructuralMutation: true},
			CompilerKnownMember{ID: "CKM-DYNAMIC-ARRAY-CLEAR", Name: "Clear", Kind: CompilerKnownMethod, Result: builtinType("void"), StructuralMutation: true},
		)
	}
	if compilerKnownMutableSlice(typ) {
		members = append(members,
			CompilerKnownMember{ID: "CKM-MUTABLE-SLICE-REVERSE", Name: "Reverse", Kind: CompilerKnownMethod, Result: builtinType("void"), ElementMutation: true},
			CompilerKnownMember{ID: "CKM-MUTABLE-SLICE-FILL", Name: "Fill", Kind: CompilerKnownMethod, Result: builtinType("void"), ElementMutation: true},
		)
	}
	// rules/collections/collections.md §§ 13.12, 14.8, 15.5 (MD-058): every
	// list, map and set observes Capacity in elements or entries; only the
	// dynamic forms, without a type-level bound, reserve capacity.
	if (sequence.Name == "list" || sequence.Name == "set") && len(sequence.TypeArgs) == 1 || sequence.Name == "map" && len(sequence.TypeArgs) == 2 {
		family := strings.ToUpper(sequence.Name)
		members = append(members, CompilerKnownMember{ID: "CKM-" + family + "-CAPACITY", Name: "Capacity", Kind: CompilerKnownProperty, Result: uintType})
		if dynamicCollection(sequence) {
			members = append(members, CompilerKnownMember{ID: "CKM-" + family + "-RESERVE", Name: "Reserve", Kind: CompilerKnownMethod, Result: compilerKnownResult(builtinType("void"), builtinType("CollectionError")), StructuralMutation: true})
		}
	}
	if sequence.Name == "list" && len(sequence.TypeArgs) == 1 {
		members = append(members,
			CompilerKnownMember{ID: "CKM-LIST-APPEND", Name: "Append", Kind: CompilerKnownMethod, Result: compilerKnownResult(builtinType("void"), builtinType("CollectionError")), StructuralMutation: true},
			CompilerKnownMember{ID: "CKM-LIST-CLEAR", Name: "Clear", Kind: CompilerKnownMethod, Result: builtinType("void"), StructuralMutation: true},
			CompilerKnownMember{ID: "CKM-LIST-REVERSE", Name: "Reverse", Kind: CompilerKnownMethod, Result: builtinType("void"), ElementMutation: true},
			CompilerKnownMember{ID: "CKM-LIST-SORT", Name: "Sort", Kind: CompilerKnownMethod, Result: builtinType("void"), ElementMutation: true},
			CompilerKnownMember{ID: "CKM-LIST-SORTBY", Name: "SortBy", Kind: CompilerKnownMethod, Result: builtinType("void"), ElementMutation: true},
		)
	}
	if sequence.Name == "map" && len(sequence.TypeArgs) == 2 {
		members = append(members,
			CompilerKnownMember{ID: "CKM-MAP-CLEAR", Name: "Clear", Kind: CompilerKnownMethod, Result: builtinType("void"), StructuralMutation: true},
		)
	}
	if sequence.Name == "set" && len(sequence.TypeArgs) == 1 {
		members = append(members,
			CompilerKnownMember{ID: "CKM-SET-CLEAR", Name: "Clear", Kind: CompilerKnownMethod, Result: builtinType("void"), StructuralMutation: true},
			CompilerKnownMember{ID: "CKM-SET-UNION", Name: "Union", Kind: CompilerKnownMethod, Result: compilerKnownResult(sequence, builtinType("CollectionError"))},
			CompilerKnownMember{ID: "CKM-SET-INTERSECTION", Name: "Intersection", Kind: CompilerKnownMethod, Result: compilerKnownResult(sequence, builtinType("CollectionError"))},
			CompilerKnownMember{ID: "CKM-SET-DIFFERENCE", Name: "Difference", Kind: CompilerKnownMethod, Result: compilerKnownResult(sequence, builtinType("CollectionError"))},
			CompilerKnownMember{ID: "CKM-SET-SYMMETRIC-DIFFERENCE", Name: "SymmetricDifference", Kind: CompilerKnownMethod, Result: compilerKnownResult(sequence, builtinType("CollectionError"))},
		)
	}
	if typ.Kind == StringType {
		members = append(members,
			// MD-072 (2026-10-17): byte, char and rune materialization returns
			// an independent owning array and reports storage failure as
			// CollectionError (core-library.md § 5.3). ToCharArray is
			// byte-preserving: one char per UTF-8 byte (MD-073, 2026-10-31).
			CompilerKnownMember{ID: "CKM-STRING-TOBYTEARRAY", Name: "ToByteArray", Kind: CompilerKnownMethod, Result: compilerKnownResult(compilerKnownDynamicArray(builtinType("byte")), builtinType("CollectionError"))},
			CompilerKnownMember{ID: "CKM-STRING-TOCHARARRAY", Name: "ToCharArray", Kind: CompilerKnownMethod, Result: compilerKnownResult(compilerKnownDynamicArray(builtinType("char")), builtinType("CollectionError"))},
			CompilerKnownMember{ID: "CKM-STRING-TORUNEARRAY", Name: "ToRuneArray", Kind: CompilerKnownMethod, Result: compilerKnownResult(compilerKnownDynamicArray(builtinType("rune")), builtinType("CollectionError"))},
		)
	}
	// Borrowed pointer values expose the same pointee-specialized operations.
	// Rules: rules/foundations/grammar.md — "Member access";
	// rules/memory/raw_pointers.md — §35(6), shared Sema/tooling registry.
	if sequence.Kind == RawPtrType {
		members = append(members, compilerKnownRawPointerMembers(sequence)...)
	}
	if sequence.Name == "Arena" {
		members = append(members,
			CompilerKnownMember{ID: "CKM-ARENA-NEW", Name: "New", Kind: CompilerKnownMethod},
			CompilerKnownMember{ID: "CKM-ARENA-ALLOC", Name: "Alloc", Kind: CompilerKnownMethod},
			CompilerKnownMember{ID: "CKM-ARENA-RESET", Name: "Reset", Kind: CompilerKnownMethod, Result: builtinType("void")},
			CompilerKnownMember{ID: "CKM-ARENA-RELEASE", Name: "Release", Kind: CompilerKnownMethod, Result: builtinType("void")},
			// The Owner integration members; inferArenaCall owns their typing.
			// Rules: rules/memory/arena.md — § 133; rules/memory/owner.md — §§ 5–6, 9.2.
			CompilerKnownMember{ID: "CKM-ARENA-NEWOWNER", Name: "NewOwner", Kind: CompilerKnownMethod},
			CompilerKnownMember{ID: "CKM-ARENA-PREPAREOWNER", Name: "PrepareOwner", Kind: CompilerKnownMethod},
			CompilerKnownMember{ID: "CKM-ARENA-ABANDONPREPARED", Name: "AbandonPrepared", Kind: CompilerKnownMethod, Result: builtinType("void")},
			// MD-153: get-only, allocation-free, nonblocking and panic-free;
			// a true observation proves one nonexhausting Reset of the same
			// domain and epoch state (arena_reset_headroom.go).
			// Rules: rules/memory/arena.md — § 132(1)-(5).
			CompilerKnownMember{ID: arenaHasResetHeadroomID, Name: "HasResetHeadroom", Kind: CompilerKnownProperty, Result: builtinType("bool"),
				Signature: "property HasResetHeadroom: bool", AllocationBehavior: AllocationFree,
				Documentation: "True when the current validity epoch can advance once more without exhaustion (always true when epoch metadata is eliminated). A true observation proves the next Reset of this Arena at the same epoch cannot panic with panic.arena-epoch-exhaustion. Exposes no epoch value or width and does not authorize Reset."},
		)
	}
	members = append(members, compilerKnownCollectionOutcomeMembers(sequence)...)
	members = append(members, compilerKnownCancellationMembers(sequence)...)
	members = append(members, compilerKnownThreadMembers(sequence)...)
	members = append(members, processObserverMembers(sequence)...)
	return members
}

// compilerKnownThreadLocalMembers exposes the canonical v2 access surface.
// Runtime initialization, thread-bound provenance, and conflicting-borrow
// enforcement remain separate semantic/lowering responsibilities; this catalog
// owns the exact source-visible member identities and their concrete result
// types for Sema and LSP.
//
// Rules:
//   - rules/concurrency/thread_local.md — §4 "Exact ThreadLocal[T] declaration"
//   - rules/concurrency/thread_local.md — §§15–17 "Borrow, BorrowMut, and Replace"
//   - rules/concurrency/thread_local.md — §64 "Completion and navigation"
func compilerKnownThreadLocalMembers(typ Type) []CompilerKnownMember {
	if typ.Name != "ThreadLocal" || len(typ.TypeArgs) != 1 {
		return nil
	}
	payload := typ.TypeArgs[0]
	payloadName := typeDisplayName(payload)
	return []CompilerKnownMember{
		{
			ID:            "CKM-THREADLOCAL-BORROW",
			Name:          "Borrow",
			Kind:          CompilerKnownMethod,
			Result:        compilerKnownSharedReference(payload),
			Signature:     "fn Borrow() ref " + payloadName,
			Documentation: "Borrows the current physical thread's lazily initialized value.",
		},
		{
			ID:            "CKM-THREADLOCAL-BORROW-MUT",
			Name:          "BorrowMut",
			Kind:          CompilerKnownMethod,
			Result:        compilerKnownMutableReference(payload),
			Signature:     "fn BorrowMut() ref mut " + payloadName,
			Documentation: "Mutably borrows the current physical thread's lazily initialized value.",
		},
		{
			ID:            "CKM-THREADLOCAL-REPLACE",
			Name:          "Replace",
			Kind:          CompilerKnownMethod,
			Result:        payload,
			Signature:     "fn Replace(value: " + payloadName + ") " + payloadName,
			Documentation: "Replaces the current physical thread's value and returns the previous value.",
		},
	}
}

// compilerKnownCancellationMembers exposes the symmetric cooperative
// cancellation request on owning task and thread handles. Requesting
// cancellation neither consumes the handle nor resolves its lifecycle duty.
//
// Rules:
//   - rules/concurrency/cancellation.md — § 5 "Symmetric task/thread cancellation surface"
//   - rules/concurrency/cancellation.md — § 6(2)–(5) "Relevant Task[T] cancellation surface"
//   - rules/concurrency/cancellation.md — § 7(2)–(4) "Relevant Thread[T] cancellation surface"
func compilerKnownCancellationMembers(typ Type) []CompilerKnownMember {
	if (typ.Name != "Task" && typ.Name != "Thread") || len(typ.TypeArgs) != 1 {
		return nil
	}
	identity := strings.ToUpper(typ.Name)
	return []CompilerKnownMember{{
		ID:            "CKM-" + identity + "-REQUEST-CANCEL",
		Name:          "RequestCancel",
		Kind:          CompilerKnownMethod,
		Result:        builtinType("void"),
		Signature:     "fn RequestCancel() void",
		Documentation: "Requests cooperative cancellation without consuming the owning handle. The request is idempotent and has no effect after terminal completion.",
	}}
}

// compilerKnownThreadMembers exposes the exact CamelCase thread-v2 surface
// that needs no further analysis: identity, logical name, and status on the
// owning Thread[T] and on the copyable ThreadObserver[T], plus observer
// creation and deferred start on the owner. Value, Panic, and Termination wait
// for terminal-availability analysis and Platform for target-resolved
// ThreadPlatform declarations, so they are deliberately absent rather than
// unchecked. Join and detach remain language operations.
//
// Rules:
//   - rules/concurrency/threads.md — § 26 "Exact public Thread[T] surface", §§ 27–29, § 40 "ThreadObserver[T]", § 41 "Creating an observer"
func compilerKnownThreadMembers(typ Type) []CompilerKnownMember {
	if (typ.Name != "Thread" && typ.Name != "ThreadObserver") || len(typ.TypeArgs) != 1 {
		return nil
	}
	identity := strings.ToUpper(typ.Name)
	members := []CompilerKnownMember{
		{
			ID: "CKM-" + identity + "-ID", Name: "ID", Kind: CompilerKnownProperty, Result: builtinType("ThreadID"),
			Signature:     "property ID: ThreadID",
			Documentation: "Sec thread identity; preserved across moves and join, and never reused for a later thread.",
		},
		{
			ID: "CKM-" + identity + "-NAME", Name: "Name", Kind: CompilerKnownProperty, Result: builtinType("string"),
			Signature:     "property Name: string",
			Documentation: "Immutable logical thread name used for observation and diagnostics.",
		},
		{
			ID: "CKM-" + identity + "-STATUS", Name: "Status", Kind: CompilerKnownProperty, Result: builtinType("ThreadStatus"),
			Signature:     "property Status: ThreadStatus",
			Documentation: "Current lifecycle status: Created, Running, Completed, Cancelled, Panicked, or Terminated.",
		},
	}
	if typ.Name == "Thread" {
		observer := builtinType("ThreadObserver")
		observer.TypeArgs = []Type{typ.TypeArgs[0]}
		members = append(members,
			CompilerKnownMember{
				ID: "CKM-THREAD-OBSERVE", Name: "Observe", Kind: CompilerKnownMethod, Result: observer,
				Signature:     "fn Observe() " + typeDisplayName(observer),
				Documentation: "Creates a copyable, non-owning, metadata-only observer; infallible and does not affect lifecycle ownership.",
			},
			CompilerKnownMember{
				ID: "CKM-THREAD-START", Name: "Start", Kind: CompilerKnownMethod,
				Result:        compilerKnownResult(builtinType("void"), builtinType("ThreadStartError")),
				Signature:     "fn Start() Result[void, ThreadStartError]",
				Documentation: "Starts a thread created with Deferred start; a thread that is not in Created state fails with ThreadStartError.InvalidState.",
			},
		)
	}
	return members
}

// compilerKnownStaticMembers exposes type-qualified associated operations and
// semantic properties to the common resolver and tooling catalog.
// Rules: rules/compiler/compiler_known_members.md — Built-in type member lookup;
// rules/concurrency/scheduling.md — §§7(1),11(1),55–56.
func compilerKnownStaticMembers(typ Type) []CompilerKnownMember {
	members := compilerKnownShapedFactMembers(typ, true)
	members = append(members, executionContextStaticMembers(typ)...)
	members = append(members, threadAttachmentMembers(typ, true)...)
	members = append(members, cancellationContextMembers(typ, true)...)
	if compilerKnownSizedType(typ) {
		members = append(members, CompilerKnownMember{ID: "CKM-SIZEOF-TYPE", Name: "SizeOf", Kind: CompilerKnownProperty, Result: builtinType("uint")})
	}
	if isIntegerType(typ) {
		members = append(members,
			CompilerKnownMember{ID: "CKM-NUMERIC-MIN", Name: "Min", Kind: CompilerKnownProperty, Result: typ},
			CompilerKnownMember{ID: "CKM-NUMERIC-MAX", Name: "Max", Kind: CompilerKnownProperty, Result: typ},
			CompilerKnownMember{ID: "CKM-NUMERIC-BITS", Name: "Bits", Kind: CompilerKnownProperty, Result: builtinType("uint")},
		)
	}
	if typ.Kind == FloatType {
		for _, name := range []string{"Min", "Max", "Epsilon", "Infinity", "NegativeInfinity", "NaN"} {
			members = append(members, CompilerKnownMember{ID: "CKM-FLOAT-" + strings.ToUpper(name), Name: name, Kind: CompilerKnownProperty, Result: typ})
		}
	}
	// MD-150 § 8: every numeric type names its declared unit, or None.
	// Rules: rules/library/core-library.md — § 9.4(7).
	if isIntegerType(typ) || typ.Kind == FloatType || typ.Kind == DecimalType {
		members = append(members, CompilerKnownMember{ID: "CKM-NUMERIC-UNIT", Name: "Unit", Kind: CompilerKnownProperty, Result: compilerKnownOption(builtinType("string")),
			Signature: "type property Unit: Option[string]", Documentation: "The declared unit's identity text as Some, or None for a unitless numeric type; a compile-time constant of the resolved type, distinct from unit metadata Symbol."})
	}
	if typ.Kind == StringType {
		// MD-109 restores strict byte decoding as a public static core API.
		// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
		// — §§1.2–1.7,2.1–2.6; both inputs are borrowed and results fallible.
		members = append(members,
			CompilerKnownMember{ID: "CKM-STRING-FROMBYTEARRAY", Name: "FromByteArray", Kind: CompilerKnownAssociatedFunction, Result: toStringResultType()},
			CompilerKnownMember{ID: "CKM-STRING-FROMRUNEARRAY", Name: "FromRuneArray", Kind: CompilerKnownAssociatedFunction, Result: toStringResultType()},
			// Owner decision 2026-12-28: the only form of string.Concat.
			// Rules: rules/library/core-library.md — § 5.2A.
			CompilerKnownMember{ID: "CKM-STRING-CONCAT", Name: "Concat", Kind: CompilerKnownAssociatedFunction, Result: toStringResultType()},
		)
	}
	if dynamicCollection(typ) && ((typ.Name == "list" || typ.Name == "set") && len(typ.TypeArgs) == 1 || typ.Name == "map" && len(typ.TypeArgs) == 2) {
		members = append(members, CompilerKnownMember{ID: "CKM-" + strings.ToUpper(typ.Name) + "-WITHCAPACITY", Name: "WithCapacity", Kind: CompilerKnownAssociatedFunction, Result: compilerKnownResult(typ, builtinType("CollectionError"))})
	}
	if typ.Name == "BuildInfo" && typ.Module == "core" {
		// MD-143: the build metadata snapshot of the selected plan.
		members = append(members, CompilerKnownMember{ID: "CKM-BUILDINFO-CURRENT", Name: "Current", Kind: CompilerKnownAssociatedFunction, Result: typ})
	}
	if typ.Name == "Arena" {
		members = append(members,
			CompilerKnownMember{ID: "CKM-ARENA-FROMBUFFER", Name: "FromBuffer", Kind: CompilerKnownAssociatedFunction, Result: typ},
			CompilerKnownMember{ID: "CKM-ARENA-WITHCAPACITY", Name: "WithCapacity", Kind: CompilerKnownAssociatedFunction},
			CompilerKnownMember{ID: "CKM-ARENA-GROWABLE", Name: "Growable", Kind: CompilerKnownAssociatedFunction},
		)
	}
	return members
}

// compilerKnownShapedFactMembers exposes the read-only Rank, Shape, and Len
// facts that are completely determined by a shaped receiver's static type.
// Keeping these entries in the canonical registry makes Sema and LSP consume
// one identity.
//
// Runtime-shaped tensor and tensor_view Shape/Len are deliberately absent
// until their runtime shape semantics exist; their Rank remains type-known.
//
// Rules:
//   - rules/collections/shaped-types.md — § 3.1–3.5 "Shaped type families"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
//   - rules/collections/shaped-types.md — § 5.1 "Type-level access"
//   - rules/collections/shaped-types.md — §§ 6–6.1 "Strides"
//   - rules/collections/shaped-types.md — § 8 "Contiguity"
//   - rules/corrections/applied/compiler_known_members-shaped-correction-20260813.md — "Required read-only shaped properties" and "Type-level properties"
func compilerKnownShapedFactMembers(typ Type, static bool) []CompilerKnownMember {
	typ = dereferenceType(typ)
	rank, length, shaped := compilerKnownShapedTypeFacts(typ)
	if !shaped {
		return nil
	}

	uintType := builtinType("uint")
	members := []CompilerKnownMember{{
		ID:            "CKM-SHAPED-RANK",
		Name:          "Rank",
		Kind:          CompilerKnownProperty,
		Result:        uintType,
		Signature:     "property Rank: uint",
		Documentation: "Compile-time-known shaped rank: " + rank + ".",
	}}
	if length != "" {
		shapeType := builtinType("Shape")
		shapeType.ConstArgs = []int64{int64(len(typ.ConstArgs))}
		members = append(members, CompilerKnownMember{
			ID:            "CKM-SHAPED-SHAPE",
			Name:          "Shape",
			Kind:          CompilerKnownProperty,
			Result:        shapeType,
			Signature:     "property Shape: " + typeDisplayName(shapeType),
			Documentation: "Compile-time-known shaped extents: " + shapedStaticShape(typ) + ".",
		})
		if !static {
			stridesType := builtinType("Strides")
			stridesType.ConstArgs = []int64{int64(len(typ.ConstArgs))}
			members = append(members, CompilerKnownMember{
				ID:            "CKM-SHAPED-STRIDES",
				Name:          "Strides",
				Kind:          CompilerKnownProperty,
				Result:        stridesType,
				Signature:     "property Strides: " + typeDisplayName(stridesType),
				Documentation: "Compile-time-known canonical dense row-major element strides: " + shapedStaticDenseStrides(typ) + ".",
			})
			members = append(members, CompilerKnownMember{
				ID:            "CKM-SHAPED-IS-CONTIGUOUS",
				Name:          "IsContiguous",
				Kind:          CompilerKnownProperty,
				Result:        builtinType("bool"),
				Signature:     "property IsContiguous: bool",
				Documentation: "Compile-time-known true for a canonical dense owning shaped value.",
			})
		}
		members = append(members, CompilerKnownMember{
			ID:            "CKM-SHAPED-LEN",
			Name:          "Len",
			Kind:          CompilerKnownProperty,
			Result:        uintType,
			Signature:     "property Len: uint",
			Documentation: "Compile-time-known total logical scalar element count: " + length + ".",
		})
	}
	return members
}

// shapedStaticDenseStrides derives canonical row-major element strides using
// arbitrary precision so tooling never observes host-integer overflow.
//
// Rules:
//   - rules/collections/shaped-types.md — § 6 "Strides"
//   - rules/collections/shaped-types.md — § 6.1 "Canonical dense row-major strides"
func shapedStaticDenseStrides(typ Type) string {
	strides := make([]string, len(typ.ConstArgs))
	stride := big.NewInt(1)
	for index := len(typ.ConstArgs) - 1; index >= 0; index-- {
		strides[index] = stride.String()
		stride.Mul(stride, big.NewInt(typ.ConstArgs[index]))
	}
	return "[" + strings.Join(strides, ", ") + "]"
}

// shapedStaticShape renders the exact ordered extents encoded by a statically
// shaped owning type for compiler-owned tooling facts.
//
// Rules:
//   - rules/collections/shaped-types.md — § 3.1–3.3 "Shaped type families"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
func shapedStaticShape(typ Type) string {
	extents := make([]string, 0, len(typ.ConstArgs))
	for _, extent := range typ.ConstArgs {
		extents = append(extents, strconv.FormatInt(extent, 10))
	}
	return "[" + strings.Join(extents, ", ") + "]"
}

// compilerKnownShapedTypeFacts derives only facts fully encoded by the
// canonical shaped type arguments. The empty length marks a rank-only family,
// including runtime-shaped owners whose extents are not part of the type.
//
// Rules:
//   - rules/collections/shaped-types.md — § 3.1–3.5 "Shaped type families"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
func compilerKnownShapedTypeFacts(typ Type) (rank string, length string, ok bool) {
	if rank, runtime := runtimeShapedTensorRank(typ); runtime {
		return strconv.FormatInt(rank, 10), "", true
	}
	if len(typ.TypeArgs) != 1 {
		return "", "", false
	}
	switch typ.Name {
	case "vector":
		if len(typ.ConstArgs) != 1 {
			return "", "", false
		}
		return "1", shapedStaticElementCount(typ), true
	case "matrix":
		if len(typ.ConstArgs) != 2 {
			return "", "", false
		}
		return "2", shapedStaticElementCount(typ), true
	case "tensor":
		if len(typ.ConstArgs) == 0 {
			return "", "", false
		}
		return strconv.FormatInt(int64(len(typ.ConstArgs)), 10), shapedStaticElementCount(typ), true
	case "tensor_view":
		if len(typ.ConstArgs) != 1 || typ.ConstArgs[0] < 0 {
			return "", "", false
		}
		return strconv.FormatInt(typ.ConstArgs[0], 10), "", true
	default:
		return "", "", false
	}
}

// shapedStaticElementCount returns the exact Len encoded by a statically
// shaped owning type, retaining arbitrary precision for registry callers.
//
// Rules:
//   - rules/collections/shaped-types.md — § 3.1–3.3 "Shaped type families"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
func shapedStaticElementCount(typ Type) string {
	if typ.StaticElementCount != nil {
		return typ.StaticElementCount.String()
	}
	product := big.NewInt(1)
	for _, extent := range typ.ConstArgs {
		product.Mul(product, big.NewInt(extent))
	}
	return product.String()
}

func compilerKnownMember(typ Type, name string, static bool) (CompilerKnownMember, bool) {
	for _, member := range CompilerKnownMembersForType(typ, static) {
		if member.Name == name {
			return member, true
		}
		for _, legacy := range member.LegacyNames {
			if legacy == name {
				return member, true
			}
		}
	}
	return CompilerKnownMember{}, false
}

func compilerKnownSequenceType(typ Type) bool {
	sequence := dereferenceType(typ)
	if sequence.Kind == StringType || sequence.Kind == ArrayType || sequence.Kind == SliceType {
		return true
	}
	return compilerKnownCollectionName(sequence.Name)
}

// compilerKnownToStringReceiver exposes the universal fallback on every
// concrete value receiver. Generic and interface declarations still need a
// contract that guarantees ToString; the fallback is selected only after a
// concrete runtime value type is known.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "ToString()"
//   - rules/compiler/compiler_known_members.md — "User-defined ToString()"
//   - rules/compiler/compiler_known_members.md — "Generic lookup"
func compilerKnownToStringReceiver(typ Type) bool {
	value := dereferenceType(typ)
	switch value.Kind {
	// A generic parameter and a pack element always hold an ordinary value, so
	// the fallback exists for every concrete argument (MD-122).
	case InvalidType, VoidType, NeverType, GenericTypePackType, VariadicPackType:
		return false
	default:
		return true
	}
}

// compilerKnownInterpolationFallbackReceiver is narrower than direct
// ToString lookup. Interpolation remains an explicitly governed formatting
// context and does not opt every universal type-oriented fallback into
// data-revealing formatting.
//
// Rules:
//   - rules/foundations/operators.md — "Interpolation and formatting"
//   - rules/compiler/compiler_known_members.md — "Generic lookup"
func compilerKnownInterpolationFallbackReceiver(typ Type) bool {
	value := dereferenceType(typ)
	if value.Kind == BoolType || value.Kind == StringType || value.Kind == CharType || value.Kind == RuneType || isNumericType(value) {
		return true
	}
	if value.Kind == ArrayType || value.Kind == SliceType {
		return value.Element != nil && (value.Element.Kind == CharType || value.Element.Kind == RuneType)
	}
	return compilerKnownCollectionName(value.Name)
}

func compilerKnownCollectionName(name string) bool {
	switch name {
	case "list", "map", "set":
		return true
	default:
		return false
	}
}

func compilerKnownPointerReceiver(typ Type) bool {
	sequence := dereferenceType(typ)
	return sequence.Name != "map" && sequence.Name != "set" && compilerKnownSizedType(typ)
}

func compilerKnownValueSizeReceiver(typ Type) bool {
	sequence := dereferenceType(typ)
	return sequence.Name != "map" && sequence.Name != "set" && compilerKnownSizedType(typ)
}

func compilerKnownMutableSlice(typ Type) bool {
	return typ.Kind == ReferenceType && typ.ReferenceMutable && typ.Element != nil && typ.Element.Kind == SliceType
}

func compilerKnownSizedType(typ Type) bool {
	// MD-117 packs and their pointwise reference modes describe a compile-time
	// type sequence, not a sized value. Rules: generics.md — §16A(1–5).
	if typ.Kind == ReferenceType && typ.Element != nil && typ.Element.Kind == GenericTypePackType {
		return false
	}
	if dereferenceType(typ).ForeignIncomplete {
		return false // rules/platform/ffi.md § 17
	}
	switch typ.Kind {
	case InvalidType, VoidType, NeverType, GenericType, GenericTypePackType, InterfaceType, VariadicPackType:
		return false
	default:
		return true
	}
}

func compilerKnownRawPointerResult(typ Type) Type {
	element := typ
	if typ.Kind == StringType {
		element = builtinType("byte")
	} else {
		sequence := dereferenceType(typ)
		if (sequence.Kind == ArrayType || sequence.Kind == SliceType) && sequence.Element != nil {
			element = *sequence.Element
		} else if sequence.Name == "list" && len(sequence.TypeArgs) == 1 {
			element = sequence.TypeArgs[0]
		}
	}
	return rawPointerType(element)
}

func compilerKnownRawPointerElement(typ Type) Type {
	if len(typ.TypeArgs) == 1 {
		return typ.TypeArgs[0]
	}
	return Type{Kind: InvalidType}
}

func compilerKnownDynamicArray(element Type) Type {
	return NewDynamicArrayType(element)
}

func compilerKnownLenID(typ Type) string {
	typ = dereferenceType(typ)
	if typ.Kind == StringType {
		return "CKM-LEN-STRING"
	}
	if typ.Kind == ArrayType {
		return "CKM-LEN-ARRAY"
	}
	if compilerKnownCollectionName(typ.Name) {
		return "CKM-LEN-" + strings.ToUpper(typ.Name)
	}
	return "CKM-LEN-SLICE"
}

func compilerKnownIsEmptyID(typ Type) string {
	typ = dereferenceType(typ)
	if typ.Kind == ArrayType {
		return "CKM-ISEMPTY-ARRAY"
	}
	if typ.Kind == SliceType {
		return "CKM-ISEMPTY-SLICE"
	}
	return "CKM-ISEMPTY-" + strings.ToUpper(typ.Name)
}

// compilerKnownToStringID retains the selected fallback family after reference
// auto-dereference so later compiler clients receive one stable semantic ID.
//
// Rules: rules/compiler/compiler_known_members.md — "ToString()".
func compilerKnownToStringID(typ Type) string {
	sequence := dereferenceType(typ)
	if (sequence.Kind == ArrayType || sequence.Kind == SliceType) && sequence.Element != nil {
		switch {
		case sequence.Element.Name == "byte":
			return "CKM-TOSTRING-BYTE-SEQUENCE"
		case sequence.Element.Kind == CharType:
			return "CKM-TOSTRING-CHAR-SEQUENCE"
		case sequence.Element.Kind == RuneType:
			return "CKM-TOSTRING-RUNE-SEQUENCE"
		}
		return "CKM-TOSTRING-VALUE"
	}
	switch sequence.Kind {
	case StringType:
		return "CKM-TOSTRING-STRING"
	case BoolType:
		return "CKM-TOSTRING-BOOL"
	case IntType:
		return "CKM-TOSTRING-SIGNED-INTEGER"
	case UintType:
		return "CKM-TOSTRING-UNSIGNED-INTEGER"
	case FloatType:
		return "CKM-TOSTRING-FLOAT"
	case DecimalType:
		return "CKM-TOSTRING-DECIMAL"
	case CharType:
		return "CKM-TOSTRING-CHAR"
	case RuneType:
		return "CKM-TOSTRING-RUNE"
	default:
		return "CKM-TOSTRING-VALUE"
	}
}

// compilerKnownOption is the concrete Option[value] of a compiler-known
// result, with its Some payload substituted like any instantiated Option so
// lowering sees concrete storage instead of the template parameter.
// Rules: rules/declarations/generics.md — §17 Substitution.
func compilerKnownOption(value Type) Type {
	typ := builtinType("Option")
	typ.TypeArgs = []Type{value}
	if len(typ.GenericParameters) == 1 {
		typ = substituteGenericType(typ, map[string]Type{typ.GenericParameters[0]: value})
		typ.GenericParameters = nil
	}
	return typ
}

// compilerKnownSharedReference constructs the immutable payload reference used
// by Result.OkRef/ErrRef without assigning receiver provenance prematurely;
// Sema attaches that provenance at the concrete member-access site.
//
// Rules:
//   - rules/errors/errorhandling.md — §6.2 "Non-consuming borrowed projections"
func compilerKnownSharedReference(value Type) Type {
	return Type{Name: referenceTypeName(value, false), Kind: ReferenceType, Element: &value}
}

func compilerKnownMutableReference(value Type) Type {
	return Type{Name: referenceTypeName(value, true), Kind: ReferenceType, Element: &value, ReferenceMutable: true}
}

func compilerKnownResult(value Type, err Type) Type {
	return Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{value, err}}
}

// rejectAuthoritativeMemberReplacement rejects a user impl member that would
// replace an authoritative compiler-known semantic property applicable to the
// impl target, such as `SizeOf`, the layout truth of the active
// CompilationPlan. Fallback members such as `ToString()` remain replaceable,
// and loader-proven trusted core keeps its privileged implementing members.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 22, 23(3), 25(1)–(2), 26
//   - rules/compiler/compile_time_evaluation.md — § 16 "SizeOf"
//   - rules/compiler/compiler_known_members.md — authoritative semantic properties
func (a *Analyzer) rejectAuthoritativeMemberReplacement(targetName string, target Type, member ast.ImplMember) bool {
	name, token, ok := implMemberIdentity(member)
	if !ok {
		return false
	}
	if name == "Slice" && target.Name == "string" && target.Kind == StringType {
		return a.rejectRetiredStringSlice(target, name, token)
	}
	// § 20: loader-proven trusted core may provide the privileged core
	// declaration that implements a compiler-known surface.
	if a.isTrustedCoreSourceToken(token) {
		return false
	}
	for _, static := range []bool{false, true} {
		known, found := compilerKnownMember(target, name, static)
		if !found || known.Category != AuthoritativeCompilerSemanticProperty {
			continue
		}
		a.addErrorAtTokenWithMetadata(
			token,
			diagnostics.AuthoritativeMemberReplacement,
			fmt.Sprintf("remove the member; %s.%s is provided by the compiler for this type", targetName, known.Name),
			"%s is an authoritative compiler-known property for %s and cannot be replaced by a user-defined member",
			known.Name,
			targetName,
		)
		return true
	}
	return false
}

// implMemberIdentity returns the declared name and name token of an impl
// member that introduces a named member.
func implMemberIdentity(member ast.ImplMember) (string, lexer.Token, bool) {
	switch member := member.(type) {
	case *ast.FunctionDeclaration:
		if member.Name != nil {
			return member.Name.Value, member.Name.Token, true
		}
	case *ast.PropertyDeclaration:
		if member.Name != nil {
			return member.Name.Value, member.Name.Token, true
		}
	case *ast.LetStatement:
		if member.Name != nil {
			return member.Name.Value, member.Name.Token, true
		}
	case *ast.EventDeclaration:
		if member.Name != nil {
			return member.Name.Value, member.Name.Token, true
		}
	}
	return "", lexer.Token{}, false
}

// ShapedFacts is the tooling presentation of the shaped facts Sema resolved
// for a type: rank, extents, total element count, whether the shape is known
// statically, and canonical dense contiguity. Empty strings mark facts that
// are not statically known, such as the extents of a tensor_view.
type ShapedFacts struct {
	Family       string
	Rank         string
	Shape        string
	Len          string
	Strides      string
	StaticShape  bool
	IsContiguous bool
}

// ShapedFactsOf exposes the compiler-known shaped facts of typ to tooling. It
// derives every value from the same registry functions that publish the
// Rank, Shape, Len, Strides, and IsContiguous members, so the LSP never keeps
// an independent shaped table.
//
// Rules:
//   - rules/tooling/lsp.md — "Shaped values"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len", § 6 "Strides", § 8 "Contiguity"
func ShapedFactsOf(typ Type) (ShapedFacts, bool) {
	typ = dereferenceType(typ)
	rank, length, ok := compilerKnownShapedTypeFacts(typ)
	if !ok {
		return ShapedFacts{}, false
	}
	facts := ShapedFacts{Family: typ.Name, Rank: rank, Len: length}
	if length != "" {
		facts.StaticShape = true
		facts.Shape = shapedStaticShape(typ)
		facts.Strides = shapedStaticDenseStrides(typ)
		facts.IsContiguous = true
	}
	return facts, true
}

// dynamicCollection reports a list, map or set without a type-level capacity
// bound; only these grow and reserve capacity (collections.md § 13.2, MD-058).
func dynamicCollection(typ Type) bool {
	return (typ.Name == "list" || typ.Name == "map" || typ.Name == "set") && len(typ.ConstArgs) == 0
}
