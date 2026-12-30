package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	platformtarget "sec/internal/platform/target"
)

// CompilerSourceRootFor finds the directory that holds the compiler's `sec/`
// source tree: from the sources, then the working directory, then the running
// program.
// Rules: rules/projects/projects.md — § 16; rules/projects/modules.md — § 8.
func CompilerSourceRootFor(sources ...string) string {
	starts := []string{}
	for _, source := range sources {
		if source != "" {
			starts = append(starts, filepath.Dir(source))
		}
	}
	if directory, err := os.Getwd(); err == nil {
		starts = append(starts, directory)
	}
	if executable, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(executable))
	}
	return DiscoverCompilerSourceRoot(starts)
}

// RootOf returns the nearest directory at or above path that has a project
// manifest, and otherwise the directory of path itself.
// Rules: rules/projects/projects.md — § 4; rules/projects/modules.md — § 2.2.
func RootOf(path string) string {
	path = filepath.Clean(path)
	directory := path
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		directory = filepath.Dir(path)
	}
	for current := directory; ; {
		if info, err := os.Stat(filepath.Join(current, ".sec", "sec.toml")); err == nil && !info.IsDir() {
			return current
		}
		parent := filepath.Dir(current)
		if parent == current {
			return directory
		}
		current = parent
	}
}

// ImportSources resolves an import path to the source files of its module, for
// every command and the editor alike. A compiler-owned root is tried first and
// owned reports that it has the path; such a path never falls through to a
// project module of the same name. No target is applied here.
// Rules: rules/projects/projects.md — § 16; rules/projects/modules.md — §§ 8–9.
func ImportSources(path string, sources ...string) (files []string, owned bool) {
	resolver := NewSourceModuleResolver(CompilerSourceRootFor(sources...), "")
	if files, owned = resolver.CompilerImportSources(path); owned {
		return files, true
	}
	path = strings.Trim(strings.TrimSuffix(path, ".sec"), "/")
	if path == "" {
		return nil, false
	}
	roots := []string{}
	for _, source := range sources {
		if source != "" {
			roots = append(roots, RootOf(source), filepath.Dir(source))
		}
	}
	if directory, err := os.Getwd(); err == nil {
		roots = append(roots, RootOf(directory))
	}
	for index, root := range roots {
		if slices.Contains(roots[:index], root) {
			continue
		}
		if files, found := ProjectImportSources(root, path); found {
			return files, false
		}
	}
	return nil, false
}

// PlatformSourceMatches reports whether the platform package tree offers a
// source to target. Only the compiler's own `sec/platform/<os>[/<arch>]` is
// routed by identity, with names from the target registry. The directories of a
// project have no such meaning: its files select a target with `@target`.
// Rules: rules/platform/platform_model.md — §§ 3.3, 22; rules/projects/modules.md — § 8.
func (resolver *SourceModuleResolver) PlatformSourceMatches(file string, target platformtarget.Target) bool {
	identity, known := resolver.ModuleIdentity(file)
	if !known || identity.ImportRootIdentity != PlatformImportRoot || target.OS == "" {
		return true
	}
	parts := strings.Split(identity.CanonicalImportPath, "/")
	definitions := platformtarget.Definitions()
	if len(parts) < 2 || !slices.ContainsFunc(definitions, func(definition platformtarget.Definition) bool { return definition.OS == parts[1] }) {
		return true
	}
	if parts[1] != target.OS {
		return false
	}
	return len(parts) < 3 || target.Arch == "" || parts[2] == target.Arch ||
		!slices.ContainsFunc(definitions, func(definition platformtarget.Definition) bool { return definition.Arch == parts[2] })
}
