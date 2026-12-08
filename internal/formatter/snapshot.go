package formatter

import (
	"strings"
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
	// signature is lexicalSignature of an exact snapshot's document, so a
	// new document version can find a parse to carry forward.
	signature string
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
	storeSnapshot(snapshotCacheEntry{text: text, parsed: parsed, signature: lexicalSignature(parsed.Document)})
	return parsed
}

// documentSnapshot returns the exact snapshot of a document version as it
// enters the formatter (Format's first pass, range formatting). When a
// recent exact snapshot has the same tokens, comment classes and commas,
// differing only in whitespace and comment text, it is carried forward with
// cst.ParsedDocument.RebaseExact. Otherwise the recent exact snapshot that
// shares most unchanged text gives a reparse of only the touched top-level
// declarations (cst.ParsedDocument.Reparse). Both have the AST positions of
// text, so every pass may read them; when neither applies, text is parsed.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 25(1)–(2), § 29(1)
func documentSnapshot(text string) cst.ParsedDocument {
	if parsed, ok := cachedSnapshot(text, false); ok {
		return parsed
	}
	lexed := cst.Build(text, "")
	signature := lexicalSignature(lexed)
	if previous, ok := snapshotWithSignature(signature); ok {
		if parsed, ok := previous.RebaseExact(lexed); ok {
			if observeDocumentRebase != nil {
				observeDocumentRebase(text, parsed)
			}
			storeSnapshot(snapshotCacheEntry{text: text, parsed: parsed, signature: signature})
			return parsed
		}
	}
	if previous, ok := reparseCandidate(text); ok {
		if parsed, ok := previous.Reparse(text); ok {
			if observeDocumentReparse != nil {
				observeDocumentReparse(text, parsed)
			}
			storeSnapshot(snapshotCacheEntry{text: text, parsed: parsed, signature: lexicalSignature(parsed.Document)})
			return parsed
		}
	}
	return parseSnapshot(text)
}

// observeDocumentReparse, when set by a test, sees every document version
// built by documentSnapshot from a reparse of the touched declarations.
var observeDocumentReparse func(text string, parsed cst.ParsedDocument)

// reparseCandidate finds the cached exact snapshot whose text shares the
// longest unchanged prefix and suffix with text, provided at least half of
// text is unchanged; an unrelated or largely rewritten document is parsed,
// since splicing it would reparse most of it anyway.
func reparseCandidate(text string) (cst.ParsedDocument, bool) {
	snapshotCache.Lock()
	defer snapshotCache.Unlock()
	best, kept := -1, 0
	for i, entry := range snapshotCache.entries {
		if entry.layoutOnly || entry.parsed.Malformed {
			continue
		}
		prefix := 0
		for prefix < len(entry.text) && prefix < len(text) && entry.text[prefix] == text[prefix] {
			prefix++
		}
		suffix := 0
		for suffix < len(entry.text)-prefix && suffix < len(text)-prefix && entry.text[len(entry.text)-1-suffix] == text[len(text)-1-suffix] {
			suffix++
		}
		if prefix+suffix > kept {
			best, kept = i, prefix+suffix
		}
	}
	if best < 0 || 2*kept < len(text) {
		return cst.ParsedDocument{}, false
	}
	return snapshotCache.entries[best].parsed, true
}

// observeDocumentRebase, when set by a test, sees every document version
// carried forward by documentSnapshot.
var observeDocumentRebase func(text string, parsed cst.ParsedDocument)

// lexicalSignature is what RebaseExact needs unchanged: every token's text
// and every comment's class, in order. Whitespace and comment text are left
// out.
func lexicalSignature(document cst.Document) string {
	var signature strings.Builder
	for _, element := range document.Elements {
		switch element.Kind {
		case cst.Whitespace:
		case cst.Comment:
			signature.WriteString("\x01")
			signature.WriteString(cst.CommentClass(element.Text))
		default:
			signature.WriteString("\x00")
			signature.WriteString(element.Text)
		}
	}
	return signature.String()
}

// snapshotWithSignature finds the most recent exact snapshot with signature.
func snapshotWithSignature(signature string) (cst.ParsedDocument, bool) {
	snapshotCache.Lock()
	defer snapshotCache.Unlock()
	for _, entry := range snapshotCache.entries {
		if !entry.layoutOnly && !entry.parsed.Malformed && entry.signature == signature {
			return entry.parsed, true
		}
	}
	return cst.ParsedDocument{}, false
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
