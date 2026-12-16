package main

import (
	"strings"

	"sec/internal/sema"
)

// decimalSignatureHelp projects compiler-resolved parameter and overload facts
// for the mirrored decimal APIs. It does not interpret display notation or
// infer overloads from argument types. Invalid/incomplete arguments can still
// select the arity being edited; properties never acquire a call signature.
// Rules: rules/library/core-library.md — §§10.2,10.4,10.6;
// rules/compiler/compiler_known_members.md — §74.3, LSP;
// rules/tooling/lsp.md — Signature help, Invalid regions.
func decimalSignatureHelp(member sema.CompilerKnownMember, supplied, active int) (signatureHelp, bool) {
	if member.Kind != sema.CompilerKnownMethod ||
		!(strings.HasPrefix(member.ID, "CKM-DECIMAL-") || strings.HasPrefix(member.ID, "CKM-DECIMAL128-")) {
		return signatureHelp{}, false
	}
	maximum := len(member.Parameters)
	minimum := maximum - member.OptionalParameters
	if minimum < 0 || member.OptionalParameters < 0 {
		return signatureHelp{}, false
	}
	help := signatureHelp{}
	for count := minimum; count <= maximum; count++ {
		parameters := make([]parameterInformation, 0, count)
		labels := make([]string, 0, count)
		for _, parameter := range member.Parameters[:count] {
			label := initializerParameterLabel(parameter)
			parameters = append(parameters, parameterInformation{Label: label})
			labels = append(labels, label)
		}
		signature := signatureInformation{
			Label:      "fn " + member.Name + "(" + strings.Join(labels, ", ") + ") " + lspTypeName(member.Result),
			Parameters: parameters, Documentation: compilerKnownMemberHover(lspRange{}, member).Contents,
		}
		help.Signatures = append(help.Signatures, signature)
	}
	wanted := supplied
	if active+1 > wanted && (active > 0 || supplied > 0) {
		wanted = active + 1
	}
	selected := wanted - minimum
	if selected < 0 {
		selected = 0
	}
	if selected >= len(help.Signatures) {
		selected = len(help.Signatures) - 1
	}
	help.ActiveSignature = selected
	count := len(help.Signatures[selected].Parameters)
	if count == 0 {
		active = 0
	} else if active >= count {
		active = count - 1
	}
	if active < 0 {
		active = 0
	}
	help.ActiveParameter = active
	return help, true
}
