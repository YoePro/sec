package governance

import "fmt"

// List retains authored order and defaults to active membership. Archive access
// is explicit, and missing history never becomes an empty authoritative list.
// Contract: governance/governance-schema-v2.md §7.
func (registers *DecisionRegisters) List(archive bool) ([]DecisionLookup, error) {
	if registers.Coverage() != DecisionRegistersOnly {
		return nil, fmt.Errorf("validated decision registers are required")
	}
	source := registers.active
	if archive {
		source = registers.archive
		if source == nil {
			return nil, fmt.Errorf("archive history is unavailable; initialize or supply %s", ArchivedDecisionsPath)
		}
	}
	records := []DecisionLookup{}
	for _, record := range source.data.Decisions {
		lookup, err := registers.Lookup(record.ID)
		if err != nil {
			return nil, err
		}
		records = append(records, lookup)
	}
	return records, nil
}

// Show enforces active-by-default display without rewriting the authoritative
// membership returned by shared Lookup. Contract: governance/governance-schema-v2.md §7.
func (registers *DecisionRegisters) Show(id DecisionID, archive bool) (DecisionLookup, error) {
	if _, err := registers.List(archive); err != nil {
		return DecisionLookup{}, err
	}
	lookup, err := registers.Lookup(id)
	if err != nil {
		return DecisionLookup{}, err
	}
	if lookup.Membership == DecisionUnknown {
		return DecisionLookup{}, fmt.Errorf("decision %s is unknown", id)
	}
	if lookup.Membership == DecisionArchived && !archive {
		return DecisionLookup{}, fmt.Errorf("decision %s is archived; use -archive", id)
	}
	if lookup.Membership == DecisionActive && archive {
		return DecisionLookup{}, fmt.Errorf("decision %s is active, not archived", id)
	}
	return lookup, nil
}

// ParseDecisionRecord validates a complete authored record independently of point
// schema. Unknown/missing fields fail before any mutation or loss of metadata.
// Contract: governance/governance-schema-v2.md §7; V2-03 register audit.
func ParseDecisionRecord(file string, source []byte) (DecisionRecord, error) {
	document, err := ParseYAML(file, source)
	if err != nil {
		return DecisionRecord{}, err
	}
	return decodeRecord[DecisionRecord](file, document.Root, "")
}
