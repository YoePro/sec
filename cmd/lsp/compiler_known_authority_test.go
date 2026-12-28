package main

import (
	"strings"
	"testing"
)

// TestDefinitionFollowsDeclarationAuthority navigates a source-owned member to
// its core declaration and a compiler-semantic one to generated text, and
// states the authority in hover.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 113C(3), 113C(5), 113C.2
func TestDefinitionFollowsDeclarationAuthority(t *testing.T) {
	source := `module main

fn Use(data: ref byte[], runes: ref rune[], parts: ref string[], s: string, n: int, small: int32, items: ref list[int], failed: StringError, format: FormatError, grown: CollectionError) void {
    discard failed
    discard format
    discard grown
    discard string.FromByteArray(data)
    discard string.FromRuneArray(runes)
    discard string.Concat(parts)
    discard s.ToByteArray()
    discard s.ToRuneArray()
    discard s.ToCharArray()
    discard n.ToString()
    discard small.ToString()
    let f := s.IsEmpty || items.IsEmpty
    discard f
}
`
	uri := "file:///tmp/authority.sec"
	// The text errors are source declarations; CollectionError is not
	// (§§ 113C.2(1), 113C.2(4)).
	for name, file := range map[string]string{"failed: StringError": "/sec/core/error.sec", "format: FormatError": "/sec/core/error.sec", "grown: CollectionError": ""} {
		position := offsetPosition(source, strings.Index(source, name)+strings.Index(name, " ")+1)
		locations := definitionsForSource(uri, source, position)
		if file == "" {
			for _, found := range locations {
				if strings.Contains(found.URI, "/sec/core/") {
					t.Errorf("%s navigates to %s", name, found.URI)
				}
			}
		} else if len(locations) != 1 || !strings.HasSuffix(locations[0].URI, file) {
			t.Errorf("%s: locations = %+v", name, locations)
		}
	}
	for _, test := range []struct{ at, file, hover string }{
		{"string.FromByteArray", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"string.FromRuneArray", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"string.Concat", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"s.ToByteArray", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"s.ToRuneArray", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"s.ToCharArray", "string.sec", "Declaration: Sec source in sec/core/string.sec."},
		{"n.ToString", "int.sec", "Declaration: Sec source in sec/core/int.sec."},
		{"small.ToString", "", ""},
		{"s.IsEmpty", "string.sec", ""},
		{"items.IsEmpty", "", ""},
	} {
		position := offsetPosition(source, strings.Index(source, test.at)+strings.LastIndex(test.at, ".")+1)
		locations := definitionsForSource(uri, source, position)
		if len(locations) != 1 {
			t.Errorf("%s: locations = %+v", test.at, locations)
			continue
		}
		target := locations[0].URI
		if test.file != "" && !strings.HasSuffix(target, "/sec/core/"+test.file) {
			t.Errorf("%s navigates to %s", test.at, target)
		}
		if test.file == "" && !strings.HasPrefix(target, compilerKnownScheme+":") {
			t.Errorf("%s navigates to %s", test.at, target)
		}
		hover, ok := hoverForSource(uri, source, position)
		if !ok || !strings.Contains(hover.Contents.Value, test.hover) {
			t.Errorf("%s hover = %q", test.at, hover.Contents.Value)
		}
		if test.hover == "" && strings.Contains(hover.Contents.Value, "Declaration: Sec source") {
			t.Errorf("%s claims a source declaration: %q", test.at, hover.Contents.Value)
		}
	}
}
