package analysiscontracts

import (
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"sec/internal/platform/cbindings"
)

var (
	foreignID  = ContractID(Foreign, "vendor.crypto", "ProcessData")
	runtimeID  = ContractID(Runtime, "sec.runtime", "spawn")
	bound      = Claims{Machine: big.NewInt(2048), NoReentry: true}
	attested   = DeclarationFingerprint(foreignID, bound)
	foreignRow = fmt.Sprintf(`[[contracts]]
kind = "foreign"
id = %q
library = "libcrypto"
library_versions = ">=3.0, <4.0"
os = "linux"
arch = "amd64"
abi = "gnu"
contract_fingerprint = %q
provenance = "vendor report 7"
`, foreignID, attested)
	runtimeRow = fmt.Sprintf(`[[contracts]]
kind = "runtime"
id = %q
library = "sec.runtime"
library_versions = "=1.2.0"
os = "linux"
arch = "amd64"
abi = "gnu"
provenance = "frame verification"
no_reentry = true

[contracts.stack]
semantic = 0
machine = 256
`, runtimeID)
)

func file(id string, records ...string) string {
	return fmt.Sprintf("schema_version = 1\n\n[package]\nid = %q\nversion = \"1.2.0\"\n\n", id) + strings.Join(records, "\n")
}

func parsed(t *testing.T, text string) *Package {
	t.Helper()
	pkg, problems := Parse(text)
	if len(problems) != 0 {
		t.Fatalf("%v\n%s", problems, text)
	}
	return pkg
}

// Rules: rules/platform/ffi.md — §§ 57.5, 57.6; MD-045 T40, T50, T56, T58.
func TestParseRejectsInvalidMetadata(t *testing.T) {
	valid := file("vendor.crypto", foreignRow)
	parsed(t, valid)
	parsed(t, file("vendor.crypto"))
	for _, test := range []struct{ name, old, new, want string }{
		{"schema", "schema_version = 1", "schema_version = 2", "schema_version 2 is not supported"},
		{"no schema", "schema_version = 1", "", "schema_version is required"},
		{"schema type", "schema_version = 1", "schema_version = \"1\"", "value type"},
		{"package", `id = "vendor.crypto"`, `id = "../crypto"`, "is not a package identity"},
		{"package version", `version = "1.2.0"`, `version = "1.2"`, "package.version"},
		{"kind", `kind = "foreign"`, `kind = "native"`, "is not foreign, runtime or platform"},
		{"kind and id", `kind = "foreign"`, `kind = "platform"`, "is not a compiler-generated platform identity"},
		{"id", foreignID, "ProcessData", "is not a compiler-generated"},
		{"library", `"libcrypto"`, `"lib*"`, "does not name one library"},
		{"no versions", `">=3.0, <4.0"`, `""`, "empty version constraint"},
		{"wildcard", `">=3.0, <4.0"`, `"*"`, "needs one of"},
		{"empty range", `">=3.0, <4.0"`, `">=4.0, <3.0"`, "allows no version"},
		{"os", `os = "linux"`, `os = "darwin"`, "is not a registered target value"},
		{"abi", `abi = "gnu"`, `abi = ""`, "is not a registered target value"},
		{"fingerprint", attested, "sha256:1", "is not a compiler-generated fingerprint"},
		{"no fingerprint", "contract_fingerprint = \"" + attested + "\"\n", "", "needs contract_fingerprint"},
		{"no provenance", `"vendor report 7"`, `" "`, "provenance is required"},
		{"own trust", `"vendor report 7"`, `"Verified"`, "cannot assign its own trust"},
		{"trust field", "provenance", "trust = \"CompilerTrusted\"\nprovenance", `unknown field "contracts.trust"`},
		{"override reentry", "provenance", "no_reentry = false\nprovenance", "the declaration is the only authority"},
		{"override stack", `"vendor report 7"`, "\"vendor report 7\"\n[contracts.stack]\nmachine = 1", "the declaration is the only authority"},
	} {
		text := strings.Replace(valid, test.old, test.new, 1)
		pkg, problems := Parse(text)
		if pkg != nil || !strings.Contains(fmt.Sprint(problems), test.want) {
			t.Errorf("%s: %v, want %q", test.name, problems, test.want)
		}
	}
	for _, test := range []struct{ name, old, new, want string }{
		{"negative", "machine = 256", "machine = -1", "is negative"},
		{"too large", "machine = 256", "machine = 99999999999999999999", "value type"},
		{"fraction", "machine = 256", "machine = 2.5", "value type"},
		{"level", "machine = 256", "device = 256", `unknown field "contracts.stack.device"`},
		{"no claim", "no_reentry = true\n\n[contracts.stack]\nsemantic = 0\nmachine = 256", "no_reentry = false", "needs a stack bound or no_reentry = true"},
	} {
		_, problems := Parse(strings.Replace(file("sec.runtime", runtimeRow), test.old, test.new, 1))
		if !strings.Contains(fmt.Sprint(problems), test.want) {
			t.Errorf("%s: %v, want %q", test.name, problems, test.want)
		}
	}
	reordered := strings.Replace(foreignRow, ">=3.0, <4.0", "<4.0,>=3.0.0", 1)
	if _, problems := Parse(file("vendor.crypto", foreignRow, reordered)); !strings.Contains(fmt.Sprint(problems), "same identity and scope") {
		t.Errorf("duplicate accepted: %v", problems)
	}
	claims := parsed(t, file("sec.runtime", runtimeRow)).Records[0].Claims
	if claims.Semantic.Sign() != 0 || claims.Machine.Int64() != 256 || !claims.NoReentry {
		t.Errorf("claims = %+v", claims)
	}
}

// Rules: rules/platform/ffi.md — § 57.6; MD-045 T63.
func TestFingerprintFollowsMeaning(t *testing.T) {
	first := parsed(t, file("p", foreignRow, runtimeRow))
	second := parsed(t, "# comment\n"+strings.Replace(file("p", runtimeRow, foreignRow), ">=3.0, <4.0", "<4.0 , >=3.0.0", 1))
	if first.Fingerprint() != second.Fingerprint() {
		t.Error("record order or layout changed the fingerprint")
	}
	for _, change := range [][2]string{{"vendor report 7", "vendor report 8"}, {"<4.0", "<5.0"}, {"machine = 256", "machine = 257"}, {"no_reentry = true", ""}, {`version = "1.2.0"`, `version = "1.2.1"`}} {
		changed := parsed(t, strings.Replace(file("p", foreignRow, runtimeRow), change[0], change[1], 1))
		if changed.Fingerprint() == first.Fingerprint() {
			t.Errorf("%v kept the fingerprint", change)
		}
	}
}

func version(major, minor uint64) *cbindings.Version {
	return &cbindings.Version{Major: major, Minor: minor}
}

func foreignRequest() Request {
	return Request{Plan: "plan", OS: "linux", Arch: "amd64", ABI: "gnu",
		Subject: Subject{Kind: Foreign, Declaration: true, Declared: bound,
			Identity: func(string) (string, string) { return foreignID, attested }},
		Implementation: Implementation{Library: "libcrypto", Identity: "build-1", Linkage: Static, Version: version(3, 2)}}
}

// Rules: rules/platform/ffi.md — §§ 57.3, 57.4, 57.6; MD-045 T38, T39, T43-T49, T57.
func TestSelectionFailsClosed(t *testing.T) {
	pkg := parsed(t, file("vendor.crypto", foreignRow))
	sources := []Source{{Package: pkg, Authorized: true}}
	fact, refusal := Select(foreignRequest(), sources)
	if refusal != NoRefusal || fact.Origin != ExternalTrusted || !reflect.DeepEqual(fact.Claims, bound) || fact.PackageFingerprint != pkg.Fingerprint() || fact.Plan != "plan" || fact.DeclarationFingerprint != attested {
		t.Fatalf("%+v %q", fact, refusal)
	}
	constraint := func(text string) cbindings.Constraint {
		parsed, err := cbindings.ParseConstraint(text, false)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	dynamic := func(request *Request, versions string, fixed bool) {
		request.Implementation = Implementation{Library: "libcrypto", Identity: "family", Linkage: Dynamic, SymbolsFixed: fixed}
		if versions != "" {
			request.Implementation.LoadVersions = constraint(versions)
		}
	}
	for _, test := range []struct {
		name   string
		change func(*Request)
		want   Refusal
	}{
		{"no guarantee", func(r *Request) { r.Subject.Declared = Claims{} }, NothingClaimed},
		{"no plan", func(r *Request) { r.Plan = "" }, UnscopedRequest},
		{"another symbol", func(r *Request) {
			r.Subject.Identity = func(string) (string, string) { return ContractID(Foreign, "other"), attested }
		}, NoRecord},
		{"changed declaration", func(r *Request) {
			r.Subject.Identity = func(string) (string, string) { return foreignID, DeclarationFingerprint(foreignID, Claims{}) }
		}, OtherDeclaration},
		{"arch", func(r *Request) { r.Arch = "arm64" }, NoRecord},
		{"abi", func(r *Request) { r.ABI = "musl" }, NoRecord},
		{"library", func(r *Request) { r.Implementation.Library = "libother" }, UnknownImplementation},
		{"no identity", func(r *Request) { r.Implementation.Identity = "" }, UnknownImplementation},
		{"no version", func(r *Request) { r.Implementation.Version = nil }, UnknownImplementation},
		{"no linkage", func(r *Request) { r.Implementation.Linkage = "" }, UnknownImplementation},
		{"new version", func(r *Request) { r.Implementation.Version = version(4, 0) }, OutsideVersions},
		{"load range", func(r *Request) { dynamic(r, ">=3.1, <3.9", true) }, NoRefusal},
		{"same load range", func(r *Request) { dynamic(r, ">=3.0, <4.0", true) }, NoRefusal},
		{"wide load range", func(r *Request) { dynamic(r, ">=3.0, <=4.0", true) }, OutsideVersions},
		{"open load range", func(r *Request) { dynamic(r, ">=3.0", true) }, OutsideVersions},
		{"no load range", func(r *Request) { dynamic(r, "", true) }, ReplaceableAtLoad},
		{"interposition", func(r *Request) { dynamic(r, ">=3.1, <3.9", false) }, ReplaceableAtLoad},
		{"dependency", func(r *Request) { r.Dependencies = []Dependency{{Name: "backend"}} }, UnknownDependency},
		{"known dependency", func(r *Request) { r.Dependencies = []Dependency{{Name: "backend", Fingerprint: "llvm-21"}} }, NoRefusal},
	} {
		request := foreignRequest()
		test.change(&request)
		if _, refusal := Select(request, sources); refusal != test.want {
			t.Errorf("%s: %q, want %q", test.name, refusal, test.want)
		}
	}
	if _, refusal := Select(foreignRequest(), nil); refusal != NoRecord {
		t.Errorf("a claim without metadata: %q", refusal)
	}
	if _, refusal := Select(foreignRequest(), []Source{{Package: pkg}}); refusal != NotAuthorized {
		t.Errorf("unauthorized package: %q", refusal)
	}
	// Two records that both cover the build give no fact, in either order.
	wider := parsed(t, file("vendor.crypto", foreignRow, strings.Replace(foreignRow, "<4.0", "<5.0", 1)))
	if _, refusal := Select(foreignRequest(), []Source{{Package: wider, Authorized: true}}); refusal != AmbiguousRecords {
		t.Errorf("overlapping records: %q", refusal)
	}
	split := parsed(t, file("vendor.crypto", strings.Replace(foreignRow, "<4.0", "<3.1", 1), strings.Replace(foreignRow, ">=3.0", ">=3.1", 1)))
	if _, refusal := Select(foreignRequest(), []Source{{Package: split, Authorized: true}}); refusal != NoRefusal {
		t.Errorf("separate version ranges: %q", refusal)
	}
}

// Rules: rules/platform/ffi.md — §§ 57.2, 57.3; MD-045 T41, T50, T58.
func TestOperationWithoutDeclaration(t *testing.T) {
	pkg := parsed(t, file("sec.runtime", runtimeRow))
	request := Request{Plan: "plan", OS: "linux", Arch: "amd64", ABI: "gnu",
		Subject:        Subject{Kind: Runtime, Owner: "sec.runtime", Identity: func(string) (string, string) { return runtimeID, "" }},
		Implementation: Implementation{Library: "sec.runtime", Identity: "runtime-build", Linkage: Static, Version: version(1, 2)}}
	fact, refusal := Select(request, []Source{{Package: pkg, Compiler: true}})
	if refusal != NoRefusal || fact.Origin != CompilerTrusted || fact.Claims.Machine.Int64() != 256 || fact.Claims.Semantic.Sign() != 0 {
		t.Fatalf("%+v %q", fact, refusal)
	}
	if fact, _ := Select(request, []Source{{Package: pkg, Authorized: true}}); fact.Origin != ExternalTrusted {
		t.Errorf("a project package became %q", fact.Origin)
	}
	declared := request
	declared.Subject.Declaration, declared.Subject.Declared = true, bound
	if _, refusal := Select(declared, []Source{{Package: pkg, Compiler: true}}); refusal != DeclarationIsAuthority {
		t.Errorf("record competes with the declaration: %q", refusal)
	}
	other := request
	other.Subject.Owner = "sec.other"
	if _, refusal := Select(other, []Source{{Package: pkg, Compiler: true}}); refusal != NotOwner {
		t.Errorf("operation of another owner: %q", refusal)
	}
}
