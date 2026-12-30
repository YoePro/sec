// Package selection resolves explicit CLI scope against compiler-owned,
// plan-selected module identities. It never discovers modules by scanning paths.
package selection

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/modules"
	"sec/internal/project"
)

// Module is one canonical module and its complete applicable source set from
// the selected compiler plan. External modules may be present but are not
// eligible for project test selection.
// Rules: rules/tooling/cli.md §§12.2-12.5; rules/projects/modules.md §§2,7.
type Module struct {
	Instance modules.ModuleInstance
	Sources  []string
}

// Registry is a detached, plan-bound selection view. A command/workspace owns
// production of its module facts, including target applicability and overlays;
// this disk-backed view neither reconstructs an import graph nor selects a plan.
// Rules: rules/tooling/cli.md §§12.2.2,12.3,12.5,12.7.
type Registry struct {
	root, plan string
	owner      string
	modules    map[string]Module
	files      map[string]string // resolved file -> canonical module path
	physical   map[string]string // retained source spelling -> resolved file
}

// New validates and snapshots a compiler module registry for one project and
// one plan. Missing facts, mixed plans, duplicate identities and conflicting
// source ownership fail closed; dependencies never acquire project ownership.
// Rules: rules/tooling/cli.md §§12.2-12.5; rules/projects/projects.md §§4,13-15.
func New(root, plan string, entries []Module) (*Registry, error) {
	if plan == "" {
		return nil, fmt.Errorf("project selectors require a resolved compilation plan identity")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	scope, err := project.DiscoverSourceScope(root)
	if err != nil {
		return nil, err
	}
	if scope.Manifest == "" || scope.Root != root {
		return nil, fmt.Errorf("selector root must be the governing project root")
	}
	manifest, err := project.LoadManifest(scope.Manifest)
	if err != nil {
		return nil, err
	}
	owner := "project:" + manifest.Identity().UUID.String()
	registry := &Registry{root: root, plan: plan, owner: owner, modules: map[string]Module{}, files: map[string]string{}, physical: map[string]string{}}
	for _, entry := range entries {
		if entry.Instance.CompilationPlanID != plan {
			return nil, fmt.Errorf("module %s belongs to a different compilation plan", entry.Instance.Identity)
		}
		identity := entry.Instance.Identity
		if identity.ImportRootIdentity == "" {
			return nil, fmt.Errorf("module has no resolved import-root identity")
		}
		if identity.ImportRootIdentity != owner {
			continue
		}
		if err := modules.ValidateModulePath(identity.CanonicalImportPath); err != nil {
			return nil, err
		}
		if _, duplicate := registry.modules[identity.CanonicalImportPath]; duplicate {
			return nil, fmt.Errorf("duplicate canonical module %q", identity.CanonicalImportPath)
		}
		copy := Module{Instance: entry.Instance, Sources: []string{}}
		for _, source := range entry.Sources {
			if !filepath.IsAbs(source) {
				if err := canonicalPath(source); err != nil {
					return nil, err
				}
				source = filepath.Join(root, filepath.FromSlash(source))
			}
			source = filepath.Clean(source)
			real, err := registry.projectFile(source)
			if err != nil {
				return nil, err
			}
			if _, duplicate := registry.files[real]; duplicate {
				return nil, fmt.Errorf("source occurs more than once in the canonical module registry")
			}
			registry.files[real] = identity.CanonicalImportPath
			registry.physical[source] = real
			copy.Sources = append(copy.Sources, source)
		}
		slices.Sort(copy.Sources)
		registry.modules[identity.CanonicalImportPath] = copy
	}
	return registry, nil
}

// projectFile validates lexical and resolved project ownership, including
// symlinks and nested manifests, before registry membership is considered.
// Rules: rules/tooling/cli.md §§12.2.3,12.3.5; rules/projects/projects.md §§4,13-15.
func (r *Registry) projectFile(source string) (string, error) {
	scope := project.SourceScope{Root: r.root, Manifest: filepath.Join(r.root, ".sec", "sec.toml")}
	if !scope.Contains(source) {
		return "", fmt.Errorf("selected file is outside the project or is not Sec source")
	}
	real, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", fmt.Errorf("resolve selected file: %w", err)
	}
	if !scope.Contains(real) {
		return "", fmt.Errorf("selected file resolves outside the active project")
	}
	if _, err := project.SourceLocation(r.root, real); err != nil {
		return "", err
	}
	governing, err := project.DiscoverSourceScope(filepath.Dir(real))
	if err != nil {
		return "", err
	}
	if governing.Root != r.root || governing.Manifest == "" {
		return "", fmt.Errorf("selected file belongs to another project")
	}
	manifest, err := project.LoadManifest(governing.Manifest)
	if err != nil {
		return "", err
	}
	if "project:"+manifest.Identity().UUID.String() != r.owner {
		return "", fmt.Errorf("project identity changed since the module registry was captured")
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("selected source is not a regular file")
	}
	return real, nil
}

// canonicalPath rejects host/rooted paths, traversal and platform aliases
// before filesystem normalization could hide their noncanonical form.
// Rules: rules/tooling/cli.md §§12.2.2-12.2.3; rules/projects/modules.md §7.
func canonicalPath(value string) error {
	if err := modules.ValidateImportPath(value); err != nil {
		return err
	}
	if strings.Contains(value, ":") {
		return fmt.Errorf("selector must be a canonical relative path, not a host path or stream alias")
	}
	return nil
}
