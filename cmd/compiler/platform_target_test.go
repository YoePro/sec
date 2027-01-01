package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestPlatformTargetInspection: `sec platform target list` lists every
// registered target, and `info` reports one target's frozen plan from
// canonical facts: identity, data model, typed alignments, an unresolved
// atomic minimum as unresolved (never a guess), the 64-bit Arena epoch with
// its panic outcome on a 32-bit target, compiler stage support and the plan
// fingerprint, identically in human and JSON form; unknown targets fail.
// Rules: rules/tooling/cli.md — § 10; rules/compiler/compiler.md — § 64(3).
func TestPlatformTargetInspection(t *testing.T) {
	run := func(args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := runPlatformCommand(args, &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}
	out, _, code := run("target", "list")
	if code != 0 || !strings.Contains(out, "linux-amd64") || !strings.Contains(out, "x86_64-pc-linux-gnu") || !strings.Contains(out, "baremetal-cortex-m4") {
		t.Fatalf("list: %d\n%s", code, out)
	}
	out, _, code = run("target", "info", "--target", "linux-armv7")
	for _, want := range []string{"linux-armv7 (armv7-unknown-linux-gnueabihf)", "32 bits, little-endian", "int64:8", "atomic align       int16:2 int32:4 int64:8 int8:1", "64-bit logical, panic on exhaustion", "fingerprint        plan "} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("info lacks %q (%d):\n%s", want, code, out)
		}
	}
	out, _, code = run("target", "info", "--target", "linux-armv7", "--json")
	var info platformTargetInfo
	if code != 0 || json.Unmarshal([]byte(out), &info) != nil || info.PointerWidthBits != 32 || info.EpochBits != 64 || info.EpochExhaustion != "panic" ||
		len(info.AtomicAlignments) != 4 || info.Fingerprints.Plan == "" || !info.Stages["semantic validation"] {
		t.Fatalf("json info: %d %+v", code, info)
	}
	// A target without verified atomic facts says so instead of guessing.
	if out, _, code = run("target", "info", "--target", "linux-armv6"); code != 0 || !strings.Contains(out, "atomic align       unresolved") || !strings.Contains(out, "atomics 0,") {
		t.Fatalf("linux-armv6 (%d):\n%s", code, out)
	}
	if _, stderr, code := run("target", "info", "--target", "plan9-mips"); code == 0 || !strings.Contains(stderr, "no registered target plan9-mips") {
		t.Fatalf("unknown target accepted: %d %s", code, stderr)
	}
	if _, stderr, code := run("target", "show"); code == 0 || !strings.Contains(stderr, "usage: sec platform target") {
		t.Fatalf("bad subcommand: %d %s", code, stderr)
	}
}

// TestPlatformTargetAliasIdentity verifies canonical CLI inspection uses the
// same plan and fingerprint for a defined alias; unknown identities still fail.
// Rules: rules/platform/platform_model.md §§16,21; rules/tooling/cli.md §10.
func TestPlatformTargetAliasIdentity(t *testing.T) {
	inspect := func(name string) (string, int) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := runPlatformCommand([]string{"target", "info", "--target", name, "--json"}, &stdout, &stderr)
		return stdout.String(), code
	}
	canonical, code := inspect("macos-amd64")
	alias, aliasCode := inspect("darwin-amd64")
	if code != 0 || aliasCode != 0 || canonical != alias {
		t.Fatalf("alias changed inspected plan: %d %d\n%s\n%s", code, aliasCode, canonical, alias)
	}
	if _, code := inspect("not-an-os-amd64"); code == 0 {
		t.Fatal("CLI accepted unknown identity")
	}
}
