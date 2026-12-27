package governance

import "fmt"

type DecisionMembership string

const (
	DecisionActive   DecisionMembership = "active"
	DecisionArchived DecisionMembership = "archived"
	DecisionUnknown  DecisionMembership = "unknown"
)

type DecisionLookup struct {
	ID         DecisionID         `json:"id"`
	Membership DecisionMembership `json:"membership"`
	File       string             `json:"file,omitempty"`
	Line       int                `json:"line,omitempty"`
	Field      string             `json:"field,omitempty"`
	Record     *DecisionRecord    `json:"record,omitempty"`
}

// Lookup resolves exact identity against the validated pair. Register membership
// is authoritative; stored status/prose never changes it. Missing archive or an
// absent ID never implies closure. The full returned record is detached.
// Contract: governance/governance-schema-v2.md §§6.3,7.
func (registers *DecisionRegisters) Lookup(id DecisionID) (DecisionLookup, error) {
	if registers.Coverage() != DecisionRegistersOnly {
		return DecisionLookup{}, fmt.Errorf("validated decision registers are required")
	}
	if !decisionPattern.MatchString(string(id)) {
		return DecisionLookup{}, fmt.Errorf("invalid decision ID %q", id)
	}
	for _, source := range []struct {
		register   *DecisionRegister
		membership DecisionMembership
	}{{registers.active, DecisionActive}, {registers.archive, DecisionArchived}} {
		if source.register == nil {
			continue
		}
		for i, record := range source.register.data.Decisions {
			if record.ID == id {
				detached := cloneRecord(record)
				return DecisionLookup{ID: id, Membership: source.membership, File: source.register.data.File, Line: source.register.idLines[i], Field: fmt.Sprintf("decisions[%d].id", i+1), Record: &detached}, nil
			}
		}
	}
	return DecisionLookup{ID: id, Membership: DecisionUnknown}, nil
}
