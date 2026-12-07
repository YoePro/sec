package testsupport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// CorpusRole is a selection property, not a normative source-language example
// classification. A regression may also participate in its ordinary feature suite.
// Rules: rules/compiler/compiler_testing.md §§64,68–70.
type CorpusRole string

const (
	CorpusConformance CorpusRole = "conformance"
	CorpusRegression  CorpusRole = "regression"
	CorpusGenerated   CorpusRole = "generated-property"
	CorpusExploration CorpusRole = "fuzz-exploration"
	CorpusExternal    CorpusRole = "external"
)

// ExternalCorpus pins imported evidence and its license/storage authority.
// Moving inputs are compatibility probes, never pinned conformance evidence.
// Rules: rules/compiler/compiler_testing.md §§61,69.
type ExternalCorpus struct {
	Origin, Identity, License, StoragePolicy string
	Moving                                   bool
}

// CorpusCase separates source membership, stable fixture identity and independently
// authored current oracle. Generated/exploration inputs need no permanent fixture
// until a demonstrated defect is promoted. No source Sec files are relocated.
// Rules: rules/compiler/compiler_testing.md §§33,64,66,68–70.
type CorpusCase struct {
	ID, Input, Oracle string
	Roles             []CorpusRole
	Regression        *Regression
	External          *ExternalCorpus
}

// CorpusCatalog installs a detached, deterministic inventory; selectors cannot
// mutate membership or delete canonical regression evidence by pruning seeds.
// Rules: rules/compiler/compiler_testing.md §§64,68–70.
type CorpusCatalog struct{ cases []CorpusCase }

// NewCorpusCatalog validates every entry transactionally. Exploration inputs do
// not acquire normative status merely by being included in the catalog.
// Rules: rules/compiler/compiler_testing.md §§53,64,68–70.
func NewCorpusCatalog(entries []CorpusCase) (CorpusCatalog, error) {
	out := CorpusCatalog{}
	seen := map[string]bool{}
	for _, entry := range entries {
		if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Input) == "" || seen[entry.ID] || len(entry.Roles) == 0 {
			return CorpusCatalog{}, fmt.Errorf("corpus needs unique stable case IDs, input identity and explicit roles")
		}
		seen[entry.ID] = true
		roles := map[CorpusRole]bool{}
		for _, role := range entry.Roles {
			switch role {
			case CorpusConformance, CorpusRegression, CorpusGenerated, CorpusExploration, CorpusExternal:
			default:
				return CorpusCatalog{}, fmt.Errorf("unknown corpus role %q", role)
			}
			if roles[role] {
				return CorpusCatalog{}, fmt.Errorf("duplicate corpus role")
			}
			roles[role] = true
		}
		if roles[CorpusExploration] && (roles[CorpusConformance] || roles[CorpusRegression]) {
			return CorpusCatalog{}, fmt.Errorf("exploration input must be explicitly promoted before becoming curated evidence")
		}
		if (roles[CorpusConformance] || roles[CorpusRegression]) && strings.TrimSpace(entry.Oracle) == "" {
			return CorpusCatalog{}, fmt.Errorf("curated evidence needs a current canonical oracle")
		}
		if roles[CorpusRegression] != (entry.Regression != nil) {
			return CorpusCatalog{}, fmt.Errorf("regression role and provenance must agree")
		}
		if entry.Regression != nil {
			if err := entry.Regression.Validate(); err != nil {
				return CorpusCatalog{}, err
			}
			if entry.Regression.CaseID != entry.ID || entry.Regression.PreservedInput != entry.Input || entry.Regression.CurrentOracle != entry.Oracle {
				return CorpusCatalog{}, fmt.Errorf("regression identity, fixture and oracle must match corpus entry")
			}
		}
		if roles[CorpusExternal] != (entry.External != nil) {
			return CorpusCatalog{}, fmt.Errorf("external role and provenance must agree")
		}
		if e := entry.External; e != nil {
			for _, s := range []string{e.Origin, e.Identity, e.License, e.StoragePolicy} {
				if strings.TrimSpace(s) == "" {
					return CorpusCatalog{}, fmt.Errorf("external corpus needs origin, pinned identity/probe identity and license/storage authority")
				}
			}
			if !e.Moving && (!strings.HasPrefix(e.Identity, "sha256:") || !validContentDigest(strings.TrimPrefix(e.Identity, "sha256:"))) {
				return CorpusCatalog{}, fmt.Errorf("pinned external corpus needs an exact sha256 content identity")
			}
			if e.Moving && (roles[CorpusConformance] || roles[CorpusRegression]) {
				return CorpusCatalog{}, fmt.Errorf("moving external input is a compatibility probe, not pinned conformance/regression evidence")
			}
		}
		out.cases = append(out.cases, cloneCorpusCase(entry))
	}
	sort.Slice(out.cases, func(i, j int) bool { return out.cases[i].ID < out.cases[j].ID })
	return out, nil
}

// Select returns stable-ID-sorted detached cases matching any requested role.
// An empty selection means all cases; an unknown role fails rather than weakening
// an intended regression-only run to a silently empty successful suite.
// Rules: rules/compiler/compiler_testing.md §§39,53,64,68.
func (c CorpusCatalog) Select(roles ...CorpusRole) ([]CorpusCase, error) {
	for _, role := range roles {
		switch role {
		case CorpusConformance, CorpusRegression, CorpusGenerated, CorpusExploration, CorpusExternal:
		default:
			return nil, fmt.Errorf("unknown corpus selection role %q", role)
		}
	}
	out := []CorpusCase{}
	for _, entry := range c.cases {
		match := len(roles) == 0
		for _, r := range roles {
			match = match || slices.Contains(entry.Roles, r)
		}
		if match {
			out = append(out, cloneCorpusCase(entry))
		}
	}
	return out, nil
}

// Promote preserves a concrete demonstrated generated/exploration failure as an
// ordinary stable regression. The original seed remains independently selectable;
// pruning the exploration store cannot remove the promoted curated fixture.
// Rules: rules/compiler/compiler_testing.md §§33,63–64,68(3)–(5).
func (c CorpusCatalog) Promote(sourceID string, regression Regression, failureArtifact string) (CorpusCatalog, error) {
	if strings.TrimSpace(failureArtifact) == "" {
		return CorpusCatalog{}, fmt.Errorf("promotion needs a preserved concrete failure artifact")
	}
	if err := regression.Validate(); err != nil {
		return CorpusCatalog{}, err
	}
	var source *CorpusCase
	for _, entry := range c.cases {
		if entry.ID == sourceID {
			copy := entry
			source = &copy
		}
	}
	if source == nil || (!slices.Contains(source.Roles, CorpusGenerated) && !slices.Contains(source.Roles, CorpusExploration)) {
		return CorpusCatalog{}, fmt.Errorf("promotion needs an existing generated/exploration source")
	}
	if regression.OriginalInput != source.Input || regression.PreservedInput == source.Input {
		return CorpusCatalog{}, fmt.Errorf("promotion must retain original identity and preserve a separate permanent fixture")
	}
	// The failure artifact becomes explicit provenance, not an implicit claim that
	// merely being selected in the exploration corpus proves a defect.
	regression.BeforeFix += "\nPreserved failure artifact: " + failureArtifact
	if regression.BeforeFixUnavailable != "" {
		return CorpusCatalog{}, fmt.Errorf("promotion requires demonstrated discovery evidence")
	}
	entries := append([]CorpusCase{}, c.cases...)
	entries = append(entries, CorpusCase{ID: regression.CaseID, Input: regression.PreservedInput, Oracle: regression.CurrentOracle, Roles: []CorpusRole{CorpusConformance, CorpusRegression}, Regression: &regression})
	return NewCorpusCatalog(entries)
}

// cloneCorpusCase isolates installed records and every selection snapshot.
// Rules: rules/compiler/compiler_testing.md §§37,53,68.
func cloneCorpusCase(c CorpusCase) CorpusCase {
	c.Roles = slices.Clone(c.Roles)
	if c.Regression != nil {
		r := *c.Regression
		c.Regression = &r
	}
	if c.External != nil {
		e := *c.External
		c.External = &e
	}
	return c
}

// CheckExternalCorpusContent verifies imported bytes against their recorded pin.
// A moving probe cannot provide reproducible pinned conformance, and neither a
// filename nor a declared identity alone proves that the expected input was read.
// Rules: rules/compiler/compiler_testing.md §§53–54,69(2)–(5).
func CheckExternalCorpusContent(e ExternalCorpus, input []byte) error {
	if e.Moving {
		return fmt.Errorf("moving corpus is a compatibility probe, not pinned evidence")
	}
	if strings.TrimSpace(e.Origin) == "" || strings.TrimSpace(e.License) == "" || strings.TrimSpace(e.StoragePolicy) == "" || !strings.HasPrefix(e.Identity, "sha256:") || !validContentDigest(strings.TrimPrefix(e.Identity, "sha256:")) {
		return fmt.Errorf("incomplete pinned external corpus provenance")
	}
	digest := sha256.Sum256(input)
	if e.Identity != "sha256:"+hex.EncodeToString(digest[:]) {
		return fmt.Errorf("external corpus content differs from its recorded identity")
	}
	return nil
}
