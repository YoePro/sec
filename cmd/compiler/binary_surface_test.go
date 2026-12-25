package main

import (
	"context"
	"debug/elf"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// buildNativeFixture builds one native fixture for the host.
// Rules: rules/compiler/linking.md — § 16 executables.
func buildNativeFixture(t *testing.T, source string) string {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/"+source, "-o", program); code != 0 {
		t.Fatalf("build %s: %d %s", source, code, stderr)
	}
	return program
}

// Public in the module model is not exported from the binary: functions and
// shared statics that several modules' objects use are hidden or local in the
// linked program, and only the process entry keeps default visibility.
// Rules: rules/compiler/linking.md — §§ 12-14.
func TestSecDeclarationsAreNotExportedSymbols(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads an ELF program")
	}
	file, err := elf.Open(buildNativeFixture(t, "shared_statics/main.sec"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	symbols, err := file.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	sec, entry := 0, false
	for _, symbol := range symbols {
		if symbol.Name == "main" {
			entry = elf.ST_BIND(symbol.Info) == elf.STB_GLOBAL && elf.ST_VISIBILITY(symbol.Other) == elf.STV_DEFAULT
		}
		if !strings.HasPrefix(symbol.Name, "sec_") {
			continue
		}
		sec++
		if elf.ST_BIND(symbol.Info) != elf.STB_LOCAL && elf.ST_VISIBILITY(symbol.Other) != elf.STV_HIDDEN {
			t.Errorf("%s is visible outside the program", symbol.Name)
		}
	}
	if sec == 0 || !entry {
		t.Fatalf("%d Sec symbols, entry exported = %v", sec, entry)
	}
	dynamic, err := file.DynamicSymbols()
	if err != nil && !errors.Is(err, elf.ErrNoSymbols) {
		t.Fatal(err)
	}
	for _, symbol := range dynamic {
		if strings.HasPrefix(symbol.Name, "sec_") {
			t.Errorf("%s is exported dynamically", symbol.Name)
		}
	}
}

// Leaving main completes its defers and destroys its owned locals, last to
// first, before the platform entry returns the status chosen earlier.
// Rules: rules/compiler/initialization.md — §§ 28, 29.
func TestEntryCleanupPrecedesShutdown(t *testing.T) {
	program := buildNativeFixture(t, "entry_cleanup.sec")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program).Output()
	if err != nil || string(output) != "ABC\nDE" {
		t.Fatalf("status %v, order %q", err, output)
	}
}
