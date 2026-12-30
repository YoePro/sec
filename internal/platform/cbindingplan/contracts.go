package cbindingplan

import (
	"os"

	"sec/internal/diagnostics"
	"sec/internal/platform/analysiscontracts"
	"sec/internal/platform/cbindings"
	"sec/internal/platform/target"
	"sec/internal/project"
)

// ContractPackage is the analysis-contract package at the root of the selected
// binding package, or nil when it has none. That root is the project's only
// when the plan selected the project's package; a package that comes with the
// compiler has its own.
// Rules: rules/platform/ffi.md — § 57.5.
func ContractPackage(handle *os.Root, plan *Plan) (*analysiscontracts.Package, []analysiscontracts.Diagnostic) {
	if handle == nil || plan == nil || plan.Resolution == nil {
		return nil, nil
	}
	if selected := plan.Resolution; selected.Origin != projectOrigin {
		handle = nil
		packages, _ := distributedPackages(compilerSourceRoot(), &cbindings.Selector{ID: selected.PackageID})
		for _, shipped := range packages {
			defer shipped.handle.Close()
			if shipped.candidate.Origin == selected.Origin && shipped.candidate.Package.ID == selected.PackageID && shipped.candidate.Package.Version == selected.PackageVersion {
				handle = shipped.handle
			}
		}
		if handle == nil {
			return nil, nil
		}
	}
	text, err := handle.ReadFile(analysiscontracts.DefaultFile)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, []analysiscontracts.Diagnostic{{Message: "cannot read the file: " + err.Error()}}
	}
	return analysiscontracts.Parse(string(text))
}

// FromProject reports whether the plan selected the binding package at the root
// of the project, which the project has to authorize as external. Any other
// selected package came with the compiler.
// Rules: rules/platform/ffi.md — §§ 57.3, 57.5.
func (plan *Plan) FromProject() bool {
	return plan.Resolution != nil && plan.Resolution.Origin == projectOrigin
}

// ResolveContractTrust resolves the external contracts that the project
// authorizes for one build profile, Target and Variant; an empty profile is
// the one the manifest selects. Only a package that the plan selected
// is eligible; no other directory is searched. A file that is not valid never
// counts as a package without records, but it matters only to a project that
// authorizes some package.
// Rules: rules/platform/ffi.md — §§ 57.5, 57.6; rules/projects/projects.md — § 54(1)-(5).
func ResolveContractTrust(root, manifest, buildProfile, targetName, variant string, platform target.Target) (project.TrustAuthorization, []project.ConfigurationDiagnostic) {
	authorization, problems := project.ResolveTrust(manifest, buildProfile, targetName, variant, nil)
	if len(problems) == 0 || root == "" {
		return authorization, problems
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return authorization, problems
	}
	defer handle.Close()
	plan, _ := ResolveSnapshotInRoot(handle, root, variant, platform, []byte(manifest))
	pkg, invalid := ContractPackage(handle, plan)
	if len(invalid) != 0 {
		var found []project.ConfigurationDiagnostic
		for _, problem := range invalid {
			found = append(found, project.ConfigurationDiagnostic{ID: diagnostics.ConfigurationAnalysisContractsInvalidMetadata, Scope: problems[0].Scope, Line: problems[0].Line,
				Message: analysiscontracts.DefaultFile + ": " + problem.Message})
		}
		return authorization, append(found, problems...)
	}
	if pkg == nil {
		return authorization, problems
	}
	return project.ResolveTrust(manifest, buildProfile, targetName, variant, []project.TrustPackage{{ID: pkg.ID, Version: pkg.Version.String(), Fingerprint: pkg.Fingerprint(), Origin: plan.Resolution.Origin}})
}
