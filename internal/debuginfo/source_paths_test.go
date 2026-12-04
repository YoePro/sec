package debuginfo_test

import (
	"reflect"
	"testing"

	d "sec/internal/debuginfo"
	"sec/internal/lexer"
)

// Lookup remapping chooses one longest complete root without cascading, host
// filesystem case rules, cross-drive matching or textual-prefix collisions.
// Rules: rules/compiler/debug_information.md §§53–54,59.
func TestSourcePathMapping(t *testing.T) {
	rules := []d.SourcePathMapping{
		{From: "/build", To: "src"},
		{From: "/build/vendor", To: "deps"},
		{From: `C:\build`, To: "windows"},
		{From: `\\server\share\build`, To: "network"},
		{From: "relative", To: "logical"},
		{From: "src", To: "must-not-cascade"},
	}
	mapper, err := d.NewSourcePathMapper(rules)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[d.SourceLookupPath]d.SourceLookupPath{
		"/build/main.sec":                     "src/main.sec",
		"/build/vendor/library/main.sec":      "deps/library/main.sec",
		"/build/vendor":                       "deps",
		"/build/vendor-other/main.sec":        "src/vendor-other/main.sec",
		"/build-other/main.sec":               "/build-other/main.sec",
		"/elsewhere/main.sec":                 "/elsewhere/main.sec",
		`C:\build\main.sec`:                   "windows/main.sec",
		"C:/build/sub/main.sec":               "windows/sub/main.sec",
		"D:/build/main.sec":                   "D:/build/main.sec",
		"c:/build/main.sec":                   "c:/build/main.sec",
		`\\server\share\build\main.sec`:       "network/main.sec",
		"//server/share/build-other/main.sec": "//server/share/build-other/main.sec",
		"/server/share/build/main.sec":        "/server/share/build/main.sec",
		"relative/α.sec":                      "logical/α.sec",
		"relative-other/α.sec":                "relative-other/α.sec",
	}
	for input, want := range cases {
		got, err := mapper.Map(input)
		if err != nil || got != want {
			t.Fatalf("%q: got %q (%v), want %q", input, got, err, want)
		}
	}
	// Absolute, drive and relative roots retain separate namespaces.
	for _, tc := range []struct{ from, to, input, want d.SourceLookupPath }{
		{"/", "root", "/file.sec", "root/file.sec"},
		{"/", "root", "//server/share/file.sec", "//server/share/file.sec"},
		{"C:/", "drive", "C:/file.sec", "drive/file.sec"},
		{".", "relative", "file.sec", "relative/file.sec"},
		{".", "relative", "/file.sec", "/file.sec"},
		{".", "relative", "C:/file.sec", "C:/file.sec"},
		{"/build", ".", "/build/sub/file.sec", "sub/file.sec"},
		{"/build", "/debug/src", "/build/file.sec", "/debug/src/file.sec"},
	} {
		mapper, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: tc.from, To: tc.to}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := mapper.Map(tc.input)
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
}

// Policy canonicalization is independent of request order and caller mutation;
// conflicting duplicates fail atomically instead of choosing the last rule.
// Rules: rules/compiler/debug_information.md §§54,59(3).
func TestSourcePathPolicyDeterminism(t *testing.T) {
	rules := []d.SourcePathMapping{{From: "/a", To: "one"}, {From: "/a/b", To: "two"}, {From: "/z", To: "three"}}
	base, err := d.NewSourcePathMapper(rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		input := []d.SourcePathMapping{rules[order[0]], rules[order[1]], rules[order[2]]}
		mapper, err := d.NewSourcePathMapper(input)
		if err != nil || !reflect.DeepEqual(mapper.Mappings(), base.Mappings()) {
			t.Fatal(mapper, err)
		}
		input[0].To = "corrupted"
		snapshot := mapper.Mappings()
		snapshot[0].To = "corrupted"
		if !reflect.DeepEqual(mapper.Mappings(), base.Mappings()) {
			t.Fatal("policy aliases input or output")
		}
	}
	duplicate, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: `C:\build\`, To: "src/"}, {From: "C:/build", To: "src"}})
	if err != nil || len(duplicate.Mappings()) != 1 {
		t.Fatal(duplicate, err)
	}
	conflict, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: `C:\build`, To: "one"}, {From: "C:/build", To: "two"}})
	if err == nil || len(conflict.Mappings()) != 0 {
		t.Fatal("conflicting partial policy published", conflict, err)
	}
}

// Identical compiler inputs from different build roots yield identical located
// source records while preserving canonical file/content/range and module IDs.
// Rules: rules/compiler/debug_information.md §§53–55,59.
func TestSourcePathMappingPreservesSemanticIdentity(t *testing.T) {
	var first d.LocatedSource
	for index, root := range []string{"/build/one/project", "/build/two/project"} {
		mapper, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: d.SourceLookupPath(root), To: "src"}})
		if err != nil {
			t.Fatal(err)
		}
		lookup := root + "/main.sec"
		l := lexer.NewWithFile("α β", lookup)
		definition := sourcePoint(t, lookup)
		point, err := d.NewStepPoint(definition)
		if err != nil {
			t.Fatal(err)
		}
		located, err := mapper.Locate(definition.Source.Range.File, l.SourceContent())
		if err != nil || located.LookupPath != "src/main.sec" || located.Content != definition.Source.Range.Content || located.File != definition.Source.Range.File {
			t.Fatal(located, err)
		}
		if !reflect.DeepEqual(point.Definition(), definition) {
			t.Fatal("remapping changed source-semantic facts")
		}
		if index == 0 {
			first = located
		} else if located != first {
			t.Fatal("build root changed canonical result", first, located)
		}
		other := located.File
		other.Module = "another-package/module"
		otherLocated, err := mapper.Locate(other, l.SourceContent())
		if err != nil || otherLocated.File == located.File || otherLocated.LookupPath != located.LookupPath {
			t.Fatal("lookup collision merged modules", otherLocated, err)
		}
		if l.SourceContent().File != lookup {
			t.Fatal("rewrote original diagnostic locator")
		}
	}
	// Unknown roots remain visible; no automatic basename or cwd guessing.
	identity, err := (d.SourcePathMapper{}).Locate(first.File, d.SourceContent{File: "/unknown/main.sec", Identity: first.Content})
	if err != nil || identity.LookupPath != "/unknown/main.sec" {
		t.Fatal(identity, err)
	}
}

// Malformed and traversal-dependent paths are not repaired by consulting the
// host filesystem, and failed lookup never fabricates compiled-source evidence.
// Rules: rules/compiler/debug_information.md §§53–55,59.
func TestSourcePathMappingRejectsInvalidInputs(t *testing.T) {
	bad := []d.SourceLookupPath{"", "../file.sec", "/a/../file.sec", "/a/./file.sec", "/a//file.sec", "C:file.sec", "//server", "///server/share/file.sec", "file\x00.sec"}
	for _, input := range bad {
		if _, err := (d.SourcePathMapper{}).Map(input); err == nil {
			t.Errorf("accepted lookup %q", input)
		}
		if mapper, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: input, To: "src"}}); err == nil || len(mapper.Mappings()) != 0 {
			t.Errorf("accepted root %q", input)
		}
		if mapper, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: "/build", To: input}}); err == nil || len(mapper.Mappings()) != 0 {
			t.Errorf("accepted destination %q", input)
		}
	}
	mapper, err := d.NewSourcePathMapper(nil)
	if err != nil {
		t.Fatal(err)
	}
	file := d.SourceFileIdentity{Module: "module", RelativePath: "file.sec"}
	if _, err := mapper.Locate(file, d.SourceContent{File: "/build/file.sec"}); err == nil {
		t.Fatal("missing content became known")
	}
	if _, err := mapper.Locate(d.SourceFileIdentity{}, d.SourceContent{File: "/build/file.sec", Identity: d.IdentifySourceContent(nil)}); err == nil {
		t.Fatal("missing file identity became known")
	}
	strip, err := d.NewSourcePathMapper([]d.SourcePathMapping{{From: "/build", To: "."}})
	if err != nil {
		t.Fatal(err)
	}
	if output, err := strip.Map("/build/C:/file.sec"); err == nil || output != "" {
		t.Fatal("relative lookup became an unrelated absolute drive", output, err)
	}
}
