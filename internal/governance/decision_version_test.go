package governance

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Current decision records add optional Sec SemVer metadata. Preserve it through
// typed snapshots and authored record round-trips without changing membership
// or using the value as a work-point target/default.
// Contract: governance/governance-schema-v2.md §§2.1,7; register audit update.
func TestDecisionVersionMetadata(t *testing.T) {
	for _, version := range []string{"0.1.1", "0.1.60", "0.5.0", "1.2.3-rc.1+build"} {
		source := strings.Replace(decisionRegisterFixture, "    area: example\n", "    area: example\n    version: "+version+"\n", 1)
		register, err := ParseDecisionRegister(ActiveDecisionsPath, []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		record := register.Snapshot().Decisions[0]
		if record.Version == nil || *record.Version != version || record.Status != "decided-implementation-pending" {
			t.Fatal(record)
		}
		encoded, err := yaml.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseDecisionRecord("record.yaml", encoded)
		if err != nil || parsed.Version == nil || *parsed.Version != version {
			t.Fatal(parsed, err)
		}
		asJSON, err := json.Marshal(record)
		if err != nil || !strings.Contains(string(asJSON), `"version":"`+version+`"`) {
			t.Fatal(string(asJSON), err)
		}
		other := "9.9.9"
		*record.Version = other
		if *register.Snapshot().Decisions[0].Version != version {
			t.Fatal("snapshot aliases decision version")
		}
	}
	for _, bad := range []string{"1.2", "1.2.3.4", "false", "null", "[]"} {
		source := strings.Replace(decisionRegisterFixture, "    area: example\n", "    area: example\n    version: "+bad+"\n", 1)
		if _, err := ParseDecisionRegister(ActiveDecisionsPath, []byte(source)); err == nil {
			t.Fatal("invalid decision version accepted", bad)
		}
	}
	register, err := ParseDecisionRegister(ActiveDecisionsPath, []byte(decisionRegisterFixture))
	if err != nil || register.Snapshot().Decisions[0].Version != nil {
		t.Fatal("absent version fabricated", err)
	}
}

func TestDecisionVersionAuthoringPreservesOmissionAndEdits(t *testing.T) {
	source := []byte(decisionRegisterFixture)
	for _, version := range []string{"0.1.1", "0.5.0", ""} {
		registers, err := parseDecisionRegisters(source, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		lookup, err := registers.Lookup("MD-010")
		if err != nil {
			t.Fatal(err)
		}
		record := *lookup.Record
		if version == "" {
			record.Version = nil
		} else {
			value := version
			record.Version = &value
		}
		preview, err := registers.PreviewDecisionChange(DecisionChangeRequest{Operation: "edit", ID: record.ID, Record: record})
		if err != nil || len(preview.Changes) != 1 {
			t.Fatal(preview, err)
		}
		source = preview.Changes[0].Data
		after, err := ParseDecisionRegister(ActiveDecisionsPath, source)
		if err != nil {
			t.Fatal(err)
		}
		got := after.Snapshot().Decisions[0]
		if version == "" {
			if got.Version != nil || strings.Contains(string(source), "    version:") {
				t.Fatal("removed version retained", string(source))
			}
		} else if got.Version == nil || *got.Version != version {
			t.Fatal(got)
		}
	}
}
