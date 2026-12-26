package governance

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestEffectiveReferencesAreAdditiveDetachedAndVerbatim(t *testing.T) {
	parent := Integration{Rules: []string{"rules/types.md §3", "shared", "rules/types.md §4"}, Code: []string{"missing/historical.go", "same.go"}, Tests: []string{"old_test.go"}}
	point := WorkPoint{Rules: []string{"shared", "point rule", "point rule"}, Code: []string{}, Tests: nil}
	beforeParent, beforePoint := cloneRecord(parent), cloneRecord(point)
	refs, err := ResolveEffectiveReferences(point, parent)
	if err != nil || !reflect.DeepEqual(refs.Rules, []string{"rules/types.md §3", "shared", "rules/types.md §4", "point rule"}) || !reflect.DeepEqual(refs.Code, parent.Code) || !reflect.DeepEqual(refs.Tests, parent.Tests) {
		t.Fatal(refs, err)
	}
	refs.Rules[0] = "changed"
	refs.Code[0] = "changed"
	refs.Tests[0] = "changed"
	if !reflect.DeepEqual(parent, beforeParent) || !reflect.DeepEqual(point, beforePoint) {
		t.Fatal("reference resolution rewrote source lists")
	}
	distinct, err := ResolveEffectiveReferences(WorkPoint{Code: []string{"A.go", "a.go", "a/../a.go", " a.go "}}, Integration{})
	if err != nil || len(distinct.Code) != 4 {
		t.Fatal("normalized distinct source references", distinct, err)
	}
	empty, err := ResolveEffectiveReferences(WorkPoint{}, Integration{})
	if err != nil || empty.Rules == nil || empty.Code == nil || empty.Tests == nil {
		t.Fatal(empty, err)
	}
}

func TestEffectiveReferencesRejectBlankAtEveryScopeAndKind(t *testing.T) {
	for _, field := range []string{"rules", "code", "tests"} {
		for _, level := range []string{"point", "integration"} {
			t.Run(level+"/"+field, func(t *testing.T) {
				point, parent := WorkPoint{}, Integration{}
				refs := []string{" \t\n"}
				switch level + "/" + field {
				case "point/rules":
					point.Rules = refs
				case "point/code":
					point.Code = refs
				case "point/tests":
					point.Tests = refs
				case "integration/rules":
					parent.Rules = refs
				case "integration/code":
					parent.Code = refs
				case "integration/tests":
					parent.Tests = refs
				}
				result, err := ResolveEffectiveReferences(point, parent)
				var diagnostic *Diagnostic
				if !errors.As(err, &diagnostic) || diagnostic.Field != level+"."+field+"[1]" || !reflect.DeepEqual(result, EffectiveReferences{}) {
					t.Fatal(result, err)
				}
			})
		}
	}
}

func TestWorkspaceEffectiveReferencesIncludeExcludedPoints(t *testing.T) {
	source := identityFragment("example.integration", "remaining", "A-000001", "")
	source = strings.Replace(source, "        description: Synthetic obligation\n", "        description: Synthetic obligation\n        rules: [point.rule, shared.rule]\n        code: [point.go]\n", 1)
	source += "    rules: [parent.rule, shared.rule]\n    code: [historical/missing.go]\n    tests: [parent_test.go]\n"
	discovery := originDiscovery(t, originRegistration("example.yaml", "A", "2", ""), map[string]string{"example.yaml": source})
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{Mode: ExactVersion, Version: targetVersion(t, "9.0.0")})
	if err != nil {
		t.Fatal(err)
	}
	if len(selectedVersionIDs(query.Snapshot())) != 0 {
		t.Fatal("bad fixture")
	}
	id := mustIdentity(t, "A-000001")
	refs, known := query.EffectiveReferencesOf(id)
	if !known || !reflect.DeepEqual(refs.Rules, []string{"parent.rule", "shared.rule", "point.rule"}) || !reflect.DeepEqual(refs.Code, []string{"historical/missing.go", "point.go"}) {
		t.Fatal(refs, known)
	}
	if _, known := query.EffectiveReferencesOf(mustIdentity(t, "A-000002")); known {
		t.Fatal("invented point references")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copy, _ := query.EffectiveReferencesOf(id)
			copy.Rules[0] = "changed"
			copy.Tests[0] = "changed"
		}()
	}
	wg.Wait()
	refs, _ = query.EffectiveReferencesOf(id)
	if refs.Rules[0] != "parent.rule" || refs.Tests[0] != "parent_test.go" {
		t.Fatal("query reference views alias internal/source data")
	}
}
