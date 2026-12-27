package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"

	"sec/internal/governance"
)

type v2ReadOptions struct {
	detailed               bool
	target, through, scope string
}

type v2ReadContext struct {
	GovernanceSchemaVersion governance.SchemaVersion           `json:"governance_schema_version"`
	Coverage                governance.Coverage                `json:"coverage"`
	Scope                   governance.StatisticsScope         `json:"scope"`
	Filter                  governance.StatisticsVersionFilter `json:"filter"`
	ReadinessValidated      bool                               `json:"readiness_validated"`
}

func validateV2ReadContext(context *v2ReadContext) error {
	if context == nil || context.GovernanceSchemaVersion != governance.SchemaV2 || context.Coverage != governance.WorkspaceDetailedStatisticsOnly || context.ReadinessValidated {
		return fmt.Errorf("count snapshot requires valid v2 query coverage")
	}
	if context.Scope != governance.CompilerStatistics && context.Scope != governance.LibraryStatistics && context.Scope != governance.AllStatistics {
		return fmt.Errorf("invalid snapshot scope")
	}
	if context.Filter.Mode != governance.AllVersions && context.Filter.Mode != governance.ExactVersion && context.Filter.Mode != governance.CumulativeVersions {
		return fmt.Errorf("invalid snapshot version filter mode")
	}
	filter := governance.VersionFilter{Mode: context.Filter.Mode}
	if context.Filter.Version != nil {
		version, err := governance.ParseVersion(*context.Filter.Version)
		if err != nil {
			return err
		}
		filter.Version = &version
	}
	version, _ := governance.ParseVersion("0.1.1")
	_, err := filter.Matches(version)
	return err
}

// v2 JSON reports use a separate envelope; existing v1 JSON bytes/contracts are
// untouched. Selection remains remaining-only until V2-08 readiness integration.
// Contract: governance/governance-schema-v2.md §§6.1–6.4,9.
func printV2Read(out io.Writer, kind string, context v2ReadContext, jsonOutput bool, payload any, plain func(io.Writer) error) error {
	if jsonOutput {
		report := struct {
			SchemaVersion int           `json:"schema_version"`
			Kind          string        `json:"kind"`
			Context       v2ReadContext `json:"context"`
			Data          any           `json:"data"`
		}{2, kind, context, payload}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	var buffer bytes.Buffer
	fmt.Fprintf(&buffer, "V2 %s: coverage=%s, scope=%s, filter=%s", kind, context.Coverage, context.Scope, context.Filter.Mode)
	if context.Filter.Version != nil {
		fmt.Fprintf(&buffer, " %s", *context.Filter.Version)
	}
	fmt.Fprintln(&buffer, "; readiness not evaluated")
	if err := plain(&buffer); err != nil {
		return err
	}
	_, err := out.Write(buffer.Bytes())
	return err
}

func compatibleV2Snapshots(before, after countSnapshot) error {
	if before.SchemaVersion != 2 || after.SchemaVersion != 2 || !reflect.DeepEqual(before.Context, after.Context) {
		return fmt.Errorf("cannot compare snapshots with different schema, scope or version filter")
	}
	return nil
}
