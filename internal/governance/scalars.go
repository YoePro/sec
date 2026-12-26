package governance

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Version preserves exact SemVer spelling without limiting numeric components
// to machine integers. Release precedence is a separate query responsibility.
// Contract: governance/governance-schema-v2.md §§2.1,6.1–6.2.
type Version struct{ text string }

func (v Version) String() string { return v.text }

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

// ParseVersion validates SemVer 2.0.0, including numeric prerelease identifiers.
// Contract: governance/governance-schema-v2.md §2.1.
func ParseVersion(text string) (Version, error) {
	parts := versionPattern.FindStringSubmatch(text)
	if parts == nil {
		return Version{}, fmt.Errorf("must be a SemVer 2.0.0 string")
	}
	for _, identifier := range strings.Split(parts[4], ".") {
		if len(identifier) > 1 && identifier[0] == '0' && strings.Trim(identifier, "0123456789") == "" {
			return Version{}, fmt.Errorf("numeric prerelease identifiers must not have leading zeroes")
		}
	}
	return Version{text: text}, nil
}

// Date is a calendar date, distinct from an operational UTC timestamp.
// Contract: governance/governance-schema-v2.md §2.1.
type Date struct{ text string }

func (d Date) String() string { return d.text }

// PositiveInteger has no machine-word limit and exposes only canonical decimal
// digits. It is an index counter value, not evidence of allocated point IDs.
// Contract: governance/governance-schema-v2.md §§3.1,4.3.
type PositiveInteger struct{ decimal string }

func (n PositiveInteger) String() string { return n.decimal }

func readText(file string, node *yaml.Node, field string, nonempty bool) (string, error) {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
		return "", nodeError(file, node, field, "must be text")
	}
	if nonempty && strings.TrimSpace(node.Value) == "" {
		return "", nodeError(file, node, field, "must be non-empty text")
	}
	return node.Value, nil
}

func readOptionalText(file string, node *yaml.Node, field string) (*string, error) {
	if node == nil {
		return nil, nil
	}
	text, err := readText(file, node, field, false)
	if err != nil {
		return nil, err
	}
	return &text, nil
}

func readVersion(file string, node *yaml.Node, field string) (Version, error) {
	text, err := readText(file, node, field, true)
	if err != nil {
		return Version{}, err
	}
	value, err := ParseVersion(text)
	if err != nil {
		return Version{}, nodeError(file, node, field, err.Error())
	}
	return value, nil
}

func readDate(file string, node *yaml.Node, field string) (Date, error) {
	if node.Kind != yaml.ScalarNode || (node.ShortTag() != "!!str" && node.ShortTag() != "!!timestamp") {
		return Date{}, nodeError(file, node, field, "must be a calendar date in YYYY-MM-DD form")
	}
	parsed, err := time.Parse("2006-01-02", node.Value)
	if err != nil || len(node.Value) != 10 || parsed.Year() < 1 || parsed.Format("2006-01-02") != node.Value {
		return Date{}, nodeError(file, node, field, "must be a real Gregorian date in YYYY-MM-DD form")
	}
	return Date{text: node.Value}, nil
}

var decimalIntegerPattern = regexp.MustCompile(`^[+-]?[0-9]+$`)

func readPositiveInteger(file string, node *yaml.Node, field string) (PositiveInteger, error) {
	if node.Kind != yaml.ScalarNode {
		return PositiveInteger{}, nodeError(file, node, field, "must be a positive integer")
	}
	base := 0
	// yaml.v3 labels an untagged decimal beyond uint64 as float, or as string
	// beyond float64's range. Its lexical integer value is still exact; never
	// round it through float64. Explicit types, exponents, quoted numbers and
	// decimal fractions do not take this overflow-only lexical path.
	if node.ShortTag() != "!!int" {
		if (node.ShortTag() != "!!float" && node.ShortTag() != "!!str") || node.Style != 0 || !decimalIntegerPattern.MatchString(node.Value) {
			return PositiveInteger{}, nodeError(file, node, field, "must be a positive integer")
		}
		base = 10
	}
	n, ok := new(big.Int).SetString(node.Value, base)
	if !ok || n.Sign() <= 0 {
		return PositiveInteger{}, nodeError(file, node, field, "must be a positive integer")
	}
	return PositiveInteger{decimal: n.String()}, nil
}

// compareDecimalNumbers compares normalized unsigned decimal digits without
// machine-word truncation. Inputs come from validated version components or
// normalized origin counters/suffixes, never raw unvalidated text.
// Contract: governance/governance-schema-v2.md §§2.1,4.3,6.2 (SemVer 2.0.0).
func compareDecimalNumbers(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return strings.Compare(a, b)
}
