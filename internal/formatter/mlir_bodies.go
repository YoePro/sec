package formatter

import (
	"errors"
	"fmt"
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// FormatMLIRBodies replaces the text of every MLIR function body in valid Sec
// source by what tool makes of it. Sec owns no MLIR layout, so this runs only
// when the user names a tool. The result must still be one MLIR body, and
// nothing outside the bodies changes.
//
// Rules: rules/tooling/formatter.md — § 33
func FormatMLIRBodies(text string, tool func(body string) (string, error)) (string, error) {
	parsed := cst.Parse(text, "")
	if parsed.Malformed {
		return "", errors.New("the source is malformed")
	}
	var out strings.Builder
	var bodies []string
	for _, element := range parsed.Document.Elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.MLIR_BODY {
			out.WriteString(element.Text)
			continue
		}
		body, err := tool(element.Text)
		if err != nil {
			return "", fmt.Errorf("MLIR body at line %d: %w", element.Token.Line, err)
		}
		bodies = append(bodies, body)
		out.WriteString(body)
	}
	result := cst.Build(out.String(), "")
	for _, element := range result.Elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.MLIR_BODY {
			continue
		}
		if len(bodies) == 0 || bodies[0] != element.Text {
			return "", errors.New("the MLIR formatter returned text that is not one MLIR body")
		}
		bodies = bodies[1:]
	}
	if len(bodies) != 0 || len(result.Diagnostics) != 0 {
		return "", errors.New("the MLIR formatter returned text that is not one MLIR body")
	}
	return out.String(), nil
}
