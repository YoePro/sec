package analysiscontracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// DraftScope is what the author supplies for a generated contract file: the
// native library and the evidence. An empty LibraryVersions or Provenance
// stays empty in the file, which keeps the file a draft.
// Rules: rules/tooling/cli.md — § 11(2); rules/platform/ffi.md — § 57.5.
type DraftScope struct {
	PackageID, PackageVersion string
	Library, LibraryVersions  string
	Provenance                string
	OS, Arch, ABI             string
}

// Generate writes the contract file that attests to the declarations in
// subjects. Missing names the fields that the author still has to fill in; a
// file with such a field is not valid and gives no evidence. The compiler
// supplies identities and fingerprints only: never a proof, a source of
// evidence or trust.
// Rules: rules/tooling/cli.md — § 11(2); rules/platform/ffi.md — §§ 57.5-57.7.
func Generate(scope DraftScope, subjects []Subject) (text string, missing []string, problems []Diagnostic) {
	text = scope.file(subjects)
	complete := scope
	if complete.LibraryVersions == "" {
		missing, complete.LibraryVersions = append(missing, "library_versions"), "=0.0"
	}
	if complete.Provenance == "" {
		missing, complete.Provenance = append(missing, "provenance"), "missing"
	}
	// Everything but the missing fields must already be valid.
	if _, problems = Parse(complete.file(subjects)); len(problems) != 0 {
		return "", nil, problems
	}
	if len(subjects) == 0 {
		missing = nil
	}
	return text, missing, nil
}

// file renders schema 1 with one source-backed record per subject.
// Rules: rules/platform/ffi.md — § 57.5.
func (scope DraftScope) file(subjects []Subject) string {
	var out strings.Builder
	fmt.Fprintf(&out, "schema_version = %d\n\n[package]\nid = %s\nversion = %s\n", SchemaVersion, tomlString(scope.PackageID), tomlString(scope.PackageVersion))
	for _, subject := range subjects {
		id, fingerprint := subject.Identity(scope.PackageID)
		out.WriteString("\n")
		if subject.Name != "" {
			fmt.Fprintf(&out, "# %s\n", strings.Join(strings.Fields(subject.Name), " "))
		}
		out.WriteString("[[contracts]]\n")
		for _, field := range [][2]string{{"kind", string(subject.Kind)}, {"id", id}, {"library", scope.Library}, {"library_versions", scope.LibraryVersions},
			{"os", scope.OS}, {"arch", scope.Arch}, {"abi", scope.ABI}, {"contract_fingerprint", fingerprint}, {"provenance", scope.Provenance}} {
			fmt.Fprintf(&out, "%s = %s\n", field[0], tomlString(field[1]))
		}
	}
	return out.String()
}

// tomlString writes a TOML basic string. JSON's escapes are a subset of
// TOML's; only DEL is legal in JSON and not in TOML.
// Rules: rules/platform/ffi.md — § 57.5.
func tomlString(value string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	return strings.ReplaceAll(strings.TrimSuffix(out.String(), "\n"), "\x7f", `\u007f`)
}
