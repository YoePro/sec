package governance

import (
	"bytes"
	"fmt"
	"path"

	"gopkg.in/yaml.v3"
)

// editDocuments edits only the chosen counter and appends the generated minimal
// point to the owning remaining list. Closed-model preservation is rechecked on
// the complete staged and installed candidates, not assumed from serialization.
// Contract: governance/governance-schema-v2.md §§2.1,4.2–4.3,10.
func (plan *pointAllocationPlan) editDocuments() ([]WorkspaceChange, error) {
	index, err := ParseYAML("index.yaml", plan.before.data.IndexSource)
	if err != nil {
		return nil, err
	}
	registrations := mappingNodeValue(index.Root, "fragments")
	for i, registration := range plan.before.data.Index.Fragments {
		counter := mappingNodeValue(registrations.Content[i], "next_point_id")
		// The decoder permits exact untagged integers larger than YAML's machine
		// resolver range. Re-emit them as integers, never quoted strings or floats.
		counter.Tag, counter.Value, counter.Style = "!!int", registration.NextPointID.String(), 0
		if registration.Path == plan.request.Fragment {
			counter.Value = plan.preview.NextCounter.String()
		}
	}
	var source []byte
	for _, fragment := range plan.before.data.Fragments {
		if fragment.Registration.Path == plan.request.Fragment {
			source = fragment.Source
			break
		}
	}
	fragment, err := ParseYAML(plan.request.Fragment, source)
	if err != nil {
		return nil, err
	}
	var remaining *yaml.Node
	for _, integration := range mappingNodeValue(fragment.Root, "integrations").Content {
		if mappingNodeValue(integration, "id").Value == plan.request.IntegrationID {
			remaining = mappingNodeValue(integration, "remaining")
			break
		}
	}
	if remaining == nil {
		return nil, fmt.Errorf("owning remaining list missing")
	}
	text := func(value string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value} }
	remaining.Content = append(remaining.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		text("id"), text(plan.preview.ID.String()), text("description"), text(plan.request.Description), text("created"), {Kind: yaml.ScalarNode, Tag: "!!str", Value: plan.preview.Created.String(), Style: yaml.DoubleQuotedStyle},
	}})
	remaining.Style = 0
	indexData, err := encodeAllocationDocument(index.Root)
	if err != nil {
		return nil, err
	}
	fragmentData, err := encodeAllocationDocument(fragment.Root)
	if err != nil {
		return nil, err
	}
	return []WorkspaceChange{{Path: path.Join(plan.ledgerName, "index.yaml"), Data: indexData}, {Path: path.Join(plan.ledgerName, plan.request.Fragment), Data: fragmentData}}, nil
}

func encodeAllocationDocument(root *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
