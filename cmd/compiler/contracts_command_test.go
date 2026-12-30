package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeContractsProject makes a project whose own C-binding package declares
// one function with a guarantee, and which already trusts vendor.c.
func writeContractsProject(t *testing.T, trust string) (root, source string) {
	t.Helper()
	root = t.TempDir()
	for file, text := range map[string]string{
		".sec/sec.toml":                 "[project]\nname = \"demo\"\nuuid = \"018f3f2e-7c1a-7b52-9d1e-3a5b6c7d8e9f\"\n\n[version]\nmajor = 0\nminor = 1\nrevision = 0\nbuild = 0\nformat = \"{major}.{minor}.{revision}\"\n\n[target.app]\nkind = \"command\"\nsource = \".\"\nvariants = [\"linux\"]\n\n[variant.linux]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nc_bindings = { id = \"vendor.c\" }\n" + trust,
		".sec/platform/c-bindings.toml": "schema_version = 1\n\n[bindings]\nid = \"vendor.c\"\nversion = \"1.0.0\"\nsource_root = \"bindings\"\n\n[modules]\ncommon = []\n\n[environments.linux-glibc]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nmodules = []\n",
		"main.sec":                      "module main\n\n@stackBound(bytes: 700, measurement: \"semantic\")\n@noReentry\nextern \"C\" fn Process(value: int32) int32\n\nextern \"C\" fn Unclaimed() void\n\nfn main() void {\n    Unclaimed()\n    discard Process(3)\n}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "main.sec")
}

// A generated file validates against the plan it came from, and stops doing so
// when the declaration changes. Neither command writes, and generation gives
// no trust.
// Rules: rules/tooling/cli.md — § 11(2)-(7); rules/platform/ffi.md — §§ 57.5-57.7; MD-045 T64.
func TestContractsGenerateAndValidate(t *testing.T) {
	root, source := writeContractsProject(t, "\n[analysis.trust]\nexternal_contracts = [\"vendor.c\"]\n")
	file := filepath.Join(root, "analysis-contracts.toml")
	draft, notes, code := runCLIForDiagnostics(t, "contracts", "generate", source, "--library", "libcrypto", "--target", "linux-amd64")
	if code != 0 || !strings.Contains(notes, "library_versions and provenance") || strings.Count(draft, "[[contracts]]") != 1 || !strings.Contains(draft, `id = "vendor.c"`) {
		t.Fatalf("exit %d, %s\n%s", code, notes, draft)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("generate wrote the file")
	}
	validate := func() (contractsReport, int) {
		t.Helper()
		stdout, stderr, code := runCLIForDiagnostics(t, "contracts", "validate", source, "--variant", "linux", "--target", "linux-amd64", "--json")
		var report contractsReport
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatalf("%v: %s%s", err, stdout, stderr)
		}
		return report, code
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(file, draft)
	if report, code := validate(); code != 2 || report.Status != "invalid" || report.Diagnostics[0].ID != "C1005" {
		t.Errorf("a draft: exit %d, %+v", code, report)
	}
	text, notes, code := runCLIForDiagnostics(t, "contracts", "generate", source, "--library=libcrypto", "--library-versions", ">=3.0, <4.0", "--provenance", "report 7", "--target", "linux-amd64")
	if code != 0 || notes != "" {
		t.Fatalf("exit %d, %s", code, notes)
	}
	write(file, text)
	report, code := validate()
	if code != 0 || report.Status != "valid" || report.Trust != "authorized" || len(report.Records) != 1 || report.Records[0].Status != "attests" || report.Records[0].Declaration != "main.Process" {
		t.Errorf("exit %d, %+v", code, report)
	}
	program, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	write(source, strings.Replace(string(program), "700", "701", 1))
	if report, code := validate(); code != 2 || report.Records[0].Status != "stale" {
		t.Errorf("a changed declaration: exit %d, %+v", code, report)
	}
}

// Rules: rules/tooling/cli.md — § 11(3), (6), (7); rules/projects/projects.md — § 54(2)-(4).
func TestContractsReportTrust(t *testing.T) {
	const empty = "schema_version = 1\n\n[package]\nid = \"vendor.c\"\nversion = \"1.0.0\"\n"
	for _, test := range []struct {
		name, trust, want, id string
		code                  int
	}{
		{"not authorized", "", "not authorized", "", 0},
		{"another package", "\n[analysis.trust]\nexternal_contracts = [\"vendor.other\"]\n", "not authorized", "C1008", 2},
		{"for the Target", "\n[target.app.trust]\nexternal_contracts = [\"vendor.c\"]\n", "authorized", "", 0},
	} {
		root, source := writeContractsProject(t, test.trust)
		draft := filepath.Join(root, "draft.toml")
		if err := os.WriteFile(draft, []byte(empty), 0o600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := runCLIForDiagnostics(t, "contracts", "validate", source, "--file", draft, "--target", "linux-amd64")
		if code != test.code || !strings.Contains(stdout, "trust: "+test.want+"\n") || !strings.Contains(stderr, test.id) {
			t.Errorf("%s: exit %d\n%s%s", test.name, code, stdout, stderr)
		}
	}
}

// Rules: rules/tooling/cli.md — §§ 4(4), 11(1), (4)-(7).
func TestContractsRejectsUsage(t *testing.T) {
	_, source := writeContractsProject(t, "")
	for _, test := range []struct {
		args []string
		want string
	}{
		{nil, "usage: sec contracts generate"},
		{[]string{"trust"}, "usage: sec contracts generate"},
		{[]string{"generate", source}, "--library names"},
		{[]string{"generate", source, "--libary", "x"}, `did you mean "--library"`},
		{[]string{"generate", source, "--library", "x", "--id", "a"}, "belong together"},
		{[]string{"generate", source, "--library", "x", "--library-versions", "latest", "--target", "linux-amd64"}, "library_versions"},
		{[]string{"validate", source, "--library", "x"}, "unknown option --library"},
		{[]string{"validate", source, "--variant", "none", "--target", "linux-amd64"}, `no Variant "none"`},
		{[]string{"validate", source, "--target", "linux-amd64"}, "the plan has no analysis-contracts.toml"},
	} {
		stdout, stderr, code := runCLIForDiagnostics(t, append([]string{"contracts"}, test.args...)...)
		if code != 1 || stdout != "" || !strings.Contains(stderr, test.want) {
			t.Errorf("%v: exit %d\n%s%s", test.args, code, stdout, stderr)
		}
	}
}
