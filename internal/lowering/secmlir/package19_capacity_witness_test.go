package secmlir

import (
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestPackage19CapacityWitnessTransport preserves independent Sema payload
// floors and source sites through verified serialization and schema-15 text.
// Real dialect verification checks consistency but grants no fit certificate.
// Rules: rules/memory/arena.md — §114A(3),(8),(11); dialect v15 §10.
func TestPackage19CapacityWitnessTransport(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/sema/arena_demand_report.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := semantic.Deserialize(encoded)
			if err != nil {
				t.Fatal(err)
			}
			var proof *semantic.ArenaDemandFacts
			for _, fn := range restored.Functions {
				for index := range fn.ArenaDemand {
					fact := &fn.ArenaDemand[index]
					if fact.ProvenPayloadBytes != nil {
						if proof != nil {
							t.Fatal("unexpected extra proof")
						}
						proof = fact
					}
				}
			}
			if proof == nil || proof.ProvenPayloadBytes.String() != "24" || proof.Bytes.String() != "30" || proof.CapacityBytes.String() != "16" || len(proof.AllocationSites) != 2 || proof.AllocationSites[0].File != "source.sec" {
				t.Fatalf("lost proof: %+v", proof)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, _ := definition.ScalarPlan()
			output, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			text := package19FunctionText(t, string(output), "Overflows")
			for _, want := range []string{`proven_payload_bytes = "24"`, `allocation_sites = [`, `file = "source.sec"`, `capacity_bytes = "16"`, `bytes = "30"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("lost %s: %s", want, text)
				}
			}
			if strings.Contains(package19FunctionText(t, string(output), "Fits"), "proven_payload_bytes") {
				t.Fatal("invented witness")
			}
			// Restored evidence is detached from the original module.
			proof.ProvenPayloadBytes.SetInt64(15)
			for _, fn := range module.Functions {
				for _, fact := range fn.ArenaDemand {
					if fact.ProvenPayloadBytes != nil && fact.ProvenPayloadBytes.String() != "24" {
						t.Fatal("serialized proof aliases original")
					}
				}
			}

			if out, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15}); err == nil || len(out) != 0 {
				t.Fatal("contradictory proof emitted", err)
			}
			proof.ProvenPayloadBytes = big.NewInt(24)
			if bin := os.Getenv("SEC_MLIR_BIN"); bin != "" {
				tool, err := testsupport.ConfiguredSecMLIROptPath(bin)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "witness.mlir")
				if err := os.WriteFile(path, output, 0600); err != nil {
					t.Fatal(err)
				}
				command := exec.Command(tool, path, "--sec-verify-arenas")
				roundtrip, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("native verifier: %v\n%s", err, roundtrip)
				}
				if !strings.Contains(string(roundtrip), `proven_payload_bytes = "24"`) || !strings.Contains(string(roundtrip), "allocation_sites") {
					t.Fatal("roundtrip erased evidence")
				}
				if err := os.WriteFile(path, roundtrip, 0600); err != nil {
					t.Fatal(err)
				}
				if output, err := exec.Command(tool, path, "--sec-verify-arenas").CombinedOutput(); err != nil {
					t.Fatalf("second roundtrip: %v\n%s", err, output)
				}
			}
		})
	}
}
