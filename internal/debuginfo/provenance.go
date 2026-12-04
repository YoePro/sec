package debuginfo

import (
	"fmt"
	"path"
	"strings"
)

// SourceFileIdentity separates a compiler-owned module identity (including its
// package/dependency identity) and stable source-relative path from lookup paths.
// The producer supplies Module; this package never resolves module names or
// derives semantic identity from the host filesystem.
// Rules: rules/compiler/debug_information.md §§53–55.
type SourceFileIdentity struct {
	Module       string
	RelativePath string
}

// Validate requires an explicit identity and portable normalized relative path.
// This is an internal metadata encoding contract, not a source module grammar.
// Rules: rules/compiler/debug_information.md §§53(1)–(5),54(2).
func (file SourceFileIdentity) Validate() error {
	p := file.RelativePath
	if strings.TrimSpace(file.Module) == "" || p == "" || p == "." || path.IsAbs(p) ||
		path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") ||
		strings.ContainsAny(p, "\\\x00") || (len(p) >= 2 && p[1] == ':') {
		return fmt.Errorf("debug source identity requires a module identity and normalized relative path")
	}
	return nil
}

// SourcePosition retains one-based Unicode-scalar coordinates without converting
// them into a backend-specific line table or debugger protocol character units.
// Rules: rules/compiler/debug_information.md §§9–10;
// rules/foundations/lexical_structure.md §§1.3,25.
type SourcePosition struct {
	Line, Column uint64
}

// SourceRange keeps compiled content and semantic file identity together. End is
// exclusive when known; an all-zero End explicitly means unavailable, rather
// than a fabricated column. Lookup-path remapping never changes these facts.
// Rules: rules/compiler/debug_information.md §§9,10,53–55.
type SourceRange struct {
	File    SourceFileIdentity
	Content SourceContentIdentity
	Start   SourcePosition
	End     SourcePosition
}

// Validate checks a known source range; missing content/location evidence cannot
// become an apparently valid user-authored location.
// Rules: rules/compiler/debug_information.md §§7,9(2),55(1)–(3).
func (source SourceRange) Validate() error {
	if err := source.File.Validate(); err != nil {
		return err
	}
	if !source.Content.known || source.Start.Line == 0 || source.Start.Column == 0 {
		return fmt.Errorf("debug source range requires compiled content identity and start coordinates")
	}
	if source.End != (SourcePosition{}) && (source.End.Line == 0 || source.End.Column == 0 ||
		source.End.Line < source.Start.Line || (source.End.Line == source.Start.Line && source.End.Column < source.Start.Column)) {
		return fmt.Errorf("debug source range has an invalid end position")
	}
	return nil
}

// SourceOrigin distinguishes genuine user operations from generated machinery
// and user code observed through logical inlining. Zero carries no positive fact.
// Rules: rules/compiler/debug_information.md §§9–11,18.
type SourceOrigin uint8

const (
	UnknownOrigin SourceOrigin = iota
	UserAuthored
	Synthesized
	InlinedUser
)

// SemanticOperationIdentity and LexicalScopeIdentity are opaque compiler-owned
// identities. Producers preserve their canonical snapshot identity; the debug
// model never substitutes line numbers, mangled names or machine addresses.
// Rules: rules/compiler/debug_information.md §§9(2),10(3),13,18.
type SemanticOperationIdentity string
type LexicalScopeIdentity string

// InlineFrame retains an inlined callee's canonical identity and its call site.
// Chains are ordered outermost to innermost. Callable preserves any concrete
// specialization identity supplied by its producer, independently of code sharing.
// Rules: rules/compiler/debug_information.md §§18,32–36.
type InlineFrame struct {
	Callable string
	CallSite SourceRange
}

// SyntheticOrigin relates generated machinery to the source operation that
// caused it. It describes attribution, not an extra user step or stack frame.
// Rules: rules/compiler/debug_information.md §§9(4),11(2)–(3),15–17.
type SyntheticOrigin struct {
	Operation SemanticOperationIdentity
	Source    SourceRange
}

// SourceProvenance is independent of debug level, physical format and machine
// representation. Synthetic code may explicitly lack a meaningful source range;
// user and inlined user code must retain one. Generated code may also be inlined.
// Rules: rules/compiler/debug_information.md §§4(2),9–11,18,60.
type SourceProvenance struct {
	Range           SourceRange
	Origin          SourceOrigin
	InlineChain     []InlineFrame
	SyntheticOrigin *SyntheticOrigin
}

// Validate rejects inconsistent origin evidence rather than relabeling missing
// or synthetic provenance as user-authored code.
// Rules: rules/compiler/debug_information.md §§7,9–11,18.
func (source SourceProvenance) Validate() error {
	switch source.Origin {
	case UserAuthored:
		if len(source.InlineChain) != 0 {
			return fmt.Errorf("user provenance with an inline chain must retain inlined origin")
		}
	case Synthesized:
	case InlinedUser:
		if len(source.InlineChain) == 0 {
			return fmt.Errorf("inlined user provenance requires an inline chain")
		}
	default:
		return fmt.Errorf("unknown debug source origin %d", source.Origin)
	}
	if source.Origin != Synthesized || source.Range != (SourceRange{}) {
		if err := source.Range.Validate(); err != nil {
			return err
		}
	}
	if cause := source.SyntheticOrigin; cause != nil {
		if source.Origin != Synthesized || strings.TrimSpace(string(cause.Operation)) == "" {
			return fmt.Errorf("synthetic attribution requires synthesized origin and a source operation identity")
		}
		if err := cause.Source.Validate(); err != nil {
			return fmt.Errorf("synthetic source: %w", err)
		}
	}
	for index, frame := range source.InlineChain {
		if strings.TrimSpace(frame.Callable) == "" {
			return fmt.Errorf("inline frame %d has no callable identity", index)
		}
		if err := frame.CallSite.Validate(); err != nil {
			return fmt.Errorf("inline frame %d: %w", index, err)
		}
	}
	return nil
}

// StepPointDefinition holds the complete target-neutral semantic step identity.
// Multiple operations at the same range remain distinct; physical discriminators
// and zero/one/many executable code mappings belong to later encoding stages.
// Rules: rules/compiler/debug_information.md §§10,12,19,60.
type StepPointDefinition struct {
	Operation SemanticOperationIdentity
	Scope     LexicalScopeIdentity
	Source    SourceProvenance
}

// StepPoint is an immutable validated fact; caller-owned chains and attribution
// records cannot change installed provenance. The zero value remains invalid.
// Rules: rules/compiler/debug_information.md §§7,9–10,72.
type StepPoint struct {
	definition StepPointDefinition
}

// NewStepPoint validates before publishing a detached step-point fact.
// Rules: rules/compiler/debug_information.md §§9–10,18.
func NewStepPoint(definition StepPointDefinition) (StepPoint, error) {
	point := StepPoint{definition: definition}
	if err := point.Validate(); err != nil {
		return StepPoint{}, err
	}
	point.definition = point.Definition()
	return point, nil
}

// Validate refuses missing semantic operation/scope identities or invalid source
// evidence. It does not certify target encoding or downstream pass preservation.
// Rules: rules/compiler/debug_information.md §§7,9–10,60,72.
func (point StepPoint) Validate() error {
	if strings.TrimSpace(string(point.definition.Operation)) == "" || strings.TrimSpace(string(point.definition.Scope)) == "" {
		return fmt.Errorf("debug step point requires semantic operation and lexical scope identities")
	}
	return point.definition.Source.Validate()
}

// Definition returns detached source facts for read-only compiler consumers.
// Rules: rules/compiler/debug_information.md §§9–10,18,72.
func (point StepPoint) Definition() StepPointDefinition {
	definition := point.definition
	definition.Source.InlineChain = append([]InlineFrame(nil), definition.Source.InlineChain...)
	if cause := definition.Source.SyntheticOrigin; cause != nil {
		copy := *cause
		definition.Source.SyntheticOrigin = &copy
	}
	return definition
}

// IsUserStep excludes synthetic-only machinery from the default source view,
// even when attributed to a real source construct or inside an inline chain.
// Rules: rules/compiler/debug_information.md §§11(2)–(3),14,15–18.
func (point StepPoint) IsUserStep() bool {
	return point.Validate() == nil && (point.definition.Source.Origin == UserAuthored || point.definition.Source.Origin == InlinedUser)
}
