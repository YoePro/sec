package main

import (
	"encoding/json"
	"strings"
	"testing"

	"sec/internal/governance"
)

func TestPointPlanningCLIExplicitMovesAndPreservedDefaults(t *testing.T) {
	dir := v2ReadFixture(t)
	source := readFile(t, dir+"/z.yaml")
	out, err := runCommand(t, "point", "reschedule", "-dir", dir, "-version", "0.4.0", "-json", "Z-000003")
	var preview struct {
		Preview bool
		governance.PointPlanningPreview
	}
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Preview || preview.Unchanged || len(preview.Changes) != 0 {
		t.Fatal(out, err)
	}
	if readFile(t, dir+"/z.yaml") != source {
		t.Fatal("preview changed source")
	}
	for _, args := range [][]string{
		{"point", "reschedule", "-dir", dir, "-version", "0.4.0", "-write", "Z-000003"},
		{"point", "reschedule", "-dir", dir, "-inherit", "-write", "Z-000003"},
		{"point", "default", "-dir", dir, "-scope", "index", "-version", "0.2.0", "-write"},
		{"point", "default", "-dir", dir, "-scope", "fragment", "-version", "0.3.0", "-write", "z.yaml"},
		{"point", "default", "-dir", dir, "-scope", "integration", "-version", "0.4.0", "-write", "compiler.example"},
		{"point", "move", "-dir", dir, "-to", "library.example", "-write", "Z-000003"},
	} {
		if out, err := runCommand(t, args...); err != nil || !strings.Contains(out, "Committed") {
			t.Fatal(args, out, err)
		}
	}
	out, err = runCommand(t, "point", "show", "-dir", dir, "-json", "Z-000003")
	var shown struct {
		From, File, EffectiveTarget string
		Record                      map[string]any
	}
	var raw map[string]json.RawMessage
	if err != nil || json.Unmarshal([]byte(out), &raw) != nil || string(raw["effective_target"]) != `"0.1.1"` {
		t.Fatal(out, err)
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil || shown.File != "a.yaml" || shown.From != "remaining" || shown.Record["id"] != "Z-000003" {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "point", "move", "-dir", dir, "-to", "library.example", "-write", "-json", "Z-000003")
	if err != nil || json.Unmarshal([]byte(out), &preview) != nil || !preview.Unchanged || preview.Preview {
		t.Fatal(out, err)
	}
}
func TestPointPlanningCLIArgumentAndOutputErrors(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, args := range [][]string{
		{"point", "reschedule", "-dir", dir, "Z-000003"}, {"point", "reschedule", "-dir", dir, "-version", "bad", "Z-000003"},
		{"point", "reschedule", "-dir", dir, "-version", "0.3.0", "-inherit", "Z-000003"}, {"point", "default", "-dir", dir, "-scope", "index", "-inherit"},
		{"point", "default", "-dir", dir, "-scope", "index", "-version", "0.3.0", "extra"}, {"point", "move", "-dir", dir, "-to", "unknown", "Z-000003"},
		{"point", "move", "-dir", dir, "-to", "library.example", "-version", "0.3.0", "Z-000003"},
	} {
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"point", "reschedule", "-dir", dir, "-version", "0.4.0", "Z-000003"}, {"point", "move", "-dir", dir, "-to", "library.example", "-json", "Z-000003"}} {
		if err := runCLI(args, v2BrokenWriter{}, v2BrokenWriter{}); err == nil {
			t.Fatal("output failure swallowed", args)
		}
	}
}
