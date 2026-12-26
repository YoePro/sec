package governance

import (
	"fmt"
	"strings"
)

// EffectiveReferences are derived additive reference identities, not evidence
// records or filesystem facts. Exact duplicate strings appear once in the view;
// meaningful text, case and path spelling remain unchanged. Authored input lists
// are never deduplicated/reordered and historical missing files are permitted.
// Contract: governance/governance-schema-v2.md §§4.1–4.2,5,6.1.
type EffectiveReferences struct{ Rules, Code, Tests []string }

// ResolveEffectiveReferences combines integration references followed by point
// references. Empty point lists do not override the parent. Only the canonical
// rules/code/tests fields participate, not historical evidence/requirements or
// bug/decision/dependency namespaces. This performs no filesystem IO.
// Contract: governance/governance-schema-v2.md §§4.1–4.2,5,6.1.
func ResolveEffectiveReferences(point WorkPoint, integration Integration) (EffectiveReferences, error) {
	result := EffectiveReferences{}
	for _, group := range []struct {
		name          string
		parent, point []string
		output        *[]string
	}{
		{"rules", integration.Rules, point.Rules, &result.Rules}, {"code", integration.Code, point.Code, &result.Code}, {"tests", integration.Tests, point.Tests, &result.Tests},
	} {
		*group.output = []string{}
		seen := map[string]bool{}
		for _, level := range []struct {
			name string
			refs []string
		}{{"integration", group.parent}, {"point", group.point}} {
			for i, reference := range level.refs {
				if strings.TrimSpace(reference) == "" {
					return EffectiveReferences{}, &Diagnostic{Field: fmt.Sprintf("%s.%s[%d]", level.name, group.name, i+1), Message: "reference must be nonempty text"}
				}
				if !seen[reference] {
					seen[reference] = true
					*group.output = append(*group.output, reference)
				}
			}
		}
	}
	return result, nil
}

func containsReference(references []string, wanted string) bool {
	for _, reference := range references {
		if reference == wanted {
			return true
		}
	}
	return false
}
