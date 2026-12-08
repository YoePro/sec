package workspace

import "strings"

// visibilityPrefix preserves the declared source access category.
// Rules: rules/foundations/names_scopes_visibility.md — §12.
func visibilityPrefix(name string) string {
	return name[:len(name)-len(strings.TrimLeft(name, "_"))]
}

// targetVisibility keeps the strongest qualified target visibility on an
// extension header; a display keyword must not make a private target public.
// Rules: rules/declarations/impl.md — §§4–5;
// rules/foundations/names_scopes_visibility.md — §12.
func targetVisibility(target string) string {
	strongest := ""
	for _, component := range strings.Split(target, ".") {
		if prefix := visibilityPrefix(component); len(prefix) > len(strongest) {
			strongest = prefix
		}
	}
	return strongest
}
