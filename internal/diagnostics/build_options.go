package diagnostics

// Compiler-option and artifact-path configuration errors (MD-164).
//
// Rules:
//   - rules/projects/projects.md — §§ 22(6)–(12), 23(5), 26(7)–(10), 48(1)–(2)
//   - rules/tooling/diagnostics.md — §§ 5(3), 5(14)-5(15), 9(6A)
const (
	// ConfigurationBuildOptionUnknown rejects a key of [build] or
	// [profile.<name>] that is no compiler option.
	ConfigurationBuildOptionUnknown = "C1010"
	// ConfigurationBuildOptionInvalidValue rejects a value of the wrong TOML
	// type or outside the option's values.
	ConfigurationBuildOptionInvalidValue = "C1011"
	// ConfigurationBuildOptionReplaced rejects backend, warnings,
	// bounds_checks and overflow_checks as compiler options.
	ConfigurationBuildOptionReplaced = "C1012"
	// ConfigurationBuildOptionUnsupported rejects an option value the
	// selected target or toolchain cannot provide.
	ConfigurationBuildOptionUnsupported = "C1013"
	// ConfigurationOutputPathInvalid rejects an output path that is not
	// inside the Project.
	ConfigurationOutputPathInvalid = "C1014"
	// ConfigurationOutputPathCollision rejects two artifacts at one path.
	ConfigurationOutputPathCollision = "C1015"
)

var buildOptionDefinitions = []Definition{
	{ID: ConfigurationBuildOptionUnknown, Name: "configuration.build-option.unknown-key", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationBuildOptionInvalidValue, Name: "configuration.build-option.invalid-value", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationBuildOptionReplaced, Name: "configuration.build-option.replaced-key", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationBuildOptionUnsupported, Name: "configuration.build-option.unsupported", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationOutputPathInvalid, Name: "configuration.output-path.invalid", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
	{ID: ConfigurationOutputPathCollision, Name: "configuration.output-path.collision", Family: "configuration", DefaultSeverity: SeverityError, Mandatory: true},
}
