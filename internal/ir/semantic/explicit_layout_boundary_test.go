package semantic

import (
	"errors"
	"strings"
	"testing"
)

// A struct with MD-019 modifiers stops at a named capability boundary
// instead of lowering with natural placement; a plain struct still builds.
// Rules: MD-019 correction § 11(2); rules/memory/layout.md — §§ 47.3(4), 47.5.
func TestExplicitLayoutStructIsANamedBoundary(t *testing.T) {
	for _, declaration := range []string{
		"type Header struct pack(1) { tag: uint8, size: uint32 }",
		"type Header struct minAlign(16) { tag: uint8, size: uint32 }",
		"type Header struct { tag: uint8, size: uint32 byteOffset(8) }",
	} {
		source := "module main\n\n" + declaration + "\n\nfn Size(header: Header) uint32 {\n    return header.size\n}\n"
		_, _, err := buildWithPlan(t, source, 64)
		var unsupported *UnsupportedFeatureError
		if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "explicit layout modifiers") || !strings.Contains(unsupported.Feature, "Header") {
			t.Fatalf("%s: %v", declaration, err)
		}
	}
	plain := "module main\n\ntype Header struct { tag: uint8, size: uint32 }\n\nfn Size(header: Header) uint32 {\n    return header.size\n}\n"
	if _, _, err := buildWithPlan(t, plain, 64); err != nil {
		t.Fatal(err)
	}
}
