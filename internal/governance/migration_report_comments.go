package governance

import "gopkg.in/yaml.v3"

// Comments are explicitly inventoried as source trivia. Equal text in the
// candidate is reported as retained text, not proof of unchanged attachment or
// owner acceptance of substantive information that existed only in a comment.
// Contract: governance/governance-schema-v2.md §§2.1,11.1,12.
func migrationReportComments(file string, root *yaml.Node, after *SyntaxDocument) []MigrationReportComment {
	var rows []MigrationReportComment
	var visit func(*yaml.Node, string, string)
	visit = func(node *yaml.Node, pointer, prefix string) {
		for _, comment := range []struct{ position, text string }{{"head", node.HeadComment}, {"line", node.LineComment}, {"foot", node.FootComment}} {
			if comment.text != "" {
				rows = append(rows, MigrationReportComment{File: file, Pointer: pointer, Line: node.Line, Position: prefix + comment.position, Text: comment.text, Disposition: "not-compared"})
			}
		}
		if node.Kind == yaml.MappingNode {
			for i := 0; i < len(node.Content); i += 2 {
				child := migrationReportPointer(pointer, node.Content[i].Value)
				visit(node.Content[i], child, "key-")
				visit(node.Content[i+1], child, "")
			}
		}
		if node.Kind == yaml.SequenceNode {
			for i, child := range node.Content {
				visit(child, migrationReportNumber(pointer, i), "")
			}
		}
	}
	visit(root, "", "")
	if after != nil {
		targets := migrationReportComments(file, after.Root, nil)
		available := map[string]int{}
		for _, comment := range targets {
			available[comment.Text]++
		}
		for i := range rows {
			rows[i].Disposition = "not-retained-trivia"
			if available[rows[i].Text] > 0 {
				available[rows[i].Text]--
				rows[i].Disposition = "text-retained"
			}
		}
	}
	return rows
}
