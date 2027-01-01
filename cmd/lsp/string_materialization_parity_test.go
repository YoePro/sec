package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	lspserver "sec/internal/lsp/server"
)

// md039ParityFiles is one module in two files: folded text, runtime text
// operands (string and bare char), directly fallible operands under try,
// unprotected materialization under @noPanic (directly and through a call
// into the other file) and protected materialization under @noAlloc.
var md039ParityFiles = map[string]string{
	"a.sec": `module main

fn Folded() string {
    return "a" + "b" + 'c'
}

fn FoldedTry() Result[string, StringError] {
    return Ok(try "a" + "b")
}

fn Runtime(part: string, letter: char) string {
    let mut text := "x" + part
    text += letter
    return text
}

fn Protected(count: int) Result[string, StringError] {
    let mut text := try "x" + Describe(count)
    try text += count.ToString()
    return Ok(text)
}

@noPanic
fn Quiet(part: string) string {
    return "x" + part
}

@noPanic
fn Across(part: string) string {
    return Join(part)
}

@noAlloc
fn Fixed(part: string) Result[string, StringError] {
    return Ok(try "x" + part)
}
`,
	"b.sec": `module main

fn Describe(count: int) Result[string, StringError] {
    return Ok(try "#" + count.ToString())
}

fn Join(part: string) string {
    return part + "/"
}
`,
}

// The compiler and the LSP report the same string-materialization
// diagnostics for a multi-file module on a hosted, a freestanding and an RTOS
// target: @noPanic rejects the unprotected forms (also through a call into
// the other file), @noAlloc rejects a protected form, a target without an
// allocation context rejects every runtime form in either mode, and folded
// text is never diagnosed.
// Rules: MD-039 § 7(3); rules/memory/allocation.md — §§ 5, 22;
// rules/tooling/lsp.md — "Shared diagnostic model".
func TestMD039StringMaterializationCompilerLSPParity(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "sec")
	if output, err := exec.Command("go", "build", "-o", binary, "../compiler").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}
	for _, target := range []string{"linux-amd64", "baremetal-cortex-m3", "freertos-cortex-m4"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			app := filepath.Join(dir, "app")
			for _, path := range []string{app, filepath.Join(dir, ".sec")} {
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			parts := strings.SplitN(target, "-", 2)
			manifest := "[project]\nname = \"parity\"\nuuid = \"550e8400-e29b-41d4-a716-446655440000\"\n[variant.active]\nos = \"" + parts[0] + "\"\narch = \"" + parts[1] + "\"\n[target.app]\nkind = \"library\"\nsource = \"app\"\nvariants = [\"active\"]\n" +
				"[version]\nmajor=0\nminor=1\nrevision=0\nbuild=0\nformat='[major].[minor].[revision].[build]'\n"
			if err := os.WriteFile(filepath.Join(dir, ".sec", "sec.toml"), []byte(manifest), 0644); err != nil {
				t.Fatal(err)
			}
			var snapshots []lspserver.Snapshot
			for name, source := range md039ParityFiles {
				path := filepath.Join(app, name)
				if err := os.WriteFile(path, []byte(source), 0644); err != nil {
					t.Fatal(err)
				}
				snapshots = append(snapshots, lspserver.Snapshot{URI: uriFromPath(path), Text: source})
			}

			cmd := exec.Command(binary, "check", app, "--target", target, "--diagnostic-format=json")
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			runErr := cmd.Run()
			var document struct {
				Occurrences []allocationCLIOccurrence `json:"occurrences"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &document); err != nil {
				t.Fatalf("%v (%v)\n%s\n%s", err, runErr, stderr.String(), stdout.String())
			}
			// Only the module's own files are compared: the LSP publishes
			// diagnostics of open documents, and core bodies are not checked
			// here.
			var cli []string
			messages := ""
			for _, occurrence := range document.Occurrences {
				if occurrence.Severity == "error" && filepath.Dir(occurrence.Primary.Span.File) == app {
					messages += occurrence.Message.Text + "\n"

					point := occurrence.Primary.Span.Start
					cli = append(cli, allocationParityKey(occurrence.ID, point.Line, point.Column)+"@"+filepath.Base(occurrence.Primary.Span.File))
				}
			}
			sort.Strings(cli)

			batch := analyzeDiagnosticBatch(snapshots, sourceOverlay{})
			reports := map[string][]diagnostic{"batch": nil, "single": nil}
			for _, snapshot := range snapshots {
				reports["batch"] = append(reports["batch"], tagged(batch[snapshot.URI], snapshot.URI)...)
				reports["single"] = append(reports["single"], tagged(analyze(snapshot.URI, snapshot.Text), snapshot.URI)...)
			}
			for name, reported := range reports {
				var lsp []string
				for _, d := range reported {
					if d.Severity == 1 {
						lsp = append(lsp, allocationParityKey(d.Code, d.Range.Start.Line+1, d.Range.Start.Character+1)+"@"+d.Source)
					}
				}
				sort.Strings(lsp)
				if strings.Join(lsp, "\n") != strings.Join(cli, "\n") {
					t.Fatalf("%s LSP errors differ from the compiler:\nLSP:\n%s\nCLI:\n%s\n%s", name, strings.Join(lsp, "\n"), strings.Join(cli, "\n"), stderr.String())
				}
			}

			byID := map[string]int{}
			for _, key := range cli {
				byID[strings.SplitN(key, ":", 2)[0]]++
				if strings.HasSuffix(key, "@a.sec") {
					// Folded and FoldedTry occupy lines 1-9 of a.sec.
					if line, _ := strconv.Atoi(strings.Split(key, ":")[1]); line <= 9 {
						t.Fatalf("folded text was diagnosed: %s", key)
					}
				}
			}
			if target == "linux-amd64" {
				if byID["S1098"] != 0 {
					t.Fatalf("hosted target lacks an allocation context:\n%s", messages)
				}
				for _, want := range []string{"function Quiet does not satisfy @noPanic", "function Across does not satisfy @noPanic", "Across -> Join", "@noAlloc"} {
					if !strings.Contains(messages, want) {
						t.Fatalf("missing %q:\n%s", want, messages)
					}
				}
				if len(cli) != 3 {
					t.Fatalf("hosted errors %v", cli)
				}
			} else if byID["S1098"] != 10 || byID["S1108"] != 1 || len(cli) != 11 {
				// Every runtime site in either mode: Runtime and Protected (two
				// each), Quiet, Fixed, Describe and Join; the compiler-known
				// int.ToString() in Protected and Describe, which materializes
				// its own text (compiler_known_members.md § 52.1); and Fixed's
				// @noAlloc.
				t.Fatalf("%s: missing allocation-context errors %v:\n%s", target, cli, messages)
			}
		})
	}
}

// tagged marks each diagnostic with the base name of the file it belongs to,
// in Source, for comparison with the compiler's primary span file.
func tagged(diagnostics []diagnostic, uri string) []diagnostic {
	result := make([]diagnostic, len(diagnostics))
	for i, d := range diagnostics {
		d.Source = filepath.Base(uri)
		result[i] = d
	}
	return result
}
