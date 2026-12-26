package governance

import (
	"fmt"
	"regexp"
	"strings"
)

// PointID retains canonical identity without mutation or numeric truncation.
// Prefix registration, counter bounds and cross-file uniqueness are workspace
// checks; parsing an identity never allocates one or proves dependency readiness.
// Contract: governance/governance-schema-v2.md §§4.2–4.3,6.3.
type PointID struct{ text string }

func (id PointID) String() string { return id.text }

var pointIDPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]{6,}$`)

func ParsePointID(text string) (PointID, error) {
	if !pointIDPattern.MatchString(text) {
		return PointID{}, fmt.Errorf("must match ^[A-Z][A-Z0-9]*-[0-9]{6,}$")
	}
	suffix := text[strings.IndexByte(text, '-')+1:]
	if strings.Trim(suffix, "0") == "" || (len(suffix) > 6 && suffix[0] == '0') {
		return PointID{}, fmt.Errorf("point number must be positive with canonical padding (at least six digits)")
	}
	return PointID{text: text}, nil
}

// Decision and bug references have distinct namespaces from point and audit
// finding IDs. These patterns retain the existing register grammar, not record
// schemas or an existence check. Unknown references remain unresolved globally.
// Contracts: governance/governance-schema-v2.md §§4.2,7;
// cmd/yamlstatus/md_references.go; bug-reports/README.md — ledger IDs.
type DecisionID string
type BugID string

var decisionPattern = regexp.MustCompile(`^MD-[0-9]{3,}$`)
var bugPattern = regexp.MustCompile(`^BUG-[0-9]{6}$`)
