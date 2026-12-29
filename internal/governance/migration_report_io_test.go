package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func migrationReportDiskFixture(t *testing.T) string {
	t.Helper()
	ledger := filepath.Join(t.TempDir(), "governance")
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 1\nfragments: [{path: core.yaml, owns: Core}, {path: stdlib.yaml, owns: Library, implementation_scope: library}]\n")
	for _, value := range []struct{ file, id string }{{"core.yaml", "core.example"}, {"stdlib.yaml", "library.example"}} {
		writeDiscoveryFile(t, ledger, value.file, "schema_version: 1\narea: example\npurpose: Report fixture\nintegrations: [{id: "+value.id+", status: planned, remaining: [Task]}]\n")
	}
	return ledger
}
func TestMigrationReportSharedReaderInventoryScopeAndNoWrites(t *testing.T) {
	ledger := migrationReportDiskFixture(t)
	ctx := lockTestContext(t)
	original := map[string]string{}
	for _, name := range []string{"index.yaml", "core.yaml", "stdlib.yaml"} {
		original[name] = readTestFile(t, filepath.Join(ledger, name))
	}
	report, err := ReadWorkspaceMigrationReport(ctx, ledger, "fixture")
	if err != nil || !report.Coverage.PhysicalInventoryChecked || report.Coverage.InstalledCheck {
		t.Fatal(report, err)
	}
	if report.Totals.Compiler.Before.Points != 1 || report.Totals.Library.Before.Points != 1 || report.Totals.All.Before.Points != 2 || report.Totals.Library.After.Points != 1 {
		t.Fatal(report.Totals)
	}
	again, err := ReadWorkspaceMigrationReport(ctx, ledger, "fixture")
	if err != nil || !reflect.DeepEqual(report, again) {
		t.Fatal("unstable read-only report", err)
	}
	for name, expected := range original {
		if readTestFile(t, filepath.Join(ledger, name)) != expected {
			t.Fatal("report wrote source", name)
		}
	}
	writeDiscoveryFile(t, ledger, "unknown.yaml", "schema_version: 1\n")
	report, err = ReadWorkspaceMigrationReport(ctx, ledger, "fixture")
	if !errors.Is(err, ErrMigrationReportBlocked) || report.Status != "blocked" || report.Coverage.PhysicalInventoryChecked || len(report.Diagnostics) == 0 {
		t.Fatal("unregistered input ignored", report, err)
	}
	if err := os.Remove(filepath.Join(ledger, "unknown.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ledger, "core.yaml")); err != nil {
		t.Fatal(err)
	}
	report, err = ReadWorkspaceMigrationReport(ctx, ledger, "fixture")
	if !errors.Is(err, ErrMigrationReportBlocked) || report.Coverage.InputSetComplete || report.Coverage.InstalledCheck {
		t.Fatal(report, err)
	}
}
func TestMigrationReportContextAndArgumentErrors(t *testing.T) {
	for _, reference := range []string{"", " ", "/private/root", "C:/private/root", "bad\nreference"} {
		if report, err := BuildMigrationReport(context.Background(), MigrationReportRequest{RepositoryReference: reference}); err == nil || report != nil {
			t.Fatal(reference, report, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report, err := BuildMigrationReport(ctx, MigrationReportRequest{RepositoryReference: "fixture"}); !errors.Is(err, context.Canceled) || report != nil {
		t.Fatal(report, err)
	}
}
