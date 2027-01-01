package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
	"sec/internal/parser"
	"sec/internal/sema"
	"sort"
)

type testDiscoveryParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Scope        string                 `json:"scope,omitempty"`
	Run          string                 `json:"run,omitempty"`
}

type discoveredTest struct {
	Module   string                `json:"module"`
	Identity []string              `json:"identity"`
	Name     string                `json:"name"`
	Location location              `json:"location"`
	Category sema.TestCategory     `json:"category"`
	Actions  []testDiscoveryAction `json:"actions"`
}

// testDiscoverySelection transports existing compiler identities and selected
// plan context to a thin client. It defines no new CLI selector grammar.
// Rules: rules/tooling/testing.md §§6,26.4,28,39.4–39.7.
type testDiscoverySelection struct {
	Scope         string   `json:"scope"`
	Module        string   `json:"module"`
	Identity      []string `json:"identity,omitempty"`
	Files         []string `json:"files"`
	Run           string   `json:"run,omitempty"`
	TargetOS      string   `json:"targetOS"`
	TargetArch    string   `json:"targetArch"`
	LogicalTarget string   `json:"logicalTarget,omitempty"`
	Variant       string   `json:"variant,omitempty"`
	Profile       string   `json:"profile,omitempty"`
	ProjectRoot   string   `json:"projectRoot,omitempty"`
	ProjectFiles  []string `json:"projectFiles,omitempty"`
	unavailable   string
}

type testDiscoveryAction struct {
	Kind      string                 `json:"kind"`
	Available bool                   `json:"available"`
	Reason    string                 `json:"reason"`
	Selection testDiscoverySelection `json:"selection"`
	// Command is the canonical sec test invocation of an available Run
	// action: the arguments after the sec executable, reporting through
	// --json (testing.md §§ 31.5, 39.5-39.7, 46.3).
	Command []string `json:"command,omitempty"`
}

// testDiscoverySnapshotError requests rediscovery when a source disappeared
// before its compiler-provided scalar span could be mapped to an LSP range.
// Rules: rules/tooling/lsp.md — Snapshots, stale results.
type testDiscoverySnapshotError struct{ error }

type testDiscoveryResult struct {
	CompilationMode sema.CompilationMode  `json:"compilationMode"`
	Scope           string                `json:"scope"`
	Actions         []testDiscoveryAction `json:"actions"`

	CompilationValid bool             `json:"compilationValid"`
	Tests            []discoveredTest `json:"tests"`
}

// discoverTests exposes the active file's validated compiler test view and
// compiler-owned name selection, without reconstructing identity from source.
// Rules: rules/tooling/testing.md — §§6,39.1–39.4;
// rules/compiler/compiler_pipeline.md — §11(3–5), §92(2).
func discoverTests(uri, text, pattern string, overlay sourceOverlay) (testDiscoveryResult, error) {
	return discoverTestsInScope(uri, text, pattern, "file", overlay)
}

// discoverTestsInScope analyzes a private TestCompilationPlan snapshot and
// exposes only validated Sema metadata in the requested file or module. Ordinary
// production analysis is untouched; no shared analyzer mode is changed.
// Rules: rules/tooling/testing.md §§25–26,28,39.1–39.7.
func discoverTestsInScope(uri, text, pattern, scope string, overlay sourceOverlay) (testDiscoveryResult, error) {
	if scope == "" {
		scope = "file"
	}
	result := testDiscoveryResult{Tests: []discoveredTest{}, Actions: []testDiscoveryAction{}, CompilationMode: sema.CompilationTest, Scope: scope}
	if scope != "file" && scope != "module" {
		return result, fmt.Errorf("test discovery scope must be file or module")
	}

	path := pathFromURI(uri)
	p := parser.New(lexer.NewWithFile(text, path))
	parsed := p.Parse()
	if parsed.HasErrors {
		return result, nil
	}
	module := programModulePath(parsed.Program)
	if errors := prepareProgramForLSP(parsed.Program, path, overlay); len(errors) != 0 {
		return result, nil
	}
	a := newLSPAnalyzerWithOverlay(uri, parsed.Program, overlay)
	a.SetCompilationMode(sema.CompilationTest)
	if errors := analyzeCompilerSnapshot(a, parsed.Program, overlay); len(errors) != 0 {
		return result, nil
	}
	selected, err := a.SelectTests(pattern)
	if err != nil {
		return result, err
	}
	result.CompilationValid = true
	targetOS, targetArch := a.PlanTarget()
	request := lspPlanRequest(path, overlay, lspActiveTarget(parsed.Program, path, overlay))
	planSelection := lspTargetSelection{LogicalTarget: request.Target, Variant: request.Variant, Profile: request.BuildProfile}
	prepareSelection := testRunSelections(request)
	files := map[string]bool{}
	for _, metadata := range selected {
		if metadata.Identity.Module != module || (scope == "file" && normalizedSourcePath(metadata.Source.File) != normalizedSourcePath(path)) {
			continue
		}
		sourceText := text
		sourceURI := uri
		sourcePath := normalizedSourcePath(metadata.Source.File)
		if sourcePath != normalizedSourcePath(path) {
			data, err := lspserver.ReadSource(sourcePath, overlay.Sources)
			if err != nil {
				return testDiscoveryResult{}, &testDiscoverySnapshotError{fmt.Errorf("test source snapshot unavailable: %w", err)}
			}
			sourceText = string(data)
			sourceURI = uriFromPath(sourcePath)
		}
		files[sourcePath] = true
		selection := prepareSelection(testDiscoverySelection{Scope: "test", Module: metadata.Identity.Module, Identity: append([]string(nil), metadata.Identity.Path...), Files: []string{sourcePath}, Run: "^(?:" + regexp.QuoteMeta(metadata.Name) + ")$", TargetOS: targetOS, TargetArch: targetArch, LogicalTarget: planSelection.LogicalTarget, Variant: planSelection.Variant, Profile: planSelection.Profile})
		point := diagnosticTokenStart(sourceText, lexer.Token{Line: metadata.Source.Line, Column: metadata.Source.Column})
		end := diagnosticTokenStart(sourceText, lexer.Token{Line: metadata.Source.EndLine, Column: metadata.Source.EndColumn})
		result.Tests = append(result.Tests, discoveredTest{Module: metadata.Identity.Module,
			Identity: append([]string(nil), metadata.Identity.Path...), Name: metadata.Name,
			Location: location{URI: sourceURI, Range: lspRange{Start: point, End: end}}, Category: metadata.Category, Actions: testActions(selection)})
	}
	if len(result.Tests) > 0 {
		paths := make([]string, 0, len(files))
		for file := range files {
			paths = append(paths, file)
		}
		sort.Strings(paths)
		result.Actions = testActions(prepareSelection(testDiscoverySelection{Scope: scope, Module: module, Files: paths, Run: pattern, TargetOS: targetOS, TargetArch: targetArch, LogicalTarget: planSelection.LogicalTarget, Variant: planSelection.Variant, Profile: planSelection.Profile}))
	}
	return result, nil
}

// testActions exposes the compiler-admitted CLI Run command or its unavailable
// reason. Debug remains separately unavailable. Each action owns its slices.
// Rules: rules/tooling/testing.md §§26.4,31.5,35.3,39.5-39.7,46.3.
func testActions(selection testDiscoverySelection) []testDiscoveryAction {
	actions := make([]testDiscoveryAction, 0, 2)
	for _, kind := range []string{"run", "debug"} {
		copy := selection
		copy.Identity = append([]string(nil), selection.Identity...)
		copy.Files = append([]string(nil), selection.Files...)
		copy.ProjectFiles = append([]string(nil), selection.ProjectFiles...)
		action := testDiscoveryAction{Kind: kind, Selection: copy}
		switch {
		case kind == "debug":
			action.Reason = "test debugger integration is not implemented"
		case selection.unavailable != "":
			action.Reason = selection.unavailable
		case (selection.LogicalTarget != "" || selection.Variant != "" || selection.Profile != "") && (selection.LogicalTarget == "" || selection.Variant == "" || selection.ProjectRoot == "" || len(selection.ProjectFiles) != len(selection.Files)):
			action.Reason = "the selected named plan has no complete canonical project test scope"
		case selection.TargetOS == "" || selection.TargetArch == "":
			action.Reason = "the test compilation has no selected target"
		default:
			action.Available = true
			action.Command = secTestCommand(copy)
		}
		actions = append(actions, action)
	}
	return actions
}

// secTestCommand is the sec test argument list of a selection.
// Rules: rules/tooling/testing.md §§28.1,28.6,31.5,39.5–39.6.
func secTestCommand(selection testDiscoverySelection) []string {
	command := []string{"test", "--json"}
	if selection.LogicalTarget != "" {
		command = append(command, selection.LogicalTarget, "--variant", selection.Variant)
		if selection.Profile != "" {
			command = append(command, "--profile", selection.Profile)
		}
	}
	command = append(command, "--target", selection.TargetOS+"-"+selection.TargetArch)
	if selection.Run != "" {
		command = append(command, "--run", selection.Run)
	}
	if selection.ProjectRoot != "" {
		for _, file := range selection.ProjectFiles {
			command = append(command, "--file", file)
		}
		return command
	}
	return append(command, selection.Files...)
}

// handleTestDiscovery serves snapshot discovery/selection to thin clients.
// Execution remains the existing sec test pipeline's responsibility.
// Rules: rules/tooling/testing.md — §§39.1–39.7; rules/tooling/lsp.md — Snapshots.
func (s *server) handleTestDiscovery(message rpcMessage) error {
	return s.handleTestDiscoveryContext(context.Background(), message)
}

// handleTestDiscoveryContext preserves cancellation of the test compilation view.
// Rules: rules/tooling/testing.md §§39.1–39.4; rules/tooling/lsp.md §6.7(2–3).
func (s *server) handleTestDiscoveryContext(ctx context.Context, message rpcMessage) error {
	var params testDiscoveryParams
	if err := json.Unmarshal(message.Params, &params); err != nil {
		return s.respondError(message.ID, -32602, err.Error())
	}
	snapshot, found := s.documentSnapshots.Snapshot(params.TextDocument.URI)
	if !found {
		return s.respondError(message.ID, -32602, "test document is not open")
	}
	result, err := discoverTestsInScope(params.TextDocument.URI, snapshot.Text, params.Run, params.Scope, s.sourceOverlayContext(ctx))
	if err != nil {
		var snapshotError *testDiscoverySnapshotError
		if errors.As(err, &snapshotError) {
			return s.respondError(message.ID, -32801, err.Error())
		}
		return s.respondError(message.ID, -32602, "invalid test selection: "+err.Error())
	}
	return s.respondAnalysis(ctx, message.ID, result)
}
