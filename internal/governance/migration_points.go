package governance

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math/big"
)

const MigrationPointListsOnly Coverage = "migration-point-lists-only"

// MigrationPointInput supplies immutable v1 fragment bytes from the eventual
// caller's locked discovery. This pure projection performs no filesystem IO.
// Contract: governance/governance-schema-v2.md §§11.1–11.2,12.
type MigrationPointInput struct {
	File   string
	Source []byte
}

type MigrationPointCounts struct{ Implemented, Partial, Remaining int }
type MigrationIntegrationPoints struct {
	ID                              string
	Implemented, Partial, Remaining []WorkPoint
}
type MigrationFragmentPoints struct {
	File, SHA256, Prefix string
	SchemaInherited      bool
	NextPointID          PositiveInteger
	Counts               MigrationPointCounts
	Integrations         []MigrationIntegrationPoints
}
type MigrationPointIdentity struct {
	Source          IdentityLocation
	CanonicalID     string
	LegacyID        *string
	SourceTextField string // text, description or an explicitly authored expectation.
}
type MigrationPointSnapshot struct {
	IndexSHA256   string
	Fragments     []MigrationFragmentPoints
	Identities    []MigrationPointIdentity
	InsertedLists []IdentityLocation
	Counts        MigrationPointCounts
}

// MigrationPointPlan is an immutable point-only projection, not converted
// fragment documents or permission to publish. Integration metadata, physical
// filesystem inventory, status reconciliation and migration acceptance are not covered.
// Contract: governance/governance-schema-v2.md §§9,11–12.
type MigrationPointPlan struct{ data MigrationPointSnapshot }

func (plan *MigrationPointPlan) Coverage() Coverage {
	if plan == nil {
		return ""
	}
	return MigrationPointListsOnly
}
func (plan *MigrationPointPlan) Snapshot() MigrationPointSnapshot { return cloneRecord(plan.data) }

// PlanMigrationPointLists requires an explicit v1 registry and its complete
// registered source snapshot, then converts the canonical three v1 lists, allocating
// tentative IDs from one per approved origin in integration/implemented/partial/
// remaining/list order. Existing task text, list state and legacy identities
// survive exactly. The shared closed WorkPoint decoder and identity accumulator
// validate the result; no allocator state, source file or live counter changes.
// Contract: governance/governance-schema-v2.md §§3.2,4.2–4.3,11.1–11.2,12.
func PlanMigrationPointLists(ctx context.Context, indexSource []byte, inputs []MigrationPointInput) (*MigrationPointPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ordered, err := migrationPointInputs(indexSource, inputs)
	if err != nil {
		return nil, err
	}
	result := MigrationPointSnapshot{IndexSHA256: migrationSourceHash(indexSource), Fragments: []MigrationFragmentPoints{}, Identities: []MigrationPointIdentity{}, InsertedLists: []IdentityLocation{}}
	identities := newIdentityAccumulator()
	seen := map[string]bool{}
	for _, input := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if problem := v2FragmentPathProblem(input.File); problem != "" {
			return nil, &Diagnostic{File: input.File, Field: "registration", Message: problem}
		}
		prefix, known := initialMigrationPrefixes[input.File]
		if !known {
			return nil, &Diagnostic{File: input.File, Field: "registration.point_prefix", Message: "fragment has no approved initial migration prefix; obtain an explicit policy update"}
		}
		if seen[input.File] {
			return nil, &Diagnostic{File: input.File, Field: "registration", Message: "duplicate conversion input"}
		}
		seen[input.File] = true
		converted, facts, err := convertMigrationPointFragment(ctx, input, prefix, &result)
		if err != nil {
			return nil, err
		}
		if err := identities.add(facts); err != nil {
			return nil, err
		}
		result.Fragments = append(result.Fragments, converted)
		result.Counts.Implemented += converted.Counts.Implemented
		result.Counts.Partial += converted.Counts.Partial
		result.Counts.Remaining += converted.Counts.Remaining
	}
	if err := identities.checkAliases(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &MigrationPointPlan{data: result}, nil
}

// migrationPointID uses the canonical shared ID grammar with exact arithmetic;
// the six-digit minimum never truncates a larger suffix or wraps a machine word.
// Contract: governance/governance-schema-v2.md §§4.3,11.1.
func migrationPointID(prefix string, number *big.Int) (PointID, error) {
	text := number.String()
	if len(text) < 6 {
		text = fmt.Sprintf("%06s", text)
	}
	return ParsePointID(prefix + "-" + text)
}
func migrationSourceHash(source []byte) string { return fmt.Sprintf("%x", sha256.Sum256(source)) }
