package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestEmptyMatchCFGEmission preserves source-order storage-state decisions and
// one guard evaluation per arm at both target widths, including native dialect
// verification when the tool is configured. No empty union value is synthesized.
// Rules: rules/control-flow/flowcontrol_match.md §§3–5,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func TestEmptyMatchCFGEmission(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/control_flow/match_empty/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage19Source(t, string(data), arch, width)
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 13})
			if err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{"sec.storage.is_empty", `sec.match_pattern_kind = "empty-state"`, `sec.match_stage = "guard"`} {
				if !strings.Contains(string(output), marker) {
					t.Errorf("missing %s", marker)
				}
			}
			t.Run("dialect-verifiers", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				command := exec.Command(tool, "--sec-verify-match-cfg", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-ownership", "-", "-o", os.DevNull)
				command.Stdin = bytes.NewReader(output)
				if text, err := command.CombinedOutput(); err != nil {
					t.Fatalf("native verifier: %v\n%s", err, text)
				}
			})
			t.Run("moved-is-not-empty", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				lines := strings.Split(string(output), "\n")
				owned, stateTest, inserted := false, "", false
				var altered []string
				for _, line := range lines {
					if strings.Contains(line, "func.func") {
						owned = strings.Contains(line, `sec.source_name = "Owned"`)
					}
					if owned && stateTest == "" && strings.Contains(line, `"sec.storage.is_empty"`) {
						at := strings.Index(line, "=")
						stateTest = "    %empty_revival_probe " + line[at:]
					}
					altered = append(altered, line)
					if owned && !inserted && strings.Contains(line, `"sec.own.move_from_place"`) {
						if stateTest == "" {
							t.Fatal("owned move precedes its initialization test")
						}
						altered = append(altered, stateTest)
						inserted = true
					}
				}
				if !inserted {
					t.Fatal("fixture lost moved union payload")
				}
				command := exec.Command(tool, "--sec-verify-ownership", "-", "-o", os.DevNull)
				command.Stdin = strings.NewReader(strings.Join(altered, "\n"))
				text, err := command.CombinedOutput()
				if err == nil || !strings.Contains(string(text), "empty initialization state of moved or destroyed storage") {
					t.Fatalf("empty test revived a moved owner: %v\n%s", err, text)
				}
			})
			t.Run("existing-source-cases", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				legacy, err := os.ReadFile("../../../testdata/tooling/union_empty_catch_all.sec")
				if err != nil {
					t.Fatal(err)
				}
				model, err := buildPackage19Source(t, string(legacy), arch, width)
				if err != nil {
					t.Fatal(err)
				}
				text, err := EmitWithOptions(model, testPlan(width), EmitOptions{DialectVersion: 13})
				if err != nil {
					t.Fatal(err)
				}
				command := exec.Command(tool, "--sec-verify-match-cfg", "--sec-verify-ownership", "-", "-o", os.DevNull)
				command.Stdin = bytes.NewReader(text)
				if result, err := command.CombinedOutput(); err != nil {
					t.Fatalf("existing source cases: %v\n%s\n%s", err, result, text)
				}
			})
			corrupted := false
			for _, fn := range module.Functions {
				for i := range fn.Matches {
					if fn.Matches[i].SubjectStorage != 0 {
						fn.Matches[i].SubjectStorage = 0
						corrupted = true
						break
					}
				}
				if corrupted {
					break
				}
			}
			if !corrupted {
				t.Fatal("fixture lost empty subject")
			}
			output, err = EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 13})
			if err == nil || len(output) != 0 {
				t.Fatalf("invalid empty CFG produced %d bytes: %v", len(output), err)
			}
		})
	}
}
