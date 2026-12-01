package sourceimports

import (
	"strings"

	"sec/internal/project"
)

// StandardLibrarySources preserves the library-only discovery API while using
// the shared project resolver's compiler root selection and source enumeration.
// Rules: rules/projects/projects.md — §16; rules/projects/modules.md — §§8–9;
// rules/tooling/testing.md — §25.
func StandardLibrarySources(root, path string) ([]string, bool) {
	if path == "platform" || strings.HasPrefix(path, "platform/") {
		return nil, false
	}
	paths, _ := project.NewSourceModuleResolver(root, "").CompilerImportSources(path)
	return paths, len(paths) != 0
}
