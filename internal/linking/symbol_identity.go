package linking

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
)

// IdentityState distinguishes proven inapplicability from an unresolved input.
// A zero state is unresolved and cannot produce a canonical binary identity.
// Rules: rules/compiler/linking.md — §§8-9.
type IdentityState uint8

const (
	IdentityAbsent IdentityState = iota + 1
	IdentityResolved
)

// These input types belong to distinct identity layers. The linker consumes
// their canonical values; it does not resolve module names, type substitution,
// linkage policy or ABI classification from source spelling.
// Rules: rules/compiler/linking.md — §§8-10.
type ModuleIdentity string
type SemanticDeclarationIdentity string
type SpecializationIdentity string
type RequiredLinkageIdentity string
type ABIFingerprint string

// IdentityFact supplies a canonical optional part with explicit applicability.
// Absent is an established fact, never a default for missing producer data.
// Rules: rules/compiler/linking.md — §9.
type IdentityFact[T ~string] struct {
	State IdentityState
	Value T
}

// BinarySymbolInput carries only canonical entity facts. Import aliases, source
// paths, traversal/input order, worker IDs, target decoration and host state have
// no place in this key. ABI fingerprints may retain canonical target-relevant
// distinctions supplied by the ABI owner; the host never supplies them.
// Rules: rules/compiler/linking.md — §§8-10.
type BinarySymbolInput struct {
	Module         ModuleIdentity
	Declaration    SemanticDeclarationIdentity
	Specialization IdentityFact[SpecializationIdentity]
	Linkage        IdentityFact[RequiredLinkageIdentity]
	ABI            IdentityFact[ABIFingerprint]
}

// BinarySymbolIdentity is an immutable comparable compiler identity, not an ABI
// signature, source declaration identity or EncodedLinkSymbol. Only the canonical
// constructor issues valid values; the zero value denotes no resolved identity.
// Rules: rules/compiler/linking.md — §§8-10.
type BinarySymbolIdentity struct {
	version uint8
	digest  [sha256.Size]byte
}

// Valid reports whether this value was issued by the canonical constructor.
// Rules: rules/compiler/linking.md — §§8-9.
func (id BinarySymbolIdentity) Valid() bool { return id.version == 1 }

// String exposes a versioned internal key for inspection, not Sec-native mangling
// or object-format spelling. Invalid values never masquerade as real symbols.
// Rules: rules/compiler/linking.md — §§8-10.
func (id BinarySymbolIdentity) String() string {
	if !id.Valid() {
		return ""
	}
	return "bsi1:" + hex.EncodeToString(id.digest[:])
}

// NewBinarySymbolIdentity derives a collision-resistant key from complete
// producer-owned facts. Each part is byte-length framed and optional parts have
// a state tag, so concatenation, separators and omission cannot alias distinct
// entities. The versioned hash domain is private compiler serialization, not a
// source grammar, ABI, mangling format or object-format contract.
// Rules: rules/compiler/linking.md — §§8-10.
func NewBinarySymbolIdentity(input BinarySymbolInput) (BinarySymbolIdentity, error) {
	if input.Module == "" {
		return BinarySymbolIdentity{}, fmt.Errorf("binary symbol identity requires a canonical module identity")
	}
	if input.Declaration == "" {
		return BinarySymbolIdentity{}, fmt.Errorf("binary symbol identity requires a canonical declaration identity")
	}
	if err := validateSymbolIdentityFact("specialization", input.Specialization); err != nil {
		return BinarySymbolIdentity{}, err
	}
	if err := validateSymbolIdentityFact("required linkage", input.Linkage); err != nil {
		return BinarySymbolIdentity{}, err
	}
	if err := validateSymbolIdentityFact("ABI", input.ABI); err != nil {
		return BinarySymbolIdentity{}, err
	}
	digest := sha256.New()
	writeSymbolIdentityPart(digest, "sec.binary-symbol-identity.v1")
	writeSymbolIdentityPart(digest, string(input.Module))
	writeSymbolIdentityPart(digest, string(input.Declaration))
	for _, fact := range []struct {
		state IdentityState
		value string
	}{
		{input.Specialization.State, string(input.Specialization.Value)},
		{input.Linkage.State, string(input.Linkage.Value)},
		{input.ABI.State, string(input.ABI.Value)},
	} {
		digest.Write([]byte{byte(fact.state)})
		writeSymbolIdentityPart(digest, fact.value)
	}
	id := BinarySymbolIdentity{version: 1}
	copy(id.digest[:], digest.Sum(nil))
	return id, nil
}

// validateSymbolIdentityFact fails closed on missing producer facts and rejects
// contradictory absence/value pairs instead of silently erasing identity parts.
// Rules: rules/compiler/linking.md — §§8-9.
func validateSymbolIdentityFact[T ~string](name string, fact IdentityFact[T]) error {
	switch fact.State {
	case IdentityAbsent:
		if fact.Value == "" {
			return nil
		}
	case IdentityResolved:
		if fact.Value != "" {
			return nil
		}
	}
	return fmt.Errorf("binary symbol identity requires a resolved or explicitly absent %s identity (state %d)", name, fact.State)
}

// writeSymbolIdentityPart frames opaque canonical bytes without delimiter or
// Unicode normalization, preserving the producer's exact semantic identity.
// Rules: rules/compiler/linking.md — §9.
func writeSymbolIdentityPart(digest hash.Hash, value string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	digest.Write(length[:])
	digest.Write([]byte(value))
}
