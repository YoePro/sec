package governance

import "strings"

// CompareVersionPrecedence implements SemVer 2.0.0 precedence: exact unbounded
// numeric core components, release above prerelease, numeric prerelease below
// nonnumeric, ASCII lexical identifiers and longer equal-prefix prereleases
// above shorter ones. Build metadata never contributes to precedence. Invalid
// zero values fail; original spelling is never rewritten or used as a tie-break.
// Contract: governance/governance-schema-v2.md §§2.1,6.2–6.4.
func CompareVersionPrecedence(a, b Version) (int, error) {
	if _, err := ParseVersion(a.String()); err != nil {
		return 0, err
	}
	if _, err := ParseVersion(b.String()); err != nil {
		return 0, err
	}
	return compareKnownVersionPrecedence(a, b), nil
}

func compareKnownVersionPrecedence(a, b Version) int {
	left := versionPattern.FindStringSubmatch(a.String())
	right := versionPattern.FindStringSubmatch(b.String())
	for i := 1; i <= 3; i++ {
		if order := compareDecimalNumbers(left[i], right[i]); order != 0 {
			return order
		}
	}
	if left[4] == "" && right[4] == "" {
		return 0
	}
	if left[4] == "" {
		return 1
	}
	if right[4] == "" {
		return -1
	}
	x, y := strings.Split(left[4], "."), strings.Split(right[4], ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		numericX, numericY := strings.Trim(x[i], "0123456789") == "", strings.Trim(y[i], "0123456789") == ""
		if numericX && numericY {
			if order := compareDecimalNumbers(x[i], y[i]); order != 0 {
				return order
			}
			continue
		}
		if numericX != numericY {
			if numericX {
				return -1
			}
			return 1
		}
		if order := strings.Compare(x[i], y[i]); order != 0 {
			return order
		}
	}
	if len(x) < len(y) {
		return -1
	}
	if len(x) > len(y) {
		return 1
	}
	return 0
}
