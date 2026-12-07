package testsupport

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

func TestCorpusRolesSelectionAndPromotion(t *testing.T) {
	seed := CorpusCase{ID: "seed-1", Input: "exploration/artifact-1", Roles: []CorpusRole{CorpusExploration}}
	property := CorpusCase{ID: "generated-1", Input: "generator-v1/seed=42", Roles: []CorpusRole{CorpusGenerated}}
	catalog, err := NewCorpusCatalog([]CorpusCase{seed, property})
	if err != nil {
		t.Fatal(err)
	}
	r := testRegression()
	r.OriginalInput = seed.Input
	promoted, err := catalog.Promote(seed.ID, r, "failure-artifacts/store-1")
	if err != nil {
		t.Fatal(err)
	}
	regression, err := promoted.Select(CorpusRegression)
	if err != nil || len(regression) != 1 || regression[0].ID != r.CaseID {
		t.Fatal(regression, err)
	}
	conformance, err := promoted.Select(CorpusConformance)
	if err != nil || !reflect.DeepEqual(conformance, regression) {
		t.Fatal(conformance, err)
	}
	all, _ := promoted.Select()
	if len(all) != 3 || all[0].ID != "generated-1" {
		t.Fatal(all)
	}
	if original, _ := catalog.Select(); len(original) != 2 {
		t.Fatal("promotion mutated original catalog")
	}
	// Simulate exploration engine pruning: canonical evidence remains available.
	curated, err := NewCorpusCatalog(regression)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := curated.Select(CorpusRegression); len(got) != 1 {
		t.Fatal(got)
	}
	regression[0].Roles[0] = CorpusExploration
	regression[0].Regression.Tracking = "changed"
	again, _ := promoted.Select(CorpusRegression)
	if again[0].Regression.Tracking != r.Tracking || again[0].Roles[0] != CorpusConformance {
		t.Fatal("selection leaks installed records")
	}
	seed.Roles[0] = CorpusExternal
	if got, _ := catalog.Select(CorpusExploration); len(got) != 1 {
		t.Fatal("input aliases catalog")
	}
	if _, err := catalog.Select("unknown"); err == nil {
		t.Fatal("unknown selection succeeded")
	}
	if _, err := catalog.Promote("missing", r, "artifact"); err == nil {
		t.Fatal("unknown source promoted")
	}
	if _, err := catalog.Promote("seed-1", r, ""); err == nil {
		t.Fatal("missing artifact")
	}
	if _, err := promoted.Promote("seed-1", r, "artifact"); err == nil {
		t.Fatal("duplicate stable case ID")
	}
	bad := r
	bad.OriginalInput = "another"
	if _, err := catalog.Promote("seed-1", bad, "artifact"); err == nil {
		t.Fatal("lost original reproducer")
	}
}

func TestCorpusRejectsUnprovenRoles(t *testing.T) {
	r := testRegression()
	valid := CorpusCase{ID: r.CaseID, Input: r.PreservedInput, Oracle: r.CurrentOracle, Roles: []CorpusRole{CorpusConformance, CorpusRegression}, Regression: &r}
	for _, mutate := range []func(*CorpusCase){
		func(c *CorpusCase) { c.ID = "" }, func(c *CorpusCase) { c.Input = "" }, func(c *CorpusCase) { c.Oracle = "" }, func(c *CorpusCase) { c.Roles = nil }, func(c *CorpusCase) { c.Roles = []CorpusRole{"unknown"} }, func(c *CorpusCase) { c.Roles = append(c.Roles, CorpusRegression) }, func(c *CorpusCase) { c.Roles = append(c.Roles, CorpusExploration) }, func(c *CorpusCase) { c.Regression = nil }, func(c *CorpusCase) { c.Regression.CaseID = "other" }, func(c *CorpusCase) { c.Regression.CurrentOracle = "old" }, func(c *CorpusCase) { c.External = &ExternalCorpus{} },
	} {
		bad := cloneCorpusCase(valid)
		mutate(&bad)
		if got, err := NewCorpusCatalog([]CorpusCase{{ID: "valid-control", Input: "generator/seed=1", Roles: []CorpusRole{CorpusGenerated}}, bad}); err == nil || len(got.cases) != 0 {
			t.Fatal("partial or invalid catalog installed", got, err)
		}
	}
	if _, err := NewCorpusCatalog([]CorpusCase{valid, valid}); err == nil {
		t.Fatal("duplicate case accepted")
	}
}

func TestExternalCorpusPinnedVersusMoving(t *testing.T) {
	entry := CorpusCase{ID: "external-1", Input: "archive/tests/valid.sec", Oracle: "rules/types/types.md", Roles: []CorpusRole{CorpusExternal, CorpusConformance}, External: &ExternalCorpus{Origin: "https://example.test/corpus", Identity: "sha256:" + strings.Repeat("a", 64), License: "owner-approved license reference", StoragePolicy: "replay from pinned archive"}}
	catalog, err := NewCorpusCatalog([]CorpusCase{entry})
	if err != nil {
		t.Fatal(err)
	}
	entry.External.Identity = "changed"
	got, _ := catalog.Select(CorpusExternal)
	if got[0].External.Identity == "changed" {
		t.Fatal("external evidence aliases caller")
	}
	got[0].External.Moving = true
	if _, err := NewCorpusCatalog(got); err == nil {
		t.Fatal("moving conformance accepted")
	}
	got[0].Roles = []CorpusRole{CorpusExternal}
	if _, err := NewCorpusCatalog(got); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*ExternalCorpus){func(e *ExternalCorpus) { e.Origin = "" }, func(e *ExternalCorpus) { e.Identity = "" }, func(e *ExternalCorpus) { e.License = "" }, func(e *ExternalCorpus) { e.StoragePolicy = "" }} {
		bad := cloneCorpusCase(entry)
		mutate(bad.External)
		if _, err := NewCorpusCatalog([]CorpusCase{bad}); err == nil {
			t.Fatal("missing external authority accepted")
		}
	}
}

func TestExternalCorpusContentIsActuallyPinned(t *testing.T) {
	input := []byte("independent external archive payload")
	digest := sha256.Sum256(input)
	evidence := ExternalCorpus{Origin: "https://example.test/archive", Identity: "sha256:" + hex.EncodeToString(digest[:]), License: "license-reference", StoragePolicy: "pinned archive"}
	if err := CheckExternalCorpusContent(evidence, input); err != nil {
		t.Fatal(err)
	}
	input[0] = 'X'
	if CheckExternalCorpusContent(evidence, input) == nil {
		t.Fatal("same-named replaced external input accepted")
	}
	evidence.Moving = true
	if CheckExternalCorpusContent(evidence, input) == nil {
		t.Fatal("moving input accepted")
	}
	evidence.Moving = false
	evidence.Identity = "latest"
	if CheckExternalCorpusContent(evidence, input) == nil {
		t.Fatal("unpinned input accepted")
	}
}
