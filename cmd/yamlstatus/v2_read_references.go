package main

import "fmt"

// findV2PathUses reuses the established source-location walker over the filtered
// canonical AST, including point refs, rather than inventing another ref model.
// Contract: governance/governance-schema-v2.md §§6.1,9.
func findV2PathUses(entries []Entry, query, root, id string) (PathUses, error) {
	report := PathUses{Path: normalizedReferencePath(query, root), References: []PathReference{}}
	owners := 0
	for _, entry := range entries {
		if id != "" && entry.Item.ID != id {
			continue
		}
		owners++
		refs, err := listedPathReferences(entry)
		if err != nil {
			return report, err
		}
		used := false
		for _, ref := range refs {
			if normalizedReferencePath(ref.Path, root) == report.Path {
				report.References = append(report.References, ref)
				used = true
			}
		}
		if used {
			report.Integrations++
		}
	}
	if id != "" && owners != 1 {
		return PathUses{}, fmt.Errorf("integration ID %q must have exactly one owner (found %d)", id, owners)
	}
	return report, nil
}
