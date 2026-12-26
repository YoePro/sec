// Package governance owns shared governance document infrastructure, independent
// of CLI parsing and future transports. The initial loader validates syntax and
// schema selection only; it does not certify local models or workspace facts.
// Contract: governance/governance-schema-v2.md §§2,3,9.
package governance

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Diagnostic identifies a document defect without requiring a CLI renderer.
// Zero Line or empty Field means the decoder supplied no structured location.
type Diagnostic struct {
	File, Field, Message string
	Line                 int
}

func (d *Diagnostic) Error() string {
	location := d.File
	if d.Line > 0 {
		location += ":" + strconv.Itoa(d.Line)
	}
	if d.Field != "" {
		location += ": " + d.Field
	}
	return location + ": " + d.Message
}

// SyntaxDocument retains the parsed tree and a detached copy of its source.
// The tree supports editing; this is not an immutable validated workspace.
type SyntaxDocument struct {
	Path   string
	Source []byte
	Root   *yaml.Node
}

// ParseYAML supplies the shared single-document parser for both versions.
// It retains legacy standalone root shapes for the v1 adapter; versioned
// document loading separately requires a mapping. End-of-stream is only EOF,
// never a malformed additional document silently ignored by a second decode.
// Contract: governance/governance-schema-v2.md §2.1; governance/README.md.
func ParseYAML(path string, source []byte) (*SyntaxDocument, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	var root yaml.Node
	if err := decoder.Decode(&root); err != nil {
		return nil, &Diagnostic{File: path, Message: err.Error()}
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, &Diagnostic{File: path, Message: "invalid trailing YAML document: " + err.Error()}
		}
		return nil, &Diagnostic{File: path, Message: "multiple YAML documents are not supported"}
	}
	if len(root.Content) != 1 {
		return nil, &Diagnostic{File: path, Message: "empty YAML document"}
	}
	doc := &SyntaxDocument{Path: path, Source: bytes.Clone(source), Root: root.Content[0]}
	if err := checkSyntax(path, doc.Root); err != nil {
		return nil, err
	}
	return doc, nil
}

// checkSyntax rejects ambiguous mappings and unsupported alias sharing before
// any version-specific consumer can discard information during decoding.
// Contract: governance/governance-schema-v2.md §2.1; v1/Y01 strict loading.
func checkSyntax(path string, node *yaml.Node) error {
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		return &Diagnostic{File: path, Line: node.Line, Message: "anchors and aliases are not supported"}
	}
	if node.Kind == yaml.MappingNode {
		seen := map[string]int{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode {
				return &Diagnostic{File: path, Line: key.Line, Message: "only scalar mapping keys are supported"}
			}
			if first, duplicate := seen[key.Value]; duplicate {
				return &Diagnostic{File: path, Line: key.Line, Message: fmt.Sprintf("duplicate key %q (first defined at line %d)", key.Value, first)}
			}
			seen[key.Value] = key.Line
		}
	}
	for _, child := range node.Content {
		if err := checkSyntax(path, child); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion is a data-format version, not a Sec release or JSON report
// version. Zero means no index context, never a guessed version.
type SchemaVersion int

const (
	SchemaV1 SchemaVersion = 1
	SchemaV2 SchemaVersion = 2
)

type DocumentKind string

const (
	IndexDocument    DocumentKind = "index"
	FragmentDocument DocumentKind = "fragment"
)

// Coverage separates a parsed header from a validated local model or workspace.
// Further validation stages must explicitly supply their own results; this
// loader never certifies unknown fields, identities, dependencies or readiness.
type Coverage string

const SyntaxAndVersionOnly Coverage = "syntax-and-version-only"

type Document struct {
	Syntax           *SyntaxDocument
	Kind             DocumentKind
	Version          SchemaVersion
	InheritedVersion bool
}

func (*Document) Coverage() Coverage { return SyntaxAndVersionOnly }

// LoadDocument dispatches the declared supported schema, or inherits an
// explicit index context for a fragment. A malformed/unsupported context is
// never treated as an absent index. Index documents cannot inherit a version.
// Model validation is supplied by the separate typed readers. CLI v2
// enablement belongs to the later workspace/query rollout.
// Contract: governance/governance-schema-v2.md §§2.2,3.1,3.3,9.
func LoadDocument(path string, source []byte, kind DocumentKind, indexVersion SchemaVersion) (*Document, error) {
	if kind != IndexDocument && kind != FragmentDocument {
		return nil, &Diagnostic{File: path, Field: "document_kind", Message: "expected index or fragment"}
	}
	if indexVersion != 0 && !supportedVersion(indexVersion) {
		return nil, &Diagnostic{File: path, Field: "index.schema_version", Message: fmt.Sprintf("version %d is not supported; supported: 1, 2", indexVersion)}
	}
	syntax, err := ParseYAML(path, source)
	if err != nil {
		return nil, err
	}
	if syntax.Root.Kind != yaml.MappingNode {
		return nil, &Diagnostic{File: path, Line: syntax.Root.Line, Message: "a versioned governance document must be a mapping"}
	}
	var versionNode *yaml.Node
	for i := 0; i+1 < len(syntax.Root.Content); i += 2 {
		if syntax.Root.Content[i].Value == "schema_version" {
			versionNode = syntax.Root.Content[i+1]
			break
		}
	}
	doc := &Document{Syntax: syntax, Kind: kind}
	if versionNode == nil {
		if kind == FragmentDocument && indexVersion != 0 {
			doc.Version, doc.InheritedVersion = indexVersion, true
			return doc, nil
		}
		return nil, &Diagnostic{File: path, Line: syntax.Root.Line, Field: "schema_version", Message: "required without an applicable index schema; no version is inferred from content"}
	}
	if versionNode.Kind != yaml.ScalarNode || versionNode.ShortTag() != "!!int" {
		return nil, &Diagnostic{File: path, Line: versionNode.Line, Field: "schema_version", Message: "must be an integer"}
	}
	var number int
	err = versionNode.Decode(&number)
	if err != nil || !supportedVersion(SchemaVersion(number)) {
		return nil, &Diagnostic{File: path, Line: versionNode.Line, Field: "schema_version", Message: fmt.Sprintf("version %s is not supported; supported: 1, 2", versionNode.Value)}
	}
	doc.Version = SchemaVersion(number)
	return doc, nil
}

func supportedVersion(version SchemaVersion) bool {
	return version == SchemaV1 || version == SchemaV2
}
