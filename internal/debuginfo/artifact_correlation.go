package debuginfo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Mismatch errors distinguish incompatible build contracts, changed images and
// stale/wrong companions without accepting filenames as correlation evidence.
// Rules: rules/compiler/debug_information.md §50(1)–(5).
var (
	ErrArtifactContextMismatch = errors.New("debug artifact build context mismatch")
	ErrGeneratedImageMismatch  = errors.New("debug artifact generated image mismatch")
	ErrDebugCompanionMismatch  = errors.New("debug companion content mismatch")
)

// ArtifactCorrelation identifies a final generated image, its exact companion,
// and the producer-owned compatibility context (target/ABI/debug schema and
// other relevant resolved build facts). Context is supplied by the compiler;
// this service never reconstructs a CompilationPlan from paths or host state.
//
// This immutable content-correlation record is not a signature or proof that
// the producer emitted correct source mappings. Callers must finalize after
// linking/LTO/stripping and keep the record outside the hashed payloads to avoid
// a self-hash cycle. Physical embedding/build-ID encoding is format-owned work.
// Rules: rules/compiler/debug_information.md §§50,52,57,59.
type ArtifactCorrelation struct {
	context, image, companion [sha256.Size]byte
	known                     bool
}

// CorrelateFinalArtifacts streams both final artifacts without retaining their
// contents, filenames or timestamps. A failed read publishes no partial record.
// The versioned digest/text representation is internal toolchain metadata.
// Rules: rules/compiler/debug_information.md §§50(1)–(5),57(3),59(1)–(5).
func CorrelateFinalArtifacts(context string, image, companion io.Reader) (ArtifactCorrelation, error) {
	key, err := artifactContextIdentity(context)
	if err != nil {
		return ArtifactCorrelation{}, err
	}
	imageID, err := hashFinalArtifact(image, "generated image")
	if err != nil {
		return ArtifactCorrelation{}, err
	}
	companionID, err := hashFinalArtifact(companion, "debug companion")
	if err != nil {
		return ArtifactCorrelation{}, err
	}
	return ArtifactCorrelation{context: key, image: imageID, companion: companionID, known: true}, nil
}

// VerifyFinalArtifacts rejects missing records, changed contexts or mismatching
// exact payloads. Runtime load addresses/ASLR are not file identity; callers
// supply generated artifact bytes, not a relocated process-memory snapshot.
// Rules: rules/compiler/debug_information.md §§50,51(1)–(4),57(3).
func (correlation ArtifactCorrelation) VerifyFinalArtifacts(context string, image, companion io.Reader) error {
	if !correlation.known {
		return fmt.Errorf("debug artifact correlation is unavailable")
	}
	key, err := artifactContextIdentity(context)
	if err != nil {
		return err
	}
	if key != correlation.context {
		return ErrArtifactContextMismatch
	}
	imageID, err := hashFinalArtifact(image, "generated image")
	if err != nil {
		return err
	}
	if imageID != correlation.image {
		return ErrGeneratedImageMismatch
	}
	companionID, err := hashFinalArtifact(companion, "debug companion")
	if err != nil {
		return err
	}
	if companionID != correlation.companion {
		return ErrDebugCompanionMismatch
	}
	return nil
}

// MarshalText emits an exact, versioned algorithm-tagged correlation record.
// It contains no incidental build path or source text and cannot serialize a
// missing record as an apparently valid image/companion identity.
// Rules: rules/compiler/debug_information.md §§50,59.
func (correlation ArtifactCorrelation) MarshalText() ([]byte, error) {
	if !correlation.known {
		return nil, fmt.Errorf("debug artifact correlation is unavailable")
	}
	return []byte("sec-debug-pair-sha256-v1:" + hex.EncodeToString(correlation.context[:]) + ":" +
		hex.EncodeToString(correlation.image[:]) + ":" + hex.EncodeToString(correlation.companion[:])), nil
}

// UnmarshalText validates the complete metadata record before replacing an
// installed identity. Parsing does not establish a payload match: consumers
// must call VerifyFinalArtifacts with their expected context and actual files.
// Rules: rules/compiler/debug_information.md §§50(3)–(4),59.
func (correlation *ArtifactCorrelation) UnmarshalText(text []byte) error {
	if len(text) != len("sec-debug-pair-sha256-v1")+3+3*sha256.Size*2 {
		return fmt.Errorf("malformed debug artifact correlation record length")
	}
	parts := strings.Split(string(text), ":")
	if len(parts) != 4 || parts[0] != "sec-debug-pair-sha256-v1" {
		return fmt.Errorf("unsupported or malformed debug artifact correlation record")
	}
	var parsed ArtifactCorrelation
	for index, digest := range []*[sha256.Size]byte{&parsed.context, &parsed.image, &parsed.companion} {
		encoded := parts[index+1]
		if len(encoded) != sha256.Size*2 || encoded != strings.ToLower(encoded) {
			return fmt.Errorf("invalid canonical SHA-256 digest in debug artifact correlation")
		}
		bytes, err := hex.DecodeString(encoded)
		if err != nil {
			return fmt.Errorf("invalid debug artifact digest: %w", err)
		}
		copy(digest[:], bytes)
	}
	parsed.known = true
	*correlation = parsed
	return nil
}

// MarshalJSON reuses the canonical text record, without exposing private fields
// or serializing unavailable correlation as an empty metadata object.
// Rules: rules/compiler/debug_information.md §§50,59.
func (correlation ArtifactCorrelation) MarshalJSON() ([]byte, error) {
	text, err := correlation.MarshalText()
	if err != nil {
		return nil, err
	}
	return json.Marshal(string(text))
}

// UnmarshalJSON rejects null and non-record values before the transactional text
// parser runs; absent metadata must never silently retain an installed proof.
// Rules: rules/compiler/debug_information.md §50(3)–(4).
func (correlation *ArtifactCorrelation) UnmarshalJSON(data []byte) error {
	var text *string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	if text == nil {
		return fmt.Errorf("debug artifact correlation is unavailable")
	}
	return correlation.UnmarshalText([]byte(*text))
}

// artifactContextIdentity domain-separates the explicit producer-owned build
// context from payload bytes. Missing context never proves compatibility.
// Rules: rules/compiler/debug_information.md §§50(3),57(3),59(4)–(5).
func artifactContextIdentity(context string) ([sha256.Size]byte, error) {
	if strings.TrimSpace(context) == "" {
		return [sha256.Size]byte{}, fmt.Errorf("debug artifact compatibility context is unavailable")
	}
	return sha256.Sum256([]byte("sec-debug-context-v1\x00" + context)), nil
}

// hashFinalArtifact reads generated bytes, without path/filename-based identity,
// and rejects absent, unreadable or empty artifacts rather than silently hashing
// a missing file as an empty image. Underlying I/O errors remain inspectable.
// Rules: rules/compiler/debug_information.md §§50(1)–(4),57(3).
func hashFinalArtifact(reader io.Reader, label string) ([sha256.Size]byte, error) {
	if reader == nil {
		return [sha256.Size]byte{}, fmt.Errorf("%s is unavailable", label)
	}
	hash := sha256.New()
	count, err := io.Copy(hash, reader)
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("read %s: %w", label, err)
	}
	if count == 0 {
		return [sha256.Size]byte{}, fmt.Errorf("%s is empty", label)
	}
	var digest [sha256.Size]byte
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}
