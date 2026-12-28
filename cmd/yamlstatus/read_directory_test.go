package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadReportsResolveCheckoutRootWithoutScanningOtherYAML(t *testing.T) {
	previous := htmlNow
	htmlNow = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC) }
	defer func() { htmlNow = previous }()
	for _, v2 := range []bool{false, true} {
		t.Run(map[bool]string{false: "v1", true: "v2"}[v2], func(t *testing.T) {
			var ledger string
			if v2 {
				ledger = v2ReadFixture(t)
			} else {
				ledger = filepath.Join(t.TempDir(), "governance")
				writeFixture(t, ledger, "index.yaml", indexYAML("core.yaml"))
				writeFixture(t, ledger, "core.yaml", messyFragment)
			}
			root := filepath.Dir(ledger)
			// Malformed unrelated input would abort a broad checkout walk. It must not be read.
			writeFixture(t, root, "unrelated.yaml", "[invalid YAML\n")
			writeFixture(t, root, "other/index.yaml", "not a governance registry\n")
			for _, mode := range [][]string{{"-html"}, {"-listfiles", "-json"}} {
				direct, err := runCommand(t, append(append([]string{}, mode...), ledger)...)
				if err != nil {
					t.Fatal(direct, err)
				}
				positional, err := runCommand(t, append(append([]string{}, mode...), root)...)
				if err != nil || positional != direct {
					t.Fatal("checkout argument differs", err, positional)
				}
				explicit, err := runCommand(t, append(append([]string{}, mode...), "-dir", root)...)
				if err != nil || explicit != direct {
					t.Fatal("checkout -dir differs", err)
				}
				if mode[0] == "-html" {
					if !strings.Contains(positional, "<!doctype html>") || !strings.Contains(positional, "Implementation Status") {
						t.Fatal("empty/incomplete HTML")
					}
				} else if !json.Valid([]byte(positional)) {
					t.Fatal("invalid JSON")
				}
			}
		})
	}
}
func TestReadDirectoryRegistryPrecedenceAndMalformedChild(t *testing.T) {
	ledger := v2ReadFixture(t)
	root := filepath.Dir(ledger)
	writeFixture(t, root, "index.yaml", "schema_version: invalid\n")
	resolved, err := resolveReadDirectory(root)
	if err != nil || resolved != root {
		t.Fatal(resolved, err)
	}
	if out, err := runCommand(t, "-html", root); err == nil || out != "" {
		t.Fatal("invalid owning registry bypassed", out, err)
	}
	if err := os.Remove(filepath.Join(root, "index.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, ledger, "index.yaml", "schema_version: invalid\n")
	if out, err := runCommand(t, "-html", root); err == nil || out != "" {
		t.Fatal("malformed child bypassed", out, err)
	}
	standalone := t.TempDir()
	resolved, err = resolveReadDirectory(standalone)
	if err != nil || resolved != standalone {
		t.Fatal("standalone changed", resolved, err)
	}
}
