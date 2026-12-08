package server

import (
	"container/list"
	"crypto/sha256"
	"sync"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const sourceParseEntries = 256
const sourceParseBytes = 16 << 20

type sourceParseKey struct {
	path   string
	digest [32]byte
}

type sourceParseEntry struct {
	key     sourceParseKey
	text    string
	program *ast.Program
	fatal   bool
}

// sourceParseCache retains only syntax, independent of targets, analysis depth
// and document versions. Every caller receives detached mutable syntax. Bounds
// cover entry count and retained source bytes; oversized sources still parse.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),7; rules/projects/modules.md —
// "Source directory and module membership".
type sourceParseCache struct {
	mu      sync.Mutex
	entries map[sourceParseKey]*list.Element
	lru     list.List
	bytes   int
	parses  uint64
}

var sharedSourceParses sourceParseCache

// parse coalesces cold parsing and clones even the first result before it can
// escape. Unsupported future AST fields fall back to fresh uncached parsing;
// no partially cloned tree or shared mutable object reaches a consumer.
// Rules: rules/tooling/lsp.md — §§5.3(1–4),7;
// rules/compiler/parser_recovery.md — "Recovery goals".
func (c *sourceParseCache) parse(path, text string) (*ast.Program, bool) {
	key := sourceParseKey{path: path, digest: sha256.Sum256([]byte(text))}
	c.mu.Lock()
	if element := c.entries[key]; element != nil && element.Value.(*sourceParseEntry).text == text {
		c.lru.MoveToFront(element)
		entry := element.Value.(*sourceParseEntry)
		c.mu.Unlock()
		if entry.fatal {
			return nil, false
		}
		if detached, ok := cloneSourceProgram(entry.program); ok {
			return detached, true
		}
		// Defensive fallback for a future syntax field the copier cannot detach.
		result := parser.New(lexer.NewWithFile(text, path)).Parse()
		return result.Program, !result.Fatal
	}
	defer c.mu.Unlock()
	c.parses++
	result := parser.New(lexer.NewWithFile(text, path)).Parse()
	var detached *ast.Program
	cloned := true
	if !result.Fatal {
		detached, cloned = cloneSourceProgram(result.Program)
		if !cloned {
			return result.Program, true
		}
	}
	if len(text) <= sourceParseBytes {
		if c.entries == nil {
			c.entries = map[sourceParseKey]*list.Element{}
		}
		// Replace a digest collision rather than permitting duplicate LRU keys.
		if previous := c.entries[key]; previous != nil {
			c.remove(previous)
		}
		for c.lru.Len() >= sourceParseEntries || c.bytes+len(text) > sourceParseBytes {
			c.remove(c.lru.Back())
		}
		entry := &sourceParseEntry{key: key, text: text, program: result.Program, fatal: result.Fatal}
		c.entries[key] = c.lru.PushFront(entry)
		c.bytes += len(text)
	}
	return detached, !result.Fatal
}

// remove evicts private syntax and its accounting together while mu is held.
func (c *sourceParseCache) remove(element *list.Element) {
	entry := element.Value.(*sourceParseEntry)
	delete(c.entries, entry.key)
	c.bytes -= len(entry.text)
	c.lru.Remove(element)
}
