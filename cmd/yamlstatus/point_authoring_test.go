package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPointAuthoringCLIEndToEnd(t *testing.T) {
	dir := v2ReadFixture(t)
	initialStats, err := runCommand(t, "-dir", dir, "-listfiles", "-json")
	if err != nil {
		t.Fatal(err)
	}
	before := readFile(t, dir+"/index.yaml")
	args := []string{"point", "new", "-dir", dir, "-file", "z.yaml", "-integration", "compiler.example", "-description", "A new obligation: exact text", "-priority", "high", "-expectation", "Explicit expected result", "-json"}
	out, err := runCommand(t, args...)
	var creation struct {
		ID, Created string
		Preview     bool
		NextCounter string `json:"next_counter"`
	}
	if err != nil || json.Unmarshal([]byte(out), &creation) != nil || creation.ID != "Z-000010" || creation.Created == "" || creation.NextCounter != "11" || !creation.Preview {
		t.Fatal(out, err)
	}
	if readFile(t, dir+"/index.yaml") != before {
		t.Fatal("preview consumed ID")
	}
	args = append(args, "-write")
	out, err = runCommand(t, args...)
	if err != nil || json.Unmarshal([]byte(out), &creation) != nil || creation.Preview {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "point", "show", "-dir", dir, "-json", creation.ID)
	var shown struct {
		Target          string
		Record          map[string]any
		EffectiveTarget string `json:"effective_target"`
	}
	if err != nil || json.Unmarshal([]byte(out), &shown) != nil || shown.Record["priority"] != "high" || shown.Record["expectation"] != "Explicit expected result" || shown.EffectiveTarget != "0.1.1" {
		t.Fatal(out, err)
	}
	for _, args := range [][]string{
		{"point", "edit", "-dir", dir, "-field", "description", "-value", "New text: exact\nsecond line", "-write", creation.ID},
		{"point", "edit", "-dir", dir, "-field", "priority", "-value", "critical", "-write", creation.ID},
		{"point", "edit", "-dir", dir, "-field", "expectation", "-unset", "-write", creation.ID},
		{"point", "edit", "-dir", dir, "-field", "rules", "-value", "[rules/example.md]", "-write", creation.ID},
		{"point", "edit", "-dir", dir, "-field", "depends_on", "-value", "[Z-000001]", "-write", creation.ID},
		{"point", "comment", "-dir", dir, "-author", "Codex", "-text", "Real deliberate annotation", "-write", creation.ID},
		{"point", "note", "-dir", dir, "-kind", "status", "-text", "Context, not a second state", "-write", creation.ID},
		{"point", "comment", "-dir", dir, "-integration", "-author", "Codex", "-text", "Integration context", "-write", "compiler.example"},
		{"point", "note", "-dir", dir, "-integration", "-kind", "verification", "-text", "Historical context", "-write", "compiler.example"},
	} {
		if out, err := runCommand(t, args...); err != nil || !strings.Contains(out, "Committed") {
			t.Fatal(args, out, err)
		}
	}
	out, err = runCommand(t, "point", "show", "-dir", dir, "-json", creation.ID)
	if err != nil || json.Unmarshal([]byte(out), &shown) != nil || shown.Record["description"] != "New text: exact\nsecond line" || shown.Record["priority"] != "critical" {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "point", "remove", "-dir", dir, creation.ID)
	if err != nil || !strings.Contains(out, "Preview remove") {
		t.Fatal(out, err)
	}
	if out, err := runCommand(t, "point", "show", "-dir", dir, creation.ID); err != nil || !strings.Contains(out, creation.ID) {
		t.Fatal(out, err)
	}
	out, err = runCommand(t, "point", "remove", "-dir", dir, "-write", creation.ID)
	if err != nil || !strings.Contains(out, "Committed remove") {
		t.Fatal(out, err)
	}
	if _, err := runCommand(t, "point", "show", "-dir", dir, creation.ID); err == nil {
		t.Fatal("removed ID still present")
	}
	// The removed number remains issued: the next allocation does not recycle it.
	out, err = runCommand(t, "point", "new", "-dir", dir, "-file", "z.yaml", "-integration", "compiler.example", "-description", "next", "-json")
	if err != nil || json.Unmarshal([]byte(out), &creation) != nil || creation.ID != "Z-000011" {
		t.Fatal(out, err)
	}
	finalStats, err := runCommand(t, "-dir", dir, "-listfiles", "-json")
	if err != nil || finalStats != initialStats {
		t.Fatal("annotations changed checklist statistics", err)
	}

}
func TestPointAuthoringCLIRejectsUnsafePatchesAndErrors(t *testing.T) {
	dir := v2ReadFixture(t)
	for _, args := range [][]string{
		{"point", "edit", "-dir", dir, "-field", "description", "-value", string([]byte{0xff}), "Z-000003"},
		{"point", "new", "-dir", dir, "-file", "z.yaml", "-integration", "compiler.example", "-description", "x", "-priority", "urgent"},
		{"point", "new", "-dir", dir, "-file", "z.yaml", "-integration", "compiler.example", "-description", "x", "Z-999999"},
		{"point", "edit", "-dir", dir, "-field", "priority", "-value", "high", "-unset", "Z-000003"},
		{"point", "edit", "-dir", dir, "-field", "created", "-value", "2026-01-01", "Z-000003"},
		{"point", "edit", "-dir", dir, "-field", "code", "-value", "plain text", "Z-000003"},
		{"point", "edit", "-dir", dir, "-field", "depends_on", "-value", "[Z-999999]", "Z-000003"},
		{"point", "edit", "-dir", dir, "-field", "blocked_by_decisions", "-value", "[MD-999]", "Z-000003"},
		{"point", "comment", "-dir", dir, "-text", "No invented identity", "Z-000003"},
		{"point", "note", "-dir", dir, "-kind", "invented", "-text", "bad", "Z-000003"},
		{"point", "show", "-dir", dir, "-write", "Z-000003"},
	} {
		if out, err := runCommand(t, args...); err == nil {
			t.Fatal(args, out)
		}
	}
	for _, args := range [][]string{{"point", "show", "-dir", dir, "Z-000003"}, {"point", "edit", "-dir", dir, "-field", "priority", "-value", "high", "-json", "Z-000003"}, {"point", "new", "-dir", dir, "-file", "z.yaml", "-integration", "compiler.example", "-description", "new", "-json"}} {
		if err := runCLI(args, v2BrokenWriter{}, v2BrokenWriter{}); err == nil {
			t.Fatal("output failure swallowed", args)
		}
	}
}
