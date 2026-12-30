package main

import (
	"fmt"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// semaDiagnosticWithSources retains canonical fix payloads alongside the current document URI
// and the open-document overlay, preserving explicit owner proof states so
// Unproven rejections cannot be presented as proven violations. A related
// location is converted to UTF-16
// with the related file's own text: the current document, an unsaved open
// document, or the file on disk. An unreadable related file keeps the scalar
// column rather than dropping the link.
//
// Rules:
//   - rules/tooling/lsp.md — "Shared diagnostic model", protocol position encoding
//   - rules/compiler/compiler_analysis.md — §7(4–8), §58(3)
//   - rules/memory/allocation.md — §29(4)
//   - rules/tooling/diagnostics.md — §4 severity and mandatory definitions; §11 fix transport

func semaDiagnosticWithSources(err sema.Error, severity int, uri string, text string, overlay sourceOverlay) diagnostic {
	start := diagnosticTokenStart(text, lexer.Token{Line: err.Line, Column: err.Column})
	end := start
	end.Character++
	if err.EndLine > 0 && err.EndColumn > 0 {
		end = diagnosticTokenStart(text, lexer.Token{Line: err.EndLine, Column: err.EndColumn})
	}
	// The editor already places the diagnostic at its range, so the message
	// carries only the related location rather than repeating the primary
	// one; the related location is also attached as a navigable link.
	message := err.DisplayMessage()
	provenance := err.DiagnosticProvenance()
	var related []diagnosticRelatedInformation
	for _, link := range provenance.Related {
		previous := fmt.Sprintf("%d:%d", link.Line, link.Column)
		if link.File != "" {
			previous = link.File + ":" + previous
		}
		message += "\n\n" + link.Label + " at " + previous
		if link.File != "" {
			token := lexer.Token{File: link.File, Line: link.Line, Column: link.Column}
			point := position{Line: link.Line - 1, Character: link.Column - 1}
			relatedText := sourceTextForToken(uri, text, overlay, token)
			if relatedText != "" {
				point = diagnosticTokenStart(relatedText, token)
			}
			end := point
			if link.EndLine > 0 && link.EndColumn > 0 {
				end = position{Line: link.EndLine - 1, Character: link.EndColumn - 1}
				if relatedText != "" {
					end = diagnosticTokenStart(relatedText, lexer.Token{Line: link.EndLine, Column: link.EndColumn})
				}
			}
			related = append(related, diagnosticRelatedInformation{Location: location{URI: uriFromPath(link.File), Range: lspRange{Start: point, End: end}}, Message: link.Label})
		}
	}

	if err.Help != "" {
		message += "\n\nhelp: " + err.Help
	}
	message, related = appendDiagnosticCauseNotes(err, provenance.Notes, message, related, uri, text, overlay)
	resolvedSeverity := lspSeverity(err.Severity, severity)
	// Mandatory registry policy also applies when a lowering occurrence lacks
	// an explicit severity or arrives through an advisory fallback path.
	if definition, known := diagnostics.Lookup(err.ID); known && definition.Mandatory {
		resolvedSeverity = lspSeverity(definition.DefaultSeverity, resolvedSeverity)
	}
	// A recognized MD-117 implementation gap is editor information, not a
	// source error. CLI checks still stop on the unchanged mandatory occurrence.
	// Rules: rules/tooling/diagnostics.md §24(4h), S1177 presentation exception.
	if err.ID == diagnostics.GenericTypePackExpansionUnavailable {
		resolvedSeverity = 3
	}
	data := &diagnosticData{Class: diagnostics.Classify(err.ID), ProofState: err.ProofState, Arguments: map[string]string{}, Fixes: diagnostics.CloneFixes(err.Fixes)}
	for key, value := range err.Arguments {
		data.Arguments[key] = value
	}
	data.Arguments = diagnostics.WithPlatformCause(data.Arguments, diagnostics.DefaultPlatformCause(err.ID))
	return diagnostic{
		Range: lspRange{
			Start: start,
			End:   end,
		},
		Severity:           resolvedSeverity,
		Code:               err.ID,
		Source:             "sec",
		Message:            message,
		RelatedInformation: related,
		Data:               data,
	}
}
