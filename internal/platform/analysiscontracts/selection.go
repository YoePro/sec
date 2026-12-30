package analysiscontracts

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/platform/cbindings"
)

// Origin says where the evidence for a fact comes from.
// Rules: rules/platform/ffi.md — § 57.3; rules/analysis/effect_analysis.md — § 66(5).
type Origin string

const (
	Verified        Origin = "Verified"
	CompilerTrusted Origin = "CompilerTrusted"
	ExternalTrusted Origin = "ExternalTrusted"
)

// Source is one package that the plan's resolver selected, with the trust the
// resolver gives it. A package never states its own trust.
// Rules: rules/platform/ffi.md — §§ 57.3, 57.5; rules/projects/projects.md — § 54(3)-(4).
type Source struct {
	Package *Package
	// Compiler marks a definition that the compiler's own trust model covers.
	Compiler bool
	// Authorized is the project's explicit decision for an external package.
	Authorized bool
}

// Subject is the declaration or operation that needs a fact.
// Rules: rules/platform/ffi.md — §§ 57.1, 57.2, 57.6.
type Subject struct {
	Kind Kind
	// Name is the source name, for people only; no identity depends on it.
	Name string
	// Identity gives the contract identity that the subject has in one
	// contract package, and the fingerprint of its declaration, if any.
	Identity func(packageID string) (id, declarationFingerprint string)
	// Declaration says that the subject has a Sec declaration, which is then
	// the only authority for the claims; Declared holds what it states.
	Declaration bool
	Declared    Claims
	// Owner is the package that defines an operation without a declaration.
	Owner string
}

// Linkage says how the implementation reaches the program.
// Rules: rules/platform/ffi.md — § 57.4.
type Linkage string

const (
	Static  Linkage = "static"
	Dynamic Linkage = "dynamic"
)

// Implementation holds what link resolution established about the code that
// runs. A missing fact is unknown and never matches anything.
// Rules: rules/platform/ffi.md — § 57.4.
type Implementation struct {
	Library string
	// Identity names the exact build or attested family.
	Identity string
	Linkage  Linkage
	// Version is the version that a static link contains.
	Version *cbindings.Version
	// LoadVersions is every version that a dynamic load can select, as fixed
	// by the execution or deployment contract.
	LoadVersions cbindings.Constraint
	// SymbolsFixed says that no replacement or interposition is possible.
	SymbolsFixed bool
}

// Dependency is one more fact that a claim depends on, such as a backend or a
// runtime configuration. An empty Fingerprint was not established.
// Rules: rules/platform/ffi.md — § 57.6.
type Dependency struct {
	Name        string
	Fingerprint string
}

// Request asks for the fact of one subject in one plan.
// Rules: rules/platform/ffi.md — § 57.6.
type Request struct {
	Plan           string
	OS, Arch, ABI  string
	Subject        Subject
	Implementation Implementation
	Dependencies   []Dependency
}

// Fact is one published guarantee with everything that it depends on.
// Rules: rules/platform/ffi.md — §§ 57.3, 57.6.
type Fact struct {
	Kind                   Kind
	ID                     string
	Plan                   string
	Origin                 Origin
	Claims                 Claims
	PackageID              string
	PackageVersion         string
	PackageFingerprint     string
	Library                string
	Implementation         string
	DeclarationFingerprint string
	Provenance             string
	Dependencies           []Dependency
}

// Refusal says why no fact exists. The program stays valid; only a proof that
// needs the fact fails.
type Refusal string

const (
	NoRefusal              Refusal = ""
	NothingClaimed         Refusal = "the declaration states no guarantee"
	NoRecord               Refusal = "no selected contract package has a record for it in this plan"
	OtherDeclaration       Refusal = "the record attests to another version of the declaration"
	NotAuthorized          Refusal = "the project does not authorize the contract package"
	UnknownImplementation  Refusal = "the linked implementation is not established"
	OutsideVersions        Refusal = "the implementation is outside the attested versions"
	ReplaceableAtLoad      Refusal = "another implementation can be loaded or interposed at run time"
	UnknownDependency      Refusal = "a fact that the claim depends on is not established"
	NotOwner               Refusal = "the package does not define the operation"
	AmbiguousRecords       Refusal = "several records cover the implementation"
	UnscopedRequest        Refusal = "the plan or the identity is missing"
	DeclarationIsAuthority Refusal = "the record states claims that only the declaration can make"
)

// Select returns the one fact that covers the subject, or the reason why there
// is none. Several matching records give none: neither order, version nor a
// stronger bound decides.
// Rules: rules/platform/ffi.md — §§ 57.4, 57.6.
func Select(request Request, sources []Source) (Fact, Refusal) {
	subject := request.Subject
	if request.Plan == "" || subject.Identity == nil {
		return Fact{}, UnscopedRequest
	}
	if subject.Declaration && subject.Declared.Empty() {
		return Fact{}, NothingClaimed
	}
	if request.Implementation.Library == "" || request.Implementation.Identity == "" {
		return Fact{}, UnknownImplementation
	}
	type match struct {
		source          Source
		record          Record
		id, fingerprint string
	}
	var matches []match
	refusal := NoRecord
	for _, source := range sources {
		if source.Package == nil {
			continue
		}
		id, fingerprint := subject.Identity(source.Package.ID)
		for _, record := range source.Package.Records {
			if id == "" || record.Kind != subject.Kind || record.ID != id || record.OS != request.OS || record.Arch != request.Arch || record.ABI != request.ABI {
				continue
			}
			if reason := covers(source, record, request, fingerprint); reason != NoRefusal {
				refusal = later(refusal, reason)
				continue
			}
			matches = append(matches, match{source, record, id, fingerprint})
		}
	}
	switch len(matches) {
	case 0:
		return Fact{}, refusal
	case 1:
	default:
		return Fact{}, AmbiguousRecords
	}
	dependencies := append([]Dependency(nil), request.Dependencies...)
	sort.Slice(dependencies, func(i, j int) bool { return dependencies[i].Name < dependencies[j].Name })
	source, record := matches[0].source, matches[0].record
	fact := Fact{Kind: subject.Kind, ID: matches[0].id, Plan: request.Plan, Origin: ExternalTrusted, Claims: record.Claims,
		PackageID: source.Package.ID, PackageVersion: source.Package.Version.String(), PackageFingerprint: source.Package.Fingerprint(),
		Library: record.Library, Implementation: request.Implementation.Identity,
		DeclarationFingerprint: matches[0].fingerprint, Provenance: record.Provenance, Dependencies: dependencies}
	if source.Compiler {
		fact.Origin = CompilerTrusted
	}
	if record.SourceBacked() {
		fact.Claims = subject.Declared
	}
	return fact, NoRefusal
}

// covers checks one record that names the subject and the target.
// Rules: rules/platform/ffi.md — §§ 57.2, 57.4, 57.6.
func covers(source Source, record Record, request Request, fingerprint string) Refusal {
	subject, implementation := request.Subject, request.Implementation
	if subject.Declaration {
		if !record.SourceBacked() {
			return DeclarationIsAuthority
		}
		if record.ContractFingerprint != fingerprint {
			return OtherDeclaration
		}
	} else if record.SourceBacked() {
		return OtherDeclaration
	} else if subject.Owner == "" || subject.Owner != source.Package.ID {
		return NotOwner
	}
	if !source.Compiler && !source.Authorized {
		return NotAuthorized
	}
	if implementation.Library != record.Library {
		return UnknownImplementation
	}
	switch implementation.Linkage {
	case Static:
		if implementation.Version == nil {
			return UnknownImplementation
		}
		if !record.LibraryVersions.Allows(*implementation.Version) {
			return OutsideVersions
		}
	case Dynamic:
		if !implementation.SymbolsFixed || len(implementation.LoadVersions) == 0 {
			return ReplaceableAtLoad
		}
		if !within(implementation.LoadVersions, record.LibraryVersions) {
			return OutsideVersions
		}
	default:
		return UnknownImplementation
	}
	for _, dependency := range request.Dependencies {
		if dependency.Name == "" || dependency.Fingerprint == "" {
			return UnknownDependency
		}
	}
	return NoRefusal
}

// later keeps the refusal of the record that came closest to a match, so the
// answer does not depend on record order.
// Rules: rules/platform/ffi.md — § 57.6.
func later(left, right Refusal) Refusal {
	order := []Refusal{NoRecord, OtherDeclaration, DeclarationIsAuthority, NotOwner, NotAuthorized, UnknownImplementation, ReplaceableAtLoad, OutsideVersions, UnknownDependency}
	rank := func(refusal Refusal) int {
		for index, candidate := range order {
			if candidate == refusal {
				return index
			}
		}
		return len(order)
	}
	if rank(right) > rank(left) {
		return right
	}
	return left
}

// interval is the set of versions between two ends. A nil end is open.
type interval struct {
	low, high         *cbindings.Version
	lowOpen, highOpen bool
}

// versionRange turns a constraint into its interval and reports whether any
// version can satisfy it.
// Rules: rules/platform/ffi.md — § 57.5.
func versionRange(constraint cbindings.Constraint) (interval, bool) {
	var result interval
	raise := func(version cbindings.Version, open bool) {
		if result.low == nil || version.Compare(*result.low) > 0 || version.Compare(*result.low) == 0 && open {
			result.low, result.lowOpen = &version, open
		}
	}
	lower := func(version cbindings.Version, open bool) {
		if result.high == nil || version.Compare(*result.high) < 0 || version.Compare(*result.high) == 0 && open {
			result.high, result.highOpen = &version, open
		}
	}
	for _, term := range constraint {
		switch term.Op {
		case ">":
			raise(term.Version, true)
		case ">=":
			raise(term.Version, false)
		case "<":
			lower(term.Version, true)
		case "<=":
			lower(term.Version, false)
		case "=":
			raise(term.Version, false)
			lower(term.Version, false)
		}
	}
	if result.high != nil && result.highOpen && *result.high == (cbindings.Version{}) {
		return result, false
	}
	if result.low == nil || result.high == nil {
		return result, true
	}
	order := result.low.Compare(*result.high)
	return result, order < 0 || order == 0 && !result.lowOpen && !result.highOpen
}

// within reports whether every version that inner allows is allowed by outer.
// Rules: rules/platform/ffi.md — § 57.4.
func within(inner, outer cbindings.Constraint) bool {
	in, possible := versionRange(inner)
	if !possible {
		return false
	}
	out, _ := versionRange(outer)
	if out.low != nil {
		if in.low == nil {
			return false
		}
		if order := in.low.Compare(*out.low); order < 0 || order == 0 && out.lowOpen && !in.lowOpen {
			return false
		}
	}
	if out.high != nil {
		if in.high == nil {
			return false
		}
		if order := in.high.Compare(*out.high); order > 0 || order == 0 && out.highOpen && !in.highOpen {
			return false
		}
	}
	return true
}

// String names the fact, its origin and its package for diagnostics.
// Rules: rules/platform/ffi.md — § 57.3.
func (fact Fact) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s contract from %s %s", fact.Origin, fact.PackageID, fact.PackageVersion))
}
