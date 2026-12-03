package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"

	"encoding/json"
	"os"
	"sec/internal/ast"
	"sec/internal/sema"
	"strings"
)

// analysisCache shares one complete document analysis between the read-only
// requests an editor sends for the same document state (completion, semantic
// tokens, inlay hints, highlights, hover, ...), so a burst after one edit
// costs one analysis instead of one per request.
//
// Validity is content based: an entry is reused while its identity is
// unchanged — the document text, the text of every open document (any of
// which may be an import), the selected targets, the effective analysis depth,
// observable BuildInfo metadata and the server generation. The generation advances on the messages that
// change state outside that identity (configuration, workspace folders,
// watched files on disk, initialization), so unopened imports, core sources
// on disk and settings cannot go stale. Diagnostics of a module group with a
// single open document share the same entry, so one document state is
// analyzed once for diagnostics and requests together.
// Completion recovery text uses a separate content identity. Active-source
// roots retain the analyzed node identities while excluding imported roots.
// The cache is enabled only while the server loop runs;
// direct calls analyze afresh unless a test explicitly enables the cache.
//
// Concurrency: read-only requests run on worker goroutines. Each entry has its
// own lock, held from the start of its analysis until the caller releases it,
// so one document state is analyzed once even when several workers ask for it
// at the same time, and an analyzer (which is not safe for concurrent use) is
// used by one worker at a time. Callers treat the program and analyzer as
// read-only and call release when they no longer use them.
//
// Rules:
//   - rules/tooling/lsp.md — "Responsiveness model", "Snapshots"
var analysisCache = struct {
	sync.Mutex
	enabled bool
	epoch   uint64
	entries map[string]*cachedAnalysis
}{}

type cachedAnalysis struct {
	mu           analysisEntryMutex
	ready        bool
	epoch        uint64
	text         string
	overlayKey   string
	depth        sema.AnalysisDepth
	buildInfoKey string
	program      *ast.Program
	// sourceProgram retains active-source roots whose nodes belong to the
	// same analyzed tree, excluding imported statements at matching positions.
	sourceProgram *ast.Program
	analyzer      *sema.Analyzer
	// importErrors are the module assembly/import errors and semanticErrors
	// what Analyze returned, retained for the diagnostics that share the
	// entry (rules/tooling/lsp.md — "Snapshots").
	importErrors   []sema.Error
	semanticErrors []sema.Error
}

// analysisResult is one shared, read-only analysis of a document state.
type analysisResult struct {
	program        *ast.Program
	sourceProgram  *ast.Program
	analyzer       *sema.Analyzer
	importErrors   []sema.Error
	semanticErrors []sema.Error
}

// overlayIdentity fingerprints every input of an analysis outside the
// document text: the open documents' text and the selected targets.
func overlayIdentity(overlay sourceOverlay) string {
	hash := sha256.New()
	paths := make([]string, 0, len(overlay.Sources))
	for path := range overlay.Sources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		fmt.Fprintf(hash, "%d:%s%d:%s", len(path), path, len(overlay.Sources[path]), overlay.Sources[path])
	}
	keys := make([]string, 0, len(overlay.Targets))
	for key := range overlay.Targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(hash, "target %q=%#v;", key, overlay.Targets[key])
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// enableAnalysisCache turns the shared analysis cache on for the server loop.
func enableAnalysisCache() {
	analysisCache.Lock()
	analysisCache.enabled = true
	analysisCache.entries = map[string]*cachedAnalysis{}
	analysisCache.Unlock()
}

// disableAnalysisCache turns the cache off and drops every entry when the
// server loop ends.
func disableAnalysisCache() {
	analysisCache.Lock()
	analysisCache.enabled = false
	analysisCache.entries = nil
	analysisCache.Unlock()
}

// advanceAnalysisEpoch invalidates every cached analysis after a change that
// the content identity does not capture (configuration, workspace, files on
// disk). Workers that still hold an entry finish with it; new requests
// analyze the new state.
func advanceAnalysisEpoch() {
	analysisCache.Lock()
	analysisCache.epoch++
	if analysisCache.enabled {
		analysisCache.entries = map[string]*cachedAnalysis{}
	}
	analysisCache.Unlock()
}

// cachedLSPAnalysis returns the prepared and analyzed program of a document,
// reusing the analysis of the same document state, and the function that
// releases it. parsed is the caller's freshly parsed program, used when this
// call performs the analysis.
// Rules: rules/tooling/lsp.md — Configuration, Snapshots;
// rules/compiler/compiler_analysis.md — §§55(2),60(5).
func cachedLSPAnalysis(uri string, text string, parsed *ast.Program, overlay sourceOverlay) (*ast.Program, *sema.Analyzer, func()) {
	result, release := cachedLSPAnalysisResult(uri, text, parsed, overlay)
	return result.program, result.analyzer, release
}

// cachedLSPSourceAnalysis projects active-document roots from the same cached
// compiler analysis. Cursor queries must use these original analyzed nodes,
// never a freshly parsed lookalike or an imported node at the same coordinates.
// Recovery text has its own content identity and cannot stand in for raw source.
// Rules: rules/tooling/lsp.md — "Snapshots", "Completion", "Recovery nodes".
func cachedLSPSourceAnalysis(uri, text string, parsed *ast.Program, overlay sourceOverlay) (*ast.Program, *sema.Analyzer, func()) {
	result, release := cachedLSPAnalysisResult(uri, text, parsed, overlay)
	return result.sourceProgram, result.analyzer, release
}

// cachedLSPAnalysisResult is cachedLSPAnalysis with the analysis errors, for
// diagnostics that share the entry.
func cachedLSPAnalysisResult(uri string, text string, parsed *ast.Program, overlay sourceOverlay) (analysisResult, func()) {
	result, release, err := cachedLSPAnalysisResultContext(overlay.analysisContext(), uri, text, parsed, overlay)
	if err != nil {
		panic(cancelledLSPAnalysis{err})
	}
	return result, release
}

// cachedLSPAnalysisResultContext withdraws obsolete work and cache-lease waits.
// Cancelled producers never install an entry; live waiters retry using their own
// unmodified parsed tree. A cancelled waiter never evicts a healthy entry.
// Rules: rules/tooling/lsp.md — Snapshots, Responsiveness model, §6.7(2–3).
func cachedLSPAnalysisResultContext(ctx context.Context, uri string, text string, parsed *ast.Program, overlay sourceOverlay) (analysisResult, func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return analysisResult{}, func() {}, err
	}
	overlayKey := overlayIdentity(overlay)
	depth := lspAnalysisDepthWithOverlay(pathFromURI(uri), overlay)
	analysisCache.Lock()
	if !analysisCache.enabled {
		analysisCache.Unlock()
		result, err := analyzeLSPDocumentResultContext(ctx, uri, parsed, overlay, depth)
		return result, func() {}, err
	}
	key := uri
	entry, ok := analysisCache.entries[key]
	if ok && (entry.epoch != analysisCache.epoch || entry.text != text || entry.overlayKey != overlayKey || entry.depth != depth) {
		ok = false
	}
	if !ok {
		entry = &cachedAnalysis{mu: newAnalysisEntryMutex(), epoch: analysisCache.epoch, text: text, overlayKey: overlayKey, depth: depth}
		entry.mu.Lock()
		analysisCache.entries[key] = entry
		analysisCache.Unlock()
		completed := false
		defer func() {
			if !completed {
				// A panicking analysis must not leave waiters blocked.
				analysisCache.Lock()
				if analysisCache.entries[key] == entry {
					delete(analysisCache.entries, key)
				}
				analysisCache.Unlock()
				entry.mu.Unlock()
			}
		}()
		result, err := analyzeLSPDocumentResultContext(ctx, uri, parsed, overlay, depth)
		if err != nil {
			return analysisResult{}, func() {}, err
		}
		if err := ctx.Err(); err != nil {
			return analysisResult{}, func() {}, err
		}
		entry.program, entry.analyzer = result.program, result.analyzer
		entry.sourceProgram = result.sourceProgram
		entry.importErrors, entry.semanticErrors = result.importErrors, result.semanticErrors
		if snapshot, available := result.analyzer.BuildInfo(); available {
			entry.buildInfoKey = lspBuildInfoIdentity(&snapshot, pathFromURI(uri), overlay)
		} else {
			entry.buildInfoKey = lspBuildInfoIdentity(nil, pathFromURI(uri), overlay)
		}
		entry.ready = true
		completed = true
		return result, entry.mu.Unlock, nil
	}
	analysisCache.Unlock()
	if err := entry.mu.LockContext(ctx); err != nil {
		return analysisResult{}, func() {}, err
	}
	if err := ctx.Err(); err != nil {
		entry.mu.Unlock()
		return analysisResult{}, func() {}, err
	}
	if !entry.ready {
		// The analysis this request waited for failed; analyze privately.
		entry.mu.Unlock()
		result, err := analyzeLSPDocumentResultContext(ctx, uri, parsed, overlay, depth)
		return result, func() {}, err
	}
	// Observable metadata is an explicit semantic input, even when no open
	// document changed and a manifest watcher has not advanced the epoch yet.
	// Validate with the entry's selected target; source/target changes already
	// invalidate through text, overlay or generation above.
	// Rules: rules/compiler/compiler_known_members.md — §113B(4);
	// rules/projects/projects.md — §34;
	// rules/compiler/incremental_compilation.md — §7.
	targetOS, targetArch := entry.analyzer.PlanTarget()
	current := resolveLSPBuildInfo(pathFromURI(uri), overlay, targetOS, targetArch)
	if entry.buildInfoKey != lspBuildInfoIdentity(current, pathFromURI(uri), overlay) {
		entry.mu.Unlock()
		analysisCache.Lock()
		if analysisCache.entries[key] == entry {
			delete(analysisCache.entries, key)
		}
		analysisCache.Unlock()
		return cachedLSPAnalysisResultContext(ctx, uri, text, parsed, overlay)
	}
	return analysisResult{program: entry.program, sourceProgram: entry.sourceProgram, analyzer: entry.analyzer, importErrors: entry.importErrors, semanticErrors: entry.semanticErrors}, entry.mu.Unlock, nil
}

// forgetCachedAnalysis drops a closed document's entry.
func forgetCachedAnalysis(uri string) {
	analysisCache.Lock()
	if analysisCache.entries != nil {
		delete(analysisCache.entries, uri)
	}
	analysisCache.Unlock()
}

// analyzeLSPDocument selects the request's project budget and runs shared Sema.
// Rules: rules/tooling/lsp.md — Configuration, Snapshots;
// rules/compiler/compiler_analysis.md — §§60(1–5),62(1–3).
func analyzeLSPDocument(uri string, parsed *ast.Program, overlay sourceOverlay) (*ast.Program, *sema.Analyzer) {
	return analyzeLSPDocumentAtDepth(uri, parsed, overlay, lspAnalysisDepthWithOverlay(pathFromURI(uri), overlay))
}

// analyzeLSPDocumentAtDepth retains the exact budget selected for the request
// throughout compilation and cache publication.
// Rules: rules/tooling/lsp.md — Configuration, Snapshots;
// rules/compiler/compiler_analysis.md — §§55(2),60(1–5),62(1–3).
func analyzeLSPDocumentAtDepth(uri string, parsed *ast.Program, overlay sourceOverlay, depth sema.AnalysisDepth) (*ast.Program, *sema.Analyzer) {
	result := analyzeLSPDocumentResult(uri, parsed, overlay, depth)
	return result.program, result.analyzer
}

// analyzeLSPDocumentResult assembles and analyzes a document exactly as its
// single-document diagnostics batch does, keeping both error sets.
// Rules: rules/tooling/lsp.md — "Snapshots"; rules/analysis/pitfall_analysis.md — "Analysis states".
func analyzeLSPDocumentResult(uri string, parsed *ast.Program, overlay sourceOverlay, depth sema.AnalysisDepth) analysisResult {
	result, err := analyzeLSPDocumentResultContext(overlay.analysisContext(), uri, parsed, overlay, depth)
	if err != nil {
		panic(cancelledLSPAnalysis{err})
	}
	return result
}

// analyzeLSPDocumentResultContext transports cancellation separately from source
// diagnostics. Partial source/import/semantic facts are abandoned as one snapshot.
// Rules: rules/tooling/lsp.md — Snapshots, Responsiveness model, §6.7(2–3).
func analyzeLSPDocumentResultContext(ctx context.Context, uri string, parsed *ast.Program, overlay sourceOverlay, depth sema.AnalysisDepth) (analysisResult, error) {
	if err := ctx.Err(); err != nil {
		return analysisResult{}, err
	}
	var sourceProgram *ast.Program
	if parsed != nil {
		// Keep only a detached root slice: children deliberately retain their
		// identities in the assembled, analyzed AST. Readers never modify it.
		source := *parsed
		source.Statements = append([]ast.Statement(nil), parsed.Statements...)
		sourceProgram = &source
	}
	importErrors := prepareProgramForLSP(parsed, pathFromURI(uri), overlay)
	analyzer := newLSPAnalyzerForInputsAtDepth(uri, parsed, overlay, depth)
	analyzer.SetPitfallSourcePriority([]string{pathFromURI(uri)})
	semanticErrors, err := analyzer.AnalyzeContext(ctx, parsed)
	if err != nil {
		return analysisResult{}, err
	}
	return analysisResult{program: parsed, sourceProgram: sourceProgram, analyzer: analyzer, importErrors: importErrors, semanticErrors: semanticErrors}, nil
}

// analysisInputsChangeOutsideIdentity reports a message that may change an
// analysis input the cache identity does not fingerprint: settings, workspace
// folders, files on disk (unopened imports, core, manifests) or a command such
// as target selection. Document synchronization changes the fingerprinted
// text and needs no epoch.
func analysisInputsChangeOutsideIdentity(method string) bool {
	return stateMutatingMethod(method) || method == "workspace/executeCommand"
}

// watchedFilesAffectAnalysis reports whether a didChangeWatchedFiles
// notification changes an analysis input the cache identity does not already
// capture. A manifest, a created or deleted file, or a changed file that is
// not open does; a saved open document whose disk text equals its snapshot
// does not, because open text is part of every analysis identity. Saving a
// file therefore no longer drops every cached analysis and reanalyzes every
// open document. Malformed parameters are treated as relevant.
// Rules: rules/tooling/lsp.md — "Snapshots", "Responsiveness model", § 33(5).
func (s *server) watchedFilesAffectAnalysis(raw json.RawMessage) bool {
	var params struct {
		Changes []struct {
			URI  string `json:"uri"`
			Type int    `json:"type"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(raw, &params); err != nil || len(params.Changes) == 0 {
		return true
	}
	for _, change := range params.Changes {
		path := pathFromURI(change.URI)
		if change.Type != 2 || strings.HasSuffix(path, "sec.toml") {
			return true
		}
		snapshot, open := s.documentSnapshots.Snapshot(change.URI)
		if !open {
			return true
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != snapshot.Text {
			return true
		}
	}
	return false
}
