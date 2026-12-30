package analysiscontracts

import (
	"strings"
	"testing"
)

// declared is a foreign declaration whose identity follows its package.
func declared(name string, claims Claims) Subject {
	return Subject{Kind: Foreign, Name: name, Declaration: true, Declared: claims, Identity: func(packageID string) (string, string) {
		id := ContractID(Foreign, packageID, name)
		return id, DeclarationFingerprint(id, claims)
	}}
}

// The generated file is valid once the author has filled in the evidence, and
// never before.
// Rules: rules/tooling/cli.md — § 11(2), (5); rules/platform/ffi.md — § 57.7; MD-045 T64.
func TestGenerateMakesDraftWithoutEvidence(t *testing.T) {
	subjects := []Subject{declared("ProcessData", bound)}
	scope := DraftScope{PackageID: "vendor.crypto", PackageVersion: "1.2.0", Library: "libcrypto", OS: "linux", Arch: "amd64", ABI: "gnu"}
	draft, missing, problems := Generate(scope, subjects)
	if len(problems) != 0 || strings.Join(missing, ",") != "library_versions,provenance" {
		t.Fatal(missing, problems)
	}
	if pkg, _ := Parse(draft); pkg != nil {
		t.Error("a draft is a valid package")
	}
	if strings.Contains(draft, "stack") || strings.Contains(draft, "no_reentry") || strings.Contains(draft, "Trusted") {
		t.Errorf("the draft states a claim or trust:\n%s", draft)
	}
	scope.LibraryVersions, scope.Provenance = ">=3.0, <4.0", "report \"7\"\\\x7f\u00e5\n"
	text, missing, problems := Generate(scope, subjects)
	if len(problems) != 0 || len(missing) != 0 {
		t.Fatal(missing, problems)
	}
	record := parsed(t, text).Records[0]
	if record.ID != foreignID || record.ContractFingerprint != attested || record.Provenance != scope.Provenance {
		t.Errorf("%+v", record)
	}
	for name, change := range map[string]func(*DraftScope){
		"versions":  func(s *DraftScope) { s.LibraryVersions = "latest" },
		"library":   func(s *DraftScope) { s.Library = "lib*" },
		"own trust": func(s *DraftScope) { s.Provenance = "Verified" },
		"package":   func(s *DraftScope) { s.PackageVersion = "1" },
	} {
		broken := scope
		change(&broken)
		if text, _, problems := Generate(broken, subjects); text != "" || len(problems) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Rules: rules/tooling/cli.md — § 11(3), (6); rules/platform/ffi.md — § 57.6; MD-045 T43, T56-T58.
func TestValidateComparesRecordsWithProgram(t *testing.T) {
	other := strings.Replace(foreignRow, ">=3.0, <4.0", ">=4.0", 1)
	for _, test := range []struct {
		name     string
		subjects []Subject
		records  []string
		want     []RecordStatus
		problem  string
	}{
		{"attests", []Subject{declared("ProcessData", bound)}, []string{foreignRow, other}, []RecordStatus{Attests, Attests}, ""},
		{"changed guarantee", []Subject{declared("ProcessData", Claims{NoReentry: true})}, []string{foreignRow}, []RecordStatus{Stale}, "ProcessData"},
		{"other function", []Subject{declared("Hash", bound)}, []string{foreignRow}, []RecordStatus{NotInProgram}, ""},
		{"other platform", nil, []string{strings.Replace(foreignRow, `"amd64"`, `"arm64"`, 1)}, []RecordStatus{OtherTarget}, ""},
		{"runtime", nil, []string{runtimeRow}, []RecordStatus{UndefinedOperation}, "defines no runtime operation"},
		{"overlap", []Subject{declared("ProcessData", bound)}, []string{foreignRow, strings.Replace(foreignRow, "<4.0", "<5.0", 1)}, []RecordStatus{Attests, Ambiguous}, "as contracts[0]"},
	} {
		results, problems := Validate(parsed(t, file("vendor.crypto", test.records...)), "linux", "amd64", "gnu", func(string) []Subject { return test.subjects })
		for index, want := range test.want {
			if results[index].Status != want {
				t.Errorf("%s: record %d is %q, want %q", test.name, index, results[index].Status, want)
			}
		}
		if (test.problem == "") != (len(problems) == 0) || test.problem != "" && !strings.Contains(problems[0].Message, test.problem) {
			t.Errorf("%s: problems = %v", test.name, problems)
		}
	}
}
