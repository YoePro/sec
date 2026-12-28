package governance

import (
	"fmt"
	"path"

	"gopkg.in/yaml.v3"
)

// editDocuments edits only the chosen counter and inserts the generated minimal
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
	added := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		text("id"), text(plan.preview.ID.String()), text("description"), text(plan.request.Description), text("created"), {Kind: yaml.ScalarNode, Tag: "!!str", Value: plan.preview.Created.String(), Style: yaml.DoubleQuotedStyle},
	}}
	position := plan.request.Position
	if position == 0 {
		position = len(remaining.Content) + 1
	}
	if position < 1 || position > len(remaining.Content)+1 {
		return nil, fmt.Errorf("allocation position %d is out of range", position)
	}
	remaining.Content = append(remaining.Content, nil)
	copy(remaining.Content[position:], remaining.Content[position-1:])
	remaining.Content[position-1] = added
	if plan.request.Priority != nil {
		setPointText(added, "priority", string(*plan.request.Priority), false)
	}
	if plan.request.Expectation != nil {
		setPointText(added, "expectation", *plan.request.Expectation, false)
	}
	remaining.Style = 0
	indexData, err := encodeYAMLDocument(index.Root)
	if err != nil {
		return nil, err
	}
	fragmentData, err := encodeYAMLDocument(fragment.Root)
	if err != nil {
		return nil, err
	}
	return []WorkspaceChange{{Path: path.Join(plan.ledgerName, "index.yaml"), Data: indexData}, {Path: path.Join(plan.ledgerName, plan.request.Fragment), Data: fragmentData}}, nil
}
