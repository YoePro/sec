package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func discoveryIndex(registrations string) string {
	return "schema_version: 2\npurpose: Before\ndefault_target_version: \"0.1.1\"\nfragments:\n" + registrations
}

func discoveryRegistration(name, prefix, scope string) string {
	text := "  - path: " + name + "\n    owns: Synthetic obligations\n    point_prefix: " + prefix + "\n    next_point_id: 1\n"
	if scope != "" {
		text += "    implementation_scope: " + scope + "\n"
	}
	return text
}

func discoverySource(version string) string {
	if version != "" {
		version = "schema_version: " + version + "\n"
	}
	return version + "area: example\npurpose: Before\nintegrations: []\n"
}

func writeDiscoveryFile(t *testing.T, ledger, name, data string) {
	t.Helper()
	file := filepath.Join(ledger, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestV2WorkspaceDiscoveryScopeAndExclusions(t *testing.T) {
	ledger := t.TempDir()
	// Registration order remains authored, discovery output is lexical. Neither
	// scope nor permanent prefix is inferred from filenames, including stdlib.
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(discoveryRegistration("stdlib.yaml", "ORIGIN", "")+discoveryRegistration("group/core.yml", "LIBRARY", "library")))
	writeDiscoveryFile(t, ledger, "stdlib.yaml", discoverySource("2"))
	writeDiscoveryFile(t, ledger, "group/core.yml", discoverySource(""))
	for _, name := range []string{"licensing/third-party.yaml", "bug-reports/index.yaml", ".yamlstatus/claims.yaml", "missing-decisions.yaml", "implemented-decisions.yaml", "stdlib.yaml.bak", ".stdlib.yaml.yamlstatus-stage-test.tmp", "notes.txt"} {
		writeDiscoveryFile(t, ledger, name, "deliberately not valid YAML [")
	}
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil || discovery.Coverage() != RegistryDiscoveryOnly {
		t.Fatal(discovery, err)
	}
	data := discovery.Snapshot()
	if len(data.Fragments) != 2 || data.Fragments[0].Registration.Path != "group/core.yml" || data.Index.Fragments[0].Path != "stdlib.yaml" || data.MixedSchema || len(data.Warnings) != 0 {
		t.Fatalf("unexpected inventory %+v", data)
	}
	if data.Fragments[0].Registration.ImplementationScope != LibraryScope || data.Fragments[1].Registration.ImplementationScope != CompilerScope || data.Fragments[1].Registration.PointPrefix != "ORIGIN" || !data.Fragments[0].SchemaInherited {
		t.Fatal("guessed scope, origin or schema")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copy := discovery.Snapshot()
			copy.IndexSource[0] = '!'
			copy.Fragments[0].Source[0] = '!'
			copy.Index.Fragments[0].Path = "changed.yaml"
			copy.Fragments[0].Registration.Path = "changed.yaml"
		}()
	}
	wg.Wait()
	if discovery.Snapshot().IndexSource[0] != 's' || discovery.Snapshot().Fragments[0].Source[0] != 'a' || discovery.Snapshot().Fragments[0].Registration.Path != "group/core.yml" {
		t.Fatal("snapshots alias discovery data")
	}
	assertStageOriginal(t, ledger, "missing-decisions.yaml", "deliberately not valid YAML [")
}

func TestV2DiscoveryIncompleteRegistry(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(discoveryRegistration("missing.yaml", "MISSING", "")))
	writeDiscoveryFile(t, ledger, "unexpected.yaml", discoverySource("2"))
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	var problems *DiscoveryProblems
	if discovery != nil || !errors.As(err, &problems) || len(problems.Problems) != 2 {
		t.Fatal("returned incomplete success", discovery, err)
	}
	if problems.Problems[0].File != "index.yaml" || problems.Problems[0].Field != "fragments[1].path" || problems.Problems[1].File != "unexpected.yaml" {
		t.Fatal("non-deterministic or unlocated problems", err)
	}
	// A YAML-looking name is not hidden merely because it looks temporary or
	// happens to contain auxiliary-shaped data rather than a fragment body.
	writeDiscoveryFile(t, ledger, "draft.tmp.yaml", "schema_version: 1\nreports: []\n")
	_, err = DiscoverV2Workspace(lockTestContext(t), ledger)
	if !errors.As(err, &problems) || len(problems.Problems) != 3 || problems.Problems[0].File != "draft.tmp.yaml" {
		t.Fatal("guessed a content/name-based exclusion", err)
	}
}

func TestV2DiscoveryIndexAndVersionFailures(t *testing.T) {
	valid := discoveryIndex(discoveryRegistration("core.yaml", "CORE", ""))
	for name, source := range map[string]string{
		"absent":           "",
		"malformed":        "[\n",
		"unsupported":      strings.Replace(valid, "schema_version: 2", "schema_version: 99", 1),
		"v1 needs adapter": strings.Replace(valid, "schema_version: 2", "schema_version: 1", 1),
		"duplicate prefix": valid + discoveryRegistration("other.yaml", "CORE", ""),
		"duplicate path":   valid + discoveryRegistration("core.yaml", "OTHER", ""),
		"bad scope":        strings.Replace(valid, "point_prefix: CORE", "implementation_scope: guessed\n    point_prefix: CORE", 1),
		"unclean path":     strings.Replace(valid, "core.yaml", "folder/../core.yaml", 1),
		"NUL path":         strings.Replace(valid, "path: core.yaml", `path: "bad\0.yaml"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			ledger := t.TempDir()
			if source != "" {
				writeDiscoveryFile(t, ledger, "index.yaml", source)
			}
			writeDiscoveryFile(t, ledger, "core.yaml", discoverySource("2"))
			if discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger); err == nil || discovery != nil {
				t.Fatal("bad registry became standalone success", discovery, err)
			}
		})
	}
	for _, name := range []string{".yamlstatus/claims.yaml", "yamlstatus.lock/owner.yaml", "bug-reports/index.yaml", "missing-decisions.yaml", "implemented-decisions.yaml", "sub/licensing/policy.yaml"} {
		if _, err := ParseV2Index("index.yaml", []byte(discoveryIndex(discoveryRegistration(name, "EXCLUDED", "")))); err == nil {
			t.Fatal("registered an excluded source", name)
		}
	}
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", valid)
	writeDiscoveryFile(t, ledger, "core.yaml", discoverySource("99"))
	if discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger); err == nil || discovery != nil {
		t.Fatal("accepted unsupported fragment version", discovery, err)
	}
}

func TestV2DiscoveryMixedAndCoverage(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(discoveryRegistration("core.yaml", "CORE", "")))
	writeDiscoveryFile(t, ledger, "core.yaml", discoverySource("1"))
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil || !discovery.Snapshot().MixedSchema || len(discovery.Snapshot().Warnings) != 1 || discovery.Snapshot().Fragments[0].Version != SchemaV1 || discovery.Coverage() != RegistryDiscoveryOnly {
		t.Fatal(discovery, err)
	}
	// Discovery never certifies local integration bodies or full global facts.
	writeDiscoveryFile(t, ledger, "core.yaml", "schema_version: 2\nunvalidated_body: true\n")
	discovery, err = DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil || discovery.Coverage() != RegistryDiscoveryOnly {
		t.Fatal("discovery unexpectedly claimed local validation", discovery, err)
	}
}

func TestV2DiscoverySymlinksAndContention(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", discoveryIndex(discoveryRegistration("core.yaml", "CORE", "")))
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, []byte(discoverySource("2")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ledger, "core.yaml")); err != nil {
		t.Fatal(err)
	}
	if discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger); err == nil || discovery != nil {
		t.Fatal("followed registered symlink", discovery, err)
	}
	if err := os.Remove(filepath.Join(ledger, "core.yaml")); err != nil {
		t.Fatal(err)
	}
	writeDiscoveryFile(t, ledger, "core.yaml", discoverySource("2"))
	writer, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if discovery, err := DiscoverV2Workspace(ctx, ledger); discovery != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("observed workspace through exclusive lease", discovery, err)
	}
	closeTestLease(t, writer)
	if _, err := DiscoverV2Workspace(lockTestContext(t), ledger); err != nil {
		t.Fatal("failed after writer released", err)
	}
}
