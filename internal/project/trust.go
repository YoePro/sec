package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

// TrustPackage is one eligible analysis-contract package instance that the
// selected plan's binding/runtime/platform/package resolver discovered. The
// resolver, not the manifest, selects version and fingerprint.
// Rules: rules/projects/projects.md — § 54(2)-(3); rules/platform/ffi.md — § 57.
type TrustPackage struct {
	ID          string
	Version     string
	Fingerprint string
	Origin      string
}

// TrustAuthorization is the effective external-contracts authorization of
// one selected build profile, Target and Variant. ExternalContracts is the
// normalized (sorted, unique) authorized package ID set; Scope and Line name
// the manifest table that supplied it, empty when no table did and the
// default empty set applies. Packages holds the eligible package resolved
// for each authorized ID.
// Rules: rules/projects/projects.md — § 54(1)-(2), (5).
type TrustAuthorization struct {
	ExternalContracts []string
	Scope             string
	Line              int
	Packages          map[string]TrustPackage
}

// Authorizes reports whether id is explicitly authorized. An ordinary
// import, a dependency of an authorized package, a version match or an
// unsafe context never grants authority (§ 54(4)); only membership in the
// selected list does.
// Rules: rules/projects/projects.md — § 54(2), (4).
func (authorization TrustAuthorization) Authorizes(id string) bool {
	index := sort.SearchStrings(authorization.ExternalContracts, id)
	return index < len(authorization.ExternalContracts) && authorization.ExternalContracts[index] == id
}

// Fingerprint identifies what the plan trusts: the authorized package IDs and,
// for each one, the selected version, content and origin. The scope that wrote
// the list is no part of it. It is empty when nothing is authorized.
// Rules: rules/projects/projects.md — § 54; rules/platform/platform_model.md — § 23;
// rules/platform/ffi.md — § 57.6.
func (authorization TrustAuthorization) Fingerprint() string {
	if len(authorization.ExternalContracts) == 0 {
		return ""
	}
	facts := []TrustPackage{}
	for _, id := range authorization.ExternalContracts {
		selected := authorization.Packages[id]
		selected.ID = id
		facts = append(facts, selected)
	}
	encoded, _ := json.Marshal([]any{"sec.contract-trust/1", facts})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// trustList is one validated trust table: present reports whether it wrote
// external_contracts (an omitted field inherits).
type trustList struct {
	ids     []string
	present bool
	scope   string
	line    int
}

// parseTrustTable validates one trust table. Schema 1 permits only
// external_contracts: an array of unique nonempty package ID strings. Any
// error yields no list, so an invalid table never authorizes partially.
// Rules: rules/projects/projects.md — § 54(2)-(4).
func parseTrustTable(text string, table stackTable) (trustList, []ConfigurationDiagnostic) {
	scope := joinScope(table.path)
	tableLine := manifestKeyLine(text, table.path)
	fields, ok := table.value.(map[string]any)
	if !ok {
		return trustList{}, []ConfigurationDiagnostic{{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: tableLine,
			Message: fmt.Sprintf("[%s] must be a TOML table with external_contracts", scope)}}
	}
	keyLine := func(key string) int {
		if line := manifestKeyLine(text, append(append([]string(nil), table.path...), key)); line != 0 {
			return line
		}
		return tableLine
	}
	var problems []ConfigurationDiagnostic
	for _, key := range sortedKeys(fields) {
		if key != "external_contracts" {
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: keyLine(key),
				Message: fmt.Sprintf("[%s] has unknown key %q; schema 1 permits only external_contracts", scope, key)})
		}
	}
	list := trustList{scope: scope, line: tableLine}
	value, found := fields["external_contracts"]
	if found {
		list.present, list.line = true, keyLine("external_contracts")
		entries, isArray := value.([]any)
		if !isArray {
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: list.line,
				Message: fmt.Sprintf("[%s].external_contracts = %s is not an array of package ID strings", scope, tomlDisplay(value))})
		}
		seen := map[string]bool{}
		for position, entry := range entries {
			id, isString := entry.(string)
			if !isString {
				problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: list.line,
					Message: fmt.Sprintf("[%s].external_contracts[%d] = %s is not a package ID string", scope, position, tomlDisplay(entry))})
				continue
			}
			if reason := trustPackageIDProblem(id); reason != "" {
				problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: list.line,
					Message: fmt.Sprintf("[%s].external_contracts[%d] = %q %s", scope, position, id, reason)})
				continue
			}
			if seen[id] {
				problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustInvalid, Scope: scope, Line: list.line,
					Message: fmt.Sprintf("[%s].external_contracts lists %q more than once", scope, id)})
				continue
			}
			seen[id] = true
			list.ids = append(list.ids, id)
		}
	}
	if len(problems) != 0 {
		return trustList{}, problems
	}
	sort.Strings(list.ids)
	return list, nil
}

// trustPackageIDProblem rejects the forms § 54(2) excludes from a package
// ID: empty or blank text, filenames and paths, URLs, wildcards, versions
// and policy expressions. projects.md defines no further ID grammar, so an
// ID is a dot-separated sequence of nonempty segments of ASCII letters,
// digits, '-' and '_' (for example "vendor.crypto-bindings").
// Rules: rules/projects/projects.md — § 54(2).
func trustPackageIDProblem(id string) string {
	switch {
	case strings.TrimSpace(id) == "":
		return "is empty"
	case strings.Contains(id, "://"):
		return "is a URL, not a package ID"
	case strings.ContainsAny(id, `/\`):
		return "is a path, not a package ID"
	case strings.ContainsAny(id, "*?[]{}"):
		return "is a wildcard pattern; list each package ID explicitly"
	case strings.ContainsAny(id, "@<>=^~,"):
		return "names a version or version constraint; the resolver selects the version"
	case strings.HasSuffix(strings.ToLower(id), ".toml"):
		return "is a filename, not a package ID"
	}
	for _, segment := range strings.Split(id, ".") {
		if segment == "" {
			return "has an empty dot-separated segment"
		}
		for _, r := range segment {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return fmt.Sprintf("contains %q; a package ID uses letters, digits, '-', '_' and '.'", r)
			}
		}
	}
	return ""
}

// ValidateTrustTables validates every trust table of the manifest, including
// those of unselected build profiles, Variants and Targets (§ 54(3): all
// table syntax and value domains are always checked).
// Rules: rules/projects/projects.md — § 54(2)-(4).
func ValidateTrustTables(text string) []ConfigurationDiagnostic {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	var problems []ConfigurationDiagnostic
	for _, table := range manifestScopedTables(doc, "trust") {
		_, tableProblems := parseTrustTable(text, table)
		problems = append(problems, tableProblems...)
	}
	return problems
}

// ResolveTrust computes the effective external-contracts authorization of
// one selected build profile, Target and Variant. An empty profile selects
// [build].profile. Scopes apply from least to
// most specific ([analysis.trust], [profile.P.trust], [variant.V.trust],
// [target.T.trust], [target.T.variant.V.trust]); a present list replaces the
// inherited one completely, an empty list revokes it, an omitted field
// inherits. There is no union and no transitive grant. Only the selected
// list activates resolution: each authorized ID must match exactly one
// eligible package of the selected plan (C1008 when none, C1009 when
// several). Any configuration error yields the empty authorization.
// Rules: rules/projects/projects.md — § 54(1)-(5).
func ResolveTrust(text, profile, target, variant string, eligible []TrustPackage) (TrustAuthorization, []ConfigurationDiagnostic) {
	authorization := TrustAuthorization{Packages: map[string]TrustPackage{}}
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return authorization, nil
	}
	if problems := ValidateTrustTables(text); len(problems) != 0 {
		return authorization, problems
	}
	if build, _ := doc.Values["build"].(map[string]any); profile == "" {
		profile, _ = build["profile"].(string)
	}
	for _, path := range selectedAnalysisScopes(profile, target, variant) {
		parent, err := doc.Table(path...)
		if err != nil || parent == nil {
			continue
		}
		value, found := parent["trust"]
		if !found {
			continue
		}
		list, _ := parseTrustTable(text, stackTable{path: append(append([]string(nil), path...), "trust"), value: value})
		if list.present {
			authorization.ExternalContracts = list.ids
			authorization.Scope, authorization.Line = list.scope, list.line
		}
	}
	candidates := map[string][]TrustPackage{}
	for _, candidate := range eligible {
		candidates[candidate.ID] = append(candidates[candidate.ID], candidate)
	}
	var problems []ConfigurationDiagnostic
	for _, id := range authorization.ExternalContracts {
		switch found := candidates[id]; len(found) {
		case 0:
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustUnresolved, Scope: authorization.Scope, Line: authorization.Line,
				Message: fmt.Sprintf("[%s].external_contracts authorizes %q, but the selected plan has no eligible analysis-contract package with that ID", authorization.Scope, id)})
		case 1:
			authorization.Packages[id] = found[0]
		default:
			origins := make([]string, len(found))
			for i, candidate := range found {
				origins[i] = candidate.ID + "@" + candidate.Version + " (" + candidate.Origin + ")"
			}
			sort.Strings(origins)
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisTrustAmbiguous, Scope: authorization.Scope, Line: authorization.Line,
				Message: fmt.Sprintf("[%s].external_contracts authorizes %q, which the selected plan provides ambiguously: %s", authorization.Scope, id, strings.Join(origins, ", "))})
		}
	}
	if len(problems) != 0 {
		return TrustAuthorization{Packages: map[string]TrustPackage{}}, problems
	}
	return authorization, nil
}
