package governance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMigrationReportPrivacyIsExplicitAndDoesNotRewriteInputs(t *testing.T) {
	index, inputs, bugs := migrationBodyFixture(t)
	original := strings.Replace(string(inputs[0].Source), "Exact name", "Cache at /private/person/cache and /private/person/checkout/source", 1)
	inputs[0].Source = []byte(original)
	report, err := BuildMigrationReport(context.Background(), MigrationReportRequest{RepositoryReference: "fixture", IndexSource: index, Fragments: inputs, Bugs: bugs, PrivacyRoots: []MigrationReportPrivacyRoot{{Name: "HOME", Path: "/private/person"}, {Name: "SEC_CHECKOUT", Path: "/private/person/checkout"}}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "/private/person") || !strings.Contains(string(data), "${HOME}") || !strings.Contains(string(data), "${SEC_CHECKOUT}") || len(report.Redactions) != 2 {
		t.Fatal("private paths not explicitly masked", len(report.Redactions))
	}
	exact := migrationSourceHash([]byte("Cache at /private/person/cache and /private/person/checkout/source"))
	for _, redaction := range report.Redactions {
		if redaction.Pointer == "" || redaction.OriginalSHA256 != exact || len(redaction.Variables) != 2 {
			t.Fatal(redaction)
		}
	}
	if string(inputs[0].Source) != original || report.Files[0].SHA256 != migrationSourceHash(inputs[0].Source) || report.Status != "ready-for-review" {
		t.Fatal("privacy processing changed semantic inputs or conversion")
	}
}
func TestMigrationReportPrivacyAlsoCoversBlockedMessagesAndPointers(t *testing.T) {
	index, inputs, bugs := migrationBodyFixture(t)
	inputs[0].Source = []byte(strings.Replace(string(inputs[0].Source), "status: partial", "status: implemented", 1))
	inputs[0].Source = []byte(strings.Replace(string(inputs[0].Source), "topic: [Topic rule]", "'/private/person/rule': [Topic rule]", 1))
	report, err := BuildMigrationReport(context.Background(), MigrationReportRequest{RepositoryReference: "fixture", IndexSource: index, Fragments: inputs, Bugs: bugs, PrivacyRoots: []MigrationReportPrivacyRoot{{Name: "HOME", Path: "/private/person"}}})
	if report == nil || err == nil {
		t.Fatal(report, err)
	}
	data, _ := json.Marshal(report)
	if strings.Contains(string(data), "/private/person") || strings.Contains(string(data), "~1private~1person") || len(report.Redactions) == 0 {
		t.Fatal("escaped private source key leaked")
	}
}
