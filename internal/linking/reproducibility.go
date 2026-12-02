package linking

import (
	"fmt"
	"path/filepath"
	"strings"
)

type LinkReproducibilityCapability string
type LinkReproducibilityStrategy string
type LinkBuildMode string

const (
	LinkReproducibilityUnknown     LinkReproducibilityCapability = ""
	LinkReproducibilityUnsupported LinkReproducibilityCapability = "unsupported"
	LinkReproducibilitySupported   LinkReproducibilityCapability = "supported"
	GNUContentBuildID              LinkReproducibilityStrategy   = "gnu-content-build-id"
	CanonicalLinkBuild             LinkBuildMode                 = "canonical"
	ExplicitToolDefaults           LinkBuildMode                 = "tool-defaults"
)

// LinkReproducibilityFacts separates target-owned reproducible-output capability
// from an explicit build-mode override. Tool is the resolved driver path;
// Toolchain and Environment retain the qualifying producer identities. These
// transport facts do not enter Sec semantic or native symbol identity. A
// strategy controls its stated facility, not every possible artifact byte.
// Rules: rules/compiler/linking.md — §§4,52-53,59-62,65.
type LinkReproducibilityFacts struct {
	Environment, Target, Toolchain, Tool string
	Capability                           LinkReproducibilityCapability
	Strategy                             LinkReproducibilityStrategy
	Mode                                 LinkBuildMode
	OverrideOrigin                       string
}

// LinkReproducibilityPolicy freezes explicit selected-toolchain facts. Its zero
// value is unresolved; tool names and host defaults never imply support.
// Rules: rules/compiler/linking.md — §§4,52-53,61.
type LinkReproducibilityPolicy struct {
	issued bool
	facts  LinkReproducibilityFacts
}

// NewLinkReproducibilityPolicy validates explicit scope, supported strategy and
// build-mode provenance. Normal builds use declared support; unknown/unsupported
// toolchains retain their metadata without acquiring a byte-identity guarantee.
// An opt-out must be an explicit mode with an owning build-origin identity.
// Rules: rules/compiler/linking.md — §§52-53,61,65.
func NewLinkReproducibilityPolicy(facts LinkReproducibilityFacts) (LinkReproducibilityPolicy, error) {
	if facts.Environment == "" || facts.Target == "" || facts.Toolchain == "" || !filepath.IsAbs(facts.Tool) || strings.IndexByte(facts.Tool, 0) >= 0 {
		return LinkReproducibilityPolicy{}, fmt.Errorf("reproducible-output policy requires resolved environment, target, toolchain and absolute driver path")
	}
	if facts.Mode == "" {
		facts.Mode = CanonicalLinkBuild
	}
	if facts.Mode != CanonicalLinkBuild && facts.Mode != ExplicitToolDefaults || facts.Mode == ExplicitToolDefaults && facts.OverrideOrigin == "" || facts.Mode == CanonicalLinkBuild && facts.OverrideOrigin != "" {
		return LinkReproducibilityPolicy{}, fmt.Errorf("reproducible-output override requires an explicit build mode and its origin")
	}
	switch facts.Capability {
	case LinkReproducibilitySupported:
		if facts.Strategy != GNUContentBuildID {
			return LinkReproducibilityPolicy{}, fmt.Errorf("supported reproducible output requires an implemented explicit strategy")
		}
	case LinkReproducibilityUnknown, LinkReproducibilityUnsupported:
		if facts.Strategy != "" {
			return LinkReproducibilityPolicy{}, fmt.Errorf("unknown/unsupported reproducible output cannot grant a concrete strategy")
		}
	default:
		return LinkReproducibilityPolicy{}, fmt.Errorf("unknown reproducible-output capability %q", facts.Capability)
	}
	facts.Tool = filepath.Clean(facts.Tool)
	return LinkReproducibilityPolicy{issued: true, facts: facts}, nil
}

// prepare applies only an explicitly qualified facility on the matching target
// and physical tool. The GNU strategy requests content-derived build IDs rather
// than random metadata. Explicit tool-default mode preserves caller arguments.
// Known raw build-ID overrides and opaque response operands cannot bypass an
// active canonical strategy; general raw-option legality remains a separate
// LinkPlan responsibility. No output timestamp/build ID becomes a Sec identity.
// Rules: rules/compiler/linking.md — §§4,57-58,61-62.
func (policy LinkReproducibilityPolicy) prepare(environment, tool, target string, arguments []string) ([]string, LinkReproducibilityFacts, error) {
	if !policy.issued || policy.facts.Environment != environment || policy.facts.Tool != tool || policy.facts.Target != target {
		return nil, LinkReproducibilityFacts{}, fmt.Errorf("reproducible-output policy requires the selected environment, target and driver")
	}
	result := append([]string(nil), arguments...)
	if policy.facts.Capability == LinkReproducibilitySupported && policy.facts.Mode == CanonicalLinkBuild {
		for _, argument := range arguments {
			parts := []string{strings.TrimPrefix(argument, "-Xlinker=")}
			if strings.HasPrefix(argument, "-Wl,") {
				parts = strings.Split(strings.TrimPrefix(argument, "-Wl,"), ",")
			}
			for _, part := range parts {
				if part == "--build-id" || strings.HasPrefix(part, "--build-id=") || strings.HasPrefix(part, "@") {
					return nil, LinkReproducibilityFacts{}, fmt.Errorf("canonical reproducible-output strategy cannot accept raw build-ID overrides or opaque response inputs")
				}
			}
		}
		result = append(result, "-Wl,--build-id=sha1")
	}
	return result, policy.facts, nil
}
