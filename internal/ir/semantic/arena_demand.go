package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/sema"
)

// ArenaDemandFacts is one Arena domain's compile-time byte demand (P19
// §§ 79–81, 130): Kind "constant" with an upper-bound Bytes, "unknown" or
// "unbounded" (an allocating recursive callee receives the Arena, § 81);
// Expression is the symbolic derivation; CapacityBytes the fixed backing
// when known. It is metadata, never a runtime value or allocator choice.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 79–81, 130.
type ArenaDemandFacts struct {
	Domain        uint32
	Kind          string
	Bytes         *big.Int
	Expression    string
	CapacityBytes *big.Int
	// These are independently proven excess witnesses, never a fit certificate.
	ProvenPayloadBytes *big.Int   `json:",omitempty"`
	AllocationSites    []Location `json:",omitempty"`
}

// arenaDemandFactsOf detaches Sema's summaries.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 130.
func arenaDemandFactsOf(summaries []sema.ArenaDemandSummary) []ArenaDemandFacts {
	var facts []ArenaDemandFacts
	for _, summary := range summaries {
		fact := ArenaDemandFacts{Domain: uint32(summary.Domain), Kind: summary.Kind, Expression: summary.Expression}
		if summary.Bytes != nil {
			fact.Bytes = new(big.Int).Set(summary.Bytes)
		}
		if summary.CapacityBytes != nil {
			fact.CapacityBytes = new(big.Int).Set(summary.CapacityBytes)
		}
		if summary.Exceedance != nil {
			fact.ProvenPayloadBytes = new(big.Int).Set(summary.Exceedance.PayloadBytes)
			for _, site := range summary.Exceedance.AllocationSites {
				fact.AllocationSites = append(fact.AllocationSites, location(site))
			}
		}
		facts = append(facts, fact)
	}
	return facts
}

// verifyArenaDemand checks the summary shape: a domain, a known kind, bytes
// exactly for constant demand, an expression, and no duplicate domain. Each
// entry must name a domain created in the function.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 79, 130;
// rules/mlir/dialect-versions/sec_mlir_dialect_v15.md — §10.
func verifyArenaDemand(fn *Function) error {
	created := map[uint32]bool{}
	if err := collectArenaCreationDomains(fn.Blocks, created); err != nil {
		return fmt.Errorf("function %s: %w", fn.ID, err)
	}
	seen := map[uint32]bool{}
	for _, fact := range fn.ArenaDemand {
		if fact.Domain == 0 || seen[fact.Domain] || fact.Expression == "" ||
			(fact.Kind != "constant" && fact.Kind != "unknown" && fact.Kind != "unbounded") || (fact.Kind == "constant") != (fact.Bytes != nil) ||
			fact.Bytes != nil && fact.Bytes.Sign() < 0 {
			return fmt.Errorf("function %s has an invalid Arena demand summary for domain %d", fn.ID, fact.Domain)
		}
		if fact.CapacityBytes != nil && fact.CapacityBytes.Sign() < 0 {
			return fmt.Errorf("function %s has negative Arena capacity", fn.ID)
		}
		if err := verifyArenaPayloadWitness(fact); err != nil {
			return fmt.Errorf("function %s domain %d: %w", fn.ID, fact.Domain, err)
		}
		if !created[fact.Domain] {
			return fmt.Errorf("function %s summarizes Arena domain %d that it does not create", fn.ID, fact.Domain)
		}
		seen[fact.Domain] = true
	}
	return nil
}

// collectArenaCreationDomains records creation operations in the current
// function, including deferred bodies, rejecting duplicate creation identities.
// Parameter, allocation and reset operations do not create a domain.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§121,127,130.
func collectArenaCreationDomains(blocks []*Block, created map[uint32]bool) error {
	for _, block := range blocks {
		for _, op := range block.Operations {
			switch op.Kind {
			case OpArenaCreateBorrowed, OpArenaCreateDefault, OpArenaCreateOwnedFixed, OpArenaCreateGrowable:
				if op.Backing != nil && op.Backing.Domain != 0 {
					if created[op.Backing.Domain] {
						return fmt.Errorf("establishes Arena domain %d twice across function regions", op.Backing.Domain)
					}
					created[op.Backing.Domain] = true
				}
			}
			if op.Region != nil {
				if err := collectArenaCreationDomains(op.Region.Blocks, created); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// verifyArenaPayloadWitness validates the consistency of carried negative
// evidence. It does not derive a proof from a reservation upper bound, prove
// source reachability anew or authorize successful strict-capacity admission.
// Rules: rules/memory/arena.md — §114A(3),(8),(11);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§76,130.
func verifyArenaPayloadWitness(fact ArenaDemandFacts) error {
	if fact.ProvenPayloadBytes == nil {
		if len(fact.AllocationSites) != 0 {
			return fmt.Errorf("Arena allocation sites need proven payload bytes")
		}
		return nil
	}
	if fact.CapacityBytes == nil || fact.ProvenPayloadBytes.Sign() <= 0 || fact.ProvenPayloadBytes.Cmp(fact.CapacityBytes) <= 0 ||
		fact.Bytes != nil && fact.ProvenPayloadBytes.Cmp(fact.Bytes) > 0 || len(fact.AllocationSites) == 0 {
		return fmt.Errorf("Arena proven payload must exceed known capacity, fit any demand upper bound and carry allocation sites")
	}
	seen := map[Location]bool{}
	for _, site := range fact.AllocationSites {
		if site.Line <= 0 || site.Column <= 0 || seen[site] {
			return fmt.Errorf("Arena allocation witnesses need distinct positive source positions")
		}
		seen[site] = true
	}
	return nil
}
