// Package analysiscontracts reads and selects external stack and reentry
// contracts: the `analysis-contracts.toml` metadata of MD-045.
//
// It decides which record covers one implementation in one plan. It never
// proves a claim, and it knows no source syntax: Sema hands it the canonical
// identity and the declared guarantee of a declaration.
//
// Rules: rules/platform/ffi.md — § 57; rules/projects/projects.md — § 54.
package analysiscontracts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"sec/internal/platform/cbindings"
	"sec/internal/platform/target"
)

// DefaultFile is the metadata location at the root of a contract package.
const DefaultFile = "analysis-contracts.toml"

// SchemaVersion is the only supported schema.
const SchemaVersion = 1

// Kind selects the owner and the identity namespace of a record.
type Kind string

const (
	Foreign  Kind = "foreign"
	Runtime  Kind = "runtime"
	Platform Kind = "platform"
)

// Claims are the guarantees of one callable or operation. A nil bound is
// absent; zero is a finite bound.
// Rules: rules/platform/ffi.md — § 57.5; rules/foundations/attributes.md — §§ 96(4), 97(2).
type Claims struct {
	Semantic, Machine *big.Int
	NoReentry         bool
}

// Empty reports whether nothing is claimed.
// Rules: rules/platform/ffi.md — § 57.5.
func (claims Claims) Empty() bool {
	return claims.Semantic == nil && claims.Machine == nil && !claims.NoReentry
}

// text is the canonical spelling of the claims, used by fingerprints.
// Rules: rules/platform/ffi.md — § 57.6.
func (claims Claims) text() []string {
	bound := func(value *big.Int) string {
		if value == nil {
			return "absent"
		}
		return value.String()
	}
	return []string{bound(claims.Semantic), bound(claims.Machine), fmt.Sprint(claims.NoReentry)}
}

// Record is one validated `[[contracts]]` entry. A source-backed record has a
// ContractFingerprint and no claims; a source-less one has claims only.
// Rules: rules/platform/ffi.md — § 57.5.
type Record struct {
	Kind                Kind
	ID                  string
	Library             string
	LibraryVersions     cbindings.Constraint
	OS, Arch, ABI       string
	ContractFingerprint string
	Provenance          string
	Claims              Claims
}

// SourceBacked reports which authority the record leaves its claims to.
// Rules: rules/platform/ffi.md — § 57.5.
func (record Record) SourceBacked() bool { return record.ContractFingerprint != "" }

// Package is one validated contract package.
// Rules: rules/platform/ffi.md — § 57.5.
type Package struct {
	ID      string
	Version cbindings.Version
	Records []Record
}

// Diagnostic is one configuration problem in a contract file.
type Diagnostic struct{ Message string }

type rawPackage struct {
	SchemaVersion *int64 `toml:"schema_version"`
	Package       struct {
		ID      string `toml:"id"`
		Version string `toml:"version"`
	} `toml:"package"`
	Contracts []rawRecord `toml:"contracts"`
}

type rawRecord struct {
	Kind                string    `toml:"kind"`
	ID                  string    `toml:"id"`
	Library             string    `toml:"library"`
	LibraryVersions     string    `toml:"library_versions"`
	OS                  string    `toml:"os"`
	Arch                string    `toml:"arch"`
	ABI                 string    `toml:"abi"`
	ContractFingerprint *string   `toml:"contract_fingerprint"`
	Provenance          string    `toml:"provenance"`
	NoReentry           *bool     `toml:"no_reentry"`
	Stack               *rawStack `toml:"stack"`
}

type rawStack struct {
	Semantic *int64 `toml:"semantic"`
	Machine  *int64 `toml:"machine"`
}

var (
	identityPattern    = regexp.MustCompile(`^(foreign|runtime|platform):sha256:[0-9a-f]{64}$`)
	fingerprintPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	packageIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
)

// Parse decodes and validates one contract file. Any problem yields no
// package, so invalid input is never treated as an empty one.
// Rules: rules/platform/ffi.md — §§ 57.5, 57.6.
func Parse(text string) (*Package, []Diagnostic) {
	var raw rawPackage
	metadata, err := toml.Decode(text, &raw)
	if err != nil {
		return nil, []Diagnostic{{Message: fmt.Sprintf("invalid TOML or value type: %v", err)}}
	}
	var problems []Diagnostic
	report := func(format string, args ...any) {
		problems = append(problems, Diagnostic{Message: fmt.Sprintf(format, args...)})
	}
	unknown := map[string]bool{}
	for _, key := range metadata.Undecoded() {
		unknown[key.String()] = true
	}
	for _, key := range sortedNames(unknown) {
		report("unknown field %q in schema 1", key)
	}
	if raw.SchemaVersion == nil {
		report("schema_version is required")
	} else if *raw.SchemaVersion != SchemaVersion {
		report("schema_version %d is not supported; this compiler reads schema %d", *raw.SchemaVersion, SchemaVersion)
	}
	result := &Package{ID: raw.Package.ID}
	if !packageIDPattern.MatchString(result.ID) {
		report("package.id %q is not a package identity", result.ID)
	}
	if result.Version, err = cbindings.ParsePackageVersion(raw.Package.Version); err != nil {
		report("package.version: %v", err)
	}
	seen := map[string]int{}
	for index, entry := range raw.Contracts {
		record, reasons := entry.validate()
		for _, reason := range reasons {
			report("contracts[%d]: %s", index, reason)
		}
		if len(reasons) != 0 {
			continue
		}
		selector := strings.Join(record.selector(), "\n")
		if first, duplicate := seen[selector]; duplicate {
			report("contracts[%d] has the same identity and scope as contracts[%d]", index, first)
			continue
		}
		seen[selector] = index
		result.Records = append(result.Records, record)
	}
	if len(problems) != 0 {
		return nil, problems
	}
	return result, nil
}

// validate checks one record on its own and returns every problem in it.
// Rules: rules/platform/ffi.md — § 57.5.
func (raw rawRecord) validate() (Record, []string) {
	var reasons []string
	fail := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	record := Record{Kind: Kind(raw.Kind), ID: raw.ID, Library: raw.Library, OS: raw.OS, Arch: raw.Arch, ABI: raw.ABI, Provenance: raw.Provenance}
	switch record.Kind {
	case Foreign, Runtime, Platform:
		if !identityPattern.MatchString(raw.ID) || !strings.HasPrefix(raw.ID, raw.Kind+":") {
			fail("id %q is not a compiler-generated %s identity", raw.ID, raw.Kind)
		}
	default:
		fail("kind %q is not foreign, runtime or platform", raw.Kind)
	}
	if raw.Library == "" || strings.ContainsAny(raw.Library, "*? \t\n") {
		fail("library %q does not name one library or component", raw.Library)
	}
	var err error
	if record.LibraryVersions, err = cbindings.ParseConstraint(raw.LibraryVersions, false); err != nil {
		fail("library_versions: %v", err)
	} else if _, possible := versionRange(record.LibraryVersions); !possible {
		fail("library_versions %q allows no version", raw.LibraryVersions)
	}
	for _, selector := range []struct {
		name, value string
		field       func(target.Definition) string
	}{
		{"os", raw.OS, func(d target.Definition) string { return d.OS }},
		{"arch", raw.Arch, func(d target.Definition) string { return d.Arch }},
		{"abi", raw.ABI, func(d target.Definition) string { return d.ABI }},
	} {
		if !registered(selector.value, selector.field) {
			fail("%s %q is not a registered target value", selector.name, selector.value)
		}
	}
	switch strings.ToLower(strings.TrimSpace(raw.Provenance)) {
	case "":
		fail("provenance is required")
	case strings.ToLower(string(Verified)), strings.ToLower(string(CompilerTrusted)), strings.ToLower(string(ExternalTrusted)):
		fail("provenance %q is a trust class; a package cannot assign its own trust", raw.Provenance)
	}
	if raw.Stack != nil {
		for _, level := range []struct {
			name  string
			bytes *int64
			to    **big.Int
		}{{"semantic", raw.Stack.Semantic, &record.Claims.Semantic}, {"machine", raw.Stack.Machine, &record.Claims.Machine}} {
			if level.bytes == nil {
				continue
			}
			if *level.bytes < 0 {
				fail("stack.%s = %d is negative", level.name, *level.bytes)
				continue
			}
			*level.to = big.NewInt(*level.bytes)
		}
	}
	record.Claims.NoReentry = raw.NoReentry != nil && *raw.NoReentry
	if raw.ContractFingerprint != nil {
		record.ContractFingerprint = *raw.ContractFingerprint
		if !fingerprintPattern.MatchString(record.ContractFingerprint) {
			fail("contract_fingerprint %q is not a compiler-generated fingerprint", record.ContractFingerprint)
		}
		if raw.Stack != nil || raw.NoReentry != nil {
			fail("a record with contract_fingerprint cannot state no_reentry or stack; the declaration is the only authority for them")
		}
	} else if record.Kind == Foreign {
		fail("a foreign record needs contract_fingerprint")
		if raw.Stack != nil || raw.NoReentry != nil {
			fail("a foreign record cannot state no_reentry or stack; the declaration is the only authority for them")
		}
	} else if len(reasons) == 0 && record.Claims.Empty() {
		fail("a record without a declaration needs a stack bound or no_reentry = true")
	}
	return record, reasons
}

// registered reports whether a registered target has value in field.
// Rules: rules/platform/ffi.md — § 57.5.
func registered(value string, field func(target.Definition) string) bool {
	if value == "" {
		return false
	}
	for _, definition := range target.Definitions() {
		if field(definition) == value {
			return true
		}
	}
	return false
}

// selector is the identity and scope of a record, without its claims: two
// records that agree here compete for the same implementations.
// Rules: rules/platform/ffi.md — § 57.6.
func (record Record) selector() []string {
	versions := make([]string, len(record.LibraryVersions))
	for index, term := range record.LibraryVersions {
		versions[index] = term.Op + term.Version.String()
	}
	sort.Strings(versions)
	return []string{string(record.Kind), record.ID, record.Library, strings.Join(versions, ","), record.OS, record.Arch, record.ABI}
}

// Fingerprint covers every field that affects the meaning, scope or origin of
// a claim. Record order, comments and layout of the file do not change it.
// Rules: rules/platform/ffi.md — § 57.6.
func (pkg *Package) Fingerprint() string {
	records := make([]string, len(pkg.Records))
	for index, record := range pkg.Records {
		records[index] = record.Fingerprint()
	}
	sort.Strings(records)
	return digest(append([]string{fmt.Sprintf("schema=%d", SchemaVersion), pkg.ID, pkg.Version.String()}, records...)...)
}

// Fingerprint covers the normalized content of one record.
// Rules: rules/platform/ffi.md — § 57.6.
func (record Record) Fingerprint() string {
	return digest(append(append(record.selector(), record.ContractFingerprint, record.Provenance), record.Claims.text()...)...)
}

// ContractID builds the canonical identity of one declaration or operation
// from the facts its owner lists. Users never write these values.
// Rules: rules/platform/ffi.md — § 57.6.
func ContractID(kind Kind, facts ...string) string { return string(kind) + ":" + digest(facts...) }

// DeclarationFingerprint binds a declaration identity to its guarantee and to
// the other declaration facts that matter to a caller.
// Rules: rules/platform/ffi.md — § 57.6.
func DeclarationFingerprint(id string, claims Claims, facts ...string) string {
	return digest(append(append([]string{id}, claims.text()...), facts...)...)
}

// digest hashes a list of strings without ambiguity between its parts.
// Rules: rules/platform/ffi.md — § 57.6.
func digest(parts ...string) string {
	encoded, _ := json.Marshal(parts)
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// sortedNames lists the keys of a set in order.
// Rules: rules/platform/ffi.md — § 57.6.
func sortedNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
