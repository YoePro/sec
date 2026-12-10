package semantic

import (
	"fmt"
	"strings"
)

// formatMatchInitializationFacts shows the canonical Place and arm-local state
// and value blocks, so a dump cannot present empty as a fabricated union value.
// Rules: rules/control-flow/flowcontrol_match.md §§3,11,34;
// rules/compiler/semantic_ir.md §§23,69.
func formatMatchInitializationFacts(out *strings.Builder, matches []MatchRecord) {
	opened := false
	for _, match := range matches {
		if match.SubjectStorage == 0 {
			continue
		}
		if !opened {
			out.WriteString("    match_initialization {\n")
			opened = true
		}
		fmt.Fprintf(out, "      @%d subject-place=$%d type=!%d\n", match.ID, match.SubjectStorage, match.SubjectType)
		for _, arm := range match.Arms {
			fmt.Fprintf(out, "        arm %d %s", arm.SourceIndex, arm.PatternKind)
			if init := arm.Initialization; init != nil {
				fmt.Fprintf(out, " state-test=^%d", init.TestBlock)
				if arm.Subject != 0 {
					fmt.Fprintf(out, " value-block=^%d subject=%%%d", init.ValueBlock, arm.Subject)
				}
			}
			fmt.Fprintf(out, " body=^%d\n", arm.BodyBlock)
		}
	}
	if opened {
		out.WriteString("    }\n")
	}
}
