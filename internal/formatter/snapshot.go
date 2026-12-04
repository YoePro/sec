package formatter

import (
	"sync"

	"sec/internal/cst"
)

// snapshotCacheEntries bounds the shared snapshot cache. Formatter passes
// run in sequence and most of them leave the text unchanged, so each
// formatting run mostly asks for the text that was just parsed; a few entries
// keep that true while several documents are formatted concurrently, as LSP
// requests and parallel tests do.
const snapshotCacheEntries = 16

// snapshotCache keeps the most recently used shared CST snapshots, most recent
// first. A snapshot is read-only for its consumers; a pass that needs to add
// roles takes a private copy with privateElements first.
var snapshotCache struct {
	sync.Mutex
	entries []snapshotCacheEntry
}

type snapshotCacheEntry struct {
	text   string
	parsed cst.ParsedDocument
	// layoutOnly marks a snapshot carried forward by cst.ParsedDocument.Rebase:
	// its concrete document is exact, but its AST keeps the positions of the
	// source it was parsed from.
	layoutOnly bool
}

// parseSnapshot returns the one lossless CST snapshot (token tape, delimiter
// groups, parser roles, syntax ranges, recovery and trivia) that every
// formatter pass consumes, reusing a recent parse of the same text. Its AST
// positions are those of text. No pass assembles its own lexer or parser
// view.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2)
func parseSnapshot(text string) cst.ParsedDocument {
	if parsed, ok := cachedSnapshot(text, false); ok {
		return parsed
	}
	parsed := cst.Parse(text, "")
	storeSnapshot(snapshotCacheEntry{text: text, parsed: parsed})
	return parsed
}

// layoutSnapshot returns a snapshot for a layout pass: a parse of text, or a
// recent parse carried forward to text through whitespace-only edits. Its
// AST positions may belong to the earlier text; Document.ASTIndexes and
// Document.ASTStart translate them.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2).
func layoutSnapshot(text string) cst.ParsedDocument {
	if parsed, ok := cachedSnapshot(text, true); ok {
		return parsed
	}
	return parseSnapshot(text)
}

// rememberLayoutSnapshot caches a carried-forward snapshot for text unless a
// snapshot of text is already cached.
func rememberLayoutSnapshot(text string, parsed cst.ParsedDocument) {
	if _, ok := cachedSnapshot(text, true); ok {
		return
	}
	storeSnapshot(snapshotCacheEntry{text: text, parsed: parsed, layoutOnly: true})
}

// cachedSnapshot finds a cached snapshot of text, moving it to the front; a
// layout-only snapshot qualifies only when layout is set.
func cachedSnapshot(text string, layout bool) (cst.ParsedDocument, bool) {
	snapshotCache.Lock()
	defer snapshotCache.Unlock()
	for i, entry := range snapshotCache.entries {
		if entry.text == text && (layout || !entry.layoutOnly) {
			copy(snapshotCache.entries[1:i+1], snapshotCache.entries[:i])
			snapshotCache.entries[0] = entry
			return entry.parsed, true
		}
	}
	return cst.ParsedDocument{}, false
}

// storeSnapshot puts an entry at the front of the cache; a full parse
// replaces a layout-only snapshot of the same text.
func storeSnapshot(entry snapshotCacheEntry) {
	snapshotCache.Lock()
	defer snapshotCache.Unlock()
	for i, existing := range snapshotCache.entries {
		if existing.text == entry.text {
			snapshotCache.entries = append(snapshotCache.entries[:i], snapshotCache.entries[i+1:]...)
			break
		}
	}
	if len(snapshotCache.entries) < snapshotCacheEntries {
		snapshotCache.entries = append(snapshotCache.entries, snapshotCacheEntry{})
	}
	copy(snapshotCache.entries[1:], snapshotCache.entries)
	snapshotCache.entries[0] = entry
}

// privateElements gives a pass its own element and role storage, so roles it
// adds never leak into the shared snapshot.
// Rules: rules/tooling/formatter.md — § 5(1).
func privateElements(document cst.Document) cst.Document {
	elements := make([]cst.Element, len(document.Elements))
	for i, element := range document.Elements {
		element.Roles = append([]cst.Role(nil), element.Roles...)
		elements[i] = element
	}
	document.Elements = elements
	return document
}
