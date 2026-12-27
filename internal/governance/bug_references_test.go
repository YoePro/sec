package governance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const referenceBugRegistry = `schema_version: 1
purpose: Independent registry
status_values: {open: Pending, fixed: Complete}
reports:
  - id: BUG-000001
    status: open
    report: open/a.md
    future_metadata: [preserve, without, interpretation]
  - id: BUG-000002
    status: fixed
    report: fixed/b.md
`

func bugReferenceDiscovery(t *testing.T) *WorkspaceDiscovery {
	t.Helper()
	a := `schema_version: 2
area: example
purpose: Reference tests
integrations:
  - id: a.integration
    bugs: [BUG-000001]
    notes:
      - kind: general
        text: BUG-888888 is historical prose, not a bug reference
    implemented:
      - id: A-000001
        description: Complete
        bugs: [BUG-000002]
    partial:
      - id: A-000002
        description: Partial
        bugs: [BUG-000001]
    remaining:
      - id: A-000003
        description: Remaining
        bugs: [BUG-999999]
`
	b := `schema_version: 2
area: library
purpose: Library references
integrations:
  - id: b.integration
    implemented: []
    partial: []
    remaining:
      - id: B-000001
        description: Library work
        bugs: [BUG-000002]
`
	return originDiscovery(t, originRegistration("a.yaml", "A", "10", "")+originRegistration("b.yaml", "B", "10", "library"), map[string]string{"a.yaml": a, "b.yaml": b})
}

func TestBugReferencesAllStatesScopesAndUnknownIDs(t *testing.T) {
	discovery := bugReferenceDiscovery(t)
	before := discovery.Snapshot()
	registry := parseBugRegistry([]byte(referenceBugRegistry))
	report, err := CheckWorkspaceBugReferences(lockTestContext(t), discovery, registry)
	if err != nil {
		t.Fatal(err)
	}
	if report.Verified || report.Coverage != WorkspaceBugReferencesOnly || report.SchemaVersion != 1 || report.GovernanceSchemaVersion != 2 || report.VerifiedReferences != 4 || report.BrokenReferences != 1 || report.UnverifiableReferences != 0 || len(report.References) != 5 {
		t.Fatal(report)
	}
	want := []struct {
		field, point string
		line         int
		scope        ImplementationScope
		state        BugReferenceState
	}{
		{"integrations[1].bugs[1]", "", 6, CompilerScope, BugReferenceVerified},
		{"integrations[1].implemented[1].bugs[1]", "A-000001", 13, CompilerScope, BugReferenceVerified},
		{"integrations[1].partial[1].bugs[1]", "A-000002", 17, CompilerScope, BugReferenceVerified},
		{"integrations[1].remaining[1].bugs[1]", "A-000003", 21, CompilerScope, BugReferenceBroken},
		{"integrations[1].remaining[1].bugs[1]", "B-000001", 11, LibraryScope, BugReferenceVerified},
	}
	for i, expected := range want {
		actual := report.References[i]
		if actual.Field != expected.field || actual.PointID != expected.point || actual.Line != expected.line || actual.Scope != expected.scope || actual.State != expected.state {
			t.Fatal(actual, expected)
		}
	}
	if !reflect.DeepEqual(before, discovery.Snapshot()) {
		t.Fatal("bug reference check changed governance")
	}
	report.References[0].ID = "BUG-000099"
	report.Authority.IDs[0] = "BUG-000099"
	again, err := CheckWorkspaceBugReferences(lockTestContext(t), discovery, registry)
	if err != nil || again.References[0].ID != "BUG-000001" || again.Authority.IDs[0] != "BUG-000001" {
		t.Fatal(again, err)
	}
	// The canonical tracker record's fixed/open status never invalidates an ID.
	data, _ := json.Marshal(again)
	if strings.Contains(string(data), "BUG-888888") || strings.Contains(string(data), "open/a.md") || strings.Contains(string(data), "fixed/b.md") {
		t.Fatal(string(data))
	}
}

func TestBugReferenceAuthorityUnavailableAndInvalid(t *testing.T) {
	discovery := bugReferenceDiscovery(t)
	for _, registry := range []*BugRegistry{nil, {}, parseBugRegistry([]byte("schema_version: 99\nreports: []\n")), {state: BugAuthorityUnavailable, problem: &Diagnostic{File: BugRegistryPath, Message: "unavailable"}}} {
		report, err := CheckWorkspaceBugReferences(lockTestContext(t), discovery, registry)
		if err != nil || report.Verified || report.VerifiedReferences != 0 || report.BrokenReferences != 0 || report.UnverifiableReferences != 5 || report.Authority.State == BugAuthorityAvailable {
			t.Fatal(report, err)
		}
		for _, ref := range report.References {
			if ref.State != BugReferenceUnverifiable {
				t.Fatal(ref)
			}
		}
		if report.Authority.Problem == nil {
			t.Fatal("lost authority diagnosis")
		}
		report.Authority.Problem.Message = "changed caller copy"
		if registry != nil && registry.problem != nil && registry.problem.Message == "changed caller copy" {
			t.Fatal("diagnostic aliases authority")
		}
	}
}

func TestBugRegistryIdentityProjectionStrictness(t *testing.T) {
	invalid := []string{
		"", "[one]", "schema_version: 1\n", "schema_version: \"1\"\nreports: []\n",
		"schema_version: 2\nreports: []\n", "schema_version: 1\nreports: {}\n",
		"schema_version: 1\nreports: [BUG-000001]\n", "schema_version: 1\nreports: [{status: open}]\n",
		"schema_version: 1\nreports: [{id: 1}]\n", "schema_version: 1\nreports: [{id: BUG-123}]\n",
		"schema_version: 1\nreports: [{id: A-000001}]\n", "schema_version: 1\nreports: [{id: BUG-000001, id: BUG-000002}]\n",
		"schema_version: 1\nreports: [{id: BUG-000001}, {id: BUG-000001}]\n",
		referenceBugRegistry + "---\nreports: []\n", "schema_version: 1\nreports: &reports []\n",
	}
	for _, source := range invalid {
		result := parseBugRegistry([]byte(source)).Snapshot()
		if result.State != BugAuthorityInvalid || len(result.IDs) != 0 || result.Problem == nil {
			t.Fatal(source, result)
		}
	}
	for _, source := range []string{referenceBugRegistry, "schema_version: 1\nreports: []\n", "schema_version: 0x1\nreports: []\n", "schema_version: 1\nextra_tracker_field: opaque\nreports: [{id: BUG-000001, status: tracker-owned}]\n"} {
		result := parseBugRegistry([]byte(source)).Snapshot()
		if result.State != BugAuthorityAvailable || result.Problem != nil {
			t.Fatal(result)
		}
	}
}

func TestReadBugRegistryUnavailableInvalidStableAndReadOnly(t *testing.T) {
	root := t.TempDir()
	registry, err := ReadBugRegistry(lockTestContext(t), root)
	if err != nil || registry.Snapshot().State != BugAuthorityUnavailable {
		t.Fatal(registry, err)
	}
	file := filepath.Join(root, filepath.FromSlash(BugRegistryPath))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(referenceBugRegistry), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err = ReadBugRegistry(lockTestContext(t), root)
	if err != nil || registry.Snapshot().State != BugAuthorityAvailable || len(registry.Snapshot().IDs) != 2 {
		t.Fatal(registry, err)
	}
	actual, err := os.ReadFile(file)
	if err != nil || string(actual) != referenceBugRegistry {
		t.Fatal("read rewrote tracker", err)
	}
	if err := os.WriteFile(file, []byte("schema_version: 1\nreports: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err = ReadBugRegistry(lockTestContext(t), root)
	if err != nil || registry.Snapshot().State != BugAuthorityInvalid {
		t.Fatal(registry, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	registry, err = ReadBugRegistry(lockTestContext(t), root)
	if err != nil || registry.Snapshot().State != BugAuthorityUnavailable {
		t.Fatal(registry, err)
	}
	bytes, _ := json.Marshal(registry.Snapshot())
	if strings.Contains(string(bytes), root) {
		t.Fatal("authority errors leak root", string(bytes))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if registry, err := ReadBugRegistry(ctx, root); registry != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(registry, err)
	}
}

func TestBugReferenceIntegrityCancellationAndConcurrentDetachment(t *testing.T) {
	discovery := bugReferenceDiscovery(t)
	registry := parseBugRegistry([]byte(referenceBugRegistry))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report, err := CheckWorkspaceBugReferences(ctx, discovery, registry); !errors.Is(err, context.Canceled) || report.Coverage != "" {
		t.Fatal(report, err)
	}
	invalid := &WorkspaceDiscovery{data: cloneRecord(discovery.data)}
	invalid.data.Fragments[0].Source = []byte("schema_version: 1\n")
	if report, err := CheckWorkspaceBugReferences(lockTestContext(t), invalid, registry); err == nil || report.Coverage != "" {
		t.Fatal(report, err)
	}
	if report, err := CheckWorkspaceBugReferences(lockTestContext(t), nil, registry); err == nil || report.Coverage != "" {
		t.Fatal(report, err)
	}
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 3 {
				report, err := CheckWorkspaceBugReferences(context.Background(), discovery, registry)
				if err != nil {
					t.Error(err)
					return
				}
				report.Authority.IDs[0] = "BUG-111111"
				report.References[0].File = "changed"
			}
		}()
	}
	group.Wait()
}

func TestBugRegistryRefusesSymlinkAuthority(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "authority.yaml")
	if err := os.WriteFile(outside, []byte(referenceBugRegistry), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "bug-reports"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, filepath.FromSlash(BugRegistryPath))); err != nil {
		t.Skip("symlink creation unavailable", err)
	}
	registry, err := ReadBugRegistry(lockTestContext(t), root)
	if err != nil || registry.Snapshot().State != BugAuthorityUnavailable {
		t.Fatal(registry, err)
	}
}

func TestBugReferencesEmptyWorkspacesAndDeterministicJSON(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	for _, registry := range []*BugRegistry{parseBugRegistry([]byte("schema_version: 1\nreports: []\n")), nil, parseBugRegistry([]byte("schema_version: 0\n"))} {
		report, err := CheckWorkspaceBugReferences(lockTestContext(t), discovery, registry)
		if err != nil || len(report.References) != 0 || report.References == nil || report.Authority.IDs == nil || report.Verified != (report.Authority.State == BugAuthorityAvailable) {
			t.Fatal(report, err)
		}
		first, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		again, err := CheckWorkspaceBugReferences(lockTestContext(t), discovery, registry)
		if err != nil {
			t.Fatal(err)
		}
		second, err := json.Marshal(again)
		if err != nil || string(first) != string(second) {
			t.Fatal("nondeterministic report", err)
		}
	}
}
