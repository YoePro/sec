package testsupport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ExternalToolEvidence records the exact executable bytes and successful version
// query. Logical identities never derive from machine-specific installation paths.
// A content digest also distinguishes local rebuilds with unchanged version text.
// Rules: rules/compiler/compiler_testing.md §§43,61.
type ExternalToolEvidence struct{ ID, Kind, Version, ExecutableSHA256 string }

// validateToolEvidence rejects incomplete identities and unsupported categories.
// Categories describe infrastructure, not Sec language capabilities.
// Rules: rules/compiler/compiler_testing.md §§53,61.
func validateToolEvidence(e ExternalToolEvidence) error {
	if strings.TrimSpace(e.ID) == "" || strings.TrimSpace(e.Version) == "" || !validContentDigest(e.ExecutableSHA256) {
		return fmt.Errorf("external tool needs logical identity, version and exact executable SHA-256")
	}
	switch e.Kind {
	case "llvm", "linker", "debugger", "emulator", "simulator", "hardware-probe", "execution-provider", "sanitizer", "analysis":
		return nil
	}
	return fmt.Errorf("unknown external tool category %q", e.Kind)
}

// validContentDigest recognizes the exact digest format used for reproducible
// tool/corpus identities; names such as latest are never immutable evidence.
// Rules: rules/compiler/compiler_testing.md §§53,61,69.
func validContentDigest(s string) bool {
	decoded, err := hex.DecodeString(s)
	return err == nil && len(decoded) == sha256.Size && s == strings.ToLower(s)
}

// CaptureExternalTool executes only an explicitly selected absolute tool with
// an explicit deadline, bounded output and no shell. A failed, empty, truncated
// or timed-out version query publishes no positive evidence. Hashes before and
// after the query reject ordinary executable replacement during measurement.
// Returned provenance contains no installation path. Callers record the result
// with actual executions; a version query does not certify target capabilities.
// Rules: rules/compiler/compiler_testing.md §§29,43,53–54,61.
func CaptureExternalTool(ctx context.Context, id, kind, tool string, versionArgs ...string) (ExternalToolEvidence, error) {
	empty := ExternalToolEvidence{}
	if ctx == nil || !filepath.IsAbs(tool) || len(versionArgs) == 0 || strings.TrimSpace(id) == "" {
		return empty, fmt.Errorf("external provenance needs context, explicit absolute tool, ID and version arguments")
	}
	if _, ok := ctx.Deadline(); !ok {
		return empty, fmt.Errorf("external version query requires a deadline")
	}
	before, err := digestExternalTool(ctx, tool)
	if err != nil {
		return empty, err
	}
	output := &verifierOutput{}
	command := exec.CommandContext(ctx, tool, versionArgs...)
	command.Stdout = output
	command.Stderr = output
	command.WaitDelay = time.Second
	if err := command.Run(); err != nil {
		return empty, fmt.Errorf("external version query failed: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if output.truncated {
		return empty, fmt.Errorf("external version output exceeds 64 KiB")
	}
	after, err := digestExternalTool(ctx, tool)
	if err != nil {
		return empty, err
	}
	if before != after {
		return empty, fmt.Errorf("external executable changed during version capture")
	}
	result := ExternalToolEvidence{ID: id, Kind: kind, Version: strings.TrimSpace(string(output.data)), ExecutableSHA256: before}
	if err := validateToolEvidence(result); err != nil {
		return empty, err
	}
	return result, nil
}

// digestExternalTool hashes bytes under the query's cancellation budget instead
// of using filenames, mtimes or a host toolchain guess as version evidence.
// Rules: rules/compiler/compiler_testing.md §§37,43,61.
func digestExternalTool(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() {
		return "", fmt.Errorf("external tool must be a regular file")
	}
	hash := sha256.New()
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		if n > 0 {
			_, _ = hash.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// CheckExternalTools detects drift between a recorded invocation and replay,
// independently of paths and entry order. An added, removed or rebuilt tool is
// configuration drift, never silently attributed to compiler nondeterminism.
// Rules: rules/compiler/compiler_testing.md §§19,43,61.
func CheckExternalTools(recorded, observed []ExternalToolEvidence) error {
	normalize := func(entries []ExternalToolEvidence) (map[string]ExternalToolEvidence, error) {
		if len(entries) == 0 {
			return nil, fmt.Errorf("external provenance is empty")
		}
		out := map[string]ExternalToolEvidence{}
		for _, e := range entries {
			if err := validateToolEvidence(e); err != nil {
				return nil, err
			}
			if _, exists := out[e.ID]; exists {
				return nil, fmt.Errorf("duplicate external tool identity %q", e.ID)
			}
			out[e.ID] = e
		}
		return out, nil
	}
	want, err := normalize(recorded)
	if err != nil {
		return err
	}
	got, err := normalize(observed)
	if err != nil {
		return err
	}
	if len(want) != len(got) {
		return fmt.Errorf("external tool set changed")
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if got[id] != want[id] {
			return fmt.Errorf("external tool identity/version drift for %q", id)
		}
	}
	return nil
}

// ExternalVersionCase binds a concrete matrix execution to its external versions.
// A varying tool uses dimension external-version/<logical ID> with its executable
// digest as value. Version text alone is insufficient for unversioned rebuilds.
// Rules: rules/compiler/compiler_testing.md §§44–45,52,61(3)–(4).
type ExternalVersionCase struct {
	CaseID     string
	Dimensions map[string]string
	Tools      []ExternalToolEvidence
}

// CheckExternalVersionMatrix requires intentional version differences to be
// inspectable matrix dimensions; unexplained drift cannot be pooled into one
// apparently nondeterministic compiler case. It does not expand the full matrix.
// Rules: rules/compiler/compiler_testing.md §§44–45,52,61.
func CheckExternalVersionMatrix(cases []ExternalVersionCase) error {
	if len(cases) == 0 {
		return fmt.Errorf("external version matrix is empty")
	}
	ids := map[string]bool{}
	variants := map[string]map[ExternalToolEvidence]bool{}
	for _, c := range cases {
		if strings.TrimSpace(c.CaseID) == "" || ids[c.CaseID] {
			return fmt.Errorf("external matrix needs unique execution IDs")
		}
		ids[c.CaseID] = true
		if err := CheckExternalTools(c.Tools, c.Tools); err != nil {
			return err
		}
		for _, tool := range c.Tools {
			for previous := range variants[tool.ID] {
				if previous.ExecutableSHA256 == tool.ExecutableSHA256 && previous != tool {
					return fmt.Errorf("conflicting version/category evidence for identical external executable %q", tool.ID)
				}
			}
			if variants[tool.ID] == nil {
				variants[tool.ID] = map[ExternalToolEvidence]bool{}
			}
			variants[tool.ID][tool] = true
		}
	}
	for _, c := range cases {
		byID := map[string]ExternalToolEvidence{}
		for _, tool := range c.Tools {
			byID[tool.ID] = tool
		}
		for key, value := range c.Dimensions {
			if strings.HasPrefix(key, "external-version/") {
				id := strings.TrimPrefix(key, "external-version/")
				tool, ok := byID[id]
				if !ok || value != tool.ExecutableSHA256 {
					return fmt.Errorf("external version dimension has absent/mismatched tool %q", id)
				}
			}
		}
		for _, tool := range c.Tools {
			if len(variants[tool.ID]) > 1 && c.Dimensions["external-version/"+tool.ID] != tool.ExecutableSHA256 {
				return fmt.Errorf("varying external tool %q needs an explicit version dimension", tool.ID)
			}
		}
	}
	return nil
}
