package linking

import "fmt"

// LinkVersionConstraint is an opaque constraint in a target/provider-owned
// version scheme. The owner defines its grammar and satisfaction rules; linking
// must not parse all schemes as semver, normalize bytes or infer a host version.
// Zero means no supplied constraint, not proof of an unversioned provider.
// Rules: rules/compiler/linking.md — §§30,33.
type LinkVersionConstraint struct {
	Scheme     string
	Expression string
}

// ImportVersionRequirements keeps provider and foreign-symbol requirements
// separate and bound to the exact selected LinkEnvironment. These are retained
// obligations, not evidence that an external provider satisfies them. Package,
// build or platform metadata supplies them; no Sec source syntax is introduced.
// Rules: rules/compiler/linking.md — §§30,33,51.
type ImportVersionRequirements struct {
	Environment string
	Provider    LinkVersionConstraint
	Symbol      LinkVersionConstraint
}

// validateImportVersions rejects half-constraints and cross-environment facts
// without inventing target version grammars or asserting provider capability.
// The all-zero value preserves the existing unspecified-version route.
// Rules: rules/compiler/linking.md — §§4,30,33.
func validateImportVersions(environment string, versions ImportVersionRequirements) error {
	if versions == (ImportVersionRequirements{}) {
		return nil
	}
	if versions.Environment != environment {
		return fmt.Errorf("import version environment %q does not match selected environment %q", versions.Environment, environment)
	}
	if versions.Provider == (LinkVersionConstraint{}) && versions.Symbol == (LinkVersionConstraint{}) {
		return fmt.Errorf("import version metadata supplies an environment without a version constraint")
	}
	for _, constraint := range []LinkVersionConstraint{versions.Provider, versions.Symbol} {
		if (constraint.Scheme == "") != (constraint.Expression == "") {
			return fmt.Errorf("import version constraint requires both a scheme and an expression")
		}
	}
	return nil
}

// importVersionDescription retains the distinct exact constraints in denied
// import diagnostics. Unknown target grammars stay opaque, including their
// original bytes; this description supplies no version-satisfaction proof.
// Rules: rules/compiler/linking.md — §§33,63-64.
func importVersionDescription(versions ImportVersionRequirements) string {
	if versions == (ImportVersionRequirements{}) {
		return ""
	}
	return fmt.Sprintf("; version requirements in %q: provider[%q]=%q, symbol[%q]=%q", versions.Environment, versions.Provider.Scheme, versions.Provider.Expression, versions.Symbol.Scheme, versions.Symbol.Expression)
}
