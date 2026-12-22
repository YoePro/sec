package secmlir

import "sec/internal/ir/semantic"

// enumCaseText is a case's declared value: base-10 digits, or the text of a
// string-backed case.
// Rules: rules/declarations/enums.md — §§ 7, 19.
func enumCaseText(enumCase semantic.EnumCase) string {
	if enumCase.Text != nil {
		return *enumCase.Text
	}
	return enumCase.Value.String()
}
