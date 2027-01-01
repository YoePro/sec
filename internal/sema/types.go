package sema

import (
	"fmt"
	"math/big"
	"sync"
	"unicode"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/sema/constant"
	"sec/internal/sema/membership"
)

type TypeKind string

// ArrayShapeKind is the canonical fixed-versus-dynamic distinction required by
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 9-12. The empty
// value belongs to non-array types.
type ArrayShapeKind string

const (
	ArrayShapeFixed   ArrayShapeKind = "fixed"
	ArrayShapeDynamic ArrayShapeKind = "dynamic"
)

const (
	InvalidType TypeKind = "invalid"
	AnyType     TypeKind = "any"
	BoolType    TypeKind = "bool"
	IntType     TypeKind = "int"
	UintType    TypeKind = "uint"
	FloatType   TypeKind = "float"
	DecimalType TypeKind = "decimal"
	EnumType    TypeKind = "enum"
	// UnitDimensionType is the opaque compiler-known UnitDimension value
	// (rules/library/core-library.md § 27.5, MD-062).
	UnitDimensionType TypeKind = "unit-dimension"
	UnionType         TypeKind = "union"
	StringType        TypeKind = "string"
	// StringViewType is the shared UTF-8 bounded borrow (rules/types/types.md StringView; MD-126).
	StringViewType TypeKind = "string-view"
	CharType       TypeKind = "char"
	RuneType       TypeKind = "rune"
	RawPtrType     TypeKind = "rawptr"
	// HardwareInstanceType is the compiler-known HardwareInstance[T]: the
	// software implementation instance of a hardware-bound register type T
	// (MD-077; rules/platform/hardware-register-access.md § 2).
	HardwareInstanceType TypeKind = "hardware-instance"
	ReferenceType        TypeKind = "reference"
	ResultType           TypeKind = "result"
	RegisterType         TypeKind = "register"
	StructType           TypeKind = "struct"
	SliceType            TypeKind = "slice"
	ArrayType            TypeKind = "array"
	// VariadicPackType is the compiler-known invocation-lifetime pack defined
	// by rules/declarations/functions.md sections 29-34. It is deliberately
	// distinct from arrays and slices because it has no source-visible layout.
	VariadicPackType TypeKind = "variadic-pack"
	FunctionType     TypeKind = "function"
	// ForeignFunctionType is a C function pointer, c::fn(...) R. It is not a
	// native callable and may be null (rules/platform/ffi.md § 24).
	ForeignFunctionType TypeKind = "c-function"
	GenericType         TypeKind = "generic"
	// GenericTypePackType is a compile-time ordered sequence, never one T or a runtime container.
	// Rules: rules/declarations/generics.md — §16A(1–5).
	GenericTypePackType TypeKind = "generic-type-pack"
	InterfaceType       TypeKind = "interface"
	ErrorRootType       TypeKind = "error-root"
	NeverType           TypeKind = "never"
	VoidType            TypeKind = "void"
)

type Type struct {
	Name     string
	Module   string
	Kind     TypeKind
	Named    bool
	Declared bool
	// NamedBase retains the resolved declared representation, including fixed
	// generic arguments and parameter substitution, independently of own identity.
	// FixedNamedArguments distinguishes inherited carrier arguments from source parameters.
	// Rules: rules/types/types.md — Named types, Generic and parameterized types.
	NamedBase           *Type
	FixedNamedArguments bool
	Intrinsic           bool
	// ForeignABI is "C" for a type declared `extern "C" type`: its stored form
	// is that of the C declaration. ForeignIncomplete marks the form without a
	// body, which has no size here.
	// Rules: rules/platform/ffi.md — §§ 15–17.
	ForeignABI        string
	ForeignIncomplete bool
	// ForeignUnion marks a C union: Fields are its members, which share one
	// storage, and no active member is tracked (rules/platform/ffi.md § 18).
	ForeignUnion bool
	// UnnamedBitfields are the `_` bitfields of a C struct or union, which are
	// not fields (rules/platform/ffi.md § 20).
	UnnamedBitfields []UnnamedBitfield
	// MonotonicPoint preserves the opaque Instant carrier through named derivations.
	// Rules: rules/concurrency/mutex.md §13; types/types.md — Named types.
	MonotonicPoint bool
	// EmptyListDefault preserves the compiler-owned list default through named
	// derivation; rules/types/default_values.md — Named types and List defaults.
	EmptyListDefault      bool
	ExplicitlyNonCopyable bool
	// ErrorAssignable marks concrete error enums/unions and compiler-known
	// error families assignable to the open lowercase error root defined by
	// rules/errors/errorhandling.md.
	ErrorAssignable    bool
	NoCopyPolicyOrigin string
	Underlying         string
	// ConstantBaseName preserves the declaring enum/union name through named
	// derivations; concrete TypeArgs remain part of compile-time value identity.
	// Rules: rules/types/contracts.md — Ordered membership; rules/declarations/unions.md — §14.
	ConstantBaseName string
	// ConstantAncestors records legal declaration owners of membership literals;
	// sibling named derivations do not silently coerce into this base family.
	// Rules: rules/types/contracts.md — Ordered membership; rules/types/types.md — Named types.
	ConstantAncestors []string
	Unit              string
	Dimension         Dimension
	// UnitSemantics retains the complete resolved quantity identity from
	// rules/types/units.md through frontend analysis and tooling.
	UnitSemantics              UnitSemantics
	ReferenceMutable           bool
	ReferenceOriginName        string
	ReferenceOriginToken       lexer.Token
	ReferenceOriginLocal       bool
	ReferenceOriginMatchScoped bool
	ReferenceOriginStorage     StorageOrigin
	// ReferenceOriginGeneration retains the expected epoch of a represented
	// Arena-backed reference; it is separate from owner domain identity.
	// Rules: rules/memory/arena.md — §4.5; rules/memory/reference_model.md — §30(2–6).
	ReferenceOriginGeneration  int
	ReferenceOriginDisplayName string
	// ReferenceOriginAlternatives retains every possible flow-joined origin;
	// nil means the scalar origin above is the sole represented origin.
	// Rules: rules/memory/arena.md — §§36,44; rules/memory/lifetime_analysis.md — §11.2.
	ReferenceOriginAlternatives []ReferenceOriginAlternative
	// ArenaDomainID remains stable across owner moves and Reset; fresh Arena
	// owners receive distinct logical identities even when backing is reused.
	// Rules: rules/memory/arena.md — §§4.2(1–5), 7(6), 44(3–4).
	ArenaDomainID string
	MinInt        *int64
	MaxInt        *int64
	MinUint       *uint64
	MaxUint       *uint64
	MinInteger    *big.Int
	MaxInteger    *big.Int
	// Source provenance survives named derivation and generic substitution.
	// Rules: rules/types/contracts.md — Diagnostics; rules/types/default_values.md — Diagnostics.
	DeclarationToken       lexer.Token
	ExplicitDefaultToken   lexer.Token
	Contracts              []Contract
	ExplicitDefault        *DefaultConstant
	InvalidExplicitDefault bool
	EnumValues             []string
	EnumConsts             map[string]EnumValue
	EnumDefault            string
	// EnumCarrier retains the resolved declared backing type without looking
	// its name up again in another module. Rules: rules/concurrency/atomics.md
	// §37A(4); rules/declarations/enums.md — Underlying type.
	EnumCarrier *Type
	// AssociatedEnum retains enum source identity while its discriminant and
	// payload use the shared sum-type machinery (atomics.md — §6).
	AssociatedEnum bool
	BitWidth       int64
	// FloatBits is the IEEE binary width (32 or 64) of float32, float64, and
	// plain float, and of named types over them. Plain float is platform-sized
	// like int and uint: float32 on a 32-bit platform and float64 on a 64-bit
	// platform, from the same resolved platform width (MD-014).
	FloatBits          int
	UnionVariants      []UnionVariant
	UnionDefault       string
	TypeArgs           []Type
	ConstArgs          []int64
	StaticElementCount *big.Int
	Element            *Type
	ArrayShape         ArrayShapeKind
	// ArrayLengthDecimal is the immutable, exact semantic length of a fixed
	// array. Canonical values contain unsigned base-10 digits with no leading
	// zeroes (except "0"). Dynamic arrays leave it empty.
	ArrayLengthDecimal string
	// ArrayLength is a deprecated compatibility cache for legacy consumers and
	// old tests. It is populated only when the exact fixed length fits int64;
	// -1 is reserved for translation into the old dynamic-array model and is
	// never canonical semantic authority.
	ArrayLength            int64
	EventCapacity          int64
	EventCapacitySet       bool
	FunctionParameterTypes []Type
	// FunctionParameterConsuming preserves forced -> parameter modes.
	// Missing entries are ordinary by-value parameters, for legacy facts.
	// Rules: rules/declarations/lambda-functions.md — §§7,11.
	FunctionParameterConsuming []bool
	FunctionReturnType         *Type
	// FunctionVariadic preserves native variadic shape for function values.
	// The final FunctionParameterTypes item is the element type when true.
	FunctionVariadic bool
	// FunctionCVariadic is the bare final `...` of a C function-pointer type;
	// the extra arguments have no element type (rules/platform/ffi.md § 26).
	FunctionCVariadic bool
	// FunctionRequirements is the normalized declared execution-requirement
	// contract of the function type (task subsumes cancellable), part of its
	// canonical identity. FunctionRequirementBody names the callable body whose
	// inferred summary is the contract when no clause declares one; such an
	// unresolved contract is never a proven empty set.
	// Rules: rules/concurrency/cancellation.md — § 24A(7); rules/types/types.md — § 33(7).
	FunctionRequirements    []string
	FunctionRequirementBody CallableBodyID
	// FunctionGuarantees retains normalized source claims, never proof.
	// Rules: rules/foundations/attributes.md — §§96-98.
	FunctionGuarantees DeclaredCallableGuarantees
	// FunctionEffectGuarantees is the normalized @noAlloc/@noPanic/@noBlock
	// set declared on a named function type: an invocation contract every
	// introduced value must prove, never an inferred summary.
	// Rules: rules/foundations/attributes.md — §68(8); rules/analysis/effect_analysis.md — §12(6).
	FunctionEffectGuarantees []DeclaredEffectGuarantee
	// FunctionCapability is the callable environment authority from
	// rules/declarations/lambda-functions.md. The zero value is normalized to
	// CallableShared for compatibility with pre-capability semantic facts.
	FunctionCapability CallableCapability
	// FunctionEnvironmentMoveOnly marks a closure value whose known
	// environment makes it move-only: a move-only owned capture or a
	// `ref mut` capture (lambda-functions.md §27). It is part of the semantic
	// type's identity, so no conversion, type argument or join drops it
	// silently; only the physical representation ignores it (§ 48.1).
	FunctionEnvironmentMoveOnly bool
	GenericParameters           []string
	// OwnerArguments counts the leading parameters or arguments that belong
	// to each enclosing generic type (see ast.TypeReference.OwnerArguments).
	// Rules: rules/declarations/generics.md — § 5.
	OwnerArguments          []int
	GenericConstraints      []GenericConstraint
	Fields                  []StructField
	RegisterWidth           int64
	RegisterAllocationOrder string
	RegisterByteOrder       string
	// RegisterShadow is the register-level shadow default after inheritance.
	RegisterShadow      RegisterShadowPolicy
	RegisterFields      []RegisterField
	Properties          []Property
	Events              []Event
	Implements          []Type
	InterfaceMethods    []Function
	InterfaceProperties []InterfaceProperty
	InterfaceEvents     []InterfaceEvent
	// CustomFree is set when the nominal declaration owns a custom `free`
	// lifecycle member (rules/memory/destruction.md §15). Such a type is
	// non-trivially destructible and forbids partial moves from its fields.
	CustomFree bool
}

// NewVariadicPackType constructs the ephemeral compiler-known parameter pack
// mandated by rules/declarations/functions.md sections 29-31. It represents
// neither storage nor a source-level collection type.
func NewVariadicPackType(element Type) Type {
	return Type{
		Name:    "..." + typeDisplayName(element),
		Kind:    VariadicPackType,
		Element: &element,
	}
}

// NewFixedArrayType constructs the Package 14 canonical fixed-array shape.
// The length is copied into immutable decimal form and never host-truncated.
func NewFixedArrayType(element Type, length *big.Int) Type {
	if length == nil || length.Sign() < 0 {
		return Type{Kind: InvalidType}
	}
	exact := length.String()
	legacy := int64(0)
	if length.IsInt64() {
		legacy = length.Int64()
	}
	return Type{
		Name:               typeDisplayName(element) + "[" + exact + "]",
		Kind:               ArrayType,
		Element:            &element,
		ArrayShape:         ArrayShapeFixed,
		ArrayLengthDecimal: exact,
		ArrayLength:        legacy,
	}
}

// NewDynamicArrayType constructs an owning dynamic array without a semantic
// length. The sentinel exists only in the legacy compatibility cache.
func NewDynamicArrayType(element Type) Type {
	return Type{
		Name:        typeDisplayName(element) + "[]",
		Kind:        ArrayType,
		Element:     &element,
		ArrayShape:  ArrayShapeDynamic,
		ArrayLength: dynamicArrayLength,
	}
}

// arrayShapeOf reads the explicit Package 14 shape. The legacy int64 cache is
// intentionally not consulted by canonical semantic consumers.
func arrayShapeOf(typ Type) ArrayShapeKind {
	if typ.Kind != ArrayType {
		return ""
	}
	return typ.ArrayShape
}

// exactFixedArrayLength returns a defensive arbitrary-precision copy.
func exactFixedArrayLength(typ Type) (*big.Int, bool) {
	if arrayShapeOf(typ) != ArrayShapeFixed {
		return nil, false
	}
	if typ.ArrayLengthDecimal == "" {
		return nil, false
	}
	length, ok := new(big.Int).SetString(typ.ArrayLengthDecimal, 10)
	if !ok || length.Sign() < 0 || length.String() != typ.ArrayLengthDecimal {
		return nil, false
	}
	return length, true
}

// FixedArrayLength returns a defensive copy of the exact Package 14 length.
func FixedArrayLength(typ Type) (*big.Int, bool) {
	return exactFixedArrayLength(typ)
}

// ValidateArrayTypeForScalarPlan independently applies one CompilationPlan's
// target-uint bound to an already resolved type. Callers may validate the same
// immutable Sema fact for multiple outputs without reparsing or truncation.
func ValidateArrayTypeForScalarPlan(typ Type, plan layout.ResolvedScalarPlan) error {
	if plan.PointerWidthBits != 32 && plan.PointerWidthBits != 64 {
		return fmt.Errorf("array length validation requires a 32- or 64-bit scalar plan")
	}
	if typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeFixed {
		length, ok := exactFixedArrayLength(typ)
		if !ok {
			return fmt.Errorf("fixed array has no canonical exact length")
		}
		if !arrayLengthFitsUint(length, plan.PointerWidthBits) {
			return fmt.Errorf("fixed-array length %s overflows target uint%d", length.String(), plan.PointerWidthBits)
		}
	}
	if typ.Element != nil {
		if err := ValidateArrayTypeForScalarPlan(*typ.Element, plan); err != nil {
			return err
		}
	}
	for _, argument := range typ.TypeArgs {
		if err := ValidateArrayTypeForScalarPlan(argument, plan); err != nil {
			return err
		}
	}
	return nil
}

// legacyArrayLength is the sole checked bridge from Package 14 shape facts to
// the old int64/sentinel model. Canonical consumers must use ArrayShape and the
// exact decimal length instead.
func legacyArrayLength(typ Type) (int64, bool) {
	if arrayShapeOf(typ) == ArrayShapeDynamic {
		return dynamicArrayLength, true
	}
	length, ok := exactFixedArrayLength(typ)
	if !ok || !length.IsInt64() {
		return 0, false
	}
	return length.Int64(), true
}

func sameArrayShape(left, right Type) bool {
	leftShape, rightShape := arrayShapeOf(left), arrayShapeOf(right)
	if leftShape != rightShape {
		return false
	}
	if leftShape == ArrayShapeDynamic {
		return true
	}
	leftLength, leftOK := exactFixedArrayLength(left)
	rightLength, rightOK := exactFixedArrayLength(right)
	return leftOK && rightOK && leftLength.Cmp(rightLength) == 0
}

// CallableCapability is the Sema-owned invocation authority of a function
// value under rules/declarations/lambda-functions.md. It is independent of
// parameter ownership modes and named-method receiver syntax.
type CallableCapability string

const (
	CallableShared    CallableCapability = "shared"
	CallableMutable   CallableCapability = "mutable"
	CallableConsuming CallableCapability = "consuming"
)

type EnumValue struct {
	Name        string
	Value       *big.Int
	StringValue *string
	Token       lexer.Token
}

// enumValueClassKey returns the canonical closed-enum coverage identity for
// integer- and string-backed members. Declared aliases intentionally share a
// key while retaining separate EnumValue names.
//
// Rules:
//   - rules/declarations/enums.md — "Value aliases"
//   - rules/declarations/enums.md — "match and exhaustiveness"
func enumValueClassKey(value EnumValue) (string, bool) {
	if value.Value != nil {
		return "integer:" + value.Value.String(), true
	}
	if value.StringValue != nil {
		return "string:" + *value.StringValue, true
	}
	return "", false
}

type UnionVariant struct {
	Name          string
	Payload       *Type
	PayloadFields []StructField
	Token         lexer.Token
	Default       bool
	DefaultToken  lexer.Token
}

type StructField struct {
	Name  string
	Type  Type
	Token lexer.Token
	Tags  []StructTag
	// BitWidth is the width of a C bitfield whose base type is Type; zero for
	// every other field (rules/platform/ffi.md § 20).
	BitWidth uint16
	// ForeignFlexible marks a C flexible-array member; Type is then an array of
	// no elements (rules/platform/ffi.md § 22).
	ForeignFlexible bool
}

type RegisterField struct {
	Name      string
	Width     int64
	BitOffset int64
	Unit      string
	Type      Type
	Token     lexer.Token
	Access    RegisterFieldAccess
	// Shadow is the effective policy, RegisterShadowed or RegisterNoShadow:
	// the field override, else the register default, else noshadow
	// (registers.md § 11.5; hardware-register-access.md § 9.4).
	Shadow RegisterShadowPolicy
}

type RegisterShadowPolicy string

const (
	RegisterShadowed RegisterShadowPolicy = "shadow"
	RegisterNoShadow RegisterShadowPolicy = "noshadow"
)

// effectiveRegisterShadow applies the field > register > global noshadow
// inheritance rule.
func effectiveRegisterShadow(field, register string) RegisterShadowPolicy {
	switch {
	case field != "":
		return RegisterShadowPolicy(field)
	case register != "":
		return RegisterShadowPolicy(register)
	default:
		return RegisterNoShadow
	}
}

type RegisterFieldAccess string

const (
	RegisterReadWrite       RegisterFieldAccess = "read-write"
	RegisterReadOnly        RegisterFieldAccess = "read-only"
	RegisterWriteOnly       RegisterFieldAccess = "write-only"
	RegisterWriteOneClear   RegisterFieldAccess = "write-one-clear"
	RegisterWriteOneSet     RegisterFieldAccess = "write-one-set"
	RegisterWriteOneToggle  RegisterFieldAccess = "write-one-toggle"
	RegisterWriteZeroClear  RegisterFieldAccess = "write-zero-clear"
	RegisterWriteZeroSet    RegisterFieldAccess = "write-zero-set"
	RegisterWriteZeroToggle RegisterFieldAccess = "write-zero-toggle"
	RegisterReadClear       RegisterFieldAccess = "read-clear"
	RegisterReadSet         RegisterFieldAccess = "read-set"
)

type StructTag struct {
	Key   string
	Value string
}

type Property struct {
	// DeclaringModule belongs to the impl, including core impls on primitive
	// types whose builtin type identity itself has no source module.
	// Rules: rules/foundations/names_scopes_visibility.md — §§12.2–12.3.
	DeclaringModule string
	Name            string
	Type            Type
	Token           lexer.Token
	Static          bool
	Fallible        bool
	Error           *Type
	HasGetter       bool
	HasSetter       bool
	// Accessor callables retain distinct implementation identities, including
	// unannotated bodies. Rules: rules/declarations/properties.md — §14;
	// rules/analysis/effect_analysis.md — §10(1–2).
	GetterCallable *Function
	SetterCallable *Function
}

type Event struct {
	Name          string
	Type          Type
	Payload       Type
	Capacity      int64
	Token         lexer.Token
	Owner         string
	Storage       string
	StorageBacked bool
}

type InterfaceEvent struct {
	Name    string
	Payload Type
	Token   lexer.Token
}

// StorageOrigin is the canonical primary storage domain of one storage root.
// Embedded substorage inherits the origin of its root; Inline, External,
// Foreign, FixedAddress and similar concepts are other storage properties,
// not origins.
//
// Rules:
//   - rules/memory/storage.md — § 4 "Canonical storage classification", § 5 "StorageOrigin", § 11 "Unknown storage origin"
type StorageOrigin string

const (
	StorageOriginAutomatic       StorageOrigin = "Automatic"
	StorageOriginStatic          StorageOrigin = "Static"
	StorageOriginThreadLocal     StorageOrigin = "ThreadLocal"
	StorageOriginArena           StorageOrigin = "Arena"
	StorageOriginAllocatorBacked StorageOrigin = "AllocatorBacked"
	StorageOriginUnknown         StorageOrigin = "Unknown"
)

type AddressStability string

const (
	AddressStabilityMovable AddressStability = "Movable"
	AddressStabilityStable  AddressStability = "Stable"
	AddressStabilityFixed   AddressStability = "Fixed"
	AddressStabilityUnknown AddressStability = "Unknown"
)

type AllocationEffect string

const (
	AllocationEffectNone    AllocationEffect = "none"
	AllocationEffectArena   AllocationEffect = "arena"
	AllocationEffectForeign AllocationEffect = "foreign"
	AllocationEffectUnknown AllocationEffect = "unknown"
)

type AllocationContext struct {
	Available bool
	Origin    StorageOrigin
	Profile   string
}

type CopyClassification string

const (
	CopyTrivial     CopyClassification = "trivial"
	CopyMoveOnly    CopyClassification = "move-only"
	CopyConditional CopyClassification = "conditional"
	CopyNonCopyable CopyClassification = "non-copyable"
)

type InterfaceProperty struct {
	Name           string
	Type           Type
	Token          lexer.Token
	Static         bool
	RequiresGet    bool
	RequiresSet    bool
	SetterFallible bool
}

type UnitCategory string

const (
	PhysicalUnit    UnitCategory = "physical"
	CurrencyUnit    UnitCategory = "currency"
	InformationUnit UnitCategory = "information"
	RatioUnit       UnitCategory = "ratio"
	OtherUnit       UnitCategory = "other"
)

type UnitTransform string

const (
	LinearUnitTransform      UnitTransform = "linear"
	AffineUnitTransform      UnitTransform = "affine"
	LogarithmicUnitTransform UnitTransform = "logarithmic"
)

type UnitStatus string

const (
	StatusActive     UnitStatus = "active"
	StatusDeprecated UnitStatus = "deprecated"
	StatusObsolete   UnitStatus = "obsolete"
)

// UnitIdentityKind preserves the named-versus-structural distinction required
// by rules/types/units.md. Dimension equality alone must never manufacture a
// named unit result.
type UnitIdentityKind string

const (
	NamedUnitIdentity      UnitIdentityKind = "named"
	StructuralUnitIdentity UnitIdentityKind = "structural"
)

type UnitPointRole string

const (
	UnitVectorRole     UnitPointRole = "vector"
	UnitPointRolePoint UnitPointRole = "point"
	UnitDifferenceRole UnitPointRole = "difference"
)

// UnitSemantics is the compiler-owned resolved quantity descriptor shared by
// Sema and tooling. SourceFactors retains source order while Factors and
// Dimension are normalized for algebra.
type UnitSemantics struct {
	Identity      UnitIdentityKind
	Named         string
	Source        string
	SourceFactors []string
	Factors       map[string]int
	Categories    map[UnitCategory]bool
	Kind          string
	Transform     UnitTransform
	Scale         *big.Rat
	Offset        *big.Rat
	Origin        string
	LogBase       *big.Rat
	LogFactor     *big.Rat
	Reference     string
	// LogReference holds the validated Reference facts of a logarithmic level;
	// nil for a reference-free ratio. Rules: rules/types/units.md — § 22.4(2).
	LogReference       *UnitLogReference
	Role               UnitPointRole
	ConversionRequired bool
	ConversionExact    bool
}

type UnitDefinition struct {
	Name string
	// Module is the defining module, which owns the unit's domain axes.
	Module               string
	LongName             string
	Symbol               string
	Category             UnitCategory
	Dimension            Dimension
	DimensionEstablished bool
	Kind                 string
	Scale                string
	ScaleValue           *big.Rat
	DefaultNumeric       string
	IsBaseUnit           bool
	Status               UnitStatus
	System               string
	Transform            UnitTransform
	Offset               string
	OffsetValue          *big.Rat
	Origin               string
	LogBase              string
	LogBaseValue         *big.Rat
	LogFactor            string
	LogFactorValue       *big.Rat
	Reference            string
	// MD-062 typed metadata facts (rules/types/units.md, "Unit metadata
	// value types"): the declared enum members of Kind, System and Origin,
	// the exact Reference value and its unit (empty when dimensionless), and
	// the normalized keys that were validly declared.
	KindEnum       UnitMetadataEnum
	SystemEnum     UnitMetadataEnum
	OriginEnum     UnitMetadataEnum
	ReferenceValue *big.Rat
	ReferenceUnit  string
	// ReferenceCarrier is the numeric carrier of the typed Reference
	// initializer (decimal for `0.001<W>`, decimal128 for
	// `decimal128<W>(0.001)`); ReferenceDimension and ReferenceKind are the
	// linear reference domain, retained apart from the logarithmic
	// coordinate unit's own (dimensionless) metadata. ReferenceCanonical is
	// the exact value normalized by the reference unit's linear Scale.
	// Rules: rules/types/units.md — § 22.2(2)–(5).
	ReferenceCarrier   string
	ReferenceCanonical *big.Rat
	ReferenceDimension Dimension
	ReferenceKind      string
	Declared           map[string]bool
	// MetadataTokens retains accepted declaration provenance for navigation;
	// implicit/defaulted metadata falls back to the unit declaration Token.
	// Rules: rules/types/units.md — "LSP requirements"; MD-062 §12(9).
	MetadataTokens map[string]lexer.Token
	Token          lexer.Token
}

type Function struct {
	// CallableGuarantees is immutable normalized declaration metadata.
	// Rules: rules/analysis/call_graph.md — §47(5).
	CallableGuarantees DeclaredCallableGuarantees
	// GenericSubstitution is the concrete (or forwarded) template argument
	// map of an instantiated generic function; nil for templates and
	// ordinary functions.
	GenericSubstitution map[string]Type
	// InstantiationIdentity is the canonical concrete semantic specialization,
	// including independent owner and callable arguments. Empty for templates.
	// Rules: rules/compiler/monomorphization.md — §§4,6.4.
	InstantiationIdentity    string
	Name                     string
	Module                   string
	CompilerKnownID          string
	CompilerInternal         bool
	GenericParameters        []string
	GenericTypePack          string
	GenericConstraints       []GenericConstraint
	GenericConstraintFailure *GenericConstraintFailure
	Parameters               []FunctionParameter
	ReturnType               Type
	Token                    lexer.Token
	// DeclarationEnd retains parser provenance for exact focused-analysis ownership.
	// Rules: rules/tooling/cli.md — §5.3; rules/analysis/call_graph.md — Callable node.
	DeclarationEnd lexer.Token
	Extern         bool
	// CVariadic marks a declaration with a bare final `...`. The function a
	// call resolved to also has one parameter per extra argument, the last
	// CVariadicArguments ones.
	// Rules: rules/platform/ffi.md — §§ 26–27.
	CVariadic          bool
	CVariadicArguments int
	Unsafe             bool
	Static             bool
	ABI                string
	LinkName           string
	AllocationEffect   AllocationEffect
	ImplTarget         string
	ReceiverMutable    bool
	// footprint names the receiver fields a property accessor can touch; nil is
	// unknown (rules/memory/borrowing.md § 13.3(2)).
	footprint         *receiverFootprint
	Initializer       bool
	ConstructionType  *Type
	ConstructionError *Type
	ReturnOrigin      localReferenceOrigin
	HasReturnOrigin   bool
	// rawAddress summarizes the address a RawPtr result has at every return;
	// nil proves nothing (raw_address_summaries.go).
	rawAddress *rawAddressSummary
	// returnedCallables summarizes the function values in the result; nil when
	// nothing is known (rules/analysis/closure_analysis.md § 36).
	returnedCallables *callableContents
	// ArenaParameterResets lists, in ascending order, the indexes of
	// ref/ref mut Arena parameters whose Arena the function may Reset,
	// directly or by forwarding the parameter (arena_parameter_effects.go).
	ArenaParameterResets []int
	// ArenaPlaceResets lists, sorted, the Arenas inside an argument or the
	// receiver the function may Reset, as a return-origin root and a path
	// such as "$param:0.memory" (arena_place_receivers.go).
	ArenaPlaceResets []string
	// EnvironmentStores lists the closure parameters the function keeps in
	// storage its caller reaches (closure_retention.go).
	EnvironmentStores []environmentStore
	// ExecutionRequirements is the normalized declared require clause of a
	// native function or interface requirement; nil when a body contract is inferred.
	// Rules: rules/concurrency/cancellation.md — § 24A(5).
	ExecutionRequirements []string
	// EffectGuarantees is the normalized set of verified effect guarantees
	// declared on an interface method requirement, in canonical order
	// (noAlloc, noPanic, noBlock); nil for every other callable.
	// Rules: rules/declarations/interfaces.md — §§ 2, 6 Amendment MD-053.
	EffectGuarantees []DeclaredEffectGuarantee
	// Lambda is the call-graph identity of a lambda body stated as a function;
	// empty for every declaration (lambda_functions.go).
	Lambda CallableID
	// CustomFree marks the non-callable `free` lifecycle body of a type.
	CustomFree bool
	// TrustedNoPanic records an extern declaration annotated @noPanic: a
	// trusted foreign contract rather than a compiler-verified guarantee
	// (rules/platform/ffi.md §42).
	TrustedNoPanic bool
	// TrustedNoAlloc records an extern declaration annotated @noAlloc: a
	// trusted foreign contract that the foreign body performs no allocation
	// (rules/foundations/attributes.md "Sec code versus foreign declarations").
	TrustedNoAlloc bool
	// TrustedNoBlock records an extern declaration annotated @noBlock: a
	// trusted foreign contract that the foreign body never blocks
	// (rules/concurrency/blocking.md "FFI").
	TrustedNoBlock bool
}

// GenericConstraint retains one resolved compile-time interface requirement
// on a generic parameter. It is semantic template metadata, not a runtime
// interface conversion or hidden dictionary.
type GenericConstraint struct {
	Parameter string
	Interface Type
	Token     lexer.Token
}

// GenericConstraintFailure identifies the first failed concrete substitution
// so overload selection can reject that specialization and issue the canonical
// call-site diagnostic only after all candidates have been considered.
type GenericConstraintFailure struct {
	Parameter string
	Argument  Type
	Interface Type
}

type FunctionParameter struct {
	Name       string
	Type       Type
	Token      lexer.Token
	Ref        bool
	MutableRef bool
	Consuming  bool
	// Variadic marks the final `name: ...T` parameter defined by
	// rules/declarations/functions.md sections 28 and 36. Type remains T.
	Variadic bool
	// PackPosition is the 1-based position of an expanded type-pack argument.
	PackPosition int
}

// diagnosticName is the parameter as a message names it: one position of a
// type pack is named with its index and concrete type.
// Rules: rules/declarations/functions.md — § 38A(10)(1).
func (parameter FunctionParameter) diagnosticName() string {
	if parameter.PackPosition == 0 {
		return parameter.Name
	}
	return fmt.Sprintf("%s[%d] (%s)", parameter.Name, parameter.PackPosition-1, typeDisplayName(parameter.Type))
}

type Dimension struct {
	Base map[string]int
}

func (d Dimension) IsZero() bool {
	return len(d.Base) == 0
}

func (d Dimension) Equal(other Dimension) bool {
	if len(d.Base) != len(other.Base) {
		return false
	}

	for name, exp := range d.Base {
		if other.Base[name] != exp {
			return false
		}
	}

	return true
}

func (d Dimension) Mul(other Dimension) Dimension {
	return combineDimensions(d, other, 1)
}

func (d Dimension) Div(other Dimension) Dimension {
	return combineDimensions(d, other, -1)
}

func (d Dimension) HasCurrencyBase() bool {
	for name := range d.Base {
		runes := []rune(unitAxisLocalName(name))
		if len(runes) > 0 && unicode.IsUpper(runes[0]) {
			return true
		}
	}

	return false
}

func combineDimensions(left Dimension, right Dimension, sign int) Dimension {
	out := Dimension{Base: map[string]int{}}

	for name, exp := range left.Base {
		if exp != 0 {
			out.Base[name] = exp
		}
	}

	for name, exp := range right.Base {
		next := out.Base[name] + sign*exp
		if next == 0 {
			delete(out.Base, name)
			continue
		}
		out.Base[name] = next
	}

	return out
}

type Contract interface {
	contractNode()
}

type RangeContract struct {
	Token     lexer.Token
	Min       *big.Int
	Max       *big.Int
	ExactMin  *big.Rat
	ExactMax  *big.Rat
	MinLexeme string
	MaxLexeme string
	// MinDecimal and MaxDecimal keep each present bound of a decimal-based
	// range as its own scale-bearing value (MD-049 § 13(4)); the exact
	// rationals above still decide every numeric comparison.
	MinDecimal *DecimalValue
	MaxDecimal *DecimalValue
	Exclusive  bool
}

func (RangeContract) contractNode() {}

type MembershipContract struct {
	Token  lexer.Token
	Values []DefaultConstant
	// Pending marks a list whose values the probe analysis has not established
	// yet; the semantic CTE executor reads them on demand.
	Pending bool
}

func (MembershipContract) contractNode() {}

type DefaultConstant struct {
	// Aggregate is a struct value established by the semantic CTE executor
	// (cte_aggregates.go); scalar consumers ignore it.
	Aggregate   *CompileTimeAggregate
	Nominal     membership.Value
	NominalText bool
	FloatBits   int
	DecimalBits int
	Token       lexer.Token
	Kind        TypeKind
	Lexeme      string
	Integer     *big.Int
	Exact       *big.Rat
	// Decimal is the scale-bearing value of a decimal constant (MD-049
	// § 13(1)): its coefficient and represented scale. Exact is the same
	// mathematical value and serves comparisons only; equal rationals may
	// carry different scales. Nil when no scale-bearing fact exists.
	Decimal *DecimalValue
	String  string
	Bool    bool
	// callable is a function value inside one evaluation (cte_callables.go).
	callable *compileTimeCallable
	// register is the type of a detached register value, whose bits are
	// Integer (cte_registers.go).
	register *Type
	// Dimension is the value of a UnitDimension constant (units.md § 18(8)).
	Dimension *Dimension
}

type DefaultKind string

const (
	NoDefault           DefaultKind = "none"
	PrimitiveDefault    DefaultKind = "primitive"
	NamedDefault        DefaultKind = "named"
	RangeDefault        DefaultKind = "range"
	MembershipDefault   DefaultKind = "membership"
	ExplicitTypeDefault DefaultKind = "explicit"
	StructDefault       DefaultKind = "struct"
	ArrayDefault        DefaultKind = "array"
	// EmptyDynamicArrayDefault is an initialized owning T[] with length and
	// internal capacity zero, no backing storage, no live elements and no
	// allocation. It never requests an element default or a null safe slice.
	// Rules: rules/collections/collections.md — §6.2;
	// rules/types/default_values.md — "Owning dynamic arrays".
	EmptyDynamicArrayDefault DefaultKind = "empty-dynamic-array"
	EnumDefault              DefaultKind = "enum"
	UnionDefault             DefaultKind = "union"
)

type DefaultResolution struct {
	Kind   DefaultKind
	Value  DefaultConstant
	Fields []DefaultField
	// Elements is a bounded legacy materialization only. Package 14 consumers
	// use ArrayLengthDecimal and ArrayElementDefault as the compact authority.
	Elements            []DefaultResolution
	ArrayLengthDecimal  string
	ArrayElementDefault *DefaultResolution
	Variant             string
	Payload             *DefaultResolution
}

type DefaultField struct {
	Name  string
	Value DefaultResolution
}

type MultipleOfContract struct {
	Token lexer.Token
	Value *big.Int
}

func (MultipleOfContract) contractNode() {}

// ScaleContract is the fixed decimal scale of a named decimal/decimal128 type
// (MD-049): every value of the type has exactly this signed int32 scale.
// Rules: rules/types/contracts.md — § 16; rules/types/types.md — § 45A.
type ScaleContract struct {
	Token lexer.Token
	Value int32
	// Inferred marks a scale derived from range bounds (contracts.md
	// § 16(2)-(3)); Preferred is the greatest bound scale P, Reduced whether
	// coefficient capacity lowered it and Limit the limiting bound's text.
	Inferred  bool
	Preferred int32
	Reduced   bool
	Limit     string
	// Width is the carrier coefficient width, 64 or 128 bits.
	Width int
	// Owner names the declaration that established the scale; a derived
	// type with another Owner inherited it.
	Owner string
}

// contractNode marks ScaleContract as a semantic type contract.
// Rules: rules/types/contracts.md — § 16.
func (ScaleContract) contractNode() {}

// LengthContract is the exact, nonnegative length bound retained for a named
// string or collection type. Value is arbitrary precision so contract parsing
// never narrows a source constant to the compiler host's integer width.
//
// Rule: rules/types/contracts.md — "String and collection contracts".
type LengthContract struct {
	Token lexer.Token
	Name  string
	Value *big.Int
}

func (LengthContract) contractNode() {}

type MarkerContract struct {
	Token lexer.Token
	Name  string
}

func (MarkerContract) contractNode() {}

// RegexContract retains the escape-decoded compile-time pattern of a `regex`
// contract on a named string type. The pattern is not interpreted: the
// regular-expression syntax and engine are not yet normatively fixed (MD-010).
//
// Rule: rules/types/contracts.md — "String and collection contracts".
type RegexContract struct {
	Token   lexer.Token
	Pattern string
}

func (RegexContract) contractNode() {}

// DecimalValue is the exact value of a decimal literal: Coefficient ×
// 10^-Scale, with an arbitrary-precision coefficient so decimal128 literals
// are represented exactly (P21 sync § 8) and the signed int32 scale implied
// by the literal's spelling (MD-066 § 3(7)). Whether it fits a target decimal
// type is checked separately (decimal: i64 coefficient, decimal128: i128).
type DecimalValue struct {
	Coefficient *big.Int
	Scale       int32
}

// Sign returns -1, 0 or +1.
func (value DecimalValue) Sign() int {
	if value.Coefficient == nil {
		return 0
	}
	return value.Coefficient.Sign()
}

// Cmp compares two decimal values exactly, independent of their scales. It
// compares orders of magnitude first, so scales far apart never materialize a
// large power of ten.
// Rules: rules/foundations/operators.md — "Numeric ordering" (`1.2m == 1.20m`).
func (value DecimalValue) Cmp(other DecimalValue) int {
	left, right := new(big.Int), new(big.Int)
	if value.Coefficient != nil {
		left.Set(value.Coefficient)
	}
	if other.Coefficient != nil {
		right.Set(other.Coefficient)
	}
	if sign := left.Sign() - right.Sign(); sign != 0 || left.Sign() == 0 {
		return max(-1, min(1, sign))
	}
	// Equal nonzero signs: the magnitude order is digits - scale.
	leftOrder := int64(len(new(big.Int).Abs(left).String())) - int64(value.Scale)
	rightOrder := int64(len(new(big.Int).Abs(right).String())) - int64(other.Scale)
	if leftOrder != rightOrder {
		if (leftOrder > rightOrder) == (left.Sign() > 0) {
			return 1
		}
		return -1
	}
	// Same order: the scale difference equals the digit-count difference.
	if value.Scale < other.Scale {
		left.Mul(left, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(other.Scale)-int64(value.Scale)), nil))
	} else if other.Scale < value.Scale {
		right.Mul(right, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(value.Scale)-int64(other.Scale)), nil))
	}
	return left.Cmp(right)
}

// fitsCoefficientBits reports whether the literal value has an exact
// representation with a coefficient in a signed integer of the given width,
// stripping exact trailing zeros to a coarser scale when its spelled scale
// does not fit (MD-066 § 3(7)).
func (value DecimalValue) fitsCoefficientBits(bits uint) bool {
	if value.Coefficient == nil {
		return true
	}
	_, _, ok := constant.FitDecimal(value.Coefficient, int64(value.Scale), int(bits))
	return ok
}

// decimalCoefficientBits is the coefficient width of a decimal type
// (rules/memory/layout.md: decimal {i64,i32}, decimal128 {i128,i32}).
func decimalCoefficientBits(target Type) uint {
	if target.Name == "decimal128" || target.Underlying == "decimal128" {
		return 128
	}
	return 64
}

type Symbol struct {
	// ResultDiscardable retains a compiler-proven active payload for an immutable
	// Result, independent of its type-level discardability (rules/control-flow/discard.md §16(9)).
	ResultDiscardable bool
	// Canonical may-target facts are independent from exact environment identity.
	// Rules: rules/analysis/closure_analysis.md §§18-20.
	callableTargets    CallableTargetSet
	hasCallableTargets bool
	keepsCallables     bool              // an owned capture its closure never changes
	callables          *callableContents // what the function values in the binding may be
	// Immutable UTF-8 scalar count; collections.md 7.10 (MD-126). Never mutated in place.
	stringRuneLength *big.Int
	// stringDomain lists every value an immutable string binding can have
	// (rules/declarations/enums.md §12.6). Never mutated in place.
	stringDomain []string
	// DecimalExact is the exact folded value and scale of an immutable
	// decimal binding initialized by a constant decimal expression (MD-066).
	DecimalExact *DecimalValue
	// atomicMemoryOrder snapshots an immutable canonical MemoryOrder value
	// for operation/order validation (rules/concurrency/atomics.md — §24).
	atomicMemoryOrder *atomicOrderConstant
	// mutexAcquisition preserves proven held-resource provenance through local
	// guard moves (rules/concurrency/mutex.md — §§28,42–43).
	mutexAcquisition *mutexAcquisition
	// FloatingConstant is an immutable finite value in this binding's unit coordinates.
	FloatingConstant *big.Rat
	// Immutable IEEE category; P20 §§47–55,59 (rules/mlir/packages/sec-mlir-dialect_package20.md).
	numericFloatSpecial string
	// DecimalConstant is the exact value of an immutable decimal binding
	// whose initializer is a compile-time known decimal (MD-066 § 6(1)).
	DecimalConstant *big.Rat
	// enumConstant is a numeric value established for an immutable enum binding.
	// It is private so published Symbol values cannot mutate analysis evidence.
	// Rules: rules/declarations/enums.md — §12.1; types.md — Exact integer conversion proof.
	enumConstant *big.Int
	// QuantityConstant is the exact value of an immutable unit-bearing
	// binding in its own unit coordinates (rules/types/temporal.md,
	// "Conversion of time quantities to duration").
	QuantityConstant *big.Rat
	// QuantityDecimalExact retains a coordinate compactly at extreme scales.
	// It is consumed only by explicit unit/rounding conversion, never by
	// ordinary decimal operator folding before coordinate normalization.
	// Rules: rules/types/units.md — "Explicit rounding"; P21 §§23–26.
	QuantityDecimalExact *DecimalValue
	// IntegerMinimum and IntegerMaximum bound an immutable integer binding by
	// the proven interval of its initializer (nil when unknown).
	IntegerMinimum *big.Int
	IntegerMaximum *big.Int
	// RawPointerNull marks an immutable RawPtr[T] binding initialized with
	// the null sentinel, so every dereference through it is a proven null
	// dereference (rules/memory/raw_pointers.md — § 7(8)).
	RawPointerNull bool
	// RawPointerNonNull snapshots a stable non-null proof copied into an immutable
	// address binding; it proves no pointee validity (rules/platform/ffi.md §11).
	RawPointerNonNull bool
	// RawPointer is what is known about the address a RawPtr[T] binding was
	// initialized with (nil when nothing is); accesses and MD-070 conversions
	// are checked against it.
	RawPointer *rawPointerKnowledge
	// RawPointerParts holds the same facts for pointers stored in an
	// aggregate binding, by path such as ".Data" and "[1].Data".
	RawPointerParts map[string]rawPointerKnowledge
	// RawReference marks a holder initialized with a reference formed from a
	// raw pointer (raw_pointers.md § 18A).
	RawReference bool
	Name         string
	Type         Type
	Mutable      bool
	// ImplicitMember marks the short-name alias injected for an impl member.
	// A lexical declaration may shadow such an alias without redeclaring the
	// underlying field, property or event.
	ImplicitMember   bool
	Token            lexer.Token
	Addressed        bool
	Address          string
	Volatile         bool
	Storage          StorageOrigin
	AddressStability AddressStability
	Local            bool
	// Module is the declaring module of a module-level binding
	// (module_variables.go); empty for locals and compiler-known values.
	Module         string
	Parameter      bool // a function parameter binding
	ScopeDepth     int
	RegisterAccess RegisterFieldAccess
	// CallableIdentity is present only when closure analysis has proved the
	// exact callable value currently stored in this binding.
	CallableIdentity    ResolvedCallableIdentity
	HasCallableIdentity bool
	// TransientConstant marks an immutable binding whose tracked integer value
	// was derived from the current value of a mutable binding. The value is
	// valid for bounds checks at the binding but is not loop-invariant, so it
	// must never prove a condition constant.
	TransientConstant bool
	// ResultConstruction is "Ok" or "Err" when an immutable Result binding was
	// initialized directly by that constructor, proving its state for the
	// binding's whole lifetime; empty otherwise.
	ResultConstruction string
	// ConstructedVariant names the active variant of an immutable union or
	// Result binding initialized directly by a variant constructor
	// (`Figure.Dot`, `Figure.Line(3)`, `Ok(...)`, `Err(...)`); empty otherwise.
	ConstructedVariant string
}

var (
	builtinTypeTableOnce sync.Once
	builtinTypeTable     map[string]Type
)

// builtinTypes returns a fresh, caller-owned copy of the builtin type table
// for an Analyzer, which extends its own table with declarations. Compiler-known
// interface requirements are detached because conformance attaches source facts.
// Rules: rules/types/types.md — Compiler-known types;
// rules/declarations/interfaces.md — §9.1 Compiler-known generic interfaces.
func builtinTypes() map[string]Type {
	shared := sharedBuiltinTypes()
	types := make(map[string]Type, len(shared))
	for name, typ := range shared {
		types[name] = typ
	}
	// ConversionError is an ordinary core union, not a privileged intrinsic.
	// Keep the standalone fallback per analyzer so loaded source can refine it.
	types["ConversionError"] = builtinConversionErrorType(types["ContractError"])

	// owner.md §9(4): preserve the canonical allocation payload and a
	// detached generic union template for each builtin table/analyzer.
	types["OwnerCreationError"] = builtinOwnerCreationErrorType(types["AllocationError"])

	for _, iface := range CompilerKnownInterfaces() {
		types[iface.Name] = iface
	}
	return types
}

// builtinType looks up one builtin type without rebuilding the table. Hot
// paths such as compiler-known member lookup call it for every member
// expression, so the table is constructed once and treated as read-only.
func builtinType(name string) Type {
	return sharedBuiltinTypes()[name]
}

func sharedBuiltinTypes() map[string]Type {
	builtinTypeTableOnce.Do(func() { builtinTypeTable = newBuiltinTypes() })
	return builtinTypeTable
}

// newBuiltinTypes installs builtin type facts and compiler-owned interface
// templates from the canonical registry before declaration analysis.
// Rules: rules/types/types.md — Compiler-known types;
// rules/declarations/interfaces.md — §9.1.
func newBuiltinTypes() map[string]Type {
	types := map[string]Type{
		"any":              {Name: "any", Kind: AnyType},
		"bool":             {Name: "bool", Kind: BoolType},
		"byte":             unsignedType("byte", 255),
		"char":             {Name: "char", Kind: CharType},
		"rune":             {Name: "rune", Kind: RuneType},
		"error":            {Name: "error", Kind: ErrorRootType},
		"RawPtr":           {Name: "RawPtr", Kind: RawPtrType, GenericParameters: []string{"T"}},
		"HardwareInstance": {Name: "HardwareInstance", Kind: HardwareInstanceType, GenericParameters: []string{"T"}},
		"never":            {Name: "never", Kind: NeverType},
		"Arena":            {Name: "Arena", Kind: StructType},
		"Owner":            builtinOwnerType("Owner"),
		"PreparedOwner":    builtinOwnerType("PreparedOwner"),
		"AllocationError": {
			Name:       "AllocationError",
			Kind:       EnumType,
			Underlying: "uint",
			EnumValues: []string{"OutOfMemory", "Unsupported", "InvalidSize", "InvalidAlignment"},
			EnumConsts: builtinEnumConsts([]string{"OutOfMemory", "Unsupported", "InvalidSize", "InvalidAlignment"}),
		},
		// The one error of checked built-in arithmetic; ScaleOverflow and
		// PrecisionExhausted are its decimal variants (MD-067). Rules:
		// rules/library/core-library.md — § 20.1; sec/core/error.sec.
		"ArithmeticError": {
			Name:       "ArithmeticError",
			Kind:       EnumType,
			Underlying: "uint",
			EnumValues: []string{"Overflow", "DivisionByZero", "InvalidShift", "ScaleOverflow", "PrecisionExhausted"},
			EnumConsts: builtinEnumConsts([]string{"Overflow", "DivisionByZero", "InvalidShift", "ScaleOverflow", "PrecisionExhausted"}),
		},
		// FormatError and StringError are the compiler-known text failure
		// families: every ToString and every runtime string materialization
		// (concatenation and interpolation) fails with StringError, whose
		// Allocation and Format variants carry the underlying failure.
		// Rules: rules/compiler/compiler_known_members.md "Uniform ToString
		// result"; rules/foundations/operators.md string materialization.
		"FormatError": {
			Name:       "FormatError",
			Kind:       EnumType,
			Underlying: "uint",
			EnumValues: []string{"InvalidFormat", "UnsupportedFormat", "InvalidSpecifier", "InvalidPrecision"},
			EnumConsts: builtinEnumConsts([]string{"InvalidFormat", "UnsupportedFormat", "InvalidSpecifier", "InvalidPrecision"}),
		},
		"StringError": {
			Name: "StringError",
			Kind: UnionType,
			UnionVariants: []UnionVariant{
				{Name: "Allocation"},
				{Name: "Format"},
				{Name: "InvalidUtf8", Payload: &Type{Name: "uint", Kind: UintType}},
				{Name: "InvalidCodePoint"},
				{Name: "OutOfBounds"},
			},
		},
		"IndexError": {
			Name:       "IndexError",
			Kind:       EnumType,
			Underlying: "uint",
			EnumValues: []string{"OutOfBounds"},
			EnumConsts: builtinEnumConsts([]string{"OutOfBounds"}),
		},
		// The canonical range failure shared by core and P16 slice syntax.
		// Rules: rules/library/core-library.md — core error types;
		// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 18, 36.
		"RangeError": {
			Name: "RangeError", Module: "core", Named: true, Declared: true,
			Kind: EnumType, Underlying: "int", ErrorAssignable: true,
			EnumValues:  []string{"InvalidRange", "StartAfterEnd", "OutOfBounds"},
			EnumConsts:  builtinEnumConsts([]string{"InvalidRange", "StartAfterEnd", "OutOfBounds"}),
			EnumDefault: "InvalidRange",
		},
		// The exact scaling and rounding failure of decimal Scale, RoundTo
		// and Rescale. Rules: rules/library/core-library.md — §§ 10.5, 20.1.
		"PrecisionError": {
			Name: "PrecisionError", Module: "core", Named: true, Declared: true,
			Kind: EnumType, Underlying: "int", ErrorAssignable: true,
			EnumValues:  []string{"PrecisionLoss", "ScaleOverflow", "PrecisionExhausted"},
			EnumConsts:  builtinEnumConsts([]string{"PrecisionLoss", "ScaleOverflow", "PrecisionExhausted"}),
			EnumDefault: "PrecisionLoss",
		},
		"EnumValueError": {
			Name:        "EnumValueError",
			Kind:        EnumType,
			Underlying:  "uint",
			EnumValues:  []string{"UndeclaredValue", "OutOfRange"},
			EnumConsts:  builtinEnumConsts([]string{"UndeclaredValue", "OutOfRange"}),
			EnumDefault: "UndeclaredValue",
		},
		"ContractError":   {Name: "ContractError", Kind: StructType},
		"CollectionError": builtinCollectionErrorType(),
		"Option": {
			Name:              "Option",
			Kind:              UnionType,
			GenericParameters: []string{"T"},
			UnionVariants: []UnionVariant{
				{Name: "Some", Payload: &Type{Name: "T", Kind: GenericType}},
				{Name: "None"},
			},
		},

		"Vec":         {Name: "Vec", Kind: StructType, GenericParameters: []string{"T"}},
		"Set":         {Name: "Set", Kind: StructType, GenericParameters: []string{"T"}},
		"Map":         {Name: "Map", Kind: StructType, GenericParameters: []string{"K", "V"}},
		"list":        {Name: "list", Kind: StructType, EmptyListDefault: true, GenericParameters: []string{"T"}},
		"map":         {Name: "map", Kind: StructType, GenericParameters: []string{"K", "V"}},
		"set":         {Name: "set", Kind: StructType, GenericParameters: []string{"T"}},
		"vector":      {Name: "vector", Kind: StructType, GenericParameters: []string{"T"}},
		"matrix":      {Name: "matrix", Kind: StructType, GenericParameters: []string{"T"}},
		"tensor":      {Name: "tensor", Kind: StructType, GenericParameters: []string{"T"}},
		"tensor_view": {Name: "tensor_view", Kind: StructType, GenericParameters: []string{"T"}},
		"Shape":       {Name: "Shape", Kind: StructType},
		"Strides":     {Name: "Strides", Kind: StructType},
		// MD-016 (shaped-types.md § 7.1): a generic nominal enum whose Rank
		// is part of its identity, with exactly three Sec 0.1 variants.
		"TensorLayout": {
			Name:       "TensorLayout",
			Kind:       EnumType,
			Underlying: "uint",
			EnumValues: []string{"DenseRowMajor", "DenseColumnMajor", "Strided"},
			EnumConsts: builtinEnumConsts([]string{"DenseRowMajor", "DenseColumnMajor", "Strided"}),
		},
		// MD-016 part 1 (shaped-types.md § 15.3): compiler-known axis
		// metadata with a compile-time cardinality argument.
		"Axes":        {Name: "Axes", Kind: StructType},
		"AxisList":    {Name: "AxisList", Kind: StructType},
		"MemorySpace": {Name: "MemorySpace", Kind: StructType},
		"Task":        {Name: "Task", Kind: StructType, GenericParameters: []string{"T"}},
		// rules/concurrency/tasks.md sections 11-16 and
		// rules/concurrency/concurrency.md section 7: awaiting an already-created
		// task preserves all terminal outcomes around the complete T. These are
		// semantic compiler-known identities; they require no mandatory runtime.
		"TaskOutcome": {
			Name:              "TaskOutcome",
			Kind:              UnionType,
			GenericParameters: []string{"T"},
			UnionVariants: []UnionVariant{
				{Name: "Completed", Payload: &Type{Name: "T", Kind: GenericType}},
				{Name: "Cancelled"},
				{Name: "Panicked", Payload: &Type{Name: "PanicInfo", Kind: StructType}},
				{Name: "Failed", Payload: &Type{Name: "TaskError", Kind: StructType, ErrorAssignable: true}},
			},
		},
		"TaskSpawnError": {
			Name:            "TaskSpawnError",
			Kind:            EnumType,
			Underlying:      "uint",
			ErrorAssignable: true,
			EnumValues:      []string{"OutOfMemory", "ResourceLimit", "ExecutorUnavailable", "InvalidConfiguration", "NativeFailure"},
			EnumConsts:      builtinEnumConsts([]string{"OutOfMemory", "ResourceLimit", "ExecutorUnavailable", "InvalidConfiguration", "NativeFailure"}),
		},
		// rules/concurrency/tasks.md §15 and rules/concurrency/await.md §4 freeze
		// execution failures of an already-created task to this exact inventory.
		"TaskError": {
			Name:            "TaskError",
			Kind:            EnumType,
			Underlying:      "uint",
			ErrorAssignable: true,
			EnumValues:      []string{"OutOfMemory", "ResourceLimit", "ExecutorUnavailable", "NativeFailure"},
			EnumConsts:      builtinEnumConsts([]string{"OutOfMemory", "ResourceLimit", "ExecutorUnavailable", "NativeFailure"}),
		},
		// PanicID and PanicInfo are exact compiler-known/core identities. Their
		// source-visible representation is owned by panic.md § 13; runtime and
		// lowering layers must consume this shape rather than inventing one.
		"PanicID":   panicIDType(),
		"PanicInfo": {Name: "PanicInfo", Module: "core", Kind: StructType, Named: true},
		// MD-143: core.BuildInfo, the compiler-known build metadata snapshot.
		"BuildInfo":             {Name: "BuildInfo", Module: "core", Kind: StructType, Named: true},
		"ProcessID":             processIDType(64),
		"ProcessStatus":         processStatusType(),
		"ProcessObserver":       builtinProcessObserverType(),
		"Thread":                {Name: "Thread", Kind: StructType, GenericParameters: []string{"T"}},
		"ThreadObserver":        {Name: "ThreadObserver", Kind: StructType, GenericParameters: []string{"T"}},
		"ThreadLocal":           {Name: "ThreadLocal", Kind: StructType, GenericParameters: []string{"T"}},
		"CpuSet":                builtinCpuSetType(),
		"ThreadStorage":         builtinThreadStorageType(),
		"ThreadContext":         {Name: "ThreadContext", Kind: StructType},
		"ThreadAttachment":      builtinThreadAttachmentType(),
		"TaskContext":           {Name: "TaskContext", Kind: StructType}, // cancellation.md § 8
		"ThreadID":              {Name: "ThreadID", Kind: StructType},
		"ThreadPriority":        builtinThreadConfigurationEnumType("ThreadPriority"),
		"ThreadStartMode":       builtinThreadConfigurationEnumType("ThreadStartMode"),
		"ThreadSetting":         builtinThreadSettingType(),
		"ThreadTerminationKind": builtinThreadTerminationKindType(),
		"ThreadTermination":     builtinThreadTerminationType(),
		"ThreadStatus":          {Name: "ThreadStatus", Kind: EnumType, Underlying: "uint", EnumValues: []string{"Created", "Running", "Completed", "Cancelled", "Panicked", "Terminated"}, EnumConsts: builtinEnumConsts([]string{"Created", "Running", "Completed", "Cancelled", "Panicked", "Terminated"})},
		"ThreadSpawnError":      builtinThreadLifecycleErrorType("ThreadSpawnError"),
		"ThreadStartError":      builtinThreadLifecycleErrorType("ThreadStartError"),
		"ThreadAttachError":     builtinThreadAttachErrorType(),
		"Mutex":                 builtinMutexType("Mutex"),
		"MutexGuard":            builtinMutexType("MutexGuard"),
		"Context":               builtinContextType(),
		"ContextSource":         builtinContextSourceType(),
		"ContextError":          builtinContextErrorType(),
		"MemoryOrder":           builtinMemoryOrderType(),
		"ChannelCapability":     builtinChannelCapabilityType(),
		"Atomic":                builtinAtomicType(),
		"CompareExchangeResult": builtinCompareExchangeResultType(),
		"Event":                 {Name: "Event", Kind: StructType, GenericParameters: []string{"T"}},
		"EventStorage":          {Name: "EventStorage", Kind: StructType, GenericParameters: []string{"T"}},
		"Subscription":          {Name: "Subscription", Kind: StructType},
		"EventSubscribeResult": {
			Name:       "EventSubscribeResult",
			Kind:       UnionType,
			EnumValues: []string{"Subscribed", "Full"},
			UnionVariants: []UnionVariant{
				{Name: "Subscribed", Payload: &Type{Name: "Subscription", Kind: StructType}},
				{Name: "Full"},
			},
		},
		"Channel":        {Name: "Channel", Kind: StructType, GenericParameters: []string{"T"}, Fields: channelEndpointFields(Type{Name: "T", Kind: GenericType})},
		"Sender":         {Name: "Sender", Kind: StructType, GenericParameters: []string{"T"}},
		"Receiver":       {Name: "Receiver", Kind: StructType, GenericParameters: []string{"T"}},
		"MessageTicket":  {Name: "MessageTicket", Kind: StructType, GenericParameters: []string{"T"}},
		"ChannelOptions": channelOptionsType(),
		"SenderID":       {Name: "SenderID", Kind: StructType},
		"ChannelSendResult": {
			Name:              "ChannelSendResult",
			Kind:              UnionType,
			GenericParameters: []string{"T"},
			UnionVariants: []UnionVariant{
				{Name: "Sent"},
				{Name: "Closed", Payload: &Type{Name: "T", Kind: GenericType}},
			},
		},
		// rules/concurrency/channels.md § 10(1): nonblocking send result.
		"ChannelTrySendResult": {
			Name:              "ChannelTrySendResult",
			Kind:              UnionType,
			GenericParameters: []string{"T"},
			UnionVariants: []UnionVariant{
				{Name: "Sent"},
				{Name: "WouldBlock", Payload: &Type{Name: "T", Kind: GenericType}},
				{Name: "Closed", Payload: &Type{Name: "T", Kind: GenericType}},
			},
		},
		"ChannelTryReceiveResult": {
			Name:              "ChannelTryReceiveResult",
			Kind:              UnionType,
			GenericParameters: []string{"T"},
			UnionVariants: []UnionVariant{
				{Name: "Received", Payload: &Type{Name: "T", Kind: GenericType}},
				{Name: "Empty"},
				{Name: "Closed"},
			},
		},
		"ChannelRevocableSendResult": builtinChannelRevocableSendResultType(),
		"ChannelRevokeResult":        builtinChannelRevokeResultType(),
		"MessageDisposition":         builtinMessageDispositionType(),
		"Result":                     {Name: "Result", Kind: ResultType, GenericParameters: []string{"T", "E"}},
		"decimal":                    {Name: "decimal", Kind: DecimalType},
		"decimal128": {
			Name: "decimal128",
			Kind: DecimalType,
		},
		// Temporal types are compiler-known opaque identities until the
		// dedicated temporal rulebook defines representation and operations.
		"date":     {Name: "date", Kind: StructType},
		"time":     {Name: "time", Kind: StructType},
		"datetime": {Name: "datetime", Kind: StructType},
		"duration": {Name: "duration", Kind: StructType},
		// rules/concurrency/mutex.md §13: opaque, copyable monotonic identity.
		"Instant":    {Name: "Instant", Kind: StructType, MonotonicPoint: true},
		"float":      {Name: "float", Kind: FloatType, FloatBits: 64},
		"float32":    {Name: "float32", Kind: FloatType, FloatBits: 32},
		"float64":    {Name: "float64", Kind: FloatType, FloatBits: 64},
		"int":        signedType("int", -1<<63, 1<<63-1),
		"int8":       signedType("int8", -1<<7, 1<<7-1),
		"int16":      signedType("int16", -1<<15, 1<<15-1),
		"int32":      signedType("int32", -1<<31, 1<<31-1),
		"int64":      signedType("int64", -1<<63, 1<<63-1),
		"int128":     signedBigType("int128", "-170141183460469231731687303715884105728", "170141183460469231731687303715884105727"),
		"int256":     signedBigType("int256", "-57896044618658097711785492504343953926634992332820282019728792003956564819968", "57896044618658097711785492504343953926634992332820282019728792003956564819967"),
		"string":     {Name: "string", Kind: StringType},
		"StringView": {Name: "StringView", Kind: StringViewType, Intrinsic: true},
		"uint":       unsignedType("uint", ^uint64(0)),
		"uint8":      unsignedType("uint8", 1<<8-1),
		"uint16":     unsignedType("uint16", 1<<16-1),
		"uint32":     unsignedType("uint32", 1<<32-1),
		"uint64":     unsignedType("uint64", ^uint64(0)),
		"uint128":    unsignedBigType("uint128", "340282366920938463463374607431768211455"),
		"uint256":    unsignedBigType("uint256", "115792089237316195423570985008687907853269984665640564039457584007913129639935"),
		"void":       {Name: "void", Kind: VoidType},
	}

	// rules/errors/errorhandling.md defines these compiler-known failure
	// families as concrete inhabitants of the open error root.
	for _, name := range []string{
		"AllocationError", "ArithmeticError", "IndexError", "EnumValueError", "ContractError", "CollectionError",
		"FormatError", "StringError",
		"TaskSpawnError", "TaskError",
		"ThreadSpawnError", "ThreadStartError",
	} {
		typ := types[name]
		typ.ErrorAssignable = true
		types[name] = typ
	}

	for _, iface := range CompilerKnownInterfaces() {
		types[iface.Name] = iface
	}

	// rules/concurrency/ipc.md — §§6,27,44,55,68,79,97 and
	// rules/concurrency/processes.md — §5.9: nominal core errors.
	for _, name := range []string{"IPCError", "SharedMemoryError", "IPCSyncError", "IPCSharedError", "IPCAtomicError", "CommandConfigurationError"} {
		types[name] = builtinIPCErrorType(name)
	}
	// rules/concurrency/ipc.md — §94; rules/concurrency/processes.md — §§5.12–5.13.
	for _, name := range []string{"CommandInputMode", "CommandOutputMode"} {
		types[name] = builtinCommandIOModeType(name)
	}
	// rules/library/core-library.md — § 27: unit metadata enums (MD-062).
	for _, name := range []string{"UnitKind", "UnitSystem", "UnitOrigin", "UnitTransform", "UnitCategory", "UnitStatus"} {
		types[name] = builtinUnitMetadataEnumType(name)
	}
	types["UnitDimension"] = Type{Name: "UnitDimension", Module: "core", Kind: UnitDimensionType, Named: true, Declared: true}

	for name, typ := range types {
		typ.Intrinsic = true
		types[name] = typ
	}
	installCompilerKnownPanicInfo(types)
	installCompilerKnownBuildInfo(types)
	installCompilerKnownTaskErrorPayload(types)
	installCompilerKnownStringErrorPayloads(types)
	// owner.md §9(4): install after the allocation identity is complete.
	types["OwnerCreationError"] = builtinOwnerCreationErrorType(types["AllocationError"])
	types["ThreadConfig"] = builtinThreadConfigType(types)

	return types
}

// installCompilerKnownTaskErrorPayload makes TaskOutcome.Failed refer to the
// exact canonical TaskError enum rather than a name-only placeholder.
//
// Rules:
//   - rules/concurrency/tasks.md — § 11 "TaskOutcome[T]" and § 15 "Failed(TaskError)"
//   - rules/concurrency/await.md — § 4 "Exact TaskOutcome[T] and TaskError"
func installCompilerKnownTaskErrorPayload(types map[string]Type) {
	outcome := types["TaskOutcome"]
	taskError := types["TaskError"]
	for index := range outcome.UnionVariants {
		if outcome.UnionVariants[index].Name == "Failed" {
			payload := taskError
			outcome.UnionVariants[index].Payload = &payload
			break
		}
	}
	types["TaskOutcome"] = outcome
}

// installCompilerKnownStringErrorPayloads attaches the finished
// AllocationError and FormatError identities to the StringError variants.
func installCompilerKnownStringErrorPayloads(types map[string]Type) {
	stringError := types["StringError"]
	variants := append([]UnionVariant(nil), stringError.UnionVariants...)
	for index := range variants {
		switch variants[index].Name {
		case "Allocation":
			payload := types["AllocationError"]
			variants[index].Payload = &payload
		case "Format":
			payload := types["FormatError"]
			variants[index].Payload = &payload
		case "InvalidUtf8":
			payload := types["uint"]
			variants[index].Payload = &payload
		}
	}
	stringError.UnionVariants = variants
	types["StringError"] = stringError
}

func builtinEnumConsts(values []string) map[string]EnumValue {
	consts := make(map[string]EnumValue, len(values))
	for i, name := range values {
		consts[name] = EnumValue{Name: name, Value: big.NewInt(int64(i))}
	}
	return consts
}

// panicIDType constructs the exact target-independent nominal uint32 panic
// reason identity exposed by the compiler-known core surface.
//
// Rules:
//   - rules/errors/panic.md — § 13(2) "Panic information and reason IDs"
//   - rules/corrections/applied/panic-info-compiler-known-correction-20260907.md — § 2.1 "Exact declaration"
func panicIDType() Type {
	typ := unsignedType("PanicID", 1<<32-1)
	typ.Module = "core"
	typ.Named = true
	typ.Underlying = "uint32"
	typ.BitWidth = 32
	return typ
}

// installCompilerKnownPanicInfo connects PanicInfo and containment payloads to
// the exact canonical builtin Type values, giving Sema and LSP one field and
// identity source instead of parallel metadata descriptions.
//
// Rules:
//   - rules/errors/panic.md — § 13(3)–(7) "Panic information and reason IDs"
//   - rules/corrections/applied/panic-info-compiler-known-correction-20260907.md — §§ 3.1, 4 "Canonical PanicInfo", "Compiler-known identity"
func installCompilerKnownPanicInfo(types map[string]Type) {
	info := types["PanicInfo"]
	info.Fields = []StructField{
		{Name: "ID", Type: types["PanicID"]},
		{Name: "File", Type: types["string"]},
		{Name: "Line", Type: types["uint"]},
		{Name: "Column", Type: types["uint"]},
		{Name: "Function", Type: types["string"]},
	}
	types["PanicInfo"] = info

	outcome := types["TaskOutcome"]
	for index := range outcome.UnionVariants {
		if outcome.UnionVariants[index].Name == "Panicked" {
			panicInfo := info
			outcome.UnionVariants[index].Payload = &panicInfo
			break
		}
	}
	types["TaskOutcome"] = outcome
}

func signedType(name string, min, max int64) Type {
	return Type{
		Name:       name,
		Kind:       IntType,
		MinInt:     &min,
		MaxInt:     &max,
		MinInteger: big.NewInt(min),
		MaxInteger: big.NewInt(max),
	}
}

func unsignedType(name string, max uint64) Type {
	var min uint64
	return Type{
		Name:       name,
		Kind:       UintType,
		MinUint:    &min,
		MaxUint:    &max,
		MinInteger: new(big.Int).SetUint64(min),
		MaxInteger: new(big.Int).SetUint64(max),
	}
}

func targetSignedIntegerType(name string, width uint16) Type {
	limit := new(big.Int).Lsh(big.NewInt(1), uint(width-1))
	min := new(big.Int).Neg(new(big.Int).Set(limit))
	max := new(big.Int).Sub(new(big.Int).Set(limit), big.NewInt(1))
	typ := Type{Name: name, Kind: IntType, MinInteger: min, MaxInteger: max, BitWidth: int64(width), Intrinsic: true}
	if width <= 64 {
		min64, max64 := min.Int64(), max.Int64()
		typ.MinInt, typ.MaxInt = &min64, &max64
	}
	return typ
}

func targetUnsignedIntegerType(name string, width uint16) Type {
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(width)), big.NewInt(1))
	typ := Type{Name: name, Kind: UintType, MinInteger: big.NewInt(0), MaxInteger: max, BitWidth: int64(width), Intrinsic: true}
	if width <= 64 {
		min64, max64 := uint64(0), max.Uint64()
		typ.MinUint, typ.MaxUint = &min64, &max64
	}
	return typ
}

func signedBigType(name string, min string, max string) Type {
	return Type{
		Name:       name,
		Kind:       IntType,
		MinInteger: mustBigInt(min),
		MaxInteger: mustBigInt(max),
	}
}

func unsignedBigType(name string, max string) Type {
	return Type{
		Name:       name,
		Kind:       UintType,
		MinInteger: big.NewInt(0),
		MaxInteger: mustBigInt(max),
	}
}

func mustBigInt(value string) *big.Int {
	out, ok := new(big.Int).SetString(value, 10)
	if !ok {
		panic("invalid builtin integer bound: " + value)
	}
	return out
}

func TriviallyDestructible(typ Type) bool {
	return triviallyDestructible(typ, map[string]bool{})
}

func triviallyDestructible(typ Type, visiting map[string]bool) bool {
	// rules/memory/destruction.md §3.3(2): a type with custom free is
	// non-trivially destructible regardless of its fields.
	if typ.CustomFree {
		return false
	}
	switch typ.Kind {
	case InvalidType,
		VoidType,
		NeverType,
		BoolType,
		IntType,
		UintType,
		FloatType,
		DecimalType,
		CharType,
		RuneType,
		RawPtrType,
		ReferenceType,
		FunctionType,
		ForeignFunctionType,
		InterfaceType,
		RegisterType,
		// MD-062 § 7(5): a UnitDimension has no destructor or owned resource.
		UnitDimensionType:
		return true
	case HardwareInstanceType:
		// MD-077 §§ 8(2), 16(6): ending a hardware instance never writes back
		// or otherwise touches the hardware. Its software state is the
		// register type's impl instance members, which are none here.
		return true
	case StringType:
		// Current Sec strings are lowered as string views or static literals.
		// Owned string storage will need an explicit non-trivial string type.
		return true
	case GenericType:
		// Generic declarations are only templates. Concrete instantiations must
		// substitute type arguments before destruction analysis relies on this.
		return true
	case ArrayType:
		// rules/collections/collections.md; correction26.md: T[] owns
		// dynamic storage and therefore always requires destruction. T[N]
		// remains an inline aggregate whose trait follows its element type.
		if arrayShapeOf(typ) == ArrayShapeDynamic {
			return false
		}
		if typ.Element == nil {
			return true
		}
		return triviallyDestructible(*typ.Element, visiting)
	case SliceType, StringViewType:
		// Slices and StringView are non-owning views in the current language model.
		return true
	case EnumType:
		return true
	case ResultType:
		for _, arg := range typ.TypeArgs {
			if !triviallyDestructible(arg, visiting) {
				return false
			}
		}
		return true
	case StructType:
		if compilerKnownRequiresDestruction(typ) {
			return false
		}
		if _, collection := ownedCollectionParts(typ); collection {
			return false
		}
		key := typeDestructionKey(typ)
		if key != "" {
			if visiting[key] {
				return true
			}
			visiting[key] = true
			defer delete(visiting, key)
		}
		for _, field := range typ.Fields {
			if !triviallyDestructible(field.Type, visiting) {
				return false
			}
		}
		if element, ok := inlineShapedElement(typ); ok {
			return triviallyDestructible(element, visiting)
		}
		return true
	case UnionType:
		key := typeDestructionKey(typ)
		if key != "" {
			if visiting[key] {
				return true
			}
			visiting[key] = true
			defer delete(visiting, key)
		}
		for _, variant := range typ.UnionVariants {
			if variant.Payload != nil && !triviallyDestructible(*variant.Payload, visiting) {
				return false
			}
			for _, field := range variant.PayloadFields {
				if !triviallyDestructible(field.Type, visiting) {
					return false
				}
			}
		}
		return true
	default:
		return false
	}
}

// compilerKnownRequiresDestruction identifies intrinsic owners whose runtime
// lifecycle is not represented by ordinary source-visible Fields. Keeping this
// separate from CopyClassificationOf is intentional: copy prohibition alone
// neither creates nor proves a destruction obligation.
//
// Rules:
//   - rules/memory/destruction.md — §3 "Destruction classification"
//   - rules/memory/arena.md — §46 "Implicit Arena destruction"
//   - rules/concurrency/tasks.md — §7 "Lifecycle responsibility"
//   - rules/concurrency/threads.md — owning Thread lifecycle
//   - rules/concurrency/thread_local.md — §§30,33 attachment token cleanup
//   - rules/concurrency/mutex.md — §§6,8,48 guard release, Context and mutex destruction
//   - rules/concurrency/channels.md — §§21, 31, 35, and 36 endpoint/ticket destruction
//   - rules/concurrency/events.md — "Subscription"
func compilerKnownRequiresDestruction(typ Type) bool {
	// MD-166: nominal layers retain the carrier's opaque lifecycle cleanup.
	if _, ok := executionHandleCarrier(typ); ok {
		return true
	}
	// owner.md §§2,4,6: carrier lifecycle is opaque, not an empty struct.
	if _, ok := ownerCarrierType(typ); ok {
		return true
	}
	if !typ.Intrinsic {
		return false
	}
	switch typ.Name {
	case "Task",
		"Thread",
		"Arena",
		"Mutex",
		"MutexGuard",
		"Context",
		"ContextSource",
		"ThreadAttachment",
		"Subscription",
		"Channel",
		"Sender",
		"Receiver",
		"MessageTicket":
		return true
	default:
		return false
	}
}

// shapedOrCollectionBase looks through named types to the compiler-known
// collection or shaped type they are made of.
// Rules: rules/types/types.md — "Named types"; rules/memory/destruction.md — § 3.3(3).
func shapedOrCollectionBase(typ Type) Type {
	for depth := 0; typ.NamedBase != nil && typ.Kind == StructType && depth < 64; depth++ {
		typ = *typ.NamedBase
	}
	return typ
}

// ownedCollectionParts returns what a collection stores, a map its keys and
// values and any other its elements, and reports whether the type is a
// collection that owns storage of its own whatever its elements are: a list,
// map or set, or a tensor whose extents are run-time values.
// Rules: rules/memory/copy_move.md — § 4.6(1); rules/memory/destruction.md — § 3.3(2);
// rules/collections/shaped-types.md — § 3.4.
func ownedCollectionParts(typ Type) ([]Type, bool) {
	typ = shapedOrCollectionBase(typ)
	if typ.Kind != StructType || !typ.Intrinsic {
		return nil, false
	}
	count := 1
	switch typ.Name {
	case "list", "set":
	case "map":
		count = 2
	case "tensor":
		if len(typ.TypeArgs) < 2 {
			return nil, false
		}
	default:
		return nil, false
	}
	return typ.TypeArgs[:min(count, len(typ.TypeArgs))], true
}

// inlineShapedElement is the element type of a vector, matrix or tensor whose
// extents are constants: the value is its elements and nothing else.
// Rules: rules/collections/shaped-types.md — §§ 3.1–3.3.
func inlineShapedElement(typ Type) (Type, bool) {
	typ = shapedOrCollectionBase(typ)
	if typ.Kind != StructType || !typ.Intrinsic || len(typ.TypeArgs) != 1 {
		return Type{}, false
	}
	switch typ.Name {
	case "vector", "matrix", "tensor":
		return typ.TypeArgs[0], true
	}
	return Type{}, false
}

// typeDestructionKey identifies a concrete nominal instantiation when guarding
// recursive trait derivation. A declaration-only key incorrectly treats
// Option[Option[int]] (and nested generic structs/unions) as self recursion,
// hiding both copyability and owned cleanup in the inner instantiation.
// Rules: rules/types/types.md — "Generic and parameterized types";
// rules/memory/copy_move.md — §§4.1–4.3;
// rules/memory/destruction.md — §3.3(1–3).
func typeDestructionKey(typ Type) string {
	if typ.Module != "" || typ.Name != "" {
		return canonicalTypeIdentity(typ)
	}
	return ""
}

func EqualityComparable(typ Type) bool {
	return equalityComparable(typ, map[string]bool{})
}

// equalityComparable derives equality from the parts of a type. A type with
// its own free owns a resource, so its parts do not say when two values are
// equal; the program declares a method for that.
// Rules: rules/foundations/operators.md — § 51.
func equalityComparable(typ Type, visiting map[string]bool) bool {
	if typ.CustomFree {
		return false
	}
	switch typ.Kind {
	case AnyType:
		// An any value may contain a non-trivial or move-only concrete value.
		return false
	case BoolType,
		IntType,
		UintType,
		FloatType,
		DecimalType,
		CharType,
		RuneType,
		StringType,
		EnumType,
		RawPtrType,
		UnitDimensionType:
		return true
	case ReferenceType:
		return typ.Element != nil && typ.Element.Kind != SliceType
	case ArrayType:
		// rules/collections/collections.md; correction26.md does not define
		// ordinary identity or content equality for owning dynamic arrays.
		return arrayShapeOf(typ) == ArrayShapeFixed && typ.Element != nil && equalityComparable(*typ.Element, visiting)
	case StructType:
		// duration is a signed nanosecond count with equality and ordering
		// (temporal.md § 5.3; owner decision 2026-11-08).
		if isCoreDurationType(typ) {
			return true
		}
		// Compiler-known struct types without ordinary stored-field semantics
		// represent resources, collections, or opaque runtime descriptors.
		// Nothing tells which member of a C union to compare (ffi.md § 18).
		if typ.Intrinsic || typ.ForeignUnion {
			return false
		}
		key := typeDestructionKey(typ)
		if key != "" {
			if visiting[key] {
				return false
			}
			visiting[key] = true
			defer delete(visiting, key)
		}
		for _, field := range typ.Fields {
			if !equalityComparable(field.Type, visiting) {
				return false
			}
		}
		return true
	case UnionType:
		key := typeDestructionKey(typ)
		if key != "" {
			if visiting[key] {
				return false
			}
			visiting[key] = true
			defer delete(visiting, key)
		}
		for _, variant := range typ.UnionVariants {
			if variant.Payload != nil && !equalityComparable(*variant.Payload, visiting) {
				return false
			}
			for _, field := range variant.PayloadFields {
				if !equalityComparable(field.Type, visiting) {
					return false
				}
			}
		}
		return true
	default:
		return false
	}
}

// isCoreDurationType recognizes the compiler-known `duration`, built in or
// declared by the core module, never a type of that spelling in another
// module.
func isCoreDurationType(typ Type) bool {
	return typ.Kind == StructType && typ.Name == "duration" && (typ.Module == "" || typ.Module == "core")
}

// IsCoreTemporalType recognizes the four core temporal types, which Semantic
// IR lowers as the structs sec/core declares.
// Rules: rules/types/temporal.md — § 2.
func IsCoreTemporalType(typ Type) bool {
	switch typ.Name {
	case "date", "time", "datetime", "duration":
		return typ.Kind == StructType && (typ.Module == "" || typ.Module == "core")
	}
	return false
}

// IsCoreDurationType is the exported form of isCoreDurationType for Semantic
// IR, which lowers duration as the core struct holding its int64 nanoseconds.
// Rules: rules/library/temporal.md — § 5.
func IsCoreDurationType(typ Type) bool {
	return isCoreDurationType(typ)
}
