package main

import (
	"regexp"
	"strings"
	"testing"
)

// P24-49: `sec analyse --verbose` presents each static `T.SizeOf` with the
// plan, stability and the exact value that Semantic IR folds to its `uint`
// constant; the analysis has no findings, so the plain report stays clean.
// Rules: rules/compiler/compiler_known_members.md — § 15(4); rules/memory/layout.md — §§ 7, 33-35.
func TestAnalyseLayoutQueriesMatchTheFold(t *testing.T) {
	const fixture = "../../testdata/tooling/analyse_cli/layout_queries.sec"
	plain, stderr, code := runCLIForDiagnostics(t, "analyse", fixture)
	if code != 0 || stderr != "" || plain != "" {
		t.Fatalf("plain analyse code=%d stdout=%q stderr=%q", code, plain, stderr)
	}
	verbose, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", fixture)
	if code != 0 || stderr != "" {
		t.Fatalf("verbose analyse code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"layout queries:",
		"Layout query `Pair.SizeOf` = 16 bytes (alignment 8, stride 16; fields a@0, b@8) on linux-amd64, native-unstable at ",
		"Layout query `string.SizeOf` = 16 bytes (alignment 8, stride 16) on linux-amd64, native-unstable; descriptor size",
	} {
		if !strings.Contains(verbose, want) {
			t.Fatalf("verbose analyse lacks %q:\n%s", want, verbose)
		}
	}
	if strings.Count(verbose, "layout queries:") != 1 {
		t.Fatalf("one layout-queries section expected:\n%s", verbose)
	}
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture)
	if code != 0 || stderr != "" {
		t.Fatalf("emit-ir code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{`const.int 16 : !2 [immediate] loc("testdata/tooling/analyse_cli/layout_queries.sec":9:25)`, `const.int 16 : !2 [immediate] loc("testdata/tooling/analyse_cli/layout_queries.sec":10:27)`} {
		if !strings.Contains(ir, want) {
			t.Fatalf("emit-ir lacks the folded query %q:\n%s", want, ir)
		}
	}
}

// P24-58: on every listed target, each `T.SizeOf` that `sec analyse` reports
// equals the `uint` constant Semantic IR folds at the same source position,
// and repeated runs print identical reports.
// Rules: rules/compiler/compiler_known_members.md — § 15(4); rules/memory/layout.md — §§ 7, 33-35.
func TestLayoutQueryParityAcrossTargets(t *testing.T) {
	const fixture = "../../testdata/tooling/analyse_cli/layout_queries.sec"
	query := regexp.MustCompile("Layout query `[^`]+` = ([0-9]+) bytes .* at [^\\n]*?:([0-9]+:[0-9]+)\n")
	folded := regexp.MustCompile(`const\.int ([0-9]+) : ![0-9]+ \[immediate\] loc\("[^"]*layout_queries\.sec":([0-9]+:[0-9]+)\)`)
	sizes := map[string]string{}
	for _, target := range []string{"linux-amd64", "linux-arm64", "linux-armv7"} {
		t.Run(target, func(t *testing.T) {
			report, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", "--target", target, fixture)
			if code != 0 || stderr != "" {
				t.Fatalf("analyse code=%d stderr=%q", code, stderr)
			}
			again, _, _ := runCLIForDiagnostics(t, "analyse", "--verbose", "--target", target, fixture)
			if again != report {
				t.Fatalf("analyse output is not deterministic:\n%s\n%s", report, again)
			}
			ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", "--target", target, fixture)
			if code != 0 || stderr != "" {
				t.Fatalf("emit-ir code=%d stderr=%q", code, stderr)
			}
			constants := map[string]string{}
			for _, match := range folded.FindAllStringSubmatch(ir, -1) {
				constants[match[2]] = match[1]
			}
			queries := query.FindAllStringSubmatch(report, -1)
			if len(queries) != 2 {
				t.Fatalf("want 2 layout queries:\n%s", report)
			}
			for _, match := range queries {
				if constants[match[2]] != match[1] {
					t.Fatalf("analyse %s bytes at %s, Semantic IR folds %q", match[1], match[2], constants[match[2]])
				}
				if !strings.Contains(match[0], " on "+target+", ") {
					t.Fatalf("query not labelled with %s: %s", target, match[0])
				}
			}
			sizes[target] = queries[1][1]
		})
	}
	if sizes["linux-armv7"] != "8" || sizes["linux-amd64"] != "16" {
		t.Fatalf("string descriptor size must follow the plan width: %v", sizes)
	}
}
