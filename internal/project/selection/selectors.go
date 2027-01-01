package selection

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/modules"
)

// Request is explicit project scope. Default scope, named Target graph and
// --run filtering remain with the plan/test producers, not this resolver.
// Rules: rules/tooling/cli.md §§12.3-12.5.
type Request struct {
	Modules   []string
	Files     []string
	TestsOnly bool
	// ProductionOnly excludes test sources for frontend production plans.
	// It is mutually exclusive with TestsOnly; with neither set, all sources qualify.
	ProductionOnly bool
}

// Scope preserves the complete applicable module source set independently of
// the selected files: an exact file never becomes a standalone semantic module.
// Rules: rules/tooling/cli.md §§12.2.3,12.3.4,12.4.
type Scope struct {
	Instance        modules.ModuleInstance
	ModuleSources   []string
	SelectedSources []string
}

// Select resolves exact/recursive module paths and exact project-relative files
// against the supplied registry, unions selections, and returns detached results
// in canonical identity order. A known module with no tests remains an empty
// selection; a missing selector is an error, never a request to broaden scope.
// Rules: rules/tooling/cli.md §§12.2-12.4; rules/tooling/testing.md §§28.3-28.7.
func (r *Registry) Select(request Request) ([]Scope, error) {
	if request.TestsOnly && request.ProductionOnly {
		return nil, fmt.Errorf("test-only and production-only source selection cannot be combined")
	}
	if len(request.Modules)+len(request.Files) == 0 {
		return nil, fmt.Errorf("explicit module or file selectors are required")
	}
	chosen := map[string]map[string]bool{}
	for _, selector := range request.Modules {
		path, recursive := strings.CutSuffix(selector, "/...")
		if err := canonicalPath(path); err != nil {
			return nil, fmt.Errorf("invalid module selector %q: %w", selector, err)
		}
		if strings.ContainsAny(path, "*?[]") || slices.Contains(strings.Split(path, "/"), "...") {
			return nil, fmt.Errorf("module selector %q permits only an exact path or a trailing /...", selector)
		}
		matched := false
		for name, module := range r.modules {
			if name != path && !(recursive && strings.HasPrefix(name, path+"/")) {
				continue
			}
			matched = true
			if chosen[name] == nil {
				chosen[name] = map[string]bool{}
			}
			for _, source := range module.Sources {
				test := strings.HasSuffix(source, "_test.sec")
				if (!request.TestsOnly || test) && (!request.ProductionOnly || !test) {
					chosen[name][source] = true
				}
			}
		}
		if !matched {
			return nil, fmt.Errorf("module selector %q names no module in the active project's selected plan", selector)
		}
	}
	for _, selector := range request.Files {
		if err := canonicalPath(selector); err != nil {
			return nil, fmt.Errorf("invalid file selector %q: %w", selector, err)
		}
		if request.TestsOnly && !strings.HasSuffix(selector, "_test.sec") {
			return nil, fmt.Errorf("test file selector %q must name an applicable *_test.sec file", selector)
		}
		if request.ProductionOnly && strings.HasSuffix(selector, "_test.sec") {
			return nil, fmt.Errorf("frontend file selector %q names a test source; use sec test --file for test compilation", selector)
		}
		real, err := r.projectFile(filepath.Join(r.root, filepath.FromSlash(selector)))
		if err != nil {
			return nil, err
		}
		name, known := r.files[real]
		if !known {
			return nil, fmt.Errorf("file selector %q is not an applicable source of the active project's selected plan", selector)
		}
		if chosen[name] == nil {
			chosen[name] = map[string]bool{}
		}
		for _, source := range r.modules[name].Sources {
			if r.physical[source] == real {
				if request.TestsOnly && !strings.HasSuffix(source, "_test.sec") {
					return nil, fmt.Errorf("file alias does not identify a test source")
				}
				if request.ProductionOnly && strings.HasSuffix(source, "_test.sec") {
					return nil, fmt.Errorf("file alias identifies a test source; use sec test --file for test compilation")
				}
				chosen[name][source] = true
			}
		}
	}
	var names []string
	for name := range chosen {
		names = append(names, name)
	}
	slices.Sort(names)
	result := make([]Scope, 0, len(names))
	for _, name := range names {
		module := r.modules[name]
		scope := Scope{Instance: module.Instance, ModuleSources: slices.Clone(module.Sources), SelectedSources: []string{}}
		for _, source := range module.Sources {
			real, err := r.projectFile(source)
			if err != nil {
				return nil, err
			}
			if real != r.physical[source] {
				return nil, fmt.Errorf("module source ownership changed since the registry was captured")
			}
			if chosen[name][source] {
				scope.SelectedSources = append(scope.SelectedSources, source)
			}
		}
		result = append(result, scope)
	}
	return result, nil
}
