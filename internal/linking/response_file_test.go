package linking

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestGNUResponseEncoding fixes byte-preserving transport for empty arguments,
// quoting, trailing backslashes, whitespace and Unicode without shell syntax.
// Rules: rules/compiler/linking.md — §58.
func TestGNUResponseEncoding(t *testing.T) {
	for _, test := range []struct{ argument, encoded string }{
		{"", "\"\"\n"},
		{"plain", "\"plain\"\n"},
		{"a b\tc\nd\re", "\"a b\tc\nd\re\"\n"},
		{"a\\", "\"a\\\\\"\n"},
		{"a\"b'c", "\"a\\\"b'c\"\n"},
		{"åβ字", "\"åβ字\"\n"},
	} {
		actual, err := encodeGNUResponse([]string{test.argument})
		if err != nil || actual != test.encoded {
			t.Fatalf("argument %q: got %q, want %q: %v", test.argument, actual, test.encoded, err)
		}
	}
	if actual, err := encodeGNUResponse([]string{"valid", "bad\x00argument"}); err == nil || actual != "" {
		t.Fatal("NUL was silently serialized", actual, err)
	}
}

// TestDriverArgumentTransport preserves canonical inputs and deterministic file
// content, keeping ephemeral paths private and outside the semantic arguments.
// Existing @ operands retain their original direct-driver expansion context.
// Rules: rules/compiler/linking.md — §§58-60,64.1.
func TestDriverArgumentTransport(t *testing.T) {
	directory := t.TempDir()
	arguments := []string{"", "input with spaces.o", "-Wl,option", "quoted\"slash\\", "-o", "output file"}
	before := append([]string(nil), arguments...)
	encoded, err := encodeGNUResponse(arguments)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		actual, cleanup, err := prepareDriverArguments(arguments, GNUResponseFile, directory)
		if err != nil || len(actual) != 1 || !strings.HasPrefix(actual[0], "@") {
			t.Fatal(actual, err)
		}
		path := strings.TrimPrefix(actual[0], "@")
		content, readErr := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if readErr != nil || statErr != nil || string(content) != encoded || filepath.Dir(path) != directory {
			t.Fatal(string(content), readErr, statErr)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("response file is not private", info.Mode())
		}
		cleanup()
		cleanup()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("response transport leaked", err)
		}
	}
	if !reflect.DeepEqual(arguments, before) {
		t.Fatal("transport changed canonical arguments")
	}
	for _, style := range []ResponseFileStyle{"", GNUResponseFile} {
		input := []string{"@existing response file", "-o", "output"}
		actual, cleanup, err := prepareDriverArguments(input, style, directory)
		cleanup()
		if err != nil || !reflect.DeepEqual(actual, input) {
			t.Fatal("nested response expansion context changed", actual, err)
		}
	}
	for _, test := range []struct {
		style ResponseFileStyle
		dir   string
		args  []string
	}{
		{"unknown", directory, arguments},
		{GNUResponseFile, filepath.Join(directory, "absent"), arguments},
		{GNUResponseFile, directory, []string{"bad\x00argument"}},
	} {
		actual, cleanup, err := prepareDriverArguments(test.args, test.style, test.dir)
		cleanup()
		if err == nil || actual != nil {
			t.Fatal("invalid transport accepted", actual, err)
		}
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatal("transport failure leaked files", entries, err)
	}
}

// TestLinkDriverResponseClang uses the real GNU-compatible Clang tokenizer,
// avoiding a test parser that simply mirrors our encoder. Direct argv and GNU
// response transport must produce identical object bytes and working linked
// executables for the same C fixture, and preserve failure classification,
// prior outputs and staging cleanup.
// This validates invocation transport, not Sec compilation or target support.
// Rules: rules/compiler/linking.md — §§58,64.
func TestLinkDriverResponseClang(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture selects GNU response syntax and Unix filename characters")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed for real response tokenizer acceptance")
	}
	directory := filepath.Join(t.TempDir(), "quoted 'directory with spaces")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(directory, "input '\"\\ å\n.c")
	if err := os.WriteFile(source, []byte("const char payload[] = TEXT;\nint main(void) { return payload[0] == 'h' ? 0 : 1; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	base := []string{"-c", "-O0", `-DTEXT="hello 'quoted' \\ backslash"`, source}
	for _, mode := range []string{"success", "linked-executable", "failure", "no-output", "cancel", "unknown-style", "nul"} {
		t.Run(mode, func(t *testing.T) {
			var direct []byte
			for _, style := range []ResponseFileStyle{"", GNUResponseFile} {
				output := filepath.Join(directory, "output 'with spaces "+string(style)+".o")
				previous := []byte("previous artifact")
				if err := os.WriteFile(output, previous, 0600); err != nil {
					t.Fatal(err)
				}
				arguments := append([]string(nil), base...)
				ctx := context.Background()
				want := FailureClass("")
				selectedStyle := style
				switch mode {
				case "linked-executable":
					arguments = arguments[1:] // remove -c; exercise the real linker
				case "failure":
					arguments = append(arguments, "--sec-test-invalid-driver-option")
					want = LinkResolutionFailure
				case "no-output":
					arguments = append(arguments, "-fsyntax-only")
					want = ArtifactVerificationFailure
				case "cancel":
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
					want = ToolchainInvocationFailure
				case "unknown-style":
					selectedStyle = "unsupported"
					want = ToolchainInvocationFailure
				case "nul":
					arguments = append(arguments, "bad\x00argument")
					want = ToolchainInvocationFailure
				}
				before := append([]string(nil), arguments...)
				err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "synthetic-driver-fixture", Output: output, Arguments: arguments, ResponseFile: selectedStyle})
				data, readErr := os.ReadFile(output)
				if readErr != nil || !reflect.DeepEqual(arguments, before) {
					t.Fatal("output missing or producer arguments modified", readErr)
				}
				if want == "" {
					if err != nil || len(data) == 0 || bytes.Equal(data, previous) {
						t.Fatal("Clang transport failed", style, err)
					}
					if mode == "linked-executable" {
						if err := exec.Command(output).Run(); err != nil {
							t.Fatal("transport changed linked executable behavior", style, err)
						}
					} else if style == "" {
						direct = data
					} else if !bytes.Equal(data, direct) {
						t.Fatal("response transport changed emitted object bytes")
					}
				} else {
					var failure *Failure
					if !errors.As(err, &failure) || failure.Class != want || !bytes.Equal(data, previous) {
						t.Fatal("classification or prior artifact changed", style, err)
					}
				}
				entries, err := os.ReadDir(directory)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".sec-link-") {
						t.Fatal("response/staged-output leak", entry.Name())
					}
				}
			}
		})
	}
}
