package abi

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// validateIdentityComponent preserves exact, explicit internal ABI/plan identity
// text rather than silently normalizing or accepting an unresolved component.
// Rules: rules/platform/abi.md — §§3–5,35–38.
func validateIdentityComponent(name, value string) error {
	if value == "" || !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s must be an explicit nonempty UTF-8 identity without surrounding whitespace, NUL or line breaks", name)
	}
	return nil
}
