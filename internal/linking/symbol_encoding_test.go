package linking

import (
	"context"
	"debug/elf"
	"debug/macho"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

// TestNativeSymbolEncodingLayers keeps identity, native mangling and target
// spelling distinct; explicit target decoration cannot redefine the binary key.
// Rules: rules/compiler/linking.md — §§8-10.
func TestNativeSymbolEncodingLayers(t *testing.T) {
	identity, err := NewBinarySymbolIdentity(symbolIdentityFixture())
	if err != nil {
		t.Fatal(err)
	}
	native, err := MangleNativeSymbol(identity)
	const golden = "sec_bsi1_39f0583b05f24ff069b8fed3f85753a2bca0949da2ab8b5fa181ce09338b1705"
	if err != nil || native.Identity() != identity || native.String() != golden || native.String() == identity.String() {
		t.Fatal("mangling changed identity or representation version", native, err)
	}
	for _, decoration := range []SymbolDecoration{{}, {Prefix: "_"}, {Prefix: "prefix$", Suffix: "$suffix"}, {Prefix: "opaque β/", Suffix: "/λ"}} {
		model, err := NewObjectSymbolEncoding("selected-environment", "selected-model", decoration)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := model.EncodeNativeSymbol(native)
		if err != nil || encoded.Native != native || encoded.Native.Identity() != identity || encoded.Environment != "selected-environment" || encoded.Model != "selected-model" || encoded.Name != decoration.Prefix+golden+decoration.Suffix {
			t.Fatal("target encoding replaced canonical identity", encoded, err)
		}
		// Producer edits and output edits cannot mutate a previously selected
		// immutable model or the canonical symbol passed to another target.
		decoration.Prefix = "later edit"
		encoded.Name = "consumer edit"
		again, err := model.EncodeNativeSymbol(native)
		if err != nil || again == encoded || again.Native.Identity() != identity {
			t.Fatal("mutable encoding state leaked", again, err)
		}
	}
}

// TestNativeSymbolEncodingUnresolved refuses zero identities/models and missing
// target facts. The constructor never picks a host model as an implicit default.
// Rules: rules/compiler/linking.md — §§4,8-10,52-53.
func TestNativeSymbolEncodingUnresolved(t *testing.T) {
	if symbol, err := MangleNativeSymbol(BinarySymbolIdentity{}); err == nil || symbol.String() != "" || symbol.Identity().Valid() {
		t.Fatal("unresolved native symbol mangled", symbol, err)
	}
	for _, test := range []struct {
		environment, model string
		decoration         SymbolDecoration
	}{
		{"", "model", SymbolDecoration{}},
		{"environment", "", SymbolDecoration{}},
		{"environment", "model", SymbolDecoration{Prefix: "bad\x00prefix"}},
		{"environment", "model", SymbolDecoration{Suffix: "bad\x00suffix"}},
	} {
		model, err := NewObjectSymbolEncoding(test.environment, test.model, test.decoration)
		if err == nil || model != (ObjectSymbolEncoding{}) {
			t.Fatal("incomplete/invalid model accepted", model, err)
		}
	}
	native, err := MangleNativeSymbol(archiveTestSymbol(t, "symbol").Native)
	if err != nil {
		t.Fatal(err)
	}
	model, err := NewObjectSymbolEncoding("environment", "model", SymbolDecoration{})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		model  ObjectSymbolEncoding
		native NativeSymbolSpelling
	}{{ObjectSymbolEncoding{}, native}, {model, NativeSymbolSpelling{}}} {
		if encoded, err := test.model.EncodeNativeSymbol(test.native); err == nil || !reflect.DeepEqual(encoded, EncodedLinkSymbol{}) {
			t.Fatal("unresolved input produced physical spelling", encoded, err)
		}
	}
}

// TestNativeSymbolEncodingDeterministic keeps canonical discriminators distinct
// and results stable under shuffled registration and concurrent target encoding.
// There are no import-alias, source-path, worker or host inputs to this mapping.
// Rules: rules/compiler/linking.md — §§9-10,59,61.
func TestNativeSymbolEncodingDeterministic(t *testing.T) {
	model, err := NewObjectSymbolEncoding("fixture-environment", "fixture-model", SymbolDecoration{Prefix: "_"})
	if err != nil {
		t.Fatal(err)
	}
	var identities []BinarySymbolIdentity
	baseline := map[BinarySymbolIdentity]EncodedLinkSymbol{}
	names := map[string]bool{}
	for i := 0; i < 80; i++ {
		input := symbolIdentityFixture()
		input.Declaration = SemanticDeclarationIdentity(fmt.Sprintf("canonical-declaration-%d", i))
		identity, err := NewBinarySymbolIdentity(input)
		if err != nil {
			t.Fatal(err)
		}
		native, err := MangleNativeSymbol(identity)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := model.EncodeNativeSymbol(native)
		if err != nil || names[encoded.Name] {
			t.Fatal("distinct entities collided", encoded, err)
		}
		names[encoded.Name] = true
		baseline[identity] = encoded
		identities = append(identities, identity)
	}
	rand.New(rand.NewSource(10)).Shuffle(len(identities), func(i, j int) { identities[i], identities[j] = identities[j], identities[i] })
	var group sync.WaitGroup
	for _, identity := range identities {
		group.Add(1)
		go func(identity BinarySymbolIdentity) {
			defer group.Done()
			native, err := MangleNativeSymbol(identity)
			if err != nil {
				t.Error(err)
				return
			}
			encoded, err := model.EncodeNativeSymbol(native)
			if err != nil || encoded != baseline[identity] {
				t.Error("order/worker changed symbol", encoded, err)
			}
		}(identity)
	}
	group.Wait()
}

// TestObjectSymbolEncodingClang checks the encoding boundary against two real
// object formats, independent of host format, using a C fixture with our opaque
// native spelling as its identifier. This is symbol transport acceptance, not
// qualification of a registered Sec target or a claim of Sec ABI compatibility.
// Rules: rules/compiler/linking.md — §§8-10,66.
func TestObjectSymbolEncodingClang(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed for object symbol encoding acceptance")
	}
	native, err := MangleNativeSymbol(archiveTestSymbol(t, "function").Native)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "fixture.c")
	if err := os.WriteFile(source, []byte("int "+native.String()+"(void) { return 7; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		triple, format, prefix string
	}{{"x86_64-unknown-linux-gnu", "ELF", ""}, {"x86_64-apple-darwin", "MachO", "_"}} {
		t.Run(target.format, func(t *testing.T) {
			model, err := NewObjectSymbolEncoding("fixture/"+target.triple, "fixture/"+target.format, SymbolDecoration{Prefix: target.prefix})
			if err != nil {
				t.Fatal(err)
			}
			want, err := model.EncodeNativeSymbol(native)
			if err != nil {
				t.Fatal(err)
			}
			object := filepath.Join(directory, target.format+".o")
			if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: target.triple, Output: object, Arguments: []string{"--target=" + target.triple, "-ffreestanding", "-c", source}}); err != nil {
				t.Fatal(err)
			}
			var names []string
			if target.format == "ELF" {
				file, err := elf.Open(object)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				symbols, err := file.Symbols()
				if err != nil {
					t.Fatal(err)
				}
				for _, symbol := range symbols {
					names = append(names, symbol.Name)
				}
			} else {
				file, err := macho.Open(object)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				if file.Symtab == nil {
					t.Fatal("missing MachO symbol table")
				}
				for _, symbol := range file.Symtab.Syms {
					names = append(names, symbol.Name)
				}
			}
			for _, name := range names {
				if name == want.Name {
					return
				}
			}
			t.Fatalf("encoded symbol %q absent from %s symbols %q", want.Name, target.format, names)
		})
	}
}
