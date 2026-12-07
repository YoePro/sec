package diagnostics

import (
	"fmt"
	"strings"
)

// SourcePosition uses one-based Unicode-scalar coordinates, with exclusive ends.
// Rules: rules/tooling/diagnostics.md §9(1–4).
type SourcePosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// SourceSpan identifies the original source for a concrete diagnostic edit.
// Rules: rules/tooling/diagnostics.md §§9,11(2).
type SourceSpan struct {
	File  string         `json:"file"`
	Start SourcePosition `json:"start"`
	End   SourcePosition `json:"end"`
}

// DiagnosticMessage retains stable message identity, data and fallback text.
// Rules: rules/tooling/diagnostics.md §§10,11(2),16.
type DiagnosticMessage struct {
	Key       string            `json:"key"`
	Arguments map[string]string `json:"arguments"`
	Text      string            `json:"text"`
}

// FixApplicability records the producer's proof contract, not editor preference.
// Rules: rules/tooling/diagnostics.md §11(1–7).
type FixApplicability string

const (
	FixAutomatic    FixApplicability = "Automatic"
	FixExplicitSafe FixApplicability = "ExplicitSafe"
	FixSuggestion   FixApplicability = "Suggestion"
)

// TextEdit replaces an exclusive source span. Slice order is retained in transport.
// Rules: rules/tooling/diagnostics.md §11(2).
type TextEdit struct {
	Span        SourceSpan `json:"span"`
	Replacement string     `json:"replacement"`
}

// DiagnosticFix is compiler-owned advice. Applicability is asserted only by a
// producer with the corresponding proof; shape validation supplies no proof.
// Rules: rules/tooling/diagnostics.md §11(1–9).
type DiagnosticFix struct {
	Title         DiagnosticMessage `json:"title"`
	Applicability FixApplicability  `json:"applicability"`
	Edits         []TextEdit        `json:"edits"`
}

// Validate checks the canonical fix payload without certifying source semantics.
// Rules: rules/tooling/diagnostics.md §§9(1–4),11(1–7).
func (f DiagnosticFix) Validate() error {
	if strings.TrimSpace(f.Title.Text) == "" && strings.TrimSpace(f.Title.Key) == "" {
		return fmt.Errorf("diagnostic fix requires a title")
	}
	switch f.Applicability {
	case FixAutomatic, FixExplicitSafe:
		if len(f.Edits) == 0 {
			return fmt.Errorf("%s fix requires concrete edits", f.Applicability)
		}
	case FixSuggestion:
	default:
		return fmt.Errorf("unknown fix applicability %q", f.Applicability)
	}
	for _, e := range f.Edits {
		s, t := e.Span.Start, e.Span.End
		if e.Span.File == "" || s.Line < 1 || s.Column < 1 || t.Line < 1 || t.Column < 1 || t.Line < s.Line || t.Line == s.Line && t.Column < s.Column {
			return fmt.Errorf("invalid diagnostic edit span")
		}
	}
	return nil
}

// CloneFixes detaches ordered edits and title arguments at every query boundary.
// Rules: rules/tooling/diagnostics.md §§8,10–11.
func CloneFixes(fixes []DiagnosticFix) []DiagnosticFix {
	if fixes == nil {
		return nil
	}
	result := append([]DiagnosticFix{}, fixes...)
	for i := range result {
		result[i].Edits = append([]TextEdit{}, fixes[i].Edits...)
		result[i].Title.Arguments = map[string]string{}
		for k, v := range fixes[i].Title.Arguments {
			result[i].Title.Arguments[k] = v
		}
	}
	return result
}
