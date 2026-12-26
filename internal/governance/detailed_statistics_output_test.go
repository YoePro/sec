package governance

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestDetailedStatisticsJSONAndPlainShareReport(t *testing.T) {
	query, err := FilterWorkspaceVersions(lockTestContext(t), versionQueryDiscovery(t), VersionFilter{Mode: CumulativeVersions, Version: targetVersion(t, "0.2.0")})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	var jsonOut, plain, again bytes.Buffer
	if err := report.WriteJSON(&jsonOut); err != nil {
		t.Fatal(err)
	}
	if err := report.WritePlain(&plain); err != nil {
		t.Fatal(err)
	}
	if err := report.WriteJSON(&again); err != nil || !bytes.Equal(jsonOut.Bytes(), again.Bytes()) {
		t.Fatal("nondeterministic JSON", err)
	}
	var decoded DetailedStatisticsReport
	if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded, report.Snapshot()) {
		t.Fatal("JSON dropped/changed report information", err)
	}
	var generic map[string]any
	if err := json.Unmarshal(jsonOut.Bytes(), &generic); err != nil {
		t.Fatal(err)
	}
	if generic["schema_version"] != float64(1) || generic["scope"] != "all" || generic["governance_schema_version"] != float64(2) {
		t.Fatal(generic)
	}
	counts := generic["totals"].(map[string]any)["selected"].(map[string]any)["points"].(map[string]any)
	if _, ok := counts["implemented"].(map[string]any)["percentage"].(float64); !ok {
		t.Fatal("non-numeric metric")
	}
	for _, file := range report.Snapshot().Files {
		if !strings.Contains(plain.String(), file.File) {
			t.Fatal("plain report omitted file")
		}
		for _, integration := range file.Integrations {
			if !strings.Contains(plain.String(), integration.ID) {
				t.Fatal("plain report omitted integration")
			}
			for _, point := range integration.ActivePoints {
				if !strings.Contains(plain.String(), "Point "+point.ID+" ["+point.State+"]: target="+point.EffectiveTargetVersion) {
					t.Fatal("plain report omitted ID/state/effective target", point)
				}
			}
		}
	}
	for _, label := range []string{"Scope: all", "Version filter: cumulative 0.2.0", "Compiler totals", "Library totals", "Library excluded from compiler totals: true", "Unfiltered points", "out-of-scope=", "implemented_in=9.0.0", "implemented_in=<unknown>"} {
		if !strings.Contains(plain.String(), label) {
			t.Fatal("plain report omitted context", label)
		}
	}
}

type detailedFailWriter struct{ err error }

func (writer detailedFailWriter) Write(data []byte) (int, error) {
	if writer.err != nil {
		return 0, writer.err
	}
	return len(data) - 1, nil
}

func TestDetailedStatisticsOutputFailuresAndEmptyArrays(t *testing.T) {
	discovery := originDiscovery(t, originRegistration("empty.yaml", "A", "1", ""), map[string]string{"empty.yaml": discoverySource("2")})
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), CompilerStatistics)
	if err != nil {
		t.Fatal(err)
	}
	expected := errors.New("output failure")
	for _, write := range []func(io.Writer) error{report.WritePlain, report.WriteJSON} {
		if err := write(detailedFailWriter{err: expected}); !errors.Is(err, expected) {
			t.Fatal(err)
		}
		if err := write(detailedFailWriter{}); !errors.Is(err, io.ErrShortWrite) {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := report.WriteJSON(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"integrations": []`) || strings.Contains(out.String(), `"percentage": null`) || strings.Contains(out.String(), `"files": null`) {
		t.Fatal(out.String())
	}
	for _, invalid := range []*DetailedStatistics{nil, {}} {
		if err := invalid.WriteJSON(io.Discard); !errors.Is(err, ErrVersionQueryRequired) {
			t.Fatal(err)
		}
		if err := invalid.WritePlain(io.Discard); !errors.Is(err, ErrVersionQueryRequired) {
			t.Fatal(err)
		}
	}
}

func TestDetailedStatisticsQuotesFreeFormTextAndKeepsUnknownHistoryAbsent(t *testing.T) {
	source := identityFragment("example.integration", "remaining", "A-000001", "")
	source = strings.Replace(source, "id: example.integration", `id: "example\nsecond-line"`, 1)
	source = strings.Replace(source, "description: Synthetic obligation", `description: "tab\tand\nnewline"`, 1)
	discovery := originDiscovery(t, originRegistration("example.yaml", "A", "2", ""), map[string]string{"example.yaml": source})
	query, err := FilterWorkspaceVersions(lockTestContext(t), discovery, VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := query.DetailedStatistics(lockTestContext(t), CompilerStatistics)
	if err != nil {
		t.Fatal(err)
	}
	var plain, jsonOut bytes.Buffer
	if err := report.WritePlain(&plain); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "example\nsecond-line") || !strings.Contains(plain.String(), `example\nsecond-line`) || !strings.Contains(plain.String(), `tab\tand\nnewline`) {
		t.Fatal(plain.String())
	}
	if err := report.WriteJSON(&jsonOut); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(jsonOut.String(), `"implemented_in"`) {
		t.Fatal("invented unknown history")
	}
	var decoded DetailedStatisticsReport
	if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil || decoded.Files[0].Integrations[0].ActivePoints[0].Description != "tab\tand\nnewline" {
		t.Fatal(decoded, err)
	}
}
