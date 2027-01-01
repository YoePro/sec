package ast

import (
	"fmt"
	"math/big"
	"sec/internal/lexer"
	"strconv"
	"strings"
)

// Node is the base interface for all AST nodes.
type Node interface {
	TokenLiteral() string
}

// Statement represents a top-level or block-level instruction.
type Statement interface {
	Node
	statementNode()
}

// RecoveryInfo preserves the malformed source region represented by an
// invalid or incomplete AST node. Recovery metadata is syntax-only and must
// never be interpreted as valid program semantics.
type RecoveryInfo struct {
	DiagnosticID string
	Message      string
	Start        lexer.Token
	End          lexer.Token
	Skipped      int
	// Reported marks a node whose diagnostic the parser has already
	// emitted; later stages must not report its message again
	// (rules/compiler/parser_recovery.md — "Diagnostic deduplication").
	Reported bool
}

type InvalidStatement struct {
	Token    lexer.Token
	Message  string
	Recovery *RecoveryInfo
}

// InvalidDeclaration preserves a declaration-shaped source region that could
// not be completed. Keeping it distinct from InvalidStatement lets editor
// consumers retain the user's declaration intent without treating it as
// semantically valid.
type InvalidDeclaration struct {
	Token    lexer.Token
	Message  string
	Recovery *RecoveryInfo
}

func (id *InvalidDeclaration) statementNode() {}

func (id *InvalidDeclaration) TokenLiteral() string { return id.Token.Lexeme }

func (is *InvalidStatement) statementNode() {}

func (is *InvalidStatement) implMemberNode() {}

func (is *InvalidStatement) TokenLiteral() string {
	return is.Token.Lexeme
}

type DiscardStatement struct {
	Token lexer.Token
	Value Expression
	Name  *Identifier
}

func (ds *DiscardStatement) statementNode() {}

func (ds *DiscardStatement) TokenLiteral() string {
	return ds.Token.Lexeme
}

// AssertStatement represents an always-active invariant check with optional
// static diagnostic metadata.
//
// Rules:
//   - rules/errors/panic.md — § 15.1 "Canonical syntax"
//   - rules/errors/panic.md — § 15.4 "Messages"
type AssertStatement struct {
	Token     lexer.Token
	Condition Expression
	Message   *StringLiteral
}

func (as *AssertStatement) statementNode() {}

func (as *AssertStatement) TokenLiteral() string {
	return as.Token.Lexeme
}

// PanicStatement represents an explicit, non-returning panic with optional
// static diagnostic metadata.
//
// Rules:
//   - rules/errors/panic.md — § 17 "Explicit panic"
type PanicStatement struct {
	Token   lexer.Token
	Message *StringLiteral
}

func (ps *PanicStatement) statementNode() {}

func (ps *PanicStatement) TokenLiteral() string {
	return ps.Token.Lexeme
}

// UnreachableStatement represents Sec's checked, non-returning unreachable
// assertion. Reaching this statement is a defined panic, never optimizer
// undefined behavior.
//
// Rules:
//   - rules/errors/panic.md — § 16 "Checked unreachable"
type UnreachableStatement struct {
	Token lexer.Token
}

func (us *UnreachableStatement) statementNode() {}

func (us *UnreachableStatement) TokenLiteral() string {
	return us.Token.Lexeme
}

type DetachStatement struct {
	Token         lexer.Token
	Value         Expression
	DiscardResult bool
	// DiscardToken is the trailing `discard` keyword when DiscardResult.
	DiscardToken lexer.Token
}

func (ds *DetachStatement) statementNode() {}

func (ds *DetachStatement) TokenLiteral() string {
	return ds.Token.Lexeme
}

// JoinStatement is `join worker`: it waits for terminal thread completion
// and consumes the thread's one-shot join capability while preserving the
// Thread[T] handle (rules/concurrency/threads.md § 34).
type JoinStatement struct {
	Token lexer.Token
	Value Expression
}

func (js *JoinStatement) statementNode() {}

func (js *JoinStatement) TokenLiteral() string {
	return js.Token.Lexeme
}

func (js *JoinStatement) String() string {
	if js.Value == nil {
		return "join"
	}
	return "join " + js.Value.String()
}

type CancelStatement struct {
	Token lexer.Token
}

func (cs *CancelStatement) statementNode() {}

func (cs *CancelStatement) TokenLiteral() string {
	return cs.Token.Lexeme
}

// Expression represents a value-producing AST node.
type Expression interface {
	Node
	expressionNode()
	String() string
}

// InvalidExpression retains malformed expression syntax and any valid prefix
// needed by recovery-aware tooling without presenting it as semantic input.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid expression"
//   - rules/compiler/parser_recovery.md — "Postfix expression"
type InvalidExpression struct {
	Token    lexer.Token
	Message  string
	Recovery *RecoveryInfo
	// Left, Operator and Right retain the known parts of a malformed postfix
	// or infix expression without treating it as semantic input.
	Left     Expression
	Operator lexer.Token
	Right    Expression
}

// InvalidPattern is an expression-shaped placeholder used only in grammar
// positions that require a pattern, such as match arms and try handlers.
type InvalidPattern struct {
	Token    lexer.Token
	Message  string
	Recovery *RecoveryInfo
}

func (ip *InvalidPattern) expressionNode() {}

func (ip *InvalidPattern) TokenLiteral() string { return ip.Token.Lexeme }

func (ip *InvalidPattern) String() string { return "<invalid-pattern>" }

func (ie *InvalidExpression) expressionNode() {}

func (ie *InvalidExpression) TokenLiteral() string {
	return ie.Token.Lexeme
}

// String presents a stable recovery rendering while preserving a retained
// left operand and operator when the malformed expression is postfix-shaped.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid expression"
func (ie *InvalidExpression) String() string {
	if ie.Left != nil {
		return ie.Left.String() + ie.Operator.Lexeme + "<invalid-expression>"
	}
	return "<invalid-expression>"
}

// Program is the root node for a parsed Sec source file.
type Program struct {
	Statements       []Statement
	SourceProvenance map[string]SourceProvenance
	Documentation    []DocumentationAttachment
	Comments         []CommentAttachment
	// RecoveredSyntax retains original production identities whose syntax
	// needed recovery, including virtual delimiters on otherwise typed nodes.
	// It is syntax provenance, never permission to evaluate the retained node.
	// Rules: rules/compiler/parser_recovery.md §§11,14–15,76.2–76.4.
	RecoveredSyntax []Node
	// ExcludedSources holds the statements of sibling sources whose #target
	// selects other targets. They are parsed but never active; source selection
	// reads them only to explain why a declaration is missing.
	// Rules: rules/foundations/attributes.md §§ 13, 24, 31.
	ExcludedSources []Statement
}

// CommentPlacement identifies the parser-established relationship between a
// preserved comment group and surrounding source.
type CommentPlacement string

const (
	CommentLeading       CommentPlacement = "leading"
	CommentTrailing      CommentPlacement = "trailing"
	CommentInline        CommentPlacement = "inline"
	CommentDetached      CommentPlacement = "detached"
	CommentDocumentation CommentPlacement = "documentation"
)

// CommentAttachment preserves ordinary and documentation comment groups with
// a stable lexical anchor and an AST target when one starts at that anchor.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§5.4–5.5
//   - rules/tooling/formatter.md — "Comment attachment"
type CommentAttachment struct {
	Comments  []lexer.Token
	Placement CommentPlacement
	Anchor    lexer.Token
	Target    Node
}

// DocumentationAttachment preserves an ordered documentation-comment group
// and the declaration node to which the parser attached it.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.4 "Documentation comments"
//   - rules/tooling/formatter.md — "Documentation comment"
type DocumentationAttachment struct {
	Comments    []lexer.Token
	Declaration Node
}

// SourceProvenance is immutable trust metadata assigned by a source loader.
type SourceProvenance string

const (
	SourceUser     SourceProvenance = "user"
	SourceCore     SourceProvenance = "core"
	SourceStdlib   SourceProvenance = "stdlib"
	SourcePlatform SourceProvenance = "platform"
)

func (p *Program) TokenLiteral() string {
	if len(p.Statements) == 0 {
		return ""
	}

	return p.Statements[0].TokenLiteral()
}

// --------------------------------------------------------------------
// Type declarations
// --------------------------------------------------------------------

// TargetDirective is a file's `#target(...)` selection. Selectors holds every
// selector in source order, OS and Arch included, and Attribute the written
// argument list with its `#` marker (attributes.md §§ 15, 17, 25).
type TargetDirective struct {
	Token lexer.Token
	OS    string
	Arch  string
	// Former marks an old file-level `@target(...)` before the module
	// declaration. The parser rejects it and keeps its selection for recovery
	// and for the correction into `#target` (formatter.md § 27(38)).
	Former    bool
	Attribute *Attribute
	Selectors []TargetSelector
}

// TargetGroup marks a braced declaration group `@target(...) { ... }`. Its
// members follow it in Program.Statements as ordinary statements, since a
// group adds a selection condition but no scope; a statement belongs to the
// group when its source lies between Open and Close (attributes.md § 16.1).
type TargetGroup struct {
	Token     lexer.Token
	Attribute *Attribute
	Open      lexer.Token
	Close     lexer.Token
}

func (g *TargetGroup) statementNode() {}

// TokenLiteral returns the spelling of the group's first token.
func (g *TargetGroup) TokenLiteral() string {
	return g.Token.Lexeme
}

// Contains reports whether token lies between the braces of the group.
// Rules: rules/foundations/attributes.md — § 16.1(2).
func (g *TargetGroup) Contains(token lexer.Token) bool {
	return g != nil && token.File == g.Open.File && token.ByteStart > g.Open.ByteStart &&
		(g.Close.Type != lexer.RBRACE || token.ByteStart < g.Close.ByteStart)
}

// TargetSelector is one `name: "value"` selector of a target selection.
type TargetSelector struct {
	Token lexer.Token
	Name  string
	Value string
}

func (td *TargetDirective) statementNode() {}

func (td *TargetDirective) TokenLiteral() string {
	return td.Token.Lexeme
}

type Attribute struct {
	Token     lexer.Token
	Name      *Identifier
	Arguments []*AttributeArgument
	// Real argument delimiters retain parser ownership for lossless formatting.
	// Rules: rules/tooling/formatter.md §§5,16(14–17),25.
	ArgumentsOpen  lexer.Token
	ArgumentsClose lexer.Token
}

func (a *Attribute) TokenLiteral() string {
	return a.Token.Lexeme
}

type AttributeArgument struct {
	Token lexer.Token
	Name  *Identifier
	Value Expression
}

func (a *AttributeArgument) TokenLiteral() string {
	return a.Token.Lexeme
}

// TypeDeclStatement represents:
//
//	type Percent int range 0..100
//	type Meter decimal<m>
//	type Email string
//	type IOError = FileNotFound AccessDenied InvalidValue
type TypeDeclStatement struct {
	Token lexer.Token // TYPE token

	Attributes        []*Attribute
	Name              *Identifier
	GenericParameters []*GenericParameter
	BaseType          *TypeReference
	AssignedType      *TypeReference
	// AssignToken is the `=` of a legacy `type Name = T` declaration, retained
	// for the migration diagnostic and its explicit correction.
	AssignToken  lexer.Token
	Variants     []*Identifier
	StructType   *StructType
	RegisterType *RegisterType
	Union        bool
	// ForeignABI is the ABI text of `extern "C" type ...`; Token is then the
	// extern keyword. It is empty for an ordinary Sec type.
	ForeignABI string
	// ErrorType preserves the canonical `type Name union error` marker from
	// rules/declarations/unions.md and rules/errors/errorhandling.md.
	ErrorType     bool
	ErrorToken    lexer.Token
	UnionVariants []*UnionVariant
	Implements    []*TypeReference
	Contract      Contract
	DefaultToken  lexer.Token
	Default       Expression
}

func (tds *TypeDeclStatement) statementNode() {}

func (tds *TypeDeclStatement) implMemberNode() {}

func (tds *TypeDeclStatement) TokenLiteral() string {
	return tds.Token.Lexeme
}

type UnitDeclStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	Name       *Identifier
	BaseType   *TypeReference
	Category   string
}

func (uds *UnitDeclStatement) statementNode() {}

func (uds *UnitDeclStatement) implMemberNode() {}

func (uds *UnitDeclStatement) TokenLiteral() string {
	return uds.Token.Lexeme
}

type GenericParameter struct {
	// TypePack and PackToken distinguish one compile-time ordered type sequence
	// (possibly empty) from one ordinary type parameter; no runtime value is implied.
	// Rules: rules/declarations/generics.md — §16A(1–2), MD-117 §2.
	TypePack            bool
	PackToken           lexer.Token
	Token               lexer.Token
	Name                *Identifier
	Constraints         []*TypeReference
	ConstraintOperators []lexer.Token
}

type UnionVariant struct {
	Token         lexer.Token
	Name          *Identifier
	Payload       *TypeReference
	PayloadFields []*StructField
	Default       bool
	DefaultToken  lexer.Token
}

func (uv *UnionVariant) TokenLiteral() string {
	return uv.Token.Lexeme
}

func (gp *GenericParameter) TokenLiteral() string {
	return gp.Token.Lexeme
}

type EnumDeclaration struct {
	// BodyOpen/BodyClose retain real parsed boundaries for source tooling.
	// Rules: rules/declarations/enums.md — §18; rules/tooling/lsp.md — "Document symbols".
	BodyOpen, BodyClose lexer.Token
	Token               lexer.Token
	Attributes          []*Attribute
	Name                *Identifier
	GenericParameters   []*GenericParameter
	UnderlyingType      *TypeReference
	BitUnderlying       bool
	UnderlyingBitWidth  int64
	// ForeignABI is the ABI text of `extern "C" type Name enum`; Token is then
	// the `extern` keyword.
	// Rules: rules/platform/ffi.md — §§ 19, 51.
	ForeignABI string
	// ErrorType preserves the canonical enum Name error marker from
	// rules/declarations/enums.md and rules/errors/errorhandling.md.
	ErrorType  bool
	ErrorToken lexer.Token
	Values     []*EnumValue
}

func (ed *EnumDeclaration) statementNode() {}

func (ed *EnumDeclaration) implMemberNode() {}

func (ed *EnumDeclaration) TokenLiteral() string {
	return ed.Token.Lexeme
}

type EnumValue struct {
	// EndToken is the last parsed member token, excluding a separator/comment.
	// Rules: rules/tooling/lsp.md — "Document symbols".
	EndToken         lexer.Token
	Token            lexer.Token
	Name             *Identifier
	Default          bool
	DefaultToken     lexer.Token
	InitializerToken lexer.Token
	Initializer      Expression
	// Payload is the associated value of the canonical CompareExchangeResult
	// enum member (rules/concurrency/atomics.md — §6); ordinary enums have none.
	Payload *TypeReference
	// Invalid marks a recovered enum-member position that has no semantic
	// member identity but remains in source order for tooling.
	Invalid  bool
	Recovery *RecoveryInfo
}

func (ev *EnumValue) TokenLiteral() string {
	return ev.Token.Lexeme
}

type InterfaceDeclaration struct {
	// InvalidMembers retain diagnosed requirements without publishing a callable contract.
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	// Rules: rules/declarations/interfaces.md — §3.3; rules/compiler/parser_recovery.md — Invalid AST nodes.
	InvalidMembers    []*InvalidMember
	Token             lexer.Token
	Name              *Identifier
	GenericParameters []*GenericParameter
	Implements        []*TypeReference
	Methods           []*FunctionDeclaration
	Properties        []*InterfaceProperty
	Events            []*InterfaceEvent
}

func (id *InterfaceDeclaration) statementNode() {}

func (id *InterfaceDeclaration) TokenLiteral() string {
	return id.Token.Lexeme
}

type InterfaceProperty struct {
	Token           lexer.Token
	Name            *Identifier
	Type            *TypeReference
	Static          bool
	RequiresGet     bool
	RequiresSet     bool
	SetterParameter *Identifier
	SetterFallible  bool
	// SetterErrorType is the error contract a fallible setter requirement
	// declares (rules/errors/errorhandling.md §24.1).
	SetterErrorType *TypeReference
	SetToken        lexer.Token
}

func (ip *InterfaceProperty) TokenLiteral() string {
	return ip.Token.Lexeme
}

type InterfaceEvent struct {
	Token   lexer.Token
	Name    *Identifier
	Payload *TypeReference
}

func (ie *InterfaceEvent) TokenLiteral() string {
	return ie.Token.Lexeme
}

// Identifier represents a named symbol.
type Identifier struct {
	Token lexer.Token
	Value string
	// ForeignSeparators holds the two adjacent ':' tokens of every `::` in a
	// foreign-qualified name such as c::int or c::stddef::size_t, so the CST
	// can keep the qualification contiguous. Token spans the complete name.
	ForeignSeparators []lexer.Token
}

func (i *Identifier) expressionNode() {}

func (i *Identifier) TokenLiteral() string {
	return i.Token.Lexeme
}

func (i *Identifier) String() string {
	return i.Value
}

// TypeReference represents a type usage:
//
//	int
//	decimal<m>
//	Vec[T]
//	byte[]
//	ref byte[]
type TypeReference struct {
	Token lexer.Token
	// NameToken retains the final real nominal identifier, separate from
	// qualification and ref/container wrappers, for source navigation.
	// Rules: rules/tooling/lsp.md — "Navigation and references"; rules/foundations/grammar.md — TypeReference.
	NameToken lexer.Token
	// ForeignSeparators holds the ':' tokens of every `::` in a c::
	// foreign-qualified type name (rules/platform/ffi.md §5-6).
	ForeignSeparators []lexer.Token
	// Invalid marks a recovered type reference that must resolve to ErrorType
	// without producing dependent semantic diagnostics.
	Invalid  bool
	Recovery *RecoveryInfo

	Name string

	Ref        bool
	MutableRef bool
	// ReferentToken is the referent's own name token for a `ref T` or
	// `ref mut T` type, whose Token is the `ref` keyword. It lets navigation
	// and hover bind the referent name to its declaration.
	ReferentToken lexer.Token

	// ElementType is used for slice and array types such as byte[] and int[3].
	ElementType *TypeReference
	Slice       bool
	// ArrayLength is a parser compatibility cache only. The source expression
	// below is authoritative until Sema creates the exact Package 14 shape.
	ArrayLength           int64
	ArrayLengthExpression Expression

	// Unit is used for unit types such as decimal<m> or decimal<SEK>.
	Unit string
	// UnitExpression is the first-class structural syntax tree required by
	// rules/types/units.md, "Structural unit expressions". Unit retains the
	// exact compact source spelling for compatibility and diagnostics; semantic
	// consumers use this tree rather than reparsing that string.
	UnitExpression *UnitExpression
	// UnitOnly is used for shorthand unit types such as <m>. Semantic analysis
	// expands it to the unit's default numeric representation.
	UnitOnly bool

	// TypeArgs is used for generic types such as Vec[T], Map[K,V], Result[T,E].
	TypeArgs []*TypeReference
	// OwnerArguments counts, for each enclosing type from the outermost, how
	// many leading TypeArgs were written after it: `Box[int].Mark` has the
	// arguments [int] and the counts [1].
	// Rules: rules/declarations/generics.md — §§ 3, 5.
	OwnerArguments []int
	// TypeArgumentOpen and TypeArgumentClose retain the real delimiters of a
	// complete generic type-argument list. Source tools use these parser-owned
	// anchors without confusing generic arguments with arrays or indexing.
	TypeArgumentOpen  lexer.Token
	TypeArgumentClose lexer.Token

	// ConstArgs is used for compiler-known mixed type/value constructors such
	// as list[T, 32], vector[T, 3], Shape[2], and tensor[T, 3, 224, 224].
	ConstArgs []Expression

	// EventCapacityExpression is the optional compile-time capacity in
	// Event[T, N] and EventStorage[T, N]; Sema evaluates it with the shared
	// compile-time integer evaluation.
	EventCapacityExpression Expression
	EventCapacitySet        bool

	// FunctionParameterTypes and FunctionReturnType are used for function
	// value types such as fn(int, string) bool. FunctionCapability preserves
	// the callable authority prefix from rules/declarations/lambda-functions.md.
	FunctionCapability     CallableCapability
	FunctionParameterTypes []*TypeReference
	// Parameter modes belong to the invocation contract, independently of
	// the callable environment capability (grammar.md §101).
	FunctionParameterConsuming []bool
	FunctionVariadic           bool
	FunctionReturnType         *TypeReference
	// ForeignFunction marks a C function-pointer type `c::fn(...) R`; its
	// CVariadic is the bare final `...` (rules/platform/ffi.md §§ 24, 26).
	ForeignFunction bool
	// ForeignFlexible marks a C flexible-array member type `c::flex[T]`; its one
	// type argument is the element type (rules/platform/ffi.md § 22).
	ForeignFlexible       bool
	CVariadic             *lexer.Token
	ExecutionRequirements *ExecutionRequirementClause
	Grouping              []TypeGrouping
}

// UnitExpressionKind classifies the source structure of a unit annotation.
// rules/types/units.md distinguishes named identity, structural algebra,
// grouping, exponents, and the dimensionless identity without rewriting the
// programmer's factor order.
type UnitExpressionKind string

const (
	UnitExpressionName     UnitExpressionKind = "name"
	UnitExpressionIdentity UnitExpressionKind = "identity"
	UnitExpressionMultiply UnitExpressionKind = "multiply"
	UnitExpressionDivide   UnitExpressionKind = "divide"
	UnitExpressionPower    UnitExpressionKind = "power"
	UnitExpressionGroup    UnitExpressionKind = "group"
)

type UnitExpression struct {
	// NameToken is the final identifier of a named unit, retained separately
	// from its first qualifier for navigation/rename. Rules: rules/projects/modules.md §§7–9;
	// rules/tooling/lsp.md — "Navigation and references", "Rename".
	NameToken lexer.Token
	Token     lexer.Token
	Kind      UnitExpressionKind
	Name      string
	Left      *UnitExpression
	Right     *UnitExpression
	Exponent  int
	Source    string
}

func (u *UnitExpression) String() string {
	if u == nil {
		return ""
	}
	if u.Source != "" {
		return u.Source
	}
	switch u.Kind {
	case UnitExpressionName:
		return u.Name
	case UnitExpressionIdentity:
		return "1"
	case UnitExpressionMultiply:
		return u.Left.String() + "*" + u.Right.String()
	case UnitExpressionDivide:
		return u.Left.String() + "/" + u.Right.String()
	case UnitExpressionPower:
		return fmt.Sprintf("%s^%d", u.Left.String(), u.Exponent)
	case UnitExpressionGroup:
		return "(" + u.Left.String() + ")"
	default:
		return ""
	}
}

// CallableCapability is the source-level authority required to invoke a
// callable value under rules/declarations/lambda-functions.md. It is separate
// from parameter ownership and method receiver capability.
type CallableCapability string

const (
	CallableShared    CallableCapability = "shared"
	CallableMutable   CallableCapability = "mutable"
	CallableConsuming CallableCapability = "consuming"
)

func (tr *TypeReference) TokenLiteral() string {
	return tr.Token.Lexeme
}

// --------------------------------------------------------------------
// Contracts
// --------------------------------------------------------------------

type Contract interface {
	Node
	contractNode()
}

type ContractList struct {
	Token     lexer.Token
	Contracts []Contract
}

func (cl *ContractList) contractNode() {}

func (cl *ContractList) TokenLiteral() string {
	return cl.Token.Lexeme
}

// RangeContract represents:
//
//	range 0..100
//	range 1..65535
type RangeContract struct {
	Token lexer.Token // "range" identifier token for now

	Min       Expression
	Max       Expression
	Exclusive bool
}

func (rc *RangeContract) contractNode() {}

func (rc *RangeContract) TokenLiteral() string {
	return rc.Token.Lexeme
}

type MembershipContract struct {
	Token  lexer.Token
	Values []Expression
}

func (mc *MembershipContract) contractNode() {}

func (mc *MembershipContract) TokenLiteral() string {
	return mc.Token.Lexeme
}

type MarkerContract struct {
	Token lexer.Token
	Name  string
	Value Expression
}

func (mc *MarkerContract) contractNode() {}

func (mc *MarkerContract) TokenLiteral() string {
	return mc.Token.Lexeme
}

// RegexContract represents the pattern contract `regex Pattern`. Pattern is
// retained as the parsed constant expression; Sema owns the compile-time
// string requirement and applicability.
//
// Rules:
//   - rules/types/contracts.md — "Applicability" and "String and collection contracts"
//   - rules/foundations/grammar.md — "Type contracts"
type RegexContract struct {
	Token   lexer.Token
	Pattern Expression
}

func (rc *RegexContract) contractNode() {}

func (rc *RegexContract) TokenLiteral() string {
	return rc.Token.Lexeme
}

// --------------------------------------------------------------------
// Literals
// --------------------------------------------------------------------

type IntegerLiteral struct {
	Token    lexer.Token
	Value    int64
	BigValue *big.Int
}

func (il *IntegerLiteral) expressionNode() {}

func (il *IntegerLiteral) TokenLiteral() string {
	return il.Token.Lexeme
}

func (il *IntegerLiteral) String() string {
	return il.Token.Lexeme
}

func (il *IntegerLiteral) Suffix() string {
	_, suffix := SplitNumericLiteralSuffix(il.Token.Lexeme)
	return suffix
}

type FloatLiteral struct {
	Token lexer.Token
	Value float64
}

func (fl *FloatLiteral) expressionNode() {}

func (fl *FloatLiteral) TokenLiteral() string {
	return fl.Token.Lexeme
}

func (fl *FloatLiteral) String() string {
	return fl.Token.Lexeme
}

func (fl *FloatLiteral) Suffix() string {
	_, suffix := SplitNumericLiteralSuffix(fl.Token.Lexeme)
	return suffix
}

func SplitNumericLiteralSuffix(lexeme string) (string, string) {
	if lexeme == "" {
		return lexeme, ""
	}
	last := lexeme[len(lexeme)-1]
	switch last {
	case 'i', 'u', 'g', 'm', 't', 'r':
		return lexeme[:len(lexeme)-1], string(last)
	default:
		return lexeme, ""
	}
}

func NormalizeNumericLiteralLexeme(lexeme string) string {
	return strings.ReplaceAll(lexeme, "_", "")
}

func ParseIntegerLiteralLexeme(lexeme string) (*big.Int, bool) {
	_, suffix := SplitNumericLiteralSuffix(lexeme)
	if suffix == "g" || suffix == "m" {
		return nil, false
	}
	return ParseIntegerFormNumericLiteralLexeme(lexeme)
}

// ParseIntegerFormNumericLiteralLexeme preserves the exact integer value even
// when a family suffix shapes it as float or decimal later in the frontend.
func ParseIntegerFormNumericLiteralLexeme(lexeme string) (*big.Int, bool) {
	digits, _ := SplitNumericLiteralSuffix(lexeme)
	if digits == "" || strings.ContainsAny(digits, ".") {
		return nil, false
	}

	base := 10
	if len(digits) > 2 && digits[0] == '0' {
		switch digits[1] {
		case 'b', 'B':
			base = 2
			digits = digits[2:]
		case 'o', 'O':
			base = 8
			digits = digits[2:]
		case 'x', 'X':
			base = 16
			digits = digits[2:]
		}
	}
	if digits == "" {
		return nil, false
	}
	digits = NormalizeNumericLiteralLexeme(digits)

	value, ok := new(big.Int).SetString(digits, base)
	return value, ok
}

func ParseIntegerLiteralInt64(lexeme string) (int64, bool) {
	value, ok := ParseIntegerLiteralLexeme(lexeme)
	if !ok || !value.IsInt64() {
		return 0, false
	}
	return value.Int64(), true
}

// ParseFloatLiteralFloat64 decodes an approximate AST presentation while
// retaining syntax validation; the token lexeme remains the semantic source.
// Range validity belongs to the resolved decimal or binary target in Sema.
// Rules: rules/foundations/lexical_structure.md — §12.9;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §3(7).
func ParseFloatLiteralFloat64(lexeme string) (float64, bool) {
	digits, suffix := SplitNumericLiteralSuffix(lexeme)
	if suffix == "i" || suffix == "u" || suffix == "t" || suffix == "r" || digits == "" {
		return 0, false
	}
	digits = NormalizeNumericLiteralLexeme(digits)
	if len(digits) > 2 && digits[0] == '0' {
		switch digits[1] {
		case 'b', 'B', 'o', 'O', 'x', 'X':
			integer, ok := ParseIntegerFormNumericLiteralLexeme(digits)
			if !ok {
				return 0, false
			}
			value, _ := new(big.Float).SetInt(integer).Float64()
			return value, true
		}
	}
	// The float64 value is only an approximate presentation of the literal;
	// its exact spelling stays authoritative. Decimal literals (including
	// unsuffixed ones) must not be bounded by host float64. Sema checks
	// binary literals against their resolved width after context shaping.
	// Rules: rules/types/types.md — "Exact decimal types" (MD-066 § 3(7)).
	value, err := strconv.ParseFloat(digits, 64)
	if numError, isNumError := err.(*strconv.NumError); isNumError && numError.Err == strconv.ErrRange {
		return value, true
	}
	return value, err == nil
}

type StringLiteral struct {
	Token lexer.Token
	Value string
}

func (sl *StringLiteral) expressionNode() {}

func (sl *StringLiteral) TokenLiteral() string {
	return sl.Token.Lexeme
}

func (sl *StringLiteral) String() string {
	return sl.Token.Lexeme
}

type CharLiteral struct {
	Token lexer.Token
	Value string
}

func (cl *CharLiteral) expressionNode() {}

func (cl *CharLiteral) TokenLiteral() string {
	return cl.Token.Lexeme
}

func (cl *CharLiteral) String() string {
	return cl.Token.Lexeme
}

type ModuleStatement struct {
	Token     lexer.Token
	NameToken lexer.Token
	Path      string
}

func (ms *ModuleStatement) statementNode() {}

func (ms *ModuleStatement) TokenLiteral() string {
	return ms.Token.Lexeme
}

// CAliasDeclaration is the standalone module-scope declaration
// `@cAlias(name: "c::...", target: TypeReference)` of MD-021. It attaches to
// no following declaration; Target is parsed as a TypeReference, not as an
// attribute-argument expression. Name is nil and Target invalid when the
// source was malformed.
// Rules: rules/foundations/grammar.md — § 126; rules/foundations/attributes.md — § 95;
// rules/platform/ffi.md — § 56(3).
type CAliasDeclaration struct {
	Token       lexer.Token // '@'
	Keyword     lexer.Token // cAlias
	NameLabel   lexer.Token
	Name        *StringLiteral
	TargetLabel lexer.Token
	Target      *TypeReference
	Close       lexer.Token // ')'
	Invalid     bool
}

func (d *CAliasDeclaration) statementNode() {}

func (d *CAliasDeclaration) TokenLiteral() string { return d.Token.Lexeme }

type ImportStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	AliasToken lexer.Token
	PathToken  lexer.Token
	Alias      string
	Path       string
	// ModuleName is the name that the resolved module declares. It is the
	// default qualifier (modules.md § 9) and empty before resolution.
	ModuleName string
	// ResolvedQualifier is the module path the loader rewrote this import's
	// qualifier to in the importing program (empty when it was not
	// rewritten); the unused-import proof accepts either spelling.
	ResolvedQualifier string
}

func (is *ImportStatement) statementNode() {}

func (is *ImportStatement) TokenLiteral() string {
	return is.Token.Lexeme
}

type CommentStatement struct {
	Token lexer.Token
	Text  string
}

func (cs *CommentStatement) statementNode() {}

func (cs *CommentStatement) TokenLiteral() string {
	return cs.Token.Lexeme
}

func (p *Program) String() string {
	var out strings.Builder

	for _, stmt := range p.Statements {
		out.WriteString(stmt.TokenLiteral())
		out.WriteString("\n")
	}

	return out.String()
}

type OwnershipMode string

const (
	OwnershipCopy OwnershipMode = "copy"
	OwnershipMove OwnershipMode = "move"
)

type LetStatement struct {
	Token     lexer.Token
	Static    bool
	Mutable   bool
	Ownership OwnershipMode
	Name      *Identifier
	Type      *TypeReference
	Contract  Contract
	Value     Expression
	// SynthesizedDefault records that Sema supplied Value for a declaration
	// which had no source initializer. Lowering stages must not mistake it for
	// an explicit initialization when their package boundary forbids defaults.
	SynthesizedDefault bool
	Address            Expression
	AddressToken       lexer.Token
	// AddressAlias records the contextual `alias` marker of
	// `@address(Endpoint, alias)` (MD-111 § 10(1)).
	AddressAlias bool
	// Attributes is the attachment set written before a top-level let; the
	// Address fields are derived from its @address attribute.
	Attributes []*Attribute
}

func (ls *LetStatement) statementNode() {}

func (ls *LetStatement) implMemberNode() {}

func (ls *LetStatement) TokenLiteral() string {
	return ls.Token.Lexeme
}

type LetGroupStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	Lets       []*LetStatement
}

func (lgs *LetGroupStatement) statementNode() {}

func (lgs *LetGroupStatement) TokenLiteral() string {
	return lgs.Token.Lexeme
}

type AssignmentStatement struct {
	Token        lexer.Token
	Target       Expression
	Operator     string
	Ownership    OwnershipMode
	Value        Expression
	PostfixAlias lexer.Token
}

func (as *AssignmentStatement) statementNode() {}

func (as *AssignmentStatement) TokenLiteral() string {
	return as.Token.Lexeme
}

type TryAssignmentStatement struct {
	Token      lexer.Token
	Assignment *AssignmentStatement
	Handlers   []*TryHandler
	// HandlersOpen is the real handler-list brace; bodyless try has none.
	HandlersOpen lexer.Token
}

func (tas *TryAssignmentStatement) statementNode() {}

func (tas *TryAssignmentStatement) TokenLiteral() string {
	return tas.Token.Lexeme
}

type DeferStatement struct {
	Token lexer.Token
	Body  *BlockStatement
}

func (ds *DeferStatement) statementNode() {}

func (ds *DeferStatement) TokenLiteral() string {
	return ds.Token.Lexeme
}

type ExpressionStatement struct {
	Token      lexer.Token
	Expression Expression
}

func (es *ExpressionStatement) statementNode() {}

func (es *ExpressionStatement) TokenLiteral() string {
	return es.Token.Lexeme
}

type FunctionDeclaration struct {
	// EndToken is the parser-owned final signature/body token, including the closing brace.
	// Rules: rules/tooling/cli.md — §5.3; rules/analysis/call_graph.md — Callable node.
	EndToken          lexer.Token
	Token             lexer.Token
	Attributes        []*Attribute
	Name              *Identifier
	GenericParameters []*GenericParameter
	ParameterOpen     lexer.Token
	Parameters        []*Parameter
	// CVariadic is the bare final `...` of a C variadic signature, or nil.
	// Rules: rules/platform/ffi.md — §§ 26, 51.
	CVariadic             *lexer.Token
	ReturnType            *TypeReference
	ExecutionRequirements *ExecutionRequirementClause
	Body                  *BlockStatement
	// MLIRBody is the body of an unsafe native function written in MLIR. Body
	// is nil when it is set.
	MLIRBody           *MLIRFunctionBody
	Unsafe             bool
	Extern             bool
	ABI                string
	LinkName           string
	Static             bool
	ReceiverCapability ReceiverCapability
}

// HasBody reports whether the declaration defines its callable, as a Sec block
// or an MLIR body.
//
// Rules: rules/foundations/grammar.md — § 32
func (fd *FunctionDeclaration) HasBody() bool { return fd.Body != nil || fd.MLIRBody != nil }

// MLIRFunctionBody is `mlir { ... }` in place of a Sec block. Text is the
// uninterpreted source between the braces; its token type is empty when there
// is none, and so is that of Close when the closing brace is missing.
//
// Rules:
//   - rules/foundations/grammar.md — § 32(6)
//   - rules/memory/unsafe.md — § 56
type MLIRFunctionBody struct {
	Marker lexer.Token
	Open   lexer.Token
	Text   lexer.Token
	Close  lexer.Token
}

// MLIRImportStatement is `mlir import "dialect"`. It names a dialect that the
// module's MLIR bodies need and declares no Sec name.
//
// Rules:
//   - rules/foundations/grammar.md — § 9(5)
//   - rules/projects/modules.md — § 28
type MLIRImportStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes  []*Attribute
	ImportToken lexer.Token
	PathToken   lexer.Token
	Dialect     string
}

func (statement *MLIRImportStatement) statementNode() {}

func (statement *MLIRImportStatement) TokenLiteral() string { return statement.Token.Lexeme }

// TestDeclaration retains the canonical source identity and body of a
// top-level source test. Tests are distinct from ordinary callable function
// declarations and must not acquire a source-visible function name.
//
// Rules:
//   - rules/tooling/testing.md — §5 "Test declaration syntax"
//   - rules/tooling/testing.md — §6 "Test identity"
type TestDeclaration struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	Name       *StringLiteral
	Body       *BlockStatement
	// Invalid marks a retained test whose declaration header violates the
	// canonical parameter-free and return-type-free source form.
	Invalid bool
}

func (td *TestDeclaration) statementNode() {}

func (td *TestDeclaration) TokenLiteral() string {
	return td.Token.Lexeme
}

type ReceiverCapability string

const (
	ReceiverShared  ReceiverCapability = "shared"
	ReceiverMutable ReceiverCapability = "mutable"
	// ReceiverConsuming is retained only for rejecting legacy/constructed ASTs.
	// Ordinary methods have no such receiver contract (ownership.md §9).
	ReceiverConsuming ReceiverCapability = "consuming"
)

func (fd *FunctionDeclaration) statementNode() {}

func (fd *FunctionDeclaration) implMemberNode() {}

func (fd *FunctionDeclaration) TokenLiteral() string {
	return fd.Token.Lexeme
}

type Parameter struct {
	Token      lexer.Token
	Name       *Identifier
	Type       *TypeReference
	Ref        bool
	MutableRef bool
	Consuming  bool
	// Variadic marks the final native Sec `name: ...T` parameter from
	// rules/declarations/functions.md sections 28 and 41. The element type
	// remains Type; `...` is parameter shape, not a standalone type spelling.
	Variadic bool
}

func (p *Parameter) TokenLiteral() string {
	return p.Token.Lexeme
}

type LambdaExpression struct {
	Token lexer.Token
	// Attributes are the callable-body attributes written before a `let`
	// that directly initializes this lambda (`@noPanic`, MD-030); they
	// belong to the lambda's invocation, not to the binding.
	Attributes            []*Attribute
	CaptureOpen           lexer.Token
	Captures              []LambdaCapture
	ParameterOpen         lexer.Token
	Parameters            []*Parameter
	ReturnType            *TypeReference
	ExecutionRequirements *ExecutionRequirementClause
	Body                  *BlockStatement
}

func (le *LambdaExpression) expressionNode() {}

func (le *LambdaExpression) TokenLiteral() string {
	return le.Token.Lexeme
}

func (le *LambdaExpression) String() string {
	out := ""
	if len(le.Captures) > 0 {
		out += "capture("
		for i, capture := range le.Captures {
			if i > 0 {
				out += ", "
			}
			if capture.Name != nil {
				switch capture.Mode {
				case LambdaCaptureMove:
					out += "<-"
				case LambdaCaptureSharedBorrow:
					out += "ref "
				case LambdaCaptureMutableBorrow:
					out += "ref mut "
				}
				out += capture.Name.Value
			}
		}
		out += ") "
	}

	out += "fn("
	for i, param := range le.Parameters {
		if i > 0 {
			out += ", "
		}
		if param.Name != nil {
			out += param.Name.Value
		}
		out += ": "
		if param.Type != nil {
			out += param.Type.Name
		} else {
			out += "<nil>"
		}
	}
	out += ")"
	if le.ReturnType != nil {
		out += " " + le.ReturnType.Name
	}
	out += " { ... }"
	return out
}

type LambdaCaptureMode string

const (
	LambdaCaptureCopy          LambdaCaptureMode = "copy"
	LambdaCaptureMove          LambdaCaptureMode = "move"
	LambdaCaptureSharedBorrow  LambdaCaptureMode = "shared-borrow"
	LambdaCaptureMutableBorrow LambdaCaptureMode = "mutable-borrow"
)

// LambdaCapture is one capture entry. Token is the entry's first token: the
// name, `<-`, or `ref`; MutToken retains `mut` of `ref mut`.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §15 "Capture forms", §41 "AST requirements"
type LambdaCapture struct {
	Token    lexer.Token
	MutToken lexer.Token
	Name     *Identifier
	Mode     LambdaCaptureMode
}

// IsBorrow reports a `ref` or `ref mut` capture.
func (c LambdaCapture) IsBorrow() bool {
	return c.Mode == LambdaCaptureSharedBorrow || c.Mode == LambdaCaptureMutableBorrow
}

type ReturnStatement struct {
	Token lexer.Token
	// MoveToken retains optional `return <-value` source spelling. It does not
	// alter terminal result ownership (rules/declarations/functions.md §14).
	MoveToken lexer.Token
	Value     Expression
	// BlockTarget is the opening token of the block expression this return
	// completes (grammar.md § 67A(4)); zero for a return that belongs to the
	// enclosing callable. It is a token identity, not a pointer, so the AST
	// stays acyclic.
	BlockTarget lexer.Token
}

func (rs *ReturnStatement) statementNode() {}

func (rs *ReturnStatement) TokenLiteral() string {
	return rs.Token.Lexeme
}

type IfStatement struct {
	Token     lexer.Token
	Condition Expression
	// ConditionOpen and ConditionClose retain one group enclosing the whole
	// condition (ConditionClose is unset otherwise) for the
	// opt-in formatter correction in rules/tooling/formatter.md §27(17).
	ConditionOpen  lexer.Token
	ConditionClose lexer.Token
	OptionBinding  *OptionIfBinding
	Consequence    *BlockStatement
	Alternative    *BlockStatement
}

func (is *IfStatement) statementNode() {}

func (is *IfStatement) TokenLiteral() string {
	return is.Token.Lexeme
}

// OptionIfBinding preserves the sole payload-binding form admitted in an if
// header. Subject is evaluated once and Binding exists only in the positive
// true branch; this node must not be generalized into arbitrary if patterns.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests" and §13 "No pattern binding in if"
//   - rules/corrections/applied/if-errorhandling-correction-20260824.md — "Positive Some binding"
type OptionIfBinding struct {
	Token lexer.Token
	// IsToken is the contextual `is` before Some.
	IsToken lexer.Token
	Subject Expression
	Binding *Identifier
}

type SwitchStatement struct {
	Token   lexer.Token
	Subject Expression
	// SubjectOpen and SubjectClose retain a complete outer group for the
	// opt-in formatter correction in rules/tooling/formatter.md §27(18).
	SubjectOpen            lexer.Token
	SubjectClose           lexer.Token
	Cases                  []*SwitchCase
	Default                *SwitchCase
	DefaultNotFinalToken   lexer.Token
	DuplicateDefaultTokens []lexer.Token
}

func (ss *SwitchStatement) statementNode() {}

func (ss *SwitchStatement) TokenLiteral() string {
	return ss.Token.Lexeme
}

type SwitchCase struct {
	Token      lexer.Token
	Default    bool
	Items      []SwitchCaseItem
	ColonToken lexer.Token
	Body       *BlockStatement
}

type SelectStatement struct {
	Token                   lexer.Token
	Branches                []*SelectBranch
	DefaultNotFinalToken    lexer.Token
	DuplicateDefaultTokens  []lexer.Token
	UnreachableTimeoutToken lexer.Token
}

func (ss *SelectStatement) statementNode() {}

func (ss *SelectStatement) TokenLiteral() string {
	return ss.Token.Lexeme
}

type SelectBranchKind string

const (
	SelectOperationBranch SelectBranchKind = "operation"
	SelectTimeoutBranch   SelectBranchKind = "timeout"
	SelectDefaultBranch   SelectBranchKind = "default"
	// SelectJoinBranch is `join worker => { ... }` (threads.md § 35,
	// tasks.md § 17(13)).
	SelectJoinBranch SelectBranchKind = "join"
)

type SelectBranch struct {
	Token   lexer.Token
	Kind    SelectBranchKind
	Binding *Identifier
	Value   Expression
	Body    *BlockStatement
}

type SwitchCaseItem interface {
	Node
	switchCaseItemNode()
}

type SwitchValueCase struct {
	Token lexer.Token
	Value Expression
}

func (svc *SwitchValueCase) switchCaseItemNode() {}

func (svc *SwitchValueCase) TokenLiteral() string {
	return svc.Token.Lexeme
}

type SwitchRangeCase struct {
	Token lexer.Token
	Range *RangeExpression
}

func (src *SwitchRangeCase) switchCaseItemNode() {}

func (src *SwitchRangeCase) TokenLiteral() string {
	return src.Token.Lexeme
}

type SwitchRelationalCase struct {
	Token    lexer.Token
	Operator string
	Value    Expression
}

func (src *SwitchRelationalCase) switchCaseItemNode() {}

func (src *SwitchRelationalCase) TokenLiteral() string {
	return src.Token.Lexeme
}

type FallthroughStatement struct {
	Token lexer.Token
}

func (fs *FallthroughStatement) statementNode() {}

func (fs *FallthroughStatement) TokenLiteral() string {
	return fs.Token.Lexeme
}

type ForStatement struct {
	Token     lexer.Token
	Bindings  []ForBinding
	Iterable  Expression
	StepToken lexer.Token
	Step      Expression
	Body      *BlockStatement
}

func (fs *ForStatement) statementNode() {}

func (fs *ForStatement) TokenLiteral() string {
	return fs.Token.Lexeme
}

// ForBindingMode is the source-written binding mode of one for-loop binding
// position: a plain by-value binding, a shared `ref` binding, or an exclusive
// `ref mut` binding.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §4 "Loop bindings"
type ForBindingMode string

const (
	ForBindingValue  ForBindingMode = ""
	ForBindingRef    ForBindingMode = "ref"
	ForBindingRefMut ForBindingMode = "ref mut"
)

// ForBinding is one loop binding position. Token is the bound name or `_`;
// ModeToken is the `ref` keyword when Mode is not ForBindingValue.
type ForBinding struct {
	Token     lexer.Token
	Name      string
	Discard   bool
	Mode      ForBindingMode
	ModeToken lexer.Token
}

type WhileStatement struct {
	Token     lexer.Token
	Condition Expression
	// ConditionOpen and ConditionClose retain one group enclosing the whole
	// condition (ConditionClose is unset otherwise) for the
	// opt-in formatter correction in rules/tooling/formatter.md §27(18).
	ConditionOpen  lexer.Token
	ConditionClose lexer.Token
	Body           *BlockStatement
}

func (ws *WhileStatement) statementNode() {}

func (ws *WhileStatement) TokenLiteral() string {
	return ws.Token.Lexeme
}

type BreakStatement struct {
	Token lexer.Token
}

func (bs *BreakStatement) statementNode() {}

func (bs *BreakStatement) TokenLiteral() string {
	return bs.Token.Lexeme
}

type ContinueStatement struct {
	Token lexer.Token
}

func (cs *ContinueStatement) statementNode() {}

func (cs *ContinueStatement) TokenLiteral() string {
	return cs.Token.Lexeme
}

type UnsafeStatement struct {
	Token lexer.Token
	Body  *BlockStatement
}

func (us *UnsafeStatement) statementNode() {}

func (us *UnsafeStatement) TokenLiteral() string {
	return us.Token.Lexeme
}

type AsmStatement struct {
	Token lexer.Token
	// Attributes are the trusted effect claims @noBlock, @noAlloc and @noPanic
	// about this operation (inline_assembly.md § 158.5).
	Attributes []*Attribute
	Block      *AsmBlock
	Template   *StringLiteral
}

func (as *AsmStatement) statementNode() {}

func (as *AsmStatement) TokenLiteral() string {
	return as.Token.Lexeme
}

type AsmBlock struct {
	Token    lexer.Token
	Template *StringLiteral
	Inputs   []AsmOperand
	Outputs  []AsmOutput
	Clobbers []string
	// ClobberTokens are the source places of Clobbers.
	ClobberTokens []lexer.Token
	Symbols       []AsmSymbol
	// Stack is nil without a stack section.
	Stack  *AsmStack
	Memory []AsmFootprint
	// NoReturn is the noreturn marker, or nil.
	NoReturn *lexer.Token
}

// AsmOperand is one input. Register is a fixed register or an operand class
// such as reg. Name is the alias {Name} of the template, or "".
type AsmOperand struct {
	Register      string
	RegisterToken lexer.Token
	Name          string
	NameToken     lexer.Token
	Value         Expression
}

// AsmOutput is one output. A named output is a new Sec value of Type; Type is
// nil when the source omits it.
type AsmOutput struct {
	Register      string
	RegisterToken lexer.Token
	Name          string
	// Token is the place of Name.
	Token lexer.Token
	Type  *TypeReference
}

// AsmSymbol gives a declaration the template alias {Name}.
type AsmSymbol struct {
	Name      string
	Token     lexer.Token
	Reference Expression
}

// AsmStack is the largest extra stack that an asm uses.
type AsmStack struct {
	Token lexer.Token
	Bytes Expression
}

// AsmFootprint is one range of memory that an asm may access. Access is read,
// write or readwrite.
type AsmFootprint struct {
	Access  string
	Token   lexer.Token
	Address Expression
	Size    Expression
}

type StructStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	Name       *Identifier
	Fields     []*StructField
}

func (ss *StructStatement) statementNode() {}

func (ss *StructStatement) TokenLiteral() string {
	return ss.Token.Lexeme
}

type StructField struct {
	Token    lexer.Token
	Name     *Identifier
	Type     *TypeReference
	Contract Contract
	// Bitfield is the C bitfield width written after the type
	// (`mode: c::uint bit[3]`); nil for every other field.
	Bitfield *BitfieldWidth
	// LayoutModifiers are the inline field layout modifiers written between
	// the type and the optional tag (`minAlign(N)`, `byteOffset(N)`; MD-019).
	LayoutModifiers []*LayoutModifier
	TagToken        lexer.Token
	Tags            []StructTag
}

// BitfieldWidth is the width declarator `bit[N]` of a C bitfield. Sema owns the
// evaluation of the width and the types and declarations that admit it.
// Rules: rules/platform/ffi.md — § 20; rules/foundations/grammar.md — § 35(5).
type BitfieldWidth struct {
	Token lexer.Token // the contextual name `bit`
	Width Expression
	// EndToken is the closing ']' or the last consumed token on recovery.
	EndToken lexer.Token
}

// TokenLiteral returns the written declarator name.
// Rules: rules/platform/ffi.md — § 20.
func (w *BitfieldWidth) TokenLiteral() string { return w.Token.Lexeme }

// String renders the canonical spelling: no space before '['.
// Rules: rules/platform/ffi.md — § 20.
func (w *BitfieldWidth) String() string {
	width := ""
	if w.Width != nil {
		width = w.Width.String()
	}
	return w.Token.Lexeme + "[" + width + "]"
}

// LayoutModifier is one compiler-known contextual struct layout modifier
// (MD-019): `pack(N)` or `minAlign(N)` after `struct`, `minAlign(N)` or
// `byteOffset(N)` on a stored field. The parser keeps every written name,
// including an unknown one in a modifier position, with its source span;
// Sema validates the name, attachment and compile-time argument.
// Rules: rules/foundations/grammar.md — § 19(1); rules/declarations/struct.md — § 15A.
type LayoutModifier struct {
	Token    lexer.Token // the modifier name
	Name     string
	Argument Expression
	// EndToken is the closing ')' or the last consumed token on recovery.
	EndToken lexer.Token
}

func (m *LayoutModifier) TokenLiteral() string { return m.Token.Lexeme }

// String renders the canonical spelling: no space before '('.
func (m *LayoutModifier) String() string {
	argument := ""
	if m.Argument != nil {
		argument = m.Argument.String()
	}
	return m.Name + "(" + argument + ")"
}

func (sf *StructField) TokenLiteral() string {
	return sf.Token.Lexeme
}

type StructTag struct {
	Key   string
	Value string
}

type StructType struct {
	Token lexer.Token
	// LayoutModifiers are the type-level modifiers after `struct`
	// (`pack(N)`, `minAlign(N)`; MD-019).
	LayoutModifiers []*LayoutModifier
	Fields          []*StructField
	// Bodyless marks `extern "C" type Name struct` without a body: an
	// incomplete C struct, never a struct without fields.
	Bodyless bool
	// Overlapping marks `extern "C" type Name union`: the fields are the
	// members of a C union, which share one storage.
	Overlapping bool
}

func (st *StructType) TokenLiteral() string {
	return st.Token.Lexeme
}

type RegisterType struct {
	Token lexer.Token
	Width int64
	// WidthExpression preserves the compile-time expression from register[N].
	// Sema, rather than the parser, owns constant evaluation as required by
	// rules/declarations/registers.md, section 3.
	WidthExpression Expression
	AllocationOrder string
	ByteOrder       string
	// Shadow is the register-level shadow default, "shadow" or "noshadow",
	// or empty when the declaration leaves the global noshadow default.
	Shadow string
	// ModifierTokens retains accepted header modifiers for lossless CST spacing.
	// Rules: rules/tooling/formatter.md — §5(2,4–5),§22(1).
	ModifierTokens []RegisterModifierTokens
	Fields         []*RegisterField
}

type RegisterModifierTokens struct {
	Start, End lexer.Token
}

func (rt *RegisterType) TokenLiteral() string {
	return rt.Token.Lexeme
}

type RegisterField struct {
	Token lexer.Token
	Name  *Identifier
	Type  *TypeReference
	Width int64
	// WidthExpression is the compiler-owned syntax fact for bit[N]. Width keeps
	// the literal fast path for existing AST consumers; Sema resolves this
	// expression to the canonical semantic width.
	WidthExpression Expression
	Unit            string
	// UnitExpression mirrors TypeReference.UnitExpression for bit-field unit
	// annotations so register semantics do not retain a string-only unit model.
	UnitExpression *UnitExpression
	// Access preserves the compiler-known field modifier defined by
	// rules/declarations/registers.md. Empty input is normalized by the parser
	// to RegisterReadWrite.
	Access RegisterFieldAccess
	// Shadow is an explicit field-level "shadow" or "noshadow" override, or
	// empty when the field inherits the register default
	// (rules/declarations/registers.md § 11.5).
	Shadow string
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

func (rf *RegisterField) TokenLiteral() string {
	return rf.Token.Lexeme
}

type BooleanLiteral struct {
	Token lexer.Token
	Value bool
}

func (bl *BooleanLiteral) expressionNode() {}

func (bl *BooleanLiteral) TokenLiteral() string {
	return bl.Token.Lexeme
}

func (bl *BooleanLiteral) String() string {
	return bl.Token.Lexeme
}

type InterpolatedStringLiteral struct {
	Token lexer.Token
	Value string
	Parts []InterpolatedStringPart
	// Malformed marks a retained candidate whose text holds an unmatched
	// single `}` (lexer L1021). Its text keeps the exact source spelling and
	// it never denotes a valid string value (MD-005).
	Malformed bool
}

// InterpolatedStringPart preserves a text segment or a parsed expression with
// an exclusive source end. Text collapses doubled braces and contains decoded
// Sec escapes; Token retains the original source spelling. Expression is nil
// for text parts.
// Rules: rules/foundations/lexical_structure.md — "14.3 Interpolated strings", "15. Escapes".
type InterpolatedStringPart struct {
	Token      lexer.Token
	End        lexer.Token
	Text       string
	Expression Expression
}

func (isl *InterpolatedStringLiteral) expressionNode() {}

func (isl *InterpolatedStringLiteral) TokenLiteral() string {
	return isl.Token.Lexeme
}

func (isl *InterpolatedStringLiteral) String() string {
	return isl.Token.Lexeme
}

type PrefixExpression struct {
	Token    lexer.Token
	Operator string
	Right    Expression
}

func (pe *PrefixExpression) expressionNode() {}

func (pe *PrefixExpression) TokenLiteral() string {
	return pe.Token.Lexeme
}

func (pe *PrefixExpression) String() string {
	if pe.Right == nil {
		return "(" + pe.Operator + "<nil>)"
	}

	return "(" + pe.Operator + pe.Right.String() + ")"
}

type InfixExpression struct {
	Token    lexer.Token
	Left     Expression
	Operator string
	Right    Expression
}

func (ie *InfixExpression) expressionNode() {}

func (ie *InfixExpression) TokenLiteral() string {
	return ie.Token.Lexeme
}

func (ie *InfixExpression) String() string {
	left := "<nil>"
	if ie.Left != nil {
		left = ie.Left.String()
	}

	right := "<nil>"
	if ie.Right != nil {
		right = ie.Right.String()
	}

	return "(" + left + " " + ie.Operator + " " + right + ")"
}

// StateTestExpression is the non-binding union state test
// `value is Variant`, `value is Owner.Variant`, or `value is empty`. It
// introduces no payload binding; Variant is nil exactly when Empty is set.
//
// Rules:
//   - rules/declarations/unions.md — §8.1 "Active variant test", §8.2 "Empty-state test"
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests with `is`"
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests"
type StateTestExpression struct {
	Token   lexer.Token
	Subject Expression
	Owner   *Identifier
	Variant *Identifier
	Empty   bool
	// Negated is the direct `is not` form (MD-006).
	Negated bool
	// Group records parentheses that directly enclose this test.
	Group *StateTestGroup
}

// StateTestGroup records the parentheses that directly enclose an `is`
// state test. `is` sits at the non-chainable equality level, so grouping
// decides whether a surrounding comparison chains with the test, and the
// tokens let explicit corrections rewrite the exact source range.
//
// Rules:
//   - rules/foundations/operators.md — "Canonical precedence", "State tests with is"
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.4–7.9, 7.13–7.15
type StateTestGroup struct {
	Open  lexer.Token
	Close lexer.Token
}

// OptionBindingTestExpression is the positive Option binding test
// `value is Some(binding)`. It is valid only as a complete if condition,
// where the parser turns it into IfStatement.OptionBinding; anywhere else,
// and in its negated forms, it is retained for a focused diagnostic.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.17–7.25
type OptionBindingTestExpression struct {
	Token     lexer.Token
	Subject   Expression
	SomeToken lexer.Token
	Binding   *Identifier
	Negated   bool
	Group     *StateTestGroup
	// Rejected is set when the parser already reported a negated binding
	// form (`is not Some(value)` or `!(option is Some(value))`).
	Rejected bool
}

func (ob *OptionBindingTestExpression) expressionNode() {}

func (ob *OptionBindingTestExpression) TokenLiteral() string { return ob.Token.Lexeme }

func (ob *OptionBindingTestExpression) String() string {
	if ob == nil || ob.Subject == nil || ob.Binding == nil {
		return ""
	}
	operator := " is Some("
	if ob.Negated {
		operator = " is not Some("
	}
	return ob.Subject.String() + operator + ob.Binding.Value + ")"
}

func (st *StateTestExpression) expressionNode() {}

func (st *StateTestExpression) TokenLiteral() string { return st.Token.Lexeme }

func (st *StateTestExpression) String() string {
	if st == nil || st.Subject == nil {
		return ""
	}
	operator := " is "
	if st.Negated {
		operator = " is not "
	}
	if st.Empty {
		return st.Subject.String() + operator + "empty"
	}
	target := ""
	if st.Owner != nil {
		target = st.Owner.Value + "."
	}
	if st.Variant != nil {
		target += st.Variant.Value
	}
	return st.Subject.String() + operator + target
}

// AvailabilityExpression is the compiler-known ownership-state query
// `place is [not] available`. The contextual words remain ordinary identifiers
// outside this exact if-condition form.
//
// Rules:
//   - rules/memory/ownership.md — §21 "is available and is not available"
//   - rules/corrections/applied/correction30-20260828.md — §§1–3 availability refinement
type AvailabilityExpression struct {
	Token   lexer.Token
	Place   Expression
	Negated bool
	Group   *StateTestGroup
}

func (ae *AvailabilityExpression) expressionNode() {}

func (ae *AvailabilityExpression) TokenLiteral() string { return ae.Token.Lexeme }

func (ae *AvailabilityExpression) String() string {
	if ae == nil || ae.Place == nil {
		return ""
	}
	operator := " is available"
	if ae.Negated {
		operator = " is not available"
	}
	return ae.Place.String() + operator
}

// NullTestExpression is the unsafe-only `subject is null` raw-pointer test
// from rules/platform/ffi.md §11. NullToken retains the sentinel spelling.
type NullTestExpression struct {
	Token     lexer.Token
	Subject   Expression
	NullToken lexer.Token
	// Negated marks `subject is not null` (MD-024 §5.3).
	Negated bool
	Group   *StateTestGroup
}

func (nt *NullTestExpression) expressionNode() {}

func (nt *NullTestExpression) TokenLiteral() string { return nt.Token.Lexeme }

func (nt *NullTestExpression) String() string {
	if nt == nil || nt.Subject == nil {
		return ""
	}
	if nt.Negated {
		return nt.Subject.String() + " is not null"
	}
	return nt.Subject.String() + " is null"
}

type RangeExpression struct {
	Token     lexer.Token
	Start     Expression
	End       Expression
	Exclusive bool
}

func (re *RangeExpression) expressionNode() {}

func (re *RangeExpression) TokenLiteral() string {
	return re.Token.Lexeme
}

func (re *RangeExpression) String() string {
	start := ""
	if re.Start != nil {
		start = re.Start.String()
	}
	end := ""
	if re.End != nil {
		end = re.End.String()
	}
	operator := ".."
	if re.Exclusive {
		operator = "..<"
	}
	return start + operator + end
}

// BitExtractionExpression is the compiler-known explicit low-bit extraction
// `bit[Width](Value)`: the unsigned value of the Width least-significant bits
// of an integer source (registers.md, types.md; MD-046/MD-056). It is neither
// a call, a conversion nor a `bit[N]` value type.
// QuantityLiteral is a numeric literal immediately followed by a unit
// annotation, such as `5<s>` or `0.5<ns>`: one unit-bearing numeric quantity
// whose carrier comes from the expected unit-bearing type or the unit's
// default carrier. A leading sign is an ordinary prefix expression.
//
// Rules:
//   - rules/types/units.md — "Quantity literals"
//   - rules/foundations/grammar.md — "Quantity literals"
type QuantityLiteral struct {
	// Token is the numeric literal token.
	Token lexer.Token
	// Value is the *IntegerLiteral or *FloatLiteral.
	Value Expression
	// UnitToken is the opening `<` of the annotation.
	UnitToken      lexer.Token
	Unit           string
	UnitExpression *UnitExpression
	// EndToken is the closing `>`.
	EndToken lexer.Token
}

func (ql *QuantityLiteral) expressionNode() {}

func (ql *QuantityLiteral) TokenLiteral() string {
	return ql.Token.Lexeme
}

func (ql *QuantityLiteral) String() string {
	value := "<nil>"
	if ql.Value != nil {
		value = ql.Value.String()
	}
	return value + "<" + ql.Unit + ">"
}

// UnitReferenceExpression is the qualified unit reference `<U>` in
// expression position: the callee of a unit conversion `<U>(value)` or the
// object of a unit member access `<U>.Member` (MD-040).
type UnitReferenceExpression struct {
	// Token is the opening `<`; EndToken the closing `>`.
	Token          lexer.Token
	Unit           string
	UnitExpression *UnitExpression
	EndToken       lexer.Token
}

func (ur *UnitReferenceExpression) expressionNode() {}

func (ur *UnitReferenceExpression) TokenLiteral() string {
	return ur.Token.Lexeme
}

func (ur *UnitReferenceExpression) String() string {
	return "<" + ur.Unit + ">"
}

type BitExtractionExpression struct {
	// ArgumentsOpen is the real call parenthesis, retained for source-aware
	// signature help without reconstructing the callee grammar.
	// Rules: rules/tooling/lsp.md — "Signature help", "Invalid regions".
	ArgumentsOpen lexer.Token

	Token lexer.Token
	Width Expression
	Value Expression
	// Unit is the optional `<U>` suffix of `bit[N](value)<U>` (MD-046):
	// UnitToken is its `<`, EndToken its `>`.
	UnitToken      lexer.Token
	Unit           string
	UnitExpression *UnitExpression
	EndToken       lexer.Token
}

func (be *BitExtractionExpression) expressionNode() {}

func (be *BitExtractionExpression) TokenLiteral() string {
	return be.Token.Lexeme
}

func (be *BitExtractionExpression) String() string {
	width, value := "<nil>", "<nil>"
	if be.Width != nil {
		width = be.Width.String()
	}
	if be.Value != nil {
		value = be.Value.String()
	}
	suffix := ""
	if be.Unit != "" {
		suffix = "<" + be.Unit + ">"
	}
	return "bit[" + width + "](" + value + ")" + suffix
}

type ConversionExpression struct {
	// ArgumentsOpen is the real call parenthesis, retained for source-aware
	// signature help without reconstructing the callee grammar.
	// Rules: rules/tooling/lsp.md — "Signature help", "Invalid regions".
	ArgumentsOpen lexer.Token

	Token lexer.Token
	Type  *TypeReference
	Value Expression
	// Rounding is the optional second argument, a RoundingMode, of
	// `T<U>(value, RoundingMode.M)` (MD-047).
	Rounding Expression
}

func (ce *ConversionExpression) expressionNode() {}

func (ce *ConversionExpression) TokenLiteral() string {
	return ce.Token.Lexeme
}

func (ce *ConversionExpression) String() string {
	value := "<nil>"
	if ce.Value != nil {
		value = ce.Value.String()
	}

	target := ce.Type.Name
	if ce.Type.Unit != "" {
		target += "<" + ce.Type.Unit + ">"
	}
	if ce.Rounding != nil {
		value += ", " + ce.Rounding.String()
	}
	return target + "(" + value + ")"
}

type CallExpression struct {
	Token            lexer.Token
	Callee           Expression
	Function         *Identifier
	GenericArguments []*TypeReference
	Arguments        []Expression
	// ArgumentsOpen is the real opening parenthesis of the argument list,
	// used by formatter roles for multiline trailing commas.
	ArgumentsOpen lexer.Token
	// Unsafe is the direct `unsafe` prefix of a single-call authorization
	// (`unsafe pointer.Read()`); its Type is lexer.UNSAFE only when present.
	// It authorizes exactly this call, not its arguments or receiver.
	// Rules: rules/memory/unsafe.md § 4; rules/foundations/grammar.md (MD-079).
	Unsafe lexer.Token
}

// HasUnsafePrefix reports whether the call is written in the direct
// single-call `unsafe` form.
func (ce *CallExpression) HasUnsafePrefix() bool {
	return ce != nil && ce.Unsafe.Type == lexer.UNSAFE
}

// NewExpression selects lifecycle construction for Type. It is deliberately
// distinct from CallExpression so semantic analysis cannot confuse `new T()`
// with conversion syntax such as `T(value)`.
type NewExpression struct {
	Token     lexer.Token
	Type      *TypeReference
	Arguments []Expression
	// ArgumentsOpen is the real opening parenthesis of the argument list,
	// used by formatter roles for multiline trailing commas.
	ArgumentsOpen lexer.Token
	// ArgumentsClose is the parser-owned closing delimiter. A zero token
	// keeps recovery syntax distinct from a completed empty construction.
	ArgumentsClose lexer.Token
}

func (ne *NewExpression) expressionNode() {}

func (ne *NewExpression) TokenLiteral() string { return ne.Token.Lexeme }

func (ne *NewExpression) String() string {
	target := "<nil>"
	if ne.Type != nil {
		target = constructionTypeReferenceString(ne.Type)
	}
	parts := make([]string, 0, len(ne.Arguments))
	for _, argument := range ne.Arguments {
		parts = append(parts, argument.String())
	}
	return "new " + target + "(" + strings.Join(parts, ", ") + ")"
}

func constructionTypeReferenceString(ref *TypeReference) string {
	if ref == nil {
		return "<nil>"
	}
	if ref.ElementType != nil {
		length := ""
		if !ref.Slice && ref.ArrayLengthExpression != nil {
			length = ref.ArrayLengthExpression.String()
		}
		return constructionTypeReferenceString(ref.ElementType) + "[" + length + "]"
	}
	name := ref.Name
	if ref.UnitOnly {
		name = "<" + ref.Unit + ">"
	} else if ref.Unit != "" {
		name += "<" + ref.Unit + ">"
	}
	arguments := make([]string, 0, len(ref.TypeArgs)+len(ref.ConstArgs))
	for _, argument := range ref.TypeArgs {
		arguments = append(arguments, constructionTypeReferenceString(argument))
	}
	for _, argument := range ref.ConstArgs {
		arguments = append(arguments, argument.String())
	}
	name = TypeArgumentText(name, ref.OwnerArguments, arguments)
	if ref.Ref {
		prefix := "ref "
		if ref.MutableRef {
			prefix = "ref mut "
		}
		name = prefix + name
	}
	return name
}

func (ce *CallExpression) expressionNode() {}

func (ce *CallExpression) TokenLiteral() string {
	return ce.Token.Lexeme
}

func (ce *CallExpression) String() string {
	name := "<nil>"
	if ce.Callee != nil {
		name = ce.Callee.String()
	} else if ce.Function != nil {
		name = ce.Function.Value
	}

	out := name
	if ce.HasUnsafePrefix() {
		out = "unsafe " + out
	}
	if len(ce.GenericArguments) > 0 {
		out += "["
		for i, arg := range ce.GenericArguments {
			if i > 0 {
				out += ", "
			}
			out += arg.Name
		}
		out += "]"
	}
	out += "("
	for i, arg := range ce.Arguments {
		if i > 0 {
			out += ", "
		}
		out += arg.String()
	}
	out += ")"
	return out
}

type RuntimeCallExpression struct {
	// ArgumentsOpen is the real call parenthesis, retained for source-aware
	// signature help without reconstructing the callee grammar.
	// Rules: rules/tooling/lsp.md — "Signature help", "Invalid regions".
	ArgumentsOpen lexer.Token

	Token     lexer.Token
	Name      string
	Arguments []Expression
}

func (rce *RuntimeCallExpression) expressionNode() {}

func (rce *RuntimeCallExpression) TokenLiteral() string {
	return rce.Token.Lexeme
}

func (rce *RuntimeCallExpression) String() string {
	out := "@" + rce.Name + "("
	for i, arg := range rce.Arguments {
		if i > 0 {
			out += ", "
		}
		out += arg.String()
	}
	out += ")"
	return out
}

type OkExpression struct {
	Token     lexer.Token
	Value     Expression
	Arguments []Expression
	// ArgumentsOpen is the real opening parenthesis of the argument list,
	// used by formatter roles for multiline trailing commas.
	ArgumentsOpen lexer.Token
}

func (oe *OkExpression) expressionNode() {}

func (oe *OkExpression) TokenLiteral() string {
	return oe.Token.Lexeme
}

func (oe *OkExpression) String() string {
	value := "<nil>"
	if oe.Value != nil {
		value = oe.Value.String()
	}
	return "Ok(" + value + ")"
}

type ErrExpression struct {
	Token     lexer.Token
	Value     Expression
	Arguments []Expression
	// ArgumentsOpen is the real opening parenthesis of the argument list,
	// used by formatter roles for multiline trailing commas.
	ArgumentsOpen lexer.Token
}

func (ee *ErrExpression) expressionNode() {}

func (ee *ErrExpression) TokenLiteral() string {
	return ee.Token.Lexeme
}

func (ee *ErrExpression) String() string {
	value := "<nil>"
	if ee.Value != nil {
		value = ee.Value.String()
	}
	return "Err(" + value + ")"
}

type TryExpression struct {
	Token      lexer.Token
	Expression Expression
	Handlers   []*TryHandler
	// HandlersOpen distinguishes the handler list from operand value literals
	// and handler-pattern braces for parser-owned formatter roles (§19).
	HandlersOpen lexer.Token
}

func (te *TryExpression) expressionNode() {}

func (te *TryExpression) TokenLiteral() string {
	return te.Token.Lexeme
}

func (te *TryExpression) String() string {
	if te.Expression == nil {
		return "try <nil>"
	}
	return "try " + te.Expression.String()
}

// TryHandler is one local alternate/failure handler of a try expression.
// Guard is the optional `where` condition and GuardToken its keyword.
//
// Rules:
//   - rules/errors/errorhandling.md — §15 "Local try handlers", §19 "Guards"
type TryHandler struct {
	Token      lexer.Token
	Pattern    Expression
	GuardToken lexer.Token
	Guard      Expression
	ArrowToken lexer.Token
	Body       Expression
	ReturnBody *ReturnStatement
	BlockBody  *BlockStatement
	Invalid    bool
	Recovery   *RecoveryInfo
	// ErrPattern is the structured MD-029 error pattern when the handler uses
	// a payload, field or contextual `.Variant` selection that the expression
	// form of Pattern cannot represent.
	ErrPattern *MatchPattern
}

type MatchStatement struct {
	Token lexer.Token
	Match *MatchExpression
}

func (ms *MatchStatement) statementNode() {}

func (ms *MatchStatement) TokenLiteral() string {
	return ms.Token.Lexeme
}

type MatchExpression struct {
	Token   lexer.Token
	Subject Expression
	Arms    []*MatchArm
	// OptionAbsenceTest marks the parser lowering of `value is [not] None`
	// into a two-arm bool match; Negated and Group describe that source test.
	OptionAbsenceTest    bool
	OptionAbsenceNegated bool
	Group                *StateTestGroup
}

type MatchPatternKind string

const (
	MatchPatternInvalid  MatchPatternKind = "invalid"
	MatchPatternCatchAll MatchPatternKind = "catch-all"
	MatchPatternEmpty    MatchPatternKind = "empty"
	MatchPatternVariant  MatchPatternKind = "variant"
	MatchPatternFields   MatchPatternKind = "fields"
)

type MatchBindingMode string

const (
	MatchBindingValue      MatchBindingMode = "value"
	MatchBindingSharedRef  MatchBindingMode = "ref"
	MatchBindingMutableRef MatchBindingMode = "ref-mut"
)

// MatchPattern is deliberately not an Expression. Sec 0.1 match syntax is a
// closed structural grammar, so arbitrary value expressions cannot enter the
// AST through a pattern position.
type MatchPattern struct {
	Token     lexer.Token
	Kind      MatchPatternKind
	Name      string
	NameToken lexer.Token
	Binding   *MatchPatternBinding
	// ErrorVariant holds the qualified concrete error variant of an
	// `Err(ErrorType.Variant)` narrowing pattern
	// (rules/control-flow/flowcontrol_match.md "Open error narrowing").
	ErrorVariant *MemberExpression
	// ContextualErrorVariant is the `.Variant` of `Err(.Variant...)`, whose
	// error type comes from the subject or protected failure channel (MD-029).
	ContextualErrorVariant *Identifier
	// ErrorPayload is the shallow payload pattern of an error variant:
	// `Err(E.Variant(binding))` (Kind variant with Binding) or
	// `Err(E.Variant { fields })` (Kind fields). Its Name is the variant name.
	// Rules: rules/foundations/grammar.md — "Try expression" ErrPattern.
	ErrorPayload *MatchPattern
	Fields       []*MatchFieldPattern
	Invalid      bool
	Recovery     *RecoveryInfo
}

type MatchPatternBinding struct {
	Token lexer.Token
	Name  *Identifier
	Mode  MatchBindingMode
}

type MatchFieldPattern struct {
	Token   lexer.Token
	Field   *Identifier
	Binding *MatchPatternBinding
}

// Bindings lists every binding the pattern introduces: its own, those of its
// named fields and those of an error variant's payload pattern.
// Rules: rules/control-flow/flowcontrol_match.md — § 14.
func (mp *MatchPattern) Bindings() []*MatchPatternBinding {
	if mp == nil {
		return nil
	}
	var bindings []*MatchPatternBinding
	if mp.Binding != nil && mp.Binding.Name != nil {
		bindings = append(bindings, mp.Binding)
	}
	for _, field := range mp.Fields {
		if field != nil && field.Binding != nil && field.Binding.Name != nil {
			bindings = append(bindings, field.Binding)
		}
	}
	return append(bindings, mp.ErrorPayload.Bindings()...)
}

func (mp *MatchPattern) TokenLiteral() string {
	if mp == nil {
		return ""
	}
	return mp.Token.Lexeme
}

func (mp *MatchPattern) String() string {
	if mp == nil {
		return "<nil-pattern>"
	}
	switch mp.Kind {
	case MatchPatternCatchAll:
		return "_"
	case MatchPatternEmpty:
		return "empty"
	case MatchPatternVariant:
		if selector := mp.errorSelectorString(); selector != "" {
			return mp.Name + "(" + selector + ")"
		}
		if mp.Binding == nil {
			return mp.Name
		}
		return mp.Name + "(" + mp.Binding.String() + ")"
	case MatchPatternFields:
		fields := make([]string, 0, len(mp.Fields))
		for _, field := range mp.Fields {
			if field == nil || field.Field == nil {
				continue
			}
			text := field.Field.Value
			if field.Binding != nil && (field.Binding.Name == nil || field.Binding.Name.Value != field.Field.Value || field.Binding.Mode != MatchBindingValue) {
				text += ": " + field.Binding.String()
			}
			fields = append(fields, text)
		}
		return mp.Name + " { " + strings.Join(fields, ", ") + " }"
	default:
		return "<invalid-pattern>"
	}
}

// errorSelectorString spells an MD-029 error selection with its optional
// shallow payload pattern, or "" for other patterns.
func (mp *MatchPattern) errorSelectorString() string {
	selector := ""
	switch {
	case mp.ContextualErrorVariant != nil:
		selector = "." + mp.ContextualErrorVariant.Value
	case mp.ErrorVariant != nil:
		selector = mp.ErrorVariant.String()
	default:
		return ""
	}
	payload := mp.ErrorPayload
	switch {
	case payload == nil:
		return selector
	case payload.Kind == MatchPatternFields:
		fields := strings.TrimPrefix(payload.String(), payload.Name)
		if len(payload.Fields) == 0 {
			fields = " {}"
		}
		return selector + fields
	case payload.Binding != nil:
		return selector + "(" + payload.Binding.String() + ")"
	}
	return selector
}

func (binding *MatchPatternBinding) String() string {
	if binding == nil || binding.Name == nil {
		return "<invalid-binding>"
	}
	switch binding.Mode {
	case MatchBindingSharedRef:
		return "ref " + binding.Name.Value
	case MatchBindingMutableRef:
		return "ref mut " + binding.Name.Value
	default:
		return binding.Name.Value
	}
}

// Expression preserves compatibility for analysis and legacy generators while
// they consume the new closed pattern AST. It can only produce canonical
// shapes represented by MatchPattern.
func (mp *MatchPattern) Expression() Expression {
	if mp == nil || mp.Invalid {
		return nil
	}
	switch mp.Kind {
	case MatchPatternCatchAll, MatchPatternEmpty:
		value := "_"
		if mp.Kind == MatchPatternEmpty {
			value = "empty"
		}
		return &Identifier{Token: mp.Token, Value: value}
	case MatchPatternVariant:
		base := matchPatternNameExpression(mp.Token, mp.NameToken, mp.Name)
		if mp.Name == "Err" && mp.ContextualErrorVariant != nil {
			return &ErrExpression{Token: mp.Token, Value: mp.ContextualErrorVariant, Arguments: []Expression{mp.ContextualErrorVariant}}
		}
		if mp.Name == "Err" && mp.ErrorVariant != nil {
			return &ErrExpression{Token: mp.Token, Value: mp.ErrorVariant, Arguments: []Expression{mp.ErrorVariant}}
		}
		if mp.Binding == nil {
			return base
		}
		binding := mp.Binding.Expression()
		if mp.Name == "Ok" {
			return &OkExpression{Token: mp.Token, Value: binding, Arguments: []Expression{binding}}
		}
		if mp.Name == "Err" {
			return &ErrExpression{Token: mp.Token, Value: binding, Arguments: []Expression{binding}}
		}
		return &CallExpression{Token: mp.Token, Callee: base, Arguments: []Expression{binding}}
	case MatchPatternFields:
		literal := &StructLiteral{Token: mp.Token, Type: &TypeReference{Token: mp.Token, Name: mp.Name}}
		for _, field := range mp.Fields {
			if field == nil || field.Field == nil || field.Binding == nil {
				continue
			}
			literal.Fields = append(literal.Fields, &StructLiteralField{Token: field.Token, Name: field.Field, Value: field.Binding.Expression()})
		}
		return literal
	default:
		return nil
	}
}

func (binding *MatchPatternBinding) Expression() Expression {
	if binding == nil || binding.Name == nil {
		return nil
	}
	if binding.Mode == MatchBindingValue {
		return binding.Name
	}
	return &RefExpression{Token: binding.Token, Mutable: binding.Mode == MatchBindingMutableRef, Value: binding.Name}
}

func matchPatternNameExpression(token, nameToken lexer.Token, name string) Expression {
	separator := strings.LastIndex(name, ".")
	if separator < 0 {
		return &Identifier{Token: token, Value: name}
	}
	object := &Identifier{Token: token, Value: name[:separator]}
	propertyToken := nameToken
	if propertyToken.Lexeme == "" {
		propertyToken = token
		propertyToken.Lexeme = name[separator+1:]
	}
	memberToken := propertyToken
	memberToken.Lexeme = "."
	if memberToken.Column > token.Column {
		memberToken.Column--
	}
	return &MemberExpression{Token: memberToken, Object: object, Property: &Identifier{Token: propertyToken, Value: propertyToken.Lexeme}}
}

func (me *MatchExpression) expressionNode() {}

func (me *MatchExpression) TokenLiteral() string {
	return me.Token.Lexeme
}

func (me *MatchExpression) String() string {
	if me.Subject == nil {
		return "match <nil>"
	}
	return "match " + me.Subject.String()
}

type MatchArm struct {
	Token      lexer.Token
	Pattern    *MatchPattern
	WhereToken lexer.Token
	Guard      Expression
	ArrowToken lexer.Token
	Body       Expression
	ReturnBody *ReturnStatement
	BlockBody  *BlockStatement
	Invalid    bool
	Recovery   *RecoveryInfo
}

type ImplStatement struct {
	Token lexer.Token
	// Attributes are the source-selection attributes (@target, @when)
	// written before this top-level statement (attributes.md §§ 16, 26).
	Attributes []*Attribute
	Extends    bool
	Target     *TypeReference
	Implements []*TypeReference
	Members    []ImplMember
	// NestedOwner names the enclosing type of an impl written inside another
	// impl. The parser places such an impl directly after its owner's, with
	// the qualified target name `Owner.Name` (impl.md § 10).
	NestedOwner string
	// NestedDepth counts the impls this one is written inside.
	NestedDepth int
	// ConformanceRecovery records an already diagnosed implements clause on
	// an extension; Sema must not repeat the parser diagnostic (parser_recovery.md §17).
	ConformanceRecovery *RecoveryInfo
}

func (is *ImplStatement) statementNode() {}

func (is *ImplStatement) TokenLiteral() string {
	return is.Token.Lexeme
}

type ImplMember interface {
	Node
	implMemberNode()
}

// InitDeclaration is a lifecycle member. ErrorType describes construction
// failure only; successful completion produces the enclosing impl target.
type InitDeclaration struct {
	Token lexer.Token
	// Attributes are written immediately before `init` (`@noPanic`, MD-030).
	Attributes    []*Attribute
	ParameterOpen lexer.Token
	Parameters    []*Parameter
	ErrorType     *TypeReference
	Body          *BlockStatement
}

func (id *InitDeclaration) implMemberNode() {}

func (id *InitDeclaration) TokenLiteral() string { return id.Token.Lexeme }

// FreeDeclaration is the custom lifecycle cleanup member `free { ... }` of an
// impl. It has no name, parameters, or return type and is never callable.
//
// Rules:
//   - rules/declarations/impl.md — §19 "`free`"
//   - rules/foundations/grammar.md — FreeDeclaration
type FreeDeclaration struct {
	Token lexer.Token
	// Attributes are written immediately before `free` (`@noPanic`, MD-030).
	Attributes []*Attribute
	Body       *BlockStatement
}

func (fd *FreeDeclaration) implMemberNode() {}

func (fd *FreeDeclaration) TokenLiteral() string { return fd.Token.Lexeme }

// InvalidMember retains a malformed or disallowed impl/interface member and the exact
// region skipped while finding the next member boundary.
type InvalidMember struct {
	Token    lexer.Token
	Message  string
	Recovery *RecoveryInfo
}

func (im *InvalidMember) implMemberNode() {}

func (im *InvalidMember) TokenLiteral() string { return im.Token.Lexeme }

type UnitMetadataDeclaration struct {
	Token lexer.Token
	Name  string
	Value []lexer.Token
}

func (umd *UnitMetadataDeclaration) implMemberNode() {}

func (umd *UnitMetadataDeclaration) TokenLiteral() string {
	return umd.Token.Lexeme
}

type PropertyDeclaration struct {
	Token  lexer.Token
	Name   *Identifier
	Type   *TypeReference
	Static bool
	Getter *BlockStatement
	// GetterAttributes are written immediately before `get`; they apply to
	// the getter only, never to the property or its setter (MD-030).
	GetterAttributes []*Attribute
	Setter           *PropertySetter
	// InvalidAccessors retains malformed source without inventing a get or set.
	// Rules: rules/compiler/parser_recovery.md §§14,44.
	InvalidAccessors []*InvalidMember
}

func (pd *PropertyDeclaration) implMemberNode() {}

func (pd *PropertyDeclaration) TokenLiteral() string {
	return pd.Token.Lexeme
}

type EventDeclaration struct {
	Token   lexer.Token
	Name    *Identifier
	Storage *Identifier
}

func (ed *EventDeclaration) implMemberNode() {}

func (ed *EventDeclaration) TokenLiteral() string {
	return ed.Token.Lexeme
}

// PropertySetter is one set or try set accessor. ErrorType is the explicit
// error contract written after the value parameter of a fallible setter.
//
// Rules:
//   - rules/errors/errorhandling.md — §24 "Fallible property setters"
type PropertySetter struct {
	Token lexer.Token
	// Attributes are written immediately before `set` or `try set` (MD-030).
	Attributes []*Attribute
	Fallible   bool
	Parameter  *Identifier
	ErrorType  *TypeReference
	Body       *BlockStatement
	Invalid    bool
	Recovery   *RecoveryInfo
}

type BlockStatement struct {
	// EndToken retains the actual closing brace or recovery endpoint.
	EndToken   lexer.Token
	Token      lexer.Token
	Tokens     []lexer.Token
	Statements []Statement
}

func (bs *BlockStatement) TokenLiteral() string {
	return bs.Token.Lexeme
}

type MemberExpression struct {
	Token    lexer.Token
	Object   Expression
	Property *Identifier
	// OwnerGenericArguments preserves the generic-owner interpretation of the
	// syntactically ambiguous E[T].Member form. Object retains the ordinary
	// indexed-expression interpretation so Sema can choose from resolved types.
	OwnerGenericArguments []*TypeReference
}

func (me *MemberExpression) expressionNode() {}

func (me *MemberExpression) TokenLiteral() string {
	return me.Token.Lexeme
}

func (me *MemberExpression) String() string {
	// Recovery may leave parts missing; printing must never panic.
	owner := ""
	if me.Object != nil {
		owner = me.Object.String()
	}
	if me.Property == nil {
		return owner + "."
	}
	if _, indexed := me.Object.(*IndexExpression); !indexed && len(me.OwnerGenericArguments) > 0 {
		arguments := make([]string, 0, len(me.OwnerGenericArguments))
		for _, argument := range me.OwnerGenericArguments {
			arguments = append(arguments, constructionTypeReferenceString(argument))
		}
		owner += "[" + strings.Join(arguments, ", ") + "]"
	}
	return owner + "." + me.Property.Value
}

type ArrayLiteral struct {
	Token    lexer.Token
	Elements []Expression
}

func (al *ArrayLiteral) expressionNode() {}

func (al *ArrayLiteral) TokenLiteral() string {
	return al.Token.Lexeme
}

func (al *ArrayLiteral) String() string {
	// A builder keeps this linear: generated tables have tens of thousands
	// of elements, and repeated concatenation made it quadratic.
	var out strings.Builder
	out.WriteByte('[')
	for i, element := range al.Elements {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(element.String())
	}
	out.WriteByte(']')
	return out.String()
}

type SpreadExpression struct {
	Token lexer.Token
	Value Expression
}

func (se *SpreadExpression) expressionNode() {}

func (se *SpreadExpression) TokenLiteral() string {
	return se.Token.Lexeme
}

func (se *SpreadExpression) String() string {
	if se.Value == nil {
		return "<nil>..."
	}
	return se.Value.String() + "..."
}

// IndexExpression is `value[index]`, or a named function with explicit generic
// arguments used as a value, `Convert[int, string]`. One argument that is also
// a valid index stays in Index, and Sema decides from what Left names. Only a
// list that cannot be an index is kept in TypeArguments; Index then names its
// first argument.
// Rules: rules/declarations/generics.md — § 28;
// rules/foundations/grammar.md — IndexExpression.
type IndexExpression struct {
	Token         lexer.Token
	Left          Expression
	Index         Expression
	TypeArguments []*TypeReference
}

func (ie *IndexExpression) expressionNode() {}

func (ie *IndexExpression) TokenLiteral() string {
	return ie.Token.Lexeme
}

func (ie *IndexExpression) String() string {
	if len(ie.TypeArguments) > 0 {
		arguments := make([]string, len(ie.TypeArguments))
		for index, argument := range ie.TypeArguments {
			arguments[index] = constructionTypeReferenceString(argument)
		}
		return ie.Left.String() + "[" + strings.Join(arguments, ", ") + "]"
	}
	return ie.Left.String() + "[" + ie.Index.String() + "]"
}

type SliceExpression struct {
	Token      lexer.Token
	Left       Expression
	RangeToken lexer.Token
	Start      Expression
	End        Expression
	Exclusive  bool
}

func (se *SliceExpression) expressionNode() {}

func (se *SliceExpression) TokenLiteral() string {
	return se.Token.Lexeme
}

func (se *SliceExpression) String() string {
	start := ""
	if se.Start != nil {
		start = se.Start.String()
	}
	end := ""
	if se.End != nil {
		end = se.End.String()
	}
	operator := ".."
	if se.Exclusive {
		operator = "..<"
	}
	return se.Left.String() + "[" + start + operator + end + "]"
}

type RefExpression struct {
	Token   lexer.Token
	Mutable bool
	Value   Expression
}

func (re *RefExpression) expressionNode() {}

func (re *RefExpression) TokenLiteral() string {
	return re.Token.Lexeme
}

func (re *RefExpression) String() string {
	if re.Mutable {
		return "ref mut " + re.Value.String()
	}
	return "ref " + re.Value.String()
}

type StructLiteral struct {
	Token  lexer.Token
	Type   *TypeReference
	Fields []*StructLiteralField
	// InvalidItems preserve malformed field/spread positions without inventing
	// a field name or giving them semantic membership in Fields.
	// Rules: rules/compiler/parser_recovery.md §§14.4,37.2.
	InvalidItems []*InvalidExpression
	// Open is the real opening brace of the field list when parsed from
	// source, used by formatter roles for multiline trailing commas.
	Open lexer.Token
}

func (sl *StructLiteral) expressionNode() {}

func (sl *StructLiteral) TokenLiteral() string {
	return sl.Token.Lexeme
}

func (sl *StructLiteral) String() string {
	return sl.Type.Name + "{...}"
}

// CollectionLiteral is the compiler-known empty collection literal
// `list[T] {}` or `list[T, Capacity] {}`. It is a collection literal, not a
// struct literal; the brace pair carries no elements. Invalid records a
// recovered literal whose braces contained unsupported elements.
//
// Rules:
//   - rules/collections/collections.md — §13.3 canonical explicit empty forms
//   - rules/types/default_values.md — "List defaults"
type CollectionLiteral struct {
	Token   lexer.Token
	Type    *TypeReference
	Open    lexer.Token
	Close   lexer.Token
	Invalid bool
}

func (cl *CollectionLiteral) expressionNode() {}

func (cl *CollectionLiteral) TokenLiteral() string {
	return cl.Token.Lexeme
}

func (cl *CollectionLiteral) String() string {
	if cl.Type == nil {
		return "list {}"
	}
	return cl.Type.Name + "[...] {}"
}

// BlockExpression is a Sec 0.1.1 value-producing block (grammar.md § 67A):
// `{ statements }` in an expression position, or `unsafe { statements }`
// when Unsafe is set. Token is its first token (`{` or `unsafe`), Open and
// Body.EndToken its braces. Its value comes only from returns whose
// BlockTarget is Open.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(1)–(4)
type BlockExpression struct {
	Token  lexer.Token
	Unsafe lexer.Token
	Open   lexer.Token
	Body   *BlockStatement
}

func (be *BlockExpression) expressionNode() {}

func (be *BlockExpression) TokenLiteral() string {
	return be.Token.Lexeme
}

func (be *BlockExpression) String() string {
	prefix := ""
	if be.Unsafe.Type != "" {
		prefix = "unsafe "
	}
	return prefix + "{ ... }"
}

// SetLiteral is the Sec 0.1.1 set literal `{ e1, e2 }`, `set[T] { ... }` or
// `set[T, Capacity] { ... }`. Type is nil for the contextual form. The node
// keeps source element order, its braces, every separating comma and whether
// a trailing comma was written; it never evaluates element equality.
//
// Rules:
//   - rules/foundations/grammar.md — § 72A, § 67A(3)
//   - rules/collections/collections.md — § 15.1A
type SetLiteral struct {
	Token         lexer.Token
	Type          *TypeReference
	Open          lexer.Token
	Close         lexer.Token
	Elements      []Expression
	Commas        []lexer.Token
	TrailingComma bool
	Invalid       bool
}

func (sl *SetLiteral) expressionNode() {}

func (sl *SetLiteral) TokenLiteral() string {
	return sl.Token.Lexeme
}

func (sl *SetLiteral) String() string {
	var out strings.Builder
	if sl.Type != nil {
		out.WriteString("set[...] ")
	}
	out.WriteByte('{')
	for i, element := range sl.Elements {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteByte(' ')
		if element != nil {
			out.WriteString(element.String())
		}
	}
	if len(sl.Elements) > 0 {
		out.WriteByte(' ')
	}
	out.WriteByte('}')
	return out.String()
}

type StructLiteralField struct {
	// SynthesizedDefault distinguishes an omitted field materialized by Sema
	// from source syntax across reanalysis. Rules: rules/declarations/unions.md §5.4.
	SynthesizedDefault bool
	Token              lexer.Token
	Name               *Identifier
	Value              Expression
	Spread             bool
	// Positional marks a shaped metadata or CpuSet literal component. Value
	// is source-owned; Name is a synthetic private component key, not a field.
	// Rules: rules/collections/shaped-types.md §§4.1,6.0,15.3 (MD-016);
	// rules/concurrency/threads.md §7(2).
	Positional bool
}

type SpawnExpression struct {
	Token lexer.Token
	// EndToken is the real operand/body end or recovery endpoint, preserving
	// the complete child-expression span. Rules: rules/concurrency/spawn.md §25(5).
	EndToken  lexer.Token
	KindToken lexer.Token
	Kind      string
	// Configuration retains a named physical-thread configuration separately
	// from the child callable. Rules: rules/concurrency/threads.md §10;
	// rules/concurrency/spawn.md §4.
	Configuration Expression
	// InlineConfiguration retains contextual braces without inventing a source
	// type name. Rules: rules/concurrency/threads.md — §11.
	InlineConfiguration bool
	Value               Expression
	Body                *BlockStatement
}

func (se *SpawnExpression) expressionNode() {}

func (se *SpawnExpression) TokenLiteral() string {
	return se.Token.Lexeme
}

// String renders execution kind, named configuration and child operand without
// dropping the configuration's ordinary ownership-transfer marker.
// Rules: rules/concurrency/spawn.md — §§2,4;
// rules/concurrency/threads.md — §10(3).
func (se *SpawnExpression) String() string {
	prefix := "spawn"
	if se.Kind != "" && se.Kind != "task" {
		prefix += " " + se.Kind
	}
	if se.Value != nil {
		if se.Configuration != nil {
			if se.InlineConfiguration {
				prefix += " {...}"
			} else {
				prefix += " " + se.Configuration.String()
			}
		}
		return prefix + " " + se.Value.String()
	}
	return prefix + " {...}"
}

type AwaitExpression struct {
	Token lexer.Token
	Value Expression
}

func (ae *AwaitExpression) expressionNode() {}

func (ae *AwaitExpression) TokenLiteral() string {
	return ae.Token.Lexeme
}

func (ae *AwaitExpression) String() string {
	if ae.Value == nil {
		return "await <nil>"
	}
	return "await " + ae.Value.String()
}

// StateTestOf reports whether expr is an `is` state test written in source:
// a union/Option variant or empty test, an availability test, a null test,
// the lowered Option None test, or an Option binding test. It returns the
// `is` token, whether the test is negated, and its enclosing group.
func StateTestOf(expr Expression) (lexer.Token, bool, *StateTestGroup, bool) {
	switch node := expr.(type) {
	case *StateTestExpression:
		return node.Token, node.Negated, node.Group, true
	case *AvailabilityExpression:
		return node.Token, node.Negated, node.Group, true
	case *NullTestExpression:
		return node.Token, false, node.Group, true
	case *OptionBindingTestExpression:
		return node.Token, node.Negated, node.Group, true
	case *MatchExpression:
		if node.OptionAbsenceTest {
			return node.Token, node.OptionAbsenceNegated, node.Group, true
		}
	}
	return lexer.Token{}, false, nil, false
}

// SetStateTestGroup records the parentheses directly enclosing a state test.
func SetStateTestGroup(expr Expression, group *StateTestGroup) {
	switch node := expr.(type) {
	case *StateTestExpression:
		node.Group = group
	case *AvailabilityExpression:
		node.Group = group
	case *NullTestExpression:
		node.Group = group
	case *OptionBindingTestExpression:
		node.Group = group
	case *MatchExpression:
		if node.OptionAbsenceTest {
			node.Group = group
		}
	}
}

// SetArgumentsOpen records the opening parenthesis of a call-shaped
// expression's argument list.
func SetArgumentsOpen(expr Expression, open lexer.Token) {
	switch node := expr.(type) {
	case *CallExpression:
		node.ArgumentsOpen = open
	case *OkExpression:
		node.ArgumentsOpen = open
	case *ErrExpression:
		node.ArgumentsOpen = open
	case *NewExpression:
		node.ArgumentsOpen = open
	}
}

// StatementAttributes returns the attributes written before a top-level
// statement, for every statement kind that can carry them.
func StatementAttributes(statement Statement) []*Attribute {
	switch statement := statement.(type) {
	case *FunctionDeclaration:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *TypeDeclStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *EnumDeclaration:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *LetStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *LetGroupStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *MLIRImportStatement:
		if statement != nil {
			return statement.Attributes
		}
	case *ImportStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *ImplStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *InterfaceDeclaration:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *UnitDeclStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *StructStatement:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *TestDeclaration:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	case *HardwareDeclaration:
		if statement == nil {
			return nil
		}
		return statement.Attributes
	}
	return nil
}
