package traceability

import (
	"reflect"
	"strings"
	"testing"
)

func TestTestingMatrixReadsCanonicalPointState(t *testing.T) {
	source := `schema_version: 2
area: testing
purpose: Matrix parser fixture
integrations:
  - id: fixture.testing
    implemented:
      - id: TEST-000001
        description: 'LT-J2 is mentioned in historical prose, not an open ID'
    partial:
      - id: TEST-000002
        description: 'TEST-000004 is only text'
    remaining:
      - id: TEST-000003
        description: >-
          LT-K remains represented by a canonical ID even with folded text.
      - id: TEST-000004
        description: "Unicode å🦊 and multiline descriptions do not define identity"
`
	got, err := remainingTestingPointIDs("testing.yaml", []byte(source))
	if err != nil || !reflect.DeepEqual(got, map[string]bool{"TEST-000003": true, "TEST-000004": true}) {
		t.Fatal(got, err)
	}
	for name, malformed := range map[string]string{
		"old schema":         strings.Replace(source, "schema_version: 2", "schema_version: 1", 1),
		"duplicate identity": strings.Replace(source, "id: TEST-000004", "id: TEST-000003", 1),
		"malformed state":    strings.Replace(source, "remaining:\n      - id: TEST-000003", "remaining: broken\n      - id: TEST-000003", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := remainingTestingPointIDs("testing.yaml", []byte(malformed)); err == nil || got != nil {
				t.Fatal("invalid ledger produced coverage", got, err)
			}
		})
	}
}
