// Package semantic defines Sec's frontend-neutral Semantic IR.
package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/layout"
)

const Version uint32 = 1

type TypeID uint32
type FunctionID string
type BlockID uint32
type ValueID uint32
type StorageID uint32
type SymbolID string
type EnumCaseID uint32
type UnionVariantIndex uint32

// StructFieldID is the declaration-order, non-layout identity defined by
// rules/mlir/semantic-ir/sec_semantic_ir_struct_v1.md section 2.
type StructFieldID uint32

type Location struct {
	File   string
	Line   int
	Column int
}

type OwnershipClass string

const (
	OwnershipOwned             OwnershipClass = "owned"
	OwnershipSharedReference   OwnershipClass = "shared-reference"
	OwnershipMutableReference  OwnershipClass = "mutable-reference"
	OwnershipRawPointer        OwnershipClass = "raw-pointer"
	OwnershipImmediate         OwnershipClass = "immediate"
	OwnershipCompilerTemporary OwnershipClass = "compiler-temporary"
)

type TypeKind string

const (
	TypeVoid                    TypeKind = "void"
	TypeNever                   TypeKind = "never"
	TypeBool                    TypeKind = "bool"
	TypeByte                    TypeKind = "byte"
	TypeChar                    TypeKind = "char"
	TypeRune                    TypeKind = "rune"
	TypeString                  TypeKind = "string"
	TypeDecimal                 TypeKind = "decimal"
	TypeDecimal128              TypeKind = "decimal128"
	TypeInt                     TypeKind = "int"
	TypeUint                    TypeKind = "uint"
	TypeFloat                   TypeKind = "float"
	TypeNamed                   TypeKind = "named"
	TypeArithmeticFailureReason TypeKind = "arithmetic-failure-reason"
	TypeCoreError               TypeKind = "core-error"
	TypeResult                  TypeKind = "result"
	TypeEnum                    TypeKind = "enum"
	TypeUnion                   TypeKind = "union"
	TypeStruct                  TypeKind = "struct"
	TypeArray                   TypeKind = "array"
	// TypeRegister is a detached nominal register[N] value (MD-077 § 5).
	TypeRegister TypeKind = "register"
)

type Type struct {
	Kind       TypeKind
	Name       string
	Module     string
	Identity   string
	Base       TypeID
	Success    TypeID
	Error      TypeID
	Underlying TypeID
	Element    TypeID
	Length     string
	TypeArgs   []TypeID
	Signed     bool
	BitWidth   uint16
	TargetSize bool
	// Mutable is the authority of a place (rw) or reference (ref mut) type.
	Mutable bool
	// FixedScale is the frozen scale of a fixed-scale named decimal type
	// (MD-049; semantic_ir.md § 128(2)); nil for every other type.
	FixedScale *DecimalScaleFacts `json:",omitempty"`
	// Contracts are the effective contracts of a constrained named type
	// (contracts.md § 12(1)); the verifier proves every constant of the
	// type against them. Empty for every other type.
	Contracts []ContractFact `json:",omitempty"`
	// Quantity marks a unit quantity: a named type over its numeric carrier
	// whose Identity is the unit identity (semantic_ir.md § 20(2)); nil for
	// every other type.
	Quantity *QuantityFacts `json:",omitempty"`
}

// DecimalScaleFacts records a named decimal type's fixed scale and where it
// comes from: "explicit" (its own scale clause), "inherited" (a named base)
// or "inferred" (range bounds, with the preferred scale and limiting bound).
// Rules: rules/compiler/semantic_ir.md — § 128(2); rules/types/contracts.md — § 16.
type DecimalScaleFacts struct {
	Scale     int32
	Origin    string
	Preferred int32  `json:",omitempty"`
	Limit     string `json:",omitempty"`
}

type EnumRepresentationKind string

const (
	EnumRepresentationInteger   EnumRepresentationKind = "integer"
	EnumRepresentationBitBacked EnumRepresentationKind = "bit-backed"
	// EnumRepresentationString is a closed enum over the canonical string
	// representation (rules/declarations/enums.md § 19).
	EnumRepresentationString EnumRepresentationKind = "string"
)

type EnumCase struct {
	ID    EnumCaseID
	Name  string
	Value *big.Int
	// Text is the declared value of a string-backed case; Value is nil then.
	Text     *string `json:",omitempty"`
	Location Location
}

type EnumDefinition struct {
	TypeID             TypeID
	SymbolID           SymbolID
	Name               string
	Underlying         TypeID
	RepresentationKind EnumRepresentationKind
	BitWidth           uint16
	Cases              []EnumCase
	Location           Location
	// ForeignABI is "C" for an enum declared extern "C": every value of its
	// underlying type is valid (ffi.md § 19).
	ForeignABI string `json:",omitempty"`
}

// Open reports an enum whose values need no name.
// Rules: rules/declarations/enums.md — §§ 2, 10, 19.
func (definition EnumDefinition) Open() bool {
	return definition.RepresentationKind == EnumRepresentationBitBacked || definition.ForeignABI != ""
}

type UnionVariantKind string

const (
	UnionVariantEmpty  UnionVariantKind = "empty"
	UnionVariantSingle UnionVariantKind = "single"
	UnionVariantFields UnionVariantKind = "fields"
)

type UnionPayloadField struct {
	Name     string
	Type     TypeID
	Location Location
}

type UnionVariantDefinition struct {
	Index         UnionVariantIndex
	Name          string
	Kind          UnionVariantKind
	Payload       TypeID
	PayloadFields []UnionPayloadField
	// SyntheticPayloadStruct is the canonical Package 13 whole-value view from
	// rules/mlir/packages/sec-mlir-dialect_package13.md sections 18 and 66-68.
	SyntheticPayloadStruct TypeID
	Location               Location
}

type UnionDefinition struct {
	TypeID                TypeID
	SymbolID              SymbolID
	Name                  string
	TypeArguments         []TypeID
	Variants              []UnionVariantDefinition
	CopyClassification    string
	TriviallyDestructible bool
	LayoutRef             string
	Location              Location
}

// StructTag through StructDefinition implement the canonical value metadata in
// rules/mlir/semantic-ir/sec_semantic_ir_struct_v1.md sections 2-6.
type StructTag struct{ Key, Value string }

type StructFieldDefinition struct {
	ID       StructFieldID
	Name     string
	Type     TypeID
	Tags     []StructTag
	Location Location
	// Flexible marks a C flexible-array member: Type is an array of no elements,
	// and only its address is used (rules/platform/ffi.md §§ 22, 50).
	Flexible bool `json:",omitempty"`
}

type StructSyntheticOrigin string

const (
	StructSyntheticNone         StructSyntheticOrigin = ""
	StructSyntheticUnionPayload StructSyntheticOrigin = "union-payload"
)

type StructDefinition struct {
	TypeID                TypeID
	SymbolID              SymbolID
	Name                  string
	TypeArguments         []TypeID
	Fields                []StructFieldDefinition
	CopyClassification    string
	TriviallyDestructible bool
	Defaultable           bool
	// ExplicitDefault marks a type whose declared default its fields do not
	// imply, so no later stage may synthesize one (default_values.md § 7).
	ExplicitDefault bool `json:",omitempty"`
	LayoutRef       string
	// ExplicitLayout marks MD-019 pack/minAlign/byteOffset placement: only
	// the resolved layout record describes it (struct.md § 15A).
	ExplicitLayout bool `json:",omitempty"`
	// ForeignABI is "C" for a struct declared extern "C": its layout is that of
	// the C declaration. Incomplete marks one without a body, which has no
	// fields and no size (rules/platform/ffi.md §§ 15–17, 50).
	ForeignABI string `json:",omitempty"`
	Incomplete bool   `json:",omitempty"`
	// Overlapping marks a C union: Fields are its members, which share one
	// storage (rules/platform/ffi.md § 18).
	Overlapping bool `json:",omitempty"`
	// Bitfields are the C bitfields among Fields, whose types are then those of
	// the bytes that hold them (rules/platform/ffi.md §§ 20, 50).
	Bitfields       []BitfieldDefinition `json:",omitempty"`
	SyntheticOrigin StructSyntheticOrigin
	Location        Location
}

type TypeTable struct {
	types []Type
	byKey map[string]TypeID
}

func NewTypeTable() *TypeTable { return &TypeTable{byKey: map[string]TypeID{}} }

func (t *TypeTable) Intern(typ Type) TypeID {
	if t.byKey == nil {
		t.byKey = map[string]TypeID{}
	}
	key := typeKey(typ)
	if id, ok := t.byKey[key]; ok {
		return id
	}
	id := TypeID(len(t.types) + 1)
	t.types = append(t.types, typ)
	t.byKey[key] = id
	return id
}

func (t *TypeTable) Lookup(id TypeID) (Type, bool) {
	if t == nil || id == 0 || int(id) > len(t.types) {
		return Type{}, false
	}
	return t.types[id-1], true
}

// Get is the diagnostic form of Lookup for clients which require a valid ID.
func (t *TypeTable) Get(id TypeID) (Type, error) {
	typ, ok := t.Lookup(id)
	if !ok {
		return Type{}, fmt.Errorf("invalid TypeID %d", id)
	}
	return typ, nil
}

func (t *TypeTable) All() []Type {
	if t == nil {
		return nil
	}
	return append([]Type(nil), t.types...)
}

func typeKey(t Type) string {
	key := string(t.Kind) + "\x00" + t.Module + "\x00" + t.Name + "\x00" + t.Identity + "\x00" +
		fmtUint(uint64(t.Base)) + "\x00" + fmtUint(uint64(t.Success)) + "\x00" + fmtUint(uint64(t.Error)) + "\x00" +
		fmtUint(uint64(t.Underlying)) + "\x00" + fmtUint(uint64(t.Element)) + "\x00" + t.Length + "\x00" +
		fmtUint(uint64(t.BitWidth)) + "\x00" + boolKey(t.Signed) + boolKey(t.TargetSize) + boolKey(t.Mutable)
	for _, argument := range t.TypeArgs {
		key += "\x00" + fmtUint(uint64(argument))
	}
	return key
}

func fmtUint(value uint64) string {
	if value == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for value > 0 {
		i--
		b[i] = byte('0' + value%10)
		value /= 10
	}
	return string(b[i:])
}
func boolKey(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

type Module struct {
	Version     uint32
	Identity    string
	SourceFiles []string
	Types       *TypeTable
	Functions   []*Function
	Enums       []EnumDefinition
	Unions      []UnionDefinition
	Structs     []StructDefinition
	// Registers is the module's register-definition table (MD-077 § 10(1)).
	Registers []RegisterDefinition
	// HardwareBindings are the register.hw.bind roots of the module's
	// hardware register bindings (MD-077 §§ 12, 19(5); hardware_bindings.go).
	HardwareBindings []HardwareBinding
	// DestructionPlans are the type-level destruction plans own.* operations
	// reference (P17 §§ 20–21, 57; ownership_ops.go).
	DestructionPlans []DestructionPlanRecord
	// Statics are the module's static-duration storage locations
	// (semantic_ir.md § 28), in identity order.
	Statics []Static
	// PointerWidthBits is the selected CompilationPlan's pointer width the
	// module was analyzed for, or zero without a plan; plan-specific
	// conversion proofs must match it (MD-104).
	PointerWidthBits uint16
	// BoundedMemory carries the frozen plan proof policy (target_profiles.md §41B).
	BoundedMemory layout.BoundedMemoryFacts `json:",omitzero"`
	// Ownership carries the frozen ownership bookkeeping policy
	// (target_profiles.md §41C).
	Ownership layout.OwnershipBookkeepingFacts `json:",omitzero"`
	// StringLiterals are the module's distinct static string literal
	// payloads (P23 StringLiteralPlan; string_facts.go).
	StringLiterals []StringLiteralPlan `json:",omitempty"`
	// LayoutPlan and Layouts are the plan-scoped layout analysis table
	// (P24-31; layout_refs.go): one immutable record per semantic type the
	// module materializes, copied from Sema's resolver under LayoutPlan.
	LayoutPlan *layout.CompilationPlanLayoutKey `json:",omitempty"`
	Layouts    []LayoutRecord                   `json:",omitempty"`
	// CallABIs is the read-only call ABI table of the same plan
	// (P25-28; call_abi.go): one record per function.
	CallABIs []CallABIRecord `json:",omitempty"`
	// Interfaces and InterfaceTables are the dispatch shapes and tables of the
	// module's borrowed interface views (interface_views.go).
	Interfaces      []*InterfaceDefinition `json:",omitempty"`
	InterfaceTables []*InterfaceTable      `json:",omitempty"`
}

// ConversionProof is the Sema-established exactness contract carried by
// numeric.convert-exact and enum.to-integer (semantic_ir.md § 124, MD-104):
// its basis, and the plan width when the proof depends on target-sized types
// (zero: valid on every supported plan).
type ConversionProof struct {
	Basis                string
	PlanPointerWidthBits uint16
}

type Function struct {
	// DefaultFactory is a compiler-only, allocation-free fresh element constructor (MD-136).
	DefaultFactory bool `json:",omitempty"`
	// StaticTeardown is the compiler-only function that normal shutdown calls
	// after the entry returned; it alone destroys static storage (static.md § 20).
	StaticTeardown bool `json:",omitempty"`
	// RequiresAllocationContext is the resolved P19 callable requirement;
	// it is separate from MayAllocate and does not change the source type.
	RequiresAllocationContext bool
	// MayAllocate is Sema's canonical allocation knowledge of the callable
	// (allocation-free, may-allocate or unknown; empty when unrepresented),
	// the P19 § 130 compile-time summary, not a runtime value.
	MayAllocate string
	// NoAlloc retains the effective source guarantee verified by Sema, including
	// implied guarantees and trusted foreign declarations (P19 §62).
	NoAlloc bool `json:",omitempty"`
	// ArenaDemand is the P19 § 130 byte demand summary of each Arena domain
	// the callable creates (compile-time metadata only).
	ArenaDemand []ArenaDemandFacts

	ID         FunctionID
	Name       string
	LinkName   string
	Parameters []Parameter
	ReturnType TypeID
	// Unsafe requires caller authorization, independently of observed effects
	// and verified guarantees (NoPanic, MayAllocate and allocation context).
	// It never waives effects or supplies an implicit guarantee.
	// Rules: rules/memory/unsafe.md — §§15-18; semantic_ir.md — §52(5)-(6).
	Unsafe bool
	Extern bool
	// Imported marks a declaration of a Sec function defined in another
	// module: it carries the signature and identity the call needs and no
	// body; the defining module's own Semantic IR holds the definition
	// (semantic_ir.md § 5(1); linking.md § 15).
	Imported bool
	// DefiningModule is the module identity whose Semantic IR defines an
	// imported declaration; empty otherwise.
	DefiningModule string
	ABI            string
	// CVariadic marks a foreign declaration with a bare final `...`; its calls
	// may have more operands than it has parameters.
	// Rules: rules/platform/ffi.md — §§ 26–27.
	CVariadic bool `json:",omitempty"`
	// CPointerCallee marks the declaration that stands for the callee of a
	// call through one C function-pointer type: its first parameter is the
	// pointer, and it has no symbol. CallbackOf names the callable a private
	// C callback bridge calls (c_function_pointers.go).
	CPointerCallee bool       `json:",omitempty"`
	CallbackOf     FunctionID `json:",omitempty"`
	// InterfaceSlot marks the body-less declaration a call through an
	// interface view names (interface_views.go).
	InterfaceSlot *InterfaceSlotFacts `json:",omitempty"`
	// InterfaceAdapterOf names the implementing function a compiler-made
	// table entry passes its arguments to without the slot's allocation
	// context.
	InterfaceAdapterOf FunctionID `json:",omitempty"`
	// InterfaceTextOf is the concrete type whose compiler-known text a
	// compiler-made table entry gives (interface_tostring.go).
	InterfaceTextOf TypeID `json:",omitempty"`
	// CallableSlot is the callable type whose calls name this body-less
	// declaration, and CallableAdapterOf the function a value's code address
	// stands for (function_values.go).
	CallableSlot      TypeID     `json:",omitempty"`
	CallableAdapterOf FunctionID `json:",omitempty"`
	// Captures counts the last parameters of a lambda body, which are its
	// captures.
	Captures int `json:",omitempty"`
	// CapturedState marks the captures that calls of the lambda change.
	CapturedState []bool `json:",omitempty"`
	// CallABI names the function's call ABI record; the source signature
	// above is never rewritten to it (package25 § 38).
	CallABI  CallABIRefID `json:",omitzero"`
	Entry    BlockID
	Blocks   []*Block
	Storages []Storage
	Matches  []MatchRecord
	Loops    []LoopRecord
	// BlockExpressions are the local result continuations of the
	// function's block expressions (grammar.md § 67A).
	BlockExpressions []BlockExpressionRecord
	// UnsafeScopes are the lexical unsafe regions of the body: unsafe
	// statements and unsafe block expressions.
	UnsafeScopes []UnsafeScope `json:",omitempty"`
	// NoPanic records Sema's verified @noPanic guarantee (written or implied)
	// so later stages need not re-derive it; NoPanicSource names its origin.
	NoPanic       bool
	NoPanicSource string
	// ReturnOrigins is the returned-reference origin summary of a function
	// whose result is a direct reference: the finite set of external roots
	// and projection paths the result may refer to (package15.md § 62).
	ReturnOrigins []ReturnOrigin
	// ReturnsArenaReference reports that the success value of the returned
	// Result is a dynamic-epoch reference into an Arena the caller lends, so
	// caller and callee agree on its representation in every module.
	// Rules: rules/memory/layout.md — § 22(6); rules/compiler/semantic_ir.md — § 5(1).
	ReturnsArenaReference bool `json:",omitempty"`
	// StringValues and StringOperations are the P23 StringValueFacts of
	// every string value and the ResolvedStringOperationPlan of every string
	// value operation (string_facts.go).
	StringValues     []StringValueFacts            `json:",omitempty"`
	StringOperations []ResolvedStringOperationPlan `json:",omitempty"`
	// TypePack is set on one concrete specialization of a type-pack callable.
	TypePack *TypePackFacts
	// Specialization is set on one concrete specialization of a generic
	// template: its template and concrete scalar generic arguments.
	Specialization *SpecializationFacts
	// SpecializationOrigin is set on every concrete specialization, also one
	// of a type pack alone.
	SpecializationOrigin *SpecializationOrigin
	// Test marks a source test body built as a test entry: its explicit
	// identity and invocation-local failure state (testing.md § 33.1). Only a
	// test compilation builds test entries; nothing derives them from names.
	Test *TestEntry
	// Subtest marks the body of a testing.Run built as its own internal
	// function (testing.md § 22.4).
	Subtest  *SubtestEntry
	Location Location
	// deferCaptureBorrows maps a defer body's capture parameter to the
	// borrow of the reference whose referent the enclosing function
	// dereferenced into it; verification only (cleanup_ops.go).
	deferCaptureBorrows map[ValueID]uint32
	// recordsTest marks the isolated body of a defer of an invocation that
	// receives its failure state, where test events may occur.
	recordsTest bool
}

// SpecializationFacts identify one demand-driven concrete instantiation of a
// generic template (monomorphization.md §§ 4, 9.1). A type pack's sequence is
// in TypePackFacts instead.
type SpecializationFacts struct {
	// Identity is the canonical Sema identity of a method-local specialization.
	// Rules: rules/compiler/semantic_ir.md — §75(2–5).
	Identity  string
	Template  string
	Arguments []SpecializationArgument
}

// SpecializationOrigin is the source provenance of one specialization: its
// source-level name, the template's declaration, the constraints its arguments
// were checked against, and every distinct call that demanded it. A requester
// is empty when the demand comes from no function body.
// Rules: rules/compiler/generics_lowering.md — § 7;
// rules/compiler/monomorphization.md — §§ 7.2, 20.1, 20.8.
type SpecializationOrigin struct {
	Name        string
	Declaration Location
	Constraints []SpecializationConstraint
	Requests    []SpecializationRequest
}

// SpecializationConstraint is one satisfied interface constraint, with the
// concrete arguments of the interface.
type SpecializationConstraint struct {
	Parameter string
	Interface string
}

// SpecializationRequest is one source operation that demands a specialization.
type SpecializationRequest struct {
	Requester FunctionID
	Location  Location
}

// SpecializationArgument is one scalar generic parameter and its concrete type.
type SpecializationArgument struct {
	Name string
	Type TypeID
}

// TypePackFacts are the semantic_ir.md § 27A facts of one specialization: the
// generic parameter, its ordered types (whose count is the exact pack length)
// and the expanded parameter positions. The pack is compile-time metadata; each
// position is an ordinary concrete parameter, never a runtime container.
type TypePackFacts struct {
	Parameter string
	Types     []TypeID
	// FixedCount is the number of IR parameters before the first pack position,
	// including an explicit instance receiver (semantic_ir.md §§27A,60(3)).
	FixedCount int
	Positions  []TypePackPosition
}

// PackForwardFacts record where the operands of a call expanding the enclosing
// specialization's pack come from (semantic_ir.md § 27A(1),(7)). Positions has
// one entry per operand: the pack position it reads, or -1 for an ordinary
// argument. Consuming marks the whole-pack transfer `<-values...`.
type PackForwardFacts struct {
	Parameter string
	Consuming bool
	Positions []int
}

// TypePackMode is the receiving mode of one expanded pack position.
type TypePackMode string

const (
	TypePackOwned   TypePackMode = "owned"
	TypePackShared  TypePackMode = "shared"
	TypePackMutable TypePackMode = "mutable"
)

// TypePackPosition is one expanded pack parameter with its mode and source
// position in the template signature.
type TypePackPosition struct {
	Mode     TypePackMode
	Location Location
}

// ReturnOriginKind names the external root of a returned reference.
type ReturnOriginKind string

const (
	ReturnOriginParameter ReturnOriginKind = "parameter"
	ReturnOriginReceiver  ReturnOriginKind = "receiver"
	ReturnOriginStatic    ReturnOriginKind = "static"
)

// ReturnOriginStepKind is one projection below a returned reference's root.
type ReturnOriginStepKind string

const (
	ReturnOriginField   ReturnOriginStepKind = "field"
	ReturnOriginElement ReturnOriginStepKind = "element"
	ReturnOriginSlice   ReturnOriginStepKind = "slice"
	// ReturnOriginDeref goes from a stored reference, slice or view to what it
	// refers to; the storage that holds it is not the origin.
	ReturnOriginDeref ReturnOriginStepKind = "deref"
)

// ReturnOriginStep is a stored-field projection (by P13 field identity) or a
// fixed-array element projection (constant Index, or nil for a dynamic one),
// or an exact/unknown slice interval (semantic_ir.md §45(12a), MD-115).
type ReturnOriginStep struct {
	Kind  ReturnOriginStepKind
	Field StructFieldID
	Index *big.Int
	// MD-115 §5: a slice step is either exact (both bounds) or unknown
	// (UnknownRange and neither bound). Integers are detached on transport.
	Start, EndExclusive *big.Int
	UnknownRange        bool
}

// ReturnOrigin is one possible origin of a returned reference: a parameter
// by position or the receiver, and the projection path below its referent.
// Source names are never the identity.
type ReturnOrigin struct {
	Kind      ReturnOriginKind
	Parameter int
	// Static is the module static of a static origin.
	Static StaticID
	Path   []ReturnOriginStep
}

type MatchID uint32

// LoopID identifies one source loop inside its function.
type LoopID uint32

// BlockExpressionID identifies one block expression inside its function.
type BlockExpressionID uint32

// BlockExpressionRecord is the local result continuation of one block
// expression, distinct from callable return and spawn completion: its merge
// block takes the result as its only parameter, and every result edge is an
// unconditional branch carrying BlockExpressionID with exactly one argument,
// emitted after the cleanup of the scopes it leaves. Unsafe records the
// unsafe form, whose authorization provenance stays on the body's operations.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/foundations/grammar.md — § 67A(4)–(6)
type BlockExpressionRecord struct {
	ID         BlockExpressionID
	MergeBlock BlockID
	ResultType TypeID
	Unsafe     bool
	// UnsafeMarker names the UnsafeScope of the unsafe form.
	UnsafeMarker *Location `json:",omitempty"`
	Location     Location
}

// UnsafeScope is one lexical unsafe region: its `unsafe` marker, which the
// operations it authorizes name, and the closing brace that ends it.
//
// Rules:
//   - rules/memory/unsafe.md — § 4
//   - rules/compiler/semantic_ir.md — § 47(3)
type UnsafeScope struct {
	Marker Location
	End    Location
}

// LoopKind distinguishes loop forms only as far as their semantics differ.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 65(2), § 67(4)
type LoopKind string

const (
	LoopWhile LoopKind = "while"
	// LoopForInfinite is `for { }` (semantic_ir.md § 65(2)).
	LoopForInfinite LoopKind = "for-infinite"
	// LoopForRange is numeric range iteration (semantic_ir.md § 65(2)).
	LoopForRange LoopKind = "for-range"
)

// LoopEdge classifies a control transfer that belongs to a loop's CFG.
type LoopEdge string

const (
	// LoopEdgeEnter transfers from the code before the loop to its condition.
	LoopEdgeEnter LoopEdge = "enter"
	// LoopEdgeCondition is the condition test that selects body or exit.
	LoopEdgeCondition LoopEdge = "condition"
	// LoopEdgeBack is the normal end of the body returning to the condition.
	LoopEdgeBack LoopEdge = "back"
	// LoopEdgeContinue is a source `continue` returning to the condition.
	LoopEdgeContinue LoopEdge = "continue"
	// LoopEdgeBreak is a source `break` leaving the loop.
	LoopEdgeBreak LoopEdge = "break"
	// LoopEdgeExhausted leaves the exhausted block of an iterator loop.
	LoopEdgeExhausted LoopEdge = "exhausted"
)

// LoopRecord makes the regions of one loop explicit: its condition block
// (which is also the continue target), body entry, and exit (the break
// target). Exit is zero when Sema proved the loop non-continuing. Loop-carried
// state lives in mutable local storage, so no loop block takes parameters.
// Cleanup edges are empty while only trivially destructible storage is
// admitted.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 66(1)–(2) "Loop CFG", § 67(4)
//   - rules/control-flow/flowcontrol_while.md — §§ 19–20, § 29 "CFG requirements"
type LoopRecord struct {
	ID             LoopID
	Kind           LoopKind
	ConditionBlock BlockID
	BodyBlock      BlockID
	ExitBlock      BlockID
	// ExhaustedBlock is where the condition leaves an iterator loop whose
	// last, empty Option still needs its terminal ownership action. It leads
	// only to ExitBlock and is zero for every other loop.
	ExhaustedBlock BlockID
	ConditionKnown bool
	ConditionValue bool
	ContinuesAfter bool
	Location       Location
}

type MatchRecord struct {
	// SubjectStorage names the single possibly-empty subject Place. Subject is
	// absent in this form; initialized views belong to individual variant arms.
	// Rules: rules/control-flow/flowcontrol_match.md §§3,11; semantic_ir.md §69.
	SubjectStorage StorageID
	ID             MatchID
	Subject        ValueID
	SubjectType    TypeID
	ResultType     TypeID
	ValueContext   bool
	Exhaustive     bool
	Arms           []MatchArmRecord
	MergeBlock     BlockID
	Location       Location
	// ProvenActive is Sema's soundly proven reachable subset of a union
	// subject (MD-042), distinct from the declared variant domain and from
	// source-order arm coverage; nil without a proof (semantic_ir.md § 71(6)).
	ProvenActive *MatchVariantProof
}

// MatchVariantProof is one proven active union variant with its provenance:
// the immutable binding, the proof basis (construction or state-test) and
// the source location that established it.
type MatchVariantProof struct {
	Variant  UnionVariantIndex
	Binding  string
	Basis    string
	Location Location
}

type MatchArmRecord struct {
	// Initialization proves the source Place initialized before Subject is read.
	// Subject is absent on empty/catch-all arms, which do not inspect a value.
	Initialization *MatchInitializationCFG
	Subject        ValueID
	SourceIndex    int
	PatternKind    string
	PatternBlock   BlockID
	GuardBlock     BlockID
	BodyBlock      BlockID
	VariantIndex   UnionVariantIndex
	EnumValue      *big.Int
	Guarded        bool
	Flow           string
	Location       Location
	// ProvenInactive marks a legal arm excluded by the match's ProvenActive
	// proof; it keeps its lowered body and ownership facts.
	ProvenInactive bool
}

type Parameter struct {
	// HiddenAllocationContext marks the first compiler-only P19 input.
	HiddenAllocationContext bool

	Name     string
	Value    Value
	Location Location
	// Reference is the callee-side safe-reference facts of a direct ref or
	// slice parameter (package15.md §59; package16.md §§31,44,64).
	// It is nil for other parameters.
	Reference *ReferenceMetadata
	// Consuming marks a forced-consuming `->` parameter: the callee owns the
	// argument whatever the body does with it, also when its type is trivial
	// and the call's action a copy (functions.md §§ 9-10, 18).
	Consuming bool `json:",omitempty"`
}
type Value struct {
	ID        ValueID
	Type      TypeID
	Ownership OwnershipClass
	Location  Location
}
type Block struct {
	ID         BlockID
	Parameters []Value
	Operations []Operation
}

type StorageClass string

const StorageLocalAutomatic StorageClass = "local-automatic"

type Storage struct {
	ID       StorageID
	Name     string
	Type     TypeID
	Mutable  bool
	Class    StorageClass
	Location Location
	// AddressTaken marks reference-dependent storage that a P15 Place root
	// addresses; P5 trivial-core lowering must not erase it before the P15
	// representation boundary is discharged.
	AddressTaken bool
	// DeferInstance marks loop storage a defer reads: each declaration is a
	// new instance that lives until the defer registered in its iteration has
	// run (defer.md §§ 8, 13). Its physical storage is a lowering concern.
	DeferInstance bool
	// Staged marks the storage of a field an init sets later; Sema proved it
	// set before every read and before completion (impl.md §§ 15.5, 18).
	Staged bool `json:",omitzero"`
	// Layout is the layout record of the storage type (P24-31).
	Layout LayoutRefID `json:",omitzero"`
}

type OpKind string

const (
	OpConstInt       OpKind = "const.int"
	OpConstBool      OpKind = "const.bool"
	OpConstString    OpKind = "const.string"
	OpConstDecimal   OpKind = "const.decimal"
	OpConstFloat     OpKind = "const.float"
	OpReturn         OpKind = "return"
	OpStorageDeclare OpKind = "storage.declare"
	OpStorageInit    OpKind = "storage.init"
	OpStorageLoad    OpKind = "storage.load"
	OpStorageStore   OpKind = "storage.store"
	OpDirectCall     OpKind = "call.direct"
	OpForeignCall    OpKind = "call.foreign"
	// OpVarArgPromote applies the C default argument promotion Sema chose for
	// one extra argument of a C variadic call.
	// Rules: rules/platform/ffi.md — § 27; package25 § 22.
	OpVarArgPromote OpKind = "abi.vararg-promote"
	OpBranch        OpKind = "branch"
	OpCondBranch    OpKind = "conditional-branch"
	OpUnreachable   OpKind = "unreachable"
	OpIntUnaryPlus  OpKind = "int.unary-plus"
	OpIntNegChecked OpKind = "int.neg-checked"
	OpIntBitNot     OpKind = "int.bit-not"
	// OpNumericConvertExact is P20's NumericConvertExactOp, admitted early for
	// built-in integer conversions Sema proved exact (MD-104).
	OpNumericConvertExact OpKind = "numeric.convert-exact"
	// OpFloatToBool is P20's FloatToBoolOp: the explicit, infallible
	// float-to-bool conversion, false only for ±0 (package20.md § 55).
	OpFloatToBool OpKind = "float.to-bool"
	// OpNamedConvert changes only the nominal identity of an integer value
	// between a named type and its carrier or another named type over the same
	// carrier (semantic_ir.md §§ 7(4), 59(2)); it needs no runtime check.
	OpNamedConvert     OpKind = "named.convert"
	OpIntBinaryChecked OpKind = "int.binary-checked"
	OpIntBitwise       OpKind = "int.bitwise"
	// OpIntBitExtract is `bit[N](value)`: the unsigned value of the N
	// (Operation.Integer) low bits of an integer, byte or char operand.
	OpIntBitExtract                   OpKind = "int.bit-extract"
	OpIntShiftChecked                 OpKind = "int.shift-checked"
	OpIntCompare                      OpKind = "int.compare"
	OpArithmeticFailure               OpKind = "fail.arithmetic"
	OpArithmeticFailureReasonConstant OpKind = "arithmetic-failure-reason.constant"
	OpArithmeticErrorFromReason       OpKind = "arithmetic-error.from-reason"
	OpResultOk                        OpKind = "result.ok"
	OpResultErr                       OpKind = "result.err"
	OpResultIsErr                     OpKind = "result.is-err"
	OpResultUnwrapOk                  OpKind = "result.unwrap-ok"
	OpResultUnwrapErr                 OpKind = "result.unwrap-err"
	OpCoreErrorIsVariant              OpKind = "core-error.is-variant"
	OpEnumConstant                    OpKind = "enum.constant"
	OpEnumFromInteger                 OpKind = "enum.from-integer"
	// OpEnumIsDeclared tests whether an integer of the enum's own carrier is
	// a declared value of the closed enum EnumType (enums.md § 12.3).
	OpEnumIsDeclared OpKind = "enum.is-declared"
	OpEnumToInteger  OpKind = "enum.to-integer"
	OpEnumCompare    OpKind = "enum.compare"
	// OpEnumFromString admits a string proven to be a declared value of a
	// string-backed enum, by a constant case, a dominating is-declared test
	// or the values Sema proved possible (ProvenStrings); OpEnumToString is its declared string value.
	OpEnumFromString     OpKind = "enum.from-string"
	OpEnumToString       OpKind = "enum.to-string"
	OpUnionConstruct     OpKind = "union.construct"
	OpUnionIsVariant     OpKind = "union.is-variant"
	OpUnionUnwrapPayload OpKind = "union.unwrap-payload"
	OpUnionUnwrapField   OpKind = "union.unwrap-field"
	OpStructConstruct    OpKind = "struct.construct"
	// OpForeignUnionConstruct builds a C union from its member StructField;
	// the bytes that member does not cover are zero.
	OpForeignUnionConstruct OpKind = "foreign-union.construct"
	OpStructSpreadFields    OpKind = "struct.spread-fields"
	OpStructExtractField    OpKind = "struct.extract-field"
	OpStructReplaceField    OpKind = "struct.replace-field"
	OpRegisterValueExtract  OpKind = "register.value.extract"
	OpRegisterValueUpdate   OpKind = "register.value.update"
	OpArrayConstruct        OpKind = "array.construct"
	OpArrayDefault          OpKind = "array.default"
	OpArrayDefaultEach      OpKind = "array.default-each"
	// OpArrayFill constructs a fixed array whose every element is a trivial
	// copy of its one operand (contextual fill(value)).
	OpArrayFill          OpKind = "array.fill"
	OpArrayLength        OpKind = "array.len"
	OpArrayIndexInBounds OpKind = "array.index-in-bounds"
	OpArrayExtract       OpKind = "array.extract"
	OpArrayReplace       OpKind = "array.replace"
	OpBoundsFailure      OpKind = "fail.bounds"
	OpBoolNot            OpKind = "bool.not"
	// OpPanic is the explicit, non-returning panic of an explicit panic
	// statement, a failed assertion, or a reached checked unreachable. It
	// carries the registered panic reason, the static message when the
	// source wrote one, and its source location as provenance
	// (rules/compiler/semantic_ir.md §§ 55–57).
	OpPanic OpKind = "panic"
	// OpDiscardValue is the explicit terminal ownership action of a
	// validated discard: an explicit `discard` of an expression or binding,
	// or the implicit discard of an ordinary call result used as a statement
	// (rules/control-flow/discard.md §§ 3, 5, 9–10, 36).
	OpDiscardValue OpKind = "discard.value"
)

// DiscardProvenance distinguishes the source of a discard
// (discard.md § 36).
type DiscardProvenance string

const (
	DiscardExplicit           DiscardProvenance = "explicit"
	DiscardImplicitCallResult DiscardProvenance = "implicit-call-result"
	DiscardCompilerTemporary  DiscardProvenance = "compiler-temporary"
)

type IntegerCheckedBinaryKind string

const (
	IntegerCheckedAdd       IntegerCheckedBinaryKind = "add"
	IntegerCheckedSubtract  IntegerCheckedBinaryKind = "subtract"
	IntegerCheckedMultiply  IntegerCheckedBinaryKind = "multiply"
	IntegerCheckedDivide    IntegerCheckedBinaryKind = "divide"
	IntegerCheckedRemainder IntegerCheckedBinaryKind = "remainder"
)

type IntegerBitwiseKind string

const (
	IntegerBitwiseAnd IntegerBitwiseKind = "and"
	IntegerBitwiseOr  IntegerBitwiseKind = "or"
	IntegerBitwiseXor IntegerBitwiseKind = "xor"
)

type IntegerShiftKind string

const (
	IntegerShiftLeftUnsigned  IntegerShiftKind = "left_unsigned"
	IntegerShiftLeftSigned    IntegerShiftKind = "left_signed"
	IntegerShiftRightUnsigned IntegerShiftKind = "right_unsigned"
	IntegerShiftRightSigned   IntegerShiftKind = "right_signed"
)

type IntegerComparePredicate string

const (
	IntegerCompareEQ IntegerComparePredicate = "eq"
	IntegerCompareNE IntegerComparePredicate = "ne"
	IntegerCompareLT IntegerComparePredicate = "lt"
	IntegerCompareLE IntegerComparePredicate = "le"
	IntegerCompareGT IntegerComparePredicate = "gt"
	IntegerCompareGE IntegerComparePredicate = "ge"
)

type ArithmeticFailureCategory string

const (
	ArithmeticFailureOverflow  ArithmeticFailureCategory = "overflow"
	ArithmeticFailureDivision  ArithmeticFailureCategory = "division"
	ArithmeticFailureRemainder ArithmeticFailureCategory = "remainder"
	ArithmeticFailureShift     ArithmeticFailureCategory = "shift"
)

type ArithmeticFailureReason string

const (
	ArithmeticFailureNone           ArithmeticFailureReason = "none"
	ArithmeticFailureReasonOverflow ArithmeticFailureReason = "overflow"
	ArithmeticFailureDivisionByZero ArithmeticFailureReason = "division-by-zero"
	ArithmeticFailureInvalidShift   ArithmeticFailureReason = "invalid-shift"
	// The decimal reasons of MD-067 § 7(3): no legal int32 scale, or more
	// exact digits than the coefficient holds.
	ArithmeticFailureScaleOverflow      ArithmeticFailureReason = "scale-overflow"
	ArithmeticFailurePrecisionExhausted ArithmeticFailureReason = "precision-exhausted"
)

type ArgumentAction string

const (
	ArgumentCopyTrivial ArgumentAction = "copy-trivial"
	// ArgumentSharedReference and ArgumentMutableReference pass a reference
	// value produced explicitly at the call site to a ref or ref mut
	// parameter (package 15 §§ 59-60).
	ArgumentSharedReference  ArgumentAction = "shared-reference"
	ArgumentMutableReference ArgumentAction = "mutable-reference"
	// ArgumentMove transfers an owned value needing destruction into an
	// owned by-value parameter: a moved owned local or a fresh temporary
	// (package17 § 67).
	ArgumentMove ArgumentAction = "move"
)

type UnionPayloadAction string

// The non-copying place.read modes.
const (
	PlaceReadObserve   = "observe"
	PlaceReadCandidate = "candidate"
	// PlaceReadHolder reads a dynamic-epoch reference holder a defer body
	// captured out of its Place when the body runs, so the body validates it
	// then and never at registration (defer.md §§ 9–11; P17-41).
	PlaceReadHolder = "holder"
)

const (
	UnionPayloadCopyTrivial UnionPayloadAction = "copy-trivial"
	// A fresh or just-moved owned payload becomes the union's own (P17-31).
	UnionPayloadConstructDirect UnionPayloadAction = "construct-direct"
	// An owned payload leaves the union on its proven variant path (P17-37).
	UnionPayloadMove UnionPayloadAction = "move"
)

type StructFieldOrigin string

const (
	StructOriginExplicit StructFieldOrigin = "explicit"
	StructOriginSpread   StructFieldOrigin = "spread"
	StructOriginDefault  StructFieldOrigin = "default"
)

type StructFieldAction string

const (
	StructActionConstructDirect StructFieldAction = "construct-direct"
	StructActionCopyTrivial     StructFieldAction = "copy-trivial"
	// StructActionObserve reads a field that owns something without taking it.
	StructActionObserve StructFieldAction = "observe"
	StructActionMove    StructFieldAction = "move"
)

type ArrayConstructSegmentKind string

const (
	ArraySegmentElement ArrayConstructSegmentKind = "element"
	ArraySegmentSpread  ArrayConstructSegmentKind = "spread"
	// ArraySegmentRange contributes its segment length of consecutive scalar
	// values starting at its operand, the constant lower bound
	// (rules/collections/collections.md § 5.6a). Sema guarantees the values
	// fit the element type and, for rune, avoid surrogate code points.
	ArraySegmentRange ArrayConstructSegmentKind = "range"
)

type ArrayTransferAction string

const (
	ArrayActionConstructDirect ArrayTransferAction = "construct-direct"
	ArrayActionCopyTrivial     ArrayTransferAction = "copy-trivial"
	ArrayActionMove            ArrayTransferAction = "move"
	// ArrayActionObserve reads an element that owns something without taking it.
	ArrayActionObserve       ArrayTransferAction = "observe"
	ArrayActionBorrowShared  ArrayTransferAction = "borrow-shared"
	ArrayActionBorrowMutable ArrayTransferAction = "borrow-mutable"
)

// ArrayIndexCheckKind and ArrayIndexProofKind preserve the compiler-owned
// safety decision required by SEC-MLIR Package 14 sections 31-41. Semantic IR
// consumers must not reconstruct range proofs from source syntax or CFG shape.
type ArrayIndexCheckKind string

const (
	ArrayIndexProvenSafe   ArrayIndexCheckKind = "proven-safe"
	ArrayIndexRuntimeCheck ArrayIndexCheckKind = "runtime-check"
)

type ArrayIndexProofKind string

const (
	ArrayIndexProofConstant ArrayIndexProofKind = "constant"
	ArrayIndexProofRange    ArrayIndexProofKind = "range"
	ArrayIndexProofBranch   ArrayIndexProofKind = "branch"
	ArrayIndexProofContract ArrayIndexProofKind = "contract"
	ArrayIndexProofAnalysis ArrayIndexProofKind = "analysis"
	ArrayIndexProofGuarded  ArrayIndexProofKind = "guarded"
)

type TryHandlerKind string

const (
	TryHandlerOK          TryHandlerKind = "ok"
	TryHandlerErrVariant  TryHandlerKind = "err-variant"
	TryHandlerErrCatchAll TryHandlerKind = "err-catch-all"
	TryHandlerMerge       TryHandlerKind = "merge"
	// TryHandlerResidual marks the return that propagates failures a
	// partial handler set leaves unmatched (rules/errors/errorhandling.md §16).
	TryHandlerResidual TryHandlerKind = "residual"
	// TryHandlerNone marks a None handler of a try over Option[T]; absence is
	// the only alternate state, so it is not an Err handler and keeps the
	// Option carrier kind distinct (rules/errors/errorhandling.md §§10.2, 35).
	TryHandlerNone TryHandlerKind = "none"
)

type DecimalConstant struct {
	Coefficient *big.Int
	Scale       int32
	Lexeme      string
}
type BranchTarget struct {
	Block     BlockID
	Arguments []ValueID
}
type Operation struct {
	// AllocationContext explicitly selects/forwards a P19 SSA capability.
	AllocationContext *AllocationContextFacts
	// StringMaterialization retains the canonical maximal concat's segment
	// categories and source-selected failure mode (semantic_ir.md §17(6)).
	StringMaterialization *StringMaterializationFacts
	// InlineAsm is the source contract of an OpInlineAsm (inline_assembly.md).
	InlineAsm *InlineAsmFacts

	Kind     OpKind
	Location Location
	// EnumType is the closed enum an OpEnumIsDeclared tests.
	EnumType TypeID `json:",omitzero"`
	// ProvenStrings lists every value the text of an enum.from-string can
	// have, each a declared value of the enum (enums.md § 12.6).
	ProvenStrings []string `json:",omitempty"`
	// Layout is the layout record of the result of a layout-sensitive
	// construction, descriptor creation, copy or move (P24-31).
	Layout      LayoutRefID `json:",omitzero"`
	Results     []Value
	Operands    []ValueID
	Integer     *big.Int
	Bool        *bool
	String      string
	Decimal     *DecimalConstant
	FloatLexeme string
	// Float is const.float's canonical binary payload (package20.md § 18).
	Float *FloatConstant
	// FloatSemantics retains strict P20 policies and the resolved scalar origin.
	FloatSemantics FloatSemantics
	// UnitMetadata is the provenance of a constant folded from a unit
	// metadata read (MD-062 § 12(7); unit_metadata.go).
	UnitMetadata *UnitMetadataFacts
	// UnitDimension is the canonical dimension of unit-dimension.constant.
	UnitDimension *UnitDimensionFacts
	// FloatBinary is the kind of float.binary.
	FloatBinary FloatBinaryKind
	// FloatCore is the kind of float.classify, float.round or float.property
	// (package20.md §§ 66–68).
	FloatCore string
	Storage   StorageID
	Static    StaticID
	Callee    FunctionID
	// CallABI names the callee's call ABI record on a call (P25-28).
	CallABI CallABIRefID `json:",omitzero"`
	// PreservedArenas lists the operands of a direct call that lend the callee
	// an Arena it is proven not to reset, in ascending order.
	// Rules: rules/memory/reference_model.md — § 45(6).
	PreservedArenas []int `json:",omitempty"`
	// InterfaceTable is the dispatch table of an interface.view, and
	// InterfacePath the parent indexes an interface.upcast follows.
	InterfaceTable InterfaceTableID `json:",omitzero"`
	InterfacePath  []int            `json:",omitempty"`
	// CaptureModes says how a callable.closure took each operand, and
	// CaptureOffsets where the environment holds it. CaptureIndex is the
	// capture a callable.capture reads (function_captures.go).
	CaptureModes   []string `json:",omitempty"`
	CaptureOffsets []int    `json:",omitempty"`
	CaptureIndex   int      `json:",omitempty"`
	// CaptureFrame is set on both when the environment lies in the frame that
	// makes the closure and not in the value. CaptureInPlace marks a read that
	// yields a mutable reference to the capture.
	CaptureFrame   *CaptureFrame `json:",omitempty"`
	CaptureInPlace bool          `json:",omitempty"`
	// Property marks a call.direct as a property accessor operation
	// (semantic_ir.md § 26; property_ops.go).
	Property *PropertyFacts
	// ConversionProof is required on numeric.convert-exact and
	// enum.to-integer (MD-104).
	ConversionProof *ConversionProof
	// Promotion names the C default argument promotion of abi.vararg-promote.
	// VarArg is that argument's position in the call.
	Promotion string `json:",omitempty"`
	VarArg    int    `json:",omitempty"`
	// ConversionFailure is the ConversionError variant of a
	// numeric.convert-checked failure edge (package20.md § 72).
	ConversionFailure string
	// ConversionFailures are, for a checked P20 float conversion, the
	// possible ConversionError variants in priority order (NonFinite,
	// OutOfRange, PrecisionLoss); results 2.. are their mutually exclusive
	// reason flags, so failed holds exactly when one reason does
	// (package20.md §§ 41, 56, 71).
	ConversionFailures []string
	// RoundingMode is the decimal.to-integer rounding kind (nearest-even,
	// nearest-away, truncate, away-from-zero, ceiling, floor; units.md § 30).
	RoundingMode string
	// UnitConversion is the explicit unit conversion plan of unit.convert
	// and unit.to-integer (semantic_ir.md § 20(5)-(6)).
	UnitConversion *UnitConversionFacts `json:",omitempty"`
	// SliceRange retains original endpoint types and range proof provenance.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§35,78–79.
	SliceRange *SliceRangeMetadata
	// Slice retains resolved value provenance without selecting a descriptor.
	// Rules: rules/compiler/semantic_ir.md — §126.2–4,26.
	Slice *SliceFacts
	// Ownership carries the resolved facts of an own.* operation (P17
	// §§ 48–58; ownership_ops.go).
	Ownership *OwnershipFacts
	// Volatile retains physical access identity separately from value transfers.
	// Rules: rules/memory/copy_move.md §19; rules/platform/volatile.md §§9–11.
	Volatile *VolatileAccessFacts
	// Cleanup carries the identities of a cleanup.* operation, and Region the
	// body of cleanup.defer-register (P17-33; cleanup_ops.go).
	Cleanup *CleanupFacts
	Region  *Region
	// TestEvent carries the logical event of a test.event operation.
	TestEvent *TestEventFacts
	// UnsafeAuthorization is the source position of a call's direct
	// `unsafe` prefix (MD-079); nil when the call carries no prefix.
	UnsafeAuthorization *Location
	ArgumentActions     []ArgumentAction
	PackForward         *PackForwardFacts
	Successors          []BranchTarget
	IntegerBinary       IntegerCheckedBinaryKind
	// DecimalOperation carries the MD-066 plan of a decimal operator.
	DecimalOperation *DecimalOperationFacts
	IntegerBitwise   IntegerBitwiseKind
	IntegerShift     IntegerShiftKind
	IntegerCompare   IntegerComparePredicate
	FailureCategory  ArithmeticFailureCategory
	FailureReason    ArithmeticFailureReason
	Variant          string
	EnumCase         EnumCaseID
	UnionVariant     UnionVariantIndex
	UnionField       string
	UnionFields      []string
	PayloadActions   []UnionPayloadAction
	StructField      StructFieldID
	StructOrigins    []StructFieldOrigin
	// DefaultOrigin marks a compiler-synthesized default value and
	// Initialization a declaration's explicit or default initializer
	// (initialization_origin.go).
	DefaultOrigin  *DefaultOrigin
	Initialization InitializationKind
	StructActions  []StructFieldAction
	// RegisterField and RegisterWrite carry a register.value.* field step
	// and, for an update, the Sema proof that the value fits (MD-077 § 10(1)).
	RegisterField RegisterFieldID
	RegisterWrite RegisterWriteProof
	// HardwareBinding and HardwareRequest carry a register.hw.* operation's
	// binding root and logical request (MD-077 §§ 9–10; hardware_operations.go).
	HardwareBinding HardwareBindingID
	HardwareRequest *HardwareRequest
	// RegisterConversion carries a register.value.fits-bits / from-bits /
	// to-bits destination, proof and interpretation (MD-110 § 7).
	RegisterConversion  *RegisterConversionFacts
	ArrayElementType    TypeID
	ArrayLength         string
	ArraySegmentKinds   []ArrayConstructSegmentKind
	ArraySegmentLengths []string
	ArrayActions        []ArrayTransferAction
	ArrayIndexSigned    bool
	ArrayCheckKind      ArrayIndexCheckKind
	ArrayProofKind      ArrayIndexProofKind
	ArrayGuard          ValueID
	// VariantGuard names the union.is-variant predicate whose true edge
	// proves the active variant of a place.union-payload (P15-45).
	VariantGuard ValueID
	// PlaceReadMode marks a place.read of owned data that copies nothing:
	// PlaceReadObserve only answers an active-variant test, and
	// PlaceReadCandidate is the payload a match guard may inspect before the
	// arm commits its move (flowcontrol_match.md § 17). Empty is a trivial copy.
	PlaceReadMode  string
	ArrayOperation string
	// AtomicOrder is the established MemoryOrder of an atomic.fence.
	AtomicOrder string
	// Atomic carries the facts of an Atomic[T] object operation
	// (atomic_objects.go; semantic_ir.md § 123A).
	Atomic *AtomicObjectFacts
	// AtomicEvidence is the MD-095 capability evidence or open obligation of
	// an atomic object operation or fence, one per execution context
	// (atomic_evidence.go; semantic_ir.md § 123B).
	AtomicEvidence       []AtomicCapabilityEvidence
	TryHandlerKind       TryHandlerKind
	TryHandlerIndex      int
	TryHandlerExhaustive bool
	// TryHandlerGuarded marks a handler edge selected only after its where
	// guard held; it never covers its pattern (errorhandling.md §19).
	TryHandlerGuarded bool
	// TryResidualPropagates marks handler edges of a partial plan whose
	// unmatched failures leave through a TryHandlerResidual return.
	TryResidualPropagates bool
	Operator              string
	Synthesized           bool
	Reason                string
	MatchID               MatchID
	MatchArmIndex         int
	MatchStage            string
	MatchPatternKind      string
	LoopID                LoopID
	LoopEdge              LoopEdge
	// BlockExpressionID marks a result edge of a block expression.
	BlockExpressionID BlockExpressionID
	// PanicReasonID and PanicReason identify the registered panic reason of
	// an OpPanic; PanicMessage is its static literal message when
	// PanicHasMessage is set.
	// DiscardProvenance records an explicit origin on terminal value, Place or
	// borrow-holder actions; specialized ownership operations also expose their
	// existing origin/cause through TerminalDiscardProvenance. DiscardTrivial
	// classifies the consumed value of OpDiscardValue (discard.md §36).
	DiscardProvenance DiscardProvenance
	DiscardTrivial    bool
	PanicReasonID     uint16
	PanicReason       string
	PanicMessage      string
	PanicHasMessage   bool
	// Infallible marks a check of the compiler's own loop progression that no
	// execution fails: the loop performs it only for a position or a next value
	// it has already found to exist (flowcontrol_for.md § 29).
	Infallible bool
	// AssertCheck marks the conditional branch of an unproven assertion.
	AssertCheck bool
	// Place and Reference carry the P15 Place/direct-reference facts;
	// ReferenceGuard is the ref.is-valid result guarding a dynamic-epoch use
	// (place_reference.go).
	Place          *PlaceMetadata
	Reference      *ReferenceMetadata
	ReferenceGuard ValueID
	// Backing carries the P18 storage-transition and allocation facts of
	// dynamic-array growth and storage.* operations (dynamic_array_storage.go).
	Backing *BackingMetadata
	// Arena retains resolved P19 state, epoch and operation-plan facts.
	Arena *ArenaOperationFacts

	// DecimalIntegerOperand names the typed builtin integer operand (1 left,
	// 2 right) of a decimal.binary-checked or decimal.compare whose values
	// are not all exact in the coefficient: the operation widens it itself
	// and fails with PrecisionExhausted for a value with no exact
	// coefficient (operators.md § 17(9a), § 27.4(2)).
	DecimalIntegerOperand int `json:",omitempty"`

	// ContractCheck is the resolved predicate identity of a contract.check
	// (package22.md § 23, named-contracts amendment § 3).
	ContractCheck *ContractCheckPlan `json:",omitempty"`

	// ContractSequence is the ordered effective-contract sequence that a
	// named.construct-validated was checked against (amendment §§ 4-5).
	ContractSequence []ContractSequenceEntry `json:",omitempty"`

	// AssignmentCommit marks the named.construct-validated stored by a
	// constrained assignment (package22.md § 20).
	AssignmentCommit *CheckedNamedAssignmentCommitPlan `json:",omitempty"`
}

func (o Operation) IsTerminator() bool {
	return o.Kind == OpReturn || o.Kind == OpBranch || o.Kind == OpCondBranch || o.Kind == OpArithmeticFailure || o.Kind == OpBoundsFailure || o.Kind == OpUnreachable || o.Kind == OpPanic || o.Kind == OpReferenceGenerationFailure ||
		o.Kind == OpCleanupDeferYield
}
