package project

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/modules"
)

// DiscoverCompilerSourceRoot locates the compiler source installation using
// ordered source, working-directory and executable hints supplied by the caller.
// Both frontends recognize the same library/platform roots, including a source
// installation containing only one of them. This is installation discovery,
// not a project-local import fallback or a configurable manifest namespace.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §8.
func DiscoverCompilerSourceRoot(starts []string) string {
	for _, start := range starts {
		current, err := filepath.Abs(start)
		if err != nil {
			continue
		}
		for {
			for _, name := range []string{"stdlib", "platform"} {
				if info, err := os.Stat(filepath.Join(current, "sec", name)); err == nil && info.IsDir() {
					return current
				}
			}
			parent := filepath.Dir(current)
			if parent == current {
				break
			}
			current = parent
		}
	}
	return "."
}

// CompilerImportSources selects a compiler-owned root before project fallback.
// The boolean means the root owns the path, including an unresolved reserved
// path; callers must not retry an owned path in the project. Installation
// discovery supplies compilerRoot to NewSourceModuleResolver; source selection
// by Target remains with the compilation plan, independently of root identity.
// Rules: rules/projects/projects.md — §16(1–6);
// rules/projects/modules.md — §§8–9,19.
func (resolver *SourceModuleResolver) CompilerImportSources(path string) ([]string, bool) {
	if modules.ValidateImportPath(path) != nil {
		return nil, true
	}
	reserved := path == PlatformImportRoot || strings.HasPrefix(path, PlatformImportRoot+"/")
	if resolver.compilerRoot == "" {
		return nil, reserved || strings.HasPrefix(path, "std/")
	}
	if reserved {
		return compilerModuleSources(filepath.Join(resolver.compilerRoot, filepath.FromSlash(path))), true
	}
	logical := strings.TrimPrefix(path, "std/")
	paths := compilerModuleSources(filepath.Join(resolver.compilerRoot, "stdlib", filepath.FromSlash(logical)))
	return paths, len(paths) != 0 || strings.HasPrefix(path, "std/")
}

// compilerModuleSources enumerates production source siblings in stable order;
// a missing module is not represented by a fabricated filename. The single-file
// library representation retains precedence over a same-named directory.
// Rules: rules/projects/modules.md — §§3,8–9;
// rules/tooling/testing.md — §25 (test-only dependency direction).
func compilerModuleSources(base string) []string {
	if info, err := os.Stat(base + ".sec"); err == nil && info.Mode().IsRegular() {
		return []string{base + ".sec"}
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sec") && !strings.HasSuffix(entry.Name(), "_test.sec") {
			paths = append(paths, filepath.Join(base, entry.Name()))
		}
	}
	return paths
}

// ProjectImportSources resolves a project import path under one project
// root. A file module `<path>.sec` keeps precedence; otherwise the import
// names a module directory and resolves to all of its production sources in
// stable order. A directory module is never narrowed to the one file that
// happens to share its name (`lexer/lexer.sec`): every sibling belongs to
// the module. Test-only `_test.sec` files are excluded. The bool reports
// whether the root holds the module.
// Rules: rules/projects/modules.md — §§3,8–9;
// rules/tooling/testing.md — §25 (test-only dependency direction).
func ProjectImportSources(root string, importPath string) ([]string, bool) {
	base := filepath.Clean(filepath.Join(root, filepath.FromSlash(importPath)))
	paths := compilerModuleSources(base)
	sort.Strings(paths)
	return paths, len(paths) != 0
}
