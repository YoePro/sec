package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The core string algorithms agree with Go's strings and unicode/utf8 over
// one- to four-byte runes: search results and ranges count runes, separators
// may be several bytes, and overlapping or boundary matches are found once.
// Rules: rules/library/core-library.md — § 5; rules/types/types.md — §§ 8-9;
// rules/compiler/compiler_known_members.md — § 71.
func TestCoreStringAlgorithmsMatchIndependentOracle(t *testing.T) {
	texts := []string{"a", "aaa", "aΩbΩc", "ΩΩ", "Ω", "😀x😀", "€uro€", "x😀Ω€a", "abcabc", "ΩaΩaΩ"}
	needles := []string{"a", "Ω", "😀", "€", "aa", "ΩaΩ", "bc", "😀Ω", "x", "ΩΩΩ"}
	runeIndex := func(text string, at int) int {
		if at < 0 {
			return -1
		}
		return utf8.RuneCountInString(text[:at])
	}
	var checks strings.Builder
	cases := []string{}
	// Short functions keep the generated program quick to compile.
	const perFunction = 25
	add := func(label, condition string) {
		if len(cases)%perFunction == 0 {
			if len(cases) > 0 {
				checks.WriteString("    return 0\n}\n")
			}
			fmt.Fprintf(&checks, "\nfn Run%d() int {\n", len(cases)/perFunction)
		}
		cases = append(cases, label)
		fmt.Fprintf(&checks, "    if !(%s) {\n        return %d\n    }\n", condition, len(cases))
	}
	for _, text := range texts {
		for _, needle := range needles {
			parts := strings.Split(text, needle)
			joined := ""
			for _, part := range parts {
				joined += fmt.Sprintf("%d,", utf8.RuneCountInString(part))
			}
			add(fmt.Sprintf("%q with %q", text, needle), fmt.Sprintf("Search(%q, %q, %d, %d, %t, %t) && Parts(%q, %q) == %d",
				text, needle, runeIndex(text, strings.Index(text, needle)), runeIndex(text, strings.LastIndex(text, needle)),
				strings.HasPrefix(text, needle), strings.HasSuffix(text, needle), text, needle, partDigest(parts)))
		}
		runes := []rune(text)
		for start := 0; start <= len(runes); start++ {
			for end := start; end <= len(runes); end++ {
				add(fmt.Sprintf("%q[%d..<%d]", text, start, end), fmt.Sprintf("Range(%q, %d, %d, %q)", text, start, end, string(runes[start:end])))
			}
		}
	}
	var calls strings.Builder
	for index := 0; index*perFunction < len(cases); index++ {
		fmt.Fprintf(&calls, "    failed = Run%d()\n    if failed != 0 {\n        return 1 + (failed - 1) %% 101\n    }\n", index)
	}
	source := `module main

fn Position(found: Option[uint]) int {
    match found {
        Some(at) => {
            return try int(at) {
                Err(_) => {
                    return -2
                }
            }
        }
        None => {
            return -1
        }
    }
}

fn Search(text: string, needle: string, first: int, last: int, starts: bool, ends: bool) bool {
    return Position(text.IndexOf(needle)) == first && Position(text.LastIndexOf(needle)) == last &&
    text.Contains(needle) == (first >= 0) && text.StartsWith(needle) == starts && text.EndsWith(needle) == ends
}

fn Parts(text: string, separator: string) uint {
    let mut digest: uint := 0
    for part in text.Split(separator) {
        digest = digest * 11 + part.Len + 1
    }
    return digest
}

fn Range(text: string, start: uint, end: uint, expected: string) bool {
    let view := text[start..<end]
    if view.Len != end - start || view.SizeOf != expected.SizeOf {
        return false
    }
    for index in 0u..<expected.SizeOf {
        if view.ByteAt(index) != expected.ByteAt(index) {
            return false
        }
    }
    return true
}

` + checks.String() + `    return 0
}

fn main() int {
    let mut failed := 0
` + calls.String() + `    return 0
}
`
	path := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runNativeProgram(t, path); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() <= 101 {
			for index := exit.ExitCode() - 1; index < len(cases); index += 101 {
				t.Errorf("failing case may be %s", cases[index])
			}
			return
		}
		t.Fatal(err)
	}
}

// partDigest folds the rune lengths of the parts, in order.
// Rules: rules/library/core-library.md — § 5.
func partDigest(parts []string) uint64 {
	digest := uint64(0)
	for _, part := range parts {
		digest = digest*11 + uint64(utf8.RuneCountInString(part)) + 1
	}
	return digest
}

// ByteAt and CharAt read the same byte for ASCII, NUL, lead and continuation
// bytes, and both reach the panic endpoint at and past SizeOf.
// Rules: rules/library/core-library.md — § 5; rules/compiler/compiler_known_members.md — § 71.
func TestCoreStringByteAccessBounds(t *testing.T) {
	program := func(body string) string {
		path := filepath.Join(t.TempDir(), "main.sec")
		if err := os.WriteFile(path, []byte("module main\n\nfn main() int {\n    let text := \"a\\0Ω😀\"\n"+body+"    return 0\n}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var equal strings.Builder
	for index, value := range []byte("a\x00Ω😀") {
		fmt.Fprintf(&equal, "    if text.ByteAt(%d) != %d || text.CharAt(%d) != char(%d) {\n        return %d\n    }\n", index, value, index, value, index+1)
	}
	if err := runNativeProgram(t, program(equal.String())); err != nil {
		t.Errorf("byte equality: %v (the status is the index + 1)", err)
	}
	for _, member := range []string{"ByteAt", "CharAt"} {
		for _, index := range []string{"text.SizeOf", "text.SizeOf + 7"} {
			err := runNativeProgram(t, program("    discard text."+member+"("+index+")\n"))
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() >= 0 && exit.ExitCode() <= 1 {
				t.Errorf("%s(%s): %v, want the panic endpoint", member, index, err)
			}
		}
	}
}
