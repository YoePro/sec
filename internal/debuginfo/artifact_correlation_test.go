package debuginfo_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	d "sec/internal/debuginfo"
)

// Exact byte identity and the expected producer contract, not filename/path or
// partial metadata, determine whether a generated image accepts its companion.
// Rules: rules/compiler/debug_information.md §§50,57,59.
func TestArtifactCorrelationExactPair(t *testing.T) {
	const context = "target-A/ABI-A/debug-schema-A"
	image, debug := []byte("final generated image"), []byte("final debug payload")
	record, err := d.CorrelateFinalArtifacts(context, bytes.NewReader(image), bytes.NewReader(debug))
	if err != nil {
		t.Fatal(err)
	}
	if err := record.VerifyFinalArtifacts(context, bytes.NewReader(image), bytes.NewReader(debug)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, context, image, debug string
		want                        error
	}{
		{"wrong target/ABI/schema", "target-B/ABI-A/debug-schema-A", string(image), string(debug), d.ErrArtifactContextMismatch},
		{"different final image", context, "another generated image", string(debug), d.ErrGeneratedImageMismatch},
		{"late transform", context, string(image) + " post-LTO", string(debug), d.ErrGeneratedImageMismatch},
		{"wrong companion", context, string(image), "another debug payload", d.ErrDebugCompanionMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := record.VerifyFinalArtifacts(tc.context, strings.NewReader(tc.image), strings.NewReader(tc.debug))
			if !errors.Is(err, tc.want) {
				t.Fatal(err, tc.want)
			}
		})
	}
	// Content is not retained by reference after streaming it into the record.
	image[0] = 'X'
	debug[0] = 'X'
	if err := record.VerifyFinalArtifacts(context, strings.NewReader("final generated image"), strings.NewReader("final debug payload")); err != nil {
		t.Fatal(err)
	}
	// Read chunking does not change deterministic content identity.
	other, err := d.CorrelateFinalArtifacts(context, iotest.OneByteReader(strings.NewReader("final generated image")), iotest.OneByteReader(strings.NewReader("final debug payload")))
	if err != nil || other != record {
		t.Fatal(other, err)
	}
}

// A moved identical artifact still matches; overwriting the very same companion
// filename with stale data fails. Files are opaque here, not format/emitter tests.
// Rules: rules/compiler/debug_information.md §§50(1)–(5),59.
func TestArtifactCorrelationUsesFilesNotNames(t *testing.T) {
	dir := t.TempDir()
	imagePath, debugPath := filepath.Join(dir, "program.bin"), filepath.Join(dir, "program.debug")
	if err := os.WriteFile(imagePath, []byte("generated image bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(debugPath, []byte("debug bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	open := func(path string) *os.File {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { file.Close() })
		return file
	}
	imageFile, debugFile := open(imagePath), open(debugPath)
	record, err := d.CorrelateFinalArtifacts("context", imageFile, debugFile)
	imageFile.Close()
	debugFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(dir, "renamed.debug")
	if err := os.Rename(debugPath, moved); err != nil {
		t.Fatal(err)
	}
	imageFile, debugFile = open(imagePath), open(moved)
	err = record.VerifyFinalArtifacts("context", imageFile, debugFile)
	imageFile.Close()
	debugFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, []byte("stale debug bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := record.VerifyFinalArtifacts("context", open(imagePath), open(moved)); !errors.Is(err, d.ErrDebugCompanionMismatch) {
		t.Fatal(err)
	}
}

// The versioned metadata round trip is deterministic and transactional. Parsing
// a plausible record alone never asserts that candidate bytes actually match.
// Rules: rules/compiler/debug_information.md §§50(3)–(4),59.
func TestArtifactCorrelationMetadata(t *testing.T) {
	record, err := d.CorrelateFinalArtifacts("context", strings.NewReader("image"), strings.NewReader("debug"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := record.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	var restored d.ArtifactCorrelation
	if err := restored.UnmarshalText(text); err != nil || restored != record {
		t.Fatal(restored, err)
	}
	if err := restored.VerifyFinalArtifacts("context", strings.NewReader("image"), strings.NewReader("stale")); !errors.Is(err, d.ErrDebugCompanionMismatch) {
		t.Fatal(err)
	}
	jsonData, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var jsonRestored d.ArtifactCorrelation
	if err := json.Unmarshal(jsonData, &jsonRestored); err != nil || jsonRestored != record {
		t.Fatal(jsonRestored, err)
	}
	for _, bad := range []string{"null", `{}`, `[]`, `true`, `42`, `""`, `"unknown-version"`} {
		previous := jsonRestored
		if err := json.Unmarshal([]byte(bad), &jsonRestored); err == nil || jsonRestored != previous {
			t.Fatal("accepted missing/non-record JSON or changed installed identity", bad, err)
		}
	}
	parts := strings.Split(string(text), ":")
	for _, bad := range []string{
		"", "sha256:unknown", string(text) + ":extra", string(text) + "\n",
		strings.Replace(string(text), "sha256-v1", "sha256-v2", 1),
		strings.Replace(string(text), "sha256-v1", "sha512-v1", 1),
		parts[0] + ":" + strings.Repeat("g", 64) + ":" + parts[2] + ":" + parts[3],
		parts[0] + ":" + strings.ToUpper(parts[1]) + ":" + parts[2] + ":" + parts[3],
		parts[0] + ":" + parts[1] + ":short:" + parts[3],
		parts[0] + ":" + parts[1] + ":" + parts[2] + ":",
	} {
		previous := restored
		if err := restored.UnmarshalText([]byte(bad)); err == nil || restored != previous {
			t.Fatalf("accepted or partially installed %q: %v", bad, err)
		}
	}
	if _, err := (d.ArtifactCorrelation{}).MarshalText(); err == nil {
		t.Fatal("serialized unavailable correlation")
	}
	if err := (d.ArtifactCorrelation{}).VerifyFinalArtifacts("context", strings.NewReader("image"), strings.NewReader("debug")); err == nil {
		t.Fatal("unknown identity certified pair")
	}
}

// Missing inputs and late read failures publish no partial positive evidence;
// verification also preserves the underlying I/O error for driver diagnostics.
// Rules: rules/compiler/debug_information.md §§50(3)–(4),57(3).
func TestArtifactCorrelationReadFailures(t *testing.T) {
	broken := errors.New("artifact read failed")
	for _, tc := range []struct {
		name, context string
		image, debug  func() io.Reader
		cause         error
	}{
		{"missing context", "", func() io.Reader { return strings.NewReader("image") }, func() io.Reader { return strings.NewReader("debug") }, nil},
		{"no image", "context", func() io.Reader { return nil }, func() io.Reader { return strings.NewReader("debug") }, nil},
		{"no companion", "context", func() io.Reader { return strings.NewReader("image") }, func() io.Reader { return nil }, nil},
		{"empty image", "context", func() io.Reader { return strings.NewReader("") }, func() io.Reader { return strings.NewReader("debug") }, nil},
		{"empty companion", "context", func() io.Reader { return strings.NewReader("image") }, func() io.Reader { return strings.NewReader("") }, nil},
		{"late image failure", "context", func() io.Reader { return io.MultiReader(strings.NewReader("prefix"), iotest.ErrReader(broken)) }, func() io.Reader { return strings.NewReader("debug") }, broken},
		{"late companion failure", "context", func() io.Reader { return strings.NewReader("image") }, func() io.Reader { return io.MultiReader(strings.NewReader("prefix"), iotest.ErrReader(broken)) }, broken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, err := d.CorrelateFinalArtifacts(tc.context, tc.image(), tc.debug())
			if err == nil || record != (d.ArtifactCorrelation{}) || (tc.cause != nil && !errors.Is(err, tc.cause)) {
				t.Fatal(record, err)
			}
			valid, err := d.CorrelateFinalArtifacts("context", strings.NewReader("image"), strings.NewReader("debug"))
			if err != nil {
				t.Fatal(err)
			}
			if err := valid.VerifyFinalArtifacts(tc.context, tc.image(), tc.debug()); err == nil || (tc.cause != nil && !errors.Is(err, tc.cause)) {
				t.Fatal(err)
			}
		})
	}
}
