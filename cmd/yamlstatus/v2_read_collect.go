package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
	"sec/internal/governance"
)

type v2ReadView struct {
	context v2ReadContext
	stats   Stats
	report  *governance.DetailedStatistics
}

// collectV2Read uses one validated immutable query for all count/selection/report
// consumers. Source ASTs serve only existing navigation/presentation adapters;
// neither their absent stored statuses nor a legacy YAML walk determines counts.
// Contract: governance/governance-schema-v2.md §§2.2,6,9.
func collectV2Read(dir string, options v2ReadOptions, scope governance.StatisticsScope) (v2ReadView, error) {
	filter := governance.VersionFilter{}
	if options.target != "" && options.through != "" {
		return v2ReadView{}, fmt.Errorf("-target and -through are mutually exclusive")
	}
	if options.target != "" || options.through != "" {
		text := options.target
		filter.Mode = governance.ExactVersion
		if text == "" {
			text = options.through
			filter.Mode = governance.CumulativeVersions
		}
		version, err := governance.ParseVersion(text)
		if err != nil {
			return v2ReadView{}, err
		}
		filter.Version = &version
	}
	discovery, err := governance.DiscoverV2Workspace(context.Background(), dir)
	if err != nil {
		return v2ReadView{}, err
	}
	query, err := governance.FilterWorkspaceVersions(context.Background(), discovery, filter)
	if err != nil {
		return v2ReadView{}, err
	}
	detailed, err := query.DetailedStatistics(context.Background(), scope)
	if err != nil {
		return v2ReadView{}, err
	}
	report := detailed.Snapshot()
	view := v2ReadView{report: detailed, context: v2ReadContext{GovernanceSchemaVersion: governance.SchemaV2, Coverage: detailed.Coverage(), Scope: report.Scope, Filter: report.Filter}, stats: Stats{StatusCounts: map[string]int{}, FieldCounts: map[string]int{}}}
	summary := report.Totals.Selected
	view.stats.Files = summary.Files
	view.stats.TotalObjects = summary.Integrations.Total
	view.stats.TotalImplemented = summary.Points.Implemented.Count
	view.stats.TotalRemaining = summary.Points.Remaining.Count
	view.stats.TotalPartial = summary.Points.Partial.Count
	view.stats.StatusCounts["implemented"] = summary.Integrations.Implemented
	view.stats.StatusCounts["partial"] = summary.Integrations.Partial
	view.stats.StatusCounts["planned"] = summary.Integrations.Planned
	byFile := map[string]governance.FileStatistics{}
	for _, file := range report.Files {
		byFile[file.File] = file
		view.stats.FileChecklists = append(view.stats.FileChecklists, fileChecklistCounts{File: file.File, Implemented: file.Summary.Points.Implemented.Count, Partial: file.Summary.Points.Partial.Count, Remaining: file.Summary.Points.Remaining.Count, Library: file.ImplementationScope == governance.LibraryScope})
		if file.ImplementationScope == governance.LibraryScope {
			view.stats.LibraryFiles = append(view.stats.LibraryFiles, file.File)
		}
	}
	for _, source := range discovery.Snapshot().Fragments {
		file, include := byFile[source.Registration.Path]
		if !include {
			continue
		}
		syntax, err := governance.ParseYAML(source.Registration.Path, source.Source)
		if err != nil {
			return v2ReadView{}, err
		}
		normalizeV2PresentationDates(syntax.Root)
		for i, node := range mappingValue(syntax.Root, "integrations").Content {
			detail := file.Integrations[i]
			allowed := map[string]bool{}
			for _, point := range detail.ActivePoints {
				allowed[point.ID] = true
			}
			for _, name := range []string{"implemented", "partial", "remaining"} {
				list := mappingValue(node, name)
				selected := []*yaml.Node{}
				for _, point := range list.Content {
					if allowed[mappingValue(point, "id").Value] {
						selected = append(selected, point)
					}
				}
				list.Content = selected
			}
			var item Item
			if err := node.Decode(&item); err != nil {
				return v2ReadView{}, err
			}
			for name := range item.Extra {
				view.stats.FieldCounts[name]++
			}
			item.Status = string(detail.Status)
			view.stats.Entries = append(view.stats.Entries, Entry{Item: item, File: source.Registration.Path, Node: node})
		}
	}
	return view, nil
}

func normalizeV2PresentationDates(node *yaml.Node) {
	if node.ShortTag() == "!!timestamp" {
		node.Tag = "!!str"
		node.Style = yaml.DoubleQuotedStyle
	}
	for _, child := range node.Content {
		normalizeV2PresentationDates(child)
	}
}

func (view v2ReadView) snapshot() (countSnapshot, error) {
	result := countSnapshot{SchemaVersion: 2, Entries: []countEntry{}, Context: &view.context}
	libraries := map[string]bool{}
	for _, file := range view.stats.LibraryFiles {
		libraries[file] = true
	}
	for _, entry := range view.stats.Entries {
		scope := "compiler"
		if libraries[entry.File] {
			scope = "library"
		}
		result.Entries = append(result.Entries, countEntry{ID: entry.Item.ID, File: entry.File, Scope: scope, Status: entry.Item.Status, Counts: checklistCounts{Implemented: len(entry.Item.Implemented), Partial: len(entry.Item.Partial), Remaining: len(entry.Item.Remaining)}})
	}
	sort.Slice(result.Entries, func(i, j int) bool { return result.Entries[i].ID < result.Entries[j].ID })
	return result, validateCountSnapshot(result)
}

func filterV2Entries(dir, file string, view v2ReadView) ([]Entry, error) {
	if file == "" {
		return view.stats.Entries, nil
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	input := file
	if !filepath.IsAbs(input) {
		direct, _ := filepath.Abs(input)
		relative, relErr := filepath.Rel(root, direct)
		if relErr == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			input = direct
		} else {
			input = filepath.Join(root, file)
		}
	}
	relative, err := filepath.Rel(root, input)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("v2 file selector must be inside the registered ledger")
	}
	ext := strings.ToLower(filepath.Ext(relative))
	if ext != ".yaml" && ext != ".yml" {
		return nil, fmt.Errorf("v2 file selector must name a YAML fragment")
	}
	relative = filepath.ToSlash(relative)
	registered := false
	for _, row := range view.stats.FileChecklists {
		if row.File == relative {
			registered = true
			break
		}
	}
	if !registered {
		return nil, fmt.Errorf("fragment %q is not registered in the selected scope", relative)
	}
	result := []Entry{}
	for _, entry := range view.stats.Entries {
		if entry.File == relative {
			result = append(result, entry)
		}
	}
	return result, nil
}
