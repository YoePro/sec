package governance

import "gopkg.in/yaml.v3"

const FragmentLocal Coverage = "fragment-local-only"

type FragmentSnapshot struct {
	Header       FragmentHeader
	Integrations []Integration
}

// Fragment retains locally validated typed data. Snapshot edits cannot mutate
// its identities or evidence; all work state is solely canonical list membership.
// It supplies no mutation API or promise about unseen files/registers.
// Contract: governance/governance-schema-v2.md §§2,4,5,9.
type Fragment struct {
	data       FragmentSnapshot
	identities fragmentIdentities
}

func (fragment *Fragment) Coverage() Coverage {
	if fragment == nil {
		return ""
	}
	return FragmentLocal
}

func (fragment *Fragment) Snapshot() FragmentSnapshot { return cloneRecord(fragment.data) }

// ParseV2Fragment validates every local integration, point and metadata record.
// Cross-file IDs, origin registration/counters, dependency graphs, decision/bug
// existence and new-evidence transition rules require their separate stages.
// Contract: governance/governance-schema-v2.md §§2–5,6.3,7,9.
func ParseV2Fragment(file string, source []byte, index *Index) (*Fragment, error) {
	doc, err := loadV2Fragment(file, source, index)
	if err != nil {
		return nil, err
	}
	header, err := parseV2FragmentHeader(doc, index)
	if err != nil {
		return nil, err
	}
	list := mappingNodeValue(doc.Syntax.Root, "integrations")
	integrations, err := decodeRecord[[]Integration](file, list, "integrations")
	if err != nil {
		return nil, err
	}
	facts := collectFragmentIdentities(file, list, integrations)
	identities := newIdentityAccumulator()
	if err := identities.add(facts); err != nil {
		return nil, err
	}
	if err := identities.checkAliases(); err != nil {
		return nil, err
	}
	return &Fragment{data: FragmentSnapshot{Header: *header, Integrations: integrations}, identities: facts}, nil
}

func mappingNodeValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
