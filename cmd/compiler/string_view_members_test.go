package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

// The complete StringView surface and the string operations it shares its
// decoder with run natively on the 64-bit host and on a 32-bit plan, and an
// At reader outside its view reaches the panic endpoint on both.
// Rules: rules/library/core-library.md — § 5.8; rules/types/types.md — § 9.5;
// rules/control-flow/flowcontrol_for.md — § 19; rules/memory/layout.md — § 22.
func TestStringViewMembersRunOnBothWidths(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	exitCode := func(t *testing.T, err error) int {
		t.Helper()
		if err == nil {
			return 0
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return exit.ExitCode()
	}
	fixtures := map[string]int{"string_view_members": 42, "string_view_ranges": 42, "string_positions": 0, "string_search": 0, "string_view_text": 0}
	failures := map[string]string{"RuneAt": "view.RuneAt(uint(2))", "ByteAt": "view.ByteAt(uint(3))", "CharAt": "view.CharAt(uint(3))"}
	for _, width := range []struct {
		name string
		run  func(t *testing.T, source string) error
	}{
		{"64-bit", func(t *testing.T, source string) error { return runNativeProgram(t, source) }},
		{"32-bit", func(t *testing.T, source string) error {
			return runThirtyTwoBitProgram(t, thirtyTwoBitToolchain(t), source)
		}},
	} {
		t.Run(width.name, func(t *testing.T) {
			for name, want := range fixtures {
				// The freestanding 32-bit link has no allocator.
				if width.name == "32-bit" && name == "string_view_text" {
					continue
				}
				if got := exitCode(t, width.run(t, "../../testdata/build/native/"+name+".sec")); got != want {
					t.Errorf("%s: exit %d, want %d (another status names the failing case)", name, got, want)
				}
			}
			for name, expression := range failures {
				source := filepath.Join(t.TempDir(), name+".sec")
				program := "module main\n\nfn main() int {\n    let text := \"aΩbc\"\n    let view := text[1..<3]\n    discard " + expression + "\n    return 0\n}\n"
				if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
					t.Fatal(err)
				}
				if got := exitCode(t, width.run(t, source)); got >= 0 && got <= 1 {
					t.Errorf("%s outside the view exits %d, want the panic endpoint", name, got)
				}
			}
		})
	}
}
