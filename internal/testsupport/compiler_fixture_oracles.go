package testsupport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"unicode/utf8"
)

// CompilerSourceMarker is sidecar metadata selecting the explicit one-based
// non-overlapping occurrence of exact source text. It never edits compiler input
// or introduces test syntax into Sec source files.
// Rules: rules/compiler/compiler_testing.md §§13(4)–(6),53.
type CompilerSourceMarker struct {
	Text       string `json:"text"`
	Occurrence int    `json:"occurrence"`
}

type CompilerSourceSpan struct {
	ByteStart, ByteEnd               int
	Line, Column, EndLine, EndColumn int
}

// ResolveCompilerMarker resolves exact UTF-8 bytes to half-open byte and scalar
// positions. LF, CRLF and bare CR follow canonical source positions; a marker
// cannot split CRLF. Missing/invalid markers fail rather than match another span.
// Rules: rules/compiler/compiler_testing.md §§13,53;
// rules/tooling/diagnostics.md §9; rules/foundations/lexical_structure.md §§1.3,2.
func ResolveCompilerMarker(source []byte, marker CompilerSourceMarker) (CompilerSourceSpan, error) {
	empty := CompilerSourceSpan{}
	if !utf8.Valid(source) || !utf8.ValidString(marker.Text) || marker.Text == "" || marker.Occurrence < 1 || marker.Occurrence > 10000 {
		return empty, fmt.Errorf("invalid source marker/encoding")
	}
	needle := []byte(marker.Text)
	offset := 0
	start := 0
	for n := 0; n < marker.Occurrence; n++ {
		index := bytes.Index(source[offset:], needle)
		if index < 0 {
			return empty, fmt.Errorf("source marker occurrence not found")
		}
		start = offset + index
		offset = start + len(needle)
	}
	end := start + len(needle)
	for _, boundary := range []int{start, end} {
		if boundary > 0 && boundary < len(source) && source[boundary-1] == '\r' && source[boundary] == '\n' {
			return empty, fmt.Errorf("source marker splits a CRLF source boundary")
		}
	}
	line, column := compilerMarkerPosition(source[:start])
	endLine, endColumn := compilerMarkerPosition(source[:end])
	return CompilerSourceSpan{ByteStart: start, ByteEnd: end, Line: line, Column: column, EndLine: endLine, EndColumn: endColumn}, nil
}

// compilerMarkerPosition counts source scalars, treating each canonical newline
// sequence as one line break without normalizing the source buffer.
// Rules: rules/tooling/diagnostics.md §9; rules/foundations/lexical_structure.md §§1.3,2.
func compilerMarkerPosition(prefix []byte) (int, int) {
	line, column := 1, 1
	for offset := 0; offset < len(prefix); {
		r, size := utf8.DecodeRune(prefix[offset:])
		offset += size
		switch r {
		case '\r':
			line++
			column = 1
			if offset < len(prefix) && prefix[offset] == '\n' {
				offset++
			}
		case '\n':
			line++
			column = 1
		default:
			column++
		}
	}
	return line, column
}

// checkCompilerArtifactPins compares actual payloads to independently authored
// golden content identities. Presence alone, a same-named replaced file or a
// producer's passed label cannot satisfy the comparison. No golden regeneration.
// Rules: rules/compiler/compiler_testing.md §§20,24,53–54,59.
func checkCompilerArtifactPins(pins map[string]string, actual map[string][]byte) error {
	for name, want := range pins {
		if !compilerArtifactName(name) || !validContentDigest(want) {
			return fmt.Errorf("invalid compiler golden artifact identity")
		}
		data, ok := actual[name]
		if !ok {
			return fmt.Errorf("missing required golden artifact %q", name)
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != want {
			return fmt.Errorf("compiler artifact %q differs from independent golden", name)
		}
	}
	return nil
}
