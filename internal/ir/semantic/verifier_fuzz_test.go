package semantic

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sec/internal/testsupport"
	"strings"
	"testing"
	"time"
)

// FuzzSemanticVerifierInvariant creates a valid bounded control then violates
// exactly one named invariant. The control varies graph size, scalar constants
// and missing identities. Reproduction uses Go's saved concrete corpus inputs;
// every seed also runs as an ordinary regression without a fuzz campaign.
// Rules: rules/compiler/compiler_testing.md §§22,30–36,43,54;
// rules/compiler/semantic_ir.md §§7–8,97,106.
func FuzzSemanticVerifierInvariant(f *testing.F) {
	for invariant := uint8(0); invariant < 10; invariant++ {
		f.Add(invariant, uint8(0), uint64(0))
		f.Add(invariant, uint8(15), ^uint64(0))
	}
	f.Fuzz(func(t *testing.T, which, size uint8, bits uint64) {
		m := negativeVerifierModule()
		block := m.Functions[0].Blocks[0]
		// At most sixteen constants; every constructed SSA result is unique.
		for i := 0; i < int(size%16); i++ {
			block.Operations = append([]Operation{{Kind: OpConstInt, Integer: big.NewInt(int64(bits + uint64(i))), Results: []Value{{ID: ValueID(i + 1), Type: 2, Ownership: OwnershipImmediate}}}}, block.Operations...)
		}
		if which%10 == 8 {
			m = ownershipModule()
		} else if which%10 == 9 {
			m = cleanupModule()
		}
		if err := Verify(m); err != nil {
			t.Fatalf("invalid control: %v", err)
		}
		if data, err := Serialize(m); err != nil || len(data) == 0 {
			t.Fatal("invalid control serialization", err)
		}
		invariant := ""
		missing := uint32(1000 + bits%100000)
		switch which % 10 {
		case 0:
			m.Version = Version + 1 + uint32(bits%100)
			invariant = "unsupported semantic IR version"
		case 1:
			m.Types.types[0].Kind = "fuzz-unknown"
			invariant = "unresolved or unrepresented kind"
		case 2:
			m.Functions[0].Blocks[0].Operations = m.Functions[0].Blocks[0].Operations[:len(m.Functions[0].Blocks[0].Operations)-1]
			invariant = "has no terminator"
		case 3:
			block.Operations[len(block.Operations)-1] = Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: BlockID(missing)}}}
			invariant = "missing successor"
		case 4:
			m.Functions[0].ReturnType = 2
			block.Operations[len(block.Operations)-1] = Operation{Kind: OpReturn, Operands: []ValueID{ValueID(missing)}}
			invariant = "undefined operand"
		case 5:
			block.Operations = append([]Operation{{Kind: "fuzz-unknown"}}, block.Operations...)
			invariant = "unknown operation"
		case 6:
			m.Functions[0].Specialization = &SpecializationFacts{Template: "Main", Arguments: []SpecializationArgument{{Name: "T", Type: 2}}, Identity: "wrong"}
			invariant = "specialization facts and origin that disagree"
		case 7:
			m.Types = nil
			invariant = "type table is nil"
		case 8:
			m.Functions[0].Blocks[0].Operations[6].Operands[1] = 1
			invariant = "after own.move consumed it"
		case 9:
			m.Functions[0].Blocks[0].Operations[10].Cleanup.Action = missing
			invariant = "cleanup.cancel of unregistered action"
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := Verify(m); err == nil || !strings.Contains(err.Error(), invariant) {
				t.Fatalf("expected %q, got %v", invariant, err)
			}
			if data, err := Serialize(m); data != nil || err == nil || !strings.Contains(err.Error(), invariant) {
				t.Fatalf("invalid IR published: %q, %v", data, err)
			}
		}
	})
}

// FuzzSemanticIRAdmission explores malformed serialized IR and verifies that
// every admitted result verifies and has a stable verified round trip. Input is
// bounded to 64 KiB; the caller sets -fuzztime and the process test timeout.
// Rules: rules/compiler/compiler_testing.md §§22,30–36,43;
// rules/compiler/semantic_ir.md §§97,106.
func FuzzSemanticIRAdmission(f *testing.F) {
	for _, module := range []*Module{negativeVerifierModule(), ownershipModule(), cleanupModule()} {
		data, err := Serialize(module)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte("{}"))
	f.Add([]byte("null"))
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			t.Skip("outside bounded admission corpus")
		}
		module, err := Deserialize(data)
		if err != nil {
			if module != nil {
				t.Fatal("failed admission published a module")
			}
			return
		}
		if err := Verify(module); err != nil {
			t.Fatal("unverified admission", err)
		}
		canonical, err := Serialize(module)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Deserialize(canonical)
		if err != nil {
			t.Fatal(err)
		}
		repeated, err := Serialize(again)
		if err != nil || !bytes.Equal(canonical, repeated) {
			t.Fatal("unstable verified serialization", err)
		}
	})
}

// FuzzSecMLIRVerifierInvariant checks the later verifier using concrete valid
// controls and one result-type or SSA-use mutation. The exact tool is explicit;
// crashes, timeouts and unrelated diagnostics fail the verifier oracle.
// Rules: rules/compiler/compiler_testing.md §§22,34–36,43,54.
func FuzzSecMLIRVerifierInvariant(f *testing.F) {
	tool := testsupport.RequireSecMLIROptPath(f)
	for _, kind := range []uint8{0, 1} {
		f.Add(kind, int32(0))
		f.Add(kind, int32(-2147483648))
	}
	f.Fuzz(func(t *testing.T, kind uint8, value int32) {
		directory := t.TempDir()
		file := filepath.Join(directory, "control.mlir")
		body := fmt.Sprintf("module {\nfunc.func @control() -> i32 {\n %%value = \"sec.const.int\"() <{value = \"%d\"}> : () -> i32\n return %%value : i32\n}\n}\n", value)
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := testsupport.CheckVerifierAcceptance(ctx, tool, []string{file, "-o", os.DevNull})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		invariant := "result must have a Sec integer semantic type"
		if kind%2 == 0 {
			body = strings.ReplaceAll(body, "i32", "f32")
		} else {
			body = strings.Replace(body, "return %value", "return %missing", 1)
			invariant = "use of undeclared SSA value name"
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := testsupport.CheckVerifierRejection(ctx, tool, []string{file, "-o", os.DevNull}, invariant); err != nil {
			t.Fatal(err)
		}
	})
}
