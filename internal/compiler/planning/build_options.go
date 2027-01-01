package planning

import (
	"fmt"
	"sec/internal/diagnostics"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// UnsupportedBuildOptions compares the options with what the native track can
// do today: it adds no optimization goal, emits no debug payload and links
// without LTO. A placement without a payload selects nothing.
// Rules: rules/projects/projects.md — §§ 22(8)–(10); rules/compiler/linking.md — §§ 47–48;
// rules/compiler/debug_information.md.
func UnsupportedBuildOptions(options project.BuildOptions, target platformtarget.Target) []project.ConfigurationDiagnostic {
	var problems []project.ConfigurationDiagnostic
	reject := func(key project.BuildOptionKey, value, reason, alternative string) {
		scope := options.Source[key]
		problems = append(problems, project.ConfigurationDiagnostic{ID: diagnostics.ConfigurationBuildOptionUnsupported, Scope: scope,
			Message: fmt.Sprintf("[%s].%s = %s is not supported for %s: %s; use %s", scope, key, value, target.String(), reason, alternative)})
	}
	if options.Optimization != "none" {
		reject(project.OptionOptimization, fmt.Sprintf("%q", options.Optimization), "the compiler has no optimization pipeline yet", `"none"`)
	}
	if options.Debug != "none" {
		reject(project.OptionDebug, fmt.Sprintf("%q", options.Debug), "the compiler emits no debug information yet", `"none"`)
	}
	if options.LTO != "none" {
		reject(project.OptionLTO, fmt.Sprintf("%q", options.LTO), "link-time optimization is not available yet", `"none"`)
	}
	if options.Strip && !canStrip(target) {
		reject(project.OptionStrip, "true", "stripping is implemented for ELF targets only", "false")
	}
	return problems
}

// canStrip reports the targets whose link plan can leave symbols and debug
// sections out of the image. The dynamic symbol table and unwind data stay.
// Rules: rules/projects/projects.md — § 22(9); rules/compiler/linking.md — § 48.
func canStrip(target platformtarget.Target) bool {
	switch target.OS {
	case "linux", "freebsd", "netbsd":
		return true
	}
	return false
}
