package sema

import (
	"strings"
	"unicode/utf8"

	"sec/internal/diagnostics"
	"sec/internal/project"
)

// manifestHelp is the repair advice of the manifest diagnostics whose messages
// do not already name the expected form in full.
// Rules: rules/projects/projects.md — § 48(2).
var manifestHelp = map[string]string{
	diagnostics.ProjectInvalidManifest:            "Write the manifest as TOML with one [project] table holding name and uuid, and keep only the tables a Project manifest defines. sec init writes a complete one.",
	diagnostics.ProjectInvalidTargetConfiguration: "Declare each Target with a kind, a source directory inside the Project and a list of declared Variants, and each Variant with its os and arch.",
}

// ValidateProjectConfiguration transports every manifest problem outside
// [version] to CLI and LSP with its registered diagnostic ID.
// Rules: rules/projects/projects.md — §§ 5, 7, 17–22, 26, 48(1)–(3).
func ValidateProjectConfiguration(path, text string) []Error {
	var result []Error
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, issue := range project.ValidateManifestConfiguration(path, text) {
		line := min(max(issue.Line, 1), len(lines))
		body := strings.TrimSpace(lines[line-1])
		column := utf8.RuneCountInString(lines[line-1]) - utf8.RuneCountInString(strings.TrimLeft(lines[line-1], " \t")) + 1
		result = append(result, Error{ID: issue.ID, Severity: diagnostics.SeverityError, Message: issue.Message, Help: manifestHelp[issue.ID],
			File: path, Line: line, Column: column, EndLine: line, EndColumn: column + utf8.RuneCountInString(body)})
	}
	return result
}

// ValidateProjectVersion produces registered manifest occurrences from the
// shared Project version reader for compiler and LSP consumers.
// Rules: rules/projects/projects.md — §§8–11,48(1–3); diagnostics.md — §9.
func ValidateProjectVersion(path, text string) []Error {
	var result []Error
	for _, issue := range project.ValidateVersionSnapshot(text) {
		result = append(result, Error{ID: diagnostics.ProjectInvalidVersion, Severity: diagnostics.SeverityError,
			Message: issue.Message, Help: "Declare exactly one [version] table with major, minor, revision and build in 0..9223372036854775807 and a format using defined placeholders. Target overrides must resolve with the inherited Project version.",
			File: path, Line: issue.Line, Column: issue.Column, EndLine: issue.Line, EndColumn: issue.EndColumn})
	}
	return result
}
