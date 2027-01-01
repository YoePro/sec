package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sec/internal/governance"
)

// governanceFixture supplies real registered compiler/library fragments and
// paired decisions. Queries may create engine lock artifacts, never edit data.
// Contract: governance/governance-schema-v2.md — §§6.3–6.4,8–10.
func governanceFixture(t *testing.T) (string, string, map[string]string) {
	t.Helper()
	root, _ := fixture(t)
	ledger := filepath.Join(root, "governance")
	sources := map[string]string{
		"governance/index.yaml": `schema_version: 2
default_target_version: "0.1.1"
fragments:
  - path: work.yaml
    owns: Synthetic compiler work
    point_prefix: WORK
    next_point_id: 10
  - path: library.yaml
    owns: Synthetic library work
    point_prefix: LIB
    next_point_id: 2
    implementation_scope: library
`,
		"governance/work.yaml": `schema_version: 2
area: example
purpose: MCP selection acceptance
integrations:
  - id: fixture.work
    implemented:
      - id: WORK-000001
        description: Already complete
    partial:
      - id: WORK-000002
        description: Finish existing partial
        priority: high
    remaining:
      - id: WORK-000003
        description: Ready remaining work
      - id: WORK-000004
        description: Active decision is still blocking
        blocked_by_decisions: [MD-001]
      - id: WORK-000005
        description: Unfinished dependency
        depends_on: [WORK-000004]
      - id: WORK-000006
        description: Future release
        target_version: "0.2.0"
        priority: critical
      - id: WORK-000007
        description: Reserved by another worker
        priority: critical
      - id: WORK-000008
        description: Unknown decision is not resolved
        blocked_by_decisions: [MD-999]
      - id: WORK-000009
        description: Archived decision permits work
        blocked_by_decisions: [MD-002]
`,
		"governance/library.yaml": `schema_version: 2
area: example
purpose: Explicit library scope
integrations:
  - id: fixture.library
    implemented: []
    partial: []
    remaining:
      - id: LIB-000001
        description: Library work
`,
	}
	decision := `schema_version: 1
decisions:
  - id: %s
    area: synthetic
    rulebooks: [rules/example.md]
    description: Synthetic decision authority
    classification: blocking
    status: %s
`
	// Membership, rather than a stored status string, controls blocking.
	sources["missing-decisions.yaml"] = fmt.Sprintf(decision, "MD-001", "closed")
	sources["implemented-decisions.yaml"] = fmt.Sprintf(decision, "MD-002", "open")
	now := time.Now().UTC()
	sources["governance/"+governance.ClaimsRelativePath] = fmt.Sprintf(`schema_version: 1
claims:
  - point_id: WORK-000007
    claimant: Another worker
    claimed_at: %q
    expires_at: %q
`, now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano))
	for name, text := range sources {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, ledger, sources
}

// The SDK path returns the shared engine's complete selection model and honors
// its dependency, claim, version and scope rules without a second selector.
// Contract: internal/governance/ADAPTER_BOUNDARY.md; governance/governance-schema-v2.md — §§6.3–6.4,8–10.
func TestGovernanceSelectionEngineParity(t *testing.T) {
	root, ledger, sources := governanceFixture(t)
	client := connect(t, options{project: root, governance: ledger})
	listing, err := client.ListTools(context.Background(), nil)
	if err != nil || len(listing.Tools) != 9 {
		t.Fatal(listing, err)
	}
	var found bool
	for _, tool := range listing.Tools {
		if tool.Name == "governance.select" {
			found = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.InputSchema == nil || tool.OutputSchema == nil {
				t.Fatal(tool)
			}
		}
	}
	if !found {
		t.Fatal("governance.select missing")
	}
	for _, args := range []governanceSelectionArguments{
		{TargetVersion: "0.1.1", Sequential: true},
		{ThroughVersion: "0.1.1", File: "work.yaml", Integration: "fixture.work", Sequential: true},
		{Scope: "library", Sequential: true},
		{Scope: "all", Sequential: true},
		{TargetVersion: "0.2.0", Sequential: true},
		{TargetVersion: "9.0.0", Sequential: true},
		{File: "library.yaml", Scope: "compiler", Sequential: true},
	} {
		request, err := governanceSelectionRequest(args)
		if err != nil {
			t.Fatal(err)
		}
		want, err := governance.SelectWorkspaceWork(context.Background(), ledger, request)
		if err != nil {
			t.Fatal(err)
		}
		got := decode[governance.WorkSelection](t, call(t, client, "governance.select", args))
		if _, err := time.Parse(time.RFC3339Nano, got.ObservedAt); err != nil {
			t.Fatal(got, err)
		}
		got.ObservedAt = want.ObservedAt
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v: MCP %+v differs from engine %+v", args, got, want)
		}
	}
	for i := 0; i < 12; i++ {
		got := decode[governance.WorkSelection](t, call(t, client, "governance.select", governanceSelectionArguments{TargetVersion: "0.1.1"}))
		if got.Eligible != 3 || got.Empty || got.Point == nil || !got.Point.Ready ||
			(got.Point.ID != "WORK-000002" && got.Point.ID != "WORK-000003" && got.Point.ID != "WORK-000009") {
			t.Fatal(got)
		}
	}
	for name, want := range sources {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("query changed %s: %v", name, err)
		}
	}
}

func TestGovernanceSelectionRejectsInvalidRequestsAndLiveData(t *testing.T) {
	root, ledger, _ := governanceFixture(t)
	client := connect(t, options{project: root, governance: ledger})
	for _, args := range []map[string]any{
		{"root": t.TempDir()}, {"governance": t.TempDir()}, {"approved": true}, {"command": "anything"},
		{"file": "../work.yaml"}, {"file": filepath.Join(ledger, "work.yaml")},
		{"file": "missing.yaml"}, {"integration": "unknown"}, {"scope": "invalid"},
		{"target_version": "not-a-version"}, {"through_version": "not-a-version"},
		{"target_version": "0.1.1", "through_version": "0.2.0"},
	} {
		rejected(t, client, "governance.select", args)
	}
	// Validation is fresh and global: corruption outside the chosen file
	// cannot be hidden behind the query's compiler/file/version filters.
	if err := os.WriteFile(filepath.Join(ledger, "library.yaml"), []byte("schema_version: 99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rejected(t, client, "governance.select", governanceSelectionArguments{File: "work.yaml", TargetVersion: "0.1.1"})
}

func TestGovernanceSelectionStdioAndLaunchScope(t *testing.T) {
	root, ledger, _ := governanceFixture(t)
	client, closeClient := stdioClient(t, "--project", root, "--governance", ledger)
	got := decode[governance.WorkSelection](t, call(t, client, "governance.select", governanceSelectionArguments{TargetVersion: "0.1.1", Sequential: true}))
	if got.Point == nil || got.Point.ID != "WORK-000002" || got.Point.Description != "Finish existing partial" || got.Eligible != 3 {
		t.Fatal(got)
	}
	closeClient()
	// Tools remain opt-in, preserving the existing eight-tool startup surface.
	without := connect(t, options{project: root})
	rejected(t, without, "governance.select", noArguments{})
	for _, selected := range []string{filepath.Join(root, "missing"), filepath.Join(ledger, "index.yaml")} {
		if _, err := governanceDirectory(selected); err == nil {
			t.Fatalf("invalid launch directory accepted: %s", selected)
		}
	}
	if !strings.Contains(usage, "--governance DIR") {
		t.Fatal("missing launch help")
	}
}
