package testsupport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"sec/internal/diagnostics"
	"strings"
	"unicode/utf8"
)

const CompilerSuiteSchema = "sec.compiler-tests/v1"

// CompilerSuite is the versioned persistent compiler-test format. Fixtures and
// independently authored oracle facts are separate; matrix entries are concrete
// producer-supplied plan identities, never target facts inferred from the host.
// Rules: rules/compiler/compiler_testing.md §§13–14,44–52,67.
type CompilerSuite struct {
	Schema string             `json:"schema"`
	Cases  []CompilerTestCase `json:"cases"`
}

type CompilerTestCase struct {
	ID             string                          `json:"id"`
	Fixture        string                          `json:"fixture"`
	Contract       string                          `json:"contract"`
	Expect         CompilerExpectation             `json:"expect"`
	Matrix         MatrixSpec                      `json:"matrix"`
	Artifacts      []string                        `json:"artifacts,omitempty"`
	Markers        map[string]CompilerSourceMarker `json:"markers,omitempty"`
	ArtifactSHA256 map[string]string               `json:"artifact_sha256,omitempty"`
}

// CompilerFact is a selected typed projection, such as a diagnostic identity,
// invariant, or scalar result. Producers and oracle authors agree its meaning;
// the harness never parses human-readable compiler dumps to recover facts.
// Rules: rules/compiler/compiler_testing.md §§12,20–21,54.
type CompilerFact struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type CompilerExpectation struct {
	Mode      FactMode       `json:"mode"`
	Required  []CompilerFact `json:"required"`
	Forbidden []CompilerFact `json:"forbidden"`
}

// ValidateCompilerSuite rejects incomplete/contradictory expectations before
// execution; an exact empty set explicitly proves absence. Paths stay within the
// supplied fixture filesystem. Unknown oracle modes cannot become passing tests.
// Rules: rules/compiler/compiler_testing.md §§13–14,53–54,67.
func ValidateCompilerSuite(s CompilerSuite) error {
	if s.Schema != CompilerSuiteSchema || len(s.Cases) == 0 || len(s.Cases) > 1024 {
		return fmt.Errorf("unsupported schema or empty/oversized compiler suite")
	}
	seen := map[string]bool{}
	for _, c := range s.Cases {
		if strings.TrimSpace(c.ID) == "" || seen[c.ID] || strings.TrimSpace(c.Contract) == "" || !fs.ValidPath(c.Fixture) || c.Fixture == "." || strings.Contains(c.Fixture, "\\") {
			return fmt.Errorf("compiler case needs unique ID, current contract and a relative fixture path")
		}
		seen[c.ID] = true
		artifacts := map[string]bool{}
		for _, name := range c.Artifacts {
			if !compilerArtifactName(name) || artifacts[name] || len(c.Artifacts) > 16 {
				return fmt.Errorf("invalid/duplicate required artifact")
			}
			artifacts[name] = true
		}
		if len(c.Markers) > 128 || len(c.ArtifactSHA256) > 16 {
			return fmt.Errorf("excessive source markers or golden artifacts")
		}
		for name, marker := range c.Markers {
			if !compilerArtifactName(name) || marker.Text == "" || !utf8.ValidString(marker.Text) || marker.Occurrence < 1 || marker.Occurrence > 10000 {
				return fmt.Errorf("invalid source marker metadata")
			}
		}
		for name, digest := range c.ArtifactSHA256 {
			if !compilerArtifactName(name) || !validContentDigest(digest) {
				return fmt.Errorf("invalid golden artifact metadata")
			}
		}
		e := c.Expect
		if e.Mode != FactsExactly && e.Mode != FactsContain {
			return fmt.Errorf("case %q has unknown assertion mode", c.ID)
		}
		if e.Mode == FactsContain && len(e.Required)+len(e.Forbidden) == 0 {
			return fmt.Errorf("case %q has a vacuous open expectation", c.ID)
		}
		for _, set := range [][]CompilerFact{e.Required, e.Forbidden} {
			if len(set) > 4096 {
				return fmt.Errorf("excessive compiler oracle facts")
			}
			for _, fact := range set {
				if !validCompilerFact(fact) {
					return fmt.Errorf("case %q has an incomplete oracle fact", c.ID)
				}
			}
		}
		for _, required := range e.Required {
			for _, forbidden := range e.Forbidden {
				if required == forbidden {
					return fmt.Errorf("case %q both requires and forbids a fact", c.ID)
				}
			}
		}
		if _, err := ExpandCompilerMatrix(c.ID, c.Matrix); err != nil {
			return fmt.Errorf("case %q: %w", c.ID, err)
		}
	}
	return nil
}

// DecodeCompilerSuite admits only this exact schema and exact field names at
// every nesting level. Duplicate keys, trailing values, unknown fields/versions,
// null records and excessive input fail without installing a partial suite.
// Rules: rules/compiler/compiler_testing.md §§53,67.
func DecodeCompilerSuite(reader io.Reader) (CompilerSuite, error) {
	empty := CompilerSuite{}
	if reader == nil {
		return empty, fmt.Errorf("missing compiler metadata reader")
	}
	data, err := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
	if err != nil {
		return empty, err
	}
	if len(data) > 1<<20 || !utf8.Valid(data) {
		return empty, fmt.Errorf("compiler metadata exceeds 1 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	raw, err := strictCompilerJSON(decoder, 0)
	if err != nil {
		return empty, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return empty, fmt.Errorf("trailing compiler metadata")
	}
	if err := checkCompilerJSONKeys(raw, reflect.TypeOf(empty)); err != nil {
		return empty, err
	}
	var suite CompilerSuite
	if err := json.Unmarshal(data, &suite); err != nil {
		return empty, err
	}
	if err := ValidateCompilerSuite(suite); err != nil {
		return empty, err
	}
	return suite, nil
}

// EncodeCompilerSuite writes a validated deterministic representation. This is
// an explicit v1 format, not a permissive migration or old-oracle fallback.
// Rules: rules/compiler/compiler_testing.md §§52,67.
func EncodeCompilerSuite(s CompilerSuite) ([]byte, error) {
	if err := ValidateCompilerSuite(s); err != nil {
		return nil, err
	}
	s.Cases = append([]CompilerTestCase{}, s.Cases...)
	for i := range s.Cases {
		s.Cases[i].Expect.Required = append([]CompilerFact{}, s.Cases[i].Expect.Required...)
		s.Cases[i].Expect.Forbidden = append([]CompilerFact{}, s.Cases[i].Expect.Forbidden...)
	}
	return json.MarshalIndent(s, "", "  ")
}

// strictCompilerJSON rejects duplicate object keys before the standard JSON
// decoder could silently replace a strong assertion with a weaker later one.
// Rules: rules/compiler/compiler_testing.md §§53,67(3)–(4).
func strictCompilerJSON(d *json.Decoder, depth int) (any, error) {
	if depth > 32 {
		return nil, fmt.Errorf("compiler metadata nesting exceeds 32")
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delimiter {
	case '{':
		object := map[string]any{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("invalid object key")
			}
			if _, exists := object[name]; exists {
				return nil, fmt.Errorf("duplicate compiler metadata key %q", name)
			}
			value, err := strictCompilerJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			object[name] = value
		}
		_, err := d.Token()
		return object, err
	case '[':
		array := []any{}
		for d.More() {
			value, err := strictCompilerJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		_, err := d.Token()
		return array, err
	}
	return nil, fmt.Errorf("unexpected compiler metadata delimiter")
}

// checkCompilerJSONKeys enforces exact JSON tag spellings, including inside
// slices and dynamic dimension maps. Null is not an implicit default record.
// Rules: rules/compiler/compiler_testing.md §§53,67.
func checkCompilerJSONKeys(value any, typ reflect.Type) error {
	if value == nil {
		return fmt.Errorf("null compiler metadata is not a record/value")
	}
	switch typ.Kind() {
	case reflect.Struct:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("expected compiler metadata object")
		}
		fields := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			fields[strings.Split(field.Tag.Get("json"), ",")[0]] = field.Type
		}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			tag := field.Tag.Get("json")
			name := strings.Split(tag, ",")[0]
			if !strings.Contains(tag, ",omitempty") {
				if _, ok := object[name]; !ok {
					return fmt.Errorf("missing required compiler metadata field %q", name)
				}
			}
		}
		for key, v := range object {
			field, ok := fields[key]
			if !ok {
				return fmt.Errorf("unknown compiler metadata field %q", key)
			}
			if err := checkCompilerJSONKeys(v, field); err != nil {
				return err
			}
		}
	case reflect.Slice:
		array, ok := value.([]any)
		if !ok {
			return fmt.Errorf("expected compiler metadata array")
		}
		for _, v := range array {
			if err := checkCompilerJSONKeys(v, typ.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("expected compiler metadata map")
		}
		for _, v := range object {
			if err := checkCompilerJSONKeys(v, typ.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

// validCompilerFact rejects unknown projection kinds and diagnostic IDs, while
// leaving value/invariant interpretation with the independent oracle producer.
// Rules: rules/compiler/compiler_testing.md §§10–14,20–21,53–54,67.
func validCompilerFact(f CompilerFact) bool {
	if strings.TrimSpace(f.Value) == "" {
		return false
	}
	switch f.Kind {
	case "diagnostic":
		_, ok := diagnostics.Lookup(f.Value)
		return ok
	case "invariant", "value", "proof":
		return true
	}
	return false
}
