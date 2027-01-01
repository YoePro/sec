package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// TestPlatformTargetProfileFingerprints proves human/JSON inspection uses the
// canonical resolved family baseline, with detached per-resource dependency keys.
// Rules: rules/platform/target_profiles.md §§12,23,33; rules/platform/platform_model.md §23;
// rules/compiler/compiler.md §64(3); rules/tooling/cli.md §10.
func TestPlatformTargetProfileFingerprints(t *testing.T) {
	for _, identity := range []string{"linux-amd64", "linux-armv7", "baremetal-cortex-m4"} {
		t.Run(identity, func(t *testing.T) {
			selected, ok := parseCompilerTarget(identity)
			if !ok {
				t.Fatal(identity)
			}
			definition, ok := platformtarget.Find(selected)
			if !ok {
				t.Fatal(identity)
			}
			profile, err := platformtarget.ResolveTargetProfile(definition, "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			want, err := definition.ProfileFingerprints(profile)
			if err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			if status := runPlatformTarget([]string{"info", "--target", identity, "--json"}, &out, &stderr); status != 0 {
				t.Fatalf("%d: %s", status, stderr.String())
			}
			var info platformTargetInfo
			if err := json.Unmarshal(out.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if info.ProfileFingerprints == nil || !reflect.DeepEqual(*info.ProfileFingerprints, want) || info.SafetyPolicy != platformtarget.StaticProofOrDynamicCheck {
				t.Fatalf("CLI drifted from canonical profile service: %+v", info.ProfileFingerprints)
			}
			out.Reset()
			if status := runPlatformTarget([]string{"info", "--target", identity}, &out, &stderr); status != 0 || !strings.Contains(out.String(), "profile fingerprint "+want.Profile) {
				t.Fatalf("human inspection omitted the canonical fingerprint: %d %s %s", status, out.String(), stderr.String())
			}
			if !strings.Contains(out.String(), "safety policy      "+string(platformtarget.StaticProofOrDynamicCheck)) {
				t.Fatalf("human inspection omitted the mandatory safety policy: %s", out.String())
			}
		})
	}
	selected, _ := parseCompilerTarget("linux-amd64")
	definition, _ := platformtarget.Find(selected)
	definition.Profile = "" // A registry with no resolved family has no valid plan, and so no profile key.
	info, err := platformTargetInfoOf(definition)
	if err == nil || !strings.Contains(err.Error(), "without a target-profile family") || info.ProfileFingerprints != nil || info.SafetyPolicy != "" {
		t.Fatalf("unresolved family acquired a positive profile fingerprint: %+v, %v", info.ProfileFingerprints, err)
	}
}
