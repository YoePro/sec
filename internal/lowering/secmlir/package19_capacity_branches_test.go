package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestPackage19ConditionalCapacityTransport preserves conditional payload
// lower bounds and alternative source witnesses through public IR transport,
// schema-15 emission and independent native verification on both widths.
// Rules: rules/memory/arena.md — §§83–84,114A(3),(8),(11).
func TestPackage19ConditionalCapacityTransport(t *testing.T) {
	testPackage19CapacityTransport(t, "arena_capacity_branches.sec", 10)
}

// TestPackage19ConditionCallsCapacityTransport checks source condition effects
// and evaluated predicate returns through the same public and native boundaries.
// Rules: rules/foundations/operators.md — §13; arena.md — §§83–87,114A(3).
func TestPackage19ConditionCallsCapacityTransport(t *testing.T) {
	testPackage19CapacityTransport(t, "arena_capacity_conditions.sec", 19)
}

// TestPackage19ResultReturnCapacityTransport preserves source Result-return
// forwarding evidence through public transport and native borrow verification.
// Rules: rules/errors/errorhandling.md — §§5,26; arena.md — §§82–87,114A(3).
func TestPackage19ResultReturnCapacityTransport(t *testing.T) {
	testPackage19CapacityTransport(t, "arena_capacity_return_forwarding.sec", 8)
}

// TestPackage19BoundConditionCapacityTransport checks bool-local initializer
// effects through public IR serialization/emission and native borrow verification.
// Rules: rules/foundations/operators.md — §11.1; arena.md — §§82–87,114A(3).
func TestPackage19BoundConditionCapacityTransport(t *testing.T) {
	testPackage19CapacityTransport(t, "arena_capacity_bound_conditions.sec", 5)
}

// TestPackage19HelperReturnCapacityTransport checks structured helper exits
// through public transport and native borrow/cleanup verification.
// Rules: rules/control-flow/flowcontrol_if.md — §§2–4,18–19; arena.md — §§82–87,114A(3).
func TestPackage19HelperReturnCapacityTransport(t *testing.T) {
	testPackage19CapacityTransport(t, "arena_capacity_helper_returns.sec", 8)
}

// testPackage19CapacityTransport shares complete transport and native borrow
// verification without requiring native tools for the public IR checks.
// Rules: rules/memory/arena.md — §§83–87,114A(3),(8),(11).
func testPackage19CapacityTransport(t *testing.T, fixture string, proofCount int) {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/sema/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			m, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			data, err := semantic.Serialize(m)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := semantic.Deserialize(data)
			if err != nil {
				t.Fatal(err)
			}
			proofs := 0
			for _, fn := range restored.Functions {
				for _, demand := range fn.ArenaDemand {
					if demand.ProvenPayloadBytes == nil {
						continue
					}
					proofs++
					if demand.ProvenPayloadBytes.String() != "20" || demand.CapacityBytes.String() != "16" || len(demand.AllocationSites) < 2 {
						t.Fatalf("lost branch evidence: %+v", demand)
					}
				}
			}
			if proofs != proofCount {
				t.Fatalf("got %d proofs want %d", proofs, proofCount)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, _ := definition.ScalarPlan()
			output, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(output), `proven_payload_bytes = "20"`) != proofCount {
				t.Fatal("lost emitted branch proofs")
			}
			unwrap := regexp.MustCompile(`"sec.result.unwrap_ok"[^\n]*sec.reference = \{borrow_id = [0-9]+`).FindIndex(output)
			if unwrap == nil {
				t.Fatal("Ok-unwrap reference facts lost during emission")
			}
			t.Run("native", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				cmd := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-ownership", "--sec-verify-cleanups", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-destruction-plans", "-")
				cmd.Stdin = bytes.NewReader(output)
				roundtrip, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("native branch evidence: %v\n%s", err, roundtrip)
				}
				if strings.Count(string(roundtrip), `proven_payload_bytes = "20"`) != proofCount {
					t.Fatal("native roundtrip erased proofs")
				}
				// The same native path rejects a forged source borrow; retaining
				// metadata must not turn terminal holder verification permissive.
				forged := regexp.MustCompile(`borrow_id = [0-9]+`).ReplaceAllString(string(output[unwrap[0]:unwrap[1]]), "borrow_id = 999999")
				bad := append(append(append([]byte(nil), output[:unwrap[0]]...), []byte(forged)...), output[unwrap[1]:]...)
				negative := exec.Command(tool, cmd.Args[1:]...)
				negative.Stdin = bytes.NewReader(bad)
				diagnostic, err := negative.CombinedOutput()
				if err == nil || !strings.Contains(string(diagnostic), "slice end_borrow must match") {
					t.Fatalf("forged borrow accepted or wrong rejection: %v\n%s", err, diagnostic)
				}

			})
		})
	}
}
