package linking

import (
	"strings"
	"sync"
	"testing"
)

// symbolIdentityFixture supplies synthetic already-resolved owner facts; it
// does not qualify an ABI or infer an identity from source/linker spelling.
// Rules: rules/compiler/linking.md — §§8-10.
func symbolIdentityFixture() BinarySymbolInput {
	return BinarySymbolInput{
		Module: "example/math", Declaration: "function:Abs/1",
		Specialization: IdentityFact[SpecializationIdentity]{State: IdentityAbsent},
		Linkage:        IdentityFact[RequiredLinkageIdentity]{State: IdentityResolved, Value: "native-linkable"},
		ABI:            IdentityFact[ABIFingerprint]{State: IdentityResolved, Value: "fixture-abi-1"},
	}
}

// TestBinarySymbolIdentity checks every canonical discriminator independently.
// Rules: rules/compiler/linking.md — §§8-10.
func TestBinarySymbolIdentity(t *testing.T) {
	input := symbolIdentityFixture()
	original, err := NewBinarySymbolIdentity(input)
	if err != nil {
		t.Fatal(err)
	}
	if !original.Valid() || !strings.HasPrefix(original.String(), "bsi1:") || len(original.String()) != 69 {
		t.Fatal(original)
	}
	// This fixed vector also guards the versioned framing across processes,
	// architectures and toolchain rebuilds; changes require a key revision.
	const golden = "bsi1:39f0583b05f24ff069b8fed3f85753a2bca0949da2ab8b5fa181ce09338b1705"
	if original.String() != golden {
		t.Fatalf("identity format changed without a revision: %s", original)
	}
	repeated, err := NewBinarySymbolIdentity(input)
	if err != nil || repeated != original {
		t.Fatal(repeated, err)
	}
	for name, change := range map[string]func(*BinarySymbolInput){
		"module":      func(x *BinarySymbolInput) { x.Module = "another/math" },
		"declaration": func(x *BinarySymbolInput) { x.Declaration = "function:Abs/2" },
		"specialization": func(x *BinarySymbolInput) {
			x.Specialization = IdentityFact[SpecializationIdentity]{State: IdentityResolved, Value: "int64"}
		},
		"linkage": func(x *BinarySymbolInput) { x.Linkage.Value = "generated-callback:42" },
		"ABI":     func(x *BinarySymbolInput) { x.ABI.Value = "fixture-abi-2" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := input
			change(&changed)
			id, err := NewBinarySymbolIdentity(changed)
			if err != nil || id == original || !id.Valid() {
				t.Fatal(id, err)
			}
		})
	}
	var zero BinarySymbolIdentity
	if zero.Valid() || zero.String() != "" {
		t.Fatal("zero value was published as a symbol")
	}
	// An already-issued identity is detached from subsequent producer edits.
	input.Module = "changed"
	if original != repeated {
		t.Fatal("identity aliases producer input")
	}
}

// TestBinarySymbolIdentityRejectsUnresolved distinguishes absent from missing
// canonical owner data, including all optional components and unknown states.
// Rules: rules/compiler/linking.md — §§8-9.
func TestBinarySymbolIdentityRejectsUnresolved(t *testing.T) {
	for name, change := range map[string]func(*BinarySymbolInput){
		"module":                           func(x *BinarySymbolInput) { x.Module = "" },
		"declaration":                      func(x *BinarySymbolInput) { x.Declaration = "" },
		"specialization missing":           func(x *BinarySymbolInput) { x.Specialization = IdentityFact[SpecializationIdentity]{} },
		"specialization empty":             func(x *BinarySymbolInput) { x.Specialization.State = IdentityResolved },
		"specialization absent with value": func(x *BinarySymbolInput) { x.Specialization.Value = "int" },
		"linkage missing":                  func(x *BinarySymbolInput) { x.Linkage.State = 0 },
		"linkage absent with value":        func(x *BinarySymbolInput) { x.Linkage.State = IdentityAbsent },
		"linkage empty":                    func(x *BinarySymbolInput) { x.Linkage.Value = "" },
		"ABI missing":                      func(x *BinarySymbolInput) { x.ABI.State = 0 },
		"ABI absent with value":            func(x *BinarySymbolInput) { x.ABI.State = IdentityAbsent },
		"ABI empty":                        func(x *BinarySymbolInput) { x.ABI.Value = "" },
		"unknown state":                    func(x *BinarySymbolInput) { x.ABI.State = 99 },
	} {
		t.Run(name, func(t *testing.T) {
			input := symbolIdentityFixture()
			change(&input)
			id, err := NewBinarySymbolIdentity(input)
			if err == nil || id.Valid() || id.String() != "" {
				t.Fatal("unresolved facts issued identity", id, err)
			}
		})
	}
	input := symbolIdentityFixture()
	input.Linkage = IdentityFact[RequiredLinkageIdentity]{State: IdentityAbsent}
	input.ABI = IdentityFact[ABIFingerprint]{State: IdentityAbsent}
	if _, err := NewBinarySymbolIdentity(input); err != nil {
		t.Fatal("proved inapplicability must remain representable", err)
	}
}

// TestBinarySymbolIdentityFraming rejects structural collisions that naive
// joining, separators or normalization would introduce in opaque canonical IDs.
// Rules: rules/compiler/linking.md — §9.
func TestBinarySymbolIdentityFraming(t *testing.T) {
	seen := map[BinarySymbolIdentity]bool{}
	for _, pair := range [][2]string{{"a", "bc"}, {"ab", "c"}, {"a|b", "c"}, {"a", "b|c"}, {"a\x00b", "c"}, {"a", "b\x00c"}, {"å", "f"}, {"a\u030a", "f"}} {
		input := symbolIdentityFixture()
		input.Module = ModuleIdentity(pair[0])
		input.Declaration = SemanticDeclarationIdentity(pair[1])
		id, err := NewBinarySymbolIdentity(input)
		if err != nil || seen[id] {
			t.Fatal(pair, id, err)
		}
		seen[id] = true
	}
}

// TestBinarySymbolIdentityConcurrent keeps keys independent of producer and
// worker order without ambient host, filesystem, input order or global state.
// Rules: rules/compiler/linking.md — §9.
func TestBinarySymbolIdentityConcurrent(t *testing.T) {
	input := symbolIdentityFixture()
	want, err := NewBinarySymbolIdentity(input)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := 0; i < 32; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := 0; j < 20; j++ {
				id, err := NewBinarySymbolIdentity(input)
				if err != nil || id != want {
					t.Error(id, err)
				}
			}
		}()
	}
	group.Wait()
}
