package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
	"sec/internal/parser"
	"sec/internal/sema"
)

func TestAnalyzeLoadsFmtPackageAndTransitiveImports(t *testing.T) {
	source := `module main

import "fmt"

fn main() void {
    discard fmt.Println("Hello")
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-import-test/main.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for fmt package and transitive io import:\n%s", strings.Join(messages, "\n"))
}

func TestAnalyzeLoadsUnicodePackage(t *testing.T) {
	source := `module main

import "unicode"

fn IsLetter(ch: rune) bool {
	return unicode.IsLetter(ch)
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-unicode-test/main.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for unicode import:\n%s", strings.Join(messages, "\n"))
}

// rules/tooling/lsp.md requires the LSP to consume shared frontend facts.
// Repeated discard is therefore accepted here by Sema's canonical Place
// analysis rather than by an LSP-specific diagnostic exception. The optional
// information-level advice does not make the source invalid.
// Rules: rules/control-flow/discard.md — §§5,38; rules/tooling/lsp.md — "Diagnostics".
func TestAnalyzeAcceptsRepeatedDiscardOfUnavailablePlace(t *testing.T) {
	source := `module main

fn Test() void {
	let value := 1
	discard value
	discard value
}
`

	reported := analyze("file:///tmp/sec-lsp-repeated-discard/main.sec", source)
	if len(reported) != 1 || reported[0].Code != "A2006" || reported[0].Severity != 3 {
		t.Fatalf("repeated discard must have only optional information: %+v", reported)
	}
}

// rules/tooling/lsp.md requires semantic diagnostics to come from the shared
// frontend. Keep qualified Option constructors contextual in both assignments
// and match patterns instead of letting the LSP infer an open Option type.
func TestAnalyzeUsesContextualTypeForQualifiedOptionNone(t *testing.T) {
	source := `module main

enum Mode {
	Strict,
	Lax,
	None,
	Unspecified,
}

type State struct {
	Mode: Option[Mode],
}

impl State {
	init() {
		self.Mode = Option.None
	}
}

fn Render(mode: Option[Mode]) int {
	return match mode {
		Option.Some(value) where value == Mode.Strict => 1
		Option.Some(value) where value == Mode.Lax => 2
		Option.Some(value) where value == Mode.None => 3
		Option.Some(value) where value == Mode.Unspecified => 4
		Option.None => 0
	}
}
`

	reported := analyze("file:///tmp/sec-lsp-option-context/main.sec", source)
	if len(reported) != 0 {
		t.Fatalf("analyze returned diagnostics for contextual Option variants: %+v", reported)
	}
}

// Parser recovery must not erase the expected field type before Sema analyzes
// an earlier initializer assignment in the same document.
func TestAnalyzeRecoveryDoesNotReportOpenOptionAssignment(t *testing.T) {
	source := `module main

enum Mode {
	Strict,
}

type State struct {
	Mode: Option[Mode],
}

impl State {
	init() {
		self.Mode = Option.None
	}
}

fn Render(mode: Option[Mode]) void {
	match mode {
		Option.Some(Mode.Strict) => {}
		Option.None => {}
	}
}
`

	reported := analyze("file:///tmp/sec-lsp-option-recovery/main.sec", source)
	foundNestedPattern := false
	for _, diagnostic := range reported {
		if strings.Contains(diagnostic.Message, "cannot assign Option to Option[Mode]") {
			t.Fatalf("parser recovery lost contextual Option type: %+v", reported)
		}
		if strings.Contains(diagnostic.Message, "nested match patterns are not part of Sec 0.1") {
			foundNestedPattern = true
		}
	}
	if !foundNestedPattern {
		t.Fatalf("missing focused nested-pattern diagnostic: %+v", reported)
	}
}

func TestAnalyzeLoadsDeclarationsFromSameModuleFiles(t *testing.T) {
	dir := t.TempDir()
	errorPath := filepath.Join(dir, "error.sec")
	errorSource := `module sample

enum OverflowError {
	Overflow,
}
`
	if err := os.WriteFile(errorPath, []byte(errorSource), 0644); err != nil {
		t.Fatal(err)
	}
	intPath := filepath.Join(dir, "int.sec")
	intSource := `module sample

fn Checked() Result[int, OverflowError] {
	return Ok(1)
}
`

	for _, got := range analyze(uriFromPath(intPath), intSource) {
		if strings.Contains(got.Message, "unknown type OverflowError") {
			t.Fatalf("same-module declaration was not loaded: %+v", got)
		}
	}
}

func TestAnalyzeCoreIntLoadsOverflowErrorFromErrorFile(t *testing.T) {
	intPath, err := filepath.Abs(filepath.Join("..", "..", "sec", "core", "int.sec"))
	if err != nil {
		t.Fatal(err)
	}
	intSource, err := os.ReadFile(intPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range analyze(uriFromPath(intPath), string(intSource)) {
		if strings.Contains(got.Message, "unknown type OverflowError") {
			t.Fatalf("sec/core/int.sec did not see sec/core/error.sec: %+v", got)
		}
	}
}

func TestAnalyzeUsesOpenSiblingSnapshotBeforeDisk(t *testing.T) {
	dir := t.TempDir()
	errorPath := filepath.Join(dir, "error.sec")
	if err := os.WriteFile(errorPath, []byte("module sample\n\nenum OldError { Old }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	usePath := filepath.Join(dir, "use.sec")
	useSource := "module sample\n\nfn Checked() Result[int, NewError] { return Ok(1) }\n"
	overlay := sourceOverlay{Sources: map[string]string{
		normalizedSourcePath(errorPath): "module sample\n\nenum NewError { New }\n",
	}}

	for _, got := range analyze(uriFromPath(usePath), useSource, overlay) {
		if strings.Contains(got.Message, "unknown type NewError") {
			t.Fatalf("open sibling snapshot was not used: %+v", got)
		}
	}
}

func TestAnalyzeDoesNotLoadDifferentModuleSibling(t *testing.T) {
	dir := t.TempDir()
	siblingPath := filepath.Join(dir, "other.sec")
	if err := os.WriteFile(siblingPath, []byte("module other\n\nenum ForeignError { Foreign }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	usePath := filepath.Join(dir, "use.sec")
	useSource := "module sample\n\nfn Checked() Result[int, ForeignError] { return Ok(1) }\n"
	diagnostics := analyze(uriFromPath(usePath), useSource)
	for _, got := range diagnostics {
		if strings.Contains(got.Message, "unknown type ForeignError") {
			return
		}
	}
	t.Fatalf("different-module sibling leaked into analysis: %+v", diagnostics)
}

func TestDefinitionResolvesSameModuleDeclaration(t *testing.T) {
	dir := t.TempDir()
	errorPath := filepath.Join(dir, "error.sec")
	errorSource := "module sample\n\nenum OverflowError { Overflow }\n"
	if err := os.WriteFile(errorPath, []byte(errorSource), 0644); err != nil {
		t.Fatal(err)
	}
	usePath := filepath.Join(dir, "use.sec")
	useSource := "module sample\n\nfn Checked() Result[int, OverflowError] { return Ok(1) }\n"
	use := strings.Index(useSource, "OverflowError")

	locations := definitionsForSource(uriFromPath(usePath), useSource, offsetPosition(useSource, use))
	if len(locations) != 1 {
		t.Fatalf("definitions = %+v, want same-module declaration", locations)
	}
	want := offsetPosition(errorSource, strings.Index(errorSource, "OverflowError"))
	if locations[0].URI != uriFromPath(errorPath) || locations[0].Range.Start != want {
		t.Fatalf("definition = %+v, want %s at %+v", locations[0], uriFromPath(errorPath), want)
	}
}

func TestRespondIncludesNullResult(t *testing.T) {
	var out bytes.Buffer
	server := &server{out: &out}

	if err := server.respond(json.RawMessage("1"), nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"result":null`) {
		t.Fatalf("response should include explicit null result, got %q", out.String())
	}
}

func TestInitializeAdvertisesDefinitionProvider(t *testing.T) {
	var out bytes.Buffer
	server := &server{out: &out}
	if err := server.handle(rpcMessage{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "initialize", Params: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"definitionProvider":true`) {
		t.Fatalf("initialize response does not advertise definitions: %q", out.String())
	}
	if !strings.Contains(out.String(), `"documentHighlightProvider":true`) {
		t.Fatalf("initialize response does not advertise document highlights: %q", out.String())
	}
	if !strings.Contains(out.String(), `"callHierarchyProvider":true`) {
		t.Fatalf("initialize response does not advertise call hierarchy: %q", out.String())
	}
}

func TestDidCloseRemovesSnapshotAndClearsDiagnostics(t *testing.T) {
	var out bytes.Buffer
	s := &server{
		out:               &out,
		documentSnapshots: lspserver.NewDocuments(),
		diagnosticTimers:  map[string]*time.Timer{},
		diagnosticDelay:   time.Hour,
	}
	defer s.stopDiagnosticTimers()
	uri := "file:///tmp/main.sec"
	s.documentSnapshots.Open(uri, 1, "module main\n")
	params, err := json.Marshal(didCloseParams{TextDocument: textDocumentIdentifier{URI: uri}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.handle(rpcMessage{JSONRPC: "2.0", Method: "textDocument/didClose", Params: params}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.documentSnapshots.Snapshot(uri); ok {
		t.Fatal("didClose retained the document snapshot")
	}
	if !strings.Contains(out.String(), `"diagnostics":[]`) {
		t.Fatalf("didClose did not clear diagnostics: %q", out.String())
	}
}

func TestDidOpenRepublishesSameModuleDiagnosticsWithOverlay(t *testing.T) {
	dir := t.TempDir()
	usePath := filepath.Join(dir, "use.sec")
	useURI := uriFromPath(usePath)
	useSource := "module sample\n\nfn Checked() Result[int, NewError] { return Ok(1) }\n"
	errorPath := filepath.Join(dir, "error.sec")

	var out bytes.Buffer
	s := &server{
		out:               &out,
		documentSnapshots: lspserver.NewDocuments(),
		diagnosticTimers:  map[string]*time.Timer{},
		diagnosticDelay:   time.Hour,
	}
	defer s.stopDiagnosticTimers()
	s.documentSnapshots.Open(useURI, 1, useSource)
	params, err := json.Marshal(didOpenParams{TextDocument: textDocumentItem{
		URI:     uriFromPath(errorPath),
		Version: 1,
		Text:    "module sample\n\nenum NewError { New }\n",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.handle(rpcMessage{JSONRPC: "2.0", Method: "textDocument/didOpen", Params: params}); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatal("didOpen performed synchronous diagnostics")
	}
	if err := s.publishModuleDiagnostics(useURI); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), useURI) {
		t.Fatalf("opening a sibling did not republish the existing document: %q", out.String())
	}
	if strings.Contains(out.String(), "unknown type NewError") {
		t.Fatalf("republished diagnostics ignored the open sibling snapshot: %q", out.String())
	}
}

func TestAnalyzeRecognizesBitBackedEnumSyntax(t *testing.T) {
	source := `module main

enum Flag: bit {
    Clear = 0,
    Set = 1,
}

enum Mode: bit[2] {
    Off = 0,
    On = 1,
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-bit-test/main.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for valid bit-backed enums:\n%s", strings.Join(messages, "\n"))
}

func TestHoverShowsResolvedTypeDefault(t *testing.T) {
	source := `module main

type Port int range 1..65535 default 8080

fn Use(value: Port) void { discard value
}
`
	offset := strings.LastIndex(source, "Port")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok {
		t.Fatal("missing hover for Port")
	}
	if !strings.Contains(result.Contents.Value, "Default: `8080`") || !strings.Contains(result.Contents.Value, "Source: `explicit`") {
		t.Fatalf("hover does not expose explicit default: %s", result.Contents.Value)
	}
}

func TestHoverShowsCompilerOwnedUnitQuantityFacts(t *testing.T) {
	source := `module main

unit m physical
impl <m> {
    Dimension: [length^1]
    Kind: length
    Scale: 1 / 1000
}

fn Use(distance: <m>) void { discard distance
}
`
	offset := strings.LastIndex(source, "distance")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(result.Contents.Value, "Unit identity: named (`m`)") ||
		!strings.Contains(result.Contents.Value, "Kind: `UnitKind.Length`") ||
		!strings.Contains(result.Contents.Value, "Exact scale: `1/1000`") {
		t.Fatalf("unit hover = %+v, %v", result, ok)
	}
}

func TestHoverUsesCompilerOwnedCallableCapabilityFacts(t *testing.T) {
	source := `module main

fn Apply(mutable: mut fn(int) int, consuming: -> fn() int) int {
    discard mutable(1)
    return consuming()
}
`
	mutableOffset := strings.LastIndex(source, "mutable")
	mutable, ok := hoverForSource("", source, offsetPosition(source, mutableOffset))
	if !ok || !strings.Contains(mutable.Contents.Value, "mutable: mut fn(int) int") ||
		!strings.Contains(mutable.Contents.Value, "Callable capability: `mut fn`") ||
		!strings.Contains(mutable.Contents.Value, "mutable/exclusive callable access") {
		t.Fatalf("mutable callable hover = %+v, %v", mutable, ok)
	}

	consumingOffset := strings.LastIndex(source, "consuming")
	consuming, ok := hoverForSource("", source, offsetPosition(source, consumingOffset))
	if !ok || !strings.Contains(consuming.Contents.Value, "consuming: -> fn() int") ||
		!strings.Contains(consuming.Contents.Value, "Callable capability: `-> fn`") ||
		!strings.Contains(consuming.Contents.Value, "successful invocation consumes the callable value") {
		t.Fatalf("consuming callable hover = %+v, %v", consuming, ok)
	}
}

// rules/concurrency/tasks.md section 16 and rules/tooling/lsp.md: hover must
// consume the compiler's await result fact rather than duplicate task typing.
func TestHoverUsesCompilerOwnedTaskOutcomeType(t *testing.T) {
	source := `module main

fn Calculate() int {
    return 42
}

fn Run() void {
    let task := try spawn Calculate() { Err(_) => { return } }
    let outcome := await task
}
`
	offset := strings.Index(source, "outcome")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(result.Contents.Value, "outcome: TaskOutcome[int]") {
		t.Fatalf("task outcome hover = %+v, %v", result, ok)
	}
}

// rules/concurrency/await.md §16 and rules/tooling/lsp.md require tooling to
// project the exact compiler-owned TaskError inventory.
func TestCompletionUsesExactCompilerOwnedTaskErrorVariants(t *testing.T) {
	source := `module main

fn Handle() void {
    TaskError.
}
`
	offset := strings.Index(source, "TaskError.\n") + len("TaskError.")
	items := completeSource("", source, offset)
	assertCompletionLabels(t, items, []string{"ExecutorUnavailable", "NativeFailure", "OutOfMemory", "ResourceLimit"})
	for _, item := range items {
		if item.Label == "InvalidConfiguration" || item.Label == "ExecutionError" || item.Label == "RuntimeError" {
			t.Fatalf("non-TaskError variant offered: %+v", item)
		}
	}
}

func TestHoverUsesCompilerOwnedRegisterFieldAccess(t *testing.T) {
	source := `module main

type Device register[2] {
    Ready: bit read-only,
    Command: bit write-only,
}

fn Read(device: ref Device) bool {
    return device.Ready
}
`
	offset := strings.LastIndex(source, "Ready")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(result.Contents.Value, "register field Ready: bool") ||
		!strings.Contains(result.Contents.Value, "Access: `read-only`") {
		t.Fatalf("register access hover = %+v, %v", result, ok)
	}
}

// TestHoverUsesCompilerOwnedReadSetAccess verifies that tooling projects the
// canonical specialized read fact supplied by Sema.
//
// Rules:
//   - rules/declarations/registers.md — § 11.4 "Specialized read semantics"
//   - rules/platform/hardware-register-access.md — § 4.3 "Read-set"
func TestHoverUsesCompilerOwnedReadSetAccess(t *testing.T) {
	source := `module main

type Device register[1] {
    Flag: bit read-set,
}

fn Read(device: ref Device) bool {
    return device.Flag
}
`
	offset := strings.LastIndex(source, "Flag")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(result.Contents.Value, "register field Flag: bool") ||
		!strings.Contains(result.Contents.Value, "Access: `read-set`") {
		t.Fatalf("register read-set hover = %+v, %v", result, ok)
	}
}

// TestHoverUsesCompilerOwnedSpecialWriteAccess verifies that every specialized
// set/toggle write mode reaches tooling through Sema's register-field facts.
//
// Rules:
//   - rules/declarations/registers.md — § 11.3 "Specialized write semantics"
func TestHoverUsesCompilerOwnedSpecialWriteAccess(t *testing.T) {
	source := `module main

type Device register[4] {
    Enable: bit write-one-set,
    Invert: bit write-one-toggle,
    Disable: bit write-zero-set,
    Restore: bit write-zero-toggle,
}

fn Write(device: ref mut Device) void {
    device.Enable = true
    device.Invert = true
    device.Disable = false
    device.Restore = false
}
`
	want := map[string]string{
		"Enable":  "write-one-set",
		"Invert":  "write-one-toggle",
		"Disable": "write-zero-set",
		"Restore": "write-zero-toggle",
	}
	for field, access := range want {
		offset := strings.LastIndex(source, field)
		result, ok := hoverForSource("", source, offsetPosition(source, offset))
		if !ok || !strings.Contains(result.Contents.Value, "register field "+field+": bool") ||
			!strings.Contains(result.Contents.Value, "Access: `"+access+"`") {
			t.Fatalf("register %s hover = %+v, %v", access, result, ok)
		}
	}
}

func TestNestedRegisterHoverAndCheckedConversionUseSemaFacts(t *testing.T) {
	source := `module main

type Outer register[4] { Flags: Flags }
type Flags register[4] { Ready: bit read-only, _: bit[3] }

fn Inspect(value: ref Outer, raw: uint16) void {
    let ready := value.Flags.Ready
    discard ready
    let checked := Outer(raw)
    discard checked
}
`
	readyOffset := strings.LastIndex(source, "Ready")
	ready, ok := hoverForSource("", source, offsetPosition(source, readyOffset))
	if !ok || !strings.Contains(ready.Contents.Value, "register field Ready: bool") || !strings.Contains(ready.Contents.Value, "Access: `read-only`") {
		t.Fatalf("nested register hover = %+v, %v", ready, ok)
	}
	checkedOffset := strings.Index(source, "checked")
	checked, ok := hoverForSource("", source, offsetPosition(source, checkedOffset))
	if !ok || !strings.Contains(checked.Contents.Value, "checked: Result[Outer, ArithmeticError]") {
		t.Fatalf("checked conversion hover = %+v, %v", checked, ok)
	}
}

func TestHoverAbbreviatesLargeArrayDefault(t *testing.T) {
	source := `module main

fn Use() void {
    let mut values: int[2048]
    values[0] = 1
}
`
	offset := strings.Index(source, "values")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok {
		t.Fatal("missing hover for large fixed array")
	}
	if !strings.Contains(result.Contents.Value, "Default: `[0, ...]`") {
		t.Fatalf("large array hover is not abbreviated: %s", result.Contents.Value)
	}
	if strings.Contains(result.Contents.Value, "0, 0, 0, 0, 0, 0, 0, 0") {
		t.Fatalf("large array hover rendered the full default: %s", result.Contents.Value)
	}
}

func TestCompletionShowsResolvedTypeDefault(t *testing.T) {
	source := `module main

type User string in ["Admin", "User"]

fn Use() void {
    let mut value: Us
}
`
	offset := strings.LastIndex(source, "Us") + len("Us")
	items := completeSource("", source, offset)
	for _, item := range items {
		if item.Label == "User" {
			if item.Detail != `string = "Admin"` {
				t.Fatalf("User completion detail = %q", item.Detail)
			}
			return
		}
	}
	t.Fatal("missing User completion")
}

func TestAnalyzeGroupedPackageImportsAndShortNames(t *testing.T) {
	source := `module main

import (
    "platform/linux/amd64"
    "fmt"
)

fn main() int {
    discard fmt.Println("grouped")
    return int(amd64.SysCall.Write)
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-grouped-import-test/main.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for grouped package imports:\n%s", strings.Join(messages, "\n"))
}

func TestAnalyzeAllowsCoreStringImpl(t *testing.T) {
	source := `module string

impl string {
	fn Len() uint {
		return self.Len
	}
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-core-test/sec/core/string.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for core string impl:\n%s", strings.Join(messages, "\n"))
}

func TestAnalyzeAllowsCoreTemporalImpls(t *testing.T) {
	for _, target := range []string{"date", "time", "datetime", "duration"} {
		t.Run(target, func(t *testing.T) {
			source := "module core\n\nimpl " + target + " {\n\tfn Identity() " + target + " { return self }\n}\n"
			uri := "file:///tmp/sec-lsp-core-temporal/sec/core/" + target + ".sec"
			if reported := analyze(uri, source); len(reported) != 0 {
				t.Fatalf("analyze returned diagnostics for core %s impl: %+v", target, reported)
			}
		})
	}
}

func TestAnalyzeAllowsCoreCollectionImpls(t *testing.T) {
	targets := []struct {
		name   string
		target string
	}{
		{name: "list", target: "list[T]"},
		{name: "map", target: "map[K, V]"},
		{name: "set", target: "set[T]"},
	}
	for _, test := range targets {
		t.Run(test.name, func(t *testing.T) {
			source := "module core\n\nimpl " + test.target + " {\n\tfn CoreMarker() void {}\n}\n"
			uri := "file:///tmp/sec-lsp-core-collection/sec/core/" + test.name + ".sec"
			if reported := analyze(uri, source); len(reported) != 0 {
				t.Fatalf("analyze returned diagnostics for core %s impl: %+v", test.name, reported)
			}
		})
	}
}

func TestAnalyzeLoadsCoreLibrary(t *testing.T) {
	source := `module main

fn IsBlank(value: string) bool {
	return value.IsEmpty
}
`

	diagnostics := analyze("file:///tmp/sec-lsp-core-load-test/main.sec", source)
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	t.Fatalf("analyze returned diagnostics for core method without import:\n%s", strings.Join(messages, "\n"))
}

func TestAnalyzeUsesCoreStringSplitIteratorInForLoop(t *testing.T) {
	source := `module main

fn VisitParts(value: string) void {
	for part in value.Split(";") {
		let typed: string := part
		discard typed
	}
}
`

	if reported := analyze("file:///tmp/sec-lsp-core-iterator/main.sec", source); len(reported) != 0 {
		t.Fatalf("analyze returned diagnostics for string split iteration: %+v", reported)
	}
}

func TestAnalyzeAcceptsContextualNotInMembership(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", "sema", "in_not_in.sec"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if reported := analyze(uriFromPath(path), string(source)); len(reported) != 0 {
		t.Fatalf("analyze returned diagnostics for contextual not-in membership: %+v", reported)
	}
}

// Iterator[T] is compiler-known in the shared frontend, including while the
// defining core source itself is the active LSP document. Keep this regression
// deliberately focused: string.sec may contain unrelated work in progress and
// this test must neither bless nor require fixes for those diagnostics.
func TestAnalyzeCoreStringRecognizesCompilerKnownIterator(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "sec", "core", "string.sec"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	reported := analyze("file://"+filepath.ToSlash(path), string(source))
	for _, diagnostic := range reported {
		if strings.Contains(diagnostic.Message, "unknown type Iterator") {
			t.Fatalf("compiler-known Iterator[T] was unknown in core string source: %+v", reported)
		}
	}
}

func TestAnalyzeRejectsMethodGenericInterfaceRequirement(t *testing.T) {
	source := `module main

interface Mapper[T] {
	fn Map[U](value: T) U
}
`

	reported := analyze("file:///tmp/sec-lsp-interface-method-generics/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "interface method Map cannot declare method-level generic parameters") {
		t.Fatalf("analyze returned wrong interface method generic diagnostics: %+v", reported)
	}
}

func TestAnalyzePublishesConjoinedGenericConstraintFailure(t *testing.T) {
	source := `module main

interface First {}
interface Second {}

type OnlyFirst struct {}
impl OnlyFirst implements First {}

fn Accept[T: First & Second](value: T) T {
	return value
}

fn Use(value: OnlyFirst) void {
	discard Accept(value)
}
`
	reported := analyze("file:///tmp/sec-lsp-multiple-generic-constraints/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "type OnlyFirst does not satisfy constraint Second for T") {
		t.Fatalf("analyze returned wrong multiple-constraint diagnostics: %+v", reported)
	}
}

func TestAnalyzeRejectsDirectBoolMatchWithIfElseGuidance(t *testing.T) {
	source := `module main

fn Choose(ready: bool) int {
	return match ready {
		_ => 1
	}
}
`

	reported := analyze("file:///tmp/sec-lsp-bool-match/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "match subject cannot be bool; use if and else") {
		t.Fatalf("analyze returned wrong direct bool match diagnostics: %+v", reported)
	}
}

func TestAnalyzeReportsFocusedWhileElseDiagnostic(t *testing.T) {
	source := `module main

fn Poll(running: bool) void {
	while running {
		continue
	} else {
		return
	}
	let result: int := 1
}
`

	reported := analyze("file:///tmp/sec-lsp-while-else/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "while ... else is not part of Sec 0.1; use explicit state after the loop") {
		t.Fatalf("analyze returned wrong while-else diagnostics: %+v", reported)
	}
}

func TestAnalyzeReportsFocusedDoWhileDiagnostic(t *testing.T) {
	source := `module main

fn Poll(running: bool) void {
	do {
		continue
	} while running
	let result: int := 1
}
`

	reported := analyze("file:///tmp/sec-lsp-do-while/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "do ... while is not part of Sec 0.1; execute the first iteration explicitly") {
		t.Fatalf("analyze returned wrong do-while diagnostics: %+v", reported)
	}
}

func TestAnalyzeReportsFocusedLabeledLoopControlDiagnostics(t *testing.T) {
	source := `module main

fn Poll(running: bool) void {
	while running {
		break outer
		continue inner
	}
}
`

	reported := analyze("file:///tmp/sec-lsp-labeled-loop-control/main.sec", source)
	if len(reported) != 2 ||
		!strings.Contains(reported[0].Message, "labeled break is not part of Sec 0.1; remove label outer") ||
		!strings.Contains(reported[1].Message, "labeled continue is not part of Sec 0.1; remove label inner") {
		t.Fatalf("analyze returned wrong labeled loop-control diagnostics: %+v", reported)
	}
}

func TestAnalyzeReportsFocusedWhileDeclarationHeaderDiagnostic(t *testing.T) {
	source := `module main

fn Poll() void {
	while let ready := true {
		return
	}
	let result: int := 1
}
`

	reported := analyze("file:///tmp/sec-lsp-while-declaration/main.sec", source)
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "declaration is not allowed in while condition; declare the value before the loop") {
		t.Fatalf("analyze returned wrong while declaration diagnostics: %+v", reported)
	}
}

func TestLSPSourceIncludePathsLoadsProjectImportsFromSecProjectRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".sec"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".sec", "sec.toml"), []byte("[project]\nname = \"sample\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(dir, "cmd", "sec", "main.sec")
	if err := os.MkdirAll(filepath.Dir(sourceFile), 0755); err != nil {
		t.Fatal(err)
	}
	imported := filepath.Join(dir, "lexer", "token.sec")
	if err := os.MkdirAll(filepath.Dir(imported), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imported, []byte("module token\n"), 0644); err != nil {
		t.Fatal(err)
	}

	paths := sourceIncludePaths("lexer/token", sourceFile)
	if len(paths) != 1 || paths[0] != imported {
		t.Fatalf("project import paths = %#v, want %#v", paths, []string{imported})
	}
}

// Standard-library logical imports must resolve through sec/stdlib before
// project fallback so their qualified declarations reach Sema diagnostics.
//
// Rules:
//   - rules/projects/modules.md — § 8 "Import roots"
//   - rules/projects/modules.md — § 9 "Import resolution"
//   - rules/tooling/lsp.md — "Project and source integration"
func TestAnalyzeLoadsNestedStandardLibraryImport(t *testing.T) {
	dir := t.TempDir()
	stdlibModule := filepath.Join(dir, "sec", "stdlib", "net", "url")
	if err := os.MkdirAll(stdlibModule, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stdlibModule, "url.sec"), []byte("module url\n\ntype URL string\n"), 0644); err != nil {
		t.Fatal(err)
	}

	sourcePath := filepath.Join(dir, "app", "main.sec")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0755); err != nil {
		t.Fatal(err)
	}
	source := `module main

import "net/url"

fn Identity(value: url.URL) url.URL {
	return value
}
`
	reported := analyze(uriFromPath(sourcePath), source)
	if len(reported) != 0 {
		t.Fatalf("nested stdlib import produced false diagnostics: %+v", reported)
	}

	paths := sourceIncludePaths("net/url", sourcePath)
	if len(paths) != 1 || paths[0] != filepath.Join(stdlibModule, "url.sec") {
		t.Fatalf("net/url paths = %#v, want stdlib module source", paths)
	}
}

func TestAnalyzeReportsStructuredUnresolvedImport(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sec", "stdlib"), 0755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "app", "main.sec")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0755); err != nil {
		t.Fatal(err)
	}
	source := "module main\n\nimport \"missing/module\"\n"
	reported := analyze(uriFromPath(sourcePath), source)
	if len(reported) != 1 {
		t.Fatalf("unresolved import diagnostics = %+v, want one", reported)
	}
	got := reported[0]
	wantStart := offsetPosition(source, strings.Index(source, "\"missing/module\""))
	if got.Code != diagnostics.UnresolvedImport || got.Severity != 1 ||
		got.Range.Start != wantStart || got.Range.End.Character-wantStart.Character != len("\"missing/module\"") ||
		!strings.Contains(got.Message, `unresolved import "missing/module"`) ||
		!strings.Contains(got.Message, "help: Verify the canonical import path") {
		t.Fatalf("unresolved import diagnostic = %+v", got)
	}
}

func TestAnalyzeDoesNotMisclassifyMalformedImportAsUnresolved(t *testing.T) {
	source := "module main\n\nimport \"../invalid\"\n"
	for _, reported := range analyze("file:///tmp/sec-lsp-invalid-import/main.sec", source) {
		if reported.Code == diagnostics.UnresolvedImport {
			t.Fatalf("malformed import also produced unresolved-import diagnostic: %+v", reported)
		}
	}
}

func TestLSPSourceIncludePathsLoadsIOPackageFiles(t *testing.T) {
	paths := sourceIncludePaths("io", "")
	wants := map[string]bool{
		"write.linux.amd64.sec": false,
		"file.linux.amd64.sec":  false,
	}
	for _, path := range paths {
		if _, exists := wants[filepath.Base(path)]; exists {
			wants[filepath.Base(path)] = true
		}
	}
	for path, found := range wants {
		if !found {
			t.Fatalf("io package missing %s: %#v", path, paths)
		}
	}
}

func TestSemaDiagnosticIncludesCodeAndHelp(t *testing.T) {
	diagnostic := semaDiagnostic(sema.Error{
		ID:       diagnostics.LargeValueParameter,
		Severity: diagnostics.SeverityInformation,
		Help:     "Pass the parameter by shared reference.",
		Message:  "parameter \"frame\" passes large value Frame by value",
		Line:     4,
		Column:   12,
	}, 2, "\n\n\n           frame")

	if diagnostic.Code != diagnostics.LargeValueParameter {
		t.Fatalf("wrong diagnostic code. got=%q want=%s", diagnostic.Code, diagnostics.LargeValueParameter)
	}
	if diagnostic.Severity != 3 {
		t.Fatalf("wrong diagnostic severity. got=%d want=3", diagnostic.Severity)
	}
	if !strings.Contains(diagnostic.Message, "parameter \"frame\" passes large value Frame by value") {
		t.Fatalf("missing diagnostic message. got=%q", diagnostic.Message)
	}
	if !strings.Contains(diagnostic.Message, "help: Pass the parameter by shared reference.") {
		t.Fatalf("missing diagnostic help. got=%q", diagnostic.Message)
	}
}

func TestConstantIntegerOverflowReachesLSPAsWarning(t *testing.T) {
	items := analyze("file:///tmp/sec-lsp-overflow-warning/main.sec", `module main

fn Value() int8 {
	return int8(127) + int8(1)
}
`)
	if len(items) != 1 {
		t.Fatalf("diagnostics = %+v, want one S1023 warning", items)
	}
	item := items[0]
	if item.Code != diagnostics.OperatorIntegerOverflow || item.Severity != 2 ||
		!strings.Contains(item.Message, "may overflow") || !strings.Contains(item.Message, "checked runtime semantics") {
		t.Fatalf("incomplete S1023 LSP warning: %+v", item)
	}
}

func TestUnreachableStatementDiagnosticReachesLSP(t *testing.T) {
	items := analyze("", "module main\nfn Value() int {\n    return 1\n    let unused := 2\n}\n")
	for _, item := range items {
		if item.Code != diagnostics.UnreachableStatement {
			continue
		}
		if item.Severity != 1 || !strings.Contains(item.Message, "unreachable statement") ||
			!strings.Contains(item.Message, "help: A preceding statement ends this block on every path.") ||
			item.Range.Start.Line != 3 {
			t.Fatalf("incomplete S3001 LSP diagnostic: %+v", item)
		}
		return
	}
	t.Fatalf("missing S3001 LSP diagnostic: %+v", items)
}

func TestReservedDeclarationNameDiagnosticReachesLSP(t *testing.T) {
	items := analyze("", "module main\nlet map := 1\n")
	for _, item := range items {
		if item.Code == diagnostics.ReservedDeclarationName {
			if item.Severity != 1 || item.Range.Start.Line != 1 || item.Range.Start.Character != 4 {
				t.Fatalf("reserved-name diagnostic = %+v", item)
			}
			return
		}
	}
	t.Fatalf("missing %s in %+v", diagnostics.ReservedDeclarationName, items)
}

func TestImmutableRequiresInitializerDiagnosticReachesLSP(t *testing.T) {
	items := analyze("", "module main\nfn Test() void {\n    let count: int\n}\n")
	for _, item := range items {
		if item.Code != diagnostics.ImmutableRequiresInitializer {
			continue
		}
		if item.Severity != 1 || item.Range.Start.Line != 2 || item.Range.Start.Character != 8 ||
			!strings.Contains(item.Message, `immutable binding "count" requires an initializer`) ||
			!strings.Contains(item.Message, "help: initialize the immutable binding explicitly") {
			t.Fatalf("immutable initializer LSP diagnostic = %+v", item)
		}
		return
	}
	t.Fatalf("missing %s in %+v", diagnostics.ImmutableRequiresInitializer, items)
}

// Obsolete storage-site contracts retain one stable Sema/LSP diagnostic and a
// migration hint toward named constrained types.
//
// Rule: rules/types/contracts.md — "Core rule".
func TestStorageSiteContractDiagnosticReachesLSP(t *testing.T) {
	items := analyze("", "module main\nfn Test() void {\n    let mut score: int range 0..100 := 50\n}\n")
	for _, item := range items {
		if item.Code != diagnostics.StorageSiteContract {
			continue
		}
		if item.Severity != 1 || item.Range.Start.Line != 2 ||
			!strings.Contains(item.Message, "contracts belong to named types") ||
			!strings.Contains(item.Message, "help: declare a named constrained type") {
			t.Fatalf("storage-site contract LSP diagnostic = %+v", item)
		}
		return
	}
	t.Fatalf("missing %s in %+v", diagnostics.StorageSiteContract, items)
}

func TestUnattachedAttributeDiagnosticReachesLSP(t *testing.T) {
	items := analyze("", "module main\n@noPanic\n")
	if len(items) != 1 {
		t.Fatalf("unattached attribute diagnostics = %+v", items)
	}
	item := items[0]
	if item.Code != diagnostics.UnattachedAttribute || item.Severity != 1 ||
		item.Range.Start.Line != 1 || item.Range.Start.Character != 1 || item.Range.End.Character != 8 ||
		!strings.Contains(item.Message, "attribute @noPanic is not attached to a statement") {
		t.Fatalf("unattached attribute LSP diagnostic = %+v", item)
	}
}

func TestForbiddenTrySuccessHandlerDiagnosticReachesLSP(t *testing.T) {
	source := "module main\nfn Source() Result[int, ArithmeticError] { return Ok(1) }\nfn Use() int {\n    return try Source() {\n        Ok(value) => value\n        Err(error) => 0\n    }\n}\n"
	items := analyze("", source)
	for _, item := range items {
		if item.Code != diagnostics.ForbiddenTrySuccessHandler {
			continue
		}
		if item.Severity != 1 || item.Range.Start.Line != 4 || item.Range.Start.Character != 8 ||
			!strings.Contains(item.Message, "Ok(...) is a success handler") ||
			!strings.Contains(item.Message, "help: remove the Ok arm, or use match to handle both Ok and Err explicitly") {
			t.Fatalf("forbidden try success handler LSP diagnostic = %+v", item)
		}
		return
	}
	t.Fatalf("missing %s in %+v", diagnostics.ForbiddenTrySuccessHandler, items)
}

func TestParserDiagnosticIncludesCode(t *testing.T) {
	diagnostic := parserDiagnostic("no prefix parse function for \"}\" at 3:1")

	if diagnostic.Code != diagnostics.ParserSyntaxError {
		t.Fatalf("wrong diagnostic code. got=%q want=%s", diagnostic.Code, diagnostics.ParserSyntaxError)
	}
	if diagnostic.Severity != 1 {
		t.Fatalf("wrong diagnostic severity. got=%d want=1", diagnostic.Severity)
	}
}

func TestStructuredParserDiagnosticUsesFocusedCodeAndTokenRange(t *testing.T) {
	token := lexer.Token{Type: lexer.ASSIGN, Lexeme: "=", Line: 5, Column: 16}
	diagnostic := structuredParserDiagnostic(parser.Diagnostic{
		ID:         diagnostics.AssignmentInCondition,
		Message:    "assignment in while condition at 5:16",
		Primary:    token,
		Unexpected: &token,
	}, "\n\n\n\n               =")

	if diagnostic.Code != diagnostics.AssignmentInCondition {
		t.Fatalf("wrong diagnostic code. got=%q want=%s", diagnostic.Code, diagnostics.AssignmentInCondition)
	}
	if diagnostic.Range.Start.Line != 4 || diagnostic.Range.Start.Character != 15 {
		t.Fatalf("wrong diagnostic start: %+v", diagnostic.Range.Start)
	}
}

func TestStructuredParserDiagnosticMapsScalarColumnsAndWidthsToUTF16(t *testing.T) {
	text := "/*💥*/ $"
	token := lexer.Token{Type: lexer.ILLEGAL, Lexeme: "💥", Line: 1, Column: 3}
	diagnostic := structuredParserDiagnostic(parser.Diagnostic{
		ID:      diagnostics.LexerInvalidSourceCharacter,
		Message: "invalid source character",
		Primary: token,
	}, text)
	want := lspRange{
		Start: position{Line: 0, Character: 2},
		End:   position{Line: 0, Character: 4},
	}
	if diagnostic.Range != want {
		t.Fatalf("UTF-16 diagnostic range = %+v, want %+v", diagnostic.Range, want)
	}
}

func TestSemaDiagnosticMapsScalarSpanToUTF16(t *testing.T) {
	diagnostic := semaDiagnostic(sema.Error{
		ID:        diagnostics.LargeValueParameter,
		Message:   "unknown name",
		Line:      1,
		Column:    2,
		EndLine:   1,
		EndColumn: 6,
	}, 1, "😀Name")
	want := lspRange{
		Start: position{Line: 0, Character: 2},
		End:   position{Line: 0, Character: 6},
	}
	if diagnostic.Range != want {
		t.Fatalf("Sema UTF-16 diagnostic range = %+v, want %+v", diagnostic.Range, want)
	}
}

func TestLSPSourcePositionsRoundTripUTF16AndPhysicalLineEndings(t *testing.T) {
	source := "A😀B\r\nC😀D\rE😀F\n"
	tests := []struct {
		offset int
		want   position
	}{
		{strings.Index(source, "A"), position{Line: 0, Character: 0}},
		{strings.Index(source, "B"), position{Line: 0, Character: 3}},
		{strings.Index(source, "C"), position{Line: 1, Character: 0}},
		{strings.Index(source, "D"), position{Line: 1, Character: 3}},
		{strings.Index(source, "E"), position{Line: 2, Character: 0}},
		{strings.Index(source, "F"), position{Line: 2, Character: 3}},
		{len(source), position{Line: 3, Character: 0}},
	}
	for _, test := range tests {
		if got := offsetPosition(source, test.offset); got != test.want {
			t.Fatalf("offsetPosition(%d) = %+v, want %+v", test.offset, got, test.want)
		}
		if got := lineCharToOffset(source, test.want.Line, test.want.Character); got != test.offset {
			t.Fatalf("lineCharToOffset(%+v) = %d, want %d", test.want, got, test.offset)
		}
	}
	if got := lineCharToOffset(source, 0, 2); got != strings.Index(source, "😀") {
		t.Fatalf("position inside surrogate pair = %d, want scalar start %d", got, strings.Index(source, "😀"))
	}
}

func TestTokenRangesUseUTF16AndSpanMultilineComments(t *testing.T) {
	unicodeSource := "😀Name"
	identifier := lexer.Token{Type: lexer.IDENT, Lexeme: "Name", Line: 1, Column: 2}
	if got, want := tokenRange(unicodeSource, identifier), (lspRange{
		Start: position{Line: 0, Character: 2},
		End:   position{Line: 0, Character: 6},
	}); got != want {
		t.Fatalf("Unicode token range = %+v, want %+v", got, want)
	}

	commentSource := "module main\r\n/** alpha\r\nbeta */\rfn Ready() void {}\n"
	token, ok := sourceTokenAtPosition("", commentSource, position{Line: 2, Character: 2})
	if !ok || token.Type != lexer.COMMENT {
		t.Fatalf("multiline documentation comment lookup = (%+v, %t)", token, ok)
	}
	rng := tokenRange(commentSource, token)
	if rng.Start != (position{Line: 1, Character: 0}) || rng.End != (position{Line: 2, Character: 7}) {
		t.Fatalf("multiline comment range = %+v", rng)
	}
}

func TestDocumentHighlightsUseUTF16AfterAstralScalar(t *testing.T) {
	source := `module main

fn Value() int { return 1 }
fn Use() int { let note := "😀"; return Value() }
`
	use := strings.LastIndex(source, "Value")
	highlights := documentHighlightsForSource("", source, offsetPosition(source, use))
	if len(highlights) != 2 {
		t.Fatalf("highlights = %+v, want declaration and use", highlights)
	}
	want := offsetPosition(source, use)
	found := false
	for _, highlight := range highlights {
		if highlight.Range.Start == want {
			found = true
			if highlight.Range.End.Character != want.Character+utf16TextLength("Value") {
				t.Fatalf("highlight range = %+v", highlight.Range)
			}
		}
	}
	if !found {
		t.Fatalf("missing UTF-16 use highlight at %+v: %+v", want, highlights)
	}
}

func TestAnalyzePublishesEscapeDiagnosticRange(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/escape_diagnostics_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range analyze("file:///tmp/escapes.sec", string(input)) {
		if d.Code == diagnostics.LexerUnknownEscape && d.Range.Start.Line == 3 {
			if d.Range.Start.Character != 20 || d.Range.End.Character != 22 || d.Severity != 1 {
				t.Fatalf("wrong escape range: %+v", d)
			}
			return
		}
	}
	t.Fatal("missing unknown escape diagnostic")
}

func TestAnalyzePublishesMalformedBaseLiteralDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/malformed_base_literals_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, diagnostic := range analyze("file:///tmp/malformed_base_literals_invalid.sec", string(input)) {
		counts[diagnostic.Code]++
	}
	if counts[diagnostics.LexerMalformedBaseLiteral] != 2 || counts[diagnostics.LexerInvalidBaseDigit] != 2 || counts[diagnostics.LexerInvalidDigitSeparator] != 1 {
		t.Fatalf("LSP malformed base diagnostic counts = %+v", counts)
	}
}

func TestAnalyzePublishesInvalidNumericSuffixDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/invalid_numeric_suffix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, diagnostic := range analyze("file:///tmp/invalid_numeric_suffix_invalid.sec", string(input)) {
		if diagnostic.Code == diagnostics.LexerInvalidNumericSuffix {
			count++
		}
	}
	if count != 6 {
		t.Fatalf("LSP invalid numeric suffix count = %d, want 6", count)
	}
}

func TestAnalyzePublishesMissingExponentDigitsDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/missing_exponent_digits_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	items := analyze("file:///tmp/missing_exponent_digits_invalid.sec", string(input))
	for _, diagnostic := range items {
		if diagnostic.Code == diagnostics.LexerMissingExponentDigits {
			count++
		}
	}
	if len(items) != 5 || count != 5 {
		t.Fatalf("LSP missing exponent diagnostics = %+v, want exactly five L1014 diagnostics", items)
	}
}

func TestAnalyzePublishesMalformedDecimalCandidateMatrix(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/malformed_decimal_candidates_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/malformed_decimal_candidates_invalid.sec", string(input))
	counts := map[string]int{}
	for _, diagnostic := range items {
		counts[diagnostic.Code]++
	}
	if len(items) != 11 ||
		counts[diagnostics.LexerInvalidDigitSeparator] != 4 ||
		counts[diagnostics.LexerInvalidNumericSuffix] != 4 ||
		counts[diagnostics.LexerMissingExponentDigits] != 3 {
		t.Fatalf("LSP malformed decimal diagnostics = %+v", items)
	}
}

func TestAnalyzePublishesUnterminatedBlockCommentDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_block_comment_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/unterminated_block_comment_invalid.sec", string(input))
	if len(items) != 1 || items[0].Code != diagnostics.LexerUnterminatedBlockComment {
		t.Fatalf("LSP unterminated block comment diagnostics = %+v", items)
	}
	want := lspRange{
		Start: position{Line: 7, Character: 0},
		End:   position{Line: 10, Character: 0},
	}
	if items[0].Range != want {
		t.Fatalf("LSP unterminated block comment range = %+v, want %+v", items[0].Range, want)
	}
}

func TestAnalyzePublishesUnterminatedOrdinaryStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_ordinary_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/unterminated_ordinary_string_invalid.sec", string(input))
	if len(items) != 1 || items[0].Code != diagnostics.LexerUnterminatedOrdinaryString {
		t.Fatalf("LSP unterminated ordinary string diagnostics = %+v", items)
	}
	want := lspRange{
		Start: position{Line: 2, Character: 14},
		End:   position{Line: 2, Character: 36},
	}
	if items[0].Range != want {
		t.Fatalf("LSP unterminated ordinary string range = %+v, want %+v", items[0].Range, want)
	}
}

func TestAnalyzePublishesUnterminatedRawStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_raw_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/unterminated_raw_string_invalid.sec", string(input))
	if len(items) != 1 || items[0].Code != diagnostics.LexerUnterminatedRawString {
		t.Fatalf("LSP unterminated raw string diagnostics = %+v", items)
	}
	want := lspRange{
		Start: position{Line: 6, Character: 14},
		End:   position{Line: 9, Character: 0},
	}
	if items[0].Range != want {
		t.Fatalf("LSP unterminated raw string range = %+v, want %+v", items[0].Range, want)
	}
}

func TestAnalyzePublishesUnterminatedCharacterLiteralDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_character_literal_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/unterminated_character_literal_invalid.sec", string(input))
	if len(items) != 1 || items[0].Code != diagnostics.LexerUnterminatedCharacterLiteral {
		t.Fatalf("LSP unterminated character literal diagnostics = %+v", items)
	}
	want := lspRange{
		Start: position{Line: 2, Character: 14},
		End:   position{Line: 2, Character: 16},
	}
	if items[0].Range != want {
		t.Fatalf("LSP unterminated character literal range = %+v, want %+v", items[0].Range, want)
	}
}

func TestAnalyzePublishesUnterminatedInterpolatedStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_interpolated_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/unterminated_interpolated_string_invalid.sec", string(input))
	if len(items) != 1 || items[0].Code != diagnostics.LexerUnterminatedInterpolatedString {
		t.Fatalf("LSP unterminated interpolated string diagnostics = %+v", items)
	}
	want := lspRange{
		Start: position{Line: 2, Character: 14},
		End:   position{Line: 2, Character: 28},
	}
	if items[0].Range != want {
		t.Fatalf("LSP unterminated interpolated string range = %+v, want %+v", items[0].Range, want)
	}
}

func TestAnalyzePublishesInvalidSourceCharacterDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/invalid_source_character_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/invalid_source_character_invalid.sec", string(input))
	if len(items) != 2 || items[0].Code != diagnostics.LexerInvalidSourceCharacter || items[1].Code != diagnostics.LexerInvalidSourceCharacter {
		t.Fatalf("LSP invalid source character diagnostics = %+v", items)
	}
	wants := []lspRange{
		{Start: position{Line: 2, Character: 7}, End: position{Line: 2, Character: 8}},
		{Start: position{Line: 3, Character: 17}, End: position{Line: 3, Character: 18}},
	}
	for index, want := range wants {
		if items[index].Range != want {
			t.Fatalf("LSP invalid source character range %d = %+v, want %+v", index, items[index].Range, want)
		}
	}
}

func TestAnalyzePublishesUnimplementedFunctionHelp(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/function_stubs_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	items := analyze("file:///tmp/stubs.sec", string(input))
	count := 0
	for _, item := range items {
		if item.Code != diagnostics.ParserUnimplementedFunction {
			continue
		}
		count++
		if item.Severity != 1 || !strings.Contains(item.Message, "has been declared with a signature, but its body is missing.") {
			t.Fatalf("wrong diagnostic: %+v", item)
		}
		if strings.HasPrefix(item.Message, "Unimplemented function fnName") && (item.Range.Start.Line != 2 || item.Range.Start.Character != 3 || item.Range.End.Character != 9) {
			t.Fatalf("wrong name range: %+v", item)
		}
	}
	if count != 6 {
		t.Fatalf("expected six stub diagnostics: %+v", items)
	}
}

func TestAnalyzePublishesInterpolationExpressionDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/interpolation_parts_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	diags := analyze("file:///tmp/parts.sec", string(input))
	if len(diags) != 3 {
		t.Fatalf("diagnostics: %+v", diags)
	}
	for _, d := range diags {
		if d.Range.Start.Line != 3 || d.Range.Start.Character < 19 || d.Severity != 1 {
			t.Fatalf("incorrect interpolation diagnostic: %+v", d)
		}
	}
}

func TestAnalyzePublishesSemanticDiagnosticsInsideInterpolation(t *testing.T) {
	source := `module main

fn Render() string {
	return $"missing={missing}"
}
`
	diagnostics := analyze("file:///tmp/interpolation-sema.sec", source)
	start := strings.Index(sourceLine(source, 3), "missing}")
	for _, diagnostic := range diagnostics {
		if !strings.Contains(diagnostic.Message, "undefined variable missing") {
			continue
		}
		if diagnostic.Range.Start.Line != 3 || diagnostic.Range.Start.Character != start || diagnostic.Range.End.Character != start+len("missing") {
			t.Fatalf("interpolation semantic diagnostic range = %+v", diagnostic)
		}
		return
	}
	t.Fatalf("missing interpolation semantic diagnostic: %+v", diagnostics)
}

func TestAnalyzePublishesInvalidInterpolationContractDiagnostic(t *testing.T) {
	source := `module main

type Packet struct { value: int, }

fn Render(packet: Packet) string {
	return $"packet={packet}"
}
`
	items := analyze("file:///tmp/interpolation-contract.sec", source)
	start := strings.Index(sourceLine(source, 5), "packet}")
	for _, diagnostic := range items {
		if diagnostic.Code != diagnostics.OperatorInvalidInterpolationValue {
			continue
		}
		if diagnostic.Range.Start.Line != 5 || diagnostic.Range.Start.Character != start || diagnostic.Range.End.Character != start+len("packet") {
			t.Fatalf("invalid interpolation diagnostic range = %+v", diagnostic)
		}
		return
	}
	t.Fatalf("missing invalid interpolation diagnostic: %+v", items)
}

func TestAnalyzePublishesIdentifierNFCDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/identifier_nfc_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, diagnostic := range analyze("file:///tmp/identifier_nfc_invalid.sec", string(input)) {
		if diagnostic.Code != diagnostics.LexerNonNFCIdentifier {
			continue
		}
		count++
		if diagnostic.Severity != 1 || diagnostic.Range.Start.Character != 8 || (diagnostic.Range.Start.Line != 3 && diagnostic.Range.Start.Line != 4) {
			t.Fatalf("incorrect NFC diagnostic severity or position: %+v", diagnostic)
		}
		if !strings.Contains(diagnostic.Message, "NFC spelling") {
			t.Fatalf("missing NFC suggestion: %+v", diagnostic)
		}
	}
	if count != 2 {
		t.Fatalf("published %d NFC diagnostics, want 2", count)
	}
}

func TestAnalyzePublishesFocusedWhileAssignmentDiagnostic(t *testing.T) {
	source := `module main

fn main() void {
    let mut running: bool := false
    while running = true {
        break
    }
}
`
	diagnosticsResult := analyze("file:///tmp/main.sec", source)
	if len(diagnosticsResult) != 1 {
		t.Fatalf("diagnostics = %+v, want one parser diagnostic", diagnosticsResult)
	}
	if diagnosticsResult[0].Code != diagnostics.AssignmentInCondition {
		t.Fatalf("diagnostic code = %q, want %s", diagnosticsResult[0].Code, diagnostics.AssignmentInCondition)
	}
	if diagnosticsResult[0].Range.Start.Line != 4 || diagnosticsResult[0].Range.Start.Character != 18 {
		t.Fatalf("diagnostic range = %+v", diagnosticsResult[0].Range)
	}
}

// TestAnalyzePublishesMoveOnlyIndexedReturnDiagnostic proves that the LSP uses
// the canonical ownership diagnostic for an invalid ordinary element read at a
// transferring return boundary.
//
// Rules:
//   - rules/collections/collections.md — "Move-only indexed reads"
//   - rules/tooling/lsp.md — semantic diagnostics
func TestAnalyzePublishesMoveOnlyIndexedReturnDiagnostic(t *testing.T) {
	source, err := os.ReadFile("../../testdata/semantic_ir/package14_unsupported/move_only_read_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	reported := analyze("file:///tmp/sec-lsp-array-ownership/main.sec", string(source))
	if len(reported) != 1 {
		t.Fatalf("diagnostics = %+v, want one ownership diagnostic", reported)
	}
	diagnostic := reported[0]
	if diagnostic.Code != diagnostics.ImplicitMoveDisallowed {
		t.Fatalf("diagnostic code = %q, want %s", diagnostic.Code, diagnostics.ImplicitMoveDisallowed)
	}
	want := "cannot return Token element values[0] by ordinary indexing because it is not implicitly copyable"
	if !strings.Contains(diagnostic.Message, want) || !strings.Contains(diagnostic.Message, "help: move the containing collection or return a reference to the element") {
		t.Fatalf("diagnostic message = %q, want ownership message and help", diagnostic.Message)
	}
	if diagnostic.Range.Start.Line != 6 || diagnostic.Range.Start.Character != 17 {
		t.Fatalf("diagnostic start = %+v, want line 6 character 17", diagnostic.Range.Start)
	}
}

// TestAnalyzePublishesMoveOnlyIndexedResultReturnDiagnostics proves that both
// terminal Result arms retain the ordinary-index ownership restriction and
// publish the canonical diagnostic through the LSP.
//
// Rules:
//   - rules/collections/collections.md — "Move-only indexed reads"
//   - rules/memory/copy_move.md — §10.3 "Result construction"
//   - rules/tooling/lsp.md — semantic diagnostics
func TestAnalyzePublishesMoveOnlyIndexedResultReturnDiagnostics(t *testing.T) {
	source, err := os.ReadFile("../../testdata/semantic_ir/package14_unsupported/move_only_result_read_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	reported := analyze("file:///tmp/sec-lsp-array-ownership/result.sec", string(source))
	if len(reported) != 2 {
		t.Fatalf("diagnostics = %+v, want Ok and Err ownership diagnostics", reported)
	}
	want := []struct {
		typeName  string
		line      int
		character int
	}{
		{typeName: "Token", line: 11, character: 20},
		{typeName: "MoveError", line: 15, character: 21},
	}
	for index, diagnostic := range reported {
		if diagnostic.Code != diagnostics.ImplicitMoveDisallowed {
			t.Fatalf("diagnostic %d code = %q, want %s", index, diagnostic.Code, diagnostics.ImplicitMoveDisallowed)
		}
		message := "cannot return " + want[index].typeName + " element values[0] by ordinary indexing because it is not implicitly copyable"
		if !strings.Contains(diagnostic.Message, message) || !strings.Contains(diagnostic.Message, "help: move the containing collection or return a reference to the element") {
			t.Fatalf("diagnostic %d message = %q, want ownership message and help", index, diagnostic.Message)
		}
		if diagnostic.Range.Start.Line != want[index].line || diagnostic.Range.Start.Character != want[index].character {
			t.Fatalf("diagnostic %d start = %+v, want line %d character %d", index, diagnostic.Range.Start, want[index].line, want[index].character)
		}
	}
}

// TestAnalyzePackage14UnsupportedFixturesRespectFrontendBoundary keeps LSP
// diagnostics distinct from the later Package 14 lowering capability boundary:
// frontend-invalid ownership operations are reported, while valid arrays,
// element borrows, slices and replacement remain valid source programs.
//
// Rules:
//   - rules/collections/collections.md — "Move-only indexed reads"
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — section 103
//   - rules/tooling/lsp.md — semantic diagnostics
func TestAnalyzePackage14UnsupportedFixturesRespectFrontendBoundary(t *testing.T) {
	directory := "../../testdata/semantic_ir/package14_unsupported"
	frontendErrors := map[string]string{
		"move_only_spread_invalid.sec":      "unsupported consuming element reads",
		"element_move_out_invalid.sec":      "explicit indexed extraction is not implemented",
		"move_only_result_read_invalid.sec": "cannot return Token element values[0] by ordinary indexing",
	}
	frontendValid := []string{
		"array_to_slice_invalid.sec",
		"dynamic_array_invalid.sec",
		"mutable_element_borrow_invalid.sec",
		"nontrivial_destruction_invalid.sec",
		"nontrivial_replacement_invalid.sec",
		"shared_element_borrow_invalid.sec",
		"slice_value_invalid.sec",
	}
	for file, expected := range frontendErrors {
		t.Run(file, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join(directory, file))
			if err != nil {
				t.Fatal(err)
			}
			reported := analyze("file:///tmp/sec-lsp-p14-boundary/"+file, string(source))
			if len(reported) == 0 {
				t.Fatalf("missing frontend diagnostic containing %q", expected)
			}
			assertDiagnosticMessage(t, reported, expected)
		})
	}
	for _, file := range frontendValid {
		t.Run(file, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join(directory, file))
			if err != nil {
				t.Fatal(err)
			}
			if reported := analyze("file:///tmp/sec-lsp-p14-boundary/"+file, string(source)); len(reported) != 0 {
				t.Fatalf("valid source was confused with a lowering boundary: %+v", reported)
			}
		})
	}
}

func TestAnalyzeContinuesDeclarationAnalysisAfterRecoveredBodyError(t *testing.T) {
	source := `module core

impl string {
    fn Compare(other: string) int {
        let minimum := if true {
            1
        } else {
            2
        }
        return 0
    }

    fn StartsWith(prefix: string) bool { return true }
    fn StartsWith(prefix: string) bool { return false }
}`

	reported := analyze("file:///tmp/sec/core/recovery.sec", source)
	if len(reported) != 2 {
		t.Fatalf("diagnostics = %+v, want the parser error and duplicate signature only", reported)
	}
	assertDiagnosticMessage(t, reported, `no prefix parse function for "IF"`)
	assertDiagnosticMessage(t, reported, `duplicate function "string.StartsWith" with same signature`)
}

func TestTooManyArgumentsHighlightsFirstExtraExpression(t *testing.T) {
	source := `module core

fn Only(value: int) int { return value }

fn Use(second: int) int {
    return Only(1, second + 3)
}`

	reported := analyze("file:///tmp/sec/core/range.sec", source)
	for _, diagnostic := range reported {
		if !strings.Contains(diagnostic.Message, "function Only expects 1 arguments, got 2") {
			continue
		}
		want := lspRange{
			Start: position{Line: 5, Character: 19},
			End:   position{Line: 5, Character: 29},
		}
		if diagnostic.Range != want {
			t.Fatalf("extra argument range = %+v, want %+v", diagnostic.Range, want)
		}
		return
	}
	t.Fatalf("missing too-many-arguments diagnostic in %+v", reported)
}

func TestOwnershipMoveSyntaxEdit(t *testing.T) {
	tests := []struct {
		name          string
		source        string
		line          int
		column        int
		expectedOld   string
		expectedNew   string
		expectedTitle string
	}{
		{
			name:          "declaration",
			source:        "let second := first\n",
			line:          0,
			column:        14,
			expectedOld:   ":=",
			expectedNew:   ":<-",
			expectedTitle: "Change := to :<- to move the value (source becomes unavailable)",
		},
		{
			name:          "assignment",
			source:        "destination = source\n",
			line:          0,
			column:        14,
			expectedOld:   "=",
			expectedNew:   "<-",
			expectedTitle: "Change = to <- to move the value (source becomes unavailable)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reported := diagnostic{
				Range: lspRange{Start: position{Line: tt.line, Character: tt.column}},
				Code:  diagnostics.ImplicitMoveDisallowed,
			}
			edit, title, ok := ownershipMoveSyntaxEdit(tt.source, reported, false)
			if !ok || title != tt.expectedTitle {
				t.Fatalf("unexpected syntax edit: %v %s %+v", ok, title, edit)
			}
			start := lineCharToOffset(tt.source, edit.Range.Start.Line, edit.Range.Start.Character)
			end := lineCharToOffset(tt.source, edit.Range.End.Line, edit.Range.End.Character)
			if got := tt.source[start:end]; got != tt.expectedOld {
				t.Fatalf("edit replaces %q, want %q", got, tt.expectedOld)
			}
			if edit.NewText != tt.expectedNew {
				t.Fatalf("edit text = %q, want %q", edit.NewText, tt.expectedNew)
			}
		})
	}
}

func TestOwnershipCodeActionsIgnoreUnrelatedDiagnostics(t *testing.T) {
	actions := ownershipCodeActions("file:///tmp/main.sec", "let second := first\n", []diagnostic{{
		Range: lspRange{Start: position{Line: 0, Character: 14}},
		Code:  diagnostics.UnhandledMustUseResult,
	}})
	if len(actions) != 0 {
		t.Fatalf("got unexpected actions: %#v", actions)
	}
}

func TestDocumentSymbolsIncludeOutlineDeclarations(t *testing.T) {
	source := `module main

type User struct {
	id: int,
}

fn Ready() bool {
	return true
}

impl User {
	property Name: string {
		get {
			return ""
		}
	}

	fn Clear() void {
	}
}

impl extends User {
	fn Reset() void {
	}
}
`

	symbols := documentSymbolsForSource("", source)
	assertDocumentSymbolNames(t, symbols, []string{"main", "User", "Ready", "impl User", "impl extends User"})

	var implSymbol *documentSymbol
	for i := range symbols {
		if symbols[i].Name == "impl User" {
			implSymbol = &symbols[i]
			break
		}
	}
	if implSymbol == nil {
		t.Fatal("missing impl User outline symbol")
	}
	assertDocumentSymbolNames(t, implSymbol.Children, []string{"Name", "Clear"})
	assertDocumentSymbolRangesContainSelections(t, symbols)
}

func TestDocumentSymbolsIgnoreTypedNilStatements(t *testing.T) {
	statements := []ast.Statement{
		(*ast.ModuleStatement)(nil),
		(*ast.TypeDeclStatement)(nil),
		(*ast.UnitDeclStatement)(nil),
		(*ast.EnumDeclaration)(nil),
		(*ast.InterfaceDeclaration)(nil),
		(*ast.FunctionDeclaration)(nil),
		(*ast.StructStatement)(nil),
		(*ast.LetStatement)(nil),
		(*ast.LetGroupStatement)(nil),
		(*ast.ImplStatement)(nil),
	}

	for _, stmt := range statements {
		if symbol, ok := documentSymbolForStatement("", stmt); ok {
			t.Fatalf("typed nil statement produced symbol: %+v", symbol)
		}
	}
}

func TestSemanticTokensClassifyLineObjects(t *testing.T) {
	source := `module main

fn Check(myVar: bool) bool {
	if myVar != true {
		return false
	}
	return true
}
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 3, 1, 2, "keyword")  // if
	assertSemanticToken(t, tokens, 3, 4, 5, "variable") // myVar
	assertSemanticToken(t, tokens, 3, 10, 2, "operator")
	assertSemanticToken(t, tokens, 3, 13, 4, "keyword") // true
}

func TestSemanticTokensClassifyOnlyContextualXAsOperator(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lsp", "contextual_x_semantic_tokens.sec"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	tokens := decodeSemanticTokens(semanticTokensForSource(uriFromPath(path), string(source)))
	assertSemanticToken(t, tokens, 2, 12, 1, "variable") // parameter named x
	assertSemanticToken(t, tokens, 3, 24, 1, "operator") // contextual matrix multiplication
	assertSemanticToken(t, tokens, 4, 12, 1, "variable") // ordinary identifier use
}

func TestSemanticTokensClassifyContextualMembershipOperators(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lsp", "contextual_membership_semantic_tokens.sec"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	tokens := decodeSemanticTokens(semanticTokensForSource(uriFromPath(path), string(source)))
	assertSemanticToken(t, tokens, 2, 9, 3, "variable")  // parameter named not
	assertSemanticToken(t, tokens, 3, 13, 2, "keyword")  // iteration grammar in
	assertSemanticToken(t, tokens, 6, 13, 2, "operator") // membership in
	assertSemanticToken(t, tokens, 7, 15, 3, "variable") // ordinary identifier use
	assertSemanticToken(t, tokens, 9, 17, 3, "operator") // contextual not
	assertSemanticToken(t, tokens, 9, 21, 2, "operator") // compound operator's in
}

func TestSemanticTokensClassifyIncrementAndDecrementAliases(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "testdata", "parser", "increment_decrement_valid.sec"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	tokens := decodeSemanticTokens(semanticTokensForSource(uriFromPath(path), string(source)))
	assertSemanticToken(t, tokens, 4, 9, 2, "operator")
	assertSemanticToken(t, tokens, 5, 9, 2, "operator")
}

func TestHoverUsesResolvedContextualOperatorFacts(t *testing.T) {
	membershipPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lsp", "contextual_membership_semantic_tokens.sec"))
	if err != nil {
		t.Fatal(err)
	}
	membershipSourceBytes, err := os.ReadFile(membershipPath)
	if err != nil {
		t.Fatal(err)
	}
	membershipSource := string(membershipSourceBytes)
	membershipURI := uriFromPath(membershipPath)

	plainIn := strings.Index(membershipSource, "value in values") + len("value ")
	inHover, ok := hoverForSource(membershipURI, membershipSource, offsetPosition(membershipSource, plainIn))
	if !ok || !strings.Contains(inHover.Contents.Value, "`operator in`") || !strings.Contains(inHover.Contents.Value, "Right operand: `int[]`") || !strings.Contains(inHover.Contents.Value, "Result: `bool`") {
		t.Fatalf("membership hover = %+v, %v", inHover, ok)
	}

	notStart := strings.LastIndex(membershipSource, "not in")
	notHover, ok := hoverForSource(membershipURI, membershipSource, offsetPosition(membershipSource, notStart+1))
	if !ok || !strings.Contains(notHover.Contents.Value, "`operator not in`") || notHover.Range.Start.Character != 17 || notHover.Range.End.Character != 23 {
		t.Fatalf("not-in hover on not = %+v, %v", notHover, ok)
	}
	notInHover, ok := hoverForSource(membershipURI, membershipSource, offsetPosition(membershipSource, notStart+4))
	if !ok || notInHover.Contents.Value != notHover.Contents.Value || notInHover.Range != notHover.Range {
		t.Fatalf("not-in hover on in differs: %+v versus %+v", notHover, notInHover)
	}

	iterationIn := strings.Index(membershipSource, "item in values") + len("item ")
	if hover, ok := hoverForSource(membershipURI, membershipSource, offsetPosition(membershipSource, iterationIn)); ok {
		t.Fatalf("iteration in received operator hover: %+v", hover)
	}
	ordinaryNot := strings.Index(membershipSource, "return not") + len("return ")
	if hover, ok := hoverForSource(membershipURI, membershipSource, offsetPosition(membershipSource, ordinaryNot)); !ok || strings.Contains(hover.Contents.Value, "operator not") {
		t.Fatalf("ordinary not hover = %+v, %v", hover, ok)
	}

	matrixPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lsp", "contextual_x_semantic_tokens.sec"))
	if err != nil {
		t.Fatal(err)
	}
	matrixSourceBytes, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatal(err)
	}
	matrixSource := string(matrixSourceBytes)
	matrixOperator := strings.Index(matrixSource, "left x right") + len("left ")
	matrixHover, ok := hoverForSource(uriFromPath(matrixPath), matrixSource, offsetPosition(matrixSource, matrixOperator))
	if !ok || !strings.Contains(matrixHover.Contents.Value, "`operator x`") || !strings.Contains(matrixHover.Contents.Value, "Result: `matrix[int, 1, 1]`") {
		t.Fatalf("matrix x hover = %+v, %v", matrixHover, ok)
	}
}

func TestSemanticTokensClassifyNoCopyAttribute(t *testing.T) {
	source := `module main

@noCopy
type SessionID int
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 2, 1, 6, "modifier")
}

// rules/foundations/lexical_structure.md §§8, 22, and 23 require tooling to
// distinguish parser-established contextual roles without globally reserving
// their identifier spellings.
func TestSemanticTokensClassifyRemainingLexicalContexts(t *testing.T) {
	source := `/** Packet docs */
@future
type Count int multipleOf 2

type Wire struct {
    value: int ` + "`wire:\"value\"`" + `,
}

fn Work() void {}

fn Use() void {
    let a := spawn task Work()
    let b := try spawn thread Work() { Err(_) => { return } }
    let c := spawn process Work()
    match a {
        _ => {}
    }
}
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticTokenWithModifier(t, tokens, 0, 0, len("/** Packet docs */"), "comment", "documentation")
	assertSemanticToken(t, tokens, 1, 1, len("future"), "decorator")
	assertSemanticToken(t, tokens, 2, 15, len("multipleOf"), "modifier")
	assertSemanticTokenWithModifier(t, tokens, 5, 15, len("`wire:\"value\"`"), "string", "declaration")
	assertSemanticToken(t, tokens, 11, 19, len("task"), "modifier")
	assertSemanticToken(t, tokens, 12, 23, len("thread"), "modifier")
	assertSemanticToken(t, tokens, 13, 19, len("process"), "modifier")
	assertSemanticToken(t, tokens, 15, 8, 1, "keyword")
}

func TestSemanticTokensDoNotMarkOrdinaryCommentOrRawStringAsDeclarationMetadata(t *testing.T) {
	source := "/* ordinary */\nfn Use() void {\n    let value := `raw`\n    discard value\n}\n"
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticTokenWithoutModifier(t, tokens, 0, 0, len("/* ordinary */"), "comment", "documentation")
	assertSemanticTokenWithoutModifier(t, tokens, 2, 17, len("`raw`"), "string", "declaration")
}

// Semantic tokens may not span physical lines. A multiline block comment,
// including one whose text contains `/*` (block comments do not nest), is one
// lexer token, so the LSP must split that token without losing the
// documentation classification or later tokens.
//
// Rules:
//   - rules/tooling/lsp.md — "Semantic tokens"
//   - rules/tooling/lsp.md — "Shared diagnostic model", protocol position encoding
//   - rules/foundations/lexical_structure.md — §§2 and 5.3–5.4
func TestSemanticTokensCoverEveryMultilineCommentLine(t *testing.T) {
	source := "/** 😀 docs\n * inner /* is text\n */\nfn Ready() void {}\n"
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))

	assertSemanticTokenWithModifier(t, tokens, 0, 0, 11, "comment", "documentation")
	assertSemanticTokenWithModifier(t, tokens, 1, 0, 19, "comment", "documentation")
	assertSemanticTokenWithModifier(t, tokens, 2, 0, 3, "comment", "documentation")
	assertSemanticToken(t, tokens, 3, 0, 2, "keyword")
}

func TestSemanticTokensUseUTF16WidthsAndStarts(t *testing.T) {
	source := "\"😀\" /* comment */\n"
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))

	assertSemanticToken(t, tokens, 0, 0, 4, "string")
	assertSemanticToken(t, tokens, 0, 5, len("/* comment */"), "comment")
}

func TestSemanticTokensClassifyImmutableBindingsAsReadonlyVariables(t *testing.T) {
	source := `module main

let Global := 1

fn Check() int {
    let local := Global
    let mut mutable := local
    mutable += 1
    return local + mutable
}
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticTokenWithModifier(t, tokens, 2, 4, 6, "variable", "readonly")     // Global declaration
	assertSemanticTokenWithModifier(t, tokens, 5, 8, 5, "variable", "readonly")     // local declaration
	assertSemanticTokenWithModifier(t, tokens, 5, 17, 6, "variable", "readonly")    // Global use
	assertSemanticTokenWithoutModifier(t, tokens, 6, 12, 7, "variable", "readonly") // mutable declaration
	assertSemanticTokenWithModifier(t, tokens, 6, 23, 5, "variable", "readonly")    // local use
	assertSemanticTokenWithoutModifier(t, tokens, 7, 4, 7, "variable", "readonly")  // mutable write
	assertSemanticTokenWithModifier(t, tokens, 8, 11, 5, "variable", "readonly")    // local return use
	assertSemanticTokenWithoutModifier(t, tokens, 8, 19, 7, "variable", "readonly") // mutable return use
}

// Rules: rules/tooling/lsp.md "Semantic tokens" and
// rules/declarations/static.md "Static declarations in implementations".
func TestSemanticTokensPreferAssociatedLetDeclarationOverSameNamedType(t *testing.T) {
	source := `module main

type HeaderName string

impl HeaderName {
    static let Cookie: HeaderName := "cookie"
}
`
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "cookie.sec"), []byte("module main\n\ntype Cookie struct {}\n"), 0o644); err != nil {
		t.Fatalf("write same-module type declaration: %v", err)
	}

	tokens := decodeSemanticTokens(semanticTokensForSource(uriFromPath(filepath.Join(directory, "header.sec")), source))
	assertSemanticTokenWithModifier(t, tokens, 5, 15, len("Cookie"), "variable", "readonly")
}

func TestSemanticTokensUseFunctionParameterBindingMutability(t *testing.T) {
	source := `module main

fn Normalize(value: int, shared: ref int, exclusive: ref mut int) int { discard exclusive discard shared
    value = 0
    return value
}
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticTokenWithoutModifier(t, tokens, 2, 13, len("value"), "variable", "readonly")
	assertSemanticTokenWithModifier(t, tokens, 2, 25, len("shared"), "variable", "readonly")
	assertSemanticTokenWithModifier(t, tokens, 2, 42, len("exclusive"), "variable", "readonly")
	assertSemanticTokenWithoutModifier(t, tokens, 3, 4, len("value"), "variable", "readonly")
	assertSemanticTokenWithoutModifier(t, tokens, 4, 11, len("value"), "variable", "readonly")
}

func TestFunctionHoverShowsConsumingParameter(t *testing.T) {
	source := `module main

fn Consume(-> value: int) void { discard value}

fn Use() void {
    Consume(1)
}
`
	offset := strings.LastIndex(source, "Consume") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(hover.Contents.Value, "fn Consume(-> value: int) void") {
		t.Fatalf("consuming function hover = %+v, %v", hover, ok)
	}
}

func TestSemanticTokensClassifyContextualSet(t *testing.T) {
	source := `module main

interface Writable {
	property Value: int {
		set next
	}
}

type Holder struct {
	value: int,
}

impl Holder {
	property Value: int {
		get { return value }
		set next { value = next }
	}
}

fn Use() void {
	let set := 1
	discard set
}
`
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 4, 2, len("set"), "keyword")
	assertSemanticToken(t, tokens, 4, 6, len("next"), "parameter")
	assertSemanticToken(t, tokens, 15, 2, len("set"), "keyword")
	assertSemanticTokenWithModifier(t, tokens, 20, 5, len("set"), "variable", "readonly")
	assertSemanticTokenWithModifier(t, tokens, 21, 9, len("set"), "variable", "readonly")
}

func TestSemanticTokensClassifyContextualCollectionAndShapedTypeNamesByPosition(t *testing.T) {
	source := `module main

fn Use() void {
    let values: list[int]
    let lookup: map[string, int]
    let flags: set[string]
    let position: vector[float64, 3]
    let transform: matrix[float32, 4, 4]
    let image: tensor[float32, 3, 224, 224]
    let view: tensor_view[float32, 3]
    let set := 1
    discard set
}
`
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	for _, expected := range []struct {
		line, start int
		name        string
	}{
		{3, 16, "list"},
		{4, 16, "map"},
		{5, 15, "set"},
		{6, 18, "vector"},
		{7, 19, "matrix"},
		{8, 15, "tensor"},
		{9, 14, "tensor_view"},
	} {
		assertSemanticToken(t, tokens, expected.line, expected.start, len(expected.name), "type")
	}
	assertSemanticTokenWithModifier(t, tokens, 10, 8, len("set"), "variable", "readonly")
	assertSemanticTokenWithModifier(t, tokens, 11, 12, len("set"), "variable", "readonly")
}

func TestKeywordCompletionContainsCanonicalHardInventory(t *testing.T) {
	available := map[string]bool{}
	for _, keyword := range secKeywords {
		if available[keyword] {
			t.Errorf("duplicate keyword completion %q", keyword)
		}
		available[keyword] = true
	}
	for _, keyword := range []string{
		"after", "asm", "assert", "await", "break", "cancel", "capture", "case", "continue", "default",
		"defer", "discard", "else", "enum", "extends", "extern", "fallthrough", "false", "fn", "for", "free",
		"get", "if", "impl", "implements", "import", "in", "interface", "let", "match", "module", "mut", "new",
		"panic", "property", "range", "ref", "require", "return", "select", "self", "spawn", "static", "struct",
		"switch", "true", "try", "type", "union", "unit", "unsafe", "where", "while",
	} {
		if !available[keyword] {
			t.Errorf("canonical keyword %q missing from completion", keyword)
		}
	}
	for _, identifier := range []string{"arena", "sec"} {
		if available[identifier] {
			t.Errorf("ordinary identifier %q appears as keyword completion", identifier)
		}
	}
}

func TestLifecycleInitAndNewTooling(t *testing.T) {
	source := "type Buffer struct {\n" +
		"    value: int,\n" +
		"}\n\n" +
		"impl Buffer {\n" +
		"    init(value: int) {\n" +
		"        self.value = value\n" +
		"    }\n" +
		"}\n\n" +
		"fn Make() Buffer {\n" +
		"    return new Buffer(1)\n" +
		"}\n"

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 5, 4, len("init"), "keyword")
	assertSemanticToken(t, tokens, 11, 11, len("new"), "keyword")

	symbols := documentSymbolsForSource("", source)
	var impl *documentSymbol
	for index := range symbols {
		if symbols[index].Name == "impl Buffer" {
			impl = &symbols[index]
			break
		}
	}
	if impl == nil {
		t.Fatal("missing impl outline symbol")
	}
	assertDocumentSymbolNames(t, impl.Children, []string{"init"})
	assertDocumentSymbolRangesContainSelections(t, symbols)

	initOffset := strings.Index(source, "init(") + 1
	initHover, ok := hoverForSource("", source, offsetPosition(source, initOffset))
	if !ok || !strings.Contains(initHover.Contents.Value, "init(value: int)") || !strings.Contains(initHover.Contents.Value, "Constructs: `Buffer`") {
		t.Fatalf("initializer hover = %+v, %v", initHover, ok)
	}
	newOffset := strings.Index(source, "new Buffer") + 1
	newHover, ok := hoverForSource("", source, offsetPosition(source, newOffset))
	if !ok || !strings.Contains(newHover.Contents.Value, "Construction error: _none_") {
		t.Fatalf("construction hover = %+v, %v", newHover, ok)
	}
	argumentOffset := strings.Index(source, "Buffer(1)") + len("Buffer(")
	help, ok := signatureHelpForSource("", source, offsetPosition(source, argumentOffset))
	if !ok || len(help.Signatures) != 1 || help.Signatures[0].Label != "init(value: int)" || help.ActiveParameter != 0 {
		t.Fatalf("initializer signature help = %+v, %v", help, ok)
	}

	memberSource := "type Buffer struct {}\nimpl Buffer {\n    ini"
	memberItems := completeSource("", memberSource, len(memberSource))
	assertCompletionLabels(t, memberItems, []string{"init"})
	for _, item := range memberItems {
		if item.Label == "new" {
			t.Fatalf("new must not be offered as an impl member: %+v", memberItems)
		}
	}
	expressionSource := "fn Make() void {\n    ne"
	expressionItems := completeSource("", expressionSource, len(expressionSource))
	assertCompletionLabels(t, expressionItems, []string{"new"})
}

func TestReferencesConnectInitializerDeclarationAndConstruction(t *testing.T) {
	dir := t.TempDir()
	declarationPath := filepath.Join(dir, "buffer.sec")
	usePath := filepath.Join(dir, "make.sec")
	declarationSource := "module sample\n\ntype Buffer struct { value: int, }\nimpl Buffer {\n    init(value: int) { self.value = value }\n}\n"
	useSource := "module sample\n\nfn Make() Buffer { return new Buffer(1) }\n"
	if err := os.WriteFile(declarationPath, []byte(declarationSource), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usePath, []byte(useSource), 0644); err != nil {
		t.Fatal(err)
	}
	declarationOffset := strings.Index(declarationSource, "init(") + 1
	references := referencesForSource(uriFromPath(declarationPath), declarationSource, offsetPosition(declarationSource, declarationOffset), true)
	if len(references) != 2 {
		t.Fatalf("initializer references = %+v; want declaration and new construction", references)
	}
	if references[0].URI != uriFromPath(declarationPath) || references[1].URI != uriFromPath(usePath) {
		t.Fatalf("initializer reference URIs = %+v", references)
	}
}

func TestInitializerHoverSeparatesConstructionErrorFromReturnType(t *testing.T) {
	source := `module sample

type BuildError enum error { Invalid }
type Resource struct { value: int, }
impl Resource {
    init(value: int) BuildError { self.value = value }
}
fn Open(value: int) Result[Resource, BuildError] {
    return Ok(try new Resource(value))
}
`
	offset := strings.Index(source, "new Resource") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok || !strings.Contains(hover.Contents.Value, "Construction error: `BuildError`") ||
		!strings.Contains(hover.Contents.Value, "Requires `try` or local handling: `yes`") {
		t.Fatalf("fallible construction hover = %+v, %v", hover, ok)
	}
	if strings.Contains(hover.Contents.Value, ") BuildError") {
		t.Fatalf("construction error was rendered as an initializer return type: %s", hover.Contents.Value)
	}
}

func TestSemanticTokensPreferStructFieldOverSameNamedMethod(t *testing.T) {
	source := `module main

type State struct {
    Diagnostics: int,
}

type Lexer struct {
    diagnostics: int,
}

impl Lexer {
    fn Snapshot() State {
        return State {
            Diagnostics: self.diagnostics
        }
    }

    fn Diagnostics() int {
        return self.diagnostics
    }
}
`

	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 3, 4, 11, "property")   // field declaration
	assertSemanticToken(t, tokens, 13, 12, 11, "property") // struct literal field
	assertSemanticToken(t, tokens, 17, 7, 11, "method")    // method declaration

	fieldOffset := strings.Index(source, "Diagnostics: self") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, fieldOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "field Diagnostics: int") {
		t.Fatalf("struct literal field hover = %+v, %v; want field Diagnostics", hover, ok)
	}
	if strings.Contains(hover.Contents.Value, "fn Lexer.Diagnostics") {
		t.Fatalf("struct literal field hover resolved the same-named method: %s", hover.Contents.Value)
	}
}

// rules/declarations/struct.md section 4 and rules/tooling/lsp.md's Hover
// requirements expose resolved tag metadata without decoding consumer values.
func TestStructFieldHoverPreservesOpenTagMetadata(t *testing.T) {
	source := `module main

type Packet struct {
    Payload: string ` + "`wire:\"signed\\\"little\" json:\"wide value\"`" + `,
}

fn Read(packet: Packet) string {
    return packet.Payload
}
`
	use := strings.LastIndex(source, "Payload") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, use))
	if !ok {
		t.Fatal("missing struct field hover")
	}
	want := "field Payload: string `wire:\"signed\\\"little\" json:\"wide value\"`"
	if !strings.Contains(hover.Contents.Value, want) {
		t.Fatalf("struct field hover = %q, want %q", hover.Contents.Value, want)
	}
}

func TestSemanticTokensTolerateIncompleteExpressions(t *testing.T) {
	source := `module main

fn Check(ch: rune) bool {
	if ch == {
		return false
	}
	return true
}
`

	tokens := semanticTokensForSource("", source)
	if len(tokens.Data) == 0 {
		t.Fatal("expected lexical semantic tokens for incomplete source")
	}
}

func TestCompletionIncludesCompilerKnownLen(t *testing.T) {
	source := `module main

fn Count(text: string) uint {
	return le
}
`

	offset := strings.Index(source, "return le") + len("return le")
	items := completeSource("", source, offset)
	assertCompletionLabels(t, items, []string{"len"})
}

// TestCompletionUsesCanonicalCompilerKnownGlobalFunctions keeps the removed
// global SizeOf form out of tooling while retaining current globals.
//
// Rules:
//   - rules/tooling/lsp.md — "Completion"
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — § 24 "Tooling"
func TestCompletionUsesCanonicalCompilerKnownGlobalFunctions(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\tSi\n\tfi\n}\n"
	removedItems := completeSource("", source, strings.Index(source, "Si")+len("Si"))
	assertNoCompletionLabel(t, removedItems, "SizeOf")
	fillItems := completeSource("", source, strings.Index(source, "fi")+len("fi"))
	assertCompletionLabels(t, fillItems, []string{"fill"})
}

func TestCompletionExcludesCompilerInternalFunctions(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\t__String\n}\n"
	items := completeSource("", source, strings.Index(source, "__String")+len("__String"))
	for _, item := range items {
		if item.Label == "__StringSliceUnchecked" {
			t.Fatal("compiler-internal string slice operation leaked into completion")
		}
	}
}

// `_now` is a compiler-owned value expression, not an ordinary global symbol.
// User-source completion must therefore never disclose it.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Private core UTC wall-clock intrinsic"
//   - rules/types/temporal.md — §3 "UTC wall-clock access"
func TestCompletionExcludesPrivateTemporalNowIntrinsic(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\t_n\n}\n"
	items := completeSource("", source, strings.Index(source, "_n")+len("_n"))
	assertNoCompletionLabel(t, items, "_now")
}

func TestHoverUsesDocCommentAboveFunction(t *testing.T) {
	source := `module main

/**
 * Returns true when the system is ready.
 */
fn Ready() bool {
	return true
}
`

	pos := position{Line: 5, Character: strings.Index(sourceLine(source, 5), "Ready") + 1}
	hover, ok := hoverForSource("", source, pos)
	if !ok {
		t.Fatal("expected hover for documented function")
	}
	if hover.Contents.Kind != "markdown" {
		t.Fatalf("hover kind = %q, want markdown", hover.Contents.Kind)
	}
	if !strings.Contains(hover.Contents.Value, "Returns true when the system is ready.") {
		t.Fatalf("wrong hover contents: %q", hover.Contents.Value)
	}
}

// A multiline comment whose text contains `/*` is one trivia token closed by
// its first `*/` (block comments do not nest). It must not prevent the
// program behind it from contributing symbols to hover.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.3 "Block comments do not nest"
//   - rules/tooling/lsp.md — "Hover"
func TestHoverSurvivesMultilineCommentWithInnerOpener(t *testing.T) {
	source := `module main

/* outer
 * /* inner opener is text
 * still the same comment
 */
fn Ready() bool {
	return true
}

fn Use() bool {
	return Ready()
}
`

	use := strings.LastIndex(source, "Ready") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, use))
	if !ok || !strings.Contains(hover.Contents.Value, "fn Ready() bool") {
		t.Fatalf("hover after multiline comment = %+v, %v", hover, ok)
	}
}

// rules/foundations/lexical_structure.md §5.4 makes documentation attachment a
// parser/tooling concern. A blank line detaches the comment from the function.
func TestHoverDoesNotInferDetachedDocCommentFromSourceAdjacency(t *testing.T) {
	source := `module main

/** This comment is detached. */

fn Ready() bool {
	return true
}
`

	use := strings.Index(source, "Ready") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, use))
	if !ok {
		t.Fatal("expected function hover")
	}
	if strings.Contains(hover.Contents.Value, "This comment is detached.") {
		t.Fatalf("detached documentation leaked into hover: %q", hover.Contents.Value)
	}
}

func TestHoverUsesAttachedASTDocumentationForMethod(t *testing.T) {
	source := `module main

type Worker struct {}

impl Worker {
	/** Performs one unit of work. */
	fn Run() void {}

	fn Test() void {
		self.Run()
	}
}
`

	use := strings.LastIndex(source, "Run") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, use))
	if !ok || !strings.Contains(hover.Contents.Value, "Performs one unit of work.") {
		t.Fatalf("method documentation hover = %+v, %v", hover, ok)
	}
}

func TestHoverShowsCallGraphReachabilityAndRecursion(t *testing.T) {
	withDeepHover(t)
	source := `module main

fn alpha() void {
	beta()
}

fn beta() void {
	alpha()
}

fn main() void {
	alpha()
}
`
	use := strings.LastIndex(source, "alpha")
	hover, ok := hoverForSource("file:///tmp/sec-lsp-call-graph-hover/main.sec", source, offsetPosition(source, use))
	if !ok {
		t.Fatal("expected hover for alpha")
	}
	for _, expected := range []string{
		"**Call graph**",
		"Incoming: `2` call sites from `2` callables",
		"Outgoing: `1` call sites to `1` callables",
		"Reachable from: `program-entry`",
		"Same-stack recursion: `alpha`, `beta`",
	} {
		if !strings.Contains(hover.Contents.Value, expected) {
			t.Fatalf("hover does not contain %q: %s", expected, hover.Contents.Value)
		}
	}
}

func TestHoverReportsCallableOutsideActiveRootReachability(t *testing.T) {
	withDeepHover(t)
	source := `module main

fn dead() void {}

fn main() void {
	if false {
		dead()
	}
}
`
	declaration := strings.Index(source, "dead()")
	hover, ok := hoverForSource("file:///tmp/sec-lsp-call-graph-dead/main.sec", source, offsetPosition(source, declaration))
	if !ok {
		t.Fatal("expected hover for dead")
	}
	if !strings.Contains(hover.Contents.Value, "Reachability: no active root in the current analysis") {
		t.Fatalf("wrong dead-callable hover: %s", hover.Contents.Value)
	}
}

func TestHoverShowsArenaEffectsAndSynchronousAllocationPath(t *testing.T) {
	withDeepHover(t)
	source := `module main

fn Allocate() void {
	let arena := Arena.WithCapacity(64u)
}

fn Forward() void {
	Allocate()
}

fn Worker() void {
	let arena := Arena.Growable(64u)
}

fn Spawner() void {
	let worker := try spawn Worker() { Err(_) => { return } }
	detach worker
}
`
	uri := "file:///tmp/sec-lsp-arena-hover/main.sec"
	allocateDeclaration := strings.Index(source, "Allocate() void")
	hover, ok := hoverForSource(uri, source, offsetPosition(source, allocateDeclaration))
	if !ok || !strings.Contains(hover.Contents.Value, "Direct Arena effects: `create-owned`") {
		t.Fatalf("Allocate hover does not show direct Arena effect: %+v", hover)
	}

	forwardDeclaration := strings.Index(source, "Forward() void")
	hover, ok = hoverForSource(uri, source, offsetPosition(source, forwardDeclaration))
	if !ok || !strings.Contains(hover.Contents.Value, "May allocate: `yes`") || !strings.Contains(hover.Contents.Value, "Allocation path: `Forward` -> `Allocate`") {
		t.Fatalf("Forward hover does not show allocation cause path: %+v", hover)
	}

	spawnerDeclaration := strings.Index(source, "Spawner() void")
	hover, ok = hoverForSource(uri, source, offsetPosition(source, spawnerDeclaration))
	if !ok {
		t.Fatal("expected Spawner hover")
	}
	if strings.Contains(hover.Contents.Value, "May allocate: `yes`") {
		t.Fatalf("spawned Worker allocation leaked into Spawner hover: %s", hover.Contents.Value)
	}
}

func TestHoverResolvesSelfMembersAndMethods(t *testing.T) {
	source := `module main

type Reader struct {
	position: int,
	storage: EventStorage[int, 4],
}

impl Reader {
	event Changed using storage

	property Current: int {
		get {
			return self.position
		}
	}

	/**
	 * Reads two input values.
	 */
	fn readTwo(kind: int) bool {
		self.position += 2
		return kind == 0
	}

	fn Equal() bool {
		let current := self.Current
		let changed := self.Changed
		discard current
		discard changed
		return self.readTwo(1)
	}
}
`

	assertHoverContains := func(needle string, expected string) {
		t.Helper()
		line := 0
		for index, value := range strings.Split(source, "\n") {
			if strings.Contains(value, needle) {
				line = index
				break
			}
		}
		pos := position{Line: line, Character: strings.Index(sourceLine(source, line), needle) + len("self.") + 1}
		hover, ok := hoverForSource("", source, pos)
		if !ok {
			t.Fatalf("expected hover for %q", needle)
		}
		if !strings.Contains(hover.Contents.Value, expected) {
			t.Fatalf("hover for %q = %q, want %q", needle, hover.Contents.Value, expected)
		}
	}

	assertHoverContains("self.position", "field position: int")
	assertHoverContains("self.Current", "property Current: int")
	assertHoverContains("self.Changed", "event Changed:")
	assertHoverContains("self.readTwo", "fn Reader.readTwo(kind: int) bool")
}

func TestDefinitionsResolveLocalsParametersFunctionsAndTypes(t *testing.T) {
	source := `module main

type Count int

fn Increment(value: Count) Count {
	return value + 1
}

fn Use() Count {
	let current: Count := Increment(1)
	return Increment(current)
}
`
	uri := "file:///tmp/sec-lsp-definition/main.sec"

	tests := []struct {
		name            string
		useOffset       int
		declarationText string
	}{
		{name: "parameter", useOffset: strings.Index(source, "return value") + len("return "), declarationText: "value: Count"},
		{name: "local", useOffset: strings.LastIndex(source, "current"), declarationText: "current: Count"},
		{name: "function", useOffset: strings.LastIndex(source, "Increment"), declarationText: "Increment(value"},
		{name: "type", useOffset: strings.Index(source, "fn Use() Count") + len("fn Use() "), declarationText: "Count int"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			locations := definitionsForSource(uri, source, offsetPosition(source, test.useOffset))
			if len(locations) != 1 {
				t.Fatalf("definitions = %+v, want one location", locations)
			}
			want := offsetPosition(source, strings.Index(source, test.declarationText))
			if locations[0].URI != uri || locations[0].Range.Start != want {
				t.Fatalf("definition = %+v, want %s at %+v", locations[0], uri, want)
			}
		})
	}
}

func TestDefinitionKeepsBindingsSeparateAcrossFunctions(t *testing.T) {
	source := `module main

fn First(value: int) int {
	return value
}

fn Second(value: int) int {
	return value
}
`
	uri := "file:///tmp/sec-lsp-definition-shadow/main.sec"

	firstUse := strings.Index(source, "return value") + len("return ")
	first := definitionsForSource(uri, source, offsetPosition(source, firstUse))
	if len(first) != 1 {
		t.Fatalf("first definitions = %+v, want one location", first)
	}
	wantFirst := offsetPosition(source, strings.Index(source, "value: int"))
	if first[0].Range.Start != wantFirst {
		t.Fatalf("first definition starts at %+v, want %+v", first[0].Range.Start, wantFirst)
	}

	secondUse := strings.LastIndex(source, "value")
	second := definitionsForSource(uri, source, offsetPosition(source, secondUse))
	if len(second) != 1 {
		t.Fatalf("second definitions = %+v, want one location", second)
	}
	wantSecond := offsetPosition(source, strings.LastIndex(source, "value: int"))
	if second[0].Range.Start != wantSecond {
		t.Fatalf("second definition starts at %+v, want %+v", second[0].Range.Start, wantSecond)
	}
}

func TestDefinitionSelectsResolvedOverload(t *testing.T) {
	source := `module main

fn Parse(value: int) int {
	return value
}

fn Parse(value: string) string {
	return value
}

fn Use() string {
	return Parse("value")
}
`
	uri := "file:///tmp/sec-lsp-definition-overload/main.sec"
	use := strings.LastIndex(source, "Parse")
	locations := definitionsForSource(uri, source, offsetPosition(source, use))
	if len(locations) != 1 {
		t.Fatalf("definitions = %+v, want selected overload", locations)
	}
	second := strings.Index(source[strings.Index(source, "fn Parse")+1:], "fn Parse") + strings.Index(source, "fn Parse") + 1 + len("fn ")
	want := offsetPosition(source, second)
	if locations[0].Range.Start != want {
		t.Fatalf("definition starts at %+v, want second overload at %+v", locations[0].Range.Start, want)
	}
}

func TestDefinitionsResolveSelfMembers(t *testing.T) {
	source := `module main

type Reader struct {
	position: int,
	storage: EventStorage[int, 4],
}

impl Reader {
	event Changed using storage

	property Current: int {
		get {
			return self.position
		}
	}

	fn advance() int {
		self.position += 1
		return self.position
	}

	fn Read() int {
		let current := self.Current
		let changed := self.Changed
		discard changed
		return self.advance() + current
	}
}
`
	uri := "file:///tmp/sec-lsp-definition-self/main.sec"
	tests := []struct {
		use         string
		declaration string
	}{
		{use: "self.position +=", declaration: "position: int"},
		{use: "self.Current", declaration: "Current: int"},
		{use: "self.Changed", declaration: "Changed using"},
		{use: "self.advance()", declaration: "advance() int"},
	}
	for _, test := range tests {
		t.Run(test.use, func(t *testing.T) {
			use := strings.LastIndex(source, test.use) + len("self.")
			locations := definitionsForSource(uri, source, offsetPosition(source, use))
			if len(locations) != 1 {
				t.Fatalf("definitions = %+v, want one location", locations)
			}
			want := offsetPosition(source, strings.Index(source, test.declaration))
			if locations[0].Range.Start != want {
				t.Fatalf("definition starts at %+v, want %+v", locations[0].Range.Start, want)
			}
		})
	}
}

func TestDefinitionResolvesImportedProjectFunction(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".sec"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".sec", "sec.toml"), []byte("[project]\nname = \"definition-test\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(dir, "helpers.sec")
	helperSource := `module helpers

fn Build() int {
	return 1
}
`
	if err := os.WriteFile(helperPath, []byte(helperSource), 0644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.sec")
	mainSource := `module main

import "helpers"

fn Use() int {
	return helpers.Build()
}
`
	uri := uriFromPath(mainPath)
	use := strings.Index(mainSource, "Build")
	locations := definitionsForSource(uri, mainSource, offsetPosition(mainSource, use))
	if len(locations) != 1 {
		t.Fatalf("definitions = %+v, want imported function", locations)
	}
	want := offsetPosition(helperSource, strings.Index(helperSource, "Build"))
	if locations[0].URI != uriFromPath(helperPath) || locations[0].Range.Start != want {
		t.Fatalf("definition = %+v, want %s at %+v", locations[0], uriFromPath(helperPath), want)
	}
	if got := locations[0].Range.End.Character - locations[0].Range.Start.Character; got != len("Build") {
		t.Fatalf("qualified imported definition range length = %d, want %d", got, len("Build"))
	}
}

func TestDefinitionResolvesCoreAndStdlibDeclarations(t *testing.T) {
	source := `module main

import "unicode"

fn Check(text: string, ch: rune) bool {
	return text.IsEmpty || unicode.IsLetter(ch)
}
`
	uri := "file:///tmp/sec-lsp-definition-library/main.sec"
	tests := []struct {
		name       string
		use        string
		fileSuffix string
	}{
		{name: "core method", use: "IsEmpty", fileSuffix: filepath.Join("sec", "core", "string.sec")},
		{name: "stdlib function", use: "IsLetter", fileSuffix: filepath.Join("sec", "stdlib", "unicode", "unicode.sec")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			use := strings.Index(source, test.use)
			locations := definitionsForSource(uri, source, offsetPosition(source, use))
			if len(locations) != 1 {
				t.Fatalf("definitions = %+v, want one library declaration", locations)
			}
			path := pathFromURI(locations[0].URI)
			if !strings.HasSuffix(path, test.fileSuffix) {
				t.Fatalf("definition URI = %q, want suffix %q", locations[0].URI, test.fileSuffix)
			}
		})
	}
}

func TestDefinitionSurvivesIncompleteSource(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\tself.\n"
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("definitionsForSource panicked: %v", recovered)
		}
	}()
	if locations := definitionsForSource("file:///tmp/sec-lsp-definition-incomplete/main.sec", source, position{Line: 3, Character: 6}); len(locations) != 0 {
		t.Fatalf("incomplete source definitions = %+v, want none", locations)
	}
}

func TestDocumentHighlightsClassifyLocalReadsAndWrites(t *testing.T) {
	source := `module main

fn Use(input: int) int {
	let mut value := input
	value += 1
	return value
}
`
	uri := "file:///tmp/sec-lsp-highlight/main.sec"
	use := strings.LastIndex(source, "value")
	highlights := documentHighlightsForSource(uri, source, offsetPosition(source, use))
	if len(highlights) != 3 {
		t.Fatalf("highlights = %+v, want declaration, write, and read", highlights)
	}
	wantKinds := []int{documentHighlightWrite, documentHighlightWrite, documentHighlightRead}
	for index, want := range wantKinds {
		if highlights[index].Kind != want {
			t.Fatalf("highlight %d kind = %d, want %d", index, highlights[index].Kind, want)
		}
	}
}

func TestDocumentHighlightsKeepShadowedBindingsSeparate(t *testing.T) {
	source := `module main

fn First(value: int) int {
	return value
}

fn Second(value: int) int {
	return value
}
`
	uri := "file:///tmp/sec-lsp-highlight-shadow/main.sec"
	use := strings.LastIndex(source, "value")
	highlights := documentHighlightsForSource(uri, source, offsetPosition(source, use))
	if len(highlights) != 2 {
		t.Fatalf("highlights = %+v, want only the second parameter and use", highlights)
	}
	wantDeclaration := offsetPosition(source, strings.LastIndex(source, "value: int"))
	if highlights[0].Range.Start != wantDeclaration {
		t.Fatalf("first highlight starts at %+v, want %+v", highlights[0].Range.Start, wantDeclaration)
	}
}

func TestDocumentHighlightsResolveSelfMemberReadsAndWrites(t *testing.T) {
	source := `module main

type Counter struct {
	value: int,
}

impl Counter {
	fn Advance() int {
		self.value += 1
		return self.value
	}
}
`
	uri := "file:///tmp/sec-lsp-highlight-member/main.sec"
	use := strings.LastIndex(source, "value")
	highlights := documentHighlightsForSource(uri, source, offsetPosition(source, use))
	if len(highlights) != 3 {
		t.Fatalf("highlights = %+v, want field declaration, write, and read", highlights)
	}
	wantKinds := []int{documentHighlightWrite, documentHighlightWrite, documentHighlightRead}
	for index, want := range wantKinds {
		if highlights[index].Kind != want {
			t.Fatalf("highlight %d kind = %d, want %d", index, highlights[index].Kind, want)
		}
	}
}

func TestDocumentHighlightsSurviveIncompleteSource(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\tself.\n"
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("documentHighlightsForSource panicked: %v", recovered)
		}
	}()
	highlights := documentHighlightsForSource("file:///tmp/sec-lsp-highlight-incomplete/main.sec", source, position{Line: 3, Character: 6})
	if len(highlights) != 0 {
		t.Fatalf("incomplete source highlights = %+v, want none", highlights)
	}
}

func TestCallHierarchyReportsIncomingAndOutgoingDirectCalls(t *testing.T) {
	source := `module main

fn leaf() int {
	return 1
}

fn middle() int {
	return leaf() + leaf()
}

fn top() int {
	return middle()
}
`
	uri := "file:///tmp/sec-lsp-call-hierarchy/main.sec"
	middleDeclaration := strings.Index(source, "middle() int")
	items := callHierarchyItemsForSource(uri, source, offsetPosition(source, middleDeclaration))
	if len(items) != 1 || items[0].Name != "middle" {
		t.Fatalf("prepare items = %+v, want middle", items)
	}

	incoming := callHierarchyIncomingCallsForSource(uri, source, items[0].Data.NodeID)
	if len(incoming) != 1 || incoming[0].From.Name != "top" || len(incoming[0].FromRanges) != 1 {
		t.Fatalf("incoming calls = %+v, want one call from top", incoming)
	}

	outgoing := callHierarchyOutgoingCallsForSource(uri, source, items[0].Data.NodeID)
	if len(outgoing) != 1 || outgoing[0].To.Name != "leaf" || len(outgoing[0].FromRanges) != 2 {
		t.Fatalf("outgoing calls = %+v, want two call sites grouped under leaf", outgoing)
	}
}

func TestCallHierarchyResolvesStaticMethods(t *testing.T) {
	source := `module main

type Reader struct {
	value: int,
}

impl Reader {
	fn read() int {
		return self.value
	}
}

fn use(reader: Reader) int {
	return reader.read()
}
`
	uri := "file:///tmp/sec-lsp-call-hierarchy-method/main.sec"
	useDeclaration := strings.Index(source, "use(reader")
	items := callHierarchyItemsForSource(uri, source, offsetPosition(source, useDeclaration))
	if len(items) != 1 {
		t.Fatalf("prepare items = %+v, want use", items)
	}
	outgoing := callHierarchyOutgoingCallsForSource(uri, source, items[0].Data.NodeID)
	if len(outgoing) != 1 || outgoing[0].To.Name != "read" || outgoing[0].To.Kind != 6 {
		t.Fatalf("method outgoing calls = %+v, want Reader.read method", outgoing)
	}
}

// A for loop over Iterator[T] statically calls the resolved concrete Next, so
// the editor shows the same compiler-owned call edge without rediscovering the
// protocol from the spelling Next.
//
// Rules:
//   - rules/compiler/compiler_analysis.md — § 18(6) compiler and LSP share Next resolution
//   - rules/tooling/lsp.md — "Navigation", compiler-owned call hierarchy
func TestCallHierarchyIncludesResolvedIteratorNext(t *testing.T) {
	source := `module main

type Counter struct {
	current: int,
}

impl Counter implements Iterator[int] {
	fn Next() Option[int] {
		return None
	}
}

fn Drain() void {
	let mut counter := Counter { current: 0 }
	for value in counter {
		discard value
	}
}
`
	uri := "file:///tmp/sec-lsp-call-hierarchy-iterator/main.sec"
	items := callHierarchyItemsForSource(uri, source, offsetPosition(source, strings.Index(source, "Drain()")))
	if len(items) != 1 {
		t.Fatalf("prepare items = %+v, want Drain", items)
	}
	outgoing := callHierarchyOutgoingCallsForSource(uri, source, items[0].Data.NodeID)
	if len(outgoing) != 1 || outgoing[0].To.Name != "Next" || outgoing[0].To.Kind != 6 {
		t.Fatalf("iterator outgoing calls = %+v, want the resolved Counter.Next method", outgoing)
	}
}

func TestCallHierarchyAndHoverPreserveSpawnExecutionRelations(t *testing.T) {
	withDeepHover(t)
	source := `module main

fn TaskWork() void {}

fn ThreadWork() void {}

fn main() void {
	let taskHandle := try spawn task TaskWork() { Err(_) => { return } }
	let threadHandle := try spawn thread ThreadWork() { Err(_) => { return } }
	detach taskHandle
	detach threadHandle
}
`
	uri := "file:///tmp/sec-lsp-call-hierarchy-spawn/main.sec"
	mainDeclaration := strings.Index(source, "main() void")
	items := callHierarchyItemsForSource(uri, source, offsetPosition(source, mainDeclaration))
	if len(items) != 1 {
		t.Fatalf("prepare items = %+v, want main", items)
	}
	outgoing := callHierarchyOutgoingCallsForSource(uri, source, items[0].Data.NodeID)
	if len(outgoing) != 2 {
		t.Fatalf("spawn outgoing = %+v, want task and thread", outgoing)
	}
	relations := map[string]sema.CallExecutionRelation{}
	for _, call := range outgoing {
		relations[call.To.Name] = call.To.Data.Execution
		if !strings.Contains(call.To.Detail, strings.ReplaceAll(string(call.To.Data.Execution), "-", " ")) {
			t.Fatalf("call hierarchy detail does not preserve execution: %+v", call.To)
		}
	}
	if relations["TaskWork"] != sema.CallExecutionSpawnTask || relations["ThreadWork"] != sema.CallExecutionSpawnThread {
		t.Fatalf("spawn relations = %+v", relations)
	}

	hover, ok := hoverForSource(uri, source, offsetPosition(source, mainDeclaration))
	if !ok || !strings.Contains(hover.Contents.Value, "spawn task: `1`, spawn thread: `1`") {
		t.Fatalf("main hover does not expose spawn edges: %+v", hover)
	}
	taskDeclaration := strings.Index(source, "TaskWork()")
	hover, ok = hoverForSource(uri, source, offsetPosition(source, taskDeclaration))
	if !ok || !strings.Contains(hover.Contents.Value, "Reachable from: `program-entry`, `task-entry`") {
		t.Fatalf("task hover does not expose derived root: %+v", hover)
	}
}

func TestCallHierarchySurvivesIncompleteSource(t *testing.T) {
	source := "module main\n\nfn use() void {\n\tmissing(\n"
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("callHierarchyItemsForSource panicked: %v", recovered)
		}
	}()
	items := callHierarchyItemsForSource("file:///tmp/sec-lsp-call-hierarchy-incomplete/main.sec", source, position{Line: 3, Character: 2})
	if len(items) != 0 {
		t.Fatalf("incomplete source items = %+v, want none", items)
	}
}

func TestCompletionSurvivesIncompleteFunctionWithURI(t *testing.T) {
	source := `module main

fn `

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("completeSource panicked for incomplete function: %v", r)
		}
	}()

	items := completeSource("file:///tmp/sec-lsp-incomplete/main.sec", source, len(source))
	assertCompletionLabels(t, items, []string{"fn", "return", "struct"})
}

func TestFindSelectorLHSSurvivesTypedNilNodes(t *testing.T) {
	text := "value."
	dotOffset := strings.Index(text, ".")

	if expr := findSelectorLHS((*ast.BlockStatement)(nil), text, dotOffset); expr != nil {
		t.Fatalf("typed nil block returned %T, want nil", expr)
	}
	block := &ast.BlockStatement{Statements: []ast.Statement{(*ast.LetStatement)(nil)}}
	if expr := findSelectorLHS(block, text, dotOffset); expr != nil {
		t.Fatalf("typed nil statement returned %T, want nil", expr)
	}
}

func TestProgramContainsCoreSourceSkipsNilStatements(t *testing.T) {
	program := &ast.Program{Statements: []ast.Statement{
		(*ast.FunctionDeclaration)(nil),
	}}

	if lspProgramContainsCoreSource(program) {
		t.Fatal("nil statement should not be treated as core source")
	}
}

func TestFindSelectorLHS(t *testing.T) {
	text := `module main

fn main() void {
    let value := foo.bar
}
`

	l := lexer.New(text)
	p := parser.New(l)
	program := p.ParseProgram()
	if program == nil {
		t.Fatal("expected parsed program")
	}

	dotOffset := strings.Index(text, ".")
	if dotOffset < 0 {
		t.Fatal("expected dot in source")
	}
	expr := findSelectorLHS(program, text, dotOffset)
	if expr == nil {
		t.Fatal("expected expression before dot")
	}

	if got := expr.String(); got != "foo" {
		t.Fatalf("expected selector lhs foo, got %q", got)
	}
}

func TestCompletionReturnsStructMembersAfterDot(t *testing.T) {
	source := `module main

type Point struct {
	start: int,
	size: int,
	count: int,
}

impl Point {
	property span: int {
		get {
			return size
		}
	}

	fn scale() int {
		return 1
	}
}

fn main() void {
	let point := Point{ start: 0, size: 1, count: 2 }
	point.
}
`

	items := completeSource("", source, strings.Index(source, "point.")+len("point."))
	assertCompletionLabels(t, items, []string{"count", "scale", "size", "span", "start"})
}

func TestCompletionReturnsRuneArrayToString(t *testing.T) {
	source := `module main

fn main() string {
	let runes: rune[2] := ['A', 'B']
	runes.
}
`

	items := completeSource("", source, strings.Index(source, "runes.")+len("runes."))
	assertCompletionLabels(t, items, []string{"ToString"})
}

func TestCompletionReturnsInferredMethodResultMembersInIncompleteIf(t *testing.T) {
	source := `module main

type StringBody struct {
	text: string,
	terminated: bool,
}

type Reader struct {
	position: int,
}

impl Reader {
	fn readStringBody(escaped: bool) StringBody {
		return StringBody{ text: "", terminated: escaped }
	}

	fn scan() void {
		let rv := self.readStringBody(false)
		if rv.
	}
}
`

	items := completeSource("", source, strings.Index(source, "rv.")+len("rv."))
	assertCompletionLabels(t, items, []string{"terminated", "text"})
}

func TestCompletionFiltersStructMembersAfterDotPrefix(t *testing.T) {
	source := `module main

type Point struct {
	start: int,
	size: int,
	count: int,
}

fn main() void {
	let point := Point{ start: 0, size: 1, count: 2 }
	point.s
}
`

	items := completeSource("", source, strings.Index(source, "point.s")+len("point.s"))
	assertCompletionLabels(t, items, []string{"size", "start"})
	assertNoCompletionLabel(t, items, "count")
}

func TestCompletionReturnsGlobalSymbolsForPrefix(t *testing.T) {
	source := `module main

type Sensor struct {
	value: int,
}

fn sample() int {
	return 1
}

fn send() void {
}

fn main() void {
	let speed := 1
	s
}
`

	items := completeSource("", source, strings.LastIndex(source, "\ts")+2)
	assertCompletionLabels(t, items, []string{"Sensor", "sample", "send", "spawn", "speed", "static", "struct", "switch"})
}

func TestCompletionPrefersTypeFormsInTypeDeclaration(t *testing.T) {
	source := `module main

type Sample s
`

	items := completeSource("", source, strings.Index(source, "type Sample s")+len("type Sample s"))
	assertCompletionLabels(t, items, []string{"struct"})
	assertNoCompletionLabel(t, items, "switch")
}

func TestCompletionIncludesIntrinsicTypesInTypePosition(t *testing.T) {
	source := `module main

type Holder struct {
	ptr: RawPtr[byte],
	values: list[int],
	created: datetime,
	elapsed: duration,
	deadline: Instant,
	wall: time,
}

impl Holder implements Iterator[int] {}
`

	items := completeSource("", source, strings.Index(source, "RawPtr")+len("Ra"))
	assertCompletionLabels(t, items, []string{"RawPtr"})

	items = completeSource("", source, strings.Index(source, "list")+len("li"))
	assertCompletionLabels(t, items, []string{"list"})

	items = completeSource("", source, strings.Index(source, "datetime")+len("date"))
	assertCompletionLabels(t, items, []string{"date", "datetime"})

	items = completeSource("", source, strings.Index(source, "duration")+len("dur"))
	assertCompletionLabels(t, items, []string{"duration"})

	items = completeSource("", source, strings.LastIndex(source, "time")+len("ti"))
	assertCompletionLabels(t, items, []string{"time"})

	items = completeSource("", source, strings.Index(source, "Instant")+len("Inst"))
	assertCompletionLabels(t, items, []string{"Instant"})

	items = completeSource("", source, strings.Index(source, "Iterator")+len("Iter"))
	assertCompletionLabels(t, items, []string{"Iterator"})
}

// rules/types/temporal.md §2: LSP loads the trusted core representation for
// temporal values, but its private backing fields remain visible only inside
// module core.
func TestCompletionScopesTemporalBackingFieldsToCore(t *testing.T) {
	root := t.TempDir()
	coreDir := filepath.Join(root, "sec", "core")
	if err := os.MkdirAll(filepath.Join(root, "sec", "stdlib"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(coreDir, 0755); err != nil {
		t.Fatal(err)
	}
	declarations := `module core

type duration struct { _nanoseconds: int64, }
type date struct { _epochDays: int32, }
type time struct { _nanosecondsSinceMidnight: uint64, }
type datetime struct {
	_epochDays: int32,
	_nanosecondsSinceMidnight: uint64,
}
`
	if err := os.WriteFile(filepath.Join(coreDir, "temporal.sec"), []byte(declarations), 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		typeName string
		fields   []string
	}{
		{"duration", []string{"_nanoseconds"}},
		{"date", []string{"_epochDays"}},
		{"time", []string{"_nanosecondsSinceMidnight"}},
		{"datetime", []string{"_epochDays", "_nanosecondsSinceMidnight"}},
	}
	fieldTypes := map[string]string{
		"_nanoseconds":              "int64",
		"_epochDays":                "int32",
		"_nanosecondsSinceMidnight": "uint64",
	}
	for _, test := range tests {
		t.Run(test.typeName, func(t *testing.T) {
			coreSource := fmt.Sprintf("module core\n\nfn Inspect(value: %s) void {\n\tlet observed := value\n\tobserved.\n}\n", test.typeName)
			corePath := filepath.Join(coreDir, "inspect_"+test.typeName+".sec")
			coreItems := completeSource(uriFromPath(corePath), coreSource, strings.Index(coreSource, "observed.")+len("observed."))
			assertCompletionLabels(t, coreItems, test.fields)
			for _, field := range test.fields {
				for _, item := range coreItems {
					if item.Label == field && item.Detail != fieldTypes[field] {
						t.Fatalf("completion %s detail = %q, want %q", field, item.Detail, fieldTypes[field])
					}
				}
			}

			userSource := fmt.Sprintf("module main\n\nfn Inspect(value: %s) void {\n\tlet observed := value\n\tobserved.\n}\n", test.typeName)
			userPath := filepath.Join(root, "main_"+test.typeName+".sec")
			userItems := completeSource(uriFromPath(userPath), userSource, strings.Index(userSource, "observed.")+len("observed."))
			for _, field := range test.fields {
				assertNoCompletionLabel(t, userItems, field)
			}
		})
	}
}

func TestCompletionIncludesRawPtrMembers(t *testing.T) {
	source := `module main

fn Use(ptr: RawPtr[byte]) void {
	ptr.
}
`

	items := completeSource("", source, strings.Index(source, "ptr.")+len("ptr."))
	assertCompletionLabels(t, items, []string{"Offset", "AddBytes", "Difference", "VolatileRead", "VolatileWrite"})
	wantDetail := map[string]string{"VolatileRead": "unsafe byte (effectful)", "VolatileWrite": "unsafe void (effectful)"}
	for _, item := range items {
		if detail, wanted := wantDetail[item.Label]; wanted && item.Detail != detail {
			t.Fatalf("volatile completion %s detail = %q", item.Label, item.Detail)
		}
	}
}

func TestRawPtrVolatileHoverUsesCompilerOwnedEffects(t *testing.T) {
	source := `module main

fn Use(ptr: RawPtr[byte]) byte {
	unsafe {
		return ptr.VolatileRead()
	}
}
`
	hoverOffset := strings.Index(source, "VolatileRead") + 2
	hover, ok := hoverForSource("", source, offsetPosition(source, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "unsafe fn VolatileRead() byte") ||
		!strings.Contains(hover.Contents.Value, "Result here: `byte`") ||
		!strings.Contains(hover.Contents.Value, "RawPtr[byte].VolatileRead") ||
		!strings.Contains(hover.Contents.Value, "Effects: `volatile-read`") {
		t.Fatalf("volatile compiler-known hover = %+v, %v", hover, ok)
	}
}

// TestCancellationRequestCompletionAndHover verifies that LSP projects the
// compiler-known cancellation members owned by Sema instead of duplicating
// their signatures or semantics.
//
// Rules:
//   - rules/concurrency/cancellation.md — § 5 "Symmetric task/thread cancellation surface"
//   - rules/concurrency/cancellation.md — § 59(2) "LSP hover and completion"
func TestCancellationRequestCompletionAndHover(t *testing.T) {
	for _, typeName := range []string{"Task", "Thread"} {
		source := fmt.Sprintf("module main\n\nfn Use(handle: %s[int]) void {\n\thandle.\n}\n", typeName)
		items := completeSource("", source, strings.Index(source, "handle.")+len("handle."))
		assertCompletionLabels(t, items, []string{"RequestCancel"})

		hoverSource := fmt.Sprintf("module main\n\nfn Use(handle: %s[int]) void {\n\thandle.RequestCancel()\n}\n", typeName)
		hoverOffset := strings.Index(hoverSource, "RequestCancel") + 2
		hover, ok := hoverForSource("", hoverSource, offsetPosition(hoverSource, hoverOffset))
		if !ok || !strings.Contains(hover.Contents.Value, "fn RequestCancel() void") ||
			!strings.Contains(hover.Contents.Value, typeName+"[int].RequestCancel") ||
			!strings.Contains(hover.Contents.Value, "idempotent") ||
			!strings.Contains(hover.Contents.Value, "without consuming") {
			t.Fatalf("%s RequestCancel hover = %+v, %v", typeName, hover, ok)
		}
	}
}

// TestThreadLocalV2CompletionAndHover verifies that tooling projects Sema's
// exact compiler-known TLS access surface with concrete generic substitution.
//
// Rules:
//   - rules/concurrency/thread_local.md — §§63–64 "LSP hover and completion"
//   - rules/tooling/lsp.md — "Thread-local v2 integration"
func TestThreadLocalV2CompletionAndHover(t *testing.T) {
	source := "module main\n\nfn Use(local: ThreadLocal[int]) void {\n\tlocal.\n}\n"
	items := completeSource("", source, strings.Index(source, "local.")+len("local."))
	assertCompletionLabels(t, items, []string{"Borrow", "BorrowMut", "Replace"})
	for _, removed := range []string{"Value", "value", "Take", "Get", "Set"} {
		for _, item := range items {
			if item.Label == removed {
				t.Fatalf("completion includes removed ThreadLocal member %s", removed)
			}
		}
	}

	hoverSource := "module main\n\nfn Use(local: ThreadLocal[int]) void {\n\tlet value: ref mut int := local.BorrowMut()\n\tdiscard value\n}\n"
	hoverOffset := strings.Index(hoverSource, "BorrowMut") + 2
	hover, ok := hoverForSource("", hoverSource, offsetPosition(hoverSource, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "fn BorrowMut() ref mut int") ||
		!strings.Contains(hover.Contents.Value, "ThreadLocal[int].BorrowMut") {
		t.Fatalf("ThreadLocal.BorrowMut hover = %+v, %v", hover, ok)
	}
}

func TestCompletionIncludesCompilerKnownMembers(t *testing.T) {
	source := "module main\n\nfn Use(text: string) void {\n\ttext.\n}\n"
	textItems := completeSource("", source, strings.Index(source, "text.")+len("text."))
	assertCompletionLabels(t, textItems, []string{"Len", "Ptr", "SizeOf", "ToByteArray", "ToCharArray", "ToRuneArray", "ToString"})

	source = "module main\n\nfn Use(values: rune[2]) void {\n\tvalues.\n}\n"
	valueItems := completeSource("", source, strings.Index(source, "values.")+len("values."))
	assertCompletionLabels(t, valueItems, []string{"IsEmpty", "Len", "Ptr", "SizeOf", "ToString"})

	source = "module main\n\nfn Use(values: int[]) void {\n\tvalues.\n}\n"
	dynamicItems := completeSource("", source, strings.Index(source, "values.")+len("values."))
	assertCompletionLabels(t, dynamicItems, []string{"Append", "Clear", "IsEmpty", "Len", "Ptr", "RemoveAt", "SizeOf", "ToString"})

	source = "module main\n\nfn Use(view: ref mut int[]) void {\n\tview.\n}\n"
	sliceItems := completeSource("", source, strings.Index(source, "view.")+len("view."))
	assertCompletionLabels(t, sliceItems, []string{"Fill", "IsEmpty", "Len", "Ptr", "Reverse", "SizeOf", "ToString"})

	source = "module main\n\nfn Use(values: list[int]) void {\n\tvalues.\n}\n"
	listItems := completeSource("", source, strings.Index(source, "values.")+len("values."))
	assertCompletionLabels(t, listItems, []string{"Append", "Capacity", "Clear", "Contains", "IndexOf", "Insert", "IsEmpty", "Len", "Ptr", "Remove", "RemoveAt", "Reverse", "SizeOf", "Sort", "SortBy", "ToString"})
	source = "module main\n\nfn Use(entries: map[int, string]) void {\n\tentries.\n}\n"
	mapItems := completeSource("", source, strings.Index(source, "entries.")+len("entries."))
	assertCompletionLabels(t, mapItems, []string{"Clear", "ContainsKey", "IsEmpty", "Len", "Remove", "ToString"})
	source = "module main\n\nfn Use(unique: set[int]) void {\n\tunique.\n}\n"
	setItems := completeSource("", source, strings.Index(source, "unique.")+len("unique."))
	assertCompletionLabels(t, setItems, []string{"Add", "Clear", "Contains", "Difference", "Intersection", "IsEmpty", "Len", "Remove", "SymmetricDifference", "ToString", "Union"})

	source = "module main\n\nfn Use() void {\n\tlet mut arena: Arena := Arena {}\n\tarena.\n}\n"
	arenaItems := completeSource("", source, strings.Index(source, "arena.")+len("arena."))
	assertCompletionLabels(t, arenaItems, []string{"Alloc", "New", "Ptr", "Release", "Reset", "SizeOf"})
}

// TestShapedRankShapeAndLenCompletionAndHover verifies that tooling projects
// the shaped facts resolved by Sema's compiler-known member registry.
//
// Rules:
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
//   - rules/collections/shaped-types.md — § 33 "LSP and tooling requirements"
//   - rules/corrections/applied/compiler_known_members-shaped-correction-20260813.md — "LSP integration"
func TestShapedRankShapeAndLenCompletionAndHover(t *testing.T) {
	source := "module main\n\nfn Inspect(value: matrix[int, 3, 4]) void {\n\tvalue.\n}\n"
	items := completeSource("", source, strings.Index(source, "value.")+len("value."))
	assertCompletionLabels(t, items, []string{"IsContiguous", "Len", "Rank", "Shape", "Strides"})

	hoverSource := "module main\n\nfn Inspect(value: matrix[int, 3, 4]) Shape[2] {\n\treturn value.Shape\n}\n"
	hoverOffset := strings.LastIndex(hoverSource, "Shape") + 1
	hover, ok := hoverForSource("", hoverSource, offsetPosition(hoverSource, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "property Shape: Shape[2]") ||
		!strings.Contains(hover.Contents.Value, "matrix[int, 3, 4].Shape") ||
		!strings.Contains(hover.Contents.Value, "extents: [3, 4]") {
		t.Fatalf("shaped Shape hover = %+v, %v", hover, ok)
	}
}

// rules/collections/shaped-types.md §§6–6.1 and §33: LSP consumes the
// compiler-known row-major Strides fact rather than maintaining a tooling-only
// shaped member table.
func TestShapedStridesCompletionAndHover(t *testing.T) {
	source := "module main\n\nfn Inspect(value: tensor[int, 2, 3, 4]) Strides[3] {\n\treturn value.Strides\n}\n"
	items := completeSource("", source, strings.Index(source, "value.Strides")+len("value."))
	assertCompletionLabels(t, items, []string{"Strides"})

	hoverOffset := strings.LastIndex(source, "Strides") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "property Strides: Strides[3]") ||
		!strings.Contains(hover.Contents.Value, "tensor[int, 2, 3, 4].Strides") ||
		!strings.Contains(hover.Contents.Value, "strides: [12, 4, 1]") {
		t.Fatalf("shaped Strides hover = %+v, %v", hover, ok)
	}
}

// rules/collections/shaped-types.md §§8 and 33: canonical dense owning shaped
// values expose the registry-owned, compile-time-known contiguity fact.
func TestShapedIsContiguousCompletionAndHover(t *testing.T) {
	source := "module main\n\nfn Inspect(value: vector[int, 8]) bool {\n\treturn value.IsContiguous\n}\n"
	items := completeSource("", source, strings.Index(source, "value.IsContiguous")+len("value."))
	assertCompletionLabels(t, items, []string{"IsContiguous"})

	hoverOffset := strings.LastIndex(source, "IsContiguous") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "property IsContiguous: bool") ||
		!strings.Contains(hover.Contents.Value, "vector[int, 8].IsContiguous") ||
		!strings.Contains(hover.Contents.Value, "known true") {
		t.Fatalf("shaped IsContiguous hover = %+v, %v", hover, ok)
	}
}

// TestCompletionIncludesCanonicalPanicInfoFields verifies that LSP projects
// the exact compiler-known Sema type rather than maintaining a second panic
// metadata shape.
//
// Rules:
//   - rules/errors/panic.md — § 13(3)–(7) "Panic information and reason IDs"
//   - rules/tooling/lsp.md — "Completion"
func TestCompletionIncludesCanonicalPanicInfoFields(t *testing.T) {
	source := "module main\n\nfn Inspect(info: PanicInfo) void {\n\tinfo.\n}\n"
	items := completeSource("", source, strings.Index(source, "info.")+len("info."))
	assertCompletionLabels(t, items, []string{"Column", "File", "Function", "ID", "Line"})
}

func TestCompletionKeepsNamedStringOptionFlowAndEnumMembers(t *testing.T) {
	sourcePath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "lsp", "named_string_underlying_members_valid.sec"))
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	source := string(contents)
	uri := "file://" + filepath.ToSlash(sourcePath)
	if diagnostics := analyze(uri, source); len(diagnostics) != 0 {
		t.Fatalf("named string Option fixture diagnostics: %+v", diagnostics)
	}

	valueSource := strings.Replace(source, `value.IndexOf("=")`, "value.", 1)
	// The untyped `let n := value.` site: the earlier typed
	// `let bytes: uint := value.SizeOf` filters to uint members.
	valueOffset := strings.Index(valueSource, "let n := value.") + len("let n := value.")
	valueItems := completeSource(uri, valueSource, valueOffset)
	assertCompletionLabels(t, valueItems, []string{
		"ByteAt", "Compare", "Contains", "Empty", "EndsWith",
		"IndexOf", "LastIndexOf", "Len", "Ptr", "SizeOf", "Split", "SplitOnce",
		// Whole-string case conversion lives in stdlib/str (2026-11-06).
		"SplitToArray", "StartsWith", "ToByteArray", "ToCharArray", "ToRuneArray",
		"ToString", "Trim", "TrimEnd", "TrimStart",
	})

	const selection = "StructuredFieldError.AllocationFailed"
	selectionOffset := strings.LastIndex(source, selection)
	if selectionOffset < 0 {
		t.Fatal("fixture has no StructuredFieldError selection")
	}
	enumSource := source[:selectionOffset] + "StructuredFieldError." + source[selectionOffset+len(selection):]
	enumOffset := selectionOffset + len("StructuredFieldError.")
	enumItems := completeSource(uri, enumSource, enumOffset)
	assertCompletionLabels(t, enumItems, []string{"AllocationFailed"})
}

func TestCompilerKnownMembersUseSemaFactsForTokensAndHover(t *testing.T) {
	source := `module main

fn Use(values: int[]) uint {
	values.Clear()
	return values.Len
}
`
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	clearStart := strings.Index(sourceLine(source, 3), "Clear")
	lenStart := strings.Index(sourceLine(source, 4), "Len")
	assertSemanticToken(t, tokens, 3, clearStart, len("Clear"), "method")
	assertSemanticToken(t, tokens, 4, lenStart, len("Len"), "property")

	hoverOffset := strings.LastIndex(source, "Len") + 1
	hover, ok := hoverForSource("", source, offsetPosition(source, hoverOffset))
	if !ok || !strings.Contains(hover.Contents.Value, "property Len: uint") || !strings.Contains(hover.Contents.Value, "int[].Len") {
		t.Fatalf("compiler-known hover = %+v, %v", hover, ok)
	}
}

func TestCompletionIncludesStaticCompilerKnownMembers(t *testing.T) {
	source := "module main\n\nfn Use() void {\n\tint32.\n}\n"
	integerItems := completeSource("", source, strings.Index(source, "int32.")+len("int32."))
	assertCompletionLabels(t, integerItems, []string{"Bits", "Max", "Min", "SizeOf"})

	source = "module main\n\nfn Use() void {\n\tstring.\n}\n"
	stringItems := completeSource("", source, strings.Index(source, "string.")+len("string."))
	assertCompletionLabels(t, stringItems, []string{"FromByteArray", "FromRuneArray", "SizeOf"})

	source = "module main\n\nfn Use() void {\n\tArena.\n}\n"
	arenaItems := completeSource("", source, strings.Index(source, "Arena.")+len("Arena."))
	assertCompletionLabels(t, arenaItems, []string{"FromBuffer", "Growable", "SizeOf", "WithCapacity"})
}

func TestCompletionIncludesContractModifiers(t *testing.T) {
	cases := []struct {
		source string
		labels []string
	}{
		{"type PageSize int m", []string{"multipleOf"}},
		{"type Tags string[] n", []string{"notEmpty"}},
		{"type Tags string[] u", []string{"unique"}},
		{"type Measurement float f", []string{"finite"}},
		{"type OddNumber int o", []string{"odd"}},
		{"type EvenNumber int e", []string{"even"}},
	}

	for _, tc := range cases {
		source := "module main\n\n" + tc.source
		items := completeSource("", source, len(source))
		assertCompletionLabels(t, items, tc.labels)
	}
}

func TestContractCompletionUsesCanonicalLexerInventory(t *testing.T) {
	want := append([]string{"range", "in"}, lexer.ContractStartWords()...)
	if !reflect.DeepEqual(contractCompletionWords, want) {
		t.Fatalf("contractCompletionWords = %v, want %v", contractCompletionWords, want)
	}
}

func TestCompletionIncludesSpawnModifiers(t *testing.T) {
	cases := []struct {
		source string
		labels []string
	}{
		{"spawn t", []string{"task", "thread"}},
		{"spawn p", []string{"process"}},
	}

	for _, tc := range cases {
		source := "module main\n\nfn main() void {\n\tlet worker := " + tc.source + "\n}\n"
		items := completeSource("", source, strings.Index(source, tc.source)+len(tc.source))
		assertCompletionLabels(t, items, tc.labels)
	}
}

func TestAnalyzeReportsUniqueContractOnString(t *testing.T) {
	source := `module main

type Bad string unique
`

	diagnostics := analyze("file:///tmp/sec-lsp-contract-test/main.sec", source)
	assertDiagnosticMessage(t, diagnostics, "unique contract does not apply to string")
}

func TestCompletionFiltersBoolReturnValues(t *testing.T) {
	source := `module main

fn Check() bool {
	return true
}

fn main(ready: bool, name: string) bool {
	return /*cursor*/
}
`

	offset := strings.Index(source, "/*cursor*/")
	source = strings.Replace(source, "/*cursor*/", "", 1)
	items := completeSource("", source, offset)
	assertCompletionLabels(t, items, []string{"Check", "false", "ready", "true"})
	assertNoCompletionLabel(t, items, "fallthrough")
	assertNoCompletionLabel(t, items, "name")
	assertNoCompletionLabel(t, items, "string")
}

func TestCompletionFiltersStringReturnValues(t *testing.T) {
	source := `module main

fn Title() string {
	return "sec"
}

fn main(ready: bool, title: string) string {
	return t
}
`

	items := completeSource("", source, strings.Index(source, "return t")+len("return t"))
	assertCompletionLabels(t, items, []string{"Title", "title"})
	assertNoCompletionLabel(t, items, "true")
	assertNoCompletionLabel(t, items, "fallthrough")
	assertNoCompletionLabel(t, items, "ready")
}

func TestFormatSourceIndentsSwitchCaseBodies(t *testing.T) {
	input := `module main

fn Classify(value: int) int {
switch value {
case 0:
return 0
case 1, 2:
if value == 1 {
return 10
}
return 20
default:
// Unknown value.
return -1
}
}
`

	want := `module main

fn Classify(value: int) int {
    switch value {
        case 0:
            return 0
        case 1, 2:
            if value == 1 {
                return 10
            }
            return 20
        default:
            // Unknown value.
            return -1
    }
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceIndentsSelectBranches(t *testing.T) {
	input := `fn Use(rx: Receiver[int], tx: Sender[int]) void {
select {
value := rx.Receive() => {
discard value
}
tx.Send(1) => {
return
}
after 10 => {
return
}
default => {
return
}
}
}
`

	want := `fn Use(rx: Receiver[int], tx: Sender[int]) void {
    select {
        value := rx.Receive() => {
            discard value
        }
        tx.Send(1) => {
            return
        }
        after 10 => {
            return
        }
        default => {
            return
        }
    }
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func assertCompletionLabels(t *testing.T, items []completionItem, labels []string) {
	t.Helper()
	got := map[string]bool{}
	for _, item := range items {
		got[item.Label] = true
	}
	for _, label := range labels {
		if !got[label] {
			t.Fatalf("missing completion %q in %+v", label, items)
		}
	}
}

func assertDocumentSymbolNames(t *testing.T, symbols []documentSymbol, names []string) {
	t.Helper()
	seen := map[string]bool{}
	for _, symbol := range symbols {
		seen[symbol.Name] = true
	}
	for _, name := range names {
		if !seen[name] {
			t.Fatalf("missing document symbol %q in %+v", name, symbols)
		}
	}
}

func assertDocumentSymbolRangesContainSelections(t *testing.T, symbols []documentSymbol) {
	t.Helper()
	for _, symbol := range symbols {
		if comparePosition(symbol.SelectionRange.Start, symbol.Range.Start) < 0 ||
			comparePosition(symbol.SelectionRange.End, symbol.Range.End) > 0 {
			t.Fatalf("document symbol %q selectionRange %+v is not contained in range %+v", symbol.Name, symbol.SelectionRange, symbol.Range)
		}
		assertDocumentSymbolRangesContainSelections(t, symbol.Children)
	}
}

type decodedSemanticToken struct {
	Line      int
	Start     int
	Length    int
	TokenType string
	Modifiers []string
}

func decodeSemanticTokens(tokens semanticTokens) []decodedSemanticToken {
	decoded := []decodedSemanticToken{}
	line := 0
	start := 0
	for i := 0; i+4 < len(tokens.Data); i += 5 {
		line += tokens.Data[i]
		if tokens.Data[i] == 0 {
			start += tokens.Data[i+1]
		} else {
			start = tokens.Data[i+1]
		}
		tokenType := ""
		if tokens.Data[i+3] >= 0 && tokens.Data[i+3] < len(semanticTokenTypes) {
			tokenType = semanticTokenTypes[tokens.Data[i+3]]
		}
		modifiers := []string{}
		for index, modifier := range semanticTokenModifiers {
			if tokens.Data[i+4]&(1<<index) != 0 {
				modifiers = append(modifiers, modifier)
			}
		}
		decoded = append(decoded, decodedSemanticToken{
			Line:      line,
			Start:     start,
			Length:    tokens.Data[i+2],
			TokenType: tokenType,
			Modifiers: modifiers,
		})
	}
	return decoded
}

func assertSemanticTokenWithModifier(t *testing.T, tokens []decodedSemanticToken, line int, start int, length int, tokenType string, modifier string) {
	t.Helper()
	for _, token := range tokens {
		if token.Line != line || token.Start != start || token.Length != length {
			continue
		}
		if token.TokenType != tokenType || !containsString(token.Modifiers, modifier) {
			t.Fatalf("semantic token at %d:%d = %q %+v, want %q with %q; tokens=%+v", line, start, token.TokenType, token.Modifiers, tokenType, modifier, tokens)
		}
		return
	}
	t.Fatalf("missing semantic token at %d:%d length %d type %q with modifier %q; tokens=%+v", line, start, length, tokenType, modifier, tokens)
}

func assertSemanticTokenWithoutModifier(t *testing.T, tokens []decodedSemanticToken, line int, start int, length int, tokenType string, modifier string) {
	t.Helper()
	for _, token := range tokens {
		if token.Line != line || token.Start != start || token.Length != length {
			continue
		}
		if token.TokenType != tokenType || containsString(token.Modifiers, modifier) {
			t.Fatalf("semantic token at %d:%d = %q %+v, want %q without %q; tokens=%+v", line, start, token.TokenType, token.Modifiers, tokenType, modifier, tokens)
		}
		return
	}
	t.Fatalf("missing semantic token at %d:%d length %d type %q without modifier %q; tokens=%+v", line, start, length, tokenType, modifier, tokens)
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func assertSemanticToken(t *testing.T, tokens []decodedSemanticToken, line int, start int, length int, tokenType string) {
	t.Helper()
	for _, token := range tokens {
		if token.Line == line && token.Start == start && token.Length == length {
			if token.TokenType != tokenType {
				t.Fatalf("semantic token at %d:%d type = %q, want %q; tokens=%+v", line, start, token.TokenType, tokenType, tokens)
			}
			return
		}
	}
	t.Fatalf("missing semantic token at %d:%d length %d type %q; tokens=%+v", line, start, length, tokenType, tokens)
}

func sourceLine(source string, line int) string {
	lines := strings.Split(source, "\n")
	if line < 0 || line >= len(lines) {
		return ""
	}
	return lines[line]
}

func assertNoCompletionLabel(t *testing.T, items []completionItem, label string) {
	t.Helper()
	for _, item := range items {
		if item.Label == label {
			t.Fatalf("unexpected completion %q in %+v", label, items)
		}
	}
}

func assertDiagnosticMessage(t *testing.T, diagnostics []diagnostic, message string) {
	t.Helper()
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, message) {
			return
		}
	}
	t.Fatalf("missing diagnostic containing %q in %+v", message, diagnostics)
}

func TestFormatSourceIndentsGroupedImports(t *testing.T) {
	input := `module main

import (
"fmt"
sys "platform/linux/amd64"
)
`

	// rules/tooling/formatter.md — § 13(7)–(9): imports form one alphabetic
	// sequence; the formatter does not separate a platform import class.
	want := `module main

import (
    "fmt"
    sys "platform/linux/amd64"
)
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceAlignsDeclarationTrailingComments(t *testing.T) {
	input := `enum Status {
New, // new
InProgress,   // active
Done,        // done
}
`
	want := `enum Status {
    New,        // new
    InProgress, // active
    Done,       // done
}
`
	if got := formatSource(input); got != want {
		t.Fatalf("LSP formatter did not use shared comment alignment:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSourceHandlesBootstrapLexerDelimiters(t *testing.T) {
	input := `fn NewWithFile(input: string,file: string) Result[Lexer, AllocationError] {
let runes := try input.ToRuneArray()

return Ok(Lexer {
input: runes
file: file
pos: 0
line: 1
column: 1
})
}

fn Next() Token {
return self.token(
lookupIdent(literal),
literal,
line,
column,
)
}

fn ReadBrace() Token {
switch ch {
case '{':
return self.readOne(LBRACE)
case '}':
return self.readOne(RBRACE)
}
return self.readOne(ILLEGAL)
}
`

	want := `fn NewWithFile(input: string, file: string) Result[Lexer, AllocationError] {
    let runes := try input.ToRuneArray()

    return Ok(Lexer {
        input: runes
        file: file
        pos: 0
        line: 1
        column: 1
    })
}

fn Next() Token {
    return self.token(
        lookupIdent(literal),
        literal,
        line,
        column,
    )
}

fn ReadBrace() Token {
    switch ch {
        case '{':
            return self.readOne(LBRACE)
        case '}':
            return self.readOne(RBRACE)
    }
    return self.readOne(ILLEGAL)
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceNormalizesSingleLineFunctionParameters(t *testing.T) {
	input := `fn token(        typ: TokenType,        lexeme: string,        line: int,        column: int,) Token {
return Token{}
}
`

	want := `fn token(typ: TokenType, lexeme: string, line: int, column: int) Token {
    return Token {}
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceUsesCSTGenericConstraintRole(t *testing.T) {
	input := `fn Save[T: First&Comparable](value: int, mask: int) void {
discard value&mask
}
`
	// The generic constraint & and the bitwise & are formatted through their
	// own parser roles (constraint conjunction and binary operator).
	want := `fn Save[T: First & Comparable](value: int, mask: int) void {
    discard value & mask
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourcePreservesMalformedDocumentByteForByte(t *testing.T) {
	input := "fn Broken() void {\r\n\tlet values := [1, 2\r\n"
	if got := formatSource(input); got != input {
		t.Fatalf("formatSource changed malformed document:\n got %q\nwant %q", got, input)
	}
}

func TestFormatSourceNormalizesSameLineMatchBlockSpacing(t *testing.T) {
	input := `match self.Domain {
Some(domain) => {                 out += "; Domain=" + domain            }
None => {             }
}
`
	want := `match self.Domain {
    Some(domain) => {
        out += "; Domain=" + domain
    }
    None => {
    }
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceNormalizesLetDeclarationList(t *testing.T) {
	input := `fn token(        typ: TokenType,        lexeme: string,        line: int,        column: int,) Token {
let line := l.line,         column := l.column,         start := l.pos
func(callback)
}
`

	want := `fn token(typ: TokenType, lexeme: string, line: int, column: int) Token {
    let line := l.line, column := l.column, start := l.pos
    func(callback)
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceDoesNotApplyLanguageCorrections(t *testing.T) {
	input := `func token() Token {
}
`
	if got := formatSource(input); got != input {
		t.Fatalf("formatSource applied an opt-in language correction: %q", got)
	}
}

func TestFormatSourcePreservesExplicitMoveOperators(t *testing.T) {
	input := `fn Move() void {
let moved :<- source
target <- replacement
}
`

	want := `fn Move() void {
    let moved :<- source
    target <- replacement
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceIndentsTypedDeclarationGroup(t *testing.T) {
	input := `module main

TokenType (
ILLEGAL := "ILLEGAL",
EOF := "EOF",
IDENT := "IDENT",
)

fn main() int {
return 0
}
`

	want := `module main

TokenType (
    ILLEGAL := "ILLEGAL",
    EOF     := "EOF",
    IDENT   := "IDENT",
)

fn main() int {
    return 0
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestFormatSourceIndentsNestedSwitchCaseBodies(t *testing.T) {
	input := `fn Nested(outer: int, inner: bool) int {
switch outer {
case 1:
switch inner {
case true:
return 10
case false:
return 11
}
default:
return 0
}
}
`

	want := `fn Nested(outer: int, inner: bool) int {
    switch outer {
        case 1:
            switch inner {
                case true:
                    return 10
                case false:
                    return 11
            }
        default:
            return 0
    }
}
`

	if got := formatSource(input); got != want {
		t.Fatalf("formatSource() mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestCompletionReturnsImplMembersForSelf(t *testing.T) {
	source := `module main

type Counter struct {
	value: int,
	storage: EventStorage[int, 4],
}

impl Counter {
	event Changed using storage

	property Current: int {
		get {
			return self.value
		}
	}

	fn advance() int {
		return self.value + 1
	}

	fn Complete() void {
		self.
	}
}
`

	offset := strings.LastIndex(source, "self.") + len("self.")
	items := completeSource("", source, offset)
	assertCompletionLabels(t, items, []string{"Changed", "Current", "Complete", "advance", "storage", "value"})

	for _, item := range items {
		if item.Label == "advance" && item.Detail != "int" {
			t.Fatalf("advance completion detail. got=%q want=int", item.Detail)
		}
	}
}

// rules/declarations/static.md, sections 8 and 11.
func TestCompletionSeparatesStaticAndInstanceMembers(t *testing.T) {
	declarations := `module main

type Counter struct { value: int }

impl Counter {
	static let Maximum: int := 100
    static property Current: int { get { return Counter.Maximum } }
    property Value: int { get { return self.value } }
    static fn Make() Counter { return Counter { value: 0 } }
    fn Read() int { return self.value }
}
`
	source := declarations + "\nfn Use() void {\n    Counter.\n}\n"
	staticOffset := strings.Index(source, "Counter.\n") + len("Counter.")
	assertCompletionLabels(t, completeSource("", source, staticOffset), []string{"Current", "Make", "Maximum", "SizeOf"})
	source = declarations + "\nfn Use(counter: Counter) void {\n    counter.\n}\n"
	instanceOffset := strings.Index(source, "counter.\n") + len("counter.")
	assertCompletionLabels(t, completeSource("", source, instanceOffset), []string{"Read", "SizeOf", "Value", "value"})
}

// Rules: static.md section 6: only explicit static bindings enter type completion.
func TestOnlyStaticLetEntersTypeCompletion(t *testing.T) {
	source := `module main

type Program string

impl Program {
	let OneCare := "Zebra OneCare"
	static let VIQ := "Z1C+VIQ"
}

fn Use() void {
	Program.
}
`
	offset := strings.Index(source, "Program.\n") + len("Program.")
	assertCompletionLabels(t, completeSource("", source, offset), []string{"SizeOf", "VIQ"})

	for _, item := range completeSource("", source, offset) {
		if item.Label == "OneCare" {
			t.Fatal("instance binding offered on type")
		}
	}
	for _, item := range analyze("", source) {
		if item.Code == diagnostics.RedundantAssociatedStatic {
			t.Fatalf("incorrect static rewrite diagnostic: %+v", item)
		}
	}
}

func TestCompletionReturnsStringBackedEnumMembers(t *testing.T) {
	source := `module main

enum Program string {
	OneCare = "Zebra OneCare",
	VIQ = "Z1C+VIQ",
}

fn Use() void {
	Program.
}
`
	offset := strings.Index(source, "Program.\n") + len("Program.")
	items := completeSource("", source, offset)
	assertCompletionLabels(t, items, []string{"OneCare", "VIQ"})
	for _, item := range items {
		if item.Label == "OneCare" && (item.Kind != 20 || item.Detail != "Program") {
			t.Fatalf("string enum completion = %+v, want enum member of Program", item)
		}
	}
}

func TestCompletionReturnsEnumMembersAndUnionVariantsAfterTypeDot(t *testing.T) {
	enumSource := `module main

enum Method {
    GET,
    HEAD,
    POST,
    PUT,
    DELETE,
    CONNECT,
    OPTIONS,
    TRACE,
    PATCH,
}

fn FromString(In: string) Method {
    let mut mt: Method
    mt = Method.
    return mt
}
`
	enumOffset := strings.Index(enumSource, "Method.\n") + len("Method.")
	enumItems := completeSource("", enumSource, enumOffset)
	assertCompletionLabels(t, enumItems, []string{"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE"})
	for _, item := range enumItems {
		if item.Label == "PATCH" && (item.Kind != 20 || item.Detail != "Method") {
			t.Fatalf("PATCH completion = %+v, want enum member of Method", item)
		}
	}

	unionSource := `module main

type Response union {
    Success(string),
    Empty,
    Detailed {
        code: int,
    },
}

fn Build() void {
    Response.
}
`
	unionOffset := strings.Index(unionSource, "Response.\n") + len("Response.")
	unionItems := completeSource("", unionSource, unionOffset)
	assertCompletionLabels(t, unionItems, []string{"Detailed", "Empty", "Success"})
}

func TestLSPAnalysisDepthFromProjectManifest(t *testing.T) {
	dir := t.TempDir()
	manifestDir := filepath.Join(dir, ".sec")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "main.sec")
	if err := os.WriteFile(sourcePath, []byte("module main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		config string
		want   sema.AnalysisDepth
	}{
		{"[project]\nname = \"test\"\n", sema.AnalysisInteractive},
		{"[analysis]\nlsp_depth = \"interactive\"\n", sema.AnalysisInteractive},
		{"[analysis]\nlsp_depth = \"standard\"\n", sema.AnalysisStandard},
		{"[analysis]\nlsp_depth = \"deep\"\n", sema.AnalysisDeep},
		{"[analysis]\nlsp_depth = \"unsupported\"\n", sema.AnalysisInteractive},
	} {
		if err := os.WriteFile(filepath.Join(manifestDir, "sec.toml"), []byte(test.config), 0644); err != nil {
			t.Fatal(err)
		}
		if got := lspAnalysisDepth(sourcePath); got != test.want {
			t.Fatalf("lspAnalysisDepth with %q = %q, want %q", test.config, got, test.want)
		}
	}
}

func TestCompletionNestedMembersFromSibling(t *testing.T) {
	active, err := os.ReadFile("../../testdata/module_siblings/completion.sec")
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := os.ReadFile("../../testdata/module_siblings/completion_types.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, overlay := range []bool{false, true} {
		for _, tc := range []struct {
			selector string
			labels   []string
		}{
			{"AuthError.Invalid", []string{"Invalid", "InvalidCredentials", "Unimplemented"}},
			{"Reply.Empty", []string{"Empty", "Text"}},
			{"header.Value", []string{"SizeOf", "Value"}},
		} {
			t.Run(fmt.Sprintf("%s/overlay=%t", tc.selector, overlay), func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "completion.sec")
				siblingPath := filepath.Join(dir, "types.sec")
				snapshots := sourceOverlay{Sources: map[string]string{}}
				if overlay {
					snapshots.Sources[siblingPath] = string(sibling)
				} else if err := os.WriteFile(siblingPath, sibling, 0644); err != nil {
					t.Fatal(err)
				}
				dot := strings.Index(tc.selector, ".")
				source := strings.Replace(string(active), tc.selector, tc.selector[:dot+1], 1)
				offset := strings.Index(source, tc.selector[:dot+1]) + dot + 1
				assertCompletionLabels(t, completeSource(uriFromPath(path), source, offset, snapshots), tc.labels)
				// A separate bodyless declaration must not disable recovered completion.
				assertCompletionLabels(t, completeSource(uriFromPath(path), source+"\nfn Pending() void\n", offset, snapshots), tc.labels)
			})
		}
	}
}

// The contextual `regex` pattern contract is classified from its parser role;
// the same spelling used as a function name stays an ordinary declaration.
//
// Rules:
//   - rules/types/contracts.md — "Applicability"
//   - rules/foundations/lexical_structure.md — §23 tooling classification
func TestSemanticTokensClassifyRegexContractOnlyInContractPosition(t *testing.T) {
	source := "type Email string regex \"^[a-z]+$\"\nfn regex() void {}\n"
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	assertSemanticToken(t, tokens, 0, 18, len("regex"), "modifier")
	for _, token := range tokens {
		if token.Line == 1 && token.Start == 3 && token.TokenType == "modifier" {
			t.Fatalf("function name regex classified as contract modifier: %+v", token)
		}
	}
}

// Hover on a contracted named type presents its resolved contracts, including
// inherited ones, in source order.
//
// Rules:
//   - rules/tooling/lsp.md — "Hover" (contracts)
//   - rules/types/contracts.md — "Composition"
func TestHoverShowsResolvedContracts(t *testing.T) {
	source := "module main\n\ntype Percent int range 0..100 even default 2\ntype Half Percent multipleOf 4\ntype Role string in [\"a\", \"b\"] minLen 1\n"
	cases := []struct {
		pos  position
		want string
	}{
		{position{Line: 2, Character: 6}, "Contracts: `range 0..100` `even`"},
		{position{Line: 3, Character: 6}, "Contracts: `range 0..100` `even` `multipleOf 4`"},
		{position{Line: 4, Character: 6}, "Contracts: `in [\"a\", \"b\"]` `minLen 1`"},
	}
	for _, tc := range cases {
		hover, ok := hoverForSource("file:///contracts.sec", source, tc.pos)
		if !ok || !strings.Contains(hover.Contents.Value, tc.want) {
			t.Fatalf("hover at %v = %q, want %q", tc.pos, hover.Contents.Value, tc.want)
		}
	}
}

// Semantic tokens distinguish built-in lowercase types from nominal types and
// mark visibility-prefixed identifiers, as the lexical tooling rule requires.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §23 "LSP and syntax-highlighting requirements"
//   - rules/foundations/names_scopes_visibility.md — underscore visibility prefixes
//   - rules/tooling/lsp.md — "Semantic tokens"
func TestSemanticTokensDistinguishBuiltinTypesAndVisibilityPrefixes(t *testing.T) {
	source := "module main\n\ntype Point struct {\n    x: int,\n}\n\nfn Work(_hidden: int, __secret: int, plain: set[int], point: Point) void { discard point discard plain discard __secret discard _hidden}\n"
	tokens := decodeSemanticTokens(semanticTokensForSource("", source))
	line := 6
	text := strings.Split(source, "\n")[line]
	at := func(word string) int { return strings.Index(text, word) }
	assertSemanticTokenWithModifier(t, tokens, line, at("int,"), 3, "type", "defaultLibrary")
	assertSemanticTokenWithModifier(t, tokens, line, at("set"), 3, "type", "defaultLibrary")
	assertSemanticTokenWithoutModifier(t, tokens, line, at("Point)"), 5, "type", "defaultLibrary")
	assertSemanticTokenWithModifier(t, tokens, line, at("_hidden"), len("_hidden"), "variable", "modulePrivate")
	assertSemanticTokenWithModifier(t, tokens, line, at("__secret"), len("__secret"), "variable", "ownerPrivate")
	assertSemanticTokenWithoutModifier(t, tokens, line, at("plain"), len("plain"), "variable", "modulePrivate")
}

// Hover identifies whether a compiler-known member is a replaceable fallback
// or an authoritative property.
//
// Rule: rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — § 24(2), § 24(4).
func TestHoverShowsCompilerKnownMemberCategory(t *testing.T) {
	source := "module main\n\nfn Use(values: int[]) uint {\n    let text := values.ToString()\n    discard text\n    return values.SizeOf\n}\n"
	lines := strings.Split(source, "\n")
	for _, test := range []struct {
		line int
		word string
		want string
	}{
		{3, "ToString", "Compiler-provided fallback"},
		{5, "SizeOf", "Authoritative compiler property"},
	} {
		character := strings.Index(lines[test.line], test.word) + 1
		hover, ok := hoverForSource("file:///category.sec", source, position{Line: test.line, Character: character})
		if !ok || !strings.Contains(hover.Contents.Value, test.want) {
			t.Fatalf("hover on %s = %q, want %q", test.word, hover.Contents.Value, test.want)
		}
	}
}

// The editor places a diagnostic at its range, so the message must not repeat
// the primary location; a related location stays in the text and is attached
// as navigable related information.
//
// Rules:
//   - rules/tooling/diagnostics.md — § 15(3) LSP rendering
func TestSemaDiagnosticOmitsPrimaryLocationAndLinksRelatedLocation(t *testing.T) {
	diagnostic := semaDiagnostic(sema.Error{
		Message:        "value value was consumed by call here and is no longer available",
		File:           "/tmp/main.sec",
		Line:           5,
		Column:         3,
		PreviousFile:   "/tmp/main.sec",
		PreviousLine:   4,
		PreviousColumn: 7,
	}, 1, "\n\n\n\n  value")
	if strings.Contains(diagnostic.Message, "at /tmp/main.sec:5:3") {
		t.Fatalf("message repeats the primary location: %q", diagnostic.Message)
	}
	if !strings.Contains(diagnostic.Message, "previous declaration at /tmp/main.sec:4:7") {
		t.Fatalf("message lost the related location: %q", diagnostic.Message)
	}
	if len(diagnostic.RelatedInformation) != 1 || diagnostic.RelatedInformation[0].Location.Range.Start != (position{Line: 3, Character: 6}) ||
		!strings.HasSuffix(diagnostic.RelatedInformation[0].Location.URI, "/tmp/main.sec") {
		t.Fatalf("related information = %+v", diagnostic.RelatedInformation)
	}
}

// A related location in another file is converted to UTF-16 with that file's
// own text, preferring an unsaved open document over disk: an emoji before the
// related column occupies two UTF-16 code units, so the character offset is
// one more than the scalar offset.
//
// Rules:
//   - rules/tooling/lsp.md — "Shared diagnostic model", protocol position encoding
func TestRelatedLocationUsesRelatedFileUTF16Columns(t *testing.T) {
	relatedPath := filepath.Join(t.TempDir(), "other.sec")
	relatedText := "/* \U0001F600 */ let first := 1\n"
	overlay := sourceOverlay{Sources: map[string]string{normalizedSourcePath(relatedPath): relatedText}}
	diagnostic := semaDiagnosticWithSources(sema.Error{
		Message:        "conflict",
		Line:           1,
		Column:         1,
		PreviousFile:   relatedPath,
		PreviousLine:   1,
		PreviousColumn: 14,
	}, 1, "file:///current.sec", "let x := 1\n", overlay)
	if len(diagnostic.RelatedInformation) != 1 {
		t.Fatalf("related information = %+v", diagnostic.RelatedInformation)
	}
	start := diagnostic.RelatedInformation[0].Location.Range.Start
	if start.Line != 0 || start.Character != 14 {
		t.Fatalf("related start = %+v, want line 0 character 14 (scalar column 13 plus one surrogate unit)", start)
	}
}

// Hover on a shaped binding presents the shaped facts Sema resolved for its
// type: rank, static shape, Len, strides, and contiguity for owning shaped
// values, and a runtime-shape statement for a rank-only view. Non-shaped
// bindings get no shaped section.
//
// Rules:
//   - rules/tooling/lsp.md — "Shaped values"
func TestHoverPresentsShapedFactsForBindings(t *testing.T) {
	text := "fn Use(values: vector[float32, 3], grid: matrix[int, 2, 4], view: tensor_view[float32, 2], plain: int) int {\n    return plain\n}\n"
	tests := []struct {
		needle string
		want   string
	}{
		{needle: "values:", want: "Shaped `vector`: Rank `1` · Shape `[3]` (static) · Len `3` · Strides `[1]` · IsContiguous `true`"},
		{needle: "grid:", want: "Shaped `matrix`: Rank `2` · Shape `[2, 4]` (static) · Len `8` · Strides `[4, 1]` · IsContiguous `true`"},
		{needle: "view:", want: "Shaped `tensor_view`: Rank `2` · Shape known at run time"},
		{needle: "plain:", want: ""},
	}
	for _, test := range tests {
		offset := strings.Index(text, test.needle)
		result, ok := hoverForSource("file:///shaped.sec", text, position{Line: 0, Character: offset + 1})
		if !ok {
			t.Fatalf("%s: no hover", test.needle)
		}
		if test.want == "" {
			if strings.Contains(result.Contents.Value, "Shaped `") {
				t.Fatalf("%s: unexpected shaped section:\n%s", test.needle, result.Contents.Value)
			}
			continue
		}
		if !strings.Contains(result.Contents.Value, test.want) {
			t.Fatalf("%s hover:\n%s\nwant %q", test.needle, result.Contents.Value, test.want)
		}
	}
}

// Completion and hover present the exact thread-v2 surface from the shared
// compiler-known registry: CamelCase owner members on Thread[T], and only the
// metadata members on ThreadObserver[T].
//
// Rules:
//   - rules/concurrency/threads.md — § 26, § 40
//   - rules/tooling/lsp.md — compiler-known member registry
func TestThreadV2SurfaceInCompletionAndHover(t *testing.T) {
	prefix := "fn Work() void {\n}\n\nfn Run() void {\n    let worker := try spawn thread Work() { Err(_) => { return } }\n    let observer := worker.Observe()\n    let status := worker.Status\n    "
	labels := func(text string) map[string]bool {
		found := map[string]bool{}
		for _, item := range completeSource("file:///thread.sec", text, len(text), sourceOverlay{}) {
			found[item.Label] = true
		}
		return found
	}
	owner := labels(prefix + "worker.")
	for _, name := range []string{"ID", "Name", "Status", "Observe", "Start", "RequestCancel"} {
		if !owner[name] {
			t.Fatalf("Thread[void] completion lacks %s: %v", name, owner)
		}
	}
	if owner["status"] || owner["value"] {
		t.Fatalf("Thread[void] completion offers a legacy lowercase member: %v", owner)
	}
	observer := labels(prefix + "observer.")
	for _, name := range []string{"ID", "Name", "Status"} {
		if !observer[name] {
			t.Fatalf("ThreadObserver[void] completion lacks %s: %v", name, observer)
		}
	}
	for _, name := range []string{"Start", "RequestCancel", "Observe"} {
		if observer[name] {
			t.Fatalf("ThreadObserver[void] completion offers owner-only %s", name)
		}
	}

	text := prefix + "discard status\n    detach worker\n}\n"
	offset := strings.Index(text, "worker.Status") + len("worker.")
	line := strings.Count(text[:offset], "\n")
	column := offset - strings.LastIndex(text[:offset], "\n") - 1
	result, ok := hoverForSource("file:///thread.sec", text, position{Line: line, Character: column + 1})
	if !ok || !strings.Contains(result.Contents.Value, "property Status: ThreadStatus") {
		t.Fatalf("hover = %+v, want the registry signature of Status", result)
	}
}

// Hover on a quantity shows its dimension derivation from Sema's unit facts:
// each normalized factor with its declared dimension and scale, the resulting
// canonical dimension, and the exact combined scale.
//
// Rules:
//   - rules/tooling/lsp.md — "Unit actions" (Show dimension derivation, Show exact scale and offset)
//   - rules/types/units.md — "LSP requirements"
func TestHoverShowsUnitDimensionDerivation(t *testing.T) {
	source := `module main

unit km physical
impl <km> {
    Dimension: [length^1]
    Kind: length
    Scale: 1000
}

unit s physical
impl <s> {
    Dimension: [time^1]
    Kind: time
    Scale: 1
}

fn Use(acceleration: decimal<km/s^2>) void { discard acceleration
}
`
	offset := strings.LastIndex(source, "acceleration")
	result, ok := hoverForSource("", source, offsetPosition(source, offset))
	if !ok {
		t.Fatal("missing hover")
	}
	for _, want := range []string{
		"Dimension derivation:",
		"- `km`: [length^1], scale `1000`",
		"- `s^-2`: [time^1], scale `1`",
		"= [length^1, time^-2], exact scale `1000`",
	} {
		if !strings.Contains(result.Contents.Value, want) {
			t.Fatalf("hover lacks %q:\n%s", want, result.Contents.Value)
		}
	}
}

// A value of another unit of the same quantity gets a quick fix that applies
// Sema's proven explicit conversion; applying it removes the diagnostic. A
// dimension mismatch or a carrier change gets no conversion action.
//
// Rules:
//   - rules/tooling/lsp.md — "Unit actions"
//   - rules/types/units.md — "LSP requirements"
func TestUnitConversionCodeActionAppliesProvenConversion(t *testing.T) {
	prelude := "module main\n\nunit km physical\nimpl <km> {\n    Dimension: [length^1]\n    Kind: length\n    Scale: 1000\n}\n\n"
	text := prelude + "fn Use(distance: decimal<km>) decimal<m> {\n    let converted: decimal<m> := distance\n    return converted\n}\n"
	uri := "file:///units.sec"
	reported := analyze(uri, text)
	actions := unitConversionCodeActions(uri, text, reported, sourceOverlay{})
	if len(actions) != 1 || actions[0].Title != "Convert explicitly to m with <m>(distance)" {
		t.Fatalf("actions = %+v (diagnostics %+v)", actions, reported)
	}
	edits := actions[0].Edit.Changes[uri]
	if len(edits) != 1 {
		t.Fatalf("edits = %+v", edits)
	}
	start := lineCharToOffset(text, edits[0].Range.Start.Line, edits[0].Range.Start.Character)
	end := lineCharToOffset(text, edits[0].Range.End.Line, edits[0].Range.End.Character)
	fixed := text[:start] + edits[0].NewText + text[end:]
	if !strings.Contains(fixed, "let converted: decimal<m> := <m>(distance)") {
		t.Fatalf("fixed source:\n%s", fixed)
	}
	if remaining := analyze(uri, fixed); len(remaining) != 0 {
		t.Fatalf("applied conversion still reports %+v", remaining)
	}

	for _, unsafe := range []string{
		"fn Use(elapsed: decimal<s>) decimal<m> {\n    let converted: decimal<m> := elapsed\n    return converted\n}\n",
		"fn Use(distance: float<km>) decimal<m> {\n    let converted: decimal<m> := distance\n    return converted\n}\n",
	} {
		unsafeText := prelude + unsafe
		if actions := unitConversionCodeActions(uri, unsafeText, analyze(uri, unsafeText), sourceOverlay{}); len(actions) != 0 {
			t.Fatalf("unproven conversion offered: %+v", actions)
		}
	}
}
