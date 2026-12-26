package governance

import (
	"strings"
	"testing"
)

// TestSemVerGrammar checks unbounded components and prerelease/build grammar
// without treating document revisions or floats as Sec release versions.
// Contract: governance/governance-schema-v2.md §2.1.
func TestSemVerGrammar(t *testing.T) {
	for _, text := range []string{"0.1.1", "0.0.0", "1.2.3-0", "1.2.3-alpha.1+build.001", "999999999999999999999.0.1", "1.2.3-01a", "1.2.3+0001"} {
		version, err := ParseVersion(text)
		if err != nil || version.String() != text {
			t.Fatalf("%q: %v", text, err)
		}
	}
	for _, text := range []string{"", "1.2", "v1.2.3", "01.2.3", "1.02.3", "1.2.03", "1.2.3-01", "1.2.3-alpha.01", "1.2.3-", "1.2.3+", "1.2.3+a..b", "1.2.3-a_1", "1.2.3-ä", " 1.2.3", "1.2.3\n"} {
		if _, err := ParseVersion(text); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
}

// TestV2CounterAndPathBoundaries preserves exact integer counters and requires
// portable canonical registered paths without probing host files or guessing.
// Contract: governance/governance-schema-v2.md §§2.1,3.1,4.3.
func TestV2CounterAndPathBoundaries(t *testing.T) {
	for _, number := range []struct{ source, want string }{
		{"1000000", "1000000"},
		{"184467440737095516160000000000000001", "184467440737095516160000000000000001"},
		{"!!int 184467440737095516160000000000000001", "184467440737095516160000000000000001"},
		{strings.Repeat("9", 400), strings.Repeat("9", 400)},
		{"0x10", "16"},
	} {
		source := strings.Replace(indexFixture(t), "next_point_id: 2", "next_point_id: "+number.source, 1)
		index, err := ParseV2Index("example.yaml", []byte(source))
		if err != nil {
			t.Fatal(number.source, err)
		}
		if got := index.Snapshot().Fragments[0].NextPointID.String(); got != number.want {
			t.Fatal(got, number.want)
		}
	}
	for _, number := range []string{"'" + strings.Repeat("9", 400) + "'", "!!str " + strings.Repeat("9", 400)} {
		source := strings.Replace(indexFixture(t), "next_point_id: 2", "next_point_id: "+number, 1)
		_, err := ParseV2Index("example.yaml", []byte(source))
		assertModelError(t, err, "fragments[1].next_point_id")
	}
	for _, path := range []string{"/absolute.yaml", "../escape.yaml", "nested/../../escape.yaml", "./core.yaml", "a//core.yaml", "a/../core.yaml", "core.txt", "index.yaml", "licensing/legal.yaml", ".yamlstatus/claims.yaml", "C:/core.yaml", `C:\core.yaml`, `nested\core.yaml`} {
		source := strings.Replace(indexFixture(t), "path: core.yaml", "path: '"+path+"'", 1)
		index, err := ParseV2Index("example.yaml", []byte(source))
		if index != nil {
			t.Fatal("partial index returned")
		}
		assertModelError(t, err, "fragments[1].path")
	}
	for _, prefix := range []string{"core", "1CORE", "CORE_1", "CORE-X", "A B"} {
		source := strings.Replace(indexFixture(t), "point_prefix: CORE", "point_prefix: '"+prefix+"'", 1)
		_, err := ParseV2Index("example.yaml", []byte(source))
		assertModelError(t, err, "fragments[1].point_prefix")
	}
}
